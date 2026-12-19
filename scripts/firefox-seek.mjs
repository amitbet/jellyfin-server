// Serialized into Jellyfin Web's player plugin. Keep this function self-contained.
export function recoverFirefoxSeek(hls, video, source) {
  if (!/Firefox\//.test(navigator.userAgent)) return;
  const url = new URL(source, location.href);
  if (url.origin !== location.origin || !/\/master\.m3u8$/i.test(url.pathname)) return;
  const codecs = url.searchParams.get("VideoCodec")?.toLowerCase().split(",");
  if (!codecs?.includes("h264")) return;

  const events = hls.constructor.Events;
  let timer;
  function buffered(at) {
    const ranges = video.buffered;
    for (let i = 0; i < ranges.length; i++) {
      if (ranges.start(i) <= at && ranges.end(i) > at) return true;
    }
    return false;
  }
  function cleanup() {
    clearTimeout(timer);
    hls.off(events.FRAG_BUFFERED, check);
    hls.off(events.DESTROYING, cleanup);
  }
  function showRetry() {
    const container = video.parentElement;
    if (!container) return;
    const spinner = document.createElement("div");
    spinner.className = "firefoxSeekSpinner";
    spinner.setAttribute("role", "status");
    spinner.setAttribute("aria-label", "Resuming playback");
    spinner.style.cssText = "position:absolute;inset:0;margin:auto;width:40px;height:40px;border:4px solid #ffffff55;border-top-color:#00a4dc;border-radius:50%;pointer-events:none;z-index:10;box-shadow:0 0 8px #0006";
    container.appendChild(spinner);
    spinner.animate([{ transform: "rotate(0deg)" }, { transform: "rotate(360deg)" }], { duration: 800, iterations: Infinity });
    const timeout = setTimeout(hide, 30000);
    function hide() {
      clearTimeout(timeout);
      video.removeEventListener("playing", hide);
      video.removeEventListener("error", hide);
      hls.off(events.DESTROYING, hide);
      hls.off(events.ERROR, failed);
      spinner.remove();
    }
    function failed(_, data) { if (data.fatal) hide(); }
    video.addEventListener("playing", hide);
    video.addEventListener("error", hide);
    hls.on(events.DESTROYING, hide);
    hls.on(events.ERROR, failed);
    return hide;
  }
  function check(_, { frag }) {
    // Firefox can accept a CRA fragment without exposing any playable
    // samples. A network delay alone must never trigger another encode.
    if (timer || frag.type !== "main" || !(frag.sn >= 0) || video.readyState >= 2) return;
    if (!/^(hvc1|hev1)/i.test(hls.levels[frag.level]?.videoCodec)) return;
    const now = video.currentTime;
    const target = now || hls.config.startPosition;
    if (!(target > 0) || target < frag.start - 0.25 || target > frag.start + frag.duration + 0.25 || buffered(target)) return;
    timer = setTimeout(() => {
      timer = undefined;
      if (hls.media !== video || video.readyState >= 2 || video.error || buffered(target) ||
          (video.currentTime !== now && Math.abs(video.currentTime - target) > 0.25)) return;
      cleanup();
      url.searchParams.set("VideoCodec", "h264");
      url.searchParams.set("AllowVideoStreamCopy", "false");
      url.searchParams.set("FirefoxSeekRetry", "true");
      // The Web player caps high-bandwidth clients at six seconds.
      // Let the encoder build a reserve while playback is running.
      hls.config.maxBufferLength = Math.max(30, hls.config.maxBufferLength);
      hls.config.maxMaxBufferLength = Math.max(30, hls.config.maxMaxBufferLength);
      hls.config.startPosition = target;
      console.info("Firefox could not buffer the HEVC seek. Retrying in H.264 at", target);
      const hide = showRetry();
      try {
        hls.loadSource(url.href);
      } catch (error) {
        hide?.();
        throw error;
      }
    }, 1500);
  }
  hls.on(events.FRAG_BUFFERED, check);
  hls.on(events.DESTROYING, cleanup);
}
