// Port of MediaBrowser.Controller/SyncPlay/Queue/PlayQueueManager.cs and
// GroupStates/{Idle,Waiting,Paused,Playing}GroupState.cs.
package api

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/amitbet/jellyfin-server/server/jf"
)

type syncRequest struct {
	GroupName, GroupId, Mode, PlaylistItemId               string
	PlayingQueue, ItemIds, PlaylistItemIds                 []string
	PlayingItemPosition, NewIndex                          int
	StartPositionTicks, PositionTicks, Ping                int64
	ClearPlaylist, ClearPlayingItem, IgnoreWait, IsPlaying bool
	When                                                   time.Time
}
type syncItem struct{ ItemId, PlaylistItemId string }
type syncQueue struct {
	Playlist                []syncItem
	Original                []syncItem
	PlayingItemIndex        int
	StartPositionTicks      int64
	IsPlaying               bool
	RepeatMode, ShuffleMode string
}

func (g *syncGroup) ids() []string {
	ids := make([]string, len(g.Queue.Playlist))
	for i, v := range g.Queue.Playlist {
		ids[i] = v.ItemId
	}
	return ids
}
func (q *syncQueue) index(id string) int {
	id = jf.FormatID(id)
	return slices.IndexFunc(q.Playlist, func(v syncItem) bool { return v.PlaylistItemId == id })
}
func (q *syncQueue) current() string {
	if q.PlayingItemIndex < 0 || q.PlayingItemIndex >= len(q.Playlist) {
		return jf.EmptyID
	}
	return q.Playlist[q.PlayingItemIndex].PlaylistItemId
}
func (g *syncGroup) queueUpdate(target, reason string) {
	q := g.Queue
	// Snapshot the playlist before any later edits in this transition.
	g.update(target, "PlayQueue", map[string]any{"Reason": reason, "LastUpdate": g.Updated, "Playlist": slices.Clone(q.Playlist), "PlayingItemIndex": q.PlayingItemIndex, "StartPositionTicks": g.position(), "IsPlaying": q.IsPlaying, "RepeatMode": q.RepeatMode, "ShuffleMode": q.ShuffleMode})
}
func (g *syncGroup) state(state, reason string) {
	g.Recovering = reason == "Buffer"
	g.Deadline = 0
	if state == "Waiting" {
		g.Deadline = g.Updated.UnixMilli() + 30000
	}
	if g.State == state {
		return
	}
	g.State = state
	g.update("", "StateUpdate", map[string]string{"State": state, "Reason": reason})
}
func (g *syncGroup) position() int64 {
	ticks := g.Queue.StartPositionTicks
	if g.State == "Playing" && g.Updated.After(g.Anchor) {
		ticks += g.Updated.Sub(g.Anchor).Nanoseconds() / 100
	}
	return ticks
}
func (g *syncGroup) freeze() {
	g.Queue.StartPositionTicks = g.position()
	g.Anchor = g.Updated
}
func (g *syncGroup) command(cmd string) {
	g.commandTo("", cmd)
}
func (g *syncGroup) commandTo(target, cmd string) {
	when := g.Updated
	if cmd == "Unpause" {
		delay := int64(500)
		for _, m := range g.Members {
			delay = max(delay, m.Ping*2)
		}
		when = when.Add(time.Duration(delay) * time.Millisecond)
		g.Anchor = when
	}
	g.send(target, "SyncPlayCommand", map[string]any{"GroupId": g.GroupId, "PlaylistItemId": g.Queue.current(), "When": when, "EmittedAt": g.Updated, "Command": cmd, "PositionTicks": g.Queue.StartPositionTicks})
}
func (g *syncGroup) resumeIfReady() {
	if g.State != "Waiting" || len(g.Members) == 0 {
		return
	}
	for _, m := range g.Members {
		if !m.Ready && !m.IgnoreWait {
			return
		}
	}
	g.finishWait()
}
func (g *syncGroup) finishWait() {
	if g.Queue.IsPlaying {
		g.state("Playing", "Ready")
		g.command("Unpause")
	} else {
		g.state("Paused", "Ready")
		g.command("Pause")
	}
}
func (g *syncGroup) wait(reason string) {
	for _, m := range g.Members {
		m.Ready = false
	}
	g.state("Waiting", reason)
	g.resumeIfReady()
}
func (g *syncGroup) stop() {
	g.command("Stop")
	g.Queue = syncQueue{RepeatMode: g.Queue.RepeatMode, ShuffleMode: g.Queue.ShuffleMode, PlayingItemIndex: -1}
	g.state("Idle", "Stop")
}
func (g *syncGroup) adopt(s *jf.Session) error {
	var playing struct{ Id string }
	if json.Unmarshal(s.NowPlayingItem, &playing) != nil || jf.IsEmptyID(playing.Id) {
		return nil
	}
	var queue []struct{ Id string }
	_ = json.Unmarshal(s.NowPlayingQueue, &queue)
	var ids []string
	for _, it := range queue {
		ids = append(ids, jf.FormatID(it.Id))
	}
	index := slices.Index(ids, jf.FormatID(playing.Id))
	if index < 0 {
		ids = []string{playing.Id}
		index = 0
	}
	var pos int64
	if s.PlayState.PositionTicks != nil {
		pos = *s.PlayState.PositionTicks
	}
	return g.play(ids, index, pos, !s.PlayState.IsPaused)
}

const maxSyncItems = 1000

func syncItems(ids []string) ([]syncItem, error) {
	if len(ids) == 0 || len(ids) > maxSyncItems {
		return nil, jf.BadRequest("Invalid queue size")
	}
	out := make([]syncItem, len(ids))
	for i, id := range ids {
		if jf.IsEmptyID(id) {
			return nil, jf.BadRequest("Invalid item ID")
		}
		out[i] = syncItem{jf.FormatID(id), jf.NewID()}
	}
	return out, nil
}
func (g *syncGroup) play(ids []string, index int, pos int64, playing bool) error {
	if index < 0 || index >= len(ids) || pos < 0 {
		return jf.BadRequest("Invalid start position")
	}
	items, err := syncItems(ids)
	if err != nil {
		return err
	}
	g.Queue = syncQueue{Playlist: items, PlayingItemIndex: index, StartPositionTicks: pos, IsPlaying: playing, ShuffleMode: "Sorted", RepeatMode: g.Queue.RepeatMode}
	g.Anchor = g.Updated
	g.queueUpdate("", "NewPlaylist")
	g.wait("Play")
	return nil
}
func (g *syncGroup) apply(sid, action string, r syncRequest) error {
	q := &g.Queue
	m := g.Members[sid]
	switch action {
	case "Ping":
		m.Ping = min(max(0, r.Ping), 2500)
		return nil
	case "SetIgnoreWait":
		m.IgnoreWait = r.IgnoreWait
		g.resumeIfReady()
		return nil
	case "SetNewQueue":
		return g.play(r.PlayingQueue, r.PlayingItemPosition, r.StartPositionTicks, true)
	case "Stop":
		g.stop()
		return nil
	case "Queue":
		if len(q.Playlist) == 0 {
			return g.play(r.ItemIds, 0, 0, true)
		}
	}
	if len(q.Playlist) == 0 {
		return jf.BadRequest("No active queue")
	}
	current := q.current()
	index := q.index(r.PlaylistItemId)
	switch action {
	case "Ready", "Buffering", "NextItem", "PreviousItem":
		if index != q.PlayingItemIndex {
			if action == "Ready" || action == "Buffering" {
				m.Ready = false
			}
			g.queueUpdate(sid, "SetCurrentItem")
			return nil
		}
	}
	switch action {
	case "Pause":
		g.freeze()
		q.IsPlaying = false
		g.state("Paused", "Pause")
		g.command("Pause")
	case "Unpause":
		if g.State == "Playing" {
			return nil
		}
		q.IsPlaying = true
		if g.State == "Waiting" {
			g.finishWait()
		} else {
			g.state("Playing", "Unpause")
			g.command("Unpause")
		}
	case "Seek":
		if r.PositionTicks < 0 {
			return jf.BadRequest("Invalid seek position")
		}
		q.StartPositionTicks = r.PositionTicks
		g.Anchor = g.Updated
		g.command("Seek")
		g.wait("Seek")
	case "Buffering":
		m.Ready = false
		if !m.IgnoreWait && g.State == "Playing" {
			g.freeze()
			g.command("Pause")
			g.state("Waiting", "Buffer")
		}
	case "Ready":
		// A stale readiness report after seeking must not start the group at
		// different positions. Account for transit only with a synchronized clock.
		if g.State == "Waiting" {
			elapsed := g.Updated.Sub(r.When)
			pos := max(int64(0), r.PositionTicks)
			if r.IsPlaying && elapsed >= -2*time.Second && elapsed <= 2*time.Second {
				pos += elapsed.Nanoseconds() / 100
			}
			tolerance := int64(5_000_000)
			if r.IsPlaying && g.Recovering {
				tolerance = 600_000_000
			}
			if delta := q.StartPositionTicks - pos; delta > tolerance || delta < -tolerance {
				m.Ready = false
				g.commandTo(sid, "Seek")
				return nil
			}
		}
		m.Ready = true
		g.resumeIfReady()
	case "SetRepeatMode":
		if r.Mode != "RepeatNone" && r.Mode != "RepeatAll" && r.Mode != "RepeatOne" {
			return jf.BadRequest("Invalid repeat mode")
		}
		q.RepeatMode = r.Mode
		g.queueUpdate("", "RepeatMode")
	case "SetShuffleMode":
		if r.Mode != "Sorted" && r.Mode != "Shuffle" {
			return jf.BadRequest("Invalid shuffle mode")
		}
		if r.Mode == q.ShuffleMode {
			return nil
		}
		if r.Mode == "Shuffle" {
			q.Original = slices.Clone(q.Playlist)
			rand.Shuffle(len(q.Playlist), func(i, j int) { q.Playlist[i], q.Playlist[j] = q.Playlist[j], q.Playlist[i] })
		} else {
			q.Playlist = q.Original
			q.Original = nil
		}
		q.ShuffleMode = r.Mode
		q.PlayingItemIndex = q.index(current)
		g.queueUpdate("", "ShuffleMode")
	case "Queue":
		if len(q.Playlist)+len(r.ItemIds) > maxSyncItems {
			return jf.BadRequest("Queue too long")
		}
		items, err := syncItems(r.ItemIds)
		if err != nil {
			return err
		}
		if r.Mode == "" {
			r.Mode = "Queue"
		}
		at := len(q.Playlist)
		if r.Mode == "QueueNext" {
			at = q.PlayingItemIndex + 1
		} else if r.Mode != "Queue" {
			return jf.BadRequest("Invalid queue mode")
		}
		q.Playlist = slices.Insert(q.Playlist, at, items...)
		if q.ShuffleMode == "Shuffle" {
			q.Original = append(q.Original, items...)
		}
		g.queueUpdate("", r.Mode)
	case "MovePlaylistItem":
		if index < 0 || r.NewIndex < 0 || r.NewIndex >= len(q.Playlist) {
			return jf.BadRequest("Invalid queue index")
		}
		item := q.Playlist[index]
		q.Playlist = slices.Insert(slices.Delete(q.Playlist, index, index+1), r.NewIndex, item)
		q.PlayingItemIndex = q.index(current)
		g.queueUpdate("", "MoveItem")
	case "RemoveFromPlaylist":
		remove := map[string]bool{}
		for _, id := range r.PlaylistItemIds {
			remove[jf.FormatID(id)] = true
		}
		drop := func(it syncItem) bool {
			if r.ClearPlaylist {
				return r.ClearPlayingItem || it.PlaylistItemId != current
			}
			return remove[it.PlaylistItemId]
		}
		next := 0
		for _, it := range q.Playlist[:q.PlayingItemIndex] {
			if !drop(it) {
				next++
			}
		}
		q.Playlist = slices.DeleteFunc(q.Playlist, drop)
		q.Original = slices.DeleteFunc(q.Original, drop)
		if len(q.Playlist) == 0 {
			g.stop()
			return nil
		}
		q.PlayingItemIndex = q.index(current)
		if q.PlayingItemIndex < 0 {
			q.PlayingItemIndex = min(next, len(q.Playlist)-1)
			q.StartPositionTicks = 0
			g.Anchor = g.Updated
		}
		g.queueUpdate("", "RemoveItems")
		if q.current() != current {
			g.wait(action)
		}
	case "SetPlaylistItem", "NextItem", "PreviousItem":
		reason := action
		if action == "SetPlaylistItem" {
			reason = "SetCurrentItem"
			if index < 0 {
				return jf.BadRequest("Unknown playlist item")
			}
		} else if q.RepeatMode != "RepeatOne" {
			if action == "NextItem" {
				index++
			} else {
				index--
			}
			if index < 0 || index >= len(q.Playlist) {
				if q.RepeatMode != "RepeatAll" {
					g.stop()
					return nil
				}
				index = (index + len(q.Playlist)) % len(q.Playlist)
			}
		}
		q.PlayingItemIndex = index
		q.StartPositionTicks = 0
		g.Anchor = g.Updated
		q.IsPlaying = true
		g.queueUpdate("", reason)
		g.wait(action)
	}
	return nil
}
