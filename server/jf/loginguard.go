// Sign-in throttling and owner recovery. Not in upstream Jellyfin: a
// PBKDF2 check costs ~0.3 s of the guest's serialized CPU under wasm, so
// unthrottled password guessing would block every other request. Failures
// are counted per client address and per user name (known or not) in
// SQLite and an exponential delay is enforced before any hashing.
package jf

import (
	"strings"
	"time"
)

const (
	loginFreeFailures = 5                // failures before a delay applies
	loginMaxDelay     = 15 * time.Minute // cap of the exponential delay
	loginFailureTTL   = time.Hour        // a key is forgotten after this quiet period
)

func init() {
	AddMigration("0008_core_login_failures", `CREATE TABLE IF NOT EXISTS _LoginFailures (Key TEXT PRIMARY KEY,
		Count INTEGER NOT NULL, LastFail INTEGER NOT NULL, BlockedUntil INTEGER NOT NULL)`)
}

// now is replaceable in tests.
var loginNow = time.Now

func loginKeys(username, remote string) []string {
	keys := []string{"user:" + strings.ToLower(strings.TrimSpace(username))}
	if ip := hostOnly(remote); ip != "" {
		keys = append(keys, "ip:"+strings.ToLower(ip))
	}
	return keys
}

// loginBlocked returns how long the caller must still wait, 0 when it may
// try now.
func loginBlocked(username, remote string) time.Duration {
	now := loginNow().UnixMilli()
	var wait int64
	for _, k := range loginKeys(username, remote) {
		var row struct {
			BlockedUntil int64 `json:"BlockedUntil"`
		}
		if ok, err := QueryOne(&row, `SELECT BlockedUntil FROM _LoginFailures WHERE Key = ?`, k); err == nil && ok && row.BlockedUntil-now > wait {
			wait = row.BlockedUntil - now
		}
	}
	return time.Duration(wait) * time.Millisecond
}

// loginDelay is the wait after the n-th consecutive failure.
func loginDelay(n int) time.Duration {
	if n < loginFreeFailures {
		return 0
	}
	shift := n - loginFreeFailures
	if shift > 20 {
		return loginMaxDelay
	}
	d := time.Second << shift
	if d > loginMaxDelay {
		d = loginMaxDelay
	}
	return d
}

func recordLoginFailure(username, remote string) {
	now := loginNow()
	for _, k := range loginKeys(username, remote) {
		var row struct {
			Count    int   `json:"Count"`
			LastFail int64 `json:"LastFail"`
		}
		ok, err := QueryOne(&row, `SELECT Count, LastFail FROM _LoginFailures WHERE Key = ?`, k)
		if err != nil {
			continue
		}
		n := 1
		if ok && now.UnixMilli()-row.LastFail < loginFailureTTL.Milliseconds() {
			n = row.Count + 1
		}
		until := now.Add(loginDelay(n)).UnixMilli()
		_, _ = Exec(`INSERT OR REPLACE INTO _LoginFailures(Key, Count, LastFail, BlockedUntil) VALUES(?,?,?,?)`, k, n, now.UnixMilli(), until)
	}
	_, _ = Exec(`DELETE FROM _LoginFailures WHERE LastFail < ?`, now.Add(-loginFailureTTL).UnixMilli())
}

func clearLoginFailures(username, remote string) {
	for _, k := range loginKeys(username, remote) {
		_, _ = Exec(`DELETE FROM _LoginFailures WHERE Key = ?`, k)
	}
}

// ClearLoginFailuresForUser forgets a user name's failures (owner recovery).
func ClearLoginFailuresForUser(username string) {
	_, _ = Exec(`DELETE FROM _LoginFailures WHERE Key = ?`, "user:"+strings.ToLower(strings.TrimSpace(username)))
}

// ErrLoginThrottled is returned while a client or user name must wait.
func errLoginThrottled() error {
	return Unauthorized("Too many failed sign-in attempts. Try again later.")
}

// isLastEnabledAdmin reports whether u is the only enabled administrator.
func isLastEnabledAdmin(u *User) bool {
	if !u.IsAdmin() || u.IsDisabled() {
		return false
	}
	users, err := Users()
	if err != nil {
		return true // fail safe: never lock the last admin out
	}
	for _, o := range users {
		if o.ID != u.ID && o.IsAdmin() && !o.IsDisabled() {
			return false
		}
	}
	return true
}

// RevokeAllUserAccess logs out every token of a user, ends its sessions
// and closes its WebSockets.
func RevokeAllUserAccess(userID string) error {
	if err := RevokeUserTokens(userID, ""); err != nil {
		return err
	}
	var rows []struct {
		ID string `json:"Id"`
	}
	if err := QueryRows(&rows, `SELECT Id FROM _Sessions WHERE UserId = ?`, userID); err != nil {
		return err
	}
	for _, r := range rows {
		_ = EndSession(r.ID)
	}
	closeUserSockets(userID)
	return nil
}

// RecoverUser is the owner recovery path: re-enables the account, clears
// its failure counters and, when password is not nil, sets a new one.
func RecoverUser(u *User, password *string) error {
	u.Policy.IsDisabled = false
	u.Policy.InvalidLoginAttemptCount = 0
	if password != nil {
		SetPassword(u, *password)
	}
	if err := SaveUser(u); err != nil {
		return err
	}
	ClearLoginFailuresForUser(u.Name)
	_ = LogActivity(ActivityEntry{Name: "User " + u.Name + " was recovered by the machine owner", Type: "UserPolicyUpdated", UserID: u.ID})
	return nil
}
