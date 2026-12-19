// Port of the System.IO.Path helpers that Emby.Naming relies on.
//
// Paths use '/' as the separator (.NET on Unix). When a path looks like a
// Windows path (drive letter or UNC prefix) '\' is a separator too, so a
// Windows-hosted agent's absolute paths parse the same way Jellyfin does on
// Windows.
package naming

import "strings"

func isWindowsPath(p string) bool {
	if len(p) >= 2 && p[1] == ':' && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) {
		return true
	}
	return strings.HasPrefix(p, `\\`)
}

func lastSep(p string) int {
	i := strings.LastIndexByte(p, '/')
	if isWindowsPath(p) {
		if j := strings.LastIndexByte(p, '\\'); j > i {
			i = j
		}
	}
	return i
}

// IsSeparator reports whether c separates path components for path p.
func IsSeparator(p string, c byte) bool {
	return c == '/' || (c == '\\' && isWindowsPath(p))
}

// FileName is Path.GetFileName.
func FileName(p string) string {
	return p[lastSep(p)+1:]
}

// Extension is Path.GetExtension (".ext" or "").
func Extension(p string) string {
	name := FileName(p)
	i := strings.LastIndexByte(name, '.')
	if i < 0 || i == len(name)-1 {
		return ""
	}
	return name[i:]
}

// FileNameWithoutExtension is Path.GetFileNameWithoutExtension.
func FileNameWithoutExtension(p string) string {
	name := FileName(p)
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[:i]
	}
	return name
}

// DirectoryName is Path.GetDirectoryName ("" when there is none).
func DirectoryName(p string) string {
	i := lastSep(p)
	if i < 0 {
		return ""
	}
	dir := p[:i]
	// Root: "/" -> no parent; "/a" -> "/".
	if dir == "" {
		if len(p) == 1 {
			return ""
		}
		return p[:1]
	}
	if isWindowsPath(p) && len(dir) == 2 && dir[1] == ':' {
		if len(p) == 3 {
			return ""
		}
		return p[:3]
	}
	// Collapse repeated separators like .NET's normalization.
	for len(dir) > 1 && IsSeparator(p, dir[len(dir)-1]) {
		dir = dir[:len(dir)-1]
	}
	return dir
}

// JoinPath is Path.Combine for two parts.
func JoinPath(dir, name string) string {
	if dir == "" {
		return name
	}
	if IsSeparator(dir, dir[len(dir)-1]) {
		return dir + name
	}
	if isWindowsPath(dir) && !strings.Contains(dir, "/") {
		return dir + `\` + name
	}
	return dir + "/" + name
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

func trimEndChars(s string, chars string) string {
	return strings.TrimRight(s, chars)
}
