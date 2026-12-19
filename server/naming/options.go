// Port of Emby.Naming/Common/NamingOptions.cs, EpisodeExpression.cs,
// MediaType.cs and the rule types in Emby.Naming/Video (ExtraRule,
// ExtraRuleType, FileStackRule, Format3DRule, StubTypeRule) plus
// MediaBrowser.Model/Entities/ExtraType.cs.
//
// The regular expressions are the upstream .NET patterns verbatim; they run on
// naming/netregex, which implements .NET lookaround/atomic-group semantics.
package naming

import (
	"strings"
	"sync"

	"github.com/amitbet/jellyfin-server/server/naming/netregex"
)

// MediaType is Emby.Naming.Common.MediaType.
type MediaType int

const (
	MediaTypeAudio MediaType = 0
	MediaTypePhoto MediaType = 1
	MediaTypeVideo MediaType = 2
)

// ExtraType is MediaBrowser.Model.Entities.ExtraType.
type ExtraType int

const (
	ExtraUnknown         ExtraType = 0
	ExtraClip            ExtraType = 1
	ExtraTrailer         ExtraType = 2
	ExtraBehindTheScenes ExtraType = 3
	ExtraDeletedScene    ExtraType = 4
	ExtraInterview       ExtraType = 5
	ExtraScene           ExtraType = 6
	ExtraSample          ExtraType = 7
	ExtraThemeSong       ExtraType = 8
	ExtraThemeVideo      ExtraType = 9
	ExtraFeaturette      ExtraType = 10
	ExtraShort           ExtraType = 11
)

var extraTypeNames = [...]string{"Unknown", "Clip", "Trailer", "BehindTheScenes", "DeletedScene", "Interview", "Scene", "Sample", "ThemeSong", "ThemeVideo", "Featurette", "Short"}

// String returns the C# enum name (JSON value).
func (e ExtraType) String() string {
	if int(e) >= 0 && int(e) < len(extraTypeNames) {
		return extraTypeNames[e]
	}
	return "Unknown"
}

// ParseExtraType parses the enum name (case-insensitive).
func ParseExtraType(s string) (ExtraType, bool) {
	for i, n := range extraTypeNames {
		if strings.EqualFold(n, s) {
			return ExtraType(i), true
		}
	}
	return 0, false
}

// ExtraRuleType is Emby.Naming.Video.ExtraRuleType.
type ExtraRuleType int

const (
	RuleSuffix        ExtraRuleType = 0
	RuleFilename      ExtraRuleType = 1
	RuleRegex         ExtraRuleType = 2
	RuleDirectoryName ExtraRuleType = 3
)

// ExtraRule is Emby.Naming.Video.ExtraRule.
type ExtraRule struct {
	ExtraType ExtraType
	RuleType  ExtraRuleType
	Token     string
	MediaType MediaType
}

// StubTypeRule is Emby.Naming.Video.StubTypeRule.
type StubTypeRule struct {
	Token    string
	StubType string
}

// Format3DRule is Emby.Naming.Video.Format3DRule.
type Format3DRule struct {
	Token          string
	PrecedingToken string
}

// FileStackRule is Emby.Naming.Video.FileStackRule.
type FileStackRule struct {
	re          *netregex.Regex
	IsNumerical bool
}

// NewFileStackRule compiles a stacking rule (IgnoreCase).
func NewFileStackRule(token string, isNumerical bool) *FileStackRule {
	return &FileStackRule{re: netregex.MustCompile(token, netregex.IgnoreCase), IsNumerical: isNumerical}
}

// Match returns (stackName, partType, partNumber, ok).
func (r *FileStackRule) Match(input string) (string, string, string, bool) {
	m := r.re.Match(input)
	if !m.Success {
		return "", "", "", false
	}
	partType := "unknown"
	if g := m.Named("parttype"); g.Success {
		partType = g.Value
	}
	return m.Named("filename").Value, partType, m.Named("number").Value, true
}

// EpisodeExpression is Emby.Naming.Common.EpisodeExpression.
type EpisodeExpression struct {
	Expression                     string
	IsByDate                       bool
	IsOptimistic                   bool
	IsNamed                        bool
	SupportsAbsoluteEpisodeNumbers bool
	DateTimeFormats                []string
	once                           sync.Once
	re                             *netregex.Regex
}

// Regex compiles lazily with IgnoreCase.
func (e *EpisodeExpression) Regex() *netregex.Regex {
	e.once.Do(func() { e.re = netregex.MustCompile(e.Expression, netregex.IgnoreCase) })
	return e.re
}

func newEpisodeExpression(expr string, byDate bool) *EpisodeExpression {
	return &EpisodeExpression{Expression: expr, IsByDate: byDate, SupportsAbsoluteEpisodeNumbers: true}
}

// NamingOptions is Emby.Naming.Common.NamingOptions.
type NamingOptions struct {
	VideoFileExtensions        []string
	VideoFlagDelimiters        []rune
	StubFileExtensions         []string
	StubTypes                  []StubTypeRule
	VideoFileStackingRules     []*FileStackRule
	CleanDateTimes             []string
	CleanStrings               []string
	SubtitleFileExtensions     []string
	LyricFileExtensions        []string
	AlbumStackingPrefixes      []string
	ArtistSubfolders           []string
	AudioFileExtensions        []string
	MediaFlagDelimiters        []rune
	MediaForcedFlags           []string
	MediaDefaultFlags          []string
	MediaHearingImpairedFlags  []string
	EpisodeExpressions         []*EpisodeExpression
	VideoExtraRules            []ExtraRule
	AllExtrasTypesFolderNames  map[string]ExtraType // keys lower-cased
	Format3DRules              []Format3DRule
	AudioBookPartsExpressions  []string
	AudioBookNamesExpressions  []string
	MultipleEpisodeExpressions []*EpisodeExpression

	CleanDateTimeRegexes  []*netregex.Regex
	CleanStringRegexes    []*netregex.Regex
	audioBookPartsRegexes []*netregex.Regex
	audioBookNamesRegexes []*netregex.Regex
}

var (
	defaultOptions     *NamingOptions
	defaultOptionsOnce sync.Once
)

// DefaultOptions returns a shared NamingOptions (do not mutate).
func DefaultOptions() *NamingOptions {
	defaultOptionsOnce.Do(func() { defaultOptions = NewNamingOptions() })
	return defaultOptions
}

// NewNamingOptions builds the default options, like `new NamingOptions()`.
func NewNamingOptions() *NamingOptions {
	o := &NamingOptions{}
	o.VideoFileExtensions = []string{".001", ".3g2", ".3gp", ".amv", ".asf", ".asx", ".avi", ".bin", ".bivx", ".divx", ".dv", ".dvr-ms", ".f4v", ".fli", ".flv", ".ifo", ".img", ".iso", ".m2t", ".m2ts", ".m2v", ".m4v", ".mkv", ".mk3d", ".mov", ".mp4", ".mpe", ".mpeg", ".mpg", ".mts", ".mxf", ".nrg", ".nsv", ".nuv", ".ogg", ".ogm", ".ogv", ".pva", ".qt", ".rec", ".rm", ".rmvb", ".strm", ".svq3", ".tp", ".ts", ".ty", ".viv", ".vob", ".vp3", ".webm", ".wmv", ".wtv", ".xvid"}
	o.VideoFlagDelimiters = []rune{'(', ')', '-', '.', '_', '[', ']'}
	o.StubFileExtensions = []string{".disc"}
	o.StubTypes = []StubTypeRule{
		{"dvd", "dvd"}, {"hddvd", "hddvd"}, {"bluray", "bluray"}, {"brrip", "bluray"}, {"bd25", "bluray"},
		{"bd50", "bluray"}, {"vhs", "vhs"}, {"HDTV", "tv"}, {"PDTV", "tv"}, {"DSR", "tv"},
	}
	o.VideoFileStackingRules = []*FileStackRule{
		NewFileStackRule(`^(?<filename>.*?)(?:(?<=[\]\)\}])|[ _.-]+)[\(\[]?(?<parttype>cd|dvd|part|pt|dis[ck])[ _.-]*(?<number>[0-9]+)[\)\]]?(?:\.[^.]+)?$`, true),
		NewFileStackRule(`^(?<filename>.*?)(?:(?<=[\]\)\}])|[ _.-]+)[\(\[]?(?<parttype>cd|dvd|part|pt|dis[ck])[ _.-]*(?<number>[a-d])[\)\]]?(?:\.[^.]+)?$`, false),
	}
	o.CleanDateTimes = []string{
		`(.+[^_\,\.\(\)\[\]\-])[_\.\(\)\[\]\-](19[0-9]{2}|20[0-9]{2})(?![0-9]+|\W[0-9]{2}\W[0-9]{2})([ _\,\.\(\)\[\]\-][^0-9]|).*(19[0-9]{2}|20[0-9]{2})*`,
		`(.+[^_\,\.\(\)\[\]\-])[ _\.\(\)\[\]\-]+(19[0-9]{2}|20[0-9]{2})(?![0-9]+|\W[0-9]{2}\W[0-9]{2})([ _\,\.\(\)\[\]\-][^0-9]|).*(19[0-9]{2}|20[0-9]{2})*`,
	}
	o.CleanStrings = []string{
		`^\s*(?<cleaned>.+?)[ _\,\.\(\)\[\]\-](3d|sbs|tab|hsbs|htab|mvc|HDR|HDC|UHD|UltraHD|4k|ac3|dts|custom|dc|divx|divx5|dsr|dsrip|dutch|dvd|dvdrip|dvdscr|dvdscreener|screener|dvdivx|cam|fragment|fs|hdtv|hdrip|hdtvrip|internal|limited|multi|subs|ntsc|ogg|ogm|pal|pdtv|proper|repack|rerip|retail|cd[1-9]|r5|bd5|bd|se|svcd|swedish|german|read.nfo|nfofix|unrated|ws|telesync|ts|telecine|tc|brrip|bdrip|480p|480i|576p|576i|720p|720i|1080p|1080i|2160p|hrhd|hrhdtv|hddvd|bluray|blu-ray|x264|x265|h264|h265|xvid|xvidvd|xxx|www.www|AAC|DTS|\[.*\])([ _\,\.\(\)\[\]\-]|$)`,
		`^(?<cleaned>.+?)(\[.*\])`,
		`^\s*(?<cleaned>.+?)\WE[0-9]+(-|~)E?[0-9]+(\W|$)`,
		`^\s*\[[^\]]+\](?!\.\w+$)\s*(?<cleaned>.+)`,
		`^\s*(?<cleaned>.+?)\s+-\s+[0-9]+\s*$`,
		`^\s*(?<cleaned>.+?)(([-._ ](trailer|sample))|-(scene|clip|behindthescenes|deleted|deletedscene|featurette|short|interview|other|extra))$`,
	}
	o.SubtitleFileExtensions = []string{".ass", ".mks", ".sami", ".smi", ".srt", ".ssa", ".sub", ".sup", ".vtt"}
	o.LyricFileExtensions = []string{".lrc", ".elrc", ".txt"}
	o.AlbumStackingPrefixes = []string{"cd", "digital media", "disc", "disk", "vol", "volume", "part", "act"}
	o.ArtistSubfolders = []string{"albums", "broadcasts", "bootlegs", "compilations", "dj-mixes", "eps", "live", "mixtapes", "others", "remixes", "singles", "soundtracks", "spokenwords", "streets"}
	o.AudioFileExtensions = []string{".669", ".3gp", ".aa", ".aac", ".aax", ".ac3", ".act", ".adp", ".adplug", ".adx", ".afc", ".amf", ".aif", ".aiff", ".alac", ".amr", ".ape", ".ast", ".au", ".awb", ".cda", ".cue", ".dmf", ".dsf", ".dsm", ".dsp", ".dts", ".dvf", ".eac3", ".ec3", ".far", ".flac", ".gdm", ".gsm", ".gym", ".hps", ".imf", ".it", ".m15", ".m4a", ".m4b", ".mac", ".med", ".mka", ".mmf", ".mod", ".mogg", ".mp2", ".mp3", ".mpa", ".mpc", ".mpp", ".mp+", ".msv", ".nmf", ".nsf", ".nsv", ".oga", ".ogg", ".okt", ".opus", ".pls", ".ra", ".rf64", ".rm", ".s3m", ".sfx", ".shn", ".sid", ".stm", ".strm", ".ult", ".uni", ".vox", ".wav", ".wma", ".wv", ".xm", ".xsp", ".ymf"}
	o.MediaFlagDelimiters = []rune{'.'}
	o.MediaForcedFlags = []string{"foreign", "forced"}
	o.MediaDefaultFlags = []string{"default"}
	o.MediaHearingImpairedFlags = []string{"cc", "hi", "sdh"}

	named := func(e *EpisodeExpression) *EpisodeExpression { e.IsNamed = true; return e }
	ee := newEpisodeExpression
	o.EpisodeExpressions = []*EpisodeExpression{
		// *** Begin Kodi Standard Naming
		// foo.s01.e01, foo.s01_e01, S01E02 foo, S01 - E02
		named(ee(`.*(\\|\/)(?<seriesname>((?![Ss]([0-9]+)[][ ._-]*[Ee]([0-9]+))[^\\\/])*)?[Ss](?<seasonnumber>[0-9]+)[][ ._-]*[Ee](?<epnumber>[0-9]+)([^\\/]*)$`, false)),
		// foo.ep01, foo.EP_01
		ee(`[\._ -]()[Ee][Pp]_?([0-9]+)([^\\/]*)$`, false),
		// foo.E01., foo.e01.
		ee(`[^\\/]*?()\.?[Ee]([0-9]+)\.([^\\/]*)$`, false),
		func() *EpisodeExpression {
			e := ee(`(?<year>[0-9]{4})[._ -](?<month>[0-9]{2})[._ -](?<day>[0-9]{2})`, true)
			e.DateTimeFormats = []string{"yyyy.MM.dd", "yyyy-MM-dd", "yyyy_MM_dd", "yyyy MM dd"}
			return e
		}(),
		func() *EpisodeExpression {
			e := ee(`(?<day>[0-9]{2})[._ -](?<month>[0-9]{2})[._ -](?<year>[0-9]{4})`, true)
			e.DateTimeFormats = []string{"dd.MM.yyyy", "dd-MM-yyyy", "dd_MM_yyyy", "dd MM yyyy"}
			return e
		}(),
		// "Series Season X Episode X - Title.avi", "Series S03 E09.avi", "s3 e9 - Title.avi"
		named(ee(`.*[\\\/]((?<seriesname>[^\\/]+?)\s)?[Ss](?:eason)?\s*(?<seasonnumber>[0-9]+)\s+[Ee](?:pisode)?\s*(?<epnumber>[0-9]+).*$`, false)),
		// "Foo Bar 889"
		named(ee(`.*[\\\/](?![Ee]pisode)(?<seriesname>[\w\s]+?)\s(?<epnumber>[0-9]{1,4})(-(?<endingepnumber>[0-9]{2,4}))*[^\\\/x]*$`, false)),
		ee(`[\\\/\._ \[\(-]([0-9]+)x([0-9]+(?:(?:[a-i]|\.[1-9])(?![0-9]))?)([^\\\/]*)$`, false),
		// [bar] Foo - 1 [baz]
		named(ee(`.*[\\\/]?.*?(\[.*?\])+.*?(?<seriesname>[-\w\s]+?)[\s_]*-[\s_]*(?<epnumber>[0-9]+).*$`, false)),
		// /server/anything_102.mp4 etc.
		func() *EpisodeExpression {
			e := ee(`[\\/._ -](?<seriesname>(?![0-9]+[0-9][0-9])([^\\\/_])*)[\\\/._ -](?<seasonnumber>[0-9]+)(?<epnumber>[0-9][0-9](?:(?:[a-i]|\.[1-9])(?![0-9]))?)([._ -][^\\\/]*)$`, false)
			e.IsOptimistic = true
			e.IsNamed = true
			e.SupportsAbsoluteEpisodeNumbers = false
			return e
		}(),
		ee(`[\/._ -]p(?:ar)?t[_. -]()([ivx]+|[0-9]+)([._ -][^\/]*)$`, false),
		// *** End Kodi Standard Naming
		// "Episode 16", "Episode 16 - Title"
		named(ee(`[Ee]pisode (?<epnumber>[0-9]+)(-(?<endingepnumber>[0-9]+))?[^\\\/]*$`, false)),
		named(ee(`.*(\\|\/)[sS]?(?<seasonnumber>[0-9]+)[xX](?<epnumber>[0-9]+)[^\\\/]*$`, false)),
		named(ee(`.*(\\|\/)[sS](?<seasonnumber>[0-9]+)[x,X]?[eE](?<epnumber>[0-9]+)[^\\\/]*$`, false)),
		named(ee(`.*(\\|\/)(?<seriesname>((?![sS]?[0-9]{1,4}[xX][0-9]{1,3})[^\\\/])*)?([sS]?(?<seasonnumber>[0-9]{1,4})[xX](?<epnumber>[0-9]+))[^\\\/]*$`, false)),
		named(ee(`.*(\\|\/)(?<seriesname>[^\\\/]*)[sS](?<seasonnumber>[0-9]{1,4})[xX\.]?[eE](?<epnumber>[0-9]+)[^\\\/]*$`, false)),
		// "01.avi"
		optimistic(named(ee(`.*[\\\/](?<epnumber>[0-9]+)(-(?<endingepnumber>[0-9]+))*\.\w+$`, false))),
		// "1-12 episode title"
		ee(`([0-9]+)-([0-9]+)`, false),
		// "01 - blah.avi", "01-blah.avi"
		optimistic(named(ee(`.*(\\|\/)(?<epnumber>[0-9]{1,3})(-(?<endingepnumber>[0-9]{2,3}))*\s?-\s?[^\\\/]*$`, false))),
		// "01.blah.avi"
		optimistic(named(ee(`.*(\\|\/)(?<epnumber>[0-9]{1,3})(-(?<endingepnumber>[0-9]{2,3}))*\.[^\\\/]+$`, false))),
		// "blah - 01.avi", ...
		optimistic(named(ee(`.*[\\\/][^\\\/]* - (?<epnumber>[0-9]{1,3})(-(?<endingepnumber>[0-9]{2,3}))*[^\\\/]*$`, false))),
		// "01 episode title.avi"
		optimistic(named(ee(`[Ss]eason[\._ ](?<seasonnumber>[0-9]+)[\\\/](?<epnumber>[0-9]{1,3})([^\\\/]*)$`, false))),
		// "the show/season 1", "the show/s01"
		named(ee(`(.*(\\|\/))*(?<seriesname>.+)\/[Ss](eason)?[\. _\-]*(?<seasonnumber>[0-9]+)`, false)),
		// "the show S01", "the show season 1"
		named(ee(`(.*(\\|\/))*(?<seriesname>.+)[\. _\-]+[sS](eason)?[\. _\-]*(?<seasonnumber>[0-9]+)`, false)),
		// Anime: "[Group][Series Name][21][1080p][FLAC][HASH]", "[Group] Series Name [04][BDRIP]"
		named(ee(`(?:\[(?:[^\]]+)\]\s*)?(?<seriesname>\[[^\]]+\]|[^[\]]+)\s*\[(?<epnumber>[0-9]+)\]`, false)),
	}

	v, a := MediaTypeVideo, MediaTypeAudio
	o.VideoExtraRules = []ExtraRule{
		{ExtraTrailer, RuleDirectoryName, "trailers", v},
		{ExtraThemeVideo, RuleDirectoryName, "backdrops", v},
		{ExtraThemeSong, RuleDirectoryName, "theme-music", a},
		{ExtraBehindTheScenes, RuleDirectoryName, "behind the scenes", v},
		{ExtraDeletedScene, RuleDirectoryName, "deleted scenes", v},
		{ExtraInterview, RuleDirectoryName, "interviews", v},
		{ExtraScene, RuleDirectoryName, "scenes", v},
		{ExtraSample, RuleDirectoryName, "samples", v},
		{ExtraShort, RuleDirectoryName, "shorts", v},
		{ExtraFeaturette, RuleDirectoryName, "featurettes", v},
		{ExtraUnknown, RuleDirectoryName, "extras", v},
		{ExtraUnknown, RuleDirectoryName, "extra", v},
		{ExtraUnknown, RuleDirectoryName, "other", v},
		{ExtraClip, RuleDirectoryName, "clips", v},
		{ExtraTrailer, RuleFilename, "trailer", v},
		{ExtraSample, RuleFilename, "sample", v},
		{ExtraThemeSong, RuleFilename, "theme", a},
		{ExtraTrailer, RuleSuffix, "-trailer", v},
		{ExtraTrailer, RuleSuffix, ".trailer", v},
		{ExtraTrailer, RuleSuffix, "_trailer", v},
		{ExtraTrailer, RuleSuffix, "- trailer", v},
		{ExtraSample, RuleSuffix, "-sample", v},
		{ExtraSample, RuleSuffix, ".sample", v},
		{ExtraSample, RuleSuffix, "_sample", v},
		{ExtraSample, RuleSuffix, "- sample", v},
		{ExtraScene, RuleSuffix, "-scene", v},
		{ExtraClip, RuleSuffix, "-clip", v},
		{ExtraInterview, RuleSuffix, "-interview", v},
		{ExtraBehindTheScenes, RuleSuffix, "-behindthescenes", v},
		{ExtraDeletedScene, RuleSuffix, "-deleted", v},
		{ExtraDeletedScene, RuleSuffix, "-deletedscene", v},
		{ExtraFeaturette, RuleSuffix, "-featurette", v},
		{ExtraShort, RuleSuffix, "-short", v},
		{ExtraUnknown, RuleSuffix, "-extra", v},
		{ExtraUnknown, RuleSuffix, "-other", v},
	}
	o.AllExtrasTypesFolderNames = map[string]ExtraType{}
	for _, r := range o.VideoExtraRules {
		if r.RuleType == RuleDirectoryName {
			o.AllExtrasTypesFolderNames[strings.ToLower(r.Token)] = r.ExtraType
		}
	}
	o.Format3DRules = []Format3DRule{
		{"hsbs", "3d"}, {"sbs", "3d"}, {"htab", "3d"}, {"tab", "3d"},
		{"fsbs", ""}, {"hsbs", ""}, {"sbs", ""}, {"ftab", ""}, {"htab", ""}, {"tab", ""}, {"sbs3d", ""}, {"mvc", ""},
	}
	o.AudioBookPartsExpressions = []string{
		`ch(?:apter)?[\s_-]?(?<chapter>[0-9]+)`,
		`p(?:ar)?t[\s_-]?(?<part>[0-9]+)`,
		`^(?<chapter>[0-9]+)`,
		`(?<!ch(?:apter) )(?<part>[0-9]+)$`,
		`(?<chapter>[0-9]+)_(?<part>[0-9]+)`,
		`dis(?:c|k)[\s_-]?(?<chapter>[0-9]+)`,
	}
	o.AudioBookNamesExpressions = []string{
		`^(?<name>.+?)\s*\(\s*(?<year>[0-9]{4})\s*\)\s*$`,
		`^\s*(?<name>[^ ].*?)\s*$`,
	}
	for _, e := range []string{
		`.*(\\|\/)[sS]?(?<seasonnumber>[0-9]{1,4})[xX](?<epnumber>[0-9]{1,3})((-| - )[0-9]{1,4}[eExX](?<endingepnumber>[0-9]{1,3}))+[^\\\/]*$`,
		`.*(\\|\/)[sS]?(?<seasonnumber>[0-9]{1,4})[xX](?<epnumber>[0-9]{1,3})((-| - )[0-9]{1,4}[xX][eE](?<endingepnumber>[0-9]{1,3}))+[^\\\/]*$`,
		`.*(\\|\/)[sS]?(?<seasonnumber>[0-9]{1,4})[xX](?<epnumber>[0-9]{1,3})((-| - )?[xXeE](?<endingepnumber>[0-9]{1,3}))+[^\\\/]*$`,
		`.*(\\|\/)[sS]?(?<seasonnumber>[0-9]{1,4})[xX](?<epnumber>[0-9]{1,3})(-[xE]?[eE]?(?<endingepnumber>[0-9]{1,3}))+[^\\\/]*$`,
		`.*(\\|\/)(?<seriesname>((?![sS]?[0-9]{1,4}[xX][0-9]{1,3})[^\\\/])*)?([sS]?(?<seasonnumber>[0-9]{1,4})[xX](?<epnumber>[0-9]{1,3}))((-| - )[0-9]{1,4}[xXeE](?<endingepnumber>[0-9]{1,3}))+[^\\\/]*$`,
		`.*(\\|\/)(?<seriesname>((?![sS]?[0-9]{1,4}[xX][0-9]{1,3})[^\\\/])*)?([sS]?(?<seasonnumber>[0-9]{1,4})[xX](?<epnumber>[0-9]{1,3}))((-| - )[0-9]{1,4}[xX][eE](?<endingepnumber>[0-9]{1,3}))+[^\\\/]*$`,
		`.*(\\|\/)(?<seriesname>((?![sS]?[0-9]{1,4}[xX][0-9]{1,3})[^\\\/])*)?([sS]?(?<seasonnumber>[0-9]{1,4})[xX](?<epnumber>[0-9]{1,3}))((-| - )?[xXeE](?<endingepnumber>[0-9]{1,3}))+[^\\\/]*$`,
		`.*(\\|\/)(?<seriesname>((?![sS]?[0-9]{1,4}[xX][0-9]{1,3})[^\\\/])*)?([sS]?(?<seasonnumber>[0-9]{1,4})[xX](?<epnumber>[0-9]{1,3}))(-[xX]?[eE]?(?<endingepnumber>[0-9]{1,3}))+[^\\\/]*$`,
		`.*(\\|\/)(?<seriesname>[^\\\/]*)[sS](?<seasonnumber>[0-9]{1,4})[xX\.]?[eE](?<epnumber>[0-9]{1,3})((-| - )?[xXeE](?<endingepnumber>[0-9]{1,3}))+[^\\\/]*$`,
		`.*(\\|\/)(?<seriesname>[^\\\/]*)[sS](?<seasonnumber>[0-9]{1,4})[xX\.]?[eE](?<epnumber>[0-9]{1,3})(-[xX]?[eE]?(?<endingepnumber>[0-9]{1,3}))+[^\\\/]*$`,
	} {
		o.MultipleEpisodeExpressions = append(o.MultipleEpisodeExpressions, named(ee(e, false)))
	}
	o.Compile()
	return o
}

func optimistic(e *EpisodeExpression) *EpisodeExpression { e.IsOptimistic = true; return e }

// Compile compiles the raw clean-string/datetime expressions (IgnoreCase).
func (o *NamingOptions) Compile() {
	compile := func(list []string) []*netregex.Regex {
		out := make([]*netregex.Regex, len(list))
		for i, s := range list {
			out[i] = netregex.MustCompile(s, netregex.IgnoreCase)
		}
		return out
	}
	o.CleanDateTimeRegexes = compile(o.CleanDateTimes)
	o.CleanStringRegexes = compile(o.CleanStrings)
	o.audioBookPartsRegexes = compile(o.AudioBookPartsExpressions)
	o.audioBookNamesRegexes = compile(o.AudioBookNamesExpressions)
}
