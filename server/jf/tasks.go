// Scheduled tasks: the parts of Emby.Server.Implementations/ScheduledTasks/
// TaskManager.cs and Jellyfin.Api/Helpers/ScheduledTaskHelpers.cs the API
// needs, backed by jf.AddJob jobs. State is in SQLite (_JobState) so the
// isolated worker and request handlers agree.
//
// Cross-package API (stable):
//
//	jf.TriggerJob(name) error            request a run (sets a flag)
//	jf.TakeJobRequest(name) (bool, error) consume the flag inside Job.Run
//	jf.SetJobProgress(name, pct float64) mark Running with progress (0-100)
//	jf.FinishJob(name, status, errMsg)   status Completed|Failed|Cancelled|Aborted
package jf

import (
	"time"
)

func init() {
	AddMigration("0006_core_jobs", `CREATE TABLE IF NOT EXISTS _JobState (Name TEXT PRIMARY KEY, Requested INTEGER NOT NULL DEFAULT 0,
		Running INTEGER NOT NULL DEFAULT 0, Progress REAL, StartTime TEXT, EndTime TEXT, Status TEXT, Error TEXT)`)
}

// TaskResult ports MediaBrowser.Model/Tasks/TaskResult.cs.
type TaskResult struct {
	StartTimeUtc     Time    `json:"StartTimeUtc"`
	EndTimeUtc       Time    `json:"EndTimeUtc"`
	Status           string  `json:"Status"`
	Name             string  `json:"Name"`
	Key              string  `json:"Key"`
	ID               string  `json:"Id"`
	ErrorMessage     *string `json:"ErrorMessage,omitempty"`
	LongErrorMessage *string `json:"LongErrorMessage,omitempty"`
}

// TaskTriggerInfo ports MediaBrowser.Model/Tasks/TaskTriggerInfo.cs.
type TaskTriggerInfo struct {
	Type            string  `json:"Type"`
	TimeOfDayTicks  *int64  `json:"TimeOfDayTicks,omitempty"`
	IntervalTicks   *int64  `json:"IntervalTicks,omitempty"`
	DayOfWeek       *string `json:"DayOfWeek,omitempty"`
	MaxRuntimeTicks *int64  `json:"MaxRuntimeTicks,omitempty"`
}

// TaskInfo ports MediaBrowser.Model/Tasks/TaskInfo.cs.
type TaskInfo struct {
	Name                      string            `json:"Name"`
	State                     string            `json:"State"`
	CurrentProgressPercentage *float64          `json:"CurrentProgressPercentage,omitempty"`
	ID                        string            `json:"Id"`
	LastExecutionResult       *TaskResult       `json:"LastExecutionResult,omitempty"`
	Triggers                  []TaskTriggerInfo `json:"Triggers"`
	Description               string            `json:"Description"`
	Category                  string            `json:"Category"`
	IsHidden                  bool              `json:"IsHidden"`
	Key                       string            `json:"Key"`
}

type jobState struct {
	Name      string   `json:"Name"`
	Requested Bool     `json:"Requested"`
	Running   Bool     `json:"Running"`
	Progress  *float64 `json:"Progress"`
	StartTime *string  `json:"StartTime"`
	EndTime   *string  `json:"EndTime"`
	Status    *string  `json:"Status"`
	Error     *string  `json:"Error"`
}

// TaskID is the scheduled-task id of a job (MD5 of its key, like
// upstream's GetType().FullName.GetMD5()).
func TaskID(j *Job) string { return MD5ID(j.Key) }

// Jobs returns the registered jobs.
func Jobs() []*Job { return jobs }

func ensureJobRow(name string) {
	_, _ = Exec(`INSERT OR IGNORE INTO _JobState(Name) VALUES(?)`, name)
}

// TriggerJob requests a run of the named job.
func TriggerJob(name string) error {
	ensureJobRow(name)
	_, err := Exec(`UPDATE _JobState SET Requested = 1 WHERE Name = ?`, name)
	return err
}

// TakeJobRequest reports and clears a pending run request.
func TakeJobRequest(name string) (bool, error) {
	res, err := Exec(`UPDATE _JobState SET Requested = 0 WHERE Name = ? AND Requested = 1`, name)
	if err != nil {
		return false, err
	}
	return res.Changes > 0, nil
}

// SetJobProgress marks a job running with a progress percentage.
func SetJobProgress(name string, pct float64) {
	ensureJobRow(name)
	var st jobState
	_, _ = QueryOne(&st, `SELECT Name, Running FROM _JobState WHERE Name = ?`, name)
	if !st.Running {
		_, _ = Exec(`UPDATE _JobState SET Running = 1, Progress = ?, StartTime = ? WHERE Name = ?`, pct, DBTime(time.Now()), name)
		NotifyScheduledTasks(true)
		return
	}
	_, _ = Exec(`UPDATE _JobState SET Progress = ? WHERE Name = ?`, pct, name)
	NotifyScheduledTasks(false)
}

// FinishJob records the end of a run.
func FinishJob(name, status, errMsg string) {
	ensureJobRow(name)
	if status == "" {
		status = "Completed"
	}
	var e any
	if errMsg != "" {
		e = errMsg
	}
	_, _ = Exec(`UPDATE _JobState SET Running = 0, Progress = NULL, EndTime = ?, Status = ?, Error = ?,
		StartTime = COALESCE(StartTime, ?) WHERE Name = ?`, DBTime(time.Now()), status, e, DBTime(time.Now()), name)
	NotifyScheduledTasks(true)
}

// TaskInfos is ScheduledTaskHelpers.GetTaskInfo for every keyed job.
func TaskInfos() []TaskInfo {
	states := map[string]jobState{}
	var rows []jobState
	_ = QueryRows(&rows, `SELECT Name, Requested, Running, Progress, StartTime, EndTime, Status, Error FROM _JobState`)
	for _, r := range rows {
		states[r.Name] = r
	}
	out := []TaskInfo{}
	for _, j := range jobs {
		if j.Key == "" {
			continue
		}
		st := states[j.Name]
		ti := TaskInfo{Name: j.Name, State: "Idle", ID: TaskID(j), Triggers: []TaskTriggerInfo{},
			Description: j.Description, Category: j.Category, IsHidden: j.Hidden, Key: j.Key}
		if st.Running {
			ti.State = "Running"
			ti.CurrentProgressPercentage = st.Progress
		} else if st.Requested {
			ti.State = "Running"
		}
		if st.EndTime != nil && st.Status != nil {
			end, _ := ParseTime(*st.EndTime)
			start := end
			if st.StartTime != nil {
				start, _ = ParseTime(*st.StartTime)
			}
			ti.LastExecutionResult = &TaskResult{StartTimeUtc: NewTime(start), EndTimeUtc: NewTime(end), Status: *st.Status,
				Name: j.Name, Key: j.Key, ID: ti.ID, ErrorMessage: st.Error}
		}
		out = append(out, ti)
	}
	sortTasks(out)
	return out
}

func sortTasks(t []TaskInfo) {
	for i := 1; i < len(t); i++ {
		for k := i; k > 0 && t[k].Name < t[k-1].Name; k-- {
			t[k], t[k-1] = t[k-1], t[k]
		}
	}
}

// JobByTaskID finds a keyed job by its task id (case-insensitive).
func JobByTaskID(id string) *Job {
	id = FormatID(id)
	for _, j := range jobs {
		if j.Key != "" && TaskID(j) == id {
			return j
		}
	}
	return nil
}
