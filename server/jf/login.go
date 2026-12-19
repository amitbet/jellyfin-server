// Sign-in: port of SessionManager.AuthenticateNewSessionInternal /
// GetAuthorizationToken (Emby.Server.Implementations/Session/SessionManager.cs)
// and Emby.Server.Implementations/QuickConnect/QuickConnectManager.cs.
package jf

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// AuthenticationRequest ports MediaBrowser.Controller/Session/AuthenticationRequest.cs.
type AuthenticationRequest struct {
	Username       string
	UserID         string
	Password       string
	App            string
	AppVersion     string
	DeviceID       string
	DeviceName     string
	RemoteEndPoint string
}

// AuthenticationResult ports MediaBrowser.Controller/Authentication/AuthenticationResult.cs.
type AuthenticationResult struct {
	User        UserDto        `json:"User"`
	SessionInfo SessionInfoDto `json:"SessionInfo"`
	AccessToken string         `json:"AccessToken"`
	ServerID    string         `json:"ServerId"`
}

// AuthenticateNewSession signs a user in (enforcePassword false is
// AuthenticateDirect, used by Quick Connect).
func AuthenticateNewSession(r AuthenticationRequest, enforcePassword bool) (*AuthenticationResult, error) {
	if r.App == "" || r.DeviceID == "" || r.DeviceName == "" || r.AppVersion == "" {
		return nil, BadRequest("Value cannot be null or empty.")
	}
	var user *User
	var err error
	if !IsEmptyID(r.UserID) {
		if user, err = GetUser(r.UserID); err != nil {
			return nil, err
		}
	}
	if user == nil {
		if user, err = GetUserByName(r.Username); err != nil {
			return nil, err
		}
	}
	if enforcePassword {
		if user, err = AuthenticateUser(r.Username, r.Password, r.RemoteEndPoint, true); err != nil {
			return nil, err
		}
	}
	if user == nil {
		_ = LogActivity(ActivityEntry{Name: "Failed login attempt by " + r.Username, Type: "AuthenticationFailed",
			ShortOverview: "IP address: " + r.RemoteEndPoint, UserID: EmptyID, Severity: "Error"})
		return nil, Unauthorized("Invalid username or password entered.")
	}
	if r.DeviceID != "" && !CanAccessDevice(user, r.DeviceID) {
		return nil, Forbidden("User is not allowed access from this device.")
	}
	if max := user.Policy.MaxActiveSessions; max >= 1 {
		var n struct {
			N int `json:"n"`
		}
		if _, err := QueryOne(&n, `SELECT COUNT(*) AS n FROM _Sessions WHERE UserId = ?`, user.ID); err == nil && n.N >= max {
			return nil, Forbidden("User is at their maximum number of sessions.")
		}
	}
	existing, err := DevicesWhere(r.DeviceID, user.ID)
	if err != nil {
		return nil, err
	}
	for i := range existing {
		_ = Logout(&existing[i])
	}
	dev, err := CreateDevice(user.ID, r.App, r.AppVersion, r.DeviceName, r.DeviceID)
	if err != nil {
		return nil, err
	}
	s, err := LogSessionActivity(r.App, r.AppVersion, r.DeviceID, r.DeviceName, r.RemoteEndPoint, user)
	if err != nil {
		return nil, err
	}
	counts, _ := sessionConnCounts()
	res := &AuthenticationResult{User: UserDtoOf(user, r.RemoteEndPoint), SessionInfo: SessionDto(s, counts[s.ID]),
		AccessToken: dev.AccessToken, ServerID: SystemID()}
	_ = LogActivity(ActivityEntry{Name: user.Name + " is online from " + r.DeviceName, Type: "SessionStarted",
		ShortOverview: "IP address: " + r.RemoteEndPoint, UserID: user.ID})
	return res, nil
}

// ---- Quick Connect ----

// QuickConnectResult ports MediaBrowser.Model/QuickConnect/QuickConnectResult.cs.
type QuickConnectResult struct {
	Authenticated bool   `json:"Authenticated"`
	Secret        string `json:"Secret"`
	Code          string `json:"Code"`
	DeviceID      string `json:"DeviceId"`
	DeviceName    string `json:"DeviceName"`
	AppName       string `json:"AppName"`
	AppVersion    string `json:"AppVersion"`
	DateAdded     Time   `json:"DateAdded"`
}

const quickConnectTimeout = 10 * time.Minute

func init() {
	AddMigration("0007_core_quickconnect", `CREATE TABLE IF NOT EXISTS _QuickConnect (Code TEXT PRIMARY KEY, Secret TEXT NOT NULL UNIQUE,
		Data TEXT NOT NULL, Added INTEGER NOT NULL, Auth TEXT, AuthTime INTEGER)`)
	AddMigration("0009_core_quickconnect_ip", `ALTER TABLE _QuickConnect ADD COLUMN Ip TEXT NOT NULL DEFAULT ''`)
}

// QuickConnectEnabled is IQuickConnect.IsEnabled.
func QuickConnectEnabled() bool { return ServerConfig().QuickConnectAvailable }

func assertQuickConnect() error {
	if !QuickConnectEnabled() {
		return Unauthorized("Quick connect is not active on this server")
	}
	pruneQuickConnect(time.Now().UnixMilli())
	return nil
}

func pruneQuickConnect(nowMs int64) {
	min := nowMs - quickConnectTimeout.Milliseconds()
	_, _ = Exec(`DELETE FROM _QuickConnect WHERE Added < ? AND (AuthTime IS NULL OR AuthTime < ?)`, min, min)
}

var quickConnectCode = func() string {
	var raw [4]byte
	scale := uint32(0xFFFFFFFF)
	for scale == 0xFFFFFFFF {
		_, _ = rand.Read(raw[:])
		scale = binary.LittleEndian.Uint32(raw[:])
	}
	min, max := 100000, 1000000
	return strconv.Itoa(int(float64(min) + float64(max-min)*(float64(scale)/float64(0xFFFFFFFF))))
}

// quickConnectPerIP caps pending requests a single client address may
// hold (not upstream: codes are six digits, so a flood of requests would
// make a guessed code likely to hit someone's pending request).
const quickConnectPerIP = 10

// QuickConnectInitiate is TryConnect. remoteIP is the caller's address;
// each address may hold at most quickConnectPerIP pending requests, and a
// code that is already pending is never reused (upstream's dictionary
// insert would fail on a duplicate code; INSERT OR REPLACE would silently
// hand the other device's pending request to this one).
func QuickConnectInitiate(a *AuthInfo, remoteIP string) (*QuickConnectResult, error) {
	if a == nil || a.DeviceID == "" || a.Device == "" || a.Client == "" || a.Version == "" {
		return nil, BadRequest("Value cannot be null or empty.")
	}
	if err := assertQuickConnect(); err != nil {
		return nil, err
	}
	var n struct {
		N int `json:"n"`
	}
	if _, err := QueryOne(&n, `SELECT COUNT(*) AS n FROM _QuickConnect WHERE Ip = ? AND Auth IS NULL`, remoteIP); err != nil {
		return nil, err
	}
	if n.N >= quickConnectPerIP {
		return nil, &HTTPError{Status: 429, Message: "Too many pending Quick Connect requests."}
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	r := &QuickConnectResult{Secret: strings.ToUpper(hex.EncodeToString(b)), DeviceID: a.DeviceID,
		DeviceName: a.Device, AppName: a.Client, AppVersion: a.Version, DateAdded: Now()}
	for attempt := 0; ; attempt++ {
		r.Code = quickConnectCode()
		data, _ := json.Marshal(r)
		res, err := Exec(`INSERT OR IGNORE INTO _QuickConnect(Code, Secret, Data, Added, Ip) VALUES(?,?,?,?,?)`, r.Code, r.Secret, string(data), r.DateAdded.UnixMilli(), remoteIP)
		if err != nil {
			return nil, err
		}
		if res.Changes > 0 {
			return r, nil
		}
		if attempt >= 20 {
			return nil, &HTTPError{Status: 503, Message: "Unable to allocate a Quick Connect code."}
		}
	}
}

type qcRow struct {
	Code string  `json:"Code"`
	Data string  `json:"Data"`
	Auth *string `json:"Auth"`
}

// QuickConnectStatus is CheckRequestStatus.
func QuickConnectStatus(secret string) (*QuickConnectResult, error) {
	if err := assertQuickConnect(); err != nil {
		return nil, err
	}
	var row qcRow
	ok, err := QueryOne(&row, `SELECT Code, Data, Auth FROM _QuickConnect WHERE Secret = ?`, secret)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, NotFound("Unable to find request with provided secret")
	}
	var r QuickConnectResult
	_ = json.Unmarshal([]byte(row.Data), &r)
	return &r, nil
}

// QuickConnectAuthorize is AuthorizeRequest.
func QuickConnectAuthorize(userID, code string) error {
	if err := assertQuickConnect(); err != nil {
		return err
	}
	var row qcRow
	ok, err := QueryOne(&row, `SELECT Code, Data, Auth FROM _QuickConnect WHERE Code = ?`, code)
	if err != nil {
		return err
	}
	if !ok {
		return NotFound("Unable to find request")
	}
	var r QuickConnectResult
	_ = json.Unmarshal([]byte(row.Data), &r)
	if r.Authenticated {
		return BadRequest("Request is already authorized")
	}
	res, err := AuthenticateNewSession(AuthenticationRequest{UserID: userID, DeviceID: r.DeviceID, DeviceName: r.DeviceName,
		App: r.AppName, AppVersion: r.AppVersion}, false)
	if err != nil {
		return err
	}
	r.Authenticated = true
	r.DateAdded = NewTime(time.Now().Add(time.Minute))
	data, _ := json.Marshal(r)
	auth, _ := json.Marshal(res)
	now := time.Now().UnixMilli()
	_, err = Exec(`UPDATE _QuickConnect SET Data = ?, Added = ?, Auth = ?, AuthTime = ? WHERE Code = ?`, string(data), r.DateAdded.UnixMilli(), string(auth), now, code)
	return err
}

// QuickConnectResultFor is GetAuthorizedRequest.
func QuickConnectResultFor(secret string) (json.RawMessage, error) {
	if err := assertQuickConnect(); err != nil {
		return nil, err
	}
	var row qcRow
	ok, err := QueryOne(&row, `SELECT Code, Data, Auth FROM _QuickConnect WHERE Secret = ?`, secret)
	if err != nil {
		return nil, err
	}
	if !ok || row.Auth == nil {
		return nil, NotFound("Unable to find request")
	}
	return json.RawMessage(*row.Auth), nil
}
