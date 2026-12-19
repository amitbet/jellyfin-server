// Port of Emby.Naming/Video: VideoResolver.cs, StubResolver.cs,
// CleanDateTimeParser.cs, CleanStringParser.cs, ExtraRuleResolver.cs,
// Format3DParser.cs, StackResolver.cs, FileStack.cs, VideoFileInfo.cs,
// VideoInfo.cs and VideoListResolver.cs.
package naming

import (
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/amitbet/jellyfin-server/server/naming/netregex"
)

// VideoFileInfo is Emby.Naming.Video.VideoFileInfo.
type VideoFileInfo struct {
	Path        string
	Container   string // "" = null
	Name        string
	Year        *int
	ExtraType   *ExtraType
	ExtraRule   *ExtraRule
	Format3D    string
	Is3D        bool
	IsStub      bool
	StubType    string
	IsDirectory bool
}

// FileNameWithoutExtension mirrors the C# property.
func (v *VideoFileInfo) FileNameWithoutExtension() string {
	if !v.IsDirectory {
		return FileNameWithoutExtension(v.Path)
	}
	return FileName(v.Path)
}

// VideoInfo is Emby.Naming.Video.VideoInfo.
type VideoInfo struct {
	Name              string
	Year              *int
	Files             []*VideoFileInfo
	AlternateVersions []*VideoFileInfo
	ExtraType         *ExtraType
}

// FileStack is Emby.Naming.Video.FileStack.
type FileStack struct {
	Name             string
	Files            []string
	IsDirectoryStack bool
}

// ContainsFile mirrors FileStack.ContainsFile.
func (s *FileStack) ContainsFile(file string, isDirectory bool) bool {
	if file == "" {
		return false
	}
	return s.IsDirectoryStack == isDirectory && containsFold(s.Files, file)
}

// FileSystemMetadata is the minimal MediaBrowser.Model.IO.FileSystemMetadata.
type FileSystemMetadata struct {
	FullName    string
	Name        string
	IsDirectory bool
}

// ---- StubResolver ----

// TryResolveStub is StubResolver.TryResolveFile.
func TryResolveStub(path string, o *NamingOptions) (stubType string, ok bool) {
	if path == "" {
		return "", false
	}
	if !containsFold(o.StubFileExtensions, Extension(path)) {
		return "", false
	}
	token := strings.TrimLeft(Extension(FileNameWithoutExtension(path)), ".")
	for _, r := range o.StubTypes {
		if strings.EqualFold(token, r.Token) {
			return r.StubType, true
		}
	}
	return "", true
}

// ---- CleanDateTimeParser / CleanStringParser ----

// CleanDateTimeResult is Emby.Naming.Video.CleanDateTimeResult.
type CleanDateTimeResult struct {
	Name string
	Year *int
}

// CleanDateTime is CleanDateTimeParser.Clean.
func CleanDateTime(name string, o *NamingOptions) CleanDateTimeResult {
	return cleanDateTime(name, o.CleanDateTimeRegexes)
}

func cleanDateTime(name string, regexes []*netregex.Regex) CleanDateTimeResult {
	res := CleanDateTimeResult{Name: name}
	if name == "" {
		return res
	}
	for _, re := range regexes {
		m := re.Match(name)
		if m.Success && m.GroupCount() == 5 && m.Group(1).Success && m.Group(2).Success {
			if y, err := strconv.Atoi(m.Group(2).Value); err == nil {
				return CleanDateTimeResult{Name: strings.TrimRightFunc(m.Group(1).Value, unicode.IsSpace), Year: &y}
			}
		}
	}
	return res
}

// TryCleanString is CleanStringParser.TryClean (VideoResolver.TryCleanString).
func TryCleanString(name string, o *NamingOptions) (string, bool) {
	return tryCleanString(name, o.CleanStringRegexes)
}

func tryCleanString(name string, exprs []*netregex.Regex) (string, bool) {
	if name == "" {
		return "", false
	}
	cleaned := false
	for _, re := range exprs {
		m := re.Match(name)
		if m.Success && re.HasGroup("cleaned") {
			name = m.Named("cleaned").Value
			cleaned = true
		}
	}
	if !cleaned {
		return "", false
	}
	return name, true
}

// ---- ExtraRuleResolver ----

// GetExtraInfo is ExtraRuleResolver.GetExtraInfo.
func GetExtraInfo(path string, o *NamingOptions, libraryRoot string) (*ExtraType, *ExtraRule) {
	isAudio := IsAudioFile(path, o)
	isVideo := IsVideoFile(path, o)
	fileNameNoExt := FileNameWithoutExtension(path)
	trimmed := trimEndChars(fileNameNoExt, "0123456789")
	fullDirectory := DirectoryName(path)
	directoryName := FileName(fullDirectory)
	lowerTrimmed := strings.ToLower(trimmed)
	for i := range o.VideoExtraRules {
		rule := &o.VideoExtraRules[i]
		if (rule.MediaType == MediaTypeAudio && !isAudio) || (rule.MediaType == MediaTypeVideo && !isVideo) {
			continue
		}
		match := false
		switch rule.RuleType {
		case RuleFilename:
			match = strings.EqualFold(fileNameNoExt, rule.Token)
		case RuleSuffix:
			match = strings.HasSuffix(lowerTrimmed, strings.ToLower(rule.Token))
		case RuleRegex:
			match = netregex.MustCompile(rule.Token, netregex.IgnoreCase).IsMatch(FileName(path))
		case RuleDirectoryName:
			match = strings.EqualFold(directoryName, rule.Token) && !strings.EqualFold(fullDirectory, libraryRoot)
		}
		if match {
			t := rule.ExtraType
			return &t, rule
		}
	}
	return nil, nil
}

// ---- Format3DParser ----

// Format3D is Format3DParser.Parse: (is3D, format).
func Format3D(path string, o *NamingOptions) (bool, string) {
	delims := append(append([]rune(nil), o.VideoFlagDelimiters...), ' ')
	for _, rule := range o.Format3DRules {
		if ok, f := parse3D([]rune(path), rule, delims); ok {
			return true, f
		}
	}
	return false, ""
}

func parse3D(path []rune, rule Format3DRule, delims []rune) (bool, string) {
	foundPrefix := rule.PrecedingToken == ""
	for len(path) > 0 {
		index := -1
		for i, c := range path {
			for _, d := range delims {
				if c == d {
					index = i
					break
				}
			}
			if index >= 0 {
				break
			}
		}
		if index == -1 {
			index = len(path) - 1
		}
		cur := string(path[:index])
		path = path[index+1:]
		if !foundPrefix {
			foundPrefix = strings.EqualFold(cur, rule.PrecedingToken)
			continue
		}
		if strings.EqualFold(cur, rule.Token) {
			return true, rule.Token
		}
	}
	return false, ""
}

// ---- VideoResolver ----

// IsVideoFile is VideoResolver.IsVideoFile.
func IsVideoFile(path string, o *NamingOptions) bool {
	return containsFold(o.VideoFileExtensions, Extension(path))
}

// IsStubFile is VideoResolver.IsStubFile.
func IsStubFile(path string, o *NamingOptions) bool {
	return containsFold(o.StubFileExtensions, Extension(path))
}

// ResolveVideoDirectory is VideoResolver.ResolveDirectory.
func ResolveVideoDirectory(path string, o *NamingOptions, parseName bool, libraryRoot string) *VideoFileInfo {
	return ResolveVideo(path, true, o, parseName, libraryRoot)
}

// ResolveVideoFile is VideoResolver.ResolveFile.
func ResolveVideoFile(path string, o *NamingOptions, libraryRoot string) *VideoFileInfo {
	return ResolveVideo(path, false, o, true, libraryRoot)
}

// ResolveVideo is VideoResolver.Resolve.
func ResolveVideo(path string, isDirectory bool, o *NamingOptions, parseName bool, libraryRoot string) *VideoFileInfo {
	if path == "" {
		return nil
	}
	isStub := false
	container := ""
	stubType := ""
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
	is3D, format3D := Format3D(path, o)
	extraType, extraRule := GetExtraInfo(path, o, libraryRoot)
	name := FileNameWithoutExtension(path)
	var year *int
	if parseName {
		r := CleanDateTime(name, o)
		name, year = r.Name, r.Year
		if n, ok := TryCleanString(name, o); ok {
			name = n
		}
	}
	return &VideoFileInfo{
		Path: path, Container: container, IsStub: isStub, Name: name, Year: year, StubType: stubType,
		Is3D: is3D, Format3D: format3D, ExtraType: extraType, IsDirectory: isDirectory, ExtraRule: extraRule,
	}
}

// ---- StackResolver ----

// ResolveDirectoryStacks is StackResolver.ResolveDirectories.
func ResolveDirectoryStacks(files []string, o *NamingOptions) []*FileStack {
	var in []FileSystemMetadata
	for _, f := range files {
		in = append(in, FileSystemMetadata{FullName: f, IsDirectory: true})
	}
	return ResolveStacks(in, o)
}

// ResolveFileStacks is StackResolver.ResolveFiles.
func ResolveFileStacks(files []string, o *NamingOptions) []*FileStack {
	var in []FileSystemMetadata
	for _, f := range files {
		in = append(in, FileSystemMetadata{FullName: f})
	}
	return ResolveStacks(in, o)
}

// ResolveAudioBookStacks is StackResolver.ResolveAudioBooks.
func ResolveAudioBookStacks(files []*AudioBookFileInfo) []*FileStack {
	type grp struct {
		key   string
		files []*AudioBookFileInfo
	}
	var groups []*grp
	idx := map[string]*grp{}
	for _, f := range files {
		k := DirectoryName(f.Path)
		g := idx[k]
		if g == nil {
			g = &grp{key: k}
			idx[k] = g
			groups = append(groups, g)
		}
		g.files = append(g.files, f)
	}
	var out []*FileStack
	for _, g := range groups {
		if g.key == "" {
			for _, f := range g.files {
				out = append(out, &FileStack{Name: FileNameWithoutExtension(f.Path), Files: []string{f.Path}})
			}
			continue
		}
		var paths []string
		for _, f := range g.files {
			paths = append(paths, f.Path)
		}
		out = append(out, &FileStack{Name: FileName(g.key), Files: paths})
	}
	return out
}

type stackMetadata struct {
	isDirectory bool
	isNumerical bool
	partType    string
	partKeys    []string // insertion order
	parts       map[string]FileSystemMetadata
}

// ResolveStacks is StackResolver.Resolve.
func ResolveStacks(files []FileSystemMetadata, o *NamingOptions) []*FileStack {
	var potential []FileSystemMetadata
	for _, f := range files {
		if f.IsDirectory || IsVideoFile(f.FullName, o) || IsStubFile(f.FullName, o) {
			potential = append(potential, f)
		}
	}
	sort.SliceStable(potential, func(i, j int) bool { return compareOrdinalCulture(potential[i].FullName, potential[j].FullName) < 0 })
	stacks := map[string]*stackMetadata{}
	var order []string
	for _, file := range potential {
		name := file.Name
		if name == "" {
			name = FileName(file.FullName)
		}
		for _, rule := range o.VideoFileStackingRules {
			stackName, partType, partNumber, ok := rule.Match(name)
			if !ok {
				continue
			}
			st, exists := stacks[stackName]
			if !exists {
				st = &stackMetadata{isDirectory: file.IsDirectory, isNumerical: rule.IsNumerical, partType: partType, parts: map[string]FileSystemMetadata{}}
				stacks[stackName] = st
				order = append(order, stackName)
			}
			if len(st.parts) > 0 {
				if st.isDirectory != file.IsDirectory || !strings.EqualFold(partType, st.partType) || st.containsPart(partNumber) {
					continue
				}
				if rule.IsNumerical != st.isNumerical {
					break
				}
			}
			st.parts[strings.ToLower(partNumber)] = file
			st.partKeys = append(st.partKeys, strings.ToLower(partNumber))
			break
		}
	}
	var out []*FileStack
	for _, name := range order {
		st := stacks[name]
		if len(st.parts) < 2 {
			continue
		}
		var paths []string
		for _, k := range st.partKeys {
			paths = append(paths, st.parts[k].FullName)
		}
		out = append(out, &FileStack{Name: name, IsDirectoryStack: st.isDirectory, Files: paths})
	}
	return out
}

func (s *stackMetadata) containsPart(n string) bool {
	_, ok := s.parts[strings.ToLower(n)]
	return ok
}

// compareOrdinalCulture approximates LINQ OrderBy(string) with the default
// (culture-aware, invariant) comparer: case-insensitive first, punctuation
// ordered before letters and digits, lower case before upper on ties.
func compareOrdinalCulture(a, b string) int {
	ka, kb := cultureKey(a), cultureKey(b)
	if c := strings.Compare(ka, kb); c != 0 {
		return c
	}
	// Tie-break: lower case sorts before upper case in the invariant culture.
	ra, rb := []rune(a), []rune(b)
	for i := 0; i < len(ra) && i < len(rb); i++ {
		if ra[i] != rb[i] {
			if unicode.IsLower(ra[i]) && unicode.IsUpper(rb[i]) {
				return -1
			}
			if unicode.IsUpper(ra[i]) && unicode.IsLower(rb[i]) {
				return 1
			}
			if ra[i] < rb[i] {
				return -1
			}
			return 1
		}
	}
	return len(ra) - len(rb)
}

func cultureKey(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r):
			b.WriteRune('\x03')
			b.WriteRune(unicode.ToLower(r))
		case unicode.IsDigit(r):
			b.WriteRune('\x02')
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteRune('\x01')
			b.WriteRune(r)
		default:
			b.WriteRune('\x01')
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ---- VideoListResolver ----

var (
	resolutionRegex     = netregex.MustCompile(`[0-9]{2}[0-9]+[ip]`, netregex.IgnoreCase)
	checkMultiVersionRe = netregex.MustCompile(`^\[([^]]*)\]`, netregex.None)
)

// ResolveVideoList is VideoListResolver.Resolve.
func ResolveVideoList(videoInfos []*VideoFileInfo, o *NamingOptions, supportMultiVersion, parseName bool, libraryRoot string) []*VideoInfo {
	var nonExtras []FileSystemMetadata
	for _, v := range videoInfos {
		if v.ExtraType == nil {
			nonExtras = append(nonExtras, FileSystemMetadata{FullName: v.Path, IsDirectory: v.IsDirectory})
		}
	}
	stacks := ResolveStacks(nonExtras, o)
	var remaining, standalone []*VideoFileInfo
	for _, cur := range videoInfos {
		inStack := false
		for _, s := range stacks {
			if s.ContainsFile(cur.Path, cur.IsDirectory) {
				inStack = true
				break
			}
		}
		if inStack {
			continue
		}
		if cur.ExtraType == nil {
			standalone = append(standalone, cur)
		} else {
			remaining = append(remaining, cur)
		}
	}
	var list []*VideoInfo
	for _, s := range stacks {
		info := &VideoInfo{Name: s.Name}
		for _, f := range s.Files {
			if r := ResolveVideo(f, s.IsDirectoryStack, o, parseName, libraryRoot); r != nil {
				info.Files = append(info.Files, r)
			}
		}
		if len(info.Files) > 0 {
			info.Year = info.Files[0].Year
		}
		list = append(list, info)
	}
	for _, m := range standalone {
		list = append(list, &VideoInfo{Name: m.Name, Files: []*VideoFileInfo{m}, Year: m.Year})
	}
	if supportMultiVersion {
		list = groupByVersion(list, o)
	}
	for _, r := range remaining {
		list = append(list, &VideoInfo{Name: r.Name, Files: []*VideoFileInfo{r}, Year: r.Year, ExtraType: r.ExtraType})
	}
	return list
}

func yearOr(y *int) int {
	if y == nil {
		return -1
	}
	return *y
}

func groupByVersion(videos []*VideoInfo, o *NamingOptions) []*VideoInfo {
	if len(videos) == 0 {
		return videos
	}
	folderName := FileName(DirectoryName(videos[0].Files[0].Path))
	if len([]rune(folderName)) <= 1 || !haveSameYear(videos) {
		return videos
	}
	var primary *VideoInfo
	for _, v := range videos {
		if v.ExtraType != nil {
			continue
		}
		fn := v.Files[0].FileNameWithoutExtension()
		if !isEligibleForMultiVersion(folderName, fn, o) {
			return videos
		}
		if folderName == fn {
			primary = v
		}
	}
	primary = organizeVersions(videos, primary)
	primary.Name = folderName
	return []*VideoInfo{primary}
}

// GroupEpisodeVersions only merges unambiguous dates or season/episode
// pairs. Optimistic numbers are unsafe for deciding whether to hide a file.
func GroupEpisodeVersions(videos []*VideoInfo, o *NamingOptions) []*VideoInfo {
	type key struct{ year, month, day, season, episode int }
	var groups [][]*VideoInfo
	indexes := map[key]int{}
	optimistic := false
	for _, v := range videos {
		p := ParseEpisodePath(o, v.Files[0].Path, false, nil, &optimistic, nil, false)
		var k key
		switch {
		case !p.Success || v.ExtraType != nil:
			groups = append(groups, []*VideoInfo{v})
			continue
		case p.IsByDate && p.Year != nil && p.Month != nil && p.Day != nil:
			k.year, k.month, k.day = *p.Year, *p.Month, *p.Day
		case !p.IsByDate && p.SeasonNumber != nil && p.EpisodeNumber != nil:
			k.season, k.episode = *p.SeasonNumber, *p.EpisodeNumber
		default:
			groups = append(groups, []*VideoInfo{v})
			continue
		}
		i, ok := indexes[k]
		if !ok {
			i = len(groups)
			indexes[k] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], v)
	}
	out := make([]*VideoInfo, 0, len(groups))
	for _, g := range groups {
		out = append(out, organizeVersions(g, nil))
	}
	return out
}

func organizeVersions(videos []*VideoInfo, primary *VideoInfo) *VideoInfo {
	if len(videos) > 1 {
		// GroupBy keeps first-seen key order.
		var keys []bool
		groups := map[bool][]*VideoInfo{}
		for _, v := range videos {
			k := resolutionRegex.IsMatch(v.Files[0].FileNameWithoutExtension())
			if _, ok := groups[k]; !ok {
				keys = append(keys, k)
			}
			groups[k] = append(groups[k], v)
		}
		var result []*VideoInfo
		for _, k := range keys {
			g := append([]*VideoInfo(nil), groups[k]...)
			if k {
				sort.SliceStable(g, func(i, j int) bool {
					ri := resolutionRegex.Match(g[i].Files[0].FileNameWithoutExtension()).Value()
					rj := resolutionRegex.Match(g[j].Files[0].FileNameWithoutExtension()).Value()
					if c := CompareAlphanumeric(ri, rj); c != 0 {
						return c > 0
					}
					return CompareAlphanumeric(g[i].Files[0].FileNameWithoutExtension(), g[j].Files[0].FileNameWithoutExtension()) < 0
				})
				result = append(append([]*VideoInfo(nil), g...), result...)
			} else {
				sort.SliceStable(g, func(i, j int) bool {
					return CompareAlphanumeric(g[i].Files[0].FileNameWithoutExtension(), g[j].Files[0].FileNameWithoutExtension()) < 0
				})
				result = append(result, g...)
			}
		}
		videos = result
	}
	if primary == nil {
		primary = videos[0]
		for _, v := range videos {
			if len(v.Files) > 1 {
				primary = v
				break
			}
		}
	}
	var alts []*VideoFileInfo
	removed := false
	for _, v := range videos {
		if v == primary && !removed {
			removed = true
			continue
		}
		alts = append(alts, v.Files[0])
	}
	primary.AlternateVersions = alts
	return primary
}

func haveSameYear(videos []*VideoInfo) bool {
	if len(videos) == 1 {
		return true
	}
	first := yearOr(videos[0].Year)
	for _, v := range videos[1:] {
		if yearOr(v.Year) != first {
			return false
		}
	}
	return true
}

func isEligibleForMultiVersion(folderName, testFilename string, o *NamingOptions) bool {
	if !hasPrefixFold(testFilename, folderName) {
		return false
	}
	if len(folderName) <= len(testFilename) {
		testFilename = strings.TrimSpace(testFilename[len(folderName):])
	}
	if c, ok := TryCleanString(testFilename, o); ok {
		testFilename = strings.TrimSpace(c)
	}
	return testFilename == "" || testFilename[0] == '-' || checkMultiVersionRe.IsMatch(testFilename)
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// CompareAlphanumeric is Jellyfin.Extensions.AlphanumericComparator.CompareValues.
func CompareAlphanumeric(s1, s2 string) int {
	a, b := []rune(s1), []rune(s2)
	len1, len2 := len(a), len(b)
	if len1 == 0 && len2 == 0 {
		return 0
	}
	if len1 == 0 {
		return -1
	}
	if len2 == 0 {
		return 1
	}
	pos1, pos2 := 0, 0
	for {
		start1, start2 := pos1, pos2
		isNum1 := unicode.IsDigit(a[pos1])
		pos1++
		isNum2 := unicode.IsDigit(b[pos2])
		pos2++
		for pos1 < len1 && unicode.IsDigit(a[pos1]) == isNum1 {
			pos1++
		}
		for pos2 < len2 && unicode.IsDigit(b[pos2]) == isNum2 {
			pos2++
		}
		span1, span2 := string(a[start1:pos1]), string(b[start2:pos2])
		if isNum1 && isNum2 {
			span1 = strings.TrimLeft(span1, "0")
			span2 = strings.TrimLeft(span2, "0")
			if len(span1) < len(span2) {
				return -1
			}
			if len(span1) > len(span2) {
				return 1
			}
		}
		if r := compareOrdinalCulture(span1, span2); r != 0 {
			return r
		}
		if !(pos1 < len1 && pos2 < len2) {
			break
		}
	}
	return len1 - len2
}
