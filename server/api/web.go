// Web UI routing (Jellyfin.Server/Startup.cs static files, the "/" → "web/"
// redirect, and Jellyfin.Api/Middleware/RobotsRedirectionMiddleware.cs).
// The host serves jellyfin-web from the server.assets archive web.zip at
// /web/; requests that still reach the guest are answered from the same
// archive.
package api

import (
	"net/http"
	"path"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
)

// WebArchive is the server.assets archive holding jellyfin-web.
const WebArchive = "web.zip"

func webFallback(req *wasmserver.Request, p string) *wasmserver.Response {
	lower := strings.ToLower(p)
	switch {
	case lower == "/" || lower == "" || lower == "/web":
		return jf.Redirect(jf.BaseURL + "/web/")
	case lower == "/robots.txt":
		return jf.Redirect(jf.BaseURL + "/web/robots.txt")
	case strings.HasPrefix(lower, "/web/"):
		if req.Method != "GET" && req.Method != "HEAD" {
			return &wasmserver.Response{Status: http.StatusMethodNotAllowed}
		}
		rel := path.Clean("/" + p[len("/web/"):])
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" || rel == "." {
			rel = "index.html"
		}
		return &wasmserver.Response{Status: 200, Asset: &wasmserver.AssetBody{Archive: WebArchive, Path: rel}}
	}
	return nil
}

func init() { jf.Fallback = webFallback }
