// Port of Emby.Naming/Audio (AlbumParser.cs, AudioFileParser.cs) and
// Emby.Naming/AudioBook (AudioBookFileInfo.cs, AudioBookFilePathParser.cs,
// AudioBookInfo.cs, AudioBookListResolver.cs, AudioBookNameParser.cs,
// AudioBookResolver.cs).
package naming

import (
	"sort"
	"strings"
	"unicode"

	"github.com/amitbet/jellyfin-server/server/naming/netregex"
)

// IsAudioFile is AudioFileParser.IsAudioFile.
func IsAudioFile(path string, o *NamingOptions) bool {
	return containsFold(o.AudioFileExtensions, Extension(path))
}

var albumCleanRegex = netregex.MustCompile(`[-\.\(\)\s]+`, netregex.None)

// IsMultiPartAlbum is AlbumParser.IsMultiPart.
func IsMultiPartAlbum(path string, o *NamingOptions) bool {
	filename := FileName(path)
	if filename == "" {
		return false
	}
	filename = albumCleanRegex.Replace(filename, " ")
	trimmed := strings.TrimLeftFunc(filename, unicode.IsSpace)
	for _, prefix := range o.AlbumStackingPrefixes {
		if !hasPrefixFold(trimmed, prefix) {
			continue
		}
		tmp := strings.TrimSpace(trimmed[len(prefix):])
		if i := strings.IndexByte(tmp, ' '); i >= 0 {
			tmp = tmp[:i]
		}
		if _, ok := tryParseIntStrict(tmp); ok {
			return true
		}
	}
	return false
}

// tryParseIntStrict is int.TryParse(span, Invariant) (NumberStyles.Integer).
func tryParseIntStrict(s string) (int, bool) { return tryParseInt(s) }

// AudioBookFileInfo is Emby.Naming.AudioBook.AudioBookFileInfo.
type AudioBookFileInfo struct {
	Path          string
	Container     string
	PartNumber    *int
	ChapterNumber *int
}

func compareNullable(a, b *int) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	case *a < *b:
		return -1
	case *a > *b:
		return 1
	}
	return 0
}

// CompareTo mirrors AudioBookFileInfo.CompareTo.
func (a *AudioBookFileInfo) CompareTo(b *AudioBookFileInfo) int {
	if a == b {
		return 0
	}
	if b == nil {
		return 1
	}
	if c := compareNullable(a.ChapterNumber, b.ChapterNumber); c != 0 {
		return c
	}
	if c := compareNullable(a.PartNumber, b.PartNumber); c != 0 {
		return c
	}
	return strings.Compare(a.Path, b.Path)
}

// AudioBookFilePathParserResult is the record struct of the same name.
type AudioBookFilePathParserResult struct {
	PartNumber    *int
	ChapterNumber *int
}

// ParseAudioBookFilePath is AudioBookFilePathParser.Parse.
func ParseAudioBookFilePath(path string, o *NamingOptions) AudioBookFilePathParserResult {
	var r AudioBookFilePathParserResult
	fileName := FileNameWithoutExtension(path)
	for _, re := range o.audioBookPartsRegexes {
		m := re.Match(fileName)
		if !m.Success {
			continue
		}
		if r.ChapterNumber == nil {
			if g := m.Named("chapter"); g.Success {
				if v, ok := tryParseInt(g.Value); ok {
					r.ChapterNumber = ip(v)
				}
			}
		}
		if r.PartNumber == nil {
			if g := m.Named("part"); g.Success {
				if v, ok := tryParseInt(g.Value); ok {
					r.PartNumber = ip(v)
				}
			}
		}
	}
	return r
}

// AudioBookNameParserResult is the struct of the same name.
type AudioBookNameParserResult struct {
	Name string
	Year *int
}

// ParseAudioBookName is AudioBookNameParser.Parse.
func ParseAudioBookName(name string, o *NamingOptions) AudioBookNameParserResult {
	var r AudioBookNameParserResult
	nameSet := false
	for _, re := range o.audioBookNamesRegexes {
		m := re.Match(name)
		if !m.Success {
			continue
		}
		if !nameSet {
			if g := m.Named("name"); g.Success {
				r.Name = g.Value
				nameSet = true
			}
		}
		if r.Year == nil {
			if g := m.Named("year"); g.Success {
				if v, ok := tryParseInt(g.Value); ok {
					r.Year = ip(v)
				}
			}
		}
	}
	if r.Name == "" {
		r.Name = name
	}
	return r
}

// ResolveAudioBookFile is AudioBookResolver.Resolve.
func ResolveAudioBookFile(path string, o *NamingOptions) *AudioBookFileInfo {
	if path == "" || FileNameWithoutExtension(path) == "" {
		return nil
	}
	ext := Extension(path)
	if !containsFold(o.AudioFileExtensions, ext) {
		return nil
	}
	p := ParseAudioBookFilePath(path, o)
	return &AudioBookFileInfo{Path: path, Container: strings.TrimLeft(ext, "."), ChapterNumber: p.ChapterNumber, PartNumber: p.PartNumber}
}

// AudioBookInfo is Emby.Naming.AudioBook.AudioBookInfo.
type AudioBookInfo struct {
	Name              string
	Year              *int
	Files             []*AudioBookFileInfo
	Extras            []*AudioBookFileInfo
	AlternateVersions []*AudioBookFileInfo
}

// ResolveAudioBookList is AudioBookListResolver.Resolve.
func ResolveAudioBookList(files []FileSystemMetadata, o *NamingOptions) []*AudioBookInfo {
	var infos []*AudioBookFileInfo
	for _, f := range files {
		if r := ResolveAudioBookFile(f.FullName, o); r != nil {
			infos = append(infos, r)
		}
	}
	var out []*AudioBookInfo
	for _, stack := range ResolveAudioBookStacks(infos) {
		var stackFiles []*AudioBookFileInfo
		for _, p := range stack.Files {
			if r := ResolveAudioBookFile(p, o); r != nil {
				stackFiles = append(stackFiles, r)
			}
		}
		sort.SliceStable(stackFiles, func(i, j int) bool { return stackFiles[i].CompareTo(stackFiles[j]) < 0 })
		nameRes := ParseAudioBookName(stack.Name, o)
		files, extras, alts := findExtraAndAlternativeFiles(stackFiles, nameRes)
		out = append(out, &AudioBookInfo{Name: nameRes.Name, Year: nameRes.Year, Files: files, Extras: extras, AlternateVersions: alts})
	}
	return out
}

func sortByContainerPath(list []*AudioBookFileInfo) []*AudioBookFileInfo {
	out := append([]*AudioBookFileInfo(nil), list...)
	sort.SliceStable(out, func(i, j int) bool {
		if c := compareOrdinalCulture(out[i].Container, out[j].Container); c != 0 {
			return c < 0
		}
		return compareOrdinalCulture(out[i].Path, out[j].Path) < 0
	})
	return out
}

func except(list, remove []*AudioBookFileInfo) []*AudioBookFileInfo {
	var out []*AudioBookFileInfo
	seen := map[*AudioBookFileInfo]bool{}
	for _, r := range remove {
		seen[r] = true
	}
	for _, f := range list {
		if !seen[f] {
			seen[f] = true // Except also removes duplicates.
			out = append(out, f)
		}
	}
	return out
}

func containsIgnoreCase(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

func findExtraAndAlternativeFiles(stackFiles []*AudioBookFileInfo, nameRes AudioBookNameParserResult) ([]*AudioBookFileInfo, []*AudioBookFileInfo, []*AudioBookFileInfo) {
	var extras, alternatives []*AudioBookFileInfo
	haveChaptersOrPages := false
	for _, f := range stackFiles {
		if f.ChapterNumber != nil || f.PartNumber != nil {
			haveChaptersOrPages = true
		}
	}
	type key struct {
		ch, pt     int
		hasC, hasP bool
	}
	mk := func(f *AudioBookFileInfo) key {
		k := key{}
		if f.ChapterNumber != nil {
			k.ch, k.hasC = *f.ChapterNumber, true
		}
		if f.PartNumber != nil {
			k.pt, k.hasP = *f.PartNumber, true
		}
		return k
	}
	var keys []key
	groups := map[key][]*AudioBookFileInfo{}
	for _, f := range stackFiles {
		k := mk(f)
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], f)
	}
	nameWithDots := strings.ReplaceAll(nameRes.Name, " ", ".")
	for _, k := range keys {
		group := groups[k]
		if !k.hasC && !k.hasP {
			if len(group) > 1 || haveChaptersOrPages {
				var ex, alt []*AudioBookFileInfo
				for _, f := range group {
					name := FileNameWithoutExtension(f.Path)
					if strings.EqualFold(name, "audiobook") || containsIgnoreCase(name, nameRes.Name) || containsIgnoreCase(name, nameWithDots) {
						alt = append(alt, f)
					} else {
						ex = append(ex, f)
					}
				}
				if ex != nil {
					extra := sortByContainerPath(ex)
					stackFiles = except(stackFiles, extra)
					extras = append(extras, extra...)
				}
				if alt != nil {
					alts := sortByContainerPath(alt)
					main := findMainAudioBookFile(alts, nameRes.Name)
					for i, a := range alts {
						if a == main {
							alts = append(alts[:i:i], alts[i+1:]...)
							break
						}
					}
					stackFiles = except(stackFiles, alts)
					alternatives = append(alternatives, alts...)
				}
			}
		} else if len(group) > 1 {
			alts := sortByContainerPath(group)[1:]
			stackFiles = except(stackFiles, alts)
			alternatives = append(alternatives, alts...)
		}
	}
	return stackFiles, extras, alternatives
}

func findMainAudioBookFile(files []*AudioBookFileInfo, name string) *AudioBookFileInfo {
	for _, f := range files {
		if strings.EqualFold(FileNameWithoutExtension(f.Path), name) {
			return f
		}
	}
	for _, f := range files {
		if strings.EqualFold(FileNameWithoutExtension(f.Path), "audiobook") {
			return f
		}
	}
	return sortByContainerPath(files)[0]
}
