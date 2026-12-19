package jf

import (
	"testing"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
)

func TestPlaybackDefersLibraryWork(t *testing.T) {
	startDB(t)
	oldJobs := jobs
	t.Cleanup(func() { jobs = oldJobs })
	maintenance, scans := 0, 0
	jobs = []*Job{
		{Run: func(int64) (int64, error) { maintenance++; return 0, nil }},
		{DeferDuringPlayback: true, Run: func(int64) (int64, error) { scans++; return 0, nil }},
	}
	now := time.Now().UTC()
	source := "movie"
	session := &Session{ID: "player", LastActivityDate: now, LastPlaybackCheckIn: now,
		PlayState: PlayerStateInfo{MediaSourceID: &source}}
	tick := func(wantScans int) {
		t.Helper()
		if err := storeSession(session); err != nil {
			t.Fatal(err)
		}
		before := maintenance
		if _, err := OnJob(&wasmserver.HookContext{Now: now.UnixMilli()}); err != nil {
			t.Fatal(err)
		}
		if maintenance != before+1 || scans != wantScans {
			t.Fatalf("maintenance runs %d, scan runs %d, want %d", maintenance, scans, wantScans)
		}
	}
	tick(0)
	session.PlayState.IsPaused = true
	tick(1)
	session.PlayState.IsPaused = false
	tick(1)
	now = now.Add(65 * time.Second)
	session.LastActivityDate = now
	tick(2)
	session.LastPlaybackCheckIn = now
	tick(2)
	session.PlayState = NewPlayerState()
	tick(3)
}
