// Authentication: port of Jellyfin.Server.Implementations/Security/
// AuthorizationContext.cs, Emby.Server.Implementations/HttpServer/Security/
// AuthService.cs, Jellyfin.Api/Auth/CustomAuthenticationHandler.cs and the
// policy handlers in Jellyfin.Api/Auth/*.
package jf

import (
	"net/url"
	"strings"
	"time"
)

// ParseAuthorizationParts is AuthorizationContext.GetParts: the
// `Key="Value", Key2="Value"` list after the scheme.
func ParseAuthorizationParts(header string) map[string]string {
	result := map[string]string{}
	escaped := false
	start := 0
	key := ""
	rs := []rune(header)
	i := 0
	for ; i < len(rs); i++ {
		tok := rs[i]
		if tok == '"' || tok == ',' {
			escaped = (!escaped) == (tok == '"')
			if tok == ',' && !escaped {
				if start < i {
					result[key] = urlDecode(strings.Trim(strings.TrimSpace(string(rs[start:i])), `"`))
					key = ""
				}
				start = i + 1
			}
		} else if !escaped && tok == '=' {
			key = strings.TrimSpace(string(rs[start:i]))
			start = i + 1
		}
	}
	if start < i {
		result[key] = urlDecode(strings.Trim(strings.TrimSpace(string(rs[start:i])), `"`))
	}
	return result
}

// urlDecode is WebUtility.UrlDecode (+ → space, %XX; invalid escapes kept).
func urlDecode(s string) string {
	if v, err := url.QueryUnescape(s); err == nil {
		return v
	}
	return strings.ReplaceAll(s, "+", " ")
}

// parseAuthorizationHeader is GetAuthorization: scheme MediaBrowser (or
// Emby with legacy authorization), nil otherwise.
func parseAuthorizationHeader(h string, legacy bool) map[string]string {
	sp := strings.IndexByte(h, ' ')
	if sp < 0 {
		return nil
	}
	name := h[:sp]
	if !strings.EqualFold(name, "MediaBrowser") && !(legacy && strings.EqualFold(name, "Emby")) {
		return nil
	}
	return ParseAuthorizationParts(h[sp+1:])
}

// authorizationFields reads Client/Device/DeviceId/Version/Token from the
// request (GetAuthorizationInfoFromDictionary before the token lookup).
func authorizationFields(c *Ctx) *AuthInfo {
	legacy := ServerConfig().EnableLegacyAuthorization
	h := c.Header("Authorization")
	if legacy && h == "" {
		h = c.Header("X-Emby-Authorization")
	}
	info := &AuthInfo{}
	if h != "" {
		if parts := parseAuthorizationHeader(h, legacy); parts != nil {
			info.DeviceID = parts["DeviceId"]
			info.Device = parts["Device"]
			info.Client = parts["Client"]
			info.Version = parts["Version"]
			info.Token = parts["Token"]
		}
	}
	if legacy && info.Token == "" {
		info.Token = c.Header("X-Emby-Token")
	}
	if legacy && info.Token == "" {
		info.Token = c.Header("X-MediaBrowser-Token")
	}
	if info.Token == "" {
		info.Token = c.Query("ApiKey")
	}
	if legacy && info.Token == "" {
		info.Token = c.Query("api_key")
	}
	// The DynApp agent turns `Authorization: Bearer <dynapp token>` into
	// ctx.user; any other bearer value is not a Jellyfin token.
	return info
}

func authenticate(c *Ctx) (*AuthInfo, error) {
	info := authorizationFields(c)
	if info.Token == "" {
		return nil, nil
	}
	dev, err := DeviceByToken(info.Token)
	if err != nil {
		return nil, err
	}
	if dev != nil {
		update := false
		if strings.TrimSpace(info.Client) == "" {
			info.Client = dev.AppName
		}
		if strings.TrimSpace(info.DeviceID) == "" {
			info.DeviceID = dev.DeviceID
		}
		allowUpdate := !strings.Contains(strings.ToLower(info.Client), "chromecast")
		if strings.TrimSpace(info.Device) == "" {
			info.Device = dev.DeviceName
		} else if !strings.EqualFold(info.Device, dev.DeviceName) && allowUpdate {
			update = true
			dev.DeviceName = info.Device
		}
		if strings.TrimSpace(info.Version) == "" {
			info.Version = dev.AppVersion
		} else if !strings.EqualFold(info.Version, dev.AppVersion) && allowUpdate {
			update = true
			dev.AppVersion = info.Version
		}
		if time.Since(dev.LastActivity()) > 3*time.Minute {
			dev.DateLastActivity = DBTime(time.Now())
			update = true
		}
		u, err := GetUser(dev.UserID)
		if err != nil {
			return nil, err
		}
		if update {
			_ = UpdateDevice(dev)
		}
		if u == nil {
			return nil, Unauthorized("Invalid token.")
		}
		if !CanAccessDevice(u, dev.DeviceID) {
			return nil, Unauthorized("Device access revoked.")
		}
		if u.IsDisabled() {
			return nil, Unauthorized("User account has been disabled.")
		}
		info.UserID = u.ID
		info.UserName = u.Name
		info.IsAdmin = u.IsAdmin()
		c.user = u
		return info, nil
	}
	key, err := APIKeyByToken(info.Token)
	if err != nil {
		return nil, err
	}
	if key == nil {
		return nil, Unauthorized("Invalid token.")
	}
	info.IsAPIKey = true
	info.IsAdmin = true
	info.Client = key.Name
	if strings.TrimSpace(info.DeviceID) == "" {
		info.DeviceID = SystemID()
	}
	if strings.TrimSpace(info.Device) == "" {
		info.Device = ServerName()
	}
	if strings.TrimSpace(info.Version) == "" {
		info.Version = Version
	}
	return info, nil
}

// checkPolicy is DefaultAuthorizationHandler + the policy's handler.
func checkPolicy(c *Ctx, policy Policy) error {
	a := c.Auth
	if a.IsAPIKey {
		return nil
	}
	if a.UserID == "" {
		// Only during the wizard; FirstTimeSetup handlers decide.
		return Unauthorized("Unauthorized")
	}
	u, err := CurrentUser(c)
	if err != nil {
		return err
	}
	if u == nil {
		return NotFound("User not found")
	}
	if !c.IsLocal() && !u.HasPermission(PermEnableRemoteAccess) {
		return Forbidden("Forbidden")
	}
	admin := u.IsAdmin()
	switch policy {
	case Elevated, FirstTimeSetupOrElevated, LocalAccessOrRequiresElevation:
		if !admin {
			return Forbidden("Forbidden")
		}
		return nil
	}
	switch policy {
	case Authenticated, IgnoreParentalControl, FirstTimeSetupOrDefault, FirstTimeSetupOrIgnoreParentalControl,
		LocalAccessOnly, AnonymousLanAccess, Anonymous,
		Download, CollectionManagement, SubtitleManagement, LyricManagement, LiveTvAccess, LiveTvManagement,
		SyncPlayHasAccess, SyncPlayCreateGroup, SyncPlayJoinGroup, SyncPlayIsInGroup:
	default:
		// A policy without a handler here is refused rather than
		// silently treated as "any signed-in user".
		return Forbidden("Forbidden")
	}
	if admin {
		return nil
	}
	if policy != IgnoreParentalControl && policy != FirstTimeSetupOrIgnoreParentalControl && !u.IsParentalScheduleAllowed() {
		return Forbidden("Forbidden")
	}
	perm := ""
	switch policy {
	case Download:
		perm = PermEnableContentDownloading
	case CollectionManagement:
		perm = PermEnableCollectionManagement
	case SubtitleManagement:
		perm = PermEnableSubtitleManagement
	case LyricManagement:
		perm = PermEnableLyricManagement
	case LiveTvAccess:
		perm = PermEnableLiveTvAccess
	case LiveTvManagement:
		perm = PermEnableLiveTvManagement
	case SyncPlayHasAccess:
		if u.Policy.SyncPlayAccess == "None" && !syncPlayUserActive(u.ID) {
			return Forbidden("Forbidden")
		}
	case SyncPlayCreateGroup:
		if u.Policy.SyncPlayAccess != "CreateAndJoinGroups" {
			return Forbidden("Forbidden")
		}
	case SyncPlayJoinGroup:
		if u.Policy.SyncPlayAccess == "None" {
			return Forbidden("Forbidden")
		}
	case SyncPlayIsInGroup:
		if !syncPlayUserActive(u.ID) {
			return Forbidden("Forbidden")
		}
	}
	if perm != "" && !u.HasPermission(perm) {
		return Forbidden("Forbidden")
	}
	return nil
}

// SyncPlayUserActive is set by the SyncPlay controller.
var SyncPlayUserActive = func(userID string) bool { return false }

func syncPlayUserActive(id string) bool { return SyncPlayUserActive(id) }

func init() {
	Authenticate = authenticate
	CheckPolicy = checkPolicy
}

// AuthorizationFields parses the client fields and token of a request
// without validating the token (GetAuthorizationInfo for anonymous calls).
func AuthorizationFields(c *Ctx) *AuthInfo { return authorizationFields(c) }
