// Port of Emby.Naming/ExternalFiles (ExternalPathParser.cs,
// ExternalPathParserResult.cs) and the culture lookup it needs from
// Emby.Server.Implementations/Localization/LocalizationManager.cs
// (LoadCultures / FindLanguageInfo over the embedded iso6392.txt).
package naming

import (
	_ "embed"
	"strings"
	"sync"
)

// CultureDto is MediaBrowser.Model.Globalization.CultureDto.
type CultureDto struct {
	Name                        string
	DisplayName                 string
	TwoLetterISOLanguageName    string
	ThreeLetterISOLanguageNames []string
}

// ThreeLetterISOLanguageName is the first three-letter name.
func (c *CultureDto) ThreeLetterISOLanguageName() string {
	if len(c.ThreeLetterISOLanguageNames) > 0 {
		return c.ThreeLetterISOLanguageNames[0]
	}
	return ""
}

//go:embed iso6392.txt
var iso6392 string

var (
	culturesOnce sync.Once
	cultures     []*CultureDto
	isoBtoT      map[string]string
)

// Cultures returns LocalizationManager.GetCultures().
func Cultures() []*CultureDto {
	culturesOnce.Do(loadCultures)
	return cultures
}

func loadCultures() {
	isoBtoT = map[string]string{}
	for _, line := range strings.Split(iso6392, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 5 {
			continue
		}
		name, display := parts[3], parts[3]
		if strings.TrimSpace(display) == "" {
			continue
		}
		two := parts[2]
		if strings.TrimSpace(two) == "" {
			continue
		} else if strings.Contains(two, "-") {
			name = two
		}
		var three []string
		if strings.TrimSpace(parts[1]) == "" {
			three = []string{parts[0]}
		} else {
			three = []string{parts[0], parts[1]}
			if _, ok := isoBtoT[strings.ToLower(parts[1])]; !ok {
				isoBtoT[strings.ToLower(parts[1])] = parts[0]
			}
		}
		cultures = append(cultures, &CultureDto{Name: name, DisplayName: display, TwoLetterISOLanguageName: two, ThreeLetterISOLanguageNames: three})
	}
}

// TryGetISO6392TFromB is LocalizationManager.TryGetISO6392TFromB.
func TryGetISO6392TFromB(isoB string) (string, bool) {
	culturesOnce.Do(loadCultures)
	t, ok := isoBtoT[strings.ToLower(isoB)]
	return t, ok && t != ""
}

// FindLanguageInfo is LocalizationManager.FindLanguageInfo. It is a
// variable so tests (and the core's localization) can replace it.
var FindLanguageInfo = func(language string) *CultureDto {
	if language == "" {
		return nil
	}
	for _, c := range Cultures() {
		if strings.EqualFold(language, c.DisplayName) || strings.EqualFold(language, c.Name) ||
			containsFold(c.ThreeLetterISOLanguageNames, language) || strings.EqualFold(language, c.TwoLetterISOLanguageName) {
			return c
		}
	}
	return nil
}

// DlnaProfileType selects which external files ExternalPathParser accepts.
type DlnaProfileType int

const (
	DlnaAudio    DlnaProfileType = 0
	DlnaVideo    DlnaProfileType = 1
	DlnaPhoto    DlnaProfileType = 2
	DlnaSubtitle DlnaProfileType = 3
	DlnaLyric    DlnaProfileType = 4
)

// ExternalPathParserResult is Emby.Naming.ExternalFiles.ExternalPathParserResult.
type ExternalPathParserResult struct {
	Path              string
	Language          string // "" = null
	Title             string // "" = null
	IsDefault         bool
	IsForced          bool
	IsHearingImpaired bool
}

// ExternalPathParser is Emby.Naming.ExternalFiles.ExternalPathParser.
type ExternalPathParser struct {
	Options *NamingOptions
	Type    DlnaProfileType
	// FindLanguage defaults to FindLanguageInfo.
	FindLanguage func(string) *CultureDto
}

// NewExternalPathParser creates a parser for subtitles, audio or lyrics.
func NewExternalPathParser(o *NamingOptions, t DlnaProfileType) *ExternalPathParser {
	return &ExternalPathParser{Options: o, Type: t}
}

func anyContainsFold(flags []string, s string) bool {
	ls := strings.ToLower(s)
	for _, f := range flags {
		if strings.Contains(ls, strings.ToLower(f)) {
			return true
		}
	}
	return false
}

// ParseFile is ExternalPathParser.ParseFile; extraString is the part of the
// file name after the media file's base name.
func (p *ExternalPathParser) ParseFile(path, extraString string) *ExternalPathParserResult {
	if path == "" {
		return nil
	}
	o := p.Options
	ext := Extension(path)
	if !(p.Type == DlnaSubtitle && containsFold(o.SubtitleFileExtensions, ext)) &&
		!(p.Type == DlnaAudio && containsFold(o.AudioFileExtensions, ext)) &&
		!(p.Type == DlnaLyric && containsFold(o.LyricFileExtensions, ext)) {
		return nil
	}
	info := &ExternalPathParserResult{Path: path}
	if extraString == "" {
		return info
	}
	find := p.FindLanguage
	if find == nil {
		find = FindLanguageInfo
	}
	languageSet := false
	for _, sep := range o.MediaFlagDelimiters {
		languageString := extraString
		titleString := ""
		for len(languageString) > 0 {
			last := strings.LastIndex(languageString, string(sep))
			if last == -1 {
				break
			}
			currentSlice := languageString[last:]
			without := currentSlice[len(string(sep)):]
			if anyContainsFold(o.MediaDefaultFlags, without) {
				info.IsDefault = true
				extraString = replaceFold(extraString, currentSlice, "")
				languageString = languageString[:last]
				continue
			}
			if anyContainsFold(o.MediaForcedFlags, without) {
				info.IsForced = true
				extraString = replaceFold(extraString, currentSlice, "")
				languageString = languageString[:last]
				continue
			}
			culture := find(without)
			switch {
			case culture != nil && !languageSet:
				info.Language = cultureCode(culture)
				languageSet = true
				extraString = replaceFold(extraString, currentSlice, "")
			case culture != nil && info.Language == "hin":
				info.IsHearingImpaired = true
				info.Language = cultureCode(culture)
				extraString = replaceFold(extraString, currentSlice, "")
			case containsFold(o.MediaHearingImpairedFlags, without):
				info.IsHearingImpaired = true
				extraString = replaceFold(extraString, currentSlice, "")
			default:
				titleString = currentSlice + titleString
			}
			languageString = languageString[:last]
		}
		if len(titleString) >= 1 {
			info.Title = titleString[1:]
		} else {
			info.Title = ""
		}
	}
	return info
}

func cultureCode(c *CultureDto) string {
	if strings.Contains(c.Name, "-") {
		return c.Name
	}
	return c.ThreeLetterISOLanguageName()
}
