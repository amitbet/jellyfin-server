import { recoverFirefoxSeek } from "./firefox-seek.mjs";
import { createHash } from "node:crypto";
import { runInNewContext } from "node:vm";

// In the 10.11.11 portable build webpack names its module parameter "e".
// hls.js serializes the inner function with toString(), losing that closure.
// Restore the binding only inside the Blob. Recheck on every upstream bump.
export function repairHlsWorker(entries) {
  const chunk = entries.find(e => /^node_modules\.hls\.js\.[a-f0-9]+\.chunk\.js$/.test(e.name));
  if (!chunk) throw Error("Expected the pinned hls.js chunk");
  const original = chunk.data.toString();
  const prefix = "var module={exports:exports};function define";
  if (original.split(prefix).length !== 2 || !original.includes("function t(r){e.exports=")) {
    throw Error("The hls.js bootstrap changed. Recheck whether the worker repair is needed.");
  }
  const source = original.replace(prefix, "var module={exports:exports};var e=module;function define");
  checkWorker(source);
  chunk.data = Buffer.from(source);

  // Keep the webpack runtime and the chunk URL in sync across browser upgrades.
  function refresh(entry) {
    const oldHash = entry.name.match(/\.([a-f0-9]{20})\.chunk\.js$/)[1];
    const hash = createHash("sha256").update(entry.data).digest("hex").slice(0, 20);
    entry.name = entry.name.replace(oldHash, hash);
    replaceOnce("runtime.bundle.js", oldHash, hash);
    return hash;
  }
  function replaceOnce(name, before, after) {
    const entry = entries.find(e => e.name === name);
    const text = entry.data.toString();
    if (text.split(before).length !== 2) throw Error("Unexpected HLS reference in " + name);
    entry.data = Buffer.from(text.replace(before, after));
  }
  const player = entries.find(e => /^htmlVideoPlayer-plugin\.[a-f0-9]+\.chunk\.js$/.test(e.name));
  const attach = "c.attachMedia(e),(0,b.EK)(i,c,e,i.onError,a,o)";
  replaceOnce(player.name, attach, attach + ",(" + recoverFirefoxSeek.toString() + ")(c,e,r)");
  const hash = refresh(chunk) + refresh(player);
  replaceOnce("index.html", 'src="runtime.bundle.js?', 'src="runtime.bundle.js?hls=' + hash + "&amp;v=");
}

// Run the pinned bundle's generated worker in a fresh scope. Testing the
// webpack module itself would leave the missing closure in place.
function checkWorker(source) {
  const prefix = source.match(/new self\.Blob\(\[("[^"]*")\+t\.toString\(\)\+("\)\(true\);")/);
  if (!prefix) throw Error("Unexpected hls.js worker source");
  const factory = source.slice(source.indexOf("function t(r){"), source.lastIndexOf("(!1)"));
  const script = JSON.parse(prefix[1]) + factory + JSON.parse(prefix[2]);
  let reply;
  const self = {
    addEventListener(name, fn) { this[name] = fn; },
    postMessage(message) { reply = message; },
  };
  runInNewContext(script, { self, performance, URL, navigator: { userAgent: "Firefox" } }, { timeout: 3000 });
  self.message({ data: { instanceNo: 1, cmd: "init", typeSupported: {}, id: "main", config: "{}" } });
  if (reply?.event !== "init" || reply.instanceNo !== 1) throw Error("HLS worker did not initialize");
}
