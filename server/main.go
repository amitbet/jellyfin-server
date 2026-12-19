// Command server is a Go port of the Jellyfin server (10.11.11) built as a
// DynApp hosted Wasm server (docs/hosted-servers.md §4b, §4c). See
// ../docs/PORTING.md.
package main

import (
	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/app"
)

func init() { wasmserver.Serve(app.Server()) }

func main() {}
