// Port of Jellyfin.Api/Controllers/SessionController.cs and the remote
// control parts of SessionManager (SendPlayCommand, SendGeneralCommand,
// SendPlaystateCommand, SendMessageCommand, SendBrowseCommand).
package api

import (
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
)

// TranslateItemsForPlayback expands folders/collections into playable
// items (SessionManager.TranslateItemForPlayback / ForInstantMix and the
// next-episodes expansion). The library package replaces it; the default
// passes ids through.
var TranslateItemsForPlayback = func(itemIDs []string, user *jf.User, playCommand string) ([]string, error) {
	return itemIDs, nil
}

// NowViewingItem returns the BaseItemDto JSON reported by
// /Sessions/Viewing (set by the library package).
var NowViewingItem = func(itemID string, user *jf.User) ([]byte, error) { return nil, nil }

func targetSession(id string) (*jf.Session, error) {
	s, err := jf.GetSession(id)
	if err == nil && s == nil {
		err = jf.NotFound("Session " + id + " not found.")
	}
	return s, err
}

func sendToSession(s *jf.Session, msgType string, data any) error {
	return jf.Publish(jf.Event{Type: msgType, Data: data, SessionIDs: []string{s.ID}})
}

type generalCommand struct {
	Name              string            `json:"Name"`
	ControllingUserID string            `json:"ControllingUserId"`
	Arguments         map[string]string `json:"Arguments"`
}

func sendGeneral(c *jf.Ctx, sessionID string, cmd generalCommand) error {
	target, err := targetSession(sessionID)
	if err != nil {
		return err
	}
	cur, err := jf.SessionFor(c)
	if err != nil {
		return err
	}
	cmd.ControllingUserID = jf.FormatID(cur.UserID)
	if cmd.ControllingUserID == "" {
		cmd.ControllingUserID = jf.EmptyID
	}
	if cmd.Arguments == nil {
		cmd.Arguments = map[string]string{}
	}
	return sendToSession(target, "GeneralCommand", cmd)
}

func init() {
	jf.Route("GET", "/Sessions", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		controllable := ""
		if v := c.Query("controllableByUserId"); v != "" {
			id, err := jf.UserIDFor(c, v)
			if err != nil {
				return nil, err
			}
			controllable = id
		}
		out, err := jf.GetSessions(jf.SessionFilter{UserID: c.Auth.UserID, IsAPIKey: c.Auth.IsAPIKey, DeviceID: c.Query("deviceId"),
			ActiveWithinSeconds: c.QueryInt("activeWithinSeconds", 0), ControllableByUserID: controllable})
		if err != nil {
			return nil, err
		}
		return jf.JSON(out)
	})
	jf.Route("POST", "/Sessions/{sessionId}/Viewing", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		cmd := generalCommand{Name: "DisplayContent", Arguments: map[string]string{
			"ItemId": c.Query("itemId"), "ItemName": c.Query("itemName"), "ItemType": c.Query("itemType")}}
		return noErr(sendGeneral(c, c.Param("sessionId"), cmd))
	})
	jf.Route("POST", "/Sessions/{sessionId}/Playing", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		target, err := targetSession(c.Param("sessionId"))
		if err != nil {
			return nil, err
		}
		cur, err := jf.SessionFor(c)
		if err != nil {
			return nil, err
		}
		playCommand := c.Query("playCommand")
		if playCommand == "" {
			return nil, jf.BadRequest("playCommand is required")
		}
		var ids []string
		for _, id := range c.QueryAll("itemIds") {
			if n := jf.FormatID(id); n != "" {
				ids = append(ids, n)
			}
		}
		var targetUser *jf.User
		if target.UserID != "" {
			targetUser, _ = jf.GetUser(target.UserID)
		}
		ids, err = TranslateItemsForPlayback(ids, targetUser, playCommand)
		if err != nil {
			return nil, err
		}
		if playCommand == "PlayInstantMix" {
			playCommand = "PlayNow"
		}
		if playCommand == "PlayShuffle" {
			rand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
			playCommand = "PlayNow"
		}
		req := map[string]any{"ItemIds": ids, "PlayCommand": playCommand, "ControllingUserId": orEmpty(cur.UserID)}
		if v := c.Query("startPositionTicks"); v != "" {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				req["StartPositionTicks"] = n
			}
		}
		if v := c.Query("mediaSourceId"); v != "" {
			req["MediaSourceId"] = v
		}
		for _, k := range []string{"audioStreamIndex", "subtitleStreamIndex", "startIndex"} {
			if v := c.Query(k); v != "" {
				if n, err := strconv.Atoi(v); err == nil {
					req[strings.ToUpper(k[:1])+k[1:]] = n
				}
			}
		}
		return noErr(sendToSession(target, "Play", req))
	})
	jf.Route("POST", "/Sessions/{sessionId}/Playing/{command}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		target, err := targetSession(c.Param("sessionId"))
		if err != nil {
			return nil, err
		}
		cur, err := jf.SessionFor(c)
		if err != nil {
			return nil, err
		}
		req := map[string]any{"Command": c.Param("command")}
		if v := c.Query("seekPositionTicks"); v != "" {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				req["SeekPositionTicks"] = n
			}
		}
		if v := c.Query("controllingUserId"); v != "" {
			req["ControllingUserId"] = v
		}
		if cur.UserID != "" {
			req["ControllingUserId"] = cur.UserID
		}
		return noErr(sendToSession(target, "Playstate", req))
	})
	general := func(c *jf.Ctx) (*wasmserver.Response, error) {
		return noErr(sendGeneral(c, c.Param("sessionId"), generalCommand{Name: c.Param("command")}))
	}
	jf.Route("POST", "/Sessions/{sessionId}/System/{command}", jf.Authenticated, general)
	jf.Route("POST", "/Sessions/{sessionId}/Command/{command}", jf.Authenticated, general)
	jf.Route("POST", "/Sessions/{sessionId}/Command", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var cmd generalCommand
		if err := c.Bind(&cmd); err != nil {
			return nil, err
		}
		return noErr(sendGeneral(c, c.Param("sessionId"), cmd))
	})
	jf.Route("POST", "/Sessions/{sessionId}/Message", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var m struct {
			Header    string
			Text      string
			TimeoutMs *int64
		}
		if err := c.Bind(&m); err != nil {
			return nil, err
		}
		if strings.TrimSpace(m.Header) == "" {
			m.Header = "Message from Server"
		}
		args := map[string]string{"Header": m.Header, "Text": m.Text}
		if m.TimeoutMs != nil {
			args["TimeoutMs"] = strconv.FormatInt(*m.TimeoutMs, 10)
		}
		return noErr(sendGeneral(c, c.Param("sessionId"), generalCommand{Name: "DisplayMessage", Arguments: args}))
	})
	jf.Route("POST", "/Sessions/{sessionId}/User/{userId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		s, err := targetSession(c.Param("sessionId"))
		if err != nil {
			return nil, err
		}
		uid := jf.FormatID(c.Param("userId"))
		if s.UserID == uid {
			return nil, jf.BadRequest("The requested user is already the primary user of the session.")
		}
		if !s.ContainsUser(uid) {
			u, err := jf.GetUser(uid)
			if err != nil {
				return nil, err
			}
			if u == nil {
				return nil, jf.NotFound("User not found")
			}
			s.AdditionalUsers = append(s.AdditionalUsers, jf.SessionUserInfo{UserID: uid, UserName: u.Name})
		}
		return noErr(jf.SaveSession(s))
	})
	jf.Route("DELETE", "/Sessions/{sessionId}/User/{userId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		s, err := targetSession(c.Param("sessionId"))
		if err != nil {
			return nil, err
		}
		uid := jf.FormatID(c.Param("userId"))
		if s.UserID == uid {
			return nil, jf.BadRequest("The requested user is already the primary user of the session.")
		}
		out := s.AdditionalUsers[:0]
		for _, u := range s.AdditionalUsers {
			if u.UserID != uid {
				out = append(out, u)
			}
		}
		s.AdditionalUsers = out
		return noErr(jf.SaveSession(s))
	})
	sessionID := func(c *jf.Ctx) (string, error) {
		if id := c.Query("id"); strings.TrimSpace(id) != "" {
			return id, nil
		}
		s, err := jf.SessionFor(c)
		if err != nil {
			return "", err
		}
		return s.ID, nil
	}
	jf.Route("POST", "/Sessions/Capabilities", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		id, err := sessionID(c)
		if err != nil {
			return nil, err
		}
		caps := jf.ClientCapabilities{PlayableMediaTypes: c.QueryAll("playableMediaTypes"),
			SupportedCommands: c.QueryAll("supportedCommands"), SupportsPersistentIdentifier: true}
		if b := c.QueryBool("supportsMediaControl"); b != nil {
			caps.SupportsMediaControl = *b
		}
		if b := c.QueryBool("supportsPersistentIdentifier"); b != nil {
			caps.SupportsPersistentIdentifier = *b
		}
		return noErr(jf.ReportCapabilities(id, caps))
	})
	jf.Route("POST", "/Sessions/Capabilities/Full", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var caps jf.ClientCapabilities
		if err := c.Bind(&caps); err != nil {
			return nil, err
		}
		id, err := sessionID(c)
		if err != nil {
			return nil, err
		}
		return noErr(jf.ReportCapabilities(id, caps))
	})
	jf.Route("POST", "/Sessions/Viewing", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		id := c.Query("sessionId")
		if id == "" {
			s, err := jf.SessionFor(c)
			if err != nil {
				return nil, err
			}
			id = s.ID
		}
		itemID := c.Query("itemId")
		if itemID == "" {
			return nil, jf.BadRequest("itemId is required")
		}
		u, _ := jf.CurrentUser(c)
		dto, err := NowViewingItem(itemID, u)
		if err != nil {
			return nil, err
		}
		_, err = jf.UpdateSession(id, func(s *jf.Session) { s.NowViewingItem = dto })
		return noErr(err)
	})
	jf.Route("POST", "/Sessions/Logout", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return noErr(jf.LogoutToken(c.Auth.Token))
	})
	providers := func(id, name string) func(c *jf.Ctx) (*wasmserver.Response, error) {
		return func(c *jf.Ctx) (*wasmserver.Response, error) {
			return jf.JSON([]map[string]string{{"Name": name, "Id": id}})
		}
	}
	jf.Route("GET", "/Auth/Providers", jf.Elevated, providers(jf.DefaultAuthProviderID, "Default"))
	jf.Route("GET", "/Auth/PasswordResetProviders", jf.Elevated, providers(jf.DefaultPasswordResetProviderID, "Default Password Reset Provider"))
}

func orEmpty(id string) string {
	if id == "" {
		return jf.EmptyID
	}
	return id
}
