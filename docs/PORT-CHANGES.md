# Go port changelog

Use this log when reviewing a new C# release. The headings are **Go port
versions**. The starting reference is Jellyfin **v10.11.11** (`1fbd8739`).
See [release notes](../CHANGES.md) for user-facing changes and the
[porting guide](PORTING.md) for package ownership and runtime limits.

For each upstream change, search below for the C# class or feature. Compare
the behavior with the linked Go implementation and check the cases listed
here. If upstream solves the same problem, record which local workaround
can be retired and what still depends on the host.

## 0.1.13

- **Firefox retry buffering** — The [Web retry](../scripts/firefox-seek.mjs) shows a spinner until playback resumes and increases the six-second buffer cap for that retry. The [HLS handler](../server/media/hls.go) releases the old audio job for the same device, item and session. Check a Firefox open-GOP resume and confirm the spinner clears on playing or cancellation and other sessions keep running.

## 0.1.12

- **Firefox HEVC resume** — Firefox can accept an open-GOP HEVC fragment without buffering the requested time. The [Web player hook](../scripts/firefox-seek.mjs) retries once with H.264 after a completed fragment leaves the target unplayable. Check startup, seek and resume in Firefox with open and closed GOPs. Only stalled seeks should switch codecs. Remove this workaround when upstream handles the empty buffer.

## 0.1.11

- **Web HLS startup** — The 10.11.11 portable web bundle loses its webpack module binding inside the hls.js Blob worker. The [packaging repair](../scripts/hls-worker.mjs) restores the binding and updates the chunk and runtime URLs. Building a fresh web archive checks the worker init reply in an isolated scope. On an upstream update, remove the repair if the unmodified worker passes this check. The server API is unchanged.

## 0.1.10

- **Item details and artwork** — `DtoService.AttachPeople`, `ImageProcessor`.
  [Item DTOs](../server/library/dto.go) batch cast and crew lookups.
  [Image handling](../server/media/images.go) selects smaller TMDb assets
  and skips redundant conversions. Check that people stay in order and
  cached thumbnails never replace larger views.

- **Concurrent artwork reads** — DynApp Agent runs the [item image routes](../server/app/app.go)
  on isolated Wasm workers. [Request handling](../server/jf/ctx.go) refreshes
  network policy on every worker call. Check `TestIsolatedReadNetworkPolicy`
  and verify playback stays responsive while multiple posters load.

## 0.1.9

- **Persistent seek indexes** — [scan scheduling](../server/library/scan/keyframes.go)
  asks the agent to index keyframes during scans. Verify an unchanged source
  reuses its index and older agents still select a working playback path.

## 0.1.8

- **Track selection** — [HLS routing](../server/media/streaming.go) passes
  selected MKV track indexes to the agent. Check multi-track HEVC playback
  with external subtitles and incompatible codecs.

## 0.1.7

- **Audio conversion** — [HLS playlists](../server/media/hls.go) preserve
  compatible video when audio needs conversion. Check seeking at source
  keyframes and fallback on older agents.

## 0.1.6

- **Hebrew subtitles** — `SubtitleController`, `SubtitleEncoder`.
  [Subtitle decoding](../server/media/subtitles.go) falls back to Windows-1255
  for Hebrew tracks. Check both direct delivery and WebVTT conversion with
  legacy text and valid UTF-8.

## 0.1.5

- **Native HLS** — `DynamicHlsController`, `DynamicHlsPlaylistGenerator`.
  [Playlist generation](../server/media/hls.go) uses the agent's source
  keyframes for compatible H.264/AAC files. Check seeking across irregular
  intervals, the last fragment and FFmpeg fallback on older agents or
  incompatible media. See `TestNativeHLSPlaylistAndSeek`.

## 0.1.4

- **Stopping playback** — `TranscodeManager`, `HlsSegmentController`.
  [Job tracking](../server/media/jobs.go) matches device and item when Web
  omits the play session ID. Check that late segments cannot restart a
  stopped encoder and another session keeps playing. See
  `TestPlaybackExitStopsOnlyMatchingEncoders`.

## 0.1.3

- **Poster preparation** — `ImageController`, `ImageProcessor`.
  [Artwork processing](../server/media/imagecache.go) prepares 400×600 movie
  posters on the isolated worker. Check local and remote artwork, batched
  lookups and browser caching when the image tag changes.

## 0.1.2

- **Playback priority** — `SessionManager`, `TaskManager`.
  [Session state](../server/jf/sessions.go) lets the jobs worker defer
  scans, metadata and artwork during playback. Check that maintenance
  continues and deferred work resumes on pause, stop or one minute without
  updates. See [the scheduling test](../server/jf/playback_jobs_test.go).

## 0.1.1

- **Missing artwork** — `LibraryManager.ValidateMediaLibrary`, TMDb providers.
  [Regular scans](../server/library/scan/) retry missing posters and frame
  grabs. Check empty language-filtered results, default poster fallback
  and availability of full-size images after grid previews are cached.

## 0.1.0 — Jellyfin v10.11.11 baseline

- **Client compatibility** — REST, WebSockets and bundled Jellyfin Web target
  10.11.11. Review [unsupported features](../README.md#limits) before
  adopting new endpoints. Media roots are read-only and long scans resume
  from SQLite queues across Wasm calls.
- **Authentication and access** — `SessionManager`, `QuickConnectManager`.
  Preserve the [access rules](../README.md#security) for setup, library
  visibility, streams and uploads. [Password hashing](../server/jf/pbkdf2.go)
  verifies host support before using it and retains a guest fallback.
- **HLS timing** — `DynamicHlsPlaylistGenerator`, `SubtitleEncoder`.
  Check FFmpeg playlists for a trailing segment under 0.5 seconds that
  the encoder never writes. Keep MPEG-TS WebVTT timing aligned with
  the host's FFmpeg arguments (`MPEGTS:900000`).
- **Image storage** — `ImageProcessor`. The [blob cache](../server/media/imagecache.go)
  buckets output sizes and evicts least recently used images to stay within
  the shared quota. Check storage growth when adding new output variants.
