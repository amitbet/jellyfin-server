// Stream access for the anonymous-capable media routes (Videos/Audio
// stream, .strm redirects). Not upstream: Jellyfin's VideosController and
// AudioController streams are [AllowAnonymous]-like and check nothing.
//
// Rule (documented in README "Security"):
//   - a valid token (Authorization header, X-Emby-Token, ApiKey or
//     api_key) → the token's user must be able to see the item
//     (IsVisibleStandalone); API keys see everything;
//   - no valid token → the request must carry a PlaySessionId that an
//     authorized PlaybackInfo call created for the same item; it streams
//     with that call's user's access;
//   - otherwise 401.
//
// jellyfin-web, Jellyfin Android/Android TV, Swiftfin, Kodi and Infuse put
// ApiKey/api_key (or the token header) on stream URLs, and server-built
// TranscodingUrls carry ApiKey and PlaySessionId, so normal playback is
// unaffected.
package media

import (
	"time"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
)

// playSessionTTL is how long a PlaybackInfo play session keeps granting
// token-less stream access after its last use.
const playSessionTTL = 24 * time.Hour

func init() {
	jf.AddMigration("0500_media_playsessions", `CREATE TABLE IF NOT EXISTS _PlaySessions (Id TEXT PRIMARY KEY,
		ItemId TEXT NOT NULL, UserId TEXT NOT NULL, LastUsed INTEGER NOT NULL)`)
}

// recordPlaySession remembers a play session created by PlaybackInfo for
// an item and the user it was created for ("" for an API key).
var recordPlaySession = func(playSessionID, itemID, userID string) {
	if playSessionID == "" || itemID == "" {
		return
	}
	now := time.Now()
	_, _ = jf.Exec(`INSERT OR REPLACE INTO _PlaySessions(Id, ItemId, UserId, LastUsed) VALUES(?,?,?,?)`,
		playSessionID, itemID, userID, now.UnixMilli())
	_, _ = jf.Exec(`DELETE FROM _PlaySessions WHERE LastUsed < ?`, now.Add(-playSessionTTL).UnixMilli())
}

// playSessionUser returns (userID, true) when playSessionID was created
// for itemID and has not expired.
var playSessionUser = func(playSessionID, itemID string) (string, bool) {
	if playSessionID == "" {
		return "", false
	}
	var row struct {
		ItemId   string `json:"ItemId"`
		UserId   string `json:"UserId"`
		LastUsed int64  `json:"LastUsed"`
	}
	ok, err := jf.QueryOne(&row, `SELECT ItemId, UserId, LastUsed FROM _PlaySessions WHERE Id = ?`, playSessionID)
	now := time.Now()
	if err != nil || !ok || row.ItemId != itemID || now.UnixMilli()-row.LastUsed > playSessionTTL.Milliseconds() {
		return "", false
	}
	if now.UnixMilli()-row.LastUsed > int64(time.Minute/time.Millisecond) {
		_, _ = jf.Exec(`UPDATE _PlaySessions SET LastUsed = ? WHERE Id = ?`, now.UnixMilli(), playSessionID)
	}
	return row.UserId, true
}

// authorizeStream applies the rule above to a loaded item. It returns the
// user the stream is for (nil for an API key or an API-key play session).
func authorizeStream(c *jf.Ctx, it *library.Item, playSessionID string) (*jf.User, error) {
	if c.Auth != nil {
		if c.Auth.IsAPIKey {
			return nil, nil
		}
		u, err := jf.RequireUser(c)
		if err != nil {
			return nil, err
		}
		if !isVisibleStandalone(it, u) {
			return nil, jf.NotFound("Item not found")
		}
		return u, nil
	}
	userID, ok := playSessionUser(playSessionID, it.ID)
	if !ok {
		return nil, jf.Unauthorized("Unauthorized")
	}
	if userID == "" {
		return nil, nil
	}
	u, err := jf.GetUser(userID)
	if err != nil {
		return nil, err
	}
	if u == nil || u.IsDisabled() {
		return nil, jf.Unauthorized("Unauthorized")
	}
	if !isVisibleStandalone(it, u) {
		return nil, jf.NotFound("Item not found")
	}
	return u, nil
}
