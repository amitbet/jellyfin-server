package jf

import (
	"sort"

	"github.com/amitbet/dynapp-agent/wasmserver"
)

// Migration is one schema step; applied once, in registration order
// sorted by Name (use "NNNN_pkg_desc").
type Migration struct {
	Name  string
	SQL   []string
	Apply func() error
}

var migrations []Migration

// AddMigration registers schema SQL. Call from init().
func AddMigration(name string, sql ...string) {
	migrations = append(migrations, Migration{Name: name, SQL: sql})
}

// AddDataMigration registers a replayable step that needs Go code to transform rows.
func AddDataMigration(name string, apply func() error) {
	migrations = append(migrations, Migration{Name: name, Apply: apply})
}

var startHooks []func() error

// OnStartup registers a function run after migrations on every start.
func OnStartup(fn func() error) { startHooks = append(startHooks, fn) }

// OnStart applies migrations and runs startup hooks.
func OnStart(_ *wasmserver.HookContext) error {
	if _, err := wasmserver.DB.Exec(`CREATE TABLE IF NOT EXISTS _migrations (name TEXT PRIMARY KEY, applied INTEGER)`); err != nil {
		return err
	}
	sort.SliceStable(migrations, func(i, j int) bool { return migrations[i].Name < migrations[j].Name })
	for _, m := range migrations {
		rows, err := wasmserver.DB.Query(`SELECT 1 FROM _migrations WHERE name = ?`, m.Name)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			continue
		}
		if m.Apply != nil {
			if err := m.Apply(); err != nil {
				return err
			}
		}
		for _, stmt := range m.SQL {
			if _, err := wasmserver.DB.Exec(stmt); err != nil {
				return err
			}
		}
		if _, err := wasmserver.DB.Exec(`INSERT INTO _migrations(name, applied) VALUES(?, strftime('%s','now'))`, m.Name); err != nil {
			return err
		}
	}
	for _, fn := range startHooks {
		if err := fn(); err != nil {
			return err
		}
	}
	return nil
}

// Job is background work run from onJob. Run returns ms until it wants
// to run again (0 = idle; it is polled again within MaxIdleMs).
//
// Jobs with a Key appear in /ScheduledTasks (Jellyfin's IScheduledTask).
// POST /ScheduledTasks/Running/{id} calls Trigger (default: TriggerJob,
// which the job sees through TakeJobRequest). Report progress with
// SetJobProgress / FinishJob (tasks.go).
type Job struct {
	Name                string
	Run                 func(nowMs int64) (int64, error)
	Key                 string // e.g. "RefreshLibrary"; "" hides the job from ScheduledTasks
	Description         string
	Category            string // e.g. "Library", "Maintenance"
	Hidden              bool
	DeferDuringPlayback bool
	Trigger             func() error // optional; called when an admin starts the task
	Cancel              func() error // optional; DELETE /ScheduledTasks/Running/{id}
}

var jobs []*Job

// AddJob registers background work. Call from init().
func AddJob(j *Job) { jobs = append(jobs, j) }

// MaxIdleMs bounds how long onJob sleeps when every job is idle.
const MaxIdleMs = 30_000

// OnJob runs every job once (each must keep its batch short, under ~5 s)
// and schedules the next wake-up.
func OnJob(ctx *wasmserver.HookContext) (int64, error) {
	if ctx != nil && ctx.Isolated {
		isolated = true
		invalidateConfig()
	}
	next := int64(MaxIdleMs)
	playing := playbackActive(ctx.Now)
	for _, j := range jobs {
		if playing && j.DeferDuringPlayback {
			next = min(next, 5000)
			continue
		}
		after, err := j.Run(ctx.Now)
		if err != nil {
			wasmserver.Log("error", "job", j.Name, err.Error())
			continue
		}
		if after > 0 && after < next {
			next = after
		}
	}
	if next < 100 {
		next = 100
	}
	return next, nil
}

// WebSocket is set by the core session code.
var WebSocket = func(ev *wasmserver.WSEvent) (*wasmserver.WSReply, error) {
	return &wasmserver.WSReply{Accept: false}, nil
}
