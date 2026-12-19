// Smoke test against the native dev server. Builds server/cmd/devserver
// (unless JELLYFIN_URL points at a running server), completes the startup
// wizard, signs in, calls core endpoints, checks the WebSocket and, with
// --media, runs the library flow: add a Movies and/or Shows library for the
// matching subfolders, wait for the scan, then check UserViews, Items,
// PlaybackInfo, a Range request, an image and one HLS segment.
//
//   node scripts/smoke.mjs [--media <dir>] [--web <jellyfin-web dir>] [--timeout <s>]
//
// Exits 0 on success and 1 on failure, within --timeout seconds (default 90).
import { execFileSync, spawn } from "node:child_process";
import { existsSync, mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const argv = process.argv.slice(2);
const opt = (name) => {
  const i = argv.indexOf(name);
  return i >= 0 ? argv[i + 1] : undefined;
};
const media = opt("--media") && resolve(opt("--media"));
const web = opt("--web") && resolve(opt("--web"));
const timeoutSec = Number(opt("--timeout") ?? 90);

let child;
let work;
function cleanup() {
  if (child && child.exitCode === null) child.kill("SIGKILL");
  child = undefined;
  if (work) rmSync(work, { recursive: true, force: true });
  work = undefined;
}
function finish(code, message) {
  if (message) (code ? console.error : console.log)(message);
  cleanup();
  process.exit(code);
}
// A hard deadline: whatever hangs (server, fetch, WebSocket), the script ends.
setTimeout(() => finish(1, `smoke test FAILED: timed out after ${timeoutSec}s`), timeoutSec * 1000).unref();
for (const sig of ["SIGINT", "SIGTERM"]) process.on(sig, () => finish(1, `interrupted (${sig})`));

let base = process.env.JELLYFIN_URL;
if (!base) {
  work = mkdtempSync(join(tmpdir(), "jellyfin-smoke-"));
  // Build first and run the binary directly: `go run` leaves its child
  // running when the go process is killed, which kept this script alive.
  const bin = join(work, "devserver");
  console.log("building dev server…");
  execFileSync("go", ["build", "-o", bin, "./cmd/devserver"], {
    cwd: join(root, "server"),
    env: { ...process.env, GOWORK: "off" },
    stdio: "inherit",
  });
  const port = 18000 + Math.floor(Math.random() * 1000);
  base = `http://127.0.0.1:${port}`;
  const args = ["-addr", `127.0.0.1:${port}`, "-data", join(work, "data")];
  if (media) args.push("-media", media);
  if (web) args.push("-web", web);
  child = spawn(bin, args, { stdio: ["ignore", "inherit", "inherit"] });
  child.on("exit", (code, sig) => {
    if (child) finish(1, `dev server exited early (${code ?? sig})`);
  });
}

const device = `smoke-${Date.now()}`;
let token = "";
let userId = "";
const header = () =>
  `MediaBrowser Client="Smoke", Device="Node", DeviceId="${device}", Version="12.4.0"` + (token ? `, Token="${token}"` : "");

async function request(method, path, { body, headers = {}, expect = [200] } = {}) {
  const res = await fetch(base + path, {
    method,
    redirect: "manual",
    headers: { Authorization: header(), ...(body ? { "Content-Type": "application/json" } : {}), ...headers },
    body: body ? JSON.stringify(body) : undefined,
    signal: AbortSignal.timeout(20000),
  });
  const buf = Buffer.from(await res.arrayBuffer());
  if (!expect.includes(res.status)) {
    throw new Error(`${method} ${path}: ${res.status} (want ${expect.join("/")}) ${buf.toString("utf8", 0, 300)}`);
  }
  console.log(`ok ${method} ${path} ${res.status}${buf.length ? ` ${buf.length}B` : ""}`);
  return { res, buf };
}
async function call(method, path, body, expect = 200) {
  const { buf } = await request(method, path, { body, expect: [expect] });
  return buf.length ? JSON.parse(buf.toString("utf8")) : null;
}
function check(cond, what) {
  if (!cond) throw new Error(`check failed: ${what}`);
  console.log(`ok ${what}`);
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function waitUp() {
  for (let i = 0; i < 120; i++) {
    try {
      const r = await fetch(`${base}/System/Ping`, { signal: AbortSignal.timeout(2000) });
      if (r.ok) return;
    } catch {}
    await sleep(250);
  }
  throw new Error("server did not start");
}

async function core() {
  const pub = await call("GET", "/System/Info/Public");
  if (pub.Version !== "12.4.0") throw new Error(`Unexpected server version ${pub.Version}`);
  if (!pub.StartupWizardCompleted) {
    await call("GET", "/Startup/User");
    await call("POST", "/Startup/Configuration", { UICulture: "en-US", MetadataCountryCode: "US", PreferredMetadataLanguage: "en" }, 204);
    await call("POST", "/Startup/User", { Name: "admin", Password: "smoke" }, 204);
    await call("POST", "/Startup/RemoteAccess", { EnableRemoteAccess: true }, 204);
    await call("POST", "/Startup/Complete", null, 204);
  }
  const auth = await call("POST", "/Users/AuthenticateByName", { Username: "admin", Pw: "smoke" });
  token = auth.AccessToken;
  userId = auth.User.Id;
  await call("GET", "/Users/Me");
  await call("GET", "/System/Info");
  await call("GET", "/System/Configuration");
  await call("GET", "/Localization/Cultures");
  await call("GET", "/Localization/ParentalRatings");
  await call("GET", "/Branding/Configuration");
  await call("GET", "/DisplayPreferences/usersettings?client=emby");
  await call("POST", "/Sessions/Capabilities/Full", { PlayableMediaTypes: ["Video", "Audio"], SupportsMediaControl: true }, 204);
  await call("GET", "/Sessions");
  await call("GET", "/ScheduledTasks");
  await call("GET", "/Environment/Drives");

  const ws = new WebSocket(`${base.replace("http", "ws")}/socket?ApiKey=${token}&deviceId=${device}`);
  try {
    await new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error("no ForceKeepAlive within 5s")), 5000);
      ws.onmessage = (e) => {
        const m = JSON.parse(e.data);
        if (m.MessageType === "ForceKeepAlive") {
          clearTimeout(timer);
          console.log("ok WebSocket ForceKeepAlive");
          resolve();
        }
      };
      ws.onerror = () => {
        clearTimeout(timer);
        reject(new Error("WebSocket failed"));
      };
    });
  } finally {
    ws.close();
  }
  if (web) {
    await request("GET", "/web/");
    const { buf } = await request("GET", "/web/main.jellyfin.bundle.js");
    check(buf.includes(pub.Version), "web bundle matches the server version");
  }
}

// Library folders under --media: Movies → movies, TV/Shows/Series → tvshows.
function librariesFor(dir) {
  const kinds = { movies: "movies", movie: "movies", films: "movies", tv: "tvshows", shows: "tvshows", series: "tvshows", "tv shows": "tvshows" };
  const out = [];
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const type = e.isDirectory() && kinds[e.name.toLowerCase()];
    if (type) out.push({ name: e.name, type, path: join(dir, e.name) });
  }
  if (!out.length) out.push({ name: "Media", type: "movies", path: dir });
  return out;
}

async function library() {
  const libs = librariesFor(media);
  for (const lib of libs) {
    const q = new URLSearchParams({ name: lib.name, collectionType: lib.type, refreshLibrary: "true" });
    q.append("paths", lib.path);
    await call("POST", `/Library/VirtualFolders?${q}`, { LibraryOptions: { EnableRealtimeMonitor: false, EnableTrickplayImageExtraction: true } }, 204);
  }
  // Wait for the scan: VirtualFolders RefreshStatus goes back to Idle and
  // the library has items.
  const deadline = Date.now() + 45000;
  let folders;
  for (;;) {
    folders = await fetch(`${base}/Library/VirtualFolders`, { headers: { Authorization: header() } }).then((r) => r.json());
    const idle = folders.every((f) => (f.RefreshStatus ?? "Idle") === "Idle");
    const counts = await fetch(`${base}/Items/Counts`, { headers: { Authorization: header() } }).then((r) => r.json());
    if (idle && counts.MovieCount + counts.EpisodeCount > 0) {
      console.log(`ok scan finished: ${counts.MovieCount} movies, ${counts.SeriesCount} series, ${counts.EpisodeCount} episodes`);
      break;
    }
    if (Date.now() > deadline) throw new Error(`scan did not finish: ${JSON.stringify(folders.map((f) => [f.Name, f.RefreshStatus, f.RefreshProgress]))}`);
    await sleep(500);
  }
  check(folders.length === libs.length, `${libs.length} virtual folders`);

  const views = await call("GET", `/UserViews?userId=${userId}`);
  check(views.Items.length === libs.length, `UserViews lists ${libs.length} libraries`);

  const items = await call(
    "GET",
    `/Items?userId=${userId}&recursive=true&includeItemTypes=Movie,Episode&fields=MediaSources,Path,Trickplay&sortBy=SortName`,
  );
  check(items.TotalRecordCount > 0 && items.Items.length > 0, "Items returns videos");
  for (const it of items.Items) {
    const mediaSources = it.MediaSources ?? [];
    check(mediaSources.length > 0 && mediaSources[0].MediaStreams?.length > 0, `${it.Type} "${it.Name}" has media streams`);
  }
  const preview = items.Items.find(it => it.Trickplay?.[it.Id]);
  if (preview) {
    const width = Object.keys(preview.Trickplay[preview.Id])[0];
    const root = `/Videos/${preview.Id}/Trickplay/${width}`;
    const tiles = await request("GET", `${root}/tiles.m3u8`);
    check(tiles.buf.includes("#EXT-X-TILES:") && tiles.buf.includes("0.jpg?"), "trickplay playlist");
    const frame = await request("GET", `${root}/0.jpg`);
    check(frame.buf[0] === 0xff && frame.buf[1] === 0xd8, "trickplay JPEG");
  }
  await call("GET", `/Items/${items.Items[0].Id}?userId=${userId}`);
  await call("GET", `/Users/${userId}/Items/Latest?limit=16`);
  await call("GET", `/Users/${userId}/Items/Resume?limit=12&mediaTypes=Video`);
  await call("GET", `/Shows/NextUp?userId=${userId}&limit=24`);

  // PlaybackInfo with a browser-like profile: mp4/h264/aac direct play,
  // everything else HLS.
  const profile = {
    MaxStreamingBitrate: 120000000,
    DirectPlayProfiles: [{ Container: "mp4,m4v", Type: "Video", VideoCodec: "h264", AudioCodec: "aac,mp3" }],
    TranscodingProfiles: [
      { Container: "ts", Type: "Video", AudioCodec: "aac", VideoCodec: "h264", Context: "Streaming", Protocol: "hls", MaxAudioChannels: "2", MinSegments: "1", BreakOnNonKeyFrames: true },
    ],
    ContainerProfiles: [],
    CodecProfiles: [],
    SubtitleProfiles: [{ Format: "vtt", Method: "External" }],
  };
  let sawRange = false;
  let sawHls = false;
  for (const it of items.Items) {
    const pi = await call("POST", `/Items/${it.Id}/PlaybackInfo?userId=${userId}&autoOpenLiveStream=true`, { DeviceProfile: profile, UserId: userId });
    const src = pi.MediaSources?.[0];
    check(src && pi.PlaySessionId, `PlaybackInfo for "${it.Name}"`);
    if (src.SupportsDirectPlay && !sawRange) {
      const { res, buf } = await request("GET", `/Videos/${it.Id}/stream?static=true&mediaSourceId=${src.Id}`, {
        headers: { Range: "bytes=0-1023" },
        expect: [206],
      });
      check(buf.length === 1024 && /^bytes 0-1023\//.test(res.headers.get("content-range") ?? ""), `Range request on "${it.Name}"`);
      sawRange = true;
    }
    if (src.TranscodingUrl && !sawHls) {
      const { buf: master } = await request("GET", src.TranscodingUrl);
      const variant = master.toString().split("\n").find((l) => l && !l.startsWith("#"));
      check(variant, "HLS master playlist has a variant");
      const variantUrl = new URL(variant, base + src.TranscodingUrl);
      const { buf: main } = await request("GET", variantUrl.pathname + variantUrl.search);
      const segment = main.toString().split("\n").find((l) => l && !l.startsWith("#"));
      check(segment, "HLS media playlist has a segment");
      const segUrl = new URL(segment, variantUrl);
      const { buf: seg } = await request("GET", segUrl.pathname + segUrl.search);
      check(seg.length > 1000 && seg[0] === 0x47, `HLS segment is MPEG-TS (${seg.length}B)`);
      sawHls = true;
    }
    // Videos without local art get one from the screen grabber.
    check(it.ImageTags?.Primary, `"${it.Name}" has a Primary image tag`);
    const { res, buf } = await request("GET", `/Items/${it.Id}/Images/Primary?fillWidth=300&quality=90&tag=${it.ImageTags.Primary}`);
    check(buf.length > 100 && /^image\//.test(res.headers.get("content-type") ?? ""), `Primary image for "${it.Name}"`);
  }
  check(sawRange && sawHls, "direct play (Range) and HLS both checked");

  // Next Up: empty until something is played, then the following episode.
  const episodes = items.Items.filter((it) => it.Type === "Episode").sort((a, b) => (a.ParentIndexNumber - b.ParentIndexNumber) || (a.IndexNumber - b.IndexNumber));
  if (episodes.length >= 2) {
    const before = await call("GET", `/Shows/NextUp?userId=${userId}&enableTotalRecordCount=false`);
    check(before.Items.length === 0, "Next Up is empty before anything is played");
    await call("POST", `/UserPlayedItems/${episodes[0].Id}?userId=${userId}`);
    const after = await call("GET", `/Shows/NextUp?userId=${userId}&enableTotalRecordCount=false&enableResumable=false`);
    check(after.Items[0]?.Id === episodes[1].Id, `Next Up shows "${episodes[1].Name}" after "${episodes[0].Name}" is played`);
  }
}

try {
  await waitUp();
  await core();
  if (media) await library();
  finish(0, "smoke test passed");
} catch (e) {
  finish(1, `smoke test FAILED: ${e.message}`);
}
