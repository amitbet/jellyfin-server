// Port of Jellyfin.Api/Controllers/SyncPlayController.cs and
// Emby.Server.Implementations/SyncPlay/{SyncPlayManager,Group}.cs.
package api

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
)

// The library package supplies standalone access checks, including ancestors.
var CanSyncPlay = func(u *jf.User, ids []string) (bool, error) { return len(ids) == 0, nil }

type syncMember struct {
	UserID, Name      string
	Ready, IgnoreWait bool
	Ping              int64
}
type syncGroup struct {
	GroupId, GroupName, State string
	Members                   map[string]*syncMember
	Queue                     syncQueue
	Updated                   time.Time
	// The clock runs only while Playing. Waiting retains the desired play state.
	Recovering bool
	Deadline   int64
	Anchor     time.Time
	events     []jf.Event
}
type syncInfo struct {
	GroupId, GroupName, State string
	Participants              []string
	LastUpdatedAt             time.Time
}

func (g *syncGroup) info() syncInfo {
	names := []string{}
	for _, m := range g.Members {
		if !slices.Contains(names, m.Name) {
			names = append(names, m.Name)
		}
	}
	slices.Sort(names)
	return syncInfo{g.GroupId, g.GroupName, g.State, names, g.Updated}
}

func init() {
	jf.AddMigration("1205_syncplay", "CREATE TABLE IF NOT EXISTS SyncGroups(Id TEXT PRIMARY KEY, Data TEXT NOT NULL, Deadline INTEGER NOT NULL)")
	// Like the sessions they refer to, groups end on a server restart.
	jf.OnStartup(func() error { _, err := jf.Exec("DELETE FROM SyncGroups"); return err })
	jf.AddJob(&jf.Job{Name: "SyncPlay wait timeout", Run: expireSyncWait})
	jf.SyncPlayUserActive = func(uid string) bool {
		var row struct{ Id string }
		ok, _ := jf.QueryOne(&row, "SELECT g.Id FROM SyncGroups g,json_each(g.Data,'$.Members') m WHERE m.value->>'UserID'=? LIMIT 1", uid)
		return ok
	}
	jf.OnSessionEnded(func(s *jf.Session) { _ = changeSync(s, "Leave", syncRequest{}) })
	for _, action := range strings.Fields("New Join Leave SetNewQueue SetPlaylistItem RemoveFromPlaylist MovePlaylistItem Queue Unpause Pause Stop Seek Buffering Ready SetIgnoreWait NextItem PreviousItem SetRepeatMode SetShuffleMode Ping") {
		policy := jf.SyncPlayIsInGroup
		switch action {
		case "New":
			policy = jf.SyncPlayCreateGroup
		case "Join":
			policy = jf.SyncPlayJoinGroup
		case "Ping":
			policy = jf.SyncPlayHasAccess
		}
		jf.Route("POST", "/SyncPlay/"+action, policy, func(c *jf.Ctx) (*wasmserver.Response, error) {
			var r syncRequest
			switch action {
			case "Leave", "Pause", "Unpause", "Stop":
			default:
				if err := c.Bind(&r); err != nil {
					return nil, err
				}
			}
			s, err := jf.SessionFor(c)
			if err != nil {
				return nil, err
			}
			if s.UserID == "" || s.UserID != c.Auth.UserID {
				return nil, jf.Forbidden("A user session is required")
			}
			if err := changeSync(s, action, r); err != nil {
				return nil, err
			}
			return jf.NoContent()
		})
	}
	jf.Route("GET", "/SyncPlay/List", jf.SyncPlayJoinGroup, listSync)
	jf.Route("GET", "/SyncPlay/{id}", jf.SyncPlayJoinGroup, listSync)
}

func listSync(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := jf.CurrentUser(c)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, jf.Forbidden("A user is required")
	}
	sql := "SELECT Data FROM SyncGroups"
	var args []any
	if id := c.Param("id"); id != "" {
		sql += " WHERE Id=?"
		args = append(args, jf.FormatID(id))
	}
	var rows []struct{ Data string }
	if err := jf.QueryRows(&rows, sql+" ORDER BY Id", args...); err != nil {
		return nil, err
	}
	out := []syncInfo{}
	for _, row := range rows {
		var g syncGroup
		if err := json.Unmarshal([]byte(row.Data), &g); err != nil {
			return nil, err
		}
		ok, err := CanSyncPlay(u, g.ids())
		if err != nil {
			return nil, err
		}
		if ok {
			if len(args) > 0 {
				return jf.JSON(g.info())
			}
			out = append(out, g.info())
		}
	}
	if len(args) > 0 {
		return nil, jf.NotFound("Group not found")
	}
	return jf.JSON(out)
}
func loadSync(condition string, args ...any) (*syncGroup, error) {
	var row struct{ Data string }
	ok, err := jf.QueryOne(&row, "SELECT Data FROM SyncGroups WHERE "+condition, args...)
	if !ok || err != nil {
		return nil, err
	}
	var g syncGroup
	if err := json.Unmarshal([]byte(row.Data), &g); err != nil {
		return nil, err
	}
	return &g, nil
}
func (g *syncGroup) save() error {
	if len(g.Members) == 0 {
		_, err := jf.Exec("DELETE FROM SyncGroups WHERE Id=?", g.GroupId)
		return err
	}
	data, err := json.Marshal(g)
	if err != nil {
		return err
	}
	_, err = jf.Exec("INSERT OR REPLACE INTO SyncGroups VALUES(?,?,?)", g.GroupId, string(data), g.Deadline)
	return err
}
func (g *syncGroup) send(target, kind string, data any) {
	var ids []string
	for id := range g.Members {
		if target == "" || target == id {
			ids = append(ids, id)
		}
	}
	if len(ids) > 0 {
		g.events = append(g.events, jf.Event{Type: kind, Data: data, SessionIDs: ids})
	}
}
func (g *syncGroup) update(target, kind string, data any) {
	g.send(target, "SyncPlayGroupUpdate", map[string]any{"GroupId": g.GroupId, "Type": kind, "Data": data})
}
func (g *syncGroup) leave(sid string) {
	m := g.Members[sid]
	if m == nil {
		return
	}
	g.update(sid, "GroupLeft", g.GroupId)
	delete(g.Members, sid)
	g.update("", "UserLeft", m.Name)
	g.resumeIfReady()
}

// Commit membership and queue changes together before notifying sockets.
// Empty target lists must never reach Publish (which treats them as broadcast).
func changeSync(s *jf.Session, action string, r syncRequest) error {
	var events []jf.Event
	err := jf.Tx(func() error {
		old, err := loadSync("EXISTS (SELECT 1 FROM json_each(Data,'$.Members') WHERE key=?)", s.ID)
		if err != nil {
			return err
		}
		if old != nil && old.Members[s.ID].UserID != s.UserID {
			return jf.Forbidden("Session changed")
		}
		now := time.Now().UTC()
		g := old
		switch action {
		case "New", "Join":
			if action == "New" {
				name := strings.TrimSpace(r.GroupName)
				if len(name) > 256 {
					return jf.BadRequest("Group name too long")
				}
				if name == "" {
					name = s.UserName
				}
				g = &syncGroup{GroupId: jf.NewID(), GroupName: name, State: "Idle", Members: map[string]*syncMember{}, Queue: syncQueue{ShuffleMode: "Sorted", RepeatMode: "RepeatNone", PlayingItemIndex: -1}}
			} else {
				g, err = loadSync("Id=?", jf.FormatID(r.GroupId))
				if err != nil {
					return err
				}
				if g == nil {
					return jf.NotFound("Group not found")
				}
			}
			if old != nil && old.GroupId != g.GroupId {
				old.Updated = now
				old.leave(s.ID)
				if err := old.save(); err != nil {
					return err
				}
				events = append(events, old.events...)
			}
			g.Updated = now
			if g.Members[s.ID] == nil {
				g.update("", "UserJoined", s.UserName)
			}
			g.Members[s.ID] = &syncMember{UserID: s.UserID, Name: s.UserName}
			g.update(s.ID, "GroupJoined", g.info())
			if action == "New" {
				if err := g.adopt(s); err != nil {
					return err
				}
			} else if len(g.Queue.Playlist) > 0 {
				g.freeze()
				g.queueUpdate(s.ID, "NewPlaylist")
				if g.State == "Playing" {
					g.command("Pause")
					g.state("Waiting", "Buffer")
				}
			}
		case "Leave":
			if old == nil {
				return nil
			}
			old.Updated = now
			old.leave(s.ID)
		default:
			if g == nil {
				if action == "Ping" {
					return nil
				}
				return jf.Forbidden("Session is not in a group")
			}
			g.Updated = now
			if err := g.apply(s.ID, action, r); err != nil {
				return err
			}
		}
		if action != "Leave" {
			ids := g.ids()
			for _, m := range g.Members {
				u, err := jf.GetUser(m.UserID)
				if err != nil {
					return err
				}
				if u == nil || u.Policy.IsDisabled || u.Policy.SyncPlayAccess == "None" {
					return jf.Forbidden("SyncPlay access denied")
				}
				if action == "Ping" {
					continue
				}
				ok, err := CanSyncPlay(u, ids)
				if err != nil {
					return err
				}
				if !ok {
					return jf.Forbidden("A group member cannot play this queue")
				}
			}
		}
		events = append(events, g.events...)
		return g.save()
	})
	if err != nil {
		return err
	}
	for _, event := range events {
		if err := jf.Publish(event); err != nil {
			return err
		}
	}
	return nil
}

// A buffering client cannot hold the group indefinitely. Keep deadlines in
// SQLite so the isolated jobs worker can recover a group even with no requests.
func expireSyncWait(now int64) (int64, error) {
	var row struct {
		Id       string
		Deadline int64
	}
	ok, err := jf.QueryOne(&row, "SELECT Id,Deadline FROM SyncGroups WHERE Deadline>0 ORDER BY Deadline LIMIT 1")
	if !ok || err != nil {
		return 0, err
	}
	if row.Deadline > now {
		return row.Deadline - now, nil
	}
	var events []jf.Event
	err = jf.Tx(func() error {
		g, err := loadSync("Id=? AND Deadline=?", row.Id, row.Deadline)
		if err != nil || g == nil {
			return err
		}
		g.Updated = time.UnixMilli(now).UTC()
		g.finishWait()
		events = g.events
		return g.save()
	})
	if err != nil {
		return 0, err
	}
	for _, ev := range events {
		if err := jf.Publish(ev); err != nil {
			return 0, err
		}
	}
	return 1, nil
}
