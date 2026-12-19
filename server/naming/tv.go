// Port of Emby.Naming/TV: EpisodePathParser.cs, EpisodePathParserResult.cs,
// EpisodeResolver.cs, EpisodeInfo.cs, SeasonPathParser.cs, SeriesResolver.cs,
// SeriesPathParser.cs, SeriesInfo.cs and TvParserHelpers.cs.
package naming

import (
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/jellyfin-server/server/naming/netregex"
)

// EpisodePathParserResult is Emby.Naming.TV.EpisodePathParserResult.
type EpisodePathParserResult struct {
	SeasonNumber        *int
	EpisodeNumber       *int
	EndingEpisodeNumber *int
	SeriesName          string
	Success             bool
	IsByDate            bool
	Year                *int
	Month               *int
	Day                 *int
}

// EpisodeInfo is Emby.Naming.TV.EpisodeInfo.
type EpisodeInfo struct {
	Path                string
	Container           string
	SeriesName          string
	Format3D            string
	Is3D                bool
	IsStub              bool
	StubType            string
	SeasonNumber        *int
	EpisodeNumber       *int
	EndingEpisodeNumber *int
	Year                *int
	Month               *int
	Day                 *int
	IsByDate            bool
}

func ip(v int) *int { return &v }

// tryParseInt is int.TryParse(NumberStyles.Integer, Invariant) for 32-bit ints.
func tryParseInt(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 32)
	if err != nil {
		return 0, false
	}
	return int(v), true
}

// ParseEpisodePath is EpisodePathParser.Parse. Nil bool pointers mean "any".
func ParseEpisodePath(o *NamingOptions, path string, isDirectory bool, isNamed, isOptimistic, supportsAbsoluteNumbers *bool, fillExtendedInfo bool) *EpisodePathParserResult {
	if isDirectory {
		path += ".mp4"
	}
	var result *EpisodePathParserResult
	for _, e := range o.EpisodeExpressions {
		if supportsAbsoluteNumbers != nil && e.SupportsAbsoluteEpisodeNumbers != *supportsAbsoluteNumbers {
			continue
		}
		if isNamed != nil && e.IsNamed != *isNamed {
			continue
		}
		if isOptimistic != nil && e.IsOptimistic != *isOptimistic {
			continue
		}
		cur := parseEpisodeExpression(path, e)
		if cur.Success {
			result = cur
			break
		}
	}
	if result != nil && fillExtendedInfo {
		fillAdditional(o, path, result)
		if result.SeriesName != "" {
			s := strings.TrimSpace(result.SeriesName)
			s = strings.Trim(s, "_.-")
			result.SeriesName = strings.TrimSpace(s)
		}
	}
	if result == nil {
		return &EpisodePathParserResult{}
	}
	return result
}

func parseEpisodeExpression(name string, e *EpisodeExpression) *EpisodePathParserResult {
	result := &EpisodePathParserResult{}
	if e.IsByDate {
		name = strings.ReplaceAll(name, "_", "-")
	}
	re := e.Regex()
	m := re.Match(name)
	if !m.Success || m.GroupCount() < 3 {
		return result
	}
	switch {
	case e.IsByDate:
		if len(e.DateTimeFormats) > 0 {
			if y, mo, d, ok := parseExactDate(m.Value(), e.DateTimeFormats); ok {
				result.Year, result.Month, result.Day = ip(y), ip(mo), ip(d)
			}
		} else if t, err := time.Parse("2006-01-02", m.Value()); err == nil {
			result.Year, result.Month, result.Day = ip(t.Year()), ip(int(t.Month())), ip(t.Day())
		}
		result.Success = true
	case e.IsNamed:
		if n, ok := tryParseInt(m.Named("seasonnumber").Value); ok {
			result.SeasonNumber = ip(n)
		}
		if n, ok := tryParseInt(m.Named("epnumber").Value); ok {
			result.EpisodeNumber = ip(n)
		}
		if g := m.Named("endingepnumber"); g.Success {
			in := m.Input()
			next := g.Index + g.Length
			if next >= len(in) || !strings.ContainsRune("0123456789iIpP", in[next]) {
				if n, ok := tryParseInt(g.Value); ok {
					result.EndingEpisodeNumber = ip(n)
				}
			}
		}
		result.SeriesName = m.Named("seriesname").Value
		result.Success = result.EpisodeNumber != nil
	default:
		if n, ok := tryParseInt(m.Group(1).Value); ok {
			result.SeasonNumber = ip(n)
		}
		if n, ok := tryParseInt(m.Group(2).Value); ok {
			result.EpisodeNumber = ip(n)
		}
		result.Success = result.EpisodeNumber != nil
	}
	if s := result.SeasonNumber; s != nil && ((*s >= 200 && *s < 1928) || *s > 2500) {
		result.Success = false
	}
	result.IsByDate = e.IsByDate
	return result
}

// parseExactDate implements DateTime.TryParseExact for yyyy/MM/dd formats
// with literal separators.
func parseExactDate(s string, formats []string) (int, int, int, bool) {
	for _, f := range formats {
		if len(s) != len(f) {
			continue
		}
		y, mo, d := -1, -1, -1
		ok := true
		for i := 0; i < len(f) && ok; {
			switch {
			case strings.HasPrefix(f[i:], "yyyy"):
				v, err := strconv.Atoi(s[i : i+4])
				ok = err == nil && isDigits(s[i:i+4])
				y = v
				i += 4
			case strings.HasPrefix(f[i:], "MM"):
				v, err := strconv.Atoi(s[i : i+2])
				ok = err == nil && isDigits(s[i:i+2])
				mo = v
				i += 2
			case strings.HasPrefix(f[i:], "dd"):
				v, err := strconv.Atoi(s[i : i+2])
				ok = err == nil && isDigits(s[i:i+2])
				d = v
				i += 2
			default:
				ok = s[i] == f[i]
				i++
			}
		}
		if !ok || y < 1 || mo < 1 || mo > 12 || d < 1 {
			continue
		}
		t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
		if t.Day() != d || int(t.Month()) != mo {
			continue
		}
		return y, mo, d, true
	}
	return 0, 0, 0, false
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

func fillAdditional(o *NamingOptions, path string, info *EpisodePathParserResult) {
	var exprs []*EpisodeExpression
	if info.SeriesName == "" {
		for _, e := range o.EpisodeExpressions {
			if e.IsNamed {
				exprs = append(exprs, e)
			}
		}
	}
	for _, e := range o.MultipleEpisodeExpressions {
		if e.IsNamed {
			exprs = append(exprs, e)
		}
	}
	for _, e := range exprs {
		r := parseEpisodeExpression(path, e)
		if !r.Success {
			continue
		}
		if info.SeriesName == "" {
			info.SeriesName = r.SeriesName
		}
		if info.EndingEpisodeNumber == nil && info.EpisodeNumber != nil {
			info.EndingEpisodeNumber = r.EndingEpisodeNumber
		}
		if info.SeriesName != "" && (info.EpisodeNumber == nil || info.EndingEpisodeNumber != nil) {
			break
		}
	}
}

// ResolveEpisode is EpisodeResolver.Resolve.
func ResolveEpisode(o *NamingOptions, path string, isDirectory bool, isNamed, isOptimistic, supportsAbsoluteNumbers *bool, fillExtendedInfo bool) *EpisodeInfo {
	isStub := false
	container, stubType := "", ""
	if !isDirectory {
		ext := Extension(path)
		if !containsFold(o.VideoFileExtensions, ext) {
			st, ok := TryResolveStub(path, o)
			if !ok {
				return nil
			}
			stubType = st
			isStub = true
		}
		container = strings.TrimLeft(ext, ".")
	}
	is3D, f3D := Format3D(path, o)
	r := ParseEpisodePath(o, path, isDirectory, isNamed, isOptimistic, supportsAbsoluteNumbers, fillExtendedInfo)
	if !r.Success && !isStub {
		return nil
	}
	return &EpisodeInfo{
		Path: path, Container: container, IsStub: isStub, EndingEpisodeNumber: r.EndingEpisodeNumber,
		EpisodeNumber: r.EpisodeNumber, SeasonNumber: r.SeasonNumber, SeriesName: r.SeriesName, StubType: stubType,
		Is3D: is3D, Format3D: f3D, IsByDate: r.IsByDate, Day: r.Day, Month: r.Month, Year: r.Year,
	}
}

// ---- SeasonPathParser ----

// SeasonPathParserResult is Emby.Naming.TV.SeasonPathParserResult.
type SeasonPathParserResult struct {
	SeasonNumber   *int
	Success        bool
	IsSeasonFolder bool
}

var (
	seasonCleanNameRegex = netregex.MustCompile(`[ ._\-\[\]]`, netregex.None)
	seasonProcessPre     = netregex.MustCompile(`^\s*((?<seasonnumber>(?>\d+))(?:st|nd|rd|th|\.)*(?!\s*[Ee]\d+))\s*(?:[[시즌]*|[シーズン]*|[sS](?:eason|æson|aison|taffel|eries|tagione|äsong|eizoen|easong|ezon|ezona|ezóna|ezonul)*|[tT](?:emporada)*|[kK](?:ausi)*|[Сс](?:езон)*)\s*(?<rightpart>.*)$`, netregex.IgnoreCase)
	seasonProcessPost    = netregex.MustCompile(`^\s*(?:[[시즌]*|[シーズン]*|[sS](?:eason|æson|aison|taffel|eries|tagione|äsong|eizoen|easong|ezon|ezona|ezóna|ezonul)*|[tT](?:emporada)*|[kK](?:ausi)*|[Сс](?:езон)*)\s*(?<seasonnumber>\d+?)(?=\d{3,4}p|[^\d]|$)(?!\s*[Ee]\d)(?<rightpart>.*)$`, netregex.IgnoreCase)
	seasonPrefix         = netregex.MustCompile(`[sS](\d{1,4})(?!\d|[eE]\d)(?=\.|_|-|\[|\]|\s|$)`, netregex.None)
)

// ParseSeasonPath is SeasonPathParser.Parse. parentPath "" means null.
func ParseSeasonPath(path, parentPath string, supportSpecialAliases, supportNumericSeasonFolders bool) SeasonPathParserResult {
	var parentName *string
	if parentPath != "" {
		n := directoryInfoName(parentPath)
		parentName = &n
	}
	num, isSeason := seasonNumberFromPath(path, parentName, supportSpecialAliases, supportNumericSeasonFolders)
	res := SeasonPathParserResult{SeasonNumber: num}
	if num != nil {
		res.Success = true
		res.IsSeasonFolder = isSeason
	}
	return res
}

// directoryInfoName is new DirectoryInfo(path).Name.
func directoryInfoName(p string) string {
	for len(p) > 1 && IsSeparator(p, p[len(p)-1]) {
		p = p[:len(p)-1]
	}
	return FileName(p)
}

func seasonNumberFromPath(path string, parentFolderName *string, specialAliases, numericFolders bool) (*int, bool) {
	fileName := FileName(path)
	if m := seasonPrefix.Match(fileName); m.Success {
		if v, ok := tryParseInt(m.Group(1).Value); ok {
			return ip(v), true
		}
	}
	filename := seasonCleanNameRegex.Replace(fileName, "")
	if parentFolderName != nil {
		cleanParent := seasonCleanNameRegex.Replace(*parentFolderName, "")
		if cleanParent != "" {
			filename = replaceFold(filename, cleanParent, "")
		}
	}
	if specialAliases && (strings.EqualFold(filename, "specials") || strings.EqualFold(filename, "extras")) {
		return ip(0), true
	}
	if numericFolders {
		if v, ok := tryParseInt(filename); ok {
			return ip(v), true
		}
	}
	m := seasonProcessPre.Match(filename)
	if !m.Success {
		m = seasonProcessPost.Match(filename)
	}
	if g := m.Named("seasonnumber"); g.Success {
		if v, ok := tryParseInt(g.Value); ok {
			return ip(v), true
		}
	}
	return nil, false
}

// replaceFold is string.Replace(old, new, StringComparison.OrdinalIgnoreCase).
func replaceFold(s, old, repl string) string {
	if old == "" {
		return s
	}
	lowS, lowOld := strings.ToLower(s), strings.ToLower(old)
	if len(lowS) != len(s) || len(lowOld) != len(old) {
		// Fallback for case mappings that change byte length.
		return strings.ReplaceAll(s, old, repl)
	}
	var b strings.Builder
	i := 0
	for {
		j := strings.Index(lowS[i:], lowOld)
		if j < 0 {
			b.WriteString(s[i:])
			break
		}
		b.WriteString(s[i : i+j])
		b.WriteString(repl)
		i += j + len(old)
	}
	return b.String()
}

// ---- SeriesPathParser / SeriesResolver ----

// SeriesPathParserResult is Emby.Naming.TV.SeriesPathParserResult.
type SeriesPathParserResult struct {
	SeriesName string
	Success    bool
}

// ParseSeriesPath is SeriesPathParser.Parse.
func ParseSeriesPath(o *NamingOptions, path string) SeriesPathParserResult {
	for _, e := range o.EpisodeExpressions {
		m := e.Regex().Match(path)
		if !m.Success || m.GroupCount() < 3 || !e.IsNamed {
			continue
		}
		name := m.Named("seriesname").Value
		if name != "" && m.Named("seasonnumber").Value != "" {
			return SeriesPathParserResult{SeriesName: strings.Trim(name, " _.-"), Success: true}
		}
	}
	return SeriesPathParserResult{}
}

var seriesNameRegex = netregex.MustCompile(`((?<a>[^\._]{2,})[\._]*)|([\._](?<b>[^\._]{2,}))`, netregex.None)

// SeriesInfo is Emby.Naming.TV.SeriesInfo.
type SeriesInfo struct {
	Path string
	Name string
}

// ResolveSeries is SeriesResolver.Resolve.
func ResolveSeries(o *NamingOptions, path string) SeriesInfo {
	seriesName := FileName(path)
	if r := ParseSeriesPath(o, path); r.Success && r.SeriesName != "" {
		seriesName = r.SeriesName
	}
	if seriesName != "" {
		seriesName = strings.TrimSpace(seriesNameRegex.Replace(seriesName, "${a} ${b}"))
	}
	return SeriesInfo{Path: path, Name: seriesName}
}

// ---- TvParserHelpers ----

// SeriesStatus is MediaBrowser.Model.Entities.SeriesStatus.
type SeriesStatus string

const (
	SeriesContinuing SeriesStatus = "Continuing"
	SeriesEnded      SeriesStatus = "Ended"
	SeriesUnreleased SeriesStatus = "Unreleased"
)

// TryParseSeriesStatus is TvParserHelpers.TryParseSeriesStatus.
func TryParseSeriesStatus(status string) (SeriesStatus, bool) {
	s := strings.TrimSpace(status)
	for i, v := range []SeriesStatus{SeriesContinuing, SeriesEnded, SeriesUnreleased} {
		if strings.EqualFold(s, string(v)) || s == strconv.Itoa(i) {
			return v, true
		}
	}
	for _, c := range []string{"Pilot", "Returning Series", "Returning"} {
		if strings.EqualFold(status, c) {
			return SeriesContinuing, true
		}
	}
	for _, c := range []string{"Cancelled", "Canceled"} {
		if strings.EqualFold(status, c) {
			return SeriesEnded, true
		}
	}
	return "", false
}
