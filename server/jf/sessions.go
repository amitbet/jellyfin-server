// Sessions: port of Emby.Server.Implementations/Session/SessionManager.cs
// (session bookkeeping, ToSessionInfoDto, GetSessions) and
// MediaBrowser.Controller/Session/SessionInfo.cs.
//
// Upstream keeps sessions in memory. Here they live in SQLite (_Sessions)
// so the isolated jobs worker sees the same sessions and WebSocket
// connections as request handlers.
//
// Cross-package API (stable):
//
//	jf.Session, jf.PlayerStateInfo, jf.ClientCapabilities, jf.SessionUserInfo
//	jf.SessionFor(c) (*Session, error)            RequestHelpers.GetSession (creates/updates the caller's session)
//	jf.SessionForUser(c, userID) (*Session, error) same, for an explicit user id
//	jf.GetSession(id) (*Session, error)            nil when missing
//	jf.ListSessions() ([]*Session, error)          most recent activity first
//	jf.SaveSession(s) error                        persist changes (and notify Sessions subscribers)
//	jf.UpdateSession(id, func(*Session)) (*Session, error)
//	jf.SessionDto(s) SessionInfoDto                SessionManager.ToSessionInfoDto
//	jf.ReportTranscodingInfo(deviceID, info json.RawMessage) / jf.ClearTranscodingInfo(deviceID)
//	jf.OnSessionEnded(fn func(*Session))           e.g. stop transcodes / playback
package jf

import (
	"encoding/json"
	"strings"
	"time"
)

// PlayerStateInfo ports MediaBrowser.Model/Session/PlayerStateInfo.cs.
type PlayerStateInfo struct {
	PositionTicks       *int64  `json:"PositionTicks,omitempty"`
	CanSeek             bool    `json:"CanSeek"`
	IsPaused            bool    `json:"IsPaused"`
	IsMuted             bool    `json:"IsMuted"`
	VolumeLevel         *int    `json:"VolumeLevel,omitempty"`
	AudioStreamIndex    *int    `json:"AudioStreamIndex,omitempty"`
	SubtitleStreamIndex *int    `json:"SubtitleStreamIndex,omitempty"`
	MediaSourceID       *string `json:"MediaSourceId,omitempty"`
	PlayMethod          *string `json:"PlayMethod,omitempty"`
	RepeatMode          string  `json:"RepeatMode"`
	PlaybackOrder       string  `json:"PlaybackOrder"`
	LiveStreamID        *string `json:"LiveStreamId,omitempty"`
}

// NewPlayerState is new PlayerStateInfo().
func NewPlayerState() PlayerStateInfo {
	return PlayerStateInfo{RepeatMode: "RepeatNone", PlaybackOrder: "Default"}
}

// ClientCapabilities ports MediaBrowser.Model/Dto/ClientCapabilitiesDto.cs.
// DeviceProfile stays raw JSON (the media package owns its model).
type ClientCapabilities struct {
	PlayableMediaTypes           []string        `json:"PlayableMediaTypes"`
	SupportedCommands            []string        `json:"SupportedCommands"`
	SupportsMediaControl         bool            `json:"SupportsMediaControl"`
	SupportsPersistentIdentifier bool            `json:"SupportsPersistentIdentifier"`
	DeviceProfile                json.RawMessage `json:"DeviceProfile,omitempty"`
	AppStoreURL                  *string         `json:"AppStoreUrl,omitempty"`
	IconURL                      *string         `json:"IconUrl,omitempty"`
}

// SessionUserInfo ports MediaBrowser.Model/Session/SessionUserInfo.cs.
type SessionUserInfo struct {
	UserID   string `json:"UserId"`
	UserName string `json:"UserName,omitempty"`
}

// Session is SessionInfo.
type Session struct {
	ID                       string              `json:"Id"`
	UserID                   string              `json:"UserId"`
	UserName                 string              `json:"UserName,omitempty"`
	Client                   string              `json:"Client"`
	DeviceID                 string              `json:"DeviceId"`
	DeviceName               string              `json:"DeviceName"`
	DeviceType               string              `json:"DeviceType,omitempty"`
	ApplicationVersion       string              `json:"ApplicationVersion"`
	RemoteEndPoint           string              `json:"RemoteEndPoint,omitempty"`
	HasCustomDeviceName      bool                `json:"HasCustomDeviceName"`
	LastActivityDate         time.Time           `json:"LastActivityDate"`
	LastPlaybackCheckIn      time.Time           `json:"LastPlaybackCheckIn"`
	LastPausedDate           *time.Time          `json:"LastPausedDate,omitempty"`
	Capabilities             *ClientCapabilities `json:"Capabilities,omitempty"`
	AdditionalUsers          []SessionUserInfo   `json:"AdditionalUsers"`
	PlayState                PlayerStateInfo     `json:"PlayState"`
	NowPlayingItem           json.RawMessage     `json:"NowPlayingItem,omitempty"`
	NowViewingItem           json.RawMessage     `json:"NowViewingItem,omitempty"`
	NowPlayingQueue          json.RawMessage     `json:"NowPlayingQueue,omitempty"`
	NowPlayingQueueFullItems json.RawMessage     `json:"NowPlayingQueueFullItems,omitempty"`
	TranscodingInfo          json.RawMessage     `json:"TranscodingInfo,omitempty"`
	PlaylistItemID           string              `json:"PlaylistItemId,omitempty"`
	UserPrimaryImageTag      *string             `json:"UserPrimaryImageTag,omitempty"`
	// Extra is free-form per-session state for other packages (e.g. the
	// playstate code's last progress info); not sent to clients.
	Extra map[string]json.RawMessage `json:"Extra,omitempty"`
}

// ContainsUser is SessionInfo.ContainsUser.
func (s *Session) ContainsUser(userID string) bool {
	userID = FormatID(userID)
	if s.UserID == userID {
		return true
	}
	for _, u := range s.AdditionalUsers {
		if u.UserID == userID {
			return true
		}
	}
	return false
}

// SessionInfoDto ports MediaBrowser.Model/Dto/SessionInfoDto.cs.
type SessionInfoDto struct {
	PlayState                *PlayerStateInfo    `json:"PlayState,omitempty"`
	AdditionalUsers          []SessionUserInfo   `json:"AdditionalUsers,omitempty"`
	Capabilities             *ClientCapabilities `json:"Capabilities,omitempty"`
	RemoteEndPoint           *string             `json:"RemoteEndPoint,omitempty"`
	PlayableMediaTypes       []string            `json:"PlayableMediaTypes"`
	ID                       string              `json:"Id,omitempty"`
	UserID                   string              `json:"UserId"`
	UserName                 *string             `json:"UserName,omitempty"`
	Client                   string              `json:"Client,omitempty"`
	LastActivityDate         Time                `json:"LastActivityDate"`
	LastPlaybackCheckIn      Time                `json:"LastPlaybackCheckIn"`
	LastPausedDate           *Time               `json:"LastPausedDate,omitempty"`
	DeviceName               string              `json:"DeviceName,omitempty"`
	DeviceType               *string             `json:"DeviceType,omitempty"`
	NowPlayingItem           json.RawMessage     `json:"NowPlayingItem,omitempty"`
	NowViewingItem           json.RawMessage     `json:"NowViewingItem,omitempty"`
	DeviceID                 string              `json:"DeviceId,omitempty"`
	ApplicationVersion       string              `json:"ApplicationVersion,omitempty"`
	TranscodingInfo          json.RawMessage     `json:"TranscodingInfo,omitempty"`
	IsActive                 bool                `json:"IsActive"`
	SupportsMediaControl     bool                `json:"SupportsMediaControl"`
	SupportsRemoteControl    bool                `json:"SupportsRemoteControl"`
	NowPlayingQueue          json.RawMessage     `json:"NowPlayingQueue,omitempty"`
	NowPlayingQueueFullItems json.RawMessage     `json:"NowPlayingQueueFullItems,omitempty"`
	HasCustomDeviceName      bool                `json:"HasCustomDeviceName"`
	PlaylistItemID           *string             `json:"PlaylistItemId,omitempty"`
	ServerID                 string              `json:"ServerId,omitempty"`
	UserPrimaryImageTag      *string             `json:"UserPrimaryImageTag,omitempty"`
	SupportedCommands        []string            `json:"SupportedCommands"`
}

func init() {
	AddMigration("0003_core_sessions",
		`CREATE TABLE IF NOT EXISTS _Sessions (Id TEXT PRIMARY KEY, DeviceId TEXT NOT NULL, Client TEXT NOT NULL,
			UserId TEXT NOT NULL DEFAULT '', LastActivity INTEGER NOT NULL, Data TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS _Sessions_DeviceId ON _Sessions(DeviceId)`,
		`CREATE TABLE IF NOT EXISTS _WsConnections (ConnId TEXT PRIMARY KEY, SessionId TEXT NOT NULL DEFAULT '',
			UserId TEXT NOT NULL DEFAULT '', IsAdmin INTEGER NOT NULL DEFAULT 0, IsApiKey INTEGER NOT NULL DEFAULT 0,
			DeviceId TEXT NOT NULL DEFAULT '', Opened INTEGER NOT NULL, LastActivity INTEGER NOT NULL,
			LastKeepAlive INTEGER NOT NULL, Subs TEXT NOT NULL DEFAULT '{}')`,
		`CREATE INDEX IF NOT EXISTS _WsConnections_SessionId ON _WsConnections(SessionId)`)
}

func sessionKey(appName, deviceID string) string { return MD5ID(appName + deviceID) }

type sessionRow struct {
	Data string `json:"Data"`
}

func decodeSession(data string) *Session {
	s := &Session{}
	if json.Unmarshal([]byte(data), s) != nil {
		return nil
	}
	if s.AdditionalUsers == nil {
		s.AdditionalUsers = []SessionUserInfo{}
	}
	return s
}

// GetSession loads a session by id.
func GetSession(id string) (*Session, error) {
	var row sessionRow
	ok, err := QueryOne(&row, `SELECT Data FROM _Sessions WHERE Id = ?`, id)
	if err != nil || !ok {
		return nil, err
	}
	return decodeSession(row.Data), nil
}

// The worker runs in a separate Wasm instance. Check persisted playback
// progress so a disconnected client cannot indefinitely stall library work.
func playbackActive(nowMs int64) bool {
	cutoff := nowMs - time.Minute.Milliseconds()
	var row struct{ Active int }
	ok, err := QueryOne(&row, `SELECT 1 AS Active FROM _Sessions
		WHERE LastActivity >= ?
		AND json_extract(Data, '$.PlayState.MediaSourceId') IS NOT NULL
		AND json_extract(Data, '$.PlayState.IsPaused') = 0
		AND unixepoch(json_extract(Data, '$.LastPlaybackCheckIn')) >= ?
		LIMIT 1`, cutoff, cutoff/1000)
	return err == nil && ok
}

// ListSessions returns every session, most recently active first.
func ListSessions() ([]*Session, error) {
	var rows []sessionRow
	if err := QueryRows(&rows, `SELECT Data FROM _Sessions ORDER BY LastActivity DESC`); err != nil {
		return nil, err
	}
	out := make([]*Session, 0, len(rows))
	for _, r := range rows {
		if s := decodeSession(r.Data); s != nil {
			out = append(out, s)
		}
	}
	return out, nil
}

func storeSession(s *Session) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = Exec(`INSERT INTO _Sessions(Id, DeviceId, Client, UserId, LastActivity, Data) VALUES(?,?,?,?,?,?)
		ON CONFLICT(Id) DO UPDATE SET DeviceId=excluded.DeviceId, Client=excluded.Client, UserId=excluded.UserId,
		LastActivity=excluded.LastActivity, Data=excluded.Data`,
		s.ID, s.DeviceID, s.Client, s.UserID, s.LastActivityDate.UnixMilli(), string(data))
	return err
}

// SaveSession persists s and pushes a forced Sessions update.
func SaveSession(s *Session) error {
	if err := storeSession(s); err != nil {
		return err
	}
	NotifySessions(true)
	return nil
}

// UpdateSession loads, changes and saves a session.
func UpdateSession(id string, fn func(*Session)) (*Session, error) {
	s, err := GetSession(id)
	if err != nil || s == nil {
		if err == nil {
			err = NotFound("Session " + id + " not found.")
		}
		return nil, err
	}
	fn(s)
	return s, SaveSession(s)
}

var sessionEndedHooks []func(*Session)

// OnSessionEnded registers a callback for ended sessions.
func OnSessionEnded(fn func(*Session)) { sessionEndedHooks = append(sessionEndedHooks, fn) }

// EndSession is ReportSessionEnded: removes the session.
func EndSession(id string) error {
	s, err := GetSession(id)
	if err != nil || s == nil {
		return err
	}
	if _, err := Exec(`DELETE FROM _Sessions WHERE Id = ?`, id); err != nil {
		return err
	}
	for _, fn := range sessionEndedHooks {
		fn(s)
	}
	NotifySessions(true)
	return nil
}

// LogSessionActivity is SessionManager.LogSessionActivity.
func LogSessionActivity(appName, appVersion, deviceID, deviceName, remoteEndPoint string, user *User) (*Session, error) {
	if appName == "" || appVersion == "" || deviceID == "" {
		return nil, BadRequest("Client, Version and DeviceId are required")
	}
	now := time.Now().UTC()
	id := sessionKey(appName, deviceID)
	s, err := GetSession(id)
	if err != nil {
		return nil, err
	}
	// The same device may switch accounts. Never transfer a queue or
	// group membership to the next account using that device.
	if s != nil && s.UserID != "" && user != nil && s.UserID != user.ID {
		if err := EndSession(id); err != nil {
			return nil, err
		}
		s = nil
	}
	isNew := s == nil
	if isNew {
		s = &Session{ID: id, Client: appName, DeviceID: deviceID, ApplicationVersion: appVersion,
			AdditionalUsers: []SessionUserInfo{}, PlayState: NewPlayerState()}
		if deviceName == "" {
			deviceName = "Network Device"
		}
		if opts, _ := GetDeviceOptions(deviceID); opts != nil && opts.CustomName != nil && *opts.CustomName != "" {
			s.DeviceName = *opts.CustomName
			s.HasCustomDeviceName = true
		} else {
			s.DeviceName = deviceName
		}
		if caps, _ := savedCapabilities(deviceID); caps != nil {
			s.Capabilities = caps
		}
	}
	last := s.LastActivityDate
	s.LastActivityDate = now
	s.UserID, s.UserName, s.UserPrimaryImageTag = "", "", nil
	if user != nil {
		s.UserID, s.UserName, s.UserPrimaryImageTag = user.ID, user.Name, UserImageTag(user)
	}
	s.RemoteEndPoint = remoteEndPoint
	s.Client = appName
	if !s.HasCustomDeviceName || s.DeviceName == "" {
		if deviceName != "" {
			s.DeviceName = deviceName
		}
	}
	s.ApplicationVersion = appVersion
	if user == nil {
		s.AdditionalUsers = []SessionUserInfo{}
	}
	if err := storeSession(s); err != nil {
		return nil, err
	}
	if user != nil && (user.LastActivityDate == nil || now.Sub(*user.LastActivityDate) > time.Minute) {
		user.LastActivityDate = &now
		_ = SaveUser(user)
	}
	if isNew {
		NotifySessions(true)
	} else if now.Sub(last) > 10*time.Second {
		NotifySessions(false)
	}
	return s, nil
}

// SessionFor is RequestHelpers.GetSession for the caller.
func SessionFor(c *Ctx) (*Session, error) { return SessionForUser(c, "") }

// SessionForUser is RequestHelpers.GetSession with an explicit userId.
func SessionForUser(c *Ctx, userID string) (*Session, error) {
	if c.session != nil && (userID == "" || c.session.UserID == FormatID(userID)) {
		return c.session, nil
	}
	if c.Auth == nil {
		return nil, NotFound("Session not found.")
	}
	if userID == "" {
		userID = c.Auth.UserID
	}
	var user *User
	if !IsEmptyID(userID) {
		u, err := GetUser(userID)
		if err != nil {
			return nil, err
		}
		user = u
	}
	s, err := LogSessionActivity(c.Auth.Client, c.Auth.Version, c.Auth.DeviceID, c.Auth.Device, c.RemoteIP(), user)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, NotFound("Session not found.")
	}
	c.session = s
	return s, nil
}

type connInfo struct {
	ConnID       string `json:"ConnId"`
	SessionID    string `json:"SessionId"`
	UserID       string `json:"UserId"`
	IsAdmin      Bool   `json:"IsAdmin"`
	IsAPIKey     Bool   `json:"IsApiKey"`
	DeviceID     string `json:"DeviceId"`
	LastActivity int64  `json:"LastActivity"`
	Subs         string `json:"Subs"`
}

func sessionConnCounts() (map[string]int, error) {
	var rows []struct {
		SessionID string `json:"SessionId"`
		N         int    `json:"n"`
	}
	if err := QueryRows(&rows, `SELECT SessionId, COUNT(*) AS n FROM _WsConnections GROUP BY SessionId`); err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, r := range rows {
		out[r.SessionID] = r.N
	}
	return out, nil
}

// SessionDto is SessionManager.ToSessionInfoDto. Pass the number of open
// sockets for the session (see SessionDtos for a batch).
func SessionDto(s *Session, openSockets int) SessionInfoDto {
	ps := s.PlayState
	d := SessionInfoDto{
		PlayState: &ps, AdditionalUsers: s.AdditionalUsers, Capabilities: s.Capabilities,
		PlayableMediaTypes: []string{}, ID: s.ID, UserID: s.UserID, Client: s.Client,
		LastActivityDate: NewTime(s.LastActivityDate), LastPlaybackCheckIn: NewTime(s.LastPlaybackCheckIn),
		DeviceName: s.DeviceName, NowPlayingItem: s.NowPlayingItem, NowViewingItem: s.NowViewingItem,
		DeviceID: s.DeviceID, ApplicationVersion: s.ApplicationVersion, TranscodingInfo: s.TranscodingInfo,
		IsActive: true, NowPlayingQueue: s.NowPlayingQueue, NowPlayingQueueFullItems: s.NowPlayingQueueFullItems,
		HasCustomDeviceName: s.HasCustomDeviceName, ServerID: SystemID(), UserPrimaryImageTag: s.UserPrimaryImageTag,
		SupportedCommands: []string{},
	}
	if d.UserID == "" {
		d.UserID = EmptyID
	}
	if s.RemoteEndPoint != "" {
		r := s.RemoteEndPoint
		d.RemoteEndPoint = &r
	}
	if s.UserName != "" {
		n := s.UserName
		d.UserName = &n
	}
	if s.DeviceType != "" {
		t := s.DeviceType
		d.DeviceType = &t
	}
	if s.PlaylistItemID != "" {
		p := s.PlaylistItemID
		d.PlaylistItemID = &p
	}
	if s.LastPausedDate != nil {
		d.LastPausedDate = timePtr(s.LastPausedDate)
	}
	if d.AdditionalUsers == nil {
		d.AdditionalUsers = []SessionUserInfo{}
	}
	if s.Capabilities != nil {
		if s.Capabilities.PlayableMediaTypes != nil {
			d.PlayableMediaTypes = s.Capabilities.PlayableMediaTypes
		}
		if s.Capabilities.SupportedCommands != nil {
			d.SupportedCommands = s.Capabilities.SupportedCommands
		}
		d.SupportsMediaControl = s.Capabilities.SupportsMediaControl && openSockets > 0
		d.SupportsRemoteControl = d.SupportsMediaControl
	}
	return d
}

// SessionFilter are GetSessions' arguments.
type SessionFilter struct {
	UserID               string // caller ("" for API key)
	IsAPIKey             bool
	DeviceID             string
	ActiveWithinSeconds  int
	ControllableByUserID string
}

// GetSessions is SessionManager.GetSessions.
func GetSessions(f SessionFilter) ([]SessionInfoDto, error) {
	all, err := ListSessions()
	if err != nil {
		return nil, err
	}
	counts, err := sessionConnCounts()
	if err != nil {
		return nil, err
	}
	canControlOthers, isAdmin := false, false
	var user *User
	if f.IsAPIKey {
		canControlOthers, isAdmin = true, true
	} else if !IsEmptyID(f.UserID) {
		if user, err = GetUser(f.UserID); err != nil {
			return nil, err
		}
		if user == nil {
			return []SessionInfoDto{}, nil
		}
		canControlOthers = user.HasPermission(PermEnableRemoteControlOfOtherUsers)
		isAdmin = user.IsAdmin()
	}
	var controlled *User
	if !IsEmptyID(f.ControllableByUserID) {
		if controlled, err = GetUser(f.ControllableByUserID); err != nil {
			return nil, err
		}
		if controlled == nil {
			return []SessionInfoDto{}, nil
		}
	}
	minActive := time.Time{}
	if f.ActiveWithinSeconds > 0 {
		minActive = time.Now().UTC().Add(-time.Duration(f.ActiveWithinSeconds) * time.Second)
	}
	out := []SessionInfoDto{}
	for _, s := range all {
		if f.DeviceID != "" && !strings.EqualFold(s.DeviceID, f.DeviceID) {
			continue
		}
		dto := SessionDto(s, counts[s.ID])
		if controlled != nil {
			if !dto.SupportsRemoteControl {
				continue
			}
			if !controlled.HasPermission(PermEnableSharedDeviceControl) && s.UserID == "" {
				continue
			}
			if !canControlOthers && !(s.UserID == "" || s.ContainsUser(f.UserID)) {
				continue
			}
			if !f.IsAPIKey {
				if user == nil {
					continue
				}
				if s.DeviceID != "" && !CanAccessDevice(user, s.DeviceID) {
					continue
				}
			}
		} else if !isAdmin && !(s.UserID == "" || s.ContainsUser(f.UserID)) {
			continue
		}
		if !minActive.IsZero() && s.LastActivityDate.Before(minActive) {
			continue
		}
		if !isAdmin && len(dto.TranscodingInfo) > 0 {
			var ti map[string]any
			if json.Unmarshal(dto.TranscodingInfo, &ti) == nil {
				if _, ok := ti["HardwareAccelerationType"]; ok {
					ti["HardwareAccelerationType"] = "none"
				}
				dto.TranscodingInfo, _ = json.Marshal(ti)
			}
		}
		out = append(out, dto)
	}
	return out, nil
}

// ReportTranscodingInfo attaches a TranscodingInfo to the device's session.
func ReportTranscodingInfo(deviceID string, info json.RawMessage) error {
	var rows []sessionRow
	if err := QueryRows(&rows, `SELECT Data FROM _Sessions WHERE DeviceId = ? COLLATE NOCASE ORDER BY LastActivity DESC LIMIT 1`, deviceID); err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	s := decodeSession(rows[0].Data)
	if s == nil {
		return nil
	}
	s.TranscodingInfo = info
	return storeSession(s)
}

// ClearTranscodingInfo removes the device's TranscodingInfo.
func ClearTranscodingInfo(deviceID string) error { return ReportTranscodingInfo(deviceID, nil) }

// ---- device capabilities (DeviceManager.SaveCapabilities) ----

func savedCapabilities(deviceID string) (*ClientCapabilities, error) {
	raw, ok, err := readConfigRow("caps:" + deviceID)
	if err != nil || !ok {
		return nil, err
	}
	var caps ClientCapabilities
	if UnmarshalBody([]byte(raw), &caps) != nil {
		return nil, nil
	}
	return &caps, nil
}

// ReportCapabilities is SessionManager.ReportCapabilities.
func ReportCapabilities(sessionID string, caps ClientCapabilities) error {
	if caps.PlayableMediaTypes == nil {
		caps.PlayableMediaTypes = []string{}
	}
	if caps.SupportedCommands == nil {
		caps.SupportedCommands = []string{}
	}
	s, err := GetSession(sessionID)
	if err != nil {
		return err
	}
	if s == nil {
		return NotFound("Session " + sessionID + " not found.")
	}
	s.Capabilities = &caps
	if data, err := json.Marshal(caps); err == nil {
		_ = writeConfigRow("caps:"+s.DeviceID, string(data))
	}
	return SaveSession(s)
}

func init() {
	// Upstream sessions live in memory: a restart starts with none.
	OnStartup(func() error {
		_, err := Exec(`DELETE FROM _Sessions`)
		return err
	})
}
