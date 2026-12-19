// SyncPlay (Jellyfin.Api/Controllers/SyncPlayController.cs): not ported
// yet. Listing returns no groups; creating or joining is refused, and
// the group commands are accepted as no-ops so clients do not error.
package api

import (
	"net/http"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
)

func init() {
	jf.Route("GET", "/SyncPlay/List", jf.SyncPlayJoinGroup, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON([]any{})
	})
	jf.Route("GET", "/SyncPlay/{id}", jf.SyncPlayJoinGroup, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("")
	})
	refuse := func(c *jf.Ctx) (*wasmserver.Response, error) {
		return text(http.StatusForbidden, "SyncPlay is not available on this server."), nil
	}
	jf.Route("POST", "/SyncPlay/New", jf.SyncPlayCreateGroup, refuse)
	jf.Route("POST", "/SyncPlay/Join", jf.SyncPlayJoinGroup, refuse)
	for _, p := range []string{"Leave", "SetNewQueue", "SetPlaylistItem", "RemoveFromPlaylist", "MovePlaylistItem", "Queue",
		"Unpause", "Pause", "Stop", "Seek", "Buffering", "Ready", "SetIgnoreWait", "NextItem", "PreviousItem", "SetRepeatMode",
		"SetShuffleMode"} {
		jf.Route("POST", "/SyncPlay/"+p, jf.SyncPlayIsInGroup, noContent)
	}
	jf.Route("POST", "/SyncPlay/Ping", jf.SyncPlayHasAccess, noContent)
}
