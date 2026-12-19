// Port of the item resolvers in Emby.Server.Implementations/Library/Resolvers
// (BaseVideoResolver, Movies/MovieResolver, Movies/BoxSetResolver,
// TV/SeriesResolver, TV/SeasonResolver, TV/EpisodeResolver,
// Audio/AudioResolver, Audio/MusicAlbumResolver, Audio/MusicArtistResolver,
// Books/BookResolver, PhotoResolver, PhotoAlbumResolver, PlaylistResolver,
// ExtraResolver, FolderResolver), the resolution pipeline of
// LibraryManager (ResolvePath, ResolvePaths, ResolveFileList, ResolveItem,
// FindExtras), ResolverHelper.SetInitialItemValues and the ignore rules
// (CoreResolutionIgnoreRule, IgnorePatterns, DotIgnoreIgnoreRule).
//
// The resolvers work on directory listings (Entry) from a Lister, so the
// same code runs against wasmserver.FS and against fakes in tests.
package scan

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
	"github.com/amitbet/jellyfin-server/server/naming"
)

// Entry is a FileSystemMetadata.
type Entry struct {
	Path    string
	IsDir   bool
	Size    int64
	MtimeMs int64
	CtimeMs int64
}

// Name is FileSystemMetadata.Name.
func (e Entry) Name() string { return naming.FileName(e.Path) }

// Lister returns a directory's entries (DirectoryService.GetFileSystemEntries).
type Lister func(path string) ([]Entry, error)

// Parent is the folder being resolved into (ItemResolveArgs.Parent and its
// ancestry as far as the resolvers look).
type Parent struct {
	Item        *library.Item
	Ancestors   []string // kinds of the ancestors above Item (nearest first)
	IsRoot      bool     // AggregateFolder
	IsTopParent bool     // a library path folder
	SeriesItem  *library.Item
	SeasonItem  *library.Item
}

// kinds returns Item's kind plus its ancestors.
func (p *Parent) hasParent(kind string) bool {
	if p == nil || p.Item == nil {
		return false
	}
	if p.Item.Kind == kind {
		return true
	}
	for _, k := range p.Ancestors {
		if k == kind {
			return true
		}
	}
	return false
}

// Resolver holds the context of one library scan.
type Resolver struct {
	CollectionType string // "" = mixed content (null)
	Options        *model.LibraryOptions
	Naming         *naming.NamingOptions
	List           Lister
	Now            func() time.Time
	// SeasonName formats "Season {0}" (localization NameSeasonNumber).
	SeasonName func(n int) string
	cache      map[string][]Entry
}

// NewResolver creates a resolver for a library.
func NewResolver(collectionType string, opts *model.LibraryOptions, list Lister) *Resolver {
	if opts == nil {
		opts = model.NewLibraryOptions()
	}
	r := &Resolver{CollectionType: collectionType, Options: opts, Naming: naming.DefaultOptions(), Now: func() time.Time { return time.Now().UTC() }}
	r.SeasonName = func(n int) string { return fmt.Sprintf("Season %d", n) }
	r.cache = map[string][]Entry{}
	r.List = func(path string) ([]Entry, error) {
		if e, ok := r.cache[path]; ok {
			return e, nil
		}
		e, err := list(path)
		if err != nil {
			return nil, err
		}
		r.cache[path] = e
		return e, nil
	}
	return r
}

func (r *Resolver) entries(path string) []Entry {
	e, _ := r.List(path)
	return e
}

// ---- ignore rules ----

var (
	ignoreAnySegment = map[string]bool{
		"metadata": true, "ps3_update": true, "ps3_vprm": true, "extrafanart": true, "extrathumbs": true, ".actors": true,
		".wd_tv": true, "lost+found": true, "subs": true, ".snapshots": true, ".snapshot": true, "temprec": true, "tempsbe": true,
		"eadir": true, "@eadir": true, "#recycle": true, "@recycle": true, ".@__thumb": true, "$recycle.bin": true,
		"system volume information": true, ".grab": true, ".zfs": true,
	}
	sampleFileRe = regexp.MustCompile(`(?i)^(.*\.)?sample\.[^/\\]{1,5}$`)
)

// ShouldIgnorePath is IgnorePatterns.ShouldIgnore for one path, checking
// the segments below the library root.
func ShouldIgnorePath(path, root string) bool {
	rel := path
	if root != "" && strings.HasPrefix(strings.ToLower(path), strings.ToLower(root)) {
		rel = path[len(root):]
	}
	segs := strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' })
	if len(segs) == 0 {
		return false
	}
	for i, s := range segs {
		ls := strings.ToLower(s)
		if ignoreAnySegment[ls] || strings.HasSuffix(ls, ".trickplay") {
			return true
		}
		if i == len(segs)-2 && ls == "sample" {
			return true // **/sample/*
		}
	}
	last := strings.ToLower(segs[len(segs)-1])
	switch {
	case last == "small.jpg", last == "albumart.jpg", last == "thumbs.db":
		return true
	case strings.HasPrefix(last, "."):
		return true
	case strings.HasSuffix(last, ".bts"), strings.HasSuffix(last, ".sync"):
		return true
	case sampleFileRe.MatchString(last):
		return true
	}
	return false
}

// ignore is CoreResolutionIgnoreRule + IgnorePatterns + DotIgnoreIgnoreRule.
func (r *Resolver) ignore(e Entry, parent *Parent, root string) bool {
	if ShouldIgnorePath(e.Path, root) {
		return true
	}
	if r.dotIgnored(e, root) {
		return true
	}
	if e.IsDir && parent != nil && (parent.IsRoot || parent.IsTopParent) {
		return false
	}
	if parent == nil {
		return false
	}
	if e.IsDir {
		_, isExtra := r.Naming.AllExtrasTypesFolderNames[strings.ToLower(e.Name())]
		return isExtra && parent.Item != nil && parent.Item.Kind != model.KindUserRootFolder
	}
	return naming.FileNameWithoutExtension(e.Name()) == "theme" && naming.IsAudioFile(e.Name(), r.Naming)
}

// dotIgnored implements the .ignore file rule: an empty .ignore in the
// entry's directory (or the entry's own folder) ignores it; a non-empty
// file's lines are matched as name globs.
func (r *Resolver) dotIgnored(e Entry, root string) bool {
	dir := naming.DirectoryName(e.Path)
	if e.IsDir {
		dir = e.Path
	}
	for d := dir; d != "" && len(d) >= len(root); d = naming.DirectoryName(d) {
		for _, x := range r.entries(d) {
			if !x.IsDir && x.Name() == ".ignore" {
				if x.Size == 0 {
					return true
				}
				return true // rules files are treated as "ignore all" (gitignore rules not ported)
			}
		}
		if d == root || naming.DirectoryName(d) == d {
			break
		}
	}
	return false
}

// actualChildren is ItemResolveArgs.GetActualFileSystemChildren.
func (r *Resolver) actualChildren(path string, root string) []Entry {
	var out []Entry
	for _, e := range r.entries(path) {
		if !ShouldIgnorePath(e.Path, root) {
			out = append(out, e)
		}
	}
	return out
}

func containsEntryByName(children []Entry, name string) bool {
	for _, c := range children {
		if strings.EqualFold(c.Name(), name) {
			return true
		}
	}
	return false
}

// ---- resolution pipeline ----

// ResolveChildren is LibraryManager.ResolvePaths for a folder's entries.
func (r *Resolver) ResolveChildren(parent *Parent, entries []Entry, root string) []*library.Item {
	var list []Entry
	for _, e := range entries {
		if !r.ignore(e, parent, root) {
			list = append(list, e)
		}
	}
	if parent != nil && parent.Item != nil {
		for _, multi := range []func(*Parent, []Entry, string) ([]*library.Item, []Entry, bool){r.movieResolveMultiple, r.audioResolveMultiple} {
			items, extra, ok := multi(parent, list, root)
			if ok && len(items) > 0 {
				var out []*library.Item
				for _, it := range items {
					if r.setInitialValues(it, parent, nil) {
						out = append(out, it)
					}
				}
				return append(out, r.resolveFileList(extra, parent, root)...)
			}
		}
	}
	return r.resolveFileList(list, parent, root)
}

func (r *Resolver) resolveFileList(list []Entry, parent *Parent, root string) []*library.Item {
	var out []*library.Item
	for _, e := range list {
		if it := r.ResolvePath(e, parent, root); it != nil {
			out = append(out, it)
		}
	}
	return out
}

// args is ItemResolveArgs.
type args struct {
	e        Entry
	parent   *Parent
	children []Entry // directories only
	root     string
}

func (a *args) path() string { return a.e.Path }

// ResolvePath is LibraryManager.ResolvePath + ResolveItem.
func (r *Resolver) ResolvePath(e Entry, parent *Parent, root string) *library.Item {
	if r.ignore(e, parent, root) {
		return nil
	}
	a := &args{e: e, parent: parent, root: root}
	if e.IsDir {
		a.children = r.actualChildren(e.Path, root)
	}
	resolvers := []func(*args) *library.Item{
		r.resolvePlaylist, r.resolveBoxSet, r.resolveBook, r.resolveSeason, r.resolveEpisode, r.resolvePhoto,
		r.resolveSeries, r.resolveMusicArtist, r.resolvePhotoAlbum,
		r.resolveMusicAlbum,
		r.resolveMovie,
		r.resolveAudio,
		r.resolveFolder,
	}
	for _, res := range resolvers {
		if it := res(a); it != nil {
			if it.Path == "" {
				it.Path = e.Path
			}
			r.setInitialValues(it, parent, &e)
			return it
		}
	}
	return nil
}

// setInitialValues is ResolverHelper.SetInitialItemValues.
func (r *Resolver) setInitialValues(it *library.Item, parent *Parent, info *Entry) bool {
	if it.Path == "" {
		return false
	}
	if parent != nil && parent.Item != nil && it.ParentID == "" {
		it.ParentID = parent.Item.ID
	}
	it.ID = library.NewItemID(it.Path, it.Kind)
	it.IsLocked = strings.Contains(strings.ToLower(it.Path), "[dontfetchmeta]") || (parent != nil && parent.Item != nil && parent.Item.IsLocked)
	var fi *Entry
	if info != nil && info.Path == it.Path {
		fi = info
	} else {
		fi = r.lookup(it.Path)
		if fi == nil {
			return info != nil
		}
	}
	if it.Name == "" {
		if fi.IsDir {
			it.Name = fi.Name()
		} else {
			it.Name = naming.FileNameWithoutExtension(fi.Name())
		}
	}
	r.setDates(it, fi)
	return true
}

func (r *Resolver) lookup(path string) *Entry {
	for _, e := range r.entries(naming.DirectoryName(path)) {
		if e.Path == path {
			e := e
			return &e
		}
	}
	return nil
}

// setDates is ResolverHelper.SetDateCreated (UseFileCreationTimeForDateAdded
// defaults to true).
func (r *Resolver) setDates(it *library.Item, fi *Entry) {
	created := r.Now()
	if fi.CtimeMs > 0 {
		created = time.UnixMilli(fi.CtimeMs).UTC()
	} else if fi.MtimeMs > 0 {
		created = time.UnixMilli(fi.MtimeMs).UTC()
	}
	it.DateCreated = &created
	if !fi.IsDir {
		sz := fi.Size
		it.Size = &sz
	}
	if fi.MtimeMs > 0 {
		m := time.UnixMilli(fi.MtimeMs).UTC()
		it.DateModified = &m
	}
}

// ---- videos (BaseVideoResolver) ----

func (r *Resolver) isDvdDirectory(path, name string) bool {
	if !strings.EqualFold(name, "video_ts") {
		return false
	}
	for _, f := range r.entries(path) {
		if !f.IsDir && strings.EqualFold(naming.Extension(f.Path), ".vob") {
			return true
		}
	}
	return false
}

func isDvdFile(name string) bool         { return strings.EqualFold(name, "video_ts.ifo") }
func isBluRayDirectory(name string) bool { return strings.EqualFold(name, "bdmv") }

func set3DFormat(it *library.Item, is3D bool, format string) {
	if !is3D {
		return
	}
	switch strings.ToLower(format) {
	case "fsbs":
		it.Data.Video3DFormat = "FullSideBySide"
	case "ftab":
		it.Data.Video3DFormat = "FullTopAndBottom"
	case "hsbs", "sbs", "sbs3d":
		it.Data.Video3DFormat = "HalfSideBySide"
	case "htab", "tab":
		it.Data.Video3DFormat = "HalfTopAndBottom"
	case "mvc":
		it.Data.Video3DFormat = "MVC"
	}
}

func (r *Resolver) set3DFromPath(it *library.Item) {
	is3D, f := naming.Format3D(it.Path, r.Naming)
	set3DFormat(it, is3D, f)
}

// setVideoType is BaseVideoResolver.SetVideoType (+ SetIsoType by name).
func setVideoType(it *library.Item, vi *naming.VideoFileInfo) {
	ext := strings.ToLower(naming.Extension(it.Path))
	it.Data.VideoType = "VideoFile"
	if ext == ".iso" || ext == ".img" {
		it.Data.VideoType = "Iso"
	}
	if ext == ".strm" {
		setExtra(it, "IsShortcut", "true")
	}
	it.Data.IsPlaceHolder = vi.IsStub
	if vi.IsStub {
		switch strings.ToLower(vi.StubType) {
		case "dvd":
			it.Data.VideoType = "Dvd"
		case "bluray":
			it.Data.VideoType = "BluRay"
		}
	}
	setIsoType(it)
}

func setIsoType(it *library.Item) {
	if it.Data.VideoType != "Iso" {
		return
	}
	p := strings.ToLower(it.Path)
	switch {
	case strings.Contains(p, "dvd"):
		it.Data.IsoType = "Dvd"
	case strings.Contains(p, "bluray"):
		it.Data.IsoType = "BluRay"
	}
	// Reading the UDF filesystem inside the ISO is not ported.
}

func setExtra(it *library.Item, k, v string) {
	if it.Data.Extra == nil {
		it.Data.Extra = map[string]string{}
	}
	it.Data.Extra[k] = v
}

func newVideo(kind, path string) *library.Item {
	return &library.Item{Kind: kind, Path: path}
}

// resolveVideo is BaseVideoResolver.ResolveVideo.
func (r *Resolver) resolveVideo(a *args, kind string, parseName bool) *library.Item {
	var vi *naming.VideoFileInfo
	videoType := ""
	if a.e.IsDir {
		for _, child := range a.children {
			name := child.Name()
			if child.IsDir {
				if r.isDvdDirectory(child.Path, name) {
					v := newVideo(kind, a.path())
					v.Data.VideoType = "Dvd"
					r.set3DFromPath(v)
					return v
				}
				if isBluRayDirectory(name) {
					v := newVideo(kind, a.path())
					v.Data.VideoType = "BluRay"
					r.set3DFromPath(v)
					return v
				}
			} else if isDvdFile(name) {
				videoType = "Dvd"
			}
			if videoType == "" {
				continue
			}
			vi = naming.ResolveVideoDirectory(a.path(), r.Naming, parseName, "")
			break
		}
	} else {
		vi = naming.ResolveVideo(a.path(), false, r.Naming, parseName, "")
	}
	if vi == nil || (!vi.IsStub && !naming.IsVideoFile(a.path(), r.Naming)) {
		return nil
	}
	v := newVideo(kind, a.path())
	v.Name = vi.Name
	v.ProductionYear = vi.Year
	if vi.ExtraType != nil {
		v.ExtraType = vi.ExtraType.String()
	}
	if videoType != "" {
		v.Data.VideoType = videoType
	} else {
		setVideoType(v, vi)
	}
	set3DFormat(v, vi.Is3D, vi.Format3D)
	return v
}

// ---- MovieResolver ----

var movieValidCollectionTypes = map[string]bool{model.CollectionMovies: true, model.CollectionHomeVideos: true, model.CollectionMusicVideos: true, model.CollectionTvShows: true, model.CollectionPhotos: true}

var sampleWordRe = regexp.MustCompile(`(?i)\bsample\b`)

func (r *Resolver) movieInvalid(parent *Parent) bool {
	if parent != nil && parent.IsRoot {
		return true
	}
	if r.CollectionType == "" {
		return false
	}
	return !movieValidCollectionTypes[r.CollectionType]
}

func (r *Resolver) movieResolveMultiple(parent *Parent, files []Entry, root string) ([]*library.Item, []Entry, bool) {
	if r.movieInvalid(parent) {
		return nil, nil, false
	}
	switch r.CollectionType {
	case model.CollectionMusicVideos:
		return r.resolveVideos(parent, files, true, model.KindMusicVideo, false)
	case model.CollectionHomeVideos, model.CollectionPhotos:
		return r.resolveVideos(parent, files, false, model.KindVideo, false)
	case "":
		if parent == nil {
			return r.resolveVideos(parent, files, false, model.KindVideo, false)
		}
		if parent.hasParent(model.KindSeries) {
			return nil, nil, false
		}
		return r.resolveVideos(parent, files, false, model.KindMovie, true)
	case model.CollectionMovies:
		return r.resolveVideos(parent, files, true, model.KindMovie, true)
	case model.CollectionTvShows:
		return r.resolveVideos(parent, files, false, model.KindEpisode, true)
	}
	return nil, nil, false
}

func containingFolderPath(it *library.Item) string {
	if it == nil {
		return ""
	}
	if it.IsFolder {
		return it.Path
	}
	return naming.DirectoryName(it.Path)
}

// resolveVideos is MovieResolver.ResolveVideos<T>.
func (r *Resolver) resolveVideos(parent *Parent, entries []Entry, multiEditions bool, kind string, parseName bool) ([]*library.Item, []Entry, bool) {
	var files, leftOver []Entry
	hasCollectionType := r.CollectionType != ""
	for _, c := range entries {
		if !hasCollectionType && (strings.EqualFold(c.Name(), "tvshow.nfo") || strings.EqualFold(c.Name(), "season.nfo")) {
			return nil, nil, false
		}
		if c.IsDir {
			leftOver = append(leftOver, c)
		} else if !sampleWordRe.MatchString(c.Name()) {
			files = append(files, c)
		}
	}
	libraryRoot := ""
	if parent != nil {
		libraryRoot = containingFolderPath(parent.Item)
	}
	var infos []*naming.VideoFileInfo
	for _, f := range files {
		if vi := naming.ResolveVideo(f.Path, f.IsDir, r.Naming, parseName, libraryRoot); vi != nil {
			infos = append(infos, vi)
		}
	}
	resolved := naming.ResolveVideoList(infos, r.Naming, multiEditions, parseName, libraryRoot)
	if kind == model.KindEpisode {
		resolved = naming.GroupEpisodeVersions(resolved, r.Naming)
	}
	extra := leftOver
	mixed := len(resolved) > 1 || (parent != nil && parent.IsTopParent)
	var items []*library.Item
	for _, v := range resolved {
		first := v.Files[0]
		if v.ExtraType != nil {
			for _, f := range files {
				if strings.EqualFold(f.Path, first.Path) {
					extra = append(extra, f)
					break
				}
			}
			continue
		}
		it := newVideo(kind, first.Path)
		it.IsInMixedFolder = mixed
		it.ProductionYear = v.Year
		if parseName {
			it.Name = v.Name
		} else {
			it.Name = first.Name
		}
		for _, f := range v.Files[1:] {
			it.Data.AdditionalParts = append(it.Data.AdditionalParts, f.Path)
		}
		for _, a := range v.AlternateVersions {
			it.Data.LocalAlternateVersions = append(it.Data.LocalAlternateVersions, a.Path)
		}
		setVideoType(it, first)
		set3DFormat(it, first.Is3D, first.Format3D)
		setProviderIDsFromPath(it)
		items = append(items, it)
	}
	for _, f := range files {
		if !resolvedContains(resolved, f.Path) {
			extra = append(extra, f)
		}
	}
	return items, extra, true
}

func resolvedContains(list []*naming.VideoInfo, path string) bool {
	for _, v := range list {
		for _, f := range v.Files {
			if strings.EqualFold(f.Path, path) {
				return true
			}
		}
		for _, f := range v.AlternateVersions {
			if strings.EqualFold(f.Path, path) {
				return true
			}
		}
	}
	return false
}

// GetAttributeValue is Jellyfin.Extensions StringExtensions.GetAttributeValue:
// finds "[name=value]" or "[name-value]" in a file/folder name.
func GetAttributeValue(str, attribute string) string {
	lower := strings.ToLower(str)
	attr := strings.ToLower(attribute)
	i := 0
	for i < len(lower) {
		j := strings.Index(lower[i:], attr)
		if j < 0 {
			return ""
		}
		j += i
		start := j + len(attr)
		if j > 0 && (lower[j-1] == '[' || lower[j-1] == '{' || lower[j-1] == '(') && start < len(lower) && (lower[start] == '=' || lower[start] == '-') {
			start++
			end := start
			for end < len(str) && str[end] != ']' && str[end] != '}' && str[end] != ')' {
				end++
			}
			if end < len(str) && end > start {
				return str[start:end]
			}
		}
		i = j + 1
	}
	return ""
}

func setProviderID(it *library.Item, name, value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	if it.ProviderIDs == nil {
		it.ProviderIDs = map[string]string{}
	}
	it.ProviderIDs[name] = value
}

// setProviderIDsFromPath is MovieResolver.SetProviderIdsFromPath.
func setProviderIDsFromPath(it *library.Item) {
	if it.Kind != model.KindMovie && it.Kind != model.KindMusicVideo {
		return
	}
	var justName string
	if it.IsInMixedFolder {
		justName = naming.FileName(it.Path)
	} else {
		justName = naming.FileName(containingFolderPath(it))
	}
	tmdb := GetAttributeValue(justName, "tmdbid")
	if tmdb == "" && !it.IsInMixedFolder {
		tmdb = GetAttributeValue(naming.FileName(it.Path), "tmdbid")
	}
	setProviderID(it, "Tmdb", tmdb)
	if it.Path != "" {
		setProviderID(it, "Imdb", GetAttributeValue(it.Path, "imdbid"))
	}
}

// resolveMovie is MovieResolver.Resolve.
func (r *Resolver) resolveMovie(a *args) *library.Item {
	ct := r.CollectionType
	if a.e.IsDir {
		if r.movieInvalid(a.parent) {
			return nil
		}
		var movie *library.Item
		switch {
		case ct == model.CollectionMusicVideos:
			movie = r.findMovie(a, model.KindMusicVideo, false)
		case ct == model.CollectionHomeVideos:
			movie = r.findMovie(a, model.KindVideo, false)
		case ct == "":
			if a.parent == nil || a.parent.hasParent(model.KindSeries) {
				return nil
			}
			movie = r.findMovie(a, model.KindMovie, true)
		case ct == model.CollectionMovies:
			movie = r.findMovie(a, model.KindMovie, true)
		}
		if movie != nil && movie.ExtraType == "" {
			setProviderIDsFromPath(movie)
			return movie
		}
		return nil
	}
	if a.parent == nil {
		return r.resolveVideo(a, model.KindVideo, false)
	}
	if r.movieInvalid(a.parent) {
		return nil
	}
	var it *library.Item
	switch ct {
	case model.CollectionMusicVideos:
		it = r.resolveVideo(a, model.KindMusicVideo, false)
	case model.CollectionMovies:
		it = r.resolveVideo(a, model.KindMovie, true)
	case model.CollectionHomeVideos, model.CollectionPhotos:
		it = r.resolveVideo(a, model.KindVideo, false)
	case "":
		if a.parent.hasParent(model.KindSeries) {
			return nil
		}
		it = r.resolveVideo(a, model.KindVideo, false)
	}
	if it == nil || it.ExtraType != "" {
		return nil
	}
	it.IsInMixedFolder = true
	setProviderIDsFromPath(it)
	return it
}

func (r *Resolver) findMovie(a *args, kind string, parseName bool) *library.Item {
	var multiDisc, photos []Entry
	supportPhotos := r.CollectionType == model.CollectionHomeVideos && r.Options.EnablePhotos
	for _, c := range a.children {
		name := c.Name()
		if c.IsDir {
			if _, ok := r.Naming.AllExtrasTypesFolderNames[strings.ToLower(name)]; ok {
				continue
			}
			if r.isDvdDirectory(c.Path, name) {
				m := newVideo(kind, a.path())
				m.Data.VideoType = "Dvd"
				r.set3DFromPath(m)
				return m
			}
			if isBluRayDirectory(name) {
				m := newVideo(kind, a.path())
				m.Data.VideoType = "BluRay"
				r.set3DFromPath(m)
				return m
			}
			multiDisc = append(multiDisc, c)
		} else if isDvdFile(name) {
			m := newVideo(kind, a.path())
			m.Data.VideoType = "Dvd"
			r.set3DFromPath(m)
			return m
		} else if supportPhotos && isImageFile(c.Path) {
			photos = append(photos, c)
		}
	}
	items, _, _ := r.resolveVideos(a.parent, a.children, true, kind, parseName)
	isPhotos := r.CollectionType == model.CollectionHomeVideos || r.CollectionType == model.CollectionPhotos
	if !isPhotos && len(items) == 1 {
		videoPath := items[0].Path
		hasPhotos := false
		for _, p := range photos {
			if !isOwnedByResolvedMedia(videoPath, p.Name()) {
				hasPhotos = true
			}
		}
		if !hasPhotos && len(multiDisc) == 0 {
			m := items[0]
			m.IsInMixedFolder = false
			if r.CollectionType == model.CollectionMovies || r.CollectionType == "" {
				m.Name = naming.FileName(containingFolderPath(m))
			}
			return m
		}
	} else if len(items) == 0 && len(multiDisc) > 0 {
		return r.multiDiscMovie(multiDisc, kind)
	}
	return nil
}

func (r *Resolver) multiDiscMovie(folders []Entry, kind string) *library.Item {
	var types []string
	var paths []string
	for _, f := range folders {
		sub := r.entries(f.Path)
		t := ""
		for _, s := range sub {
			if s.IsDir && r.isDvdDirectory(s.Path, s.Name()) {
				t = "Dvd"
				break
			}
		}
		if t == "" {
			for _, s := range sub {
				if s.IsDir && isBluRayDirectory(s.Name()) {
					t = "BluRay"
					break
				}
			}
		}
		if t == "" {
			for _, s := range sub {
				if !s.IsDir && isDvdFile(s.Name()) {
					t = "Dvd"
					break
				}
			}
		}
		if t != "" {
			types = append(types, t)
			paths = append(paths, f.Path)
		}
	}
	sort.Strings(paths)
	for _, t := range types {
		if t != types[0] {
			return nil
		}
	}
	if len(paths) == 0 {
		return nil
	}
	stacks := naming.ResolveDirectoryStacks(paths, r.Naming)
	if len(stacks) != 1 {
		return nil
	}
	m := newVideo(kind, paths[0])
	m.Data.AdditionalParts = append([]string(nil), paths[1:]...)
	m.Data.VideoType = types[0]
	m.Name = stacks[0].Name
	setIsoType(m)
	return m
}

// ---- TV ----

func (r *Resolver) resolveSeries(a *args) *library.Item {
	if !a.e.IsDir {
		return nil
	}
	if a.parent.hasParent(model.KindSeries) || a.parent.hasParent(model.KindSeason) {
		return nil
	}
	info := naming.ResolveSeries(r.Naming, a.path())
	mk := func() *library.Item {
		s := &library.Item{Kind: model.KindSeries, Path: a.path(), Name: info.Name, IsFolder: true}
		setSeriesProviderIDsFromPath(s, a.path())
		return s
	}
	switch r.CollectionType {
	case model.CollectionTvShows:
		// args.GetConfiguredContentType() != tvshows: the library path
		// folder itself is not a series.
		if a.parent != nil && a.parent.IsRoot {
			return nil
		}
		return mk()
	case "":
		if containsEntryByName(a.children, "tvshow.nfo") {
			if a.parent != nil && a.parent.IsRoot {
				return nil
			}
			return mk()
		}
		if a.parent != nil && a.parent.IsRoot {
			return nil
		}
		if r.isSeriesFolder(a.path(), a.children) {
			return mk()
		}
	}
	return nil
}

func (r *Resolver) isSeriesFolder(path string, children []Entry) bool {
	f := false
	for _, c := range children {
		if c.IsDir {
			if naming.ParseSeasonPath(c.Path, path, false, false).SeasonNumber != nil {
				return true
			}
		} else if naming.IsVideoFile(path, r.Naming) {
			// Upstream tests the folder path here (always false for folders).
			ep := naming.ResolveEpisode(r.Naming, c.Path, false, &f, nil, nil, false)
			if ep != nil && ep.EpisodeNumber != nil {
				return true
			}
		}
	}
	return false
}

func setSeriesProviderIDsFromPath(it *library.Item, path string) {
	name := naming.FileName(path)
	for attr, prov := range map[string]string{"imdbid": "Imdb", "tvdbid": "Tvdb", "tvmazeid": "TvMaze", "tmdbid": "Tmdb", "anidbid": "AniDB", "anilistid": "AniList", "anisearchid": "AniSearch"} {
		setProviderID(it, prov, GetAttributeValue(name, attr))
	}
}

func (r *Resolver) resolveSeason(a *args) *library.Item {
	if a.parent == nil || a.parent.Item == nil || a.parent.Item.Kind != model.KindSeries || !a.e.IsDir {
		return nil
	}
	series := a.parent.Item
	res := naming.ParseSeasonPath(a.path(), containingFolderPath(series), true, true)
	season := &library.Item{Kind: model.KindSeason, IndexNumber: res.SeasonNumber, SeriesID: series.ID, SeriesName: series.Name, IsFolder: true}
	if res.IsSeasonFolder {
		season.Path = a.path()
	}
	if season.IndexNumber == nil || !res.IsSeasonFolder {
		test := `\\test\` + naming.FileName(a.path())
		ep := naming.ResolveEpisode(r.Naming, test, true, nil, nil, nil, true)
		if ep != nil && ep.EpisodeNumber != nil && ep.SeasonNumber != nil {
			return nil
		}
	}
	if season.IndexNumber != nil && season.Name == "" {
		n := *season.IndexNumber
		if n == 0 {
			season.Name = r.Options.SeasonZeroDisplayName
			if season.Name == "" {
				season.Name = "Specials"
			}
		} else {
			season.Name = r.SeasonName(n)
		}
	}
	if season.Path == "" {
		// Upstream leaves Path null and ResolveItem fills args.Path.
		season.Path = a.path()
	}
	return season
}

func (r *Resolver) resolveEpisode(a *args) *library.Item {
	p := a.parent
	if p == nil || p.Item == nil {
		return nil
	}
	if p.SeasonItem != nil || r.CollectionType == model.CollectionTvShows || p.hasParent(model.KindSeries) {
		ep := r.resolveVideo(a, model.KindEpisode, false)
		if ep == nil || ep.ExtraType != "" {
			return nil
		}
		if p.SeriesItem != nil {
			ep.SeriesID, ep.SeriesName = p.SeriesItem.ID, p.SeriesItem.Name
		}
		if p.SeasonItem != nil {
			ep.SeasonID, ep.SeasonName = p.SeasonItem.ID, p.SeasonItem.Name
		}
		if p.SeasonItem == nil && ep.ParentIndexNumber == nil && (ep.IndexNumber != nil || ep.PremiereDate != nil) {
			one := 1
			ep.ParentIndexNumber = &one
		}
		return ep
	}
	return nil
}

// ---- Audio ----

func (r *Resolver) audioResolveMultiple(parent *Parent, files []Entry, root string) ([]*library.Item, []Entry, bool) {
	if r.CollectionType == model.CollectionBooks {
		items, extra := r.resolveMultipleAudio(parent, files, true)
		return items, extra, true
	}
	return nil, nil, false
}

func (r *Resolver) resolveAudio(a *args) *library.Item {
	isBooks := r.CollectionType == model.CollectionBooks
	if a.e.IsDir {
		if !isBooks {
			return nil
		}
		items, _ := r.resolveMultipleAudio(a.parent, a.children, false)
		if len(items) != 1 {
			return nil
		}
		it := items[0]
		it.IsInMixedFolder = false
		it.Name = naming.FileName(containingFolderPath(it))
		return it
	}
	if !naming.IsAudioFile(a.path(), r.Naming) {
		return nil
	}
	ext := strings.ToLower(naming.Extension(a.path()))
	if ext == ".cue" {
		return nil
	}
	mixed := r.CollectionType == ""
	if mixed && naming.IsVideoFile(a.path(), r.Naming) {
		return nil
	}
	var it *library.Item
	if mixed || a.parent == nil || r.CollectionType == model.CollectionMusic {
		it = &library.Item{Kind: model.KindAudio}
	} else if isBooks {
		it = &library.Item{Kind: model.KindAudioBook}
	}
	if it != nil {
		if ext == ".strm" {
			setExtra(it, "IsShortcut", "true")
		}
		it.IsInMixedFolder = true
	}
	return it
}

func (r *Resolver) resolveMultipleAudio(parent *Parent, entries []Entry, parseName bool) ([]*library.Item, []Entry) {
	var files []naming.FileSystemMetadata
	var leftOver []Entry
	var fileEntries []Entry
	for _, c := range entries {
		if c.IsDir {
			leftOver = append(leftOver, c)
		} else {
			files = append(files, naming.FileSystemMetadata{FullName: c.Path})
			fileEntries = append(fileEntries, c)
		}
	}
	books := naming.ResolveAudioBookList(files, r.Naming)
	mixed := len(books) > 1 || (parent != nil && parent.IsTopParent)
	var items []*library.Item
	for _, b := range books {
		if len(b.Files) != 1 || len(b.Extras) > 0 || len(b.AlternateVersions) > 0 {
			continue
		}
		f := b.Files[0]
		it := &library.Item{Kind: model.KindAudioBook, Path: f.Path, IsInMixedFolder: mixed, ProductionYear: b.Year}
		if parseName {
			it.Name = b.Name
		} else {
			it.Name = naming.FileNameWithoutExtension(f.Path)
		}
		items = append(items, it)
	}
	extra := leftOver
	for _, f := range fileEntries {
		found := false
		for _, b := range books {
			for _, list := range [][]*naming.AudioBookFileInfo{b.Files, b.AlternateVersions, b.Extras} {
				for _, x := range list {
					if strings.EqualFold(x.Path, f.Path) {
						found = true
					}
				}
			}
		}
		if !found {
			extra = append(extra, f)
		}
	}
	return items, extra
}

func (r *Resolver) resolveMusicAlbum(a *args) *library.Item {
	if r.CollectionType != model.CollectionMusic || !a.e.IsDir {
		return nil
	}
	if a.parent.hasParent(model.KindMusicAlbum) || (a.parent != nil && a.parent.IsRoot) {
		return nil
	}
	if r.isMusicAlbumArgs(a) {
		return &library.Item{Kind: model.KindMusicAlbum, IsFolder: true}
	}
	return nil
}

func (r *Resolver) isMusicAlbumArgs(a *args) bool {
	parentName := naming.FileName(naming.DirectoryName(a.path()))
	for _, sub := range r.Naming.ArtistSubfolders {
		// Upstream compares the whole parent path (a quirk that rarely matches).
		if strings.EqualFold(naming.DirectoryName(a.path()), sub) {
			return false
		}
	}
	_ = parentName
	return r.containsMusic(a.children, true)
}

// IsMusicAlbum is MusicAlbumResolver.IsMusicAlbum(path).
func (r *Resolver) IsMusicAlbum(path string) bool { return r.containsMusic(r.entries(path), true) }

func (r *Resolver) containsMusic(list []Entry, allowSubfolders bool) bool {
	for _, e := range list {
		if !e.IsDir && naming.IsAudioFile(e.Path, r.Naming) {
			return true
		}
	}
	if !allowSubfolders {
		return false
	}
	discs := 0
	for _, e := range list {
		if !e.IsDir {
			continue
		}
		if r.containsMusic(r.entries(e.Path), false) {
			if naming.IsMultiPartAlbum(e.Path, r.Naming) {
				discs++
			} else {
				return false
			}
		}
	}
	return discs > 0
}

func (r *Resolver) resolveMusicArtist(a *args) *library.Item {
	if !a.e.IsDir || a.parent.hasParent(model.KindMusicArtist) || a.parent.hasParent(model.KindMusicAlbum) {
		return nil
	}
	if r.CollectionType != model.CollectionMusic {
		return nil
	}
	if containsEntryByName(a.children, "artist.nfo") {
		return &library.Item{Kind: model.KindMusicArtist, IsFolder: true}
	}
	if a.parent != nil && a.parent.IsRoot {
		return nil
	}
	for _, d := range a.children {
		if !d.IsDir {
			continue
		}
		for _, sub := range r.Naming.ArtistSubfolders {
			if strings.EqualFold(d.Name(), sub) {
				return &library.Item{Kind: model.KindMusicArtist, IsFolder: true}
			}
		}
		if naming.IsMultiPartAlbum(d.Path, r.Naming) {
			continue
		}
		if r.IsMusicAlbum(d.Path) {
			return &library.Item{Kind: model.KindMusicArtist, IsFolder: true}
		}
	}
	return nil
}

// ---- Books, BoxSets, Playlists, Photos, Folders ----

var bookExtensions = []string{".azw", ".azw3", ".cb7", ".cbr", ".cbt", ".cbz", ".epub", ".mobi", ".pdf"}

func hasExt(path string, list []string) bool {
	e := naming.Extension(path)
	for _, x := range list {
		if strings.EqualFold(x, e) {
			return true
		}
	}
	return false
}

func (r *Resolver) resolveBook(a *args) *library.Item {
	if r.CollectionType != model.CollectionBooks {
		return nil
	}
	if a.e.IsDir {
		var books []Entry
		for _, c := range a.children {
			if hasExt(c.Path, bookExtensions) {
				books = append(books, c)
			}
		}
		if len(books) != 1 {
			return nil
		}
		return bookItem(books[0].Path, naming.FileName(a.path()), false)
	}
	if hasExt(a.path(), bookExtensions) {
		return bookItem(a.path(), naming.FileNameWithoutExtension(a.path()), true)
	}
	return nil
}

func (r *Resolver) resolveBoxSet(a *args) *library.Item {
	if !a.e.IsDir {
		return nil
	}
	name := naming.FileName(a.path())
	if name == "" {
		return nil
	}
	if strings.Contains(strings.ToLower(name), "[boxset]") || containsEntryByName(a.children, "collection.xml") {
		it := &library.Item{Kind: model.KindBoxSet, Path: a.path(), IsFolder: true, Name: strings.TrimSpace(replaceFold(name, "[boxset]", ""))}
		setProviderID(it, "Tmdb", GetAttributeValue(name, "tmdbid"))
		return it
	}
	return nil
}

func replaceFold(s, old, repl string) string {
	i := strings.Index(strings.ToLower(s), strings.ToLower(old))
	for i >= 0 {
		s = s[:i] + repl + s[i+len(old):]
		i = strings.Index(strings.ToLower(s), strings.ToLower(old))
	}
	return s
}

// PlaylistExtensions is Playlist.SupportedExtensions.
var PlaylistExtensions = []string{".m3u", ".m3u8", ".pls", ".wpl", ".zpl"}

func (r *Resolver) resolvePlaylist(a *args) *library.Item {
	if a.e.IsDir {
		name := naming.FileName(strings.TrimRight(a.path(), `/\`))
		if name == "" {
			return nil
		}
		if strings.Contains(strings.ToLower(name), "[playlist]") {
			it := &library.Item{Kind: model.KindPlaylist, Path: a.path(), IsFolder: true, Name: strings.TrimSpace(replaceFold(name, "[playlist]", ""))}
			it.Data.OpenAccess = true
			return it
		}
		for _, c := range a.children {
			if !c.IsDir && strings.HasSuffix(strings.ToLower(c.Path), "playlist.xml") {
				it := &library.Item{Kind: model.KindPlaylist, Path: a.path(), IsFolder: true, Name: name}
				it.Data.OpenAccess = true
				return it
			}
		}
		return nil
	}
	if r.CollectionType == "" || r.CollectionType == model.CollectionMusic {
		if hasExt(a.path(), PlaylistExtensions) {
			it := &library.Item{Kind: model.KindPlaylist, Path: a.path(), IsFolder: true, Name: naming.FileNameWithoutExtension(a.path()), IsInMixedFolder: true}
			it.Data.PlaylistMediaType = model.MediaAudio
			it.Data.OpenAccess = true
			return it
		}
	}
	return nil
}

var photoIgnoreNames = []string{"folder", "thumb", "landscape", "fanart", "backdrop", "poster", "cover", "logo", "default"}

// SupportedImageInputFormats is ImageProcessor.SupportedInputFormats.
var SupportedImageInputFormats = []string{"jpeg", "jpg", "png", "dng", "webp", "gif", "bmp", "ico", "astc", "ktx", "pkm", "wbmp", "cr2", "crw", "nef", "orf", "pef", "arw", "srf", "sr2", "raw", "rw2", "dng", "heic", "heif", "avif", "svg", "tiff", "tif"}

func isImageFile(path string) bool {
	ext := strings.ToLower(strings.TrimLeft(naming.Extension(path), "."))
	ok := false
	for _, f := range SupportedImageInputFormats {
		if f == ext {
			ok = true
		}
	}
	if !ok {
		return false
	}
	name := strings.ToLower(naming.FileNameWithoutExtension(path))
	for _, i := range photoIgnoreNames {
		if strings.HasPrefix(name, i) {
			return false
		}
	}
	return true
}

func isOwnedByResolvedMedia(file, imageFilename string) bool {
	base := strings.ToLower(naming.FileNameWithoutExtension(file))
	return strings.HasPrefix(strings.ToLower(imageFilename), base)
}

func (r *Resolver) isOwnedByMedia(file, imageFilename string) bool {
	return naming.IsVideoFile(file, r.Naming) && isOwnedByResolvedMedia(file, imageFilename)
}

func (r *Resolver) photosEnabled() bool {
	return r.CollectionType == model.CollectionPhotos || (r.CollectionType == model.CollectionHomeVideos && r.Options.EnablePhotos)
}

func (r *Resolver) resolvePhoto(a *args) *library.Item {
	if a.e.IsDir || !r.photosEnabled() || !isImageFile(a.path()) {
		return nil
	}
	name := naming.FileNameWithoutExtension(a.path())
	for _, f := range r.entries(naming.DirectoryName(a.path())) {
		if !f.IsDir && r.isOwnedByMedia(f.Path, name) {
			return nil
		}
	}
	return &library.Item{Kind: model.KindPhoto, Path: a.path()}
}

func (r *Resolver) resolvePhotoAlbum(a *args) *library.Item {
	if !a.e.IsDir || !r.photosEnabled() {
		return nil
	}
	for _, f := range a.children {
		if f.IsDir || !isImageFile(f.Path) {
			continue
		}
		owned := false
		for _, s := range a.children {
			if r.isOwnedByMedia(s.Path, f.Name()) {
				owned = true
				break
			}
		}
		if !owned {
			return &library.Item{Kind: model.KindPhotoAlbum, Path: a.path(), IsFolder: true}
		}
	}
	return nil
}

func (r *Resolver) resolveFolder(a *args) *library.Item {
	if a.e.IsDir {
		return &library.Item{Kind: model.KindFolder, IsFolder: true}
	}
	return nil
}

// ---- extras (LibraryManager.FindExtras, ExtraResolver) ----

// FindExtras is LibraryManager.FindExtras for an owner that is not in a
// mixed folder; children are the owner's folder entries.
func (r *Resolver) FindExtras(owner *library.Item, children []Entry) []*library.Item {
	ownerInfo := naming.ResolveVideo(owner.Path, owner.IsFolder, r.Naming, true, containingFolderPath(owner))
	if ownerInfo == nil {
		return nil
	}
	var out []*library.Item
	get := func(f Entry, t naming.ExtraType, mixed bool) {
		kind := model.KindVideo
		if t == naming.ExtraTrailer {
			kind = model.KindTrailer
		}
		if t == naming.ExtraThemeSong {
			if !naming.IsAudioFile(f.Path, r.Naming) {
				return
			}
			kind = model.KindAudio
		}
		var it *library.Item
		if kind == model.KindAudio {
			it = &library.Item{Kind: model.KindAudio, Path: f.Path}
		} else {
			vi := naming.ResolveVideo(f.Path, false, r.Naming, t != naming.ExtraTrailer, "")
			if vi == nil || (!vi.IsStub && !naming.IsVideoFile(f.Path, r.Naming)) {
				return
			}
			it = newVideo(kind, f.Path)
			it.Name = vi.Name
			it.ProductionYear = vi.Year
			setVideoType(it, vi)
			set3DFormat(it, vi.Is3D, vi.Format3D)
		}
		r.setInitialValues(it, nil, &f)
		it.ExtraType = t.String()
		it.ParentID = ""
		it.OwnerID = owner.ID
		it.IsInMixedFolder = mixed
		out = append(out, it)
	}
	for _, c := range children {
		if c.IsDir {
			if _, ok := r.Naming.AllExtrasTypesFolderNames[strings.ToLower(c.Name())]; !ok {
				continue
			}
			var sub []Entry
			for _, s := range r.entries(c.Path) {
				if !s.IsDir {
					sub = append(sub, s)
				}
			}
			for _, s := range sub {
				if t, ok := r.extraTypeForOwner(s.Path, ownerInfo); ok {
					get(s, t, len(sub) > 1)
				}
			}
		} else if t, ok := r.extraTypeForOwner(c.Path, ownerInfo); ok {
			get(c, t, false)
		}
	}
	return out
}

func trimDelims(s string, delims []rune) string {
	if s == "" {
		return s
	}
	s = strings.TrimRight(s, " \t\r\n")
	s = strings.TrimRight(s, string(delims))
	return strings.TrimRight(s, " \t\r\n")
}

// extraTypeForOwner is ExtraResolver.TryGetExtraTypeForOwner.
func (r *Resolver) extraTypeForOwner(path string, owner *naming.VideoFileInfo) (naming.ExtraType, bool) {
	t, rule := naming.GetExtraInfo(path, r.Naming, "")
	if t == nil {
		return 0, false
	}
	cd := naming.CleanDateTime(naming.FileNameWithoutExtension(path), r.Naming)
	parentDir := owner.Path
	if !owner.IsDirectory {
		parentDir = naming.DirectoryName(owner.Path)
	}
	d := r.Naming.VideoFlagDelimiters
	ownerFile := trimDelims(owner.FileNameWithoutExtension(), d)
	ownerName := trimDelims(owner.Name, d)
	extraName := trimDelims(cd.Name, d)
	startsWith := func(s, base string) bool {
		return base != "" && len(s) >= len(base) && strings.EqualFold(s[:len(base)], base)
	}
	sameYear := (cd.Year == nil && owner.Year == nil) || (cd.Year != nil && owner.Year != nil && *cd.Year == *owner.Year)
	valid := startsWith(extraName, ownerFile) || (startsWith(extraName, ownerName) && sameYear)
	if !valid {
		cur := naming.DirectoryName(path)
		if rule != nil && rule.RuleType == naming.RuleDirectoryName {
			cur = naming.DirectoryName(cur)
		}
		valid = cur != "" && parentDir != "" && strings.EqualFold(cur, parentDir)
	}
	return *t, valid
}
