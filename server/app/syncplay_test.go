package app_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/gorilla/websocket"
)

type syncMessage struct {
	MessageType string
	Data        struct {
		Type, GroupId, Command string
		When                   time.Time
		PositionTicks          int64
		Data                   struct {
			Playlist []struct{ ItemId, PlaylistItemId string }
		}
	}
}

func syncSocket(t *testing.T, c *client) *websocket.Conn {
	ws, _, err := websocket.DefaultDialer.Dial(strings.Replace(c.base, "http", "ws", 1)+"/socket?ApiKey="+c.token, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	return ws
}

func readSync(t *testing.T, ws *websocket.Conn, kind string) syncMessage {
	t.Helper()
	ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		_, raw, err := ws.ReadMessage()
		if err != nil {
			t.Fatalf("waiting for %s: %v", kind, err)
		}
		var msg syncMessage
		if !strings.Contains(string(raw), "SyncPlay") {
			continue
		}
		if err := json.Unmarshal(raw, &msg); err != nil && msg.Data.Type != "UserJoined" && msg.Data.Type != "UserLeft" && msg.Data.Type != "GroupLeft" {
			t.Fatal(err)
		}
		if msg.Data.Type == kind || msg.Data.Command == kind {
			return msg
		}
	}
}

func TestSyncPlaySessions(t *testing.T) {
	e := start(t)
	e.setup()
	kid, _ := e.kid()
	a, b := syncSocket(t, e.admin), syncSocket(t, kid)
	e.admin.json("POST", "/SyncPlay/New", map[string]string{"GroupName": "Cinema"}, 204, nil)
	id := readSync(t, a, "GroupJoined").Data.GroupId
	if id == "" {
		t.Fatal("empty group id")
	}
	kid.json("POST", "/SyncPlay/Join", map[string]string{"GroupId": id}, 204, nil)
	readSync(t, b, "GroupJoined")
	readSync(t, a, "UserJoined")
	play := func(item string, want int) {
		e.admin.json("POST", "/SyncPlay/SetNewQueue", map[string]any{"PlayingQueue": []string{item, item}, "StartPositionTicks": 1234}, want, nil)
	}
	play(e.ids["alien"], 403)
	play(e.ids["cars"], 204)
	entries := readSync(t, b, "PlayQueue").Data.Data.Playlist
	if len(entries) != 2 || entries[0].ItemId != e.ids["cars"] || entries[0].PlaylistItemId == entries[1].PlaylistItemId {
		t.Fatalf("wrong queue: %+v", entries)
	}
	ready := func(c *client, index int) {
		c.json("POST", "/SyncPlay/Ready", map[string]string{"PlaylistItemId": entries[index].PlaylistItemId}, 204, nil)
	}
	state := func(want string) {
		var info struct{ State string }
		e.admin.json("GET", "/SyncPlay/"+id, nil, 200, &info)
		if info.State != want {
			t.Fatalf("state %s, want %s", info.State, want)
		}
	}
	ready(e.admin, 0)
	kid.json("POST", "/SyncPlay/Ready", map[string]any{"PlaylistItemId": entries[0].PlaylistItemId, "PositionTicks": 90000000}, 204, nil)
	if readSync(t, b, "Seek").Data.PositionTicks != 1234 {
		t.Fatal("missing position correction")
	}
	ready(kid, 1)
	state("Waiting")
	ready(kid, 0)
	first, second := readSync(t, a, "Unpause"), readSync(t, b, "Unpause")
	if first.Data.When.IsZero() || first.Data.When != second.Data.When || second.Data.PositionTicks != 1234 {
		t.Fatal("clients did not get a common play time and position")
	}
	state("Playing")
	kid.json("POST", "/SyncPlay/Pause", nil, 204, nil)
	state("Paused")
	kid.json("POST", "/SyncPlay/Seek", map[string]int{"PositionTicks": 5678}, 204, nil)
	if readSync(t, a, "Seek").Data.PositionTicks != 5678 {
		t.Fatal("seek not sent")
	}
	ready(kid, 0)
	ready(e.admin, 0)
	state("Paused")
	kid.json("POST", "/SyncPlay/Leave", nil, 204, nil)
	kid.json("POST", "/SyncPlay/Stop", nil, 403, nil)
	play(e.ids["alien"], 204)
	kid.json("POST", "/SyncPlay/Join", map[string]string{"GroupId": id}, 403, nil)
	var groups []any
	kid.json("GET", "/SyncPlay/List", nil, 200, &groups)
	if len(groups) != 0 {
		t.Fatal("restricted queue visible")
	}
	e.admin.json("POST", "/SyncPlay/Leave", nil, 204, nil)
	e.admin.json("GET", "/SyncPlay/"+id, nil, 404, nil)
}

func TestSyncPlayTimeoutAndAccountSwitch(t *testing.T) {
	e := start(t)
	e.setup()
	e.admin.json("POST", "/SyncPlay/New", map[string]string{"GroupName": "Cinema"}, 204, nil)
	e.admin.json("POST", "/SyncPlay/SetNewQueue", map[string]any{"PlayingQueue": []string{e.ids["cars"]}}, 204, nil)
	for _, job := range jf.Jobs() {
		if job.Name == "SyncPlay wait timeout" {
			if _, err := job.Run(time.Now().Add(31 * time.Second).UnixMilli()); err != nil {
				t.Fatal(err)
			}
		}
	}
	var list []struct{ State string }
	e.admin.json("GET", "/SyncPlay/List", nil, 200, &list)
	if len(list) != 1 || list[0].State != "Playing" {
		t.Fatalf("waiting group did not recover: %+v", list)
	}
	_, otherID := e.newUser("other", nil)
	other, err := jf.GetUser(otherID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jf.LogSessionActivity("Jellyfin Web", "12.4", "dev-sec", "Firefox", "", other); err != nil {
		t.Fatal(err)
	}
	if jf.SyncPlayUserActive(e.adminID) || jf.SyncPlayUserActive(otherID) {
		t.Fatal("group survived account switch")
	}
}

func TestSyncPlayQueueEdits(t *testing.T) {
	e := start(t)
	e.setup()
	ws := syncSocket(t, e.admin)
	post := func(path string, data any) { e.admin.json("POST", "/SyncPlay/"+path, data, 204, nil) }
	post("New", map[string]string{"GroupName": "Queue"})
	readSync(t, ws, "GroupJoined")
	post("SetNewQueue", map[string]any{"PlayingQueue": []string{e.ids["alien"], e.ids["cars"]}})
	first := readSync(t, ws, "PlayQueue").Data.Data.Playlist
	if len(first) != 2 {
		t.Fatal("queue missing")
	}
	post("Queue", map[string]any{"Mode": "QueueNext", "ItemIds": []string{e.ids["alien"]}})
	entries := readSync(t, ws, "PlayQueue").Data.Data.Playlist
	if len(entries) != 3 || entries[2] != first[1] {
		t.Fatalf("insert next: %v", entries)
	}
	post("MovePlaylistItem", map[string]any{"PlaylistItemId": entries[2].PlaylistItemId, "NewIndex": 0})
	moved := readSync(t, ws, "PlayQueue").Data.Data.Playlist
	if len(moved) != 3 || moved[0] != first[1] {
		t.Fatalf("move: %v", moved)
	}
	post("SetShuffleMode", map[string]string{"Mode": "Shuffle"})
	readSync(t, ws, "PlayQueue")
	post("SetShuffleMode", map[string]string{"Mode": "Sorted"})
	if !slices.Equal(moved, readSync(t, ws, "PlayQueue").Data.Data.Playlist) {
		t.Fatal("shuffle lost order")
	}
	post("RemoveFromPlaylist", map[string]any{"ClearPlaylist": true})
	kept := readSync(t, ws, "PlayQueue").Data.Data.Playlist
	if len(kept) != 1 || kept[0] != first[0] {
		t.Fatalf("clear should keep current entry: %v", kept)
	}
	post("Stop", nil)
	readSync(t, ws, "Stop")
}
