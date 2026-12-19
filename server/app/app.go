// Package app assembles the Jellyfin port: importing it registers every
// route, migration and job. Both the Wasm entry (../main.go) and the
// native dev server (../cmd/devserver) use it.
package app

import (
	"github.com/amitbet/dynapp-agent/wasmserver"

	_ "github.com/amitbet/jellyfin-server/server/api"
	"github.com/amitbet/jellyfin-server/server/jf"
	_ "github.com/amitbet/jellyfin-server/server/library"
	_ "github.com/amitbet/jellyfin-server/server/library/scan"
	_ "github.com/amitbet/jellyfin-server/server/media"
)

// Server returns the hosted server definition.
func Server() *wasmserver.Server {
	return &wasmserver.Server{
		// Image GETs use committed library state and the shared blob cache.
		// Keep playback, sessions and all writes on the main runtime.
		ParallelGET: []string{"/Items/*/Images/*", "/Items/*/Images/*/*"},
		Handle:      jf.Handle,
		OnStart:     jf.OnStart,
		OnInstall:   jf.OnStart,
		OnJob:       jf.OnJob,
		WebSocket:   func(e *wasmserver.WSEvent) (*wasmserver.WSReply, error) { return jf.WebSocket(e) },
		Features:    map[string]bool{"jellyfin": true},
	}
}
