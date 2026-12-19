import assert from "node:assert/strict";
import { test } from "node:test";
import { runInNewContext } from "node:vm";
import { recoverFirefoxSeek } from "./firefox-seek.mjs";

function player(userAgent = "Firefox/162") {
  const callbacks = new Map();
  const video = { currentTime: 0, readyState: 1, buffered: { length: 0 } };
  const location = new URL("http://localhost/web/");
  let pending;
  const listeners = new Map();
  const spinner = {
    style: {}, setAttribute() {}, animate() {},
    remove() { this.visible = false; },
  };
  video.parentElement = { appendChild(el) { el.visible = true; } };
  video.addEventListener = (name, handler) => listeners.set(name, handler);
  video.removeEventListener = name => listeners.delete(name);
  const install = runInNewContext("(" + recoverFirefoxSeek.toString() + ")", {
    navigator: { userAgent }, URL, location, document: { createElement: () => spinner },
    setTimeout(callback) { pending = callback; return 1; },
    clearTimeout() { pending = undefined; },
  });
  const requests = [];
  const hls = {
    constructor: { Events: { FRAG_BUFFERED: "buffered", DESTROYING: "destroy", ERROR: "error" } },
    config: { startPosition: 68, maxBufferLength: 6, maxMaxBufferLength: 6 }, media: video, levels: [{ videoCodec: "hvc1.2.4.L120.B0" }],
    on(name, handler) { callbacks.set(name, handler); },
    off(name) { callbacks.delete(name); },
    loadSource(url) { requests.push(new URL(url)); },
  };
  install(hls, video, "/videos/test/master.m3u8?VideoCodec=hevc,h264&AudioStreamIndex=2");
  return {
    video, hls, requests, spinner, listeners,
    complete(start = 62) { callbacks.get("buffered")?.(null, { frag: { type: "main", level: 0, sn: 6, start, duration: 10 } }); },
    destroy() { callbacks.get("destroy")?.(); },
    tick() { const fn = pending; pending = undefined; fn?.(); },
  };
}

test("retry a stalled Firefox seek once and retain the playback position and track", () => {
  const p = player();
  p.video.currentTime = 125;
  p.complete(120);
  p.tick();
  p.complete(120);
  p.tick();
  assert.equal(p.requests.length, 1);
  assert.equal(p.hls.config.startPosition, 125);
  assert.equal(p.hls.config.maxBufferLength, 30);
  assert.equal(p.hls.config.maxMaxBufferLength, 30);
  assert.equal(p.requests[0].searchParams.get("FirefoxSeekRetry"), "true");
  assert.equal(p.requests[0].searchParams.get("AudioStreamIndex"), "2");
  assert.equal(p.requests[0].searchParams.get("VideoCodec"), "h264");
  assert.equal(p.requests[0].searchParams.get("AllowVideoStreamCopy"), "false");
});

test("keep healthy, unrelated, canceled and non-Firefox sessions on their original route", () => {
  for (const change of ["playing", "buffered", "seek", "destroy", "other", "chrome", "avc"]) {
    const p = player(change === "chrome" ? "Chrome/140" : undefined);
    if (change === "avc") p.hls.levels[0].videoCodec = "avc1.640033";
    p.complete(change === "other" ? 80 : 62);
    if (change === "playing") p.video.readyState = 4;
    if (change === "buffered") p.video.buffered = { length: 1, start: () => 62, end: () => 72 };
    if (change === "seek") p.video.currentTime = 90;
    if (change === "destroy") p.destroy();
    p.tick();
    assert.equal(p.requests.length, 0, change);
  }
});

test("show the spinner for exactly the lifetime of the retry", () => {
  for (const end of ["playing", "error", "destroy", "timeout"]) {
    const p = player();
    p.complete();
    p.tick();
    assert.equal(p.spinner.visible, true);
    if (end === "destroy") p.destroy();
    else if (end === "timeout") p.tick();
    else p.listeners.get(end)();
    assert.equal(p.spinner.visible, false);
    assert.equal(p.listeners.size, 0);
  }
});
