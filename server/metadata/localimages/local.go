// Package localimages finds artwork next to media (poster.jpg, fanart.jpg,
// <name>-thumb.jpg, season01-poster.jpg, extrafanart/…).
//
// Port of MediaBrowser.LocalMetadata/Images/LocalImageProvider.cs and
// EpisodeLocalImageProvider.cs. It works on directory listings supplied by
// the caller (wasmserver.FS.List), so it stays pure and testable.
package localimages

import (
	"fmt"
	"sort"
	"strings"

	"github.com/amitbet/jellyfin-server/server/naming"
)

// SupportedImageExtensions is BaseItem.SupportedImageExtensions.
var SupportedImageExtensions = []string{".png", ".jpg", ".jpeg", ".webp", ".tbn", ".gif", ".svg"}

// File is one directory entry (FileSystemMetadata).
type File struct {
	Path        string
	IsDirectory bool
	Size        int64
	MtimeMs     int64
}

// Image is a LocalImageInfo.
type Image struct {
	File File
	Type string // ImageType name
}

// Item describes the item the images are for.
type Item struct {
	Kind            string // BaseItemKind name
	Path            string
	IsFolder        bool // the item's Path is a folder
	IsInMixedFolder bool
	IndexNumber     *int   // seasons
	Name            string // seasons
}

// Lister lists a directory (DirectoryService.GetFileSystemEntries).
type Lister func(path string) []File

func extIndex(p string) int {
	e := strings.ToLower(naming.Extension(p))
	for i, x := range SupportedImageExtensions {
		if x == e {
			return i
		}
	}
	return -1
}

// IsImageFile reports whether the path has a supported image extension.
func IsImageFile(p string) bool { return extIndex(p) >= 0 }

// containingFolderPath is BaseItem.ContainingFolderPath.
func containingFolderPath(it Item) string {
	if it.IsFolder {
		return it.Path
	}
	return naming.DirectoryName(it.Path)
}

// getFiles is LocalImageProvider.GetFiles.
func getFiles(entries []File, includeDirectories bool) []File {
	var out []File
	for _, f := range entries {
		if (includeDirectories && f.IsDirectory) || (!f.IsDirectory && extIndex(f.Path) >= 0) {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return extIndex(out[i].Path) < extIndex(out[j].Path) })
	return out
}

// Supports is LocalImageProvider.Supports (for items with local metadata).
func Supports(kind string) bool {
	switch kind {
	case "Episode", "Audio", "Photo":
		return false
	}
	return true
}

// GetImages is LocalImageProvider.GetImages(item, directoryService).
// seriesPath is the parent series folder for seasons ("" otherwise).
func GetImages(it Item, list Lister, seriesPath string) []Image {
	if it.Kind == "Episode" {
		return GetEpisodeImages(it, list)
	}
	files := getFiles(list(containingFolderPath(it)), true)
	var images []Image
	if it.Kind == "Season" && seriesPath != "" {
		images = seasonImagesFromSeriesFolder(it, getFiles(list(seriesPath), false), images)
	}
	return populate(it, files, images, list)
}

func fileNameWithoutExtension(it Item) string {
	if it.Path == "" {
		return ""
	}
	return naming.FileNameWithoutExtension(it.Path)
}

func populate(it Item, files []File, images []Image, list Lister) []Image {
	prefix := fileNameWithoutExtension(it) + "-"
	mixed := it.IsInMixedFolder
	images = populatePrimary(it, files, images, prefix, mixed)
	isEpisode := it.Kind == "Episode"
	isSong := it.Kind == "Audio"
	isPerson := it.Kind == "Person"
	var added bool
	if !isEpisode && !isSong && !isPerson {
		if images, added = addImage2(files, images, "logo", prefix, mixed, "Logo"); !added {
			images, _ = addImage2(files, images, "clearlogo", prefix, mixed, "Logo")
		}
		images, _ = addImage2(files, images, "clearart", prefix, mixed, "Art")
	}
	switch {
	case it.Kind == "MusicAlbum":
		if images, added = addImage2(files, images, "cdart", prefix, mixed, "Disc"); !added {
			images, _ = addImage2(files, images, "disc", prefix, mixed, "Disc")
		}
	case isVideoKind(it.Kind) || it.Kind == "BoxSet":
		images, added = addImage2(files, images, "disc", prefix, mixed, "Disc")
		if !added {
			images, added = addImage2(files, images, "cdart", prefix, mixed, "Disc")
		}
		if !added {
			images, _ = addImage2(files, images, "discart", prefix, mixed, "Disc")
		}
	}
	if !isEpisode && !isSong && !isPerson {
		images, _ = addImage2(files, images, "banner", prefix, mixed, "Banner")
		if images, added = addImage2(files, images, "landscape", prefix, mixed, "Thumb"); !added {
			images, _ = addImage2(files, images, "thumb", prefix, mixed, "Thumb")
		}
		images = populateBackdrops(it, files, images, prefix, mixed, list)
	}
	return images
}

func isVideoKind(k string) bool {
	switch k {
	case "Movie", "Video", "Episode", "MusicVideo", "Trailer":
		return true
	}
	return false
}

var (
	commonNames = []string{"poster", "folder", "cover", "default"}
	musicNames  = []string{"folder", "poster", "cover", "jacket", "default", "albumart"}
	personNames = []string{"folder", "poster"}
	seriesNames = []string{"poster", "folder", "cover", "default", "show"}
	videoNames  = []string{"poster", "folder", "cover", "default", "movie"}
)

func populatePrimary(it Item, files []File, images []Image, prefix string, mixed bool) []Image {
	var names []string
	switch {
	case it.Kind == "MusicAlbum" || it.Kind == "MusicArtist" || it.Kind == "PhotoAlbum":
		names = musicNames
	case it.Kind == "Person":
		names = personNames
	case it.Kind == "Series":
		names = seriesNames
	case isVideoKind(it.Kind) && it.Kind != "Episode":
		names = videoNames
	default:
		names = commonNames
	}
	var ok bool
	if fn := fileNameWithoutExtension(it); fn != "" {
		if images, ok = addImage(files, images, fn, "Primary", ""); ok {
			return images
		}
	}
	for _, n := range names {
		if images, ok = addImage(files, images, n, "Primary", prefix); ok {
			return images
		}
	}
	if !mixed {
		for _, n := range names {
			if images, ok = addImage(files, images, n, "Primary", ""); ok {
				return images
			}
		}
	}
	return images
}

func populateBackdrops(it Item, files []File, images []Image, prefix string, mixed bool, list Lister) []Image {
	if it.Path != "" {
		if name := fileNameWithoutExtension(it); name != "" {
			images, _ = addImage(files, images, name+"-fanart", "Backdrop", prefix)
			if !mixed {
				images, _ = addImage(files, images, name+"-fanart", "Backdrop", "")
			}
		}
	}
	images = populateBackdropSeries(files, images, prefix, "fanart", "fanart-", mixed)
	images = populateBackdropSeries(files, images, prefix, "background", "background-", mixed)
	images = populateBackdropSeries(files, images, prefix, "art", "art-", mixed)
	for _, f := range files {
		if f.IsDirectory && strings.EqualFold(naming.FileName(f.Path), "extrafanart") {
			for _, x := range list(f.Path) {
				if !x.IsDirectory && x.Size > 0 && IsImageFile(x.Path) {
					images = append(images, Image{File: x, Type: "Backdrop"})
				}
			}
			break
		}
	}
	return populateBackdropSeries(files, images, prefix, "backdrop", "backdrop", mixed)
}

func populateBackdropSeries(files []File, images []Image, prefix, first, subsequent string, mixed bool) []Image {
	images, _ = addImage(files, images, prefix+first, "Backdrop", "")
	unfound := 0
	for i := 1; i <= 20; i++ {
		var found bool
		if images, found = addImage(files, images, fmt.Sprintf("%s%s%d", prefix, subsequent, i), "Backdrop", ""); !found {
			if unfound++; unfound >= 3 {
				break
			}
		}
	}
	if !mixed {
		images, _ = addImage(files, images, first, "Backdrop", "")
		unfound = 0
		for i := 1; i <= 20; i++ {
			var found bool
			if images, found = addImage(files, images, fmt.Sprintf("%s%d", subsequent, i), "Backdrop", ""); !found {
				if unfound++; unfound >= 3 {
					break
				}
			}
		}
	}
	return images
}

func seasonImagesFromSeriesFolder(season Item, seriesFiles []File, images []Image) []Image {
	if season.IndexNumber == nil {
		return images
	}
	prefix := strings.ToLower(strings.ReplaceAll(season.Name, " ", ""))
	prefixes := []string{prefix}
	marker := fmt.Sprintf("%02d", *season.IndexNumber)
	if *season.IndexNumber == 0 {
		marker = "-specials"
	}
	if !strings.EqualFold(prefix, marker) {
		prefixes = append(prefixes, "season"+marker)
	}
	for _, p := range prefixes {
		images, _ = addImage(seriesFiles, images, p+"-poster", "Primary", "")
		images, _ = addImage(seriesFiles, images, p+"-fanart", "Backdrop", "")
		images, _ = addImage(seriesFiles, images, p+"-banner", "Banner", "")
		images, _ = addImage(seriesFiles, images, p+"-landscape", "Thumb", "")
	}
	return images
}

func addImage2(files []File, images []Image, name, prefix string, mixed bool, typ string) ([]Image, bool) {
	images, added := addImage(files, images, name, typ, prefix)
	if !mixed {
		var ok bool
		if images, ok = addImage(files, images, name, typ, ""); ok {
			added = true
		}
	}
	return images, added
}

func addImage(files []File, images []Image, name, typ, prefix string) ([]Image, bool) {
	f := getImage(files, name, prefix)
	if f == nil {
		return images, false
	}
	return append(images, Image{File: *f, Type: typ}), true
}

func getImage(files []File, name, prefix string) *File {
	n := len(name) + len(prefix)
	for i := range files {
		f := &files[i]
		if f.IsDirectory || f.Size <= 0 {
			continue
		}
		fn := naming.FileNameWithoutExtension(f.Path)
		if len(fn) == n && hasPrefixFold(fn, prefix) && hasSuffixFold(fn, name) {
			return f
		}
	}
	return nil
}

func hasPrefixFold(s, p string) bool { return len(s) >= len(p) && strings.EqualFold(s[:len(p)], p) }
func hasSuffixFold(s, p string) bool {
	return len(s) >= len(p) && strings.EqualFold(s[len(s)-len(p):], p)
}

// GetEpisodeImages is EpisodeLocalImageProvider.GetImages.
func GetEpisodeImages(it Item, list Lister) []Image {
	parent := naming.DirectoryName(it.Path)
	if parent == "" {
		return nil
	}
	entries := list(parent)
	name := naming.FileNameWithoutExtension(it.Path)
	images := episodeImagesFromFolder(name, entries)
	for _, d := range entries {
		if d.IsDirectory && naming.FileName(d.Path) == "metadata" {
			images = append(images, episodeImagesFromFolder(name, list(d.Path))...)
			break
		}
	}
	return images
}

func episodeImagesFromFolder(name string, entries []File) []Image {
	var out []Image
	thumb := name + "-thumb"
	for _, f := range entries {
		if f.IsDirectory || !IsImageFile(f.Path) {
			continue
		}
		cur := naming.FileNameWithoutExtension(f.Path)
		if strings.EqualFold(name, cur) || strings.EqualFold(cur, thumb) {
			out = append(out, Image{File: f, Type: "Primary"})
		}
	}
	return out
}

// Merge applies ItemImageProvider.MergeImages semantics for a fresh item:
// one image per single-image type (the first found), all backdrops.
func Merge(images []Image) []Image {
	var out []Image
	seen := map[string]bool{}
	for _, im := range images {
		if im.Type == "Backdrop" || im.Type == "Screenshot" {
			dup := false
			for _, o := range out {
				if o.File.Path == im.File.Path {
					dup = true
				}
			}
			if !dup {
				out = append(out, im)
			}
			continue
		}
		if seen[im.Type] {
			continue
		}
		seen[im.Type] = true
		out = append(out, im)
	}
	return out
}
