# Go port changelog

Use this log when reviewing a new C# release. The headings are **Go port
versions**. The starting reference is Jellyfin **v10.11.11** (`1fbd8739`).
See [release notes](../CHANGES.md) for user-facing changes and the
[porting guide](PORTING.md) for package ownership and runtime limits.

For each upstream change, search below for the C# class or feature. Compare
the behavior with the linked Go implementation and check the cases listed
here. If upstream solves the same problem, record which local workaround
can be retired and what still depends on the host.

## Unreleased

- **Native hashing and unzip** — Item ids (MD5), encoder job ids (SHA-1) and
  EPUB/CBZ entries use the agent through `wasmserver/native` (capability
  `native.v1`), with the same results as the C# classes. File reads arrive
  as raw bytes instead of base64. [Password hashing](../server/jf/pbkdf2.go)
  no longer probes for agents without SHA-512 support. Covered by the item
  id facts and TestPBKDF2SHA512Host.
- **Binary database rows** — `jf.QueryRows` receives rows as binary frames
  instead of JSON through the updated `wasmserver`; no query changed. Item
  lists take less than half the time with the same responses.
- **Batched media sources** — A page of items reads its streams, attachments,
  segments, lyrics and remembered tracks with a few queries through
  [MediaBatch](../server/library/mediabatch.go) instead of about four per
  item. Alternate versions outside the page are still read one by one.
  TestMediaBatchMatchesSingleItems compares pages with single items.

## 0.2.1

- **Scan All Libraries** — [RequestScan](../server/library/scan/scan.go)
  records RefreshMediaLibraryTask progress when it queues work. Jellyfin Web
  refetches ScheduledTasks immediately, before the isolated DynApp worker
  may start. A single batch could previously finish without reporting Running.
  [TestScanAllLibrariesTask](../server/library/scan/scan_test.go) checks the
  empty case, initial progress, discovery in two libraries and completion.

## 0.2.0

### Jellyfin v12.4 baseline

- **Browser playback** — Retain the 0.1.11–0.1.13 Firefox and worker fixes
  with the v12.4 portable player. Update the [player attachment match](../scripts/hls-worker.mjs)
  for its new webpack binding and invalidate the old package cache.
  Run `npm test` for seek recovery and the worker initialization check
  during a fresh web build.

The following ports use [v12.4](https://github.com/jellyfin/jellyfin/tree/83d0d0e7f76e23e2e085c8ff67d28b772d35967d) as their reference.

- **Library artwork** — Port CollectionFolderImageProvider and StripCollageBuilder
  in the [library artwork job](../server/media/libraryart.go). Use one backdrop
  or a cover from the library, darken it and center the library name on a
  960×540 Primary image. The job backfills existing libraries, rotates generated
  covers after seven days and preserves uploaded images. Use local artwork,
  blobs or bounded TMDb previews, with album art as a fallback for music
  libraries that lack artist artwork. Store JPEGs in the host blob store.
  The web label displays names the guest's bundled font cannot render.
  Run TestLibraryArtwork for library scoping, the DTO and image route,
  backdrop selection, rotation and custom image preservation.
- **SyncPlay** — [SyncPlayManager and Group](../server/api/syncplay.go)
  store session membership and deadlines in SQLite for the isolated job
  worker. [PlayQueueManager and GroupStates](../server/api/syncqueue.go)
  coordinate WebSocket commands, queue edits, buffering, drift correction
  and the 30-second wait timeout (v12.4, #17938). Limit queues to 1,000
  entries to bound guest memory. [Session updates](../server/jf/sessions.go)
  prevent membership passing to a new account on the same device. Run
  [TestSyncPlaySessions, TestSyncPlayQueueEdits and TestSyncPlayTimeoutAndAccountSwitch](../server/app/syncplay_test.go).
- **Live TV** — [M3UTunerHost and XmlTvListingsProvider](../server/library/livetv_import.go)
  import approved local files up to 8 MiB each. [LiveTvController](../server/library/api_livetv.go)
  serves programme listings and checks current ratings before handing out a
  channel URL. The host lacks network tuner and recording facilities, so
  authorized clients open HTTP(S) streams directly. Verify provider removal,
  invalid import rollback and blocked playback in [TestLiveTVGuideAndAccess](../server/app/livetv_test.go).
- **Trickplay** — [TrickplayManager and TrickplayController](../server/media/trickplay.go)
  publish visible video versions and image playlists through
  [DynamicHlsHelper](../server/media/hls.go). Use one JPEG per tile because
  the host extracts one frame per call and media folders are read-only.
  Limit widths to 1,280 pixels and playlists to 20,000 frames. Run the
  [smoke test](../scripts/smoke.mjs) with local video and verify both
  the trickplay playlist and JPEG checks appear.
- **Parental ratings** — Use the v12.4 [rating tables](../server/jf/locdata/Ratings)
  and [LocalizationManager](../server/jf/localization.go) to interpret country
  prefixes, minimum ages and slash-separated ratings. [MigrateRatingLevels](../server/library/schema.go)
  updates existing scores while retaining custom overrides and inherited values
  on unrated descendants. Check TestRatingScore and TestRatingLevelsUpgrade.
- **Books and audio** — [Book scanning](../server/library/scan/books.go) and
  [metadata](../server/library/scan/book_metadata.go) port EpubProvider,
  ComicProvider and ProbeProvider. Read OPF, ComicInfo and ComicBookInfo,
  embedded art and PDF page counts through read-only host files. Bound reads
  and store covers in blobs. Large or encrypted archives may lack metadata.
  [Probe normalization](../server/metadata/probing/normalizer.go) retains
  audiobook chapters. Run TestBookNames and TestBookScan. Building the
  sevenzip decoder requires Go 1.25.
- **Versions** — [Episode grouping](../server/naming/video.go) and
  [scan reconciliation](../server/library/scan/scan.go) keep alternate
  episodes as independent files. [Playback](../server/library/api_playstate.go)
  and [resume queries](../server/library/query.go) track the selected version
  while presenting one episode. Check TestEpisodeVersions and TestVersionProgress.
- **Playlist and collection storage** — [LinkedChildren](../server/library/links.go)
  migrates Playlist and BoxSet JSON to ordered SQLite rows, preserving duplicate
  entry IDs. Page unrestricted requests in SQL and check restricted visibility
  before paging. [Indexes](../server/library/schema.go) support resume and
  library browsing. Run TestLinkedChildrenUpgrade, TestQueriesStayUnderHostRowLimit
  and TestLibraryStructureAndCollections against the host row cap.
- **Similar artists** — [SimilarItemsManager and ListenBrainzLabsClient](../server/library/similarity.go)
  use a per-library opt-in, visible tracks and a 24-hour SQLite cache. The host
  allowlist includes only the Labs similar-artists endpoint for this provider.
  TestArtistSimilarityOptIn uses a stub to check consent and caching.
- **Account and playback fixes** — Preserve access lists and view preferences
  in [library renames](../server/library/folders.go), enforce device policy
  in [authentication](../server/jf/auth.go), and prioritize OnlyForced in
  [stream selection](../server/media/sources.go). Run TestRenameKeepsPreferences,
  TestRevokeDeviceOnPolicyChange and TestForcedSubtitlesOverrideRemembered.

- **Server and web** — Move from v10.11.11 to [v12.4](https://github.com/jellyfin/jellyfin/tree/83d0d0e7f76e23e2e085c8ff67d28b772d35967d).
  [System info](../server/jf/config.go) follows SharedVersion.cs (12.4.0).
  The [build](../build.mjs) pins the matching portable archive. Run
  `npm test` and [smoke](../scripts/smoke.mjs) with the extracted web folder.
  Keep the Go SQLite schema, DynApp media pipeline and [host limits](../README.md#limits).
  Older route aliases remain available for existing clients.
- **Authorization** — Port DisableLegacyAuthorization from v12.4 as a
  [one-time migration](../server/jf/config.go). TestLegacyAuthorizationMigration
  checks that later admin choices survive a restart. TestCoreFlow checks
  modern and legacy query keys.
- **Library** — Port LibraryController.GetItemCollections, FilterController,
  ItemsController and PlaylistManager changes from v12.4. Check
  TestLibraryStructureAndCollections, TestQueries and TestStreamLanguageFilters
  for [visible collections](../server/library/api_library.go), [people](../server/library/api_byname.go),
  [playlist positions](../server/library/api_collections.go), and
  [stream filters](../server/library/query.go) including series and unknown languages.
  TmdbMovieProvider and TmdbSeriesProvider supply OriginalLanguage through
  [TMDb](../server/metadata/tmdb/providers.go) and [BaseItemDto](../server/library/dto.go).
  Check TestMovieMetadata and TestSeriesOriginalLanguage.
- **Dashboard** — Match v12.4 ActivityManager filtering and sorting in the
  [activity log](../server/jf/activity.go). [DevicesController](../server/api/devices.go)
  validates every requested ID before logout. TestCoreFlow covers paging
  and invalid and valid device batches.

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
