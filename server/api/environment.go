// Port of Jellyfin.Api/Controllers/EnvironmentController.cs on top of the
// owner-approved media folders (wasmserver.FS): drives are the roots.
package api

import (
	"sort"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
)

// FileSystemEntryInfo ports MediaBrowser.Model/IO/FileSystemEntryInfo.cs.
type FileSystemEntryInfo struct {
	Name string `json:"Name"`
	Path string `json:"Path"`
	Type string `json:"Type"` // File, Directory, NetworkComputer, NetworkShare
}

func init() {
	jf.Route("GET", "/Environment/DirectoryContents", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		path := c.Query("path")
		if path == "" {
			return nil, jf.BadRequest("path is required")
		}
		if strings.HasPrefix(path, `\\`) && strings.LastIndex(path, `\`) == 1 {
			return jf.JSON([]FileSystemEntryInfo{})
		}
		files, dirs := c.QueryBool("includeFiles"), c.QueryBool("includeDirectories")
		incF, incD := files != nil && *files, dirs != nil && *dirs
		entries, err := wasmserver.FS.List(path)
		if err != nil {
			return nil, err
		}
		out := []FileSystemEntryInfo{}
		for _, e := range entries {
			if (e.IsDir && incD) || (!e.IsDir && incF) {
				t := "File"
				if e.IsDir {
					t = "Directory"
				}
				out = append(out, FileSystemEntryInfo{Name: e.Name, Path: e.Path, Type: t})
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
		return jf.JSON(out)
	})
	jf.Route("POST", "/Environment/ValidatePath", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var dto struct {
			ValidateWritable bool
			Path             *string
			IsFile           *bool
		}
		if err := c.Bind(&dto); err != nil {
			return nil, err
		}
		if dto.Path == nil {
			return nil, jf.NotFound("Path")
		}
		info, err := wasmserver.FS.Stat(*dto.Path)
		if err != nil || info == nil {
			return nil, jf.NotFound("")
		}
		if dto.IsFile != nil && *dto.IsFile == info.IsDir {
			return nil, jf.NotFound("")
		}
		if dto.IsFile == nil && dto.ValidateWritable {
			return nil, jf.BadRequest("Media folders are read-only.")
		}
		return jf.NoContent()
	})
	jf.Route("GET", "/Environment/NetworkShares", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON([]FileSystemEntryInfo{})
	})
	jf.Route("GET", "/Environment/Drives", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		roots, err := wasmserver.FS.Roots()
		if err != nil {
			return nil, err
		}
		out := []FileSystemEntryInfo{}
		for _, r := range roots {
			name := r.Name
			if name == "" {
				name = r.Path
			}
			out = append(out, FileSystemEntryInfo{Name: name, Path: r.Path, Type: "Directory"})
		}
		return jf.JSON(out)
	})
	jf.Route("GET", "/Environment/ParentPath", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		p := ParentPath(c.Query("path"))
		if p == nil {
			return jf.NoContent()
		}
		return jf.JSON(*p)
	})
	jf.Route("GET", "/Environment/DefaultDirectoryBrowser", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(map[string]any{})
	})
}

// ParentPath is Path.GetDirectoryName plus the UNC handling; it accepts
// both / and \ separators. Roots return nil.
func ParentPath(path string) *string {
	if path == "" {
		return nil
	}
	sep := "/"
	if strings.Contains(path, `\`) && !strings.Contains(path, "/") {
		sep = `\`
	}
	trimmed := strings.TrimRight(path, sep)
	if trimmed == "" {
		return nil
	}
	i := strings.LastIndex(trimmed, sep)
	if i < 0 {
		return nil
	}
	parent := trimmed[:i]
	if sep == `\` && strings.HasPrefix(path, `\\`) {
		if strings.Trim(parent, `\`) == "" {
			return nil
		}
		return &parent
	}
	if parent == "" {
		if trimmed == path && sep == "/" {
			root := "/"
			return &root
		}
		return nil
	}
	if sep == `\` && len(parent) == 2 && parent[1] == ':' {
		parent += `\`
	}
	return &parent
}
