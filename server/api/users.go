// Port of Jellyfin.Api/Controllers/UserController.cs.
package api

import (
	"net/http"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
)

func listUsers(c *jf.Ctx, isHidden, isDisabled *bool, filterByDevice, filterByNetwork bool) ([]jf.UserDto, error) {
	users, err := jf.Users()
	if err != nil {
		return nil, err
	}
	out := []jf.UserDto{}
	local := c.IsLocal()
	for _, u := range users {
		if isDisabled != nil && u.Policy.IsDisabled != *isDisabled {
			continue
		}
		if isHidden != nil && u.Policy.IsHidden != *isHidden {
			continue
		}
		if filterByDevice && c.Auth != nil && strings.TrimSpace(c.Auth.DeviceID) != "" && !jf.CanAccessDevice(u, c.Auth.DeviceID) {
			continue
		}
		if filterByNetwork && !local && !u.Policy.EnableRemoteAccess {
			continue
		}
		out = append(out, jf.UserDtoOf(u, c.RemoteIP()))
	}
	return out, nil
}

// assertCanUpdateUser is RequestHelpers.AssertCanUpdateUser.
func assertCanUpdateUser(c *jf.Ctx, u *jf.User, restrictPrefs bool) bool {
	admin := c.Auth != nil && c.Auth.IsAdmin
	if u.ID != c.Auth.UserID && !admin {
		return false
	}
	if !restrictPrefs || admin {
		return true
	}
	return u.Policy.EnableUserPreferenceAccess
}

// targetUser resolves `userId ?? User.GetUserId()` and loads it.
func targetUser(c *jf.Ctx, id string) (*jf.User, error) {
	if id == "" {
		id = c.Auth.UserID
	}
	u, err := jf.GetUser(id)
	if err == nil && u == nil {
		err = jf.NotFound("")
	}
	return u, err
}

func authenticateByName(c *jf.Ctx, username, pw string) (*wasmserver.Response, error) {
	a := authFields(c)
	res, err := jf.AuthenticateNewSession(jf.AuthenticationRequest{App: a.Client, AppVersion: a.Version, DeviceID: a.DeviceID,
		DeviceName: a.Device, Password: pw, RemoteEndPoint: c.RemoteIP(), Username: username}, true)
	if err != nil {
		return nil, err
	}
	return jf.JSON(res)
}

// authFields returns the parsed Authorization fields even for anonymous calls.
func authFields(c *jf.Ctx) *jf.AuthInfo {
	if c.Auth != nil {
		return c.Auth
	}
	return jf.AuthorizationFields(c)
}

// recoverAdmin is not part of Jellyfin. It is the machine owner's way back
// in when every administrator is locked out or the password is lost:
// only requests on the agent's DynApp-authenticated loopback port reach
// it (ctx.user set by a verified DynApp server token, not the public
// listener). Body: {"Name"?: string, "Password"?: string}. Without Name
// every administrator is re-enabled; with Name that user is re-enabled
// (and made sure to stay an administrator when it is one) and, when
// Password is given, gets that password. Login throttling for the
// re-enabled names is cleared. Returns the re-enabled users.
func recoverAdmin(c *jf.Ctx) (*wasmserver.Response, error) {
	if c.Host == nil || c.Host.Public || c.Host.User == nil {
		return nil, jf.NotFound("")
	}
	var dto struct {
		Name     *string
		Password *string
	}
	if data, _ := c.Req.Bytes(); len(strings.TrimSpace(string(data))) > 0 {
		if err := jf.UnmarshalBody(data, &dto); err != nil {
			return nil, jf.BadRequest("invalid JSON")
		}
	}
	var targets []*jf.User
	if dto.Name != nil && strings.TrimSpace(*dto.Name) != "" {
		u, err := jf.GetUserByName(*dto.Name)
		if err != nil {
			return nil, err
		}
		if u == nil {
			return nil, jf.NotFound("User not found")
		}
		targets = []*jf.User{u}
	} else {
		if dto.Password != nil {
			return nil, jf.BadRequest("Name is required to set a password")
		}
		users, err := jf.Users()
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			if u.IsAdmin() {
				targets = append(targets, u)
			}
		}
	}
	if dto.Password != nil && strings.TrimSpace(*dto.Password) == "" {
		return nil, jf.BadRequest("Password must not be empty")
	}
	out := []jf.UserDto{}
	for _, u := range targets {
		if err := jf.RecoverUser(u, dto.Password); err != nil {
			return nil, err
		}
		out = append(out, jf.UserDtoOf(u, c.RemoteIP()))
	}
	return jf.JSON(out)
}

func init() {
	jf.Route("POST", "/DynApp/RecoverAdmin", jf.Anonymous, recoverAdmin)
	jf.Route("GET", "/Users", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		out, err := listUsers(c, c.QueryBool("isHidden"), c.QueryBool("isDisabled"), false, false)
		if err != nil {
			return nil, err
		}
		return jf.JSON(out)
	})
	jf.Route("GET", "/Users/Public", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		f := false
		var out []jf.UserDto
		var err error
		if !jf.ServerConfig().IsStartupWizardCompleted {
			out, err = listUsers(c, &f, &f, false, false)
		} else {
			c.Auth = authFields(c)
			out, err = listUsers(c, &f, &f, true, true)
		}
		if err != nil {
			return nil, err
		}
		return jf.JSON(out)
	})
	jf.Route("GET", "/Users/Me", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		u, err := jf.CurrentUser(c)
		if err != nil {
			return nil, err
		}
		if u == nil {
			return nil, jf.BadRequest("")
		}
		return jf.JSON(jf.UserDtoOf(u, c.RemoteIP()))
	})
	jf.Route("GET", "/Users/{userId}", jf.IgnoreParentalControl, func(c *jf.Ctx) (*wasmserver.Response, error) {
		u, err := jf.GetUser(c.Param("userId"))
		if err != nil {
			return nil, err
		}
		if u == nil {
			return nil, jf.NotFound("User not found")
		}
		return jf.JSON(jf.UserDtoOf(u, c.RemoteIP()))
	})
	jf.Route("DELETE", "/Users/{userId}", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		u, err := jf.GetUser(c.Param("userId"))
		if err != nil {
			return nil, err
		}
		if u == nil {
			return nil, jf.NotFound("")
		}
		if err := jf.RevokeUserTokens(u.ID, ""); err != nil {
			return nil, err
		}
		return noErr(jf.DeleteUser(u.ID))
	})
	jf.Route("POST", "/Users/{userId}/Authenticate", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		u, err := jf.GetUser(c.Param("userId"))
		if err != nil {
			return nil, err
		}
		if u == nil {
			return nil, jf.NotFound("User not found")
		}
		return authenticateByName(c, u.Name, c.Query("pw"))
	})
	jf.Route("POST", "/Users/AuthenticateByName", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var req struct {
			Username *string
			Pw       *string
		}
		if err := c.Bind(&req); err != nil {
			return nil, err
		}
		return authenticateByName(c, deref(req.Username), deref(req.Pw))
	})
	jf.Route("POST", "/Users/AuthenticateWithQuickConnect", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var req struct{ Secret string }
		if err := c.Bind(&req); err != nil {
			return nil, err
		}
		raw, err := jf.QuickConnectResultFor(req.Secret)
		if err != nil {
			return nil, err
		}
		return jf.JSON(raw)
	})
	password := func(c *jf.Ctx, userID string) (*wasmserver.Response, error) {
		var req struct {
			CurrentPw     *string
			NewPw         *string
			ResetPassword bool
		}
		if err := c.Bind(&req); err != nil {
			return nil, err
		}
		u, err := targetUser(c, userID)
		if err != nil {
			return nil, err
		}
		if !assertCanUpdateUser(c, u, true) {
			return text(http.StatusForbidden, "User is not allowed to update the password."), nil
		}
		if req.ResetPassword {
			jf.SetPassword(u, "")
			return noErr(jf.SaveUser(u))
		}
		if !c.Auth.IsAdmin || (userID != "" && jf.FormatID(userID) == c.Auth.UserID) {
			ok, err := jf.AuthenticateUser(u.Name, deref(req.CurrentPw), c.RemoteIP(), false)
			if err != nil || ok == nil {
				return text(http.StatusForbidden, "Invalid user or password entered."), nil
			}
			u = ok
		}
		jf.SetPassword(u, deref(req.NewPw))
		if err := jf.SaveUser(u); err != nil {
			return nil, err
		}
		return noErr(jf.RevokeUserTokens(u.ID, c.Auth.Token))
	}
	jf.Route("POST", "/Users/Password", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return password(c, c.Query("userId"))
	})
	jf.Route("POST", "/Users/{userId}/Password", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return password(c, c.Param("userId"))
	})
	jf.Route("POST", "/Users/{userId}/EasyPassword", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return &wasmserver.Response{Status: http.StatusForbidden}, nil
	})
	update := func(c *jf.Ctx, userID string) (*wasmserver.Response, error) {
		var dto struct {
			Name          string
			Configuration *jf.UserConfiguration
		}
		if err := c.Bind(&dto); err != nil {
			return nil, err
		}
		u, err := targetUser(c, userID)
		if err != nil {
			return nil, err
		}
		if !assertCanUpdateUser(c, u, true) {
			return text(http.StatusForbidden, "User update not allowed."), nil
		}
		if u.Name != dto.Name {
			if err := jf.RenameUser(u, dto.Name); err != nil {
				return nil, err
			}
		}
		if dto.Configuration != nil {
			if err := jf.UpdateUserConfiguration(u, *dto.Configuration); err != nil {
				return nil, err
			}
		}
		return jf.NoContent()
	}
	jf.Route("POST", "/Users", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return update(c, c.Query("userId")) })
	jf.Route("POST", "/Users/{userId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return update(c, c.Param("userId")) })
	jf.Route("POST", "/Users/{userId}/Policy", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		pol := jf.DefaultUserPolicy()
		if err := c.Bind(&pol); err != nil {
			return nil, err
		}
		u, err := jf.GetUser(c.Param("userId"))
		if err != nil {
			return nil, err
		}
		if u == nil {
			return nil, jf.NotFound("")
		}
		users, err := jf.Users()
		if err != nil {
			return nil, err
		}
		count := func(f func(*jf.User) bool) int {
			n := 0
			for _, x := range users {
				if f(x) {
					n++
				}
			}
			return n
		}
		if !pol.IsAdministrator && u.IsAdmin() && count(func(x *jf.User) bool { return x.IsAdmin() }) == 1 {
			return text(http.StatusForbidden, "There must be at least one user in the system with administrative access."), nil
		}
		if pol.IsDisabled && u.IsAdmin() {
			return text(http.StatusForbidden, "Administrators cannot be disabled."), nil
		}
		if pol.IsDisabled && !u.IsDisabled() {
			if count(func(x *jf.User) bool { return !x.IsDisabled() }) == 1 {
				return text(http.StatusForbidden, "There must be at least one enabled user in the system."), nil
			}
			if err := jf.RevokeUserTokens(u.ID, c.Auth.Token); err != nil {
				return nil, err
			}
		}
		return noErr(jf.UpdateUserPolicy(u, pol))
	})
	config := func(c *jf.Ctx, userID string) (*wasmserver.Response, error) {
		conf := jf.DefaultUserConfiguration()
		if err := c.Bind(&conf); err != nil {
			return nil, err
		}
		u, err := targetUser(c, userID)
		if err != nil {
			return nil, err
		}
		if !assertCanUpdateUser(c, u, true) {
			return text(http.StatusForbidden, "User configuration update not allowed"), nil
		}
		return noErr(jf.UpdateUserConfiguration(u, conf))
	}
	jf.Route("POST", "/Users/Configuration", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return config(c, c.Query("userId"))
	})
	jf.Route("POST", "/Users/{userId}/Configuration", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return config(c, c.Param("userId"))
	})
	jf.Route("POST", "/Users/New", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var req struct {
			Name     string
			Password *string
		}
		if err := c.Bind(&req); err != nil {
			return nil, err
		}
		u, err := jf.CreateUser(req.Name)
		if err != nil {
			return nil, err
		}
		if req.Password != nil {
			jf.SetPassword(u, *req.Password)
			if err := jf.SaveUser(u); err != nil {
				return nil, err
			}
		}
		return jf.JSON(jf.UserDtoOf(u, c.RemoteIP()))
	})
	// DefaultPasswordResetProvider writes a PIN file on the server; a hosted
	// server has no such file, so the client is told to contact the admin.
	jf.Route("POST", "/Users/ForgotPassword", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(map[string]any{"Action": "ContactAdmin"})
	})
	jf.Route("POST", "/Users/ForgotPassword/Pin", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(map[string]any{"Success": false, "UsersReset": []string{}})
	})
}
