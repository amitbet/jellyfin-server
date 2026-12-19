// Activity log: port of Jellyfin.Server.Implementations/Activity/
// ActivityManager.cs (EF entity ActivityLog, same columns).
//
// Cross-package API (stable):
//
//	jf.ActivityEntry{Name, Overview, ShortOverview, Type, ItemID, UserID, Severity}
//	jf.LogActivity(e ActivityEntry) error
package jf

import (
	"strings"
	"time"
)

func init() {
	AddMigration("0005_core_activity",
		`CREATE TABLE IF NOT EXISTS ActivityLogs (Id INTEGER PRIMARY KEY AUTOINCREMENT, Name TEXT NOT NULL,
			Overview TEXT, ShortOverview TEXT, Type TEXT NOT NULL, UserId TEXT NOT NULL, ItemId TEXT,
			DateCreated TEXT NOT NULL, LogSeverity TEXT NOT NULL, RowVersion INTEGER NOT NULL DEFAULT 0)`,
		`CREATE INDEX IF NOT EXISTS IX_ActivityLogs_DateCreated ON ActivityLogs(DateCreated)`)
}

// ActivityEntry is a new activity log entry.
type ActivityEntry struct {
	Name          string
	Overview      string
	ShortOverview string
	Type          string
	ItemID        string
	UserID        string
	Severity      string // Trace, Debug, Information (default), Warning, Error, Critical
}

// ActivityLogEntry ports MediaBrowser.Model/Activity/ActivityLogEntry.cs.
type ActivityLogEntry struct {
	ID                  int64   `json:"Id"`
	Name                string  `json:"Name"`
	Overview            *string `json:"Overview,omitempty"`
	ShortOverview       *string `json:"ShortOverview,omitempty"`
	Type                string  `json:"Type"`
	ItemID              *string `json:"ItemId,omitempty"`
	Date                Time    `json:"Date"`
	UserID              string  `json:"UserId"`
	UserPrimaryImageTag *string `json:"UserPrimaryImageTag,omitempty"`
	Severity            string  `json:"Severity"`
}

// LogActivity is ActivityManager.CreateAsync (+ EntryCreated → websocket).
func LogActivity(e ActivityEntry) error {
	if e.Severity == "" {
		e.Severity = "Information"
	}
	uid := FormatID(e.UserID)
	if uid == "" {
		uid = EmptyID
	}
	nz := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	if _, err := Exec(`INSERT INTO ActivityLogs(Name, Overview, ShortOverview, Type, UserId, ItemId, DateCreated, LogSeverity) VALUES(?,?,?,?,?,?,?,?)`,
		e.Name, nz(e.Overview), nz(e.ShortOverview), e.Type, uid, nz(e.ItemID), DBTime(time.Now()), e.Severity); err != nil {
		return err
	}
	notifyActivityLog()
	return nil
}

type activityRow struct {
	ID            int64   `json:"Id"`
	Name          string  `json:"Name"`
	Overview      *string `json:"Overview"`
	ShortOverview *string `json:"ShortOverview"`
	Type          string  `json:"Type"`
	UserID        string  `json:"UserId"`
	ItemID        *string `json:"ItemId"`
	DateCreated   string  `json:"DateCreated"`
	LogSeverity   string  `json:"LogSeverity"`
}

// ActivityQuery mirrors the dashboard's ActivityLogQuery.
type ActivityQuery struct {
	StartIndex, Limit                                               int
	MinDate, MaxDate                                                *time.Time
	HasUserID                                                       *bool
	Name, Overview, ShortOverview, Type, ItemID, Username, Severity string
	SortBy, SortOrder                                               []string
}

// QueryActivity is ActivityManager.GetPagedResultAsync.
func QueryActivity(q ActivityQuery) ([]ActivityLogEntry, int, error) {
	where := ` FROM ActivityLogs a LEFT JOIN Users u ON u.Id=a.UserId WHERE 1=1`
	var args []any
	if q.MinDate != nil {
		where += " AND a.DateCreated >= ?"
		args = append(args, DBTime(*q.MinDate))
	}
	if q.MaxDate != nil {
		where += " AND a.DateCreated <= ?"
		args = append(args, DBTime(*q.MaxDate))
	}
	for _, f := range []struct{ column, value string }{{"a.Name", q.Name}, {"a.Overview", q.Overview}, {"a.ShortOverview", q.ShortOverview}, {"a.Type", q.Type}, {"u.Username", q.Username}} {
		if f.value != "" {
			where += " AND " + f.column + " LIKE ?"
			args = append(args, "%"+f.value+"%")
		}
	}
	if q.ItemID != "" {
		where += " AND a.ItemId = ?"
		args = append(args, FormatID(q.ItemID))
	}
	if q.Severity != "" {
		where += " AND a.LogSeverity = ? COLLATE NOCASE"
		args = append(args, q.Severity)
	}
	if q.HasUserID != nil {
		if *q.HasUserID {
			where += ` AND UserId <> ?`
		} else {
			where += ` AND UserId = ?`
		}
		args = append(args, EmptyID)
	}
	var cnt struct {
		N int `json:"n"`
	}
	if _, err := QueryOne(&cnt, `SELECT COUNT(*) AS n`+where, args...); err != nil {
		return nil, 0, err
	}
	// Only mapped column names enter the ORDER BY clause. Upstream spells
	// the Overview enum member "Overiew".
	columns := map[string]string{"name": "a.Name", "overiew": "a.Overview", "overview": "a.Overview", "shortoverview": "a.ShortOverview", "type": "a.Type", "datecreated": "a.DateCreated", "username": "u.Username", "logseverity": "a.LogSeverity"}
	var order []string
	for i, field := range q.SortBy {
		column, ok := columns[strings.ToLower(field)]
		if !ok {
			return nil, 0, BadRequest("Invalid activity sort field")
		}
		if len(q.SortOrder) > 0 && strings.EqualFold(q.SortOrder[min(i, len(q.SortOrder)-1)], "Descending") {
			column += " DESC"
		}
		order = append(order, column)
	}
	if len(order) == 0 {
		order = append(order, "a.DateCreated DESC")
	}
	order = append(order, "a.Id DESC")
	sql := `SELECT a.Id, a.Name, a.Overview, a.ShortOverview, a.Type, a.UserId, a.ItemId, a.DateCreated, a.LogSeverity` + where + " ORDER BY " + strings.Join(order, ", ") + " LIMIT ? OFFSET ?"
	args = append(args, q.Limit, q.StartIndex)
	var rows []activityRow
	if err := QueryRows(&rows, sql, args...); err != nil {
		return nil, 0, err
	}
	out := make([]ActivityLogEntry, 0, len(rows))
	for _, r := range rows {
		t, _ := ParseTime(r.DateCreated)
		out = append(out, ActivityLogEntry{ID: r.ID, Name: r.Name, Overview: r.Overview, ShortOverview: r.ShortOverview,
			Type: r.Type, ItemID: r.ItemID, Date: NewTime(t), UserID: r.UserID, Severity: r.LogSeverity})
	}
	return out, cnt.N, nil
}

// pruneActivity is the CleanActivityLogTask (ActivityLogRetentionDays).
func pruneActivity() {
	days := ServerConfig().ActivityLogRetentionDays
	if days == nil || *days <= 0 {
		return
	}
	_, _ = Exec(`DELETE FROM ActivityLogs WHERE DateCreated < ?`, DBTime(time.Now().AddDate(0, 0, -*days)))
}
