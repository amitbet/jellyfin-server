# Jellyfin Server (DynApp hosted server)

A Go port of the [Jellyfin](https://jellyfin.org) 12.4 server that runs
inside the DynApp Agent as a hosted Wasm server
(`GOOS=wasip1 GOARCH=wasm -buildmode=c-shared`). It keeps Jellyfin's REST API
and WebSocket protocol, so unmodified Jellyfin clients and the official
jellyfin-web UI (shipped in `web.zip` and served at `/web/`) work against it.

The C# sources are the spec; every Go file names the upstream file it ports.
See [docs/PORTING.md](docs/PORTING.md) for the porting rules and package
ownership. For upstream reviews, use the [Go port changelog](docs/PORT-CHANGES.md)
to find related C# classes, Go implementations and regression checks.
[Release notes](CHANGES.md) summarize changes for users.

## Permissions

| Permission | Why |
| --- | --- |
| `server.store` | Library, users, sessions, watch history and settings in the server's private SQLite database. |
| `server.blobs` (8 GiB) | Posters, artwork, profile pictures and extracted subtitles. |
| `server.jobs` (isolated) | Library scans and metadata refresh in the background, plus WebSocket keep-alive. SQLite is the shared truth between the request runtime and the jobs runtime. |
| `server.net` | TMDb metadata and images, plus optional similar-artist lookups at `labs.api.listenbrainz.org/similar-artists/json`. ListenBrainz receives a MusicBrainz artist ID only when enabled in library settings. |
| `server.http` | The public listener on port 8096 (LAN) where Jellyfin clients sign in with Jellyfin accounts; `/socket` and `/embywebsocket` upgrade to WebSockets. |
| `server.files` | Read-only access to the folders the owner lists in the `mediaFolders` setting. |
| `server.media` (transcode) | Host ffprobe/ffmpeg for probing, thumbnails, subtitles and conversion. |

Settings: `mediaFolders` (paths) and `ffmpegPath` (optional).

## Updating a library

Scan TV libraries again to group alternate episode files. Run a full metadata
refresh for existing books to pick up embedded metadata and covers. The scanner
reads EPUB, PDF and comic archives (CBZ, CBT, CBR and CB7) locally. Encrypted
archives or files beyond the scanner's read limits may have incomplete metadata.
ListenBrainz artist recommendations require both internet providers and the
ListenBrainz similar-artist provider to be enabled in the music library.

## Watching together and live channels

- **SyncPlay** uses the Jellyfin client’s group controls. Everyone in a group
  needs access to every queued item. Groups support up to 1,000 queue entries
  and end when their last session leaves or the server restarts. If a player
  stops reporting readiness, the group can resume after 30 seconds.
- **Live TV** accepts a local M3U or M3U8 tuner file and an optional XMLTV
  `.xml` guide in an approved media folder. Add them in the admin dashboard.
  Use matching M3U `tvg-id` and XMLTV channel identifiers. Files may be up to
  8 MiB each. The server checks for changes every five minutes when idle.
  Clients play HTTP(S) URLs directly, so use streams reachable by the clients
  and suitable for sharing. Viewers can see the URLs, including query tokens.
  Access checks apply when the URL is issued. The server cannot revoke it or
  stop playback when a programme changes. Configure restrictions at the
  stream provider if needed.
- **Seek previews** use the library’s trickplay image extraction setting.
  With FFmpeg available, the server extracts individual JPEGs on demand for
  local videos with known dimensions and duration. It does not precompute
  sprite sheets. The first preview may take longer on slower hosts.

## Limits

- 128 MB memory and 10 s of CPU per call; calls are serialized. Long work runs
  in `jf.AddJob` batches with cursors saved in SQLite.
- No .NET plugins, no DLNA discovery or casting, no backups through the API (the agent
  snapshots the whole server), no server-side log files (`/System/Logs` is
  empty). Restart/Shutdown are no-ops.
- Live TV has no hardware tuner discovery, DVR, server-side stream proxy or live transcoding.
- Media folders are read-only: Jellyfin features that write next to media
  (saving NFO/images into folders, deleting files) are not available.
- `BaseUrl` works for routing, but the WebSocket paths in `app.json` are fixed
  to `/socket` and `/embywebsocket`.

## Security

Where this port is stricter than upstream Jellyfin, normal client flows
(jellyfin-web, Jellyfin Android/Android TV, Swiftfin, Infuse, Kodi) still
work:

- **Startup wizard.** Before setup is complete, the wizard's anonymous
  `/Startup/*` and library calls are accepted only from the LAN (as
  defined by `LocalNetworkSubnets`, default: private ranges and loopback)
  or the DynApp-authenticated loopback port. The documented flow, opening
  `http://<machine>:8096/web/` from a device on the LAN, is unchanged.
  The wizard's default user cannot sign in without a password until the
  wizard finishes, and `POST /Startup/User` and `POST /Startup/Complete`
  revoke every token and session of that user (jellyfin-web signs in only
  after completing the wizard).
- **Library access.** Items are found by id only when the user may see
  them standalone (Jellyfin's `IsVisibleStandalone`: parental rating and
  tags of the item and its parents, and access to its library). `Ids`
  queries return only items of the user's libraries.
- **Authorization in 12.4.** New and upgraded servers disable legacy
  authorization. Use the MediaBrowser Authorization header or `ApiKey`.
  Clients that require `api_key`, Emby authorization or legacy token headers
  need `EnableLegacyAuthorization` turned back on by an administrator.
- **Streams.** `/Videos/{id}/stream*` and `/Audio/{id}/stream*` stay
  callable without an `Authorization` header. A valid query token grants
  access only if its user can see the item. Streams also accept the
  `PlaySessionId` of an authorized PlaybackInfo call for the same item
  (valid 24 h after last use). Without
  either they answer 401. jellyfin-web adds `ApiKey` to direct-play URLs,
  and server-built transcoding URLs carry `ApiKey` and `PlaySessionId`.
  The same rule applies to `.strm` redirects. Subtitle URLs stay anonymous
  as upstream, but a request with a user token only gets subtitles of
  items that user can see.
- **Uploads.** Item and profile images must be JPEG, PNG, GIF, WebP or
  BMP (checked from the bytes; SVG and TIFF are refused). Subtitle uploads
  accept `srt`, `vtt`, `ass`, `ssa` and `sub`. Every API response carries
  `X-Content-Type-Options: nosniff` and `Content-Security-Policy: sandbox`
  (the web UI from `web.zip` is not affected).
- **Blob quota.** Resized images are cached by output (sizes clamped to
  the source and rounded up to 16 steps per power of two, quality to steps
  of 4), at most 512 MiB with least-recently-used eviction. The bitrate
  test uses one 16 MiB blob.
- **Network.** `EnableRemoteAccess`, `RemoteIPFilter` and
  `IsRemoteIPFilterBlacklist` are enforced for HTTP and WebSockets (503 /
  refused upgrade), like upstream's IP access middleware. WebSocket opens
  also check the user's remote-access permission and parental schedule.
- **Sign-in throttling.** Password checks (PBKDF2-SHA512, 210 000
  iterations) run natively in the agent (`host.crypto.pbkdf2` with
  `hash: "SHA-512"`, ~0.1 s); on an agent without it they cost ~2.7 s of the
  serialized guest CPU. Either way failures are counted per client address and per user name
  (known or not) in SQLite: after 5 failures each further attempt waits
  1 s, 2 s, 4 s ... up to 15 min, before any hashing; a quiet hour resets
  it. Quick Connect allows 10 pending requests per address.
- **Lockout.** `LoginAttemptsBeforeLockout` never disables the last
  enabled administrator (it is throttled instead).
- Errors answer generic text for 5xx and host failures; details go to the
  server log.

### Owner recovery

If every administrator is locked out or a password is lost, the machine
owner can call `POST /DynApp/RecoverAdmin` on the agent's
DynApp-authenticated loopback port (the request needs a DynApp server
token; the public port 8096 answers 404):

```jsonc
{}                                      // re-enable every administrator
{"Name": "admin"}                       // re-enable one user
{"Name": "admin", "Password": "new"}    // and set a new password
```

It clears the account's lockout and sign-in throttle and returns the
re-enabled users.

## Build and test

Requirements: Go 1.25+, Node 22+ and `tar`. The `wasmserver` SDK comes
from `github.com/amitbet/dynapp-agent/wasmserver` (agent 0.1.138+). To work
against a local agent checkout, add a `replace` to `server/go.mod`.

```sh
npm run build          # content/server.wasm, web.zip, icon, notices
npm test               # go vet + go test ./..., then build
node build.mjs --no-web  # guest only
```

`web.zip` is built from the pinned upstream portable tarball (sha256-checked)
and cached under the OS temp directory (`dynapp-jellyfin-server-cache`). Set
`JELLYFIN_TARBALL` to use a local copy.

The CJK Noto Sans subsets (`noto-sans-{jp,kr,sc,tc,hk}-*.woff2`, about 1,100
files and 25 MiB) are left out of `web.zip`, which brings it to about 10 MB:
Dyner accepts at most 20 MiB per publish upload, and the build fails above
that. jellyfin-web's `@font-face` rules still name those files; their
`unicode-range` means a browser only asks for them when a page shows CJK
text, gets a 404 and falls back to system fonts.

### Native dev server

`server/cmd/devserver` runs the same handlers natively with an emulated agent:
real SQLite, read-only media roots, ffprobe/ffmpeg, image resizing, file and
blob streaming with Range, WebSockets and a basic progressive/HLS transcode.

```sh
cd server
go run ./cmd/devserver -media ~/Movies,~/Music \
  -web /tmp/dynapp-jellyfin-portable-12.4/jellyfin/jellyfin-web -v
# open http://localhost:8096/web/
```

`node scripts/smoke.mjs [--media DIR] [--web DIR] [--timeout SECONDS]` builds
and starts the dev server, completes the startup wizard, signs in, calls the
core endpoints and checks the WebSocket. With `--media` it adds a library per
`Movies`/`TV`/`Shows` subfolder, waits for the scan and checks UserViews,
Items, PlaybackInfo, a Range request, every video's Primary image (screen
grabs when there is no local art), one HLS segment and Next Up. It exits 0 or
1 within the timeout (default 90 s). `go test ./api` runs the core flow
in-process.

## License

GPL-2.0, like Jellyfin and jellyfin-web. `content/THIRD_PARTY_NOTICES.txt`
lists the upstream sources and the Go modules compiled into `server.wasm`.
Not affiliated with the Jellyfin project.
