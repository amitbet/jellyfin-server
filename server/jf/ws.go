// WebSocket endpoint (/socket): port of Emby.Server.Implementations/
// HttpServer/WebSocketManager.cs, WebSocketConnection.cs (KeepAlive) and
// Session/SessionWebSocketListener.cs (ForceKeepAlive, lost sockets).
package jf

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
)

const (
	wsLostTimeout       = 60 // seconds
	wsForceKeepAliveFac = 0.75
)

// WSMessageHandlers receive inbound messages other than KeepAlive and the
// listener Start/Stop types (e.g. SyncPlay or plugin messages).
var WSMessageHandlers = map[string]func(conn string, auth *AuthInfo, data json.RawMessage){}

type inbound struct {
	MessageType string          `json:"MessageType"`
	Data        json.RawMessage `json:"Data"`
}

func wsOpen(ev *wasmserver.WSEvent) (*wasmserver.WSReply, error) {
	req := ev.Req
	if req == nil {
		return &wasmserver.WSReply{Accept: false}, nil
	}
	c := &Ctx{Req: req, Host: ev.Ctx, Params: map[string]string{}, Path: req.Path}
	if c.Host == nil {
		// The agent only opens sockets on the public listener.
		c.Host = &wasmserver.Context{Public: true}
	}
	// IPBasedAccessValidationMiddleware runs before the WebSocket
	// middleware upstream.
	if c.Host.Public && !ShouldAllowServerAccess(req.RemoteAddr) {
		return &wasmserver.WSReply{Accept: false}, nil
	}
	auth, err := Authenticate(c)
	if err != nil || auth == nil {
		return &wasmserver.WSReply{Accept: false}, nil
	}
	c.Auth = auth
	// The authorization handlers upstream apply to the socket request:
	// remote access permission and the parental access schedule.
	if !auth.IsAPIKey {
		u, err := CurrentUser(c)
		if err != nil || u == nil {
			return &wasmserver.WSReply{Accept: false}, nil
		}
		if !c.IsLocal() && !u.HasPermission(PermEnableRemoteAccess) {
			return &wasmserver.WSReply{Accept: false}, nil
		}
		if !u.IsAdmin() && !u.IsParentalScheduleAllowed() {
			return &wasmserver.WSReply{Accept: false}, nil
		}
	}
	// The web client passes deviceId in the query string.
	if d := c.Query("deviceId"); d != "" && auth.DeviceID == "" {
		auth.DeviceID = d
	}
	sessionID := ""
	if auth.Client != "" && auth.Version != "" && auth.DeviceID != "" {
		if s, err := SessionFor(c); err == nil && s != nil {
			sessionID = s.ID
		}
	}
	now := time.Now().UnixMilli()
	if _, err := Exec(`INSERT OR REPLACE INTO _WsConnections(ConnId, SessionId, UserId, IsAdmin, IsApiKey, DeviceId, Opened, LastActivity, LastKeepAlive, Subs)
		VALUES(?,?,?,?,?,?,?,?,?,'{}')`, ev.ConnID, sessionID, auth.UserID, B(auth.IsAdmin), B(auth.IsAPIKey), auth.DeviceID, now, now, now); err != nil {
		return nil, err
	}
	NotifySessions(true)
	return &wasmserver.WSReply{Accept: true, Send: []string{encodeMessage("ForceKeepAlive", wsLostTimeout)}}, nil
}

// closeUserSockets closes a user's WebSockets (tokens revoked).
func closeUserSockets(userID string) {
	var conns []struct {
		ConnID string `json:"ConnId"`
	}
	if err := QueryRows(&conns, `SELECT ConnId FROM _WsConnections WHERE UserId = ?`, userID); err != nil {
		return
	}
	for _, c := range conns {
		_ = wasmserver.WS.Close(c.ConnID, 1008)
		_, _ = Exec(`DELETE FROM _WsConnections WHERE ConnId = ?`, c.ConnID)
	}
}

func getConn(id string) *connInfo {
	var c connInfo
	ok, err := QueryOne(&c, `SELECT ConnId, SessionId, UserId, IsAdmin, IsApiKey, DeviceId, LastActivity, Subs FROM _WsConnections WHERE ConnId = ?`, id)
	if err != nil || !ok {
		return nil
	}
	return &c
}

func dropConn(id string) {
	c := getConn(id)
	if c == nil {
		return
	}
	_, _ = Exec(`DELETE FROM _WsConnections WHERE ConnId = ?`, id)
	if c.SessionID != "" {
		// SessionManager.CloseIfNeededAsync: end the session when its last socket closes.
		var n struct {
			N int `json:"n"`
		}
		if _, err := QueryOne(&n, `SELECT COUNT(*) AS n FROM _WsConnections WHERE SessionId = ?`, c.SessionID); err == nil && n.N == 0 {
			_ = EndSession(c.SessionID)
			return
		}
	}
	NotifySessions(true)
}

func wsMessage(ev *wasmserver.WSEvent) (*wasmserver.WSReply, error) {
	c := getConn(ev.ConnID)
	if c == nil {
		return &wasmserver.WSReply{}, nil
	}
	now := time.Now().UnixMilli()
	_, _ = Exec(`UPDATE _WsConnections SET LastActivity = ? WHERE ConnId = ?`, now, ev.ConnID)
	var msg inbound
	if json.Unmarshal([]byte(ev.Text), &msg) != nil {
		return &wasmserver.WSReply{}, nil
	}
	data := ""
	if len(msg.Data) > 0 {
		if json.Unmarshal(msg.Data, &data) != nil {
			data = string(msg.Data)
		}
	}
	switch msg.MessageType {
	case "KeepAlive":
		_, _ = Exec(`UPDATE _WsConnections SET LastKeepAlive = ? WHERE ConnId = ?`, now, ev.ConnID)
		return &wasmserver.WSReply{Send: []string{encodeMessage("KeepAlive", nil)}}, nil
	case "SessionsStart":
		if c.UserID == "" && !bool(c.IsAPIKey) {
			return &wasmserver.WSReply{}, nil
		}
		subscribe(c, "Sessions", data)
		NotifySessions(true)
	case "SessionsStop":
		unsubscribe(c, "Sessions")
	case "ScheduledTasksInfoStart":
		subscribe(c, "ScheduledTasksInfo", data)
		NotifyScheduledTasks(true)
	case "ScheduledTasksInfoStop":
		unsubscribe(c, "ScheduledTasksInfo")
	case "ActivityLogEntryStart":
		if !bool(c.IsAdmin) && !bool(c.IsAPIKey) {
			return &wasmserver.WSReply{}, nil
		}
		subscribe(c, "ActivityLogEntry", data)
	case "ActivityLogEntryStop":
		unsubscribe(c, "ActivityLogEntry")
	default:
		if h := WSMessageHandlers[msg.MessageType]; h != nil {
			auth := &AuthInfo{UserID: c.UserID, IsAdmin: bool(c.IsAdmin), IsAPIKey: bool(c.IsAPIKey), DeviceID: c.DeviceID}
			h(ev.ConnID, auth, msg.Data)
		}
	}
	return &wasmserver.WSReply{}, nil
}

func wsHandler(ev *wasmserver.WSEvent) (*wasmserver.WSReply, error) {
	switch ev.Event {
	case "open":
		return wsOpen(ev)
	case "message":
		return wsMessage(ev)
	case "close":
		dropConn(ev.ConnID)
	}
	return &wasmserver.WSReply{}, nil
}

// SessionIDForConn returns the session bound to a WebSocket connection.
func SessionIDForConn(connID string) string {
	if c := getConn(connID); c != nil {
		return c.SessionID
	}
	return ""
}

// keepAlive is SessionWebSocketListener.KeepAliveSockets plus session and
// activity-log maintenance; it runs every 12 s while sockets are open.
func keepAlive(nowMs int64) (int64, error) {
	var conns []struct {
		ConnID        string `json:"ConnId"`
		LastKeepAlive int64  `json:"LastKeepAlive"`
	}
	if err := QueryRows(&conns, `SELECT ConnId, LastKeepAlive FROM _WsConnections`); err != nil {
		return 0, err
	}
	live := map[string]bool{}
	if ids, err := wasmserver.WS.List(); err == nil {
		for _, id := range ids {
			live[id] = true
		}
		for _, c := range conns {
			if !live[c.ConnID] {
				dropConn(c.ConnID)
			}
		}
	}
	for _, c := range conns {
		if len(live) > 0 && !live[c.ConnID] {
			continue
		}
		elapsed := float64(nowMs-c.LastKeepAlive) / 1000
		switch {
		case elapsed >= wsLostTimeout:
			_ = wasmserver.WS.Close(c.ConnID, 1001)
			dropConn(c.ConnID)
		case elapsed > wsLostTimeout*wsForceKeepAliveFac:
			sendText(c.ConnID, encodeMessage("ForceKeepAlive", wsLostTimeout))
		}
	}
	expireSessions(nowMs)
	if len(conns) > 0 {
		return wsLostTimeout * 200, nil // 12 s (60 s × 0.2)
	}
	return 0, nil
}

var lastPrune int64

// expireSessions drops socket-less sessions idle for a day (upstream keeps
// them until restart) and prunes old activity entries daily.
func expireSessions(nowMs int64) {
	cut := nowMs - 24*3600*1000
	var rows []struct {
		ID string `json:"Id"`
	}
	if err := QueryRows(&rows, `SELECT Id FROM _Sessions WHERE LastActivity < ? AND Id NOT IN (SELECT SessionId FROM _WsConnections)`, cut); err == nil {
		for _, r := range rows {
			_ = EndSession(r.ID)
		}
	}
	if nowMs-lastPrune > 24*3600*1000 {
		lastPrune = nowMs
		pruneActivity()
		pruneQuickConnect(nowMs)
	}
}

func init() {
	WebSocket = wsHandler
	AddJob(&Job{Name: "WebSocket keep-alive", Run: keepAlive})
	// The runtime restarted: every socket from before is gone.
	OnStartup(func() error {
		_, err := Exec(`DELETE FROM _WsConnections`)
		return err
	})
}

// WebSocketPaths are the HTTP paths that upgrade (server.http.websocket).
var WebSocketPaths = []string{"/socket", "/embywebsocket"}

// IsWebSocketPath reports whether p is a WebSocket path.
func IsWebSocketPath(p string) bool {
	p = strings.ToLower(strings.TrimSuffix(p, "/"))
	for _, w := range WebSocketPaths {
		if p == w || strings.HasSuffix(p, w) {
			return true
		}
	}
	return false
}

var _ = http.StatusOK
