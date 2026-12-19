// Server configuration: a port of MediaBrowser.Model/Configuration/
// ServerConfiguration.cs (+ BaseApplicationConfiguration) and the named
// configuration stores (encoding, network, branding, metadata,
// xbmcmetadata, livetv, subtitles, database) from
// Emby.Server.Implementations/AppBase/BaseConfigurationManager.cs.
//
// Cross-package API (stable):
//
//	jf.ServerConfig() *ServerConfiguration      current config (a copy; do not mutate)
//	jf.SaveServerConfig(cfg *ServerConfiguration) error
//	jf.NamedConfig(key string, dst any) error   decode a named config (defaults merged)
//	jf.NamedConfigJSON(key string) (json.RawMessage, error)
//	jf.SaveNamedConfig(key string, value any) error
//	jf.SystemID() string                        stable server id ("N" format)
//	jf.ServerName() string                      friendly name
//	jf.Version                                  "12.4.0"
//	jf.OnConfigChanged(fn func(key string))     "" = main configuration
package jf

import (
	"encoding/json"
	"strings"
	"sync"
)

// Version is the Jellyfin server version this port implements.
const Version = "12.4.0"

// ProductName is the server product name (SystemInfo.ProductName).
const ProductName = "Jellyfin Server"

// MetadataOptions ports MediaBrowser.Model/Configuration/MetadataOptions.cs.
type MetadataOptions struct {
	ItemType                 string   `json:"ItemType,omitempty"`
	DisabledMetadataSavers   []string `json:"DisabledMetadataSavers"`
	LocalMetadataReaderOrder []string `json:"LocalMetadataReaderOrder"`
	DisabledMetadataFetchers []string `json:"DisabledMetadataFetchers"`
	MetadataFetcherOrder     []string `json:"MetadataFetcherOrder"`
	DisabledImageFetchers    []string `json:"DisabledImageFetchers"`
	ImageFetcherOrder        []string `json:"ImageFetcherOrder"`
}

// NewMetadataOptions returns new MetadataOptions() with empty arrays.
func NewMetadataOptions(itemType string) MetadataOptions {
	return MetadataOptions{ItemType: itemType, DisabledMetadataSavers: []string{}, LocalMetadataReaderOrder: []string{},
		DisabledMetadataFetchers: []string{}, MetadataFetcherOrder: []string{}, DisabledImageFetchers: []string{}, ImageFetcherOrder: []string{}}
}

// NameValuePair ports MediaBrowser.Model/Dto/NameValuePair.cs.
// Both are non-nullable strings, written even when empty ("Inherit" has
// Value "").
type NameValuePair struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

// RepositoryInfo ports MediaBrowser.Model/Updates/RepositoryInfo.cs.
type RepositoryInfo struct {
	Name    *string `json:"Name,omitempty"`
	URL     *string `json:"Url,omitempty"`
	Enabled bool    `json:"Enabled"`
}

// PathSubstitution ports MediaBrowser.Model/Configuration/PathSubstitution.cs.
type PathSubstitution struct {
	From string `json:"From"`
	To   string `json:"To"`
}

// CastReceiverApplication ports MediaBrowser.Model/System/CastReceiverApplication.cs.
type CastReceiverApplication struct {
	ID   string `json:"Id"`
	Name string `json:"Name"`
}

// TrickplayOptions ports MediaBrowser.Model/Configuration/TrickplayOptions.cs.
type TrickplayOptions struct {
	EnableHwAcceleration         bool   `json:"EnableHwAcceleration"`
	EnableHwEncoding             bool   `json:"EnableHwEncoding"`
	EnableKeyFrameOnlyExtraction bool   `json:"EnableKeyFrameOnlyExtraction"`
	ScanBehavior                 string `json:"ScanBehavior"`
	ProcessPriority              string `json:"ProcessPriority"`
	Interval                     int    `json:"Interval"`
	WidthResolutions             []int  `json:"WidthResolutions"`
	TileWidth                    int    `json:"TileWidth"`
	TileHeight                   int    `json:"TileHeight"`
	Qscale                       int    `json:"Qscale"`
	JpegQuality                  int    `json:"JpegQuality"`
	ProcessThreads               int    `json:"ProcessThreads"`
}

// ServerConfiguration ports ServerConfiguration + BaseApplicationConfiguration.
type ServerConfiguration struct {
	LogFileRetentionDays                int                       `json:"LogFileRetentionDays"`
	IsStartupWizardCompleted            bool                      `json:"IsStartupWizardCompleted"`
	CachePath                           *string                   `json:"CachePath,omitempty"`
	PreviousVersion                     *string                   `json:"PreviousVersion,omitempty"`
	PreviousVersionStr                  *string                   `json:"PreviousVersionStr,omitempty"`
	EnableMetrics                       bool                      `json:"EnableMetrics"`
	EnableNormalizedItemByNameIds       bool                      `json:"EnableNormalizedItemByNameIds"`
	IsPortAuthorized                    bool                      `json:"IsPortAuthorized"`
	QuickConnectAvailable               bool                      `json:"QuickConnectAvailable"`
	EnableCaseSensitiveItemIds          bool                      `json:"EnableCaseSensitiveItemIds"`
	DisableLiveTvChannelUserDataName    bool                      `json:"DisableLiveTvChannelUserDataName"`
	MetadataPath                        string                    `json:"MetadataPath"`
	PreferredMetadataLanguage           string                    `json:"PreferredMetadataLanguage"`
	MetadataCountryCode                 string                    `json:"MetadataCountryCode"`
	SortReplaceCharacters               []string                  `json:"SortReplaceCharacters"`
	SortRemoveCharacters                []string                  `json:"SortRemoveCharacters"`
	SortRemoveWords                     []string                  `json:"SortRemoveWords"`
	MinResumePct                        int                       `json:"MinResumePct"`
	MaxResumePct                        int                       `json:"MaxResumePct"`
	MinResumeDurationSeconds            int                       `json:"MinResumeDurationSeconds"`
	MinAudiobookResume                  int                       `json:"MinAudiobookResume"`
	MaxAudiobookResume                  int                       `json:"MaxAudiobookResume"`
	InactiveSessionThreshold            int                       `json:"InactiveSessionThreshold"`
	LibraryMonitorDelay                 int                       `json:"LibraryMonitorDelay"`
	LibraryUpdateDuration               int                       `json:"LibraryUpdateDuration"`
	CacheSize                           int                       `json:"CacheSize"`
	ImageSavingConvention               string                    `json:"ImageSavingConvention"`
	MetadataOptions                     []MetadataOptions         `json:"MetadataOptions"`
	SkipDeserializationForBasicTypes    bool                      `json:"SkipDeserializationForBasicTypes"`
	ServerName                          string                    `json:"ServerName"`
	UICulture                           string                    `json:"UICulture"`
	SaveMetadataHidden                  bool                      `json:"SaveMetadataHidden"`
	ContentTypes                        []NameValuePair           `json:"ContentTypes"`
	RemoteClientBitrateLimit            int                       `json:"RemoteClientBitrateLimit"`
	EnableFolderView                    bool                      `json:"EnableFolderView"`
	EnableGroupingMoviesIntoCollections bool                      `json:"EnableGroupingMoviesIntoCollections"`
	EnableGroupingShowsIntoCollections  bool                      `json:"EnableGroupingShowsIntoCollections"`
	DisplaySpecialsWithinSeasons        bool                      `json:"DisplaySpecialsWithinSeasons"`
	CodecsUsed                          []string                  `json:"CodecsUsed"`
	PluginRepositories                  []RepositoryInfo          `json:"PluginRepositories"`
	EnableExternalContentInSuggestions  bool                      `json:"EnableExternalContentInSuggestions"`
	ImageExtractionTimeoutMs            int                       `json:"ImageExtractionTimeoutMs"`
	PathSubstitutions                   []PathSubstitution        `json:"PathSubstitutions"`
	EnableSlowResponseWarning           bool                      `json:"EnableSlowResponseWarning"`
	SlowResponseThresholdMs             int64                     `json:"SlowResponseThresholdMs"`
	CorsHosts                           []string                  `json:"CorsHosts"`
	ActivityLogRetentionDays            *int                      `json:"ActivityLogRetentionDays,omitempty"`
	LibraryScanFanoutConcurrency        int                       `json:"LibraryScanFanoutConcurrency"`
	LibraryMetadataRefreshConcurrency   int                       `json:"LibraryMetadataRefreshConcurrency"`
	AllowClientLogUpload                bool                      `json:"AllowClientLogUpload"`
	DummyChapterDuration                int                       `json:"DummyChapterDuration"`
	ChapterImageResolution              string                    `json:"ChapterImageResolution"`
	ParallelImageEncodingLimit          int                       `json:"ParallelImageEncodingLimit"`
	CastReceiverApplications            []CastReceiverApplication `json:"CastReceiverApplications"`
	TrickplayOptions                    TrickplayOptions          `json:"TrickplayOptions"`
	EnableLegacyAuthorization           bool                      `json:"EnableLegacyAuthorization"`
}

// DefaultServerConfig returns new ServerConfiguration().
func DefaultServerConfig() *ServerConfiguration {
	retention := 30
	mv := NewMetadataOptions("MusicVideo")
	mv.DisabledMetadataFetchers = []string{"The Open Movie Database"}
	mv.DisabledImageFetchers = []string{"The Open Movie Database"}
	album := NewMetadataOptions("MusicAlbum")
	album.DisabledMetadataFetchers = []string{"TheAudioDB"}
	artist := NewMetadataOptions("MusicArtist")
	artist.DisabledMetadataFetchers = []string{"TheAudioDB"}
	return &ServerConfiguration{
		LogFileRetentionDays:             3,
		EnableNormalizedItemByNameIds:    true,
		QuickConnectAvailable:            true,
		EnableCaseSensitiveItemIds:       true,
		DisableLiveTvChannelUserDataName: true,
		PreferredMetadataLanguage:        "en",
		MetadataCountryCode:              "US",
		SortReplaceCharacters:            []string{".", "+", "%"},
		SortRemoveCharacters:             []string{",", "&", "-", "{", "}", "'"},
		SortRemoveWords:                  []string{"the", "a", "an"},
		MinResumePct:                     5,
		MaxResumePct:                     90,
		MinResumeDurationSeconds:         300,
		MinAudiobookResume:               5,
		MaxAudiobookResume:               5,
		LibraryMonitorDelay:              60,
		LibraryUpdateDuration:            30,
		CacheSize:                        400,
		ImageSavingConvention:            "Legacy",
		MetadataOptions: []MetadataOptions{NewMetadataOptions("Book"), NewMetadataOptions("Movie"), mv,
			NewMetadataOptions("Series"), album, artist, NewMetadataOptions("BoxSet"), NewMetadataOptions("Season"), NewMetadataOptions("Episode")},
		SkipDeserializationForBasicTypes:   true,
		UICulture:                          "en-US",
		ContentTypes:                       []NameValuePair{},
		DisplaySpecialsWithinSeasons:       true,
		CodecsUsed:                         []string{},
		PluginRepositories:                 []RepositoryInfo{},
		EnableExternalContentInSuggestions: true,
		PathSubstitutions:                  []PathSubstitution{},
		EnableSlowResponseWarning:          true,
		SlowResponseThresholdMs:            500,
		CorsHosts:                          []string{"*"},
		ActivityLogRetentionDays:           &retention,
		AllowClientLogUpload:               true,
		ChapterImageResolution:             "MatchSource",
		CastReceiverApplications: []CastReceiverApplication{
			{ID: "F007D354", Name: "Stable"}, {ID: "6F511C87", Name: "Unstable"},
		},
		TrickplayOptions: TrickplayOptions{ScanBehavior: "NonBlocking", ProcessPriority: "BelowNormal", Interval: 10000,
			WidthResolutions: []int{320}, TileWidth: 10, TileHeight: 10, Qscale: 4, JpegQuality: 90, ProcessThreads: 1},
	}
}

// namedDefaults are the JSON forms of each named store's new T().
var namedDefaults = map[string]string{
	"encoding": `{"EncodingThreadCount":-1,"EnableFallbackFont":false,"EnableAudioVbr":false,"DownMixAudioBoost":2,` +
		`"DownMixStereoAlgorithm":"None","MaxMuxingQueueSize":2048,"EnableThrottling":false,"ThrottleDelaySeconds":180,` +
		`"EnableSegmentDeletion":false,"SegmentKeepSeconds":720,"HardwareAccelerationType":"none","VaapiDevice":"/dev/dri/renderD128",` +
		`"QsvDevice":"","EnableTonemapping":false,"EnableVppTonemapping":false,"EnableVideoToolboxTonemapping":false,` +
		`"TonemappingAlgorithm":"bt2390","TonemappingMode":"auto","TonemappingRange":"auto","TonemappingDesat":0,"TonemappingPeak":100,` +
		`"TonemappingParam":0,"VppTonemappingBrightness":16,"VppTonemappingContrast":1,"H264Crf":23,"H265Crf":28,` +
		`"DeinterlaceDoubleRate":false,"DeinterlaceMethod":"yadif","EnableDecodingColorDepth10Hevc":true,"EnableDecodingColorDepth10Vp9":true,` +
		`"EnableDecodingColorDepth10HevcRext":false,"EnableDecodingColorDepth12HevcRext":false,"EnableEnhancedNvdecDecoder":true,` +
		`"PreferSystemNativeHwDecoder":true,"EnableIntelLowPowerH264HwEncoder":false,"EnableIntelLowPowerHevcHwEncoder":false,` +
		`"EnableHardwareEncoding":true,"AllowHevcEncoding":false,"AllowAv1Encoding":false,"EnableSubtitleExtraction":true,` +
		`"HardwareDecodingCodecs":["h264","vc1"],"AllowOnDemandMetadataBasedKeyframeExtractionForExtensions":["mkv"]}`,
	"network": `{"BaseUrl":"","EnableHttps":false,"RequireHttps":false,"CertificatePath":"","CertificatePassword":"",` +
		`"InternalHttpPort":8096,"InternalHttpsPort":8920,"PublicHttpPort":8096,"PublicHttpsPort":8920,"AutoDiscovery":true,` +
		`"EnableUPnP":false,"EnableIPv4":true,"EnableIPv6":false,"EnableRemoteAccess":true,"LocalNetworkSubnets":[],` +
		`"LocalNetworkAddresses":[],"KnownProxies":[],"IgnoreVirtualInterfaces":true,"VirtualInterfaceNames":["veth"],` +
		`"EnablePublishedServerUriByRequest":false,"PublishedServerUriBySubnet":[],"RemoteIPFilter":[],"IsRemoteIPFilterBlacklist":false}`,
	"branding":     `{"SplashscreenEnabled":false}`,
	"metadata":     `{"UseFileCreationTimeForDateAdded":true}`,
	"xbmcmetadata": `{"ReleaseDateFormat":"yyyy-MM-dd","SaveImagePathsInNfo":true,"EnablePathSubstitution":true,"EnableExtraThumbsDuplication":false}`,
	"livetv": `{"EnableRecordingSubfolders":false,"EnableOriginalAudioWithEncodedRecordings":false,"TunerHosts":[],"ListingProviders":[],` +
		`"PrePaddingSeconds":0,"PostPaddingSeconds":0,"MediaLocationsCreated":[],"RecordingPostProcessorArguments":"\"{path}\"",` +
		`"SaveRecordingNFO":true,"SaveRecordingImages":true}`,
	"subtitles": `{"SkipIfEmbeddedSubtitlesPresent":false,"SkipIfAudioTrackMatches":true,"DownloadLanguages":[],"DownloadMovieSubtitles":false,` +
		`"DownloadEpisodeSubtitles":false,"IsOpenSubtitleVipAccount":false,"RequirePerfectMatch":true}`,
	"database": `{"DatabaseType":"Jellyfin-SQLite","LockingBehavior":"NoLock"}`,
}

// NamedConfigKeys lists the known named configuration stores.
func NamedConfigKeys() []string {
	keys := make([]string, 0, len(namedDefaults))
	for k := range namedDefaults {
		keys = append(keys, k)
	}
	return keys
}

func init() {
	AddMigration("0001_core_config", `CREATE TABLE IF NOT EXISTS _Config (Key TEXT PRIMARY KEY, Value TEXT NOT NULL)`)
	// Jellyfin.Server/Migrations/Routines/20260531160000_DisableLegacyAuthorization.cs
	AddMigration("1200_disable_legacy_authorization", `UPDATE _Config SET Value = json_set(Value, '$.EnableLegacyAuthorization', json('false')) WHERE Key = 'system' AND json_valid(Value)`)
}

var (
	cfgMu      sync.Mutex
	cfgCache   *ServerConfiguration
	namedCache = map[string]json.RawMessage{}
	systemID   string
	cfgHooks   []func(string)
)

// OnConfigChanged registers a callback for configuration saves.
func OnConfigChanged(fn func(key string)) { cfgHooks = append(cfgHooks, fn) }

func readConfigRow(key string) (string, bool, error) {
	var row struct {
		Value string `json:"Value"`
	}
	ok, err := QueryOne(&row, `SELECT Value FROM _Config WHERE Key = ?`, key)
	return row.Value, ok, err
}

func writeConfigRow(key, value string) error {
	_, err := Exec(`INSERT INTO _Config(Key, Value) VALUES(?, ?) ON CONFLICT(Key) DO UPDATE SET Value = excluded.Value`, key, value)
	return err
}

// invalidateConfig drops cached configuration (isolated workers call it
// before each batch so they see the foreground's saves).
func invalidateConfig() {
	cfgMu.Lock()
	cfgCache = nil
	namedCache = map[string]json.RawMessage{}
	cfgMu.Unlock()
}

// ServerConfig returns the main configuration (defaults when unset or on
// a database error).
func ServerConfig() *ServerConfiguration {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if cfgCache == nil {
		cfg := DefaultServerConfig()
		if raw, ok, err := readConfigRow("system"); err == nil && ok {
			_ = json.Unmarshal([]byte(raw), cfg)
		} else if err != nil {
			return cfg
		}
		cfgCache = cfg
	}
	c := *cfgCache
	return &c
}

// SaveServerConfig replaces the main configuration
// (ConfigurationManager.ReplaceConfiguration).
func SaveServerConfig(cfg *ServerConfiguration) error {
	wasCompleted := ServerConfig().IsStartupWizardCompleted
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := writeConfigRow("system", string(data)); err != nil {
		return err
	}
	cfgMu.Lock()
	c := *cfg
	cfgCache = &c
	cfgMu.Unlock()
	for _, fn := range cfgHooks {
		fn("")
	}
	if cfg.IsStartupWizardCompleted != wasCompleted {
		// LibraryManager.ConfigurationUpdated queues RefreshMediaLibraryTask
		// when the wizard state changes (the wizard adds libraries with
		// refreshLibrary=false).
		for _, fn := range wizardHooks {
			fn()
		}
	}
	return nil
}

var wizardHooks []func()

// OnStartupWizardChanged registers fn to run after a configuration save
// that changes IsStartupWizardCompleted.
func OnStartupWizardChanged(fn func()) { wizardHooks = append(wizardHooks, fn) }

// NamedConfigJSON returns a named configuration as JSON: the stored value
// merged over the store's defaults. Unknown keys are NotFound.
func NamedConfigJSON(key string) (json.RawMessage, error) {
	key = strings.ToLower(key)
	def, known := namedDefaults[key]
	cfgMu.Lock()
	cached, ok := namedCache[key]
	cfgMu.Unlock()
	if ok {
		return cached, nil
	}
	raw, found, err := readConfigRow("named:" + key)
	if err != nil {
		return nil, err
	}
	if !known && !found {
		return nil, NotFound("Configuration with key " + key + " not found.")
	}
	merged := map[string]any{}
	if known {
		_ = json.Unmarshal([]byte(def), &merged)
	}
	if found {
		var stored map[string]any
		if json.Unmarshal([]byte(raw), &stored) == nil {
			for k, v := range stored {
				merged[k] = v
			}
		}
	}
	out, err := json.Marshal(merged)
	if err != nil {
		return nil, err
	}
	cfgMu.Lock()
	namedCache[key] = out
	cfgMu.Unlock()
	return out, nil
}

// NamedConfig decodes a named configuration into dst.
func NamedConfig(key string, dst any) error {
	raw, err := NamedConfigJSON(key)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

// SaveNamedConfig stores a named configuration (any JSON-encodable value).
func SaveNamedConfig(key string, value any) error {
	key = strings.ToLower(key)
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := writeConfigRow("named:"+key, string(data)); err != nil {
		return err
	}
	cfgMu.Lock()
	delete(namedCache, key)
	cfgMu.Unlock()
	if key == "network" {
		loadBaseURL()
	}
	for _, fn := range cfgHooks {
		fn(key)
	}
	return nil
}

// SystemID returns the persistent server id.
func SystemID() string {
	cfgMu.Lock()
	id := systemID
	cfgMu.Unlock()
	if id != "" {
		return id
	}
	raw, ok, err := readConfigRow("systemId")
	if err == nil && ok && raw != "" {
		id = raw
	} else {
		id = NewID()
		if err == nil {
			_ = writeConfigRow("systemId", id)
		}
	}
	cfgMu.Lock()
	systemID = id
	cfgMu.Unlock()
	return id
}

// ServerName is IServerApplicationHost.FriendlyName.
func ServerName() string {
	if n := ServerConfig().ServerName; strings.TrimSpace(n) != "" {
		return n
	}
	return "Jellyfin"
}

func loadBaseURL() {
	var net struct {
		BaseURL string `json:"BaseUrl"`
	}
	if NamedConfig("network", &net) == nil {
		BaseURL = NormalizeBaseURL(net.BaseURL)
	}
}

// NormalizeBaseURL applies NetworkConfiguration.BaseUrl's setter rules.
func NormalizeBaseURL(v string) string {
	if strings.TrimSpace(v) == "" {
		return ""
	}
	if v[0] != '/' {
		v = "/" + v
	}
	return strings.TrimSuffix(v, "/")
}

func init() {
	OnStartup(func() error {
		invalidateConfig()
		SystemID()
		loadBaseURL()
		return nil
	})
}
