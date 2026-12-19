// Activity log: port of Jellyfin.Server.Implementations/Activity/
// ActivityManager.cs (EF entity ActivityLog, same columns).
//
// Cross-package API (stable):
//
//	jf.ActivityEntry{Name, Overview, ShortOverview, Type, ItemID, UserID, Severity}
//	jf.LogActivity(e ActivityEntry) error
package jf

import (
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

// QueryActivity is ActivityManager.GetPagedResultAsync (newest first).
func QueryActivity(startIndex, limit *int, minDate *time.Time, hasUserID *bool) ([]ActivityLogEntry, int, error) {
	where := ` WHERE 1=1`
	var args []any
	if minDate != nil {
		where += ` AND DateCreated >= ?`
		args = append(args, DBTime(*minDate))
	}
	if hasUserID != nil {
		if *hasUserID {
			where += ` AND UserId <> ?`
		} else {
			where += ` AND UserId = ?`
		}
		args = append(args, EmptyID)
	}
	var cnt struct {
		N int `json:"n"`
	}
	if _, err := QueryOne(&cnt, `SELECT COUNT(*) AS n FROM ActivityLogs`+where, args...); err != nil {
		return nil, 0, err
	}
	sql := `SELECT Id, Name, Overview, ShortOverview, Type, UserId, ItemId, DateCreated, LogSeverity FROM ActivityLogs` + where + ` ORDER BY DateCreated DESC, Id DESC`
	lim, off := -1, 0
	if limit != nil {
		lim = *limit
	}
	if startIndex != nil {
		off = *startIndex
	}
	sql += ` LIMIT ? OFFSET ?`
	args = append(args, lim, off)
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
