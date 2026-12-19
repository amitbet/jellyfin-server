// Port of Jellyfin.Api/Controllers/DevicesController.cs,
// ApiKeyController.cs and QuickConnectController.cs.
package api

import (
	"net/http"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	jf.Route("GET", "/Devices", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		userID, err := jf.UserIDFor(c, c.Query("userId"))
		if err != nil {
			return nil, err
		}
		devs, err := jf.DevicesWhere("", "")
		if err != nil {
			return nil, err
		}
		var user *jf.User
		if userID != "" {
			if user, err = jf.GetUser(userID); err != nil {
				return nil, err
			}
			if user == nil {
				return nil, jf.NotFound("")
			}
		}
		items := []jf.DeviceInfoDto{}
		for i := range devs {
			if user != nil && !jf.CanAccessDevice(user, devs[i].DeviceID) {
				continue
			}
			dto, err := jf.DeviceInfoOf(&devs[i])
			if err != nil {
				return nil, err
			}
			items = append(items, *dto)
		}
		return jf.JSON(model.QueryResult[jf.DeviceInfoDto]{Items: items, TotalRecordCount: len(items)})
	})
	firstDevice := func(id string) (*jf.Device, error) {
		devs, err := jf.DevicesWhere(id, "")
		if err != nil || len(devs) == 0 {
			return nil, err
		}
		return &devs[0], nil
	}
	jf.Route("GET", "/Devices/Info", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		d, err := firstDevice(c.Query("id"))
		if err != nil {
			return nil, err
		}
		if d == nil {
			return nil, jf.NotFound("")
		}
		dto, err := jf.DeviceInfoOf(d)
		if err != nil {
			return nil, err
		}
		return jf.JSON(dto)
	})
	jf.Route("GET", "/Devices/Options", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		o, err := jf.GetDeviceOptions(c.Query("id"))
		if err != nil {
			return nil, err
		}
		if o == nil {
			return nil, jf.NotFound("")
		}
		return jf.JSON(o)
	})
	jf.Route("POST", "/Devices/Options", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var dto struct{ CustomName *string }
		if err := c.Bind(&dto); err != nil {
			return nil, err
		}
		return noErr(jf.UpdateDeviceOptions(c.Query("id"), dto.CustomName))
	})
	jf.Route("DELETE", "/Devices", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		// Validate the entire batch before revoking any sessions.
		ids := c.QueryValues("id")
		if len(ids) == 0 {
			return nil, jf.BadRequest("Device id required")
		}
		var devs []jf.Device
		seen := map[string]bool{}
		for _, id := range ids {
			if id == "" {
				return nil, jf.BadRequest("Device id required")
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			matches, err := jf.DevicesWhere(id, "")
			if err != nil {
				return nil, err
			}
			if len(matches) == 0 {
				return nil, jf.BadRequest("Unknown device")
			}
			devs = append(devs, matches...)
		}
		for i := range devs {
			if err := jf.Logout(&devs[i]); err != nil {
				return nil, err
			}
		}
		return jf.NoContent()
	})

	// ---- API keys ----
	jf.Route("GET", "/Auth/Keys", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		keys, err := jf.APIKeys()
		if err != nil {
			return nil, err
		}
		type authInfo struct {
			ID               int64   `json:"Id"`
			AccessToken      string  `json:"AccessToken"`
			DeviceID         string  `json:"DeviceId"`
			AppName          string  `json:"AppName"`
			AppVersion       string  `json:"AppVersion"`
			DeviceName       string  `json:"DeviceName"`
			UserID           string  `json:"UserId"`
			IsActive         bool    `json:"IsActive"`
			DateCreated      jf.Time `json:"DateCreated"`
			DateLastActivity jf.Time `json:"DateLastActivity"`
		}
		items := []authInfo{}
		for _, k := range keys {
			created, _ := jf.ParseTime(k.DateCreated)
			items = append(items, authInfo{AccessToken: k.AccessToken, AppName: k.Name, UserID: jf.EmptyID,
				DateCreated: jf.NewTime(created), DateLastActivity: jf.Time{}})
		}
		return jf.JSON(model.QueryResult[authInfo]{Items: items, TotalRecordCount: len(items)})
	})
	jf.Route("POST", "/Auth/Keys", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		app := c.Query("app")
		if app == "" {
			return nil, jf.BadRequest("app is required")
		}
		_, err := jf.CreateAPIKey(app)
		return noErr(err)
	})
	jf.Route("DELETE", "/Auth/Keys/{key}", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return noErr(jf.DeleteAPIKey(c.Param("key")))
	})

	// ---- Quick Connect ----
	jf.Route("GET", "/QuickConnect/Enabled", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(jf.QuickConnectEnabled())
	})
	initiate := func(c *jf.Ctx) (*wasmserver.Response, error) {
		r, err := jf.QuickConnectInitiate(authFields(c), c.RemoteIP())
		if err != nil {
			return nil, err
		}
		return jf.JSON(r)
	}
	jf.Route("POST", "/QuickConnect/Initiate", jf.Anonymous, initiate)
	jf.Route("GET", "/QuickConnect/Initiate", jf.Anonymous, initiate)
	jf.Route("GET", "/QuickConnect/Connect", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		r, err := jf.QuickConnectStatus(c.Query("secret"))
		if err != nil {
			return nil, err
		}
		return jf.JSON(r)
	})
	jf.Route("POST", "/QuickConnect/Authorize", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		userID, err := jf.UserIDFor(c, c.Query("userId"))
		if err != nil {
			return nil, err
		}
		if userID == "" {
			return text(http.StatusForbidden, "Unknown user id"), nil
		}
		if err := jf.QuickConnectAuthorize(userID, c.Query("code")); err != nil {
			return nil, err
		}
		return jf.JSON(true)
	})
}
