// Builds the DynApp server package into content/:
//   server.wasm   the Go guest (GOOS=wasip1 GOARCH=wasm, c-shared reactor)
//   web.zip       jellyfin-web 12.4 from the pinned upstream portable build
//   icon.svg, version.json, LICENSE, THIRD_PARTY_NOTICES.txt, VERSION_NOTES.txt
//
//   node build.mjs           build
//   node build.mjs --test    go vet + go test, then build
//   node build.mjs --no-web  skip web.zip (faster guest-only rebuilds)
//   node build.mjs --web-only build (or reuse) the cached web.zip and print its path
//
// Standalone: needs only Node 22+, Go and tar. The Go SDK comes from the
// go.mod `replace` path, which must exist.
import { repairHlsWorker } from "./scripts/hls-worker.mjs";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync } from "node:fs";
import { cp, mkdir, mkdtemp, readdir, readFile, rename, rm, stat, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { crc32, deflateRawSync } from "node:zlib";

const root = dirname(fileURLToPath(import.meta.url));
const serverDir = join(root, "server");
const content = join(root, "content");
const args = new Set(process.argv.slice(2));

const WEB = {
  version: "12.4",
  url: "https://repo.jellyfin.org/files/server/portable/stable/v12.4/any/jellyfin_12.4.tar.gz",
  sha256: "b9009d5ef71191fabc20fd5bca73ae49ff9388d777c2b8fa372dd540abf7846c",
  dir: "jellyfin/jellyfin-web",
};
// Dyner accepts at most 32 MiB per published file and 20 MiB per publish
// upload, so web.zip must stay under 20 MiB.
const MAX_WEB_ZIP = 20 * 1024 * 1024;
// The CJK Noto Sans subsets (~1,100 files, ~25 MiB) are left out of
// web.zip. jellyfin-web's @font-face rules stay; their unicode-range means
// browsers only request them for CJK text, and on a 404 fall back to
// system fonts.
const EXCLUDED_WEB_FILE = /^noto-sans-(jp|kr|sc|tc|hk)-.*\.woff2$/;
const MAX_WASM = 32 * 1024 * 1024;
const WARN_WASM = 24 * 1024 * 1024;

const app = JSON.parse(await readFile(join(root, "app.json"), "utf8"));
const pkg = JSON.parse(await readFile(join(root, "package.json"), "utf8"));
if (app.version !== pkg.version) throw new Error(`app.json version ${app.version} does not match package.json ${pkg.version}`);

// ---- Go SDK replace ----
const gomod = await readFile(join(serverDir, "go.mod"), "utf8");
const replace = gomod.match(/^replace\s+github\.com\/amitbet\/dynapp-agent\/wasmserver\s+=>\s+(\S+)/m);
if (replace) {
  const sdk = resolve(serverDir, replace[1]);
  if (!existsSync(join(sdk, "go.mod"))) {
    throw new Error(
      `The wasmserver SDK is missing at ${sdk}.\n` +
        "server/go.mod replaces github.com/amitbet/dynapp-agent/wasmserver with that path.\n" +
        "Check out dynapp-agent's hosted-media-runtime branch there (git worktree add <path> hosted-media-runtime)\n" +
        "or point the replace at your checkout's wasmserver directory.",
    );
  }
}

const env = { ...process.env, GOWORK: "off", GOFLAGS: process.env.GOFLAGS ?? "" };
const go = (goArgs, extraEnv = {}) => execFileSync("go", goArgs, { cwd: serverDir, env: { ...env, ...extraEnv }, stdio: "inherit" });
const goOut = (goArgs, extraEnv = {}) => execFileSync("go", goArgs, { cwd: serverDir, env: { ...env, ...extraEnv }, maxBuffer: 64 << 20 }).toString();
const wasmEnv = { GOOS: "wasip1", GOARCH: "wasm", CGO_ENABLED: "0" };

if (args.has("--web-only")) {
  console.log(await webZip());
  process.exit(0);
}

if (args.has("--test")) {
  execFileSync(process.execPath, ["--test", "scripts/firefox-seek.test.mjs"], { cwd: root, stdio: "inherit" });
  go(["vet", "./..."]);
  go(["test", "./..."]);
}

// ---- guest ----
const work = await mkdtemp(join(tmpdir(), "jellyfin-server-build-"));
try {
  const wasm = join(work, "server.wasm");
  go(["build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-buildmode=c-shared", "-o", wasm, "."], wasmEnv);
  const wasmBytes = await readFile(wasm);
  if (!WebAssembly.validate(wasmBytes)) throw new Error("server.wasm is not a valid WebAssembly module");
  const mib = (wasmBytes.length / 1048576).toFixed(1);
  if (wasmBytes.length > MAX_WASM) throw new Error(`server.wasm is ${mib} MiB; the agent limit is 32 MiB`);
  if (wasmBytes.length > WARN_WASM) console.warn(`warning: server.wasm is ${mib} MiB (keep it under 24 MiB)`);
  console.log(`server.wasm: ${mib} MiB`);

  const web = args.has("--no-web") ? null : await webZip();

  await rm(content, { recursive: true, force: true });
  await mkdir(content, { recursive: true });
  await cp(wasm, join(content, app.server.entry));
  if (web) await cp(web, join(content, "web.zip"));
  await cp(join(root, "public", "icon.svg"), join(content, "icon.svg"));
  await cp(join(root, "legal", "GPL-2.0.txt"), join(content, "LICENSE"));
  await writeFile(join(content, "version.json"), `${JSON.stringify({ version: app.version }, null, 2)}\n`);
  const inventory = await notices();
  // dynapp legal replaces the content notice, so keep its input separate.
  await writeFile(join(root, "legal", "DEPENDENCIES.generated.txt"), inventory);
  await writeFile(join(content, "THIRD_PARTY_NOTICES.txt"), inventory);
  await writeFile(join(content, "VERSION_NOTES.txt"), await versionNotes());
  console.log(`Built ${app.name} ${app.version} into content/`);
} finally {
  await rm(work, { recursive: true, force: true });
}

// ---- jellyfin-web ----

async function webZip() {
  const cache = join(tmpdir(), "dynapp-jellyfin-server-cache");
  await mkdir(cache, { recursive: true });
  const zipPath = join(cache, `jellyfin-web-${WEB.version}-${WEB.sha256.slice(0, 12)}-nocjk-worker4.zip`);
  if (existsSync(zipPath)) {
    await checkWebZipSize(zipPath);
    return zipPath;
  }
  const tarball = process.env.JELLYFIN_TARBALL || join(cache, `jellyfin_${WEB.version}.tar.gz`);
  if (!existsSync(tarball)) {
    console.log(`Downloading ${WEB.url}`);
    const res = await fetch(WEB.url);
    if (!res.ok) throw new Error(`Download failed: ${res.status} ${res.statusText}`);
    const part = `${tarball}.part`;
    await writeFile(part, Buffer.from(await res.arrayBuffer()));
    await rename(part, tarball);
  }
  const digest = createHash("sha256").update(await readFile(tarball)).digest("hex");
  if (digest !== WEB.sha256) {
    throw new Error(`${tarball} has sha256 ${digest}, expected ${WEB.sha256}. Delete it and rebuild.`);
  }
  const extract = await mkdtemp(join(cache, "extract-"));
  try {
    execFileSync("tar", ["-xzf", tarball, "-C", extract, WEB.dir], { stdio: "inherit" });
    const webRoot = join(extract, ...WEB.dir.split("/"));
    const files = (await walk(webRoot)).sort();
    const entries = [];
    let excluded = 0;
    for (const file of files) {
      const name = relative(webRoot, file).split(sep).join("/");
      if (EXCLUDED_WEB_FILE.test(name)) {
        excluded++;
        continue;
      }
      entries.push({ name, data: await readFile(file) });
    }
    repairHlsWorker(entries);
    const tmp = `${zipPath}.part`;
    await writeFile(tmp, zip(entries));
    await checkWebZipSize(tmp);
    await rename(tmp, zipPath);
    console.log(`web.zip: ${entries.length} files (${excluded} CJK font files left out)`);
    return zipPath;
  } finally {
    await rm(extract, { recursive: true, force: true });
  }
}

async function checkWebZipSize(path) {
  const { size } = await stat(path);
  const mib = (size / 1048576).toFixed(1);
  if (size > MAX_WEB_ZIP) {
    await rm(path, { force: true });
    throw new Error(`web.zip is ${mib} MiB; Dyner accepts at most 20 MiB per upload`);
  }
  console.log(`web.zip: ${mib} MiB`);
}

async function walk(dir) {
  const out = [];
  for (const e of await readdir(dir, { withFileTypes: true })) {
    const p = join(dir, e.name);
    if (e.isDirectory()) out.push(...(await walk(p)));
    else if (e.isFile()) out.push(p);
  }
  return out;
}

// Deterministic zip: sorted names, fixed 1980-01-01 timestamps, no extras.
function zip(entries) {
  const locals = [];
  const central = [];
  let offset = 0;
  for (const { name, data } of entries) {
    const nameBuf = Buffer.from(name, "utf8");
    const crc = crc32(data) >>> 0;
    let method = 8;
    let body = deflateRawSync(data, { level: 9 });
    if (body.length >= data.length) {
      method = 0;
      body = data;
    }
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(0x0800, 6); // UTF-8 names
    local.writeUInt16LE(method, 8);
    local.writeUInt16LE(0, 10); // time
    local.writeUInt16LE(0x21, 12); // 1980-01-01
    local.writeUInt32LE(crc, 14);
    local.writeUInt32LE(body.length, 18);
    local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(nameBuf.length, 26);
    local.writeUInt16LE(0, 28);
    locals.push(local, nameBuf, body);
    const cen = Buffer.alloc(46);
    cen.writeUInt32LE(0x02014b50, 0);
    cen.writeUInt16LE(20, 4);
    cen.writeUInt16LE(20, 6);
    cen.writeUInt16LE(0x0800, 8);
    cen.writeUInt16LE(method, 10);
    cen.writeUInt16LE(0, 12);
    cen.writeUInt16LE(0x21, 14);
    cen.writeUInt32LE(crc, 16);
    cen.writeUInt32LE(body.length, 20);
    cen.writeUInt32LE(data.length, 24);
    cen.writeUInt16LE(nameBuf.length, 28);
    cen.writeUInt32LE(offset, 42);
    central.push(cen, nameBuf);
    offset += 30 + nameBuf.length + body.length;
  }
  const centralSize = central.reduce((n, b) => n + b.length, 0);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(entries.length, 8);
  end.writeUInt16LE(entries.length, 10);
  end.writeUInt32LE(centralSize, 12);
  end.writeUInt32LE(offset, 16);
  if (offset > 0xffffffff || entries.length > 0xffff) throw new Error("web.zip needs zip64, which this writer does not produce");
  return Buffer.concat([...locals, ...central, end]);
}

// ---- legal ----

async function notices() {
  const parts = [
    `${app.name} — LICENSE AND THIRD-PARTY NOTICES`,
    "=".repeat(48),
    "",
    "This package is a Go port of the Jellyfin server and ships the Jellyfin web client.",
    "Both are licensed under the GNU General Public License, version 2 (see LICENSE).",
    "",
    "Corresponding source:",
    "  - Jellyfin server 12.4 (ported): https://github.com/jellyfin/jellyfin/tree/v12.4",
    "  - jellyfin-web 12.4 (web.zip): https://github.com/jellyfin/jellyfin-web/tree/v12.4",
    "    HLS worker bootstrap and asset URLs repaired in scripts/hls-worker.mjs.",
    "    Firefox seek recovery added in scripts/firefox-seek.mjs.",
    "    The CJK Noto Sans font subsets (noto-sans-{jp,kr,sc,tc,hk}-*.woff2)",
    "    are left out to fit the package size limit; browsers use system fonts for CJK text.",
    `    built from ${WEB.url}`,
    `    sha256 ${WEB.sha256}`,
    "  - This port: the source repository this package was built from (server/ directory).",
    "",
    (await readFile(join(root, "legal", "NOTICE.txt"), "utf8")).trim(),
    "",
  ];
  const section = (title, text) => parts.push("-".repeat(78), title, "-".repeat(78), "", text.trim(), "");
  const goroot = goOut(["env", "GOROOT"]).trim();
  // Homebrew moves GOROOT's LICENSE one level up (Cellar/go/<v>/LICENSE).
  const goLicense = [join(goroot, "LICENSE"), join(goroot, "..", "LICENSE")].find((f) => existsSync(f));
  if (!goLicense) throw new Error(`No Go LICENSE file found in ${goroot} or its parent`);
  section("Go runtime and standard library (BSD-3-Clause)", await readFile(goLicense, "utf8"));
  // Modules compiled into server.wasm.
  const deps = goOut(["list", "-deps", "-f", "{{with .Module}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}", "."], wasmEnv);
  const seen = new Set();
  for (const line of deps.split("\n")) {
    const [path, version, dir] = line.split("\t");
    if (!path || seen.has(path) || path.startsWith("github.com/amitbet/")) continue;
    seen.add(path);
    const license = ["LICENSE", "LICENSE.md", "LICENSE.txt", "COPYING"].map((f) => join(dir, f)).find((f) => existsSync(f));
    if (!license) throw new Error(`No license file found for ${path} in ${dir}`);
    section(`${path} ${version}`, await readFile(license, "utf8"));
  }
  return `${parts.join("\n")}\n`;
}

async function versionNotes() {
  const changes = (await readFile(join(root, "CHANGES.md"), "utf8")).trim();
  return `${changes.replace(/^##[ \t]+Unreleased[ \t]*$/im, `## ${app.version}`)}\n`;
}

