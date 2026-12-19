# Jellyfin → Go hosted server: porting guide

Target: the Jellyfin **12.4** server API, so unmodified Jellyfin clients
(jellyfin-web 12.4, Android, Swiftfin, Infuse, Kodi add-on) work, built as
a DynApp hosted Wasm server (`GOOS=wasip1 GOARCH=wasm -buildmode=c-shared`).

- Upstream source (read-only reference): `/tmp/dynapp-jellyfin-src-v12.4`
  (tag v12.4, commit 83d0d0e7). Port logic from it; keep the C# file name
  in a comment at the top of each Go file (`// Port of Jellyfin.Api/Controllers/ItemsController.cs`).
- Prebuilt jellyfin-web 12.4: `/tmp/dynapp-jellyfin-portable-12.4/jellyfin/jellyfin-web`
  (from `https://repo.jellyfin.org/files/server/portable/stable/v12.4/any/jellyfin_12.4.tar.gz`,
  sha256 `b9009d5ef71191fabc20fd5bca73ae49ff9388d777c2b8fa372dd540abf7846c`).
- Runtime contract: `docs/hosted-servers.md` §4b (Wasm ABI) and §4c (public
  HTTP, media folders, host-streamed bodies, WebSockets, media/image tools).
  Go SDK: `github.com/amitbet/dynapp-agent/wasmserver` (agent 0.1.138+),
  `wasmserver.FS`, `wasmserver.Media`, `wasmserver.Image`, `wasmserver.WS`,
  and `Response.File/Blob/Asset/Transcode`.

## Recording major changes

Add an entry under Unreleased in the [Go port changelog](PORT-CHANGES.md)
for new or removed features, compatibility or security fixes, storage and
runtime changes, and performance work that an upstream update could undo.
Skip routine refactors and formatting. Include the behavior and why it
matters, the C# class or host dependency, a Go link and a regression test
or concrete check. For changes taken from upstream, cite the source tag,
commit or PR. Record intentional differences and the reason for them.

Summarize user-visible changes in [CHANGES.md](../CHANGES.md) too. At
release, move pending entries in both logs under the Go version once.
Keep the C# baseline separate and record any baseline change explicitly.

## Runtime limits that shape the code

- 128 MB memory, 10 s CPU per call (host calls excluded), calls serialized.
  Never load a whole library into memory; page with SQL `LIMIT/OFFSET`.
- No filesystem, sockets or processes in the guest. Media files: `wasmserver.FS`
  (read-only, owner-chosen roots). Probing/thumbnails/subtitles: `wasmserver.Media`.
  Image resizing: `wasmserver.Image`. Video bytes: return `Response.File` or
  `Response.Transcode`; never base64 media through the sandbox.
- Long work (library scans, metadata refresh) runs in `jf.AddJob` jobs, in
  batches under ~3 s, with the cursor saved in SQLite in the same
  transaction as the batch, so an interrupted batch is safe to redo.
- Database: one SQLite DB through `wasmserver.DB` (JSON over the ABI:
  integers arrive as float64 from `Query`; use `QueryInto` with typed
  structs, or convert carefully; store ticks as INTEGER and read with
  `CAST(x AS TEXT)` if > 2^53).
- Go's `regexp` has no lookbehind/lookahead. Port such Jellyfin regexes by
  hand and prove them with the upstream test cases.

## JSON conventions (src/Jellyfin.Extensions/Json/JsonDefaults.cs)

- PascalCase property names exactly as the C# DTO (`json:"Name,omitempty"`).
  Nulls are omitted (WhenWritingNull) — use pointers or `omitempty` for
  nullable fields, but **non-nullable value-type fields are always
  written** (e.g. `IsFolder:false`, `ChildCount:0` when the C# type is `int`,
  empty arrays when the C# initializes them). Match the C# nullability.
- GUIDs: 32 lowercase hex chars, no dashes (`Guid.ToString("N")`) in JSON
  output; accept both forms on input. Use `jf.ID` helpers.
- Dates: ISO 8601 UTC with 7 fractional digits and `Z`
  (`2024-01-02T03:04:05.0000000Z`). Use `jf.Time`.
- Enums are strings (JsonStringEnumConverter). Ticks are int64 (100 ns).
- Request bodies and query names are case-insensitive. Comma lists and
  repeated parameters: `c.QueryAll`.
- `/Items` style responses are `QueryResult` = `{Items:[], TotalRecordCount, StartIndex}`.

## Package ownership (one agent per row; edit only your files)

| Owner | Files | Scope (C# sources) |
| --- | --- | --- |
| core | `jf/**`, `api/**`, `app/**`, `main.go`, `cmd/devserver/**`, `model/user*.go`, `model/system*.go`, `model/session*.go`, `../app.json`, `../package.json`, `../build.mjs`, `../dyner.json`, `../public/**`, `../README.md`, `../CHANGES.md`, `../legal*` | Routing, auth (Authorization and ApiKey, optional legacy headers and api_key), users & policies, Startup wizard, System, Configuration (+ named), Branding, Localization (copy the Emby.Server.Implementations/Localization data), DisplayPreferences, Devices, ApiKey, QuickConnect, Sessions controller + WebSocket messages (KeepAlive, Sessions, UserDataChanged, LibraryChanged, Play/Playstate commands), Plugins/Packages (empty), ScheduledTasks (backed by `jf.AddJob`), Environment (drives = `FS.Roots`, DirectoryContents via `FS.List`), Dashboard, ActivityLog, ClientLog, TimeSync, SyncPlay, web UI serving (`server.assets` web.zip at `/web/`, `/` → `/web/`), packaging, and the native dev server. |
| library | `library/*.go` (not `library/scan`), `model/item*.go`, `model/query*.go` | **Schema** (`library/schema.go`, a 1:1 SQLite port of the EF entities in `src/Jellyfin.Database/Jellyfin.Database.Implementations/Entities` — same table and column names), item store, `BaseItemDto` building (Emby.Server.Implementations/Dto/DtoService.cs), item queries (InternalItemsQuery → SQL, Jellyfin.Server.Implementations/Item/BaseItemRepository.cs), user data, and the controllers Items, UserLibrary, UserViews, Library, LibraryStructure, TvShows, Movies, Genres, MusicGenres, Studios, Persons, Artists, Years, Filter, Search, Suggestions, InstantMix, Trailers, Playstate, Collection, Playlists, ItemUpdate, ItemRefresh, ItemLookup, Channels (empty), LiveTv (local M3U tuners, XMLTV and direct client playback). |
| scan | `naming/**`, `library/scan/**`, `metadata/**` | Emby.Naming (full, with its tests from `tests/Jellyfin.Naming.Tests`), resolvers (Emby.Server.Implementations/Library/Resolvers), the scan pipeline as incremental jobs, ffprobe → media streams/chapters (MediaBrowser.MediaEncoding/Probing/ProbeResultNormalizer.cs), local metadata (MediaBrowser.LocalMetadata, MediaBrowser.XbmcMetadata NFO savers/parsers — parse only), local images, remote providers (TMDb, OMDb-less, MusicBrainz optional) via `wasmserver.Net` (`server.net` connect list), people, collections from NFO, library monitor replacement (periodic rescan by mtime). Writes through the library store API. |
| media | `media/**`, `model/media*.go`, `model/dlna*.go`, `model/image*.go` | MediaBrowser.Model/Dlna (StreamBuilder, ConditionProcessor, ContainerHelper, profiles), MediaInfo controller (PlaybackInfo), Videos, Audio, UniversalAudio, DynamicHls + HlsSegment (via `Response.Transcode` hls), Subtitles (list/extract/external/upload), Images (item, user, person, genre…, resizing via `wasmserver.Image`, BlurHash computed from a small resize), Lyrics, MediaSegments, Trickplay (on-demand frame extraction), Attachments, VideoAttachments. |

`model/` is one package with per-file ownership. If another agent's file
doesn't compile yet, don't edit it — build and test your own packages
(`go test ./library/...`) and say so in your report.

Cross-package APIs (keep them stable once published; document them at the
top of the file that defines them):

- core → everyone: `jf.Route`, `jf.Ctx`, `jf.AuthInfo`, `jf.AddMigration`,
  `jf.AddJob`, `jf.OnStartup`, `jf.ID`/`jf.Time` helpers, `jf.CurrentUser(c)`
  returning the user with `Policy` and `Configuration` (`jf/users.go`),
  `jf.Publish(event)` to push WebSocket messages, `jf.ServerConfig()`.
- library → scan/media: `library/store.go` (`GetItem`, `SaveItems`,
  `DeleteItem`, `Children`, `QueryItems`, `SaveMediaStreams`, `SaveChapters`,
  `SaveImages`, user data), `library.ToDto`.
- scan → library: `scan.RequestScan(libraryID string, full bool)` and
  `scan.RefreshItem(itemID string, opts)` (library controllers call these).
- media → library: reads items, streams and paths through the store.

## Build, run and test

- `go test ./...` runs natively (the SDK's `TestHost`).
- `GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o /tmp/jf.wasm .`
  must succeed and stay under 24 MiB (hard limit 32 MiB).
- `go run ./cmd/devserver -media <dir> -web <jellyfin-web dir>` (core
  builds it) runs the same handlers natively with a real SQLite file, real
  file access, ffprobe/ffmpeg and file streaming on :8096, so jellyfin-web
  and real clients can be tested before the agent runtime ships.
- Golden tests: compare JSON shapes against upstream DTOs; reuse upstream
  unit test cases where they exist.
