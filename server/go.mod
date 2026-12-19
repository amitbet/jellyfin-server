module github.com/amitbet/jellyfin-server/server

go 1.24.0

require (
	github.com/amitbet/dynapp-agent/wasmserver v0.0.0
	github.com/gorilla/websocket v1.5.3
	golang.org/x/image v0.36.0
	golang.org/x/text v0.34.0
	modernc.org/sqlite v1.46.1
)

require (
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.0.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/sys v0.41.0 // indirect
	modernc.org/libc v1.70.0 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

// Until the hosted-media-runtime branch of dynapp-agent is released, build
// against the sibling worktree. build.mjs checks this path exists.
replace github.com/amitbet/dynapp-agent/wasmserver => /Users/amitbet/workspace/dynapp-agent-media/wasmserver
