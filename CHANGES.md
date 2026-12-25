# Changelog

## Unreleased

- Read EPUB and comic files much faster during library scans.
- Libraries and item lists load about twice as fast.

## 0.2.1

- Scan All Libraries now shows that a scan is running as soon as the server queues it, even for scans that finish in one batch.

## 0.2.0

- Automatically generate My Media library covers from artwork in each library. Uploaded covers take priority.
- Upgrade the server API target and bundled Jellyfin Web to 12.4. The server reports 12.4.0.
- Legacy authorization is disabled on upgrade. Older clients that send `api_key` or Emby headers may need an update or an administrator to enable legacy authorization again.
- Filter by audio and subtitle language, see collections on item pages, and insert tracks at a chosen playlist position. TMDb refreshes now retain the original language of movies and shows.
- Browse people by library and name, filter and sort dashboard activity, and sign out multiple devices together.
- Recalculate parental ratings on upgrade with updated country rules, including minimum ages and multiple ratings separated by a slash.
- Read EPUB and comic metadata and covers, PDF page counts, and audiobook chapters. Refresh existing books to pick up metadata.
- Group alternate files for the same episode after scanning. Resume the version you were watching and keep tracks specific to that file.
- Load large playlists and collections in pages and preserve duplicate playlist entries during upgrade. Improve resume queries and library counts.
- Keep library preferences and restrictions when renaming folders, revoke access for blocked devices, and respect forced-only subtitle settings.
- Optionally enable ListenBrainz recommendations for artists in a music library. This sends a MusicBrainz artist ID and requires internet providers to be enabled.
- Watch together using SyncPlay groups, shared queues, pause, seek and synchronized starts. Switching accounts clears group membership on that device.
- Add local M3U playlists and XMLTV guides for Live TV. Authorized players open HTTP or HTTPS channels directly. Only use stream URLs you can share with viewers.
- Enable trickplay in a video library for on-demand seek previews using the host's FFmpeg.

## 0.1.13

- Show a spinner while Firefox switches to H.264, stop the previous audio conversion and allow up to 30 seconds of video to buffer ahead during playback.

## 0.1.12

- In Firefox, retry a stalled HEVC seek in H.264 at the same position. Keep HEVC when the browser buffers the requested video normally.

## 0.1.11

- Fix the black screen and persistent loading spinner when Jellyfin Web starts HLS playback or resumes a movie.

## 0.1.10

- Load cast and crew in batches on item pages. Fetch smaller TMDb portraits, posters and backdrops when they fit the requested size, and skip unnecessary image conversions.
- Load up to three item images at once on supported DynApp Agents so artwork downloads can run alongside playback requests.

## 0.1.9

- Schedule persistent keyframe indexing in the background during library scans with agent 0.1.146 or newer. Unchanged files reuse their indexes. HLS logs show stream selection, channel limits and the reason for conversion.

## 0.1.8

- Select video and audio tracks by stream index for native MKV playback, including compatible HEVC Main 10 and multichannel AAC. Keep separate subtitle tracks available and fall back to FFmpeg for incompatible media.

## 0.1.7

- Preserve compatible H.264 and HEVC video when converting audio to AAC for fragmented MP4 playback. Seek using the original video keyframes. Older agents use the existing full transcode.

## 0.1.6

- Display Windows-1255 subtitles marked as Hebrew correctly in both direct playback and WebVTT conversion.

## 0.1.5

- Stream compatible H.264/AAC files as fragmented MP4 directly through the Go agent. Playlists follow source keyframes, including irregular intervals and the final segment. Older agents and files that need conversion use FFmpeg.

## 0.1.4

- Stop playback encoders when Jellyfin Web omits the play session ID, using the device and item to match the stream. Ignore late segment requests for stopped sessions and log encoder cleanup.

## 0.1.3

- Prepare 400×600 Jellyfin Web movie posters in the background, including local artwork, to reduce delays while browsing and playing videos.
- Batch movie folder lookups, fetch image metadata in one query and keep tagged posters fresh in the browser cache.

## 0.1.2

- Give playback priority over library scans, metadata lookups and artwork processing. Background work resumes after pause, stop or a minute without playback updates.
- Generate image placeholders in the background to keep the request worker available for video segments.
- Show playback method and encoder settings in the server log.

## 0.1.1

- Retry missing movie posters and frame grabs during regular library scans. Use TMDb's default poster when the language-filtered list is empty.
- Cache smaller TMDb posters in the background for movie grids and keep full-resolution images available for larger views.

## 0.1.0

- Password hashing (PBKDF2-SHA512) runs on the host through `host.crypto.pbkdf2` with
  `hash: "SHA-512"` after a one-time known-answer check: sign-in and password changes drop from
  ~2.7 s of serialized guest CPU to ~0.1 s. Older agents fall back to hashing in the guest.
- fMP4/TS HLS playlists fold a final segment shorter than 0.5 s into the previous one. ffmpeg cuts
  only on video key frames and never writes that tail (container audio a few ms past the last
  frame), so the request for it failed and jellyfin-web stopped with a playback error at the end.
- Security fixes (see README "Security"): wizard token revocation and LAN-only wizard access before
  setup, library visibility for items opened by id and Ids queries, stream access needs a token or
  an authorized play session, raster-only image uploads and text-only subtitle uploads with
  nosniff/sandbox headers, a bounded image cache and a single bitrate-test blob,
  EnableRemoteAccess/RemoteIPFilter enforcement, sign-in throttling, the last administrator is never
  locked out plus an owner recovery route, playlist visibility, route permission policies,
  Quick Connect code collisions and per-address limits, a regex step budget, generic 5xx errors and
  a validated splash screen location.
- HLS WebVTT time map back to upstream's MPEGTS:900000 for MPEG-TS segments (the agent now uses
  upstream's ffmpeg HLS arguments); the dev server's HLS uses the agent's arguments.
- First release: a Go port of the Jellyfin 10.11.11 server API that runs as a DynApp hosted Wasm server.
- Startup wizard, users, sign-in (passwords, API keys, Quick Connect), sessions, devices, display
  preferences, server and named configuration, branding, localization, activity log, scheduled tasks
  and the WebSocket (/socket) with keep-alive and live session updates.
- Ships the Jellyfin web client 10.11.11 at /web/, unmodified except that the CJK Noto Sans font
  files are left out to fit Dyner's package size limit; Chinese, Japanese and Korean text uses
  system fonts.
