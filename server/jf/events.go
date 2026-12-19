// WebSocket messages: port of Emby.Server.Implementations/HttpServer/
// WebSocketConnection.cs, Session/SessionWebSocketListener.cs,
// Session/WebSocketController.cs, MediaBrowser.Controller/Net/
// BasePeriodicWebSocketListener.cs and Jellyfin.Api/WebSocketListeners/*.
//
// Connections are rows in _WsConnections (shared with the isolated jobs
// worker); frames go out through wasmserver.WS.Send.
//
// Cross-package API (stable):
//
//	jf.Event{Type, Data, SessionIDs, UserIDs, DeviceID, Admins}
//	jf.Publish(ev Event) error          SendMessageTo*Sessions; no target = every session
//	jf.NotifySessions(force bool)       push "Sessions" to SessionsStart subscribers
//	jf.NotifyScheduledTasks(force bool) push "ScheduledTasksInfo" to subscribers
package jf

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
)

// Event is one outbound message (SessionMessageType + data) and its
// audience. Empty SessionIDs/UserIDs/DeviceID with Admins false means all.
type Event struct {
	Type       string // SessionMessageType, e.g. "LibraryChanged", "UserDataChanged", "Play", "Playstate", "GeneralCommand"
	Data       any    // nil omits Data
	SessionIDs []string
	UserIDs    []string // sessions containing any of these users (incl. additional users)
	DeviceID   string
	Admins     bool // sessions of administrators
}

type outbound struct {
	Data        any    `json:"Data,omitempty"`
	MessageID   string `json:"MessageId"`
	MessageType string `json:"MessageType"`
}

func encodeMessage(msgType string, data any) string {
	b, _ := json.Marshal(outbound{Data: data, MessageID: NewID(), MessageType: msgType})
	return string(b)
}

func listConns() ([]connInfo, error) {
	var conns []connInfo
	err := QueryRows(&conns, `SELECT ConnId, SessionId, UserId, IsAdmin, IsApiKey, DeviceId, LastActivity, Subs FROM _WsConnections ORDER BY LastActivity DESC`)
	return conns, err
}

func sendText(connID, text string) {
	if err := wasmserver.WS.Send(connID, text); err != nil {
		var we *wasmserver.Error
		if ok := asWSErr(err, &we); ok && (we.Code == "NotFound" || strings.Contains(strings.ToLower(we.Message), "not found") || strings.Contains(strings.ToLower(we.Message), "closed")) {
			dropConn(connID)
		}
	}
}

func asWSErr(err error, target **wasmserver.Error) bool {
	e, ok := err.(*wasmserver.Error)
	if ok {
		*target = e
	}
	return ok
}

// Publish sends one message to the targeted sessions. Like
// WebSocketController.SendMessage, each session gets it on its most
// recently active socket.
func Publish(ev Event) error {
	if ev.Type == "" {
		return BadRequest("event type required")
	}
	conns, err := listConns()
	if err != nil {
		return err
	}
	if len(conns) == 0 {
		return nil
	}
	sessions, err := ListSessions()
	if err != nil {
		return err
	}
	all := len(ev.SessionIDs) == 0 && len(ev.UserIDs) == 0 && ev.DeviceID == "" && !ev.Admins
	targets := map[string]string{}
	var admins map[string]bool
	if ev.Admins {
		admins = map[string]bool{}
		if users, err := Users(); err == nil {
			for _, u := range users {
				if u.IsAdmin() {
					admins[u.ID] = true
				}
			}
		}
	}
	for _, s := range sessions {
		match := all
		for _, id := range ev.SessionIDs {
			if id == s.ID {
				match = true
			}
		}
		for _, u := range ev.UserIDs {
			if s.ContainsUser(u) {
				match = true
			}
		}
		if ev.DeviceID != "" && strings.EqualFold(ev.DeviceID, s.DeviceID) {
			match = true
		}
		if admins != nil && admins[s.UserID] {
			match = true
		}
		if match {
			targets[s.ID] = s.UserID
		}
	}
	text := encodeMessage(ev.Type, ev.Data)
	done := map[string]bool{}
	for _, c := range conns { // newest first
		if uid, ok := targets[c.SessionID]; c.SessionID == "" || !ok || uid != c.UserID || done[c.SessionID] {
			continue
		}
		done[c.SessionID] = true
		sendText(c.ConnID, text)
	}
	return nil
}

// ---- periodic listeners (SessionsStart, ScheduledTasksInfoStart, ActivityLogEntryStart) ----

type listenerState struct {
	IntervalMs   int64 `json:"i"`
	LastSendUnix int64 `json:"l"`
}

func decodeSubs(s string) map[string]*listenerState {
	m := map[string]*listenerState{}
	_ = json.Unmarshal([]byte(s), &m)
	return m
}

func saveSubs(connID string, m map[string]*listenerState) {
	b, _ := json.Marshal(m)
	_, _ = Exec(`UPDATE _WsConnections SET Subs = ? WHERE ConnId = ?`, string(b), connID)
}

// subscribe handles "<X>Start" with Data "dueMs,periodMs".
func subscribe(c *connInfo, kind, data string) {
	subs := decodeSubs(c.Subs)
	st := &listenerState{IntervalMs: 1000}
	if parts := strings.Split(data, ","); len(parts) == 2 {
		if p, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64); err == nil {
			st.IntervalMs = p
		}
	}
	subs[kind] = st
	saveSubs(c.ConnID, subs)
	c.Subs, _ = func() (string, error) { b, err := json.Marshal(subs); return string(b), err }()
}

func unsubscribe(c *connInfo, kind string) {
	subs := decodeSubs(c.Subs)
	delete(subs, kind)
	saveSubs(c.ConnID, subs)
}

func notify(kind string, force bool, data func(c connInfo) any) {
	conns, err := listConns()
	if err != nil {
		return
	}
	now := time.Now().UnixMilli()
	for _, c := range conns {
		subs := decodeSubs(c.Subs)
		st := subs[kind]
		if st == nil {
			continue
		}
		if !force && now-st.LastSendUnix < st.IntervalMs {
			continue
		}
		d := data(c)
		if d == nil {
			continue
		}
		sendText(c.ConnID, encodeMessage(kind, d))
		st.LastSendUnix = now
		saveSubs(c.ConnID, subs)
	}
}

// NotifySessions is SessionInfoWebSocketListener.SendData.
func NotifySessions(force bool) {
	var cached []*Session
	var counts map[string]int
	notify("Sessions", force, func(c connInfo) any {
		if cached == nil {
			var err error
			if cached, err = ListSessions(); err != nil {
				return nil
			}
			counts, _ = sessionConnCounts()
		}
		out := []SessionInfoDto{}
		for _, s := range cached {
			if c.UserID != "" && !bool(c.IsAPIKey) && !bool(c.IsAdmin) && !s.ContainsUser(c.UserID) {
				continue
			}
			out = append(out, SessionDto(s, counts[s.ID]))
		}
		return out
	})
}

// NotifyScheduledTasks is ScheduledTasksWebSocketListener.SendData.
func NotifyScheduledTasks(force bool) {
	var infos []TaskInfo
	notify("ScheduledTasksInfo", force, func(connInfo) any {
		if infos == nil {
			infos = []TaskInfo{}
			for _, t := range TaskInfos() {
				if !t.IsHidden {
					infos = append(infos, t)
				}
			}
		}
		return infos
	})
}

// notifyActivityLog is ActivityLogWebSocketListener (sends an empty array).
func notifyActivityLog() {
	notify("ActivityLogEntry", true, func(connInfo) any { return []any{} })
}
