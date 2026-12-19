// Port of Jellyfin.Api/Controllers/SystemController.cs, StartupController.cs,
// ConfigurationController.cs, BrandingController.cs, LocalizationController.cs,
// TimeSyncController.cs, ActivityLogController.cs, ClientLogController.cs,
// DashboardController.cs, PluginsController.cs, PackageController.cs and
// BackupController.cs.
package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// PublicSystemInfo ports MediaBrowser.Model/System/PublicSystemInfo.cs.
type PublicSystemInfo struct {
	LocalAddress           string `json:"LocalAddress,omitempty"`
	ServerName             string `json:"ServerName"`
	Version                string `json:"Version"`
	ProductName            string `json:"ProductName"`
	OperatingSystem        string `json:"OperatingSystem"`
	ID                     string `json:"Id"`
	StartupWizardCompleted *bool  `json:"StartupWizardCompleted,omitempty"`
}

// SystemInfo ports MediaBrowser.Model/System/SystemInfo.cs.
type SystemInfo struct {
	PublicSystemInfo
	OperatingSystemDisplayName string                       `json:"OperatingSystemDisplayName"`
	PackageName                string                       `json:"PackageName,omitempty"`
	HasPendingRestart          bool                         `json:"HasPendingRestart"`
	IsShuttingDown             bool                         `json:"IsShuttingDown"`
	SupportsLibraryMonitor     bool                         `json:"SupportsLibraryMonitor"`
	WebSocketPortNumber        int                          `json:"WebSocketPortNumber"`
	CompletedInstallations     []any                        `json:"CompletedInstallations"`
	CanSelfRestart             bool                         `json:"CanSelfRestart"`
	CanLaunchWebBrowser        bool                         `json:"CanLaunchWebBrowser"`
	ProgramDataPath            string                       `json:"ProgramDataPath"`
	WebPath                    string                       `json:"WebPath"`
	ItemsByNamePath            string                       `json:"ItemsByNamePath"`
	CachePath                  string                       `json:"CachePath"`
	LogPath                    string                       `json:"LogPath"`
	InternalMetadataPath       string                       `json:"InternalMetadataPath"`
	TranscodingTempPath        string                       `json:"TranscodingTempPath"`
	CastReceiverApplications   []jf.CastReceiverApplication `json:"CastReceiverApplications"`
	HasUpdateAvailable         bool                         `json:"HasUpdateAvailable"`
	EncoderLocation            string                       `json:"EncoderLocation"`
	SystemArchitecture         string                       `json:"SystemArchitecture"`
}

// localAddress is SystemManager's GetSmartApiUrl: how this client reached us.
func localAddress(c *jf.Ctx) string {
	host := c.Req.Host
	if host == "" {
		host = c.Header("Host")
	}
	if host == "" {
		return ""
	}
	scheme := c.Req.Scheme
	if scheme == "" {
		scheme = "http"
	}
	return scheme + "://" + host + jf.BaseURL
}

func publicInfo(c *jf.Ctx) PublicSystemInfo {
	done := jf.ServerConfig().IsStartupWizardCompleted
	return PublicSystemInfo{LocalAddress: localAddress(c), ServerName: jf.ServerName(), Version: jf.Version,
		ProductName: jf.ProductName, ID: jf.SystemID(), StartupWizardCompleted: &done}
}

func init() {
	// ---- System ----
	jf.Route("GET", "/System/Info", jf.FirstTimeSetupOrIgnoreParentalControl, func(c *jf.Ctx) (*wasmserver.Response, error) {
		cfg := jf.ServerConfig()
		return jf.JSON(SystemInfo{PublicSystemInfo: publicInfo(c), PackageName: "dynapp", SupportsLibraryMonitor: true,
			WebSocketPortNumber: 8096, CompletedInstallations: []any{}, CanSelfRestart: true,
			ProgramDataPath: "/data", WebPath: "/web", ItemsByNamePath: "/data/metadata", CachePath: "/data/cache",
			LogPath: "/data/log", InternalMetadataPath: "/data/metadata", TranscodingTempPath: "/data/transcodes",
			CastReceiverApplications: cfg.CastReceiverApplications, EncoderLocation: "System", SystemArchitecture: "Wasm"})
	})
	jf.Route("GET", "/System/Info/Public", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(publicInfo(c))
	})
	jf.Route("GET", "/System/Info/Storage", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		folder := func(p string) map[string]any {
			return map[string]any{"Path": p, "FreeSpace": -1, "UsedSpace": -1, "StorageType": nil, "DeviceId": nil}
		}
		return jf.JSON(map[string]any{"ProgramDataFolder": folder("/data"), "WebFolder": folder("/web"),
			"ImageCacheFolder": folder("/data/cache/images"), "CacheFolder": folder("/data/cache"), "LogFolder": folder("/data/log"),
			"InternalMetadataFolder": folder("/data/metadata"), "TranscodingTempFolder": folder("/data/transcodes"), "Libraries": []any{}})
	})
	ping := func(c *jf.Ctx) (*wasmserver.Response, error) { return jf.JSON(jf.ProductName) }
	jf.Route("GET", "/System/Ping", jf.Anonymous, ping)
	jf.Route("POST", "/System/Ping", jf.Anonymous, ping)
	// The DynApp agent owns the process; restart/shutdown are no-ops.
	jf.Route("POST", "/System/Restart", jf.LocalAccessOrRequiresElevation, noContent)
	jf.Route("POST", "/System/Shutdown", jf.Elevated, noContent)
	jf.Route("GET", "/System/Logs", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) { return jf.JSON([]any{}) })
	jf.Route("GET", "/System/Logs/Log", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("Log file not found.")
	})
	jf.Route("GET", "/System/Endpoint", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		local := c.IsOwnerLoopback() || strings.HasPrefix(c.RemoteIP(), "127.") || c.RemoteIP() == "::1"
		return jf.JSON(map[string]bool{"IsLocal": local, "IsInNetwork": c.IsLocal()})
	})

	// ---- Startup (class policy FirstTimeSetupOrElevated) ----
	jf.Route("POST", "/Startup/Complete", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		// Not upstream: any token issued to the wizard's admin before the
		// wizard finished is revoked, so a LAN peer that signed in early
		// cannot keep it (jellyfin-web signs in only after this call).
		if err := revokeFirstUser(c); err != nil {
			return nil, err
		}
		cfg := jf.ServerConfig()
		cfg.IsStartupWizardCompleted = true
		return noErr(jf.SaveServerConfig(cfg))
	})
	jf.Route("GET", "/Startup/Configuration", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		cfg := jf.ServerConfig()
		return jf.JSON(map[string]string{"ServerName": cfg.ServerName, "UICulture": cfg.UICulture,
			"MetadataCountryCode": cfg.MetadataCountryCode, "PreferredMetadataLanguage": cfg.PreferredMetadataLanguage})
	})
	jf.Route("POST", "/Startup/Configuration", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var dto struct {
			ServerName, UICulture, MetadataCountryCode, PreferredMetadataLanguage *string
		}
		if err := c.Bind(&dto); err != nil {
			return nil, err
		}
		cfg := jf.ServerConfig()
		cfg.ServerName, cfg.UICulture = deref(dto.ServerName), deref(dto.UICulture)
		cfg.MetadataCountryCode, cfg.PreferredMetadataLanguage = deref(dto.MetadataCountryCode), deref(dto.PreferredMetadataLanguage)
		return noErr(jf.SaveServerConfig(cfg))
	})
	jf.Route("POST", "/Startup/RemoteAccess", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var dto struct{ EnableRemoteAccess bool }
		if err := c.Bind(&dto); err != nil {
			return nil, err
		}
		var net map[string]any
		if err := jf.NamedConfig("network", &net); err != nil {
			return nil, err
		}
		net["EnableRemoteAccess"] = dto.EnableRemoteAccess
		return noErr(jf.SaveNamedConfig("network", net))
	})
	firstUser := func(c *jf.Ctx) (*wasmserver.Response, error) {
		if err := jf.EnsureDefaultUser(); err != nil {
			return nil, err
		}
		u, err := firstUserRow()
		if err != nil {
			return nil, err
		}
		return jf.JSON(map[string]any{"Name": u.Name, "Password": nil})
	}
	jf.Route("GET", "/Startup/User", jf.FirstTimeSetupOrElevated, firstUser)
	jf.Route("GET", "/Startup/FirstUser", jf.FirstTimeSetupOrElevated, firstUser)
	jf.Route("POST", "/Startup/User", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var dto struct {
			Name     *string
			Password *string
		}
		if err := c.Bind(&dto); err != nil {
			return nil, err
		}
		u, err := firstUserRow()
		if err != nil {
			return nil, err
		}
		if u == nil {
			return nil, jf.NotFound("")
		}
		if dto.Password == nil || strings.TrimSpace(*dto.Password) == "" {
			return nil, jf.BadRequest("Password must not be empty")
		}
		if dto.Name != nil && !strings.EqualFold(*dto.Name, u.Name) {
			if err := jf.RenameUser(u, *dto.Name); err != nil {
				return nil, err
			}
		}
		jf.SetPassword(u, *dto.Password)
		if err := jf.SaveUser(u); err != nil {
			return nil, err
		}
		// Not upstream: setting the first user's credentials revokes every
		// token issued for it so far.
		return noErr(revokeFirstUser(c))
	})

	// ---- Configuration ----
	jf.Route("GET", "/System/Configuration", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(jf.ServerConfig())
	})
	jf.Route("POST", "/System/Configuration", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		cfg := jf.DefaultServerConfig()
		if err := c.Bind(cfg); err != nil {
			return nil, err
		}
		return noErr(jf.SaveServerConfig(cfg))
	})
	jf.Route("GET", "/System/Configuration/MetadataOptions/Default", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		o := jf.NewMetadataOptions("")
		return jf.JSON(o)
	})
	jf.Route("GET", "/System/Configuration/{key}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		if strings.EqualFold(c.Param("key"), "livetv") && !c.Auth.IsAdmin {
			return nil, jf.Forbidden("Live TV configuration requires administrator access")
		}
		raw, err := jf.NamedConfigJSON(c.Param("key"))
		if err != nil {
			return nil, err
		}
		body := string(raw)
		return &wasmserver.Response{Status: 200, Body: &body, Headers: map[string]string{"Content-Type": "application/json; charset=utf-8"}}, nil
	})
	jf.Route("POST", "/System/Configuration/{key}", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		key := strings.ToLower(c.Param("key"))
		var body map[string]any
		if err := c.Bind(&body); err != nil {
			return nil, err
		}
		if key == "network" {
			if b, ok := body["BaseUrl"].(string); ok {
				body["BaseUrl"] = jf.NormalizeBaseURL(b)
			}
		}
		if key == "branding" {
			// The splash screen location is set only by its upload route
			// (a blob this server wrote), never by the client.
			var cur map[string]any
			if err := jf.NamedConfig("branding", &cur); err != nil {
				return nil, err
			}
			delete(body, "SplashscreenLocation")
			for k := range body {
				if strings.EqualFold(k, "SplashscreenLocation") {
					delete(body, k)
				}
			}
			if loc, ok := cur["SplashscreenLocation"]; ok {
				body["SplashscreenLocation"] = loc
			}
		}
		if key == "livetv" && SaveLiveTVConfig != nil {
			return noErr(SaveLiveTVConfig(body))
		}
		return noErr(jf.SaveNamedConfig(key, body))
	})
	jf.Route("POST", "/System/Configuration/Branding", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var dto struct {
			LoginDisclaimer     *string
			CustomCss           *string
			SplashscreenEnabled bool
		}
		if err := c.Bind(&dto); err != nil {
			return nil, err
		}
		var cur map[string]any
		if err := jf.NamedConfig("branding", &cur); err != nil {
			return nil, err
		}
		cur["LoginDisclaimer"], cur["CustomCss"], cur["SplashscreenEnabled"] = dto.LoginDisclaimer, dto.CustomCss, dto.SplashscreenEnabled
		return noErr(jf.SaveNamedConfig("branding", cur))
	})
	jf.Route("POST", "/System/MediaEncoder/Path", jf.FirstTimeSetupOrElevated, noContent)

	// ---- Branding ----
	jf.Route("GET", "/Branding/Configuration", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var b struct {
			LoginDisclaimer     *string `json:"LoginDisclaimer,omitempty"`
			CustomCss           *string `json:"CustomCss,omitempty"`
			SplashscreenEnabled bool    `json:"SplashscreenEnabled"`
		}
		if err := jf.NamedConfig("branding", &b); err != nil {
			return nil, err
		}
		return jf.JSON(b)
	})
	css := func(c *jf.Ctx) (*wasmserver.Response, error) {
		var b struct{ CustomCss *string }
		_ = jf.NamedConfig("branding", &b)
		s := deref(b.CustomCss)
		return &wasmserver.Response{Status: 200, Body: &s, Headers: map[string]string{"Content-Type": "text/css"}}, nil
	}
	jf.Route("GET", "/Branding/Css", jf.Anonymous, css)
	jf.Route("GET", "/Branding/Css.css", jf.Anonymous, css)
	// GET /Branding/Splashscreen is served by media/images.go.

	// ---- Localization (class: FirstTimeSetupOrDefault) ----
	jf.Route("GET", "/Localization/Cultures", jf.FirstTimeSetupOrDefault, func(c *jf.Ctx) (*wasmserver.Response, error) {
		seen := map[string]bool{}
		out := []jf.CultureDto{}
		for _, cu := range jf.Cultures() {
			k := strings.ToLower(cu.DisplayName)
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, cu)
		}
		sortCultures(out)
		return jf.JSON(out)
	})
	jf.Route("GET", "/Localization/Countries", jf.FirstTimeSetupOrDefault, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(jf.Countries())
	})
	jf.Route("GET", "/Localization/ParentalRatings", jf.FirstTimeSetupOrDefault, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(jf.ParentalRatings())
	})
	jf.Route("GET", "/Localization/Options", jf.FirstTimeSetupOrDefault, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(jf.LocalizationOptions())
	})

	// ---- TimeSync ----
	jf.Route("GET", "/GetUtcTime", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		now := jf.Now()
		return jf.JSON(map[string]jf.Time{"RequestReceptionTime": now, "ResponseTransmissionTime": jf.Now()})
	})

	// ---- ActivityLog ----
	jf.Route("GET", "/System/ActivityLog/Entries", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		q := jf.ActivityQuery{
			StartIndex: max(0, c.QueryInt("startIndex", 0)), Limit: max(0, c.QueryInt("limit", 100)),
			HasUserID: c.QueryBool("hasUserId"), Name: c.Query("name"), Overview: c.Query("overview"), ShortOverview: c.Query("shortOverview"),
			Type: c.Query("type"), ItemID: c.Query("itemId"), Username: c.Query("username"), Severity: c.Query("severity"),
			SortBy: c.QueryAll("sortBy"), SortOrder: c.QueryAll("sortOrder"),
		}
		for name, dst := range map[string]**time.Time{"minDate": &q.MinDate, "maxDate": &q.MaxDate} {
			if raw := c.Query(name); raw != "" {
				date, err := jf.ParseTime(raw)
				if err != nil {
					return nil, jf.BadRequest("Invalid " + name)
				}
				*dst = &date
			}
		}
		items, total, err := jf.QueryActivity(q)
		if err != nil {
			return nil, err
		}
		return jf.JSON(model.QueryResult[jf.ActivityLogEntry]{Items: items, TotalRecordCount: total, StartIndex: q.StartIndex})
	})

	// ---- ClientLog ----
	jf.Route("POST", "/ClientLog/Document", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		if !jf.ServerConfig().AllowClientLogUpload {
			return &wasmserver.Response{Status: http.StatusForbidden}, nil
		}
		data, _ := c.Req.Bytes()
		if len(data) > 1<<20 {
			return &wasmserver.Response{Status: http.StatusRequestEntityTooLarge}, nil
		}
		name := "upload_" + c.Auth.Client + "_" + c.Auth.Version + "_" + time.Now().UTC().Format("20060102150405") + "_" + jf.NewID()[:8] + ".log"
		wasmserver.Log("info", "client log", name, string(data))
		return jf.JSON(map[string]string{"FileName": name})
	})

	// ---- Dashboard ----
	jf.Route("GET", "/web/ConfigurationPages", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON([]any{})
	})
	jf.Route("GET", "/web/ConfigurationPage", jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("")
	})

	// ---- Plugins / Packages (no plugin support in the hosted runtime) ----
	jf.Route("GET", "/Plugins", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) { return jf.JSON([]any{}) })
	notFound := func(c *jf.Ctx) (*wasmserver.Response, error) { return nil, jf.NotFound("Plugin not found.") }
	for _, p := range []string{"/Plugins/{pluginId}/{version}/Enable", "/Plugins/{pluginId}/{version}/Disable",
		"/Plugins/{pluginId}/Configuration", "/Plugins/{pluginId}/Manifest"} {
		jf.Route("POST", p, jf.Elevated, notFound)
	}
	jf.Route("DELETE", "/Plugins/{pluginId}/{version}", jf.Elevated, notFound)
	jf.Route("DELETE", "/Plugins/{pluginId}", jf.Elevated, notFound)
	jf.Route("GET", "/Plugins/{pluginId}/Configuration", jf.Elevated, notFound)
	jf.Route("GET", "/Plugins/{pluginId}/{version}/Image", jf.Elevated, notFound)
	jf.Route("GET", "/Packages", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) { return jf.JSON([]any{}) })
	jf.Route("GET", "/Packages/{name}", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("Package not found.")
	})
	jf.Route("POST", "/Packages/Installed/{name}", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("Package not found.")
	})
	jf.Route("DELETE", "/Packages/Installing/{packageId}", jf.Elevated, noContent)
	jf.Route("GET", "/Repositories", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(jf.ServerConfig().PluginRepositories)
	})
	jf.Route("POST", "/Repositories", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var repos []jf.RepositoryInfo
		if err := c.Bind(&repos); err != nil {
			return nil, err
		}
		cfg := jf.ServerConfig()
		cfg.PluginRepositories = repos
		return noErr(jf.SaveServerConfig(cfg))
	})

	// ---- Backup (not available: the agent snapshots the whole server) ----
	jf.Route("GET", "/Backup", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) { return jf.JSON([]any{}) })
	jf.Route("GET", "/Backup/Manifest", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("Backup not found.")
	})
	jf.Route("POST", "/Backup/Create", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("Backups are managed by the DynApp agent.")
	})
	jf.Route("POST", "/Backup/Restore", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("Backup not found.")
	})
}

// revokeFirstUser logs out every token and session of the wizard's first
// user. An administrator finishing the wizard again after setup keeps the
// token of the current request.
func revokeFirstUser(c *jf.Ctx) error {
	u, err := firstUserRow()
	if err != nil || u == nil {
		return err
	}
	if c.Auth != nil && c.Auth.UserID == u.ID && jf.IsSetupComplete() {
		return jf.RevokeUserTokens(u.ID, c.Auth.Token)
	}
	return jf.RevokeAllUserAccess(u.ID)
}

func firstUserRow() (*jf.User, error) {
	users, err := jf.Users()
	if err != nil || len(users) == 0 {
		return nil, err
	}
	first := users[0]
	for _, u := range users {
		if u.InternalID < first.InternalID {
			first = u
		}
	}
	return first, nil
}

func sortCultures(c []jf.CultureDto) {
	for i := 1; i < len(c); i++ {
		for k := i; k > 0 && c[k].DisplayName < c[k-1].DisplayName; k-- {
			c[k], c[k-1] = c[k-1], c[k]
		}
	}
}

var _ = json.Marshal

// SaveLiveTVConfig validates and refreshes local sources in the library package.
var SaveLiveTVConfig func(map[string]any) error
