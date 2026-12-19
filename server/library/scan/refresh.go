// Per-item metadata refresh (ProviderManager.RefreshSingleItem with the
// local providers): MediaBrowser.Providers/MediaInfo/FFProbeVideoInfo.cs
// and FFProbeAudioInfo.cs (probe → streams, chapters, runtime, embedded
// tags), SubtitleResolver/MediaInfoResolver (external subtitle and audio
// files), the XbmcMetadata NFO providers, LocalImageProvider /
// EpisodeLocalImageProvider, EmbeddedImageProvider/AudioImageProvider
// (attached pictures), LibraryManager.FillMissingEpisodeNumbersFromPath,
// Season.BeforeMetadataRefresh and BaseItem.RefreshExtras.
package scan

import (
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/metadata/localimages"
	"github.com/amitbet/jellyfin-server/server/metadata/nfo"
	"github.com/amitbet/jellyfin-server/server/metadata/probing"
	_ "github.com/amitbet/jellyfin-server/server/metadata/remote" // remote metadata job and ItemLookup hooks
	"github.com/amitbet/jellyfin-server/server/model"
	"github.com/amitbet/jellyfin-server/server/naming"
)

type refreshRow struct {
	ItemId          string
	LibraryId       string
	Mode            string
	ReplaceMetadata jf.Bool
	ReplaceImages   jf.Bool
	Attempts        int
}

// Probe returns ffprobe JSON for a media file; tests replace it.
var Probe = func(path string) ([]byte, error) { return wasmserver.Media.Probe(path) }

// ReadFile reads a small file (NFO) from a media root; tests replace it.
var ReadFile = func(path string) ([]byte, error) {
	var out []byte
	var off int64
	for {
		b, size, err := wasmserver.FS.Read(path, off, 1<<20)
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
		off += int64(len(b))
		if len(b) == 0 || off >= size || off > 8<<20 {
			return out, nil
		}
	}
}

// ExtractEmbeddedImage stores an attached picture and returns the image
// path to record ("" when none). The default extracts with
// wasmserver.Media.ExtractImage into a blob and records "blob:<key>".
var ExtractEmbeddedImage = func(itemID, path string, stream int) string {
	data, err := wasmserver.Media.ExtractImage(path, 0, stream, 0)
	if err != nil || len(data) == 0 {
		return ""
	}
	key := "img-" + itemID + "-primary.jpg"
	if _, err := wasmserver.Blobs.Put(key, data, "image/jpeg"); err != nil {
		return ""
	}
	return "blob:" + key
}

func refreshQueued(r refreshRow) error {
	it, err := library.GetItem(r.ItemId)
	if err != nil {
		return err
	}
	finish := func() error {
		if _, err := jf.Exec(`DELETE FROM ScanRefresh WHERE ItemId = ?`, r.ItemId); err != nil {
			return err
		}
		if r.LibraryId != "" {
			_, err := jf.Exec(`UPDATE ScanLibraries SET Done = Done + 1 WHERE LibraryId = ?`, r.LibraryId)
			return err
		}
		return nil
	}
	if it == nil {
		return finish()
	}
	opts := RefreshOptions{MetadataRefreshMode: r.Mode, ReplaceAllMetadata: bool(r.ReplaceMetadata), ReplaceAllImages: bool(r.ReplaceImages)}
	res, err := RefreshNow(it, opts)
	if err != nil {
		return err
	}
	return library.InTx(func() error {
		if err := res.save(); err != nil {
			return err
		}
		if res.remote {
			if err := queueRemote(it.ID, r.LibraryId, opts.ReplaceAllMetadata); err != nil {
				return err
			}
		}
		for _, x := range res.extras {
			if err := queueRefresh(x.ID, "", "Default", false, false); err != nil {
				return err
			}
		}
		return finish()
	})
}

// refreshResult is what RefreshNow computed; save writes it.
type refreshResult struct {
	item          *library.Item
	streams       []model.MediaStream
	chapters      []model.ChapterInfo
	probed        bool
	extras        []*library.Item
	removedExtras []string
	remote        bool
}

func (r *refreshResult) save() error {
	items := append([]*library.Item{r.item}, r.extras...)
	if err := library.SaveItems(items); err != nil {
		return err
	}
	if len(r.removedExtras) > 0 {
		if err := library.DeleteItem(r.removedExtras...); err != nil {
			return err
		}
	}
	if r.probed {
		if err := library.SaveMediaStreams(r.item.ID, r.streams); err != nil {
			return err
		}
		if err := library.SaveChapters(r.item.ID, r.chapters); err != nil {
			return err
		}
	}
	return nil
}

func isVideoKind(k string) bool {
	switch k {
	case model.KindMovie, model.KindEpisode, model.KindVideo, model.KindMusicVideo, model.KindTrailer:
		return true
	}
	return false
}

func isAudioKind(k string) bool { return k == model.KindAudio || k == model.KindAudioBook }

func locked(it *library.Item, field string) bool {
	if it.IsLocked {
		return true
	}
	for _, f := range it.LockedFields {
		if strings.EqualFold(f, field) {
			return true
		}
	}
	return false
}

// RefreshNow refreshes one item's local metadata (no database writes);
// the caller saves the result.
func RefreshNow(it *library.Item, opts RefreshOptions) (*refreshResult, error) {
	res := &refreshResult{item: it}
	lopts, _ := library.LibraryOptionsFor(it)
	if lopts == nil {
		lopts = model.NewLibraryOptions()
	}
	ct := collectionTypeOf(it)
	r := NewResolver(ct, lopts, ListDir)
	replace := opts.ReplaceAllMetadata || opts.MetadataRefreshMode == "FullRefresh"
	isFile := !it.IsFolder && it.Path != "" && !library.IsVirtualDataPath(it.Path)

	// BeforeMetadataRefresh
	switch it.Kind {
	case model.KindMovie, model.KindTrailer, model.KindMusicVideo, model.KindSeries:
		if it.ProductionYear == nil {
			o := naming.DefaultOptions()
			if y := naming.CleanDateTime(it.Name, o).Year; y != nil {
				it.ProductionYear = y
			} else if !it.IsInMixedFolder && it.Kind != model.KindSeries {
				it.ProductionYear = naming.CleanDateTime(naming.FileName(containingFolderPath(it)), o).Year
			}
		}
	case model.KindEpisode:
		fillEpisodeNumbers(it, replace)
	case model.KindSeason:
		if it.IndexNumber == nil && it.Path != "" {
			parentPath := ""
			if p, _ := library.GetItem(it.ParentID); p != nil {
				parentPath = containingFolderPath(p)
			}
			it.IndexNumber = naming.ParseSeasonPath(it.Path, parentPath, true, true).SeasonNumber
		}
	}

	// Media info (probe).
	if isFile && (isVideoKind(it.Kind) || isAudioKind(it.Kind)) && canProbe(it) {
		if err := probeItem(it, res, lopts, replace); err != nil {
			wasmserver.Log("warn", "scan: probe", it.Path, err.Error())
		}
		if isVideoKind(it.Kind) {
			addExternalStreams(r, it, res)
		}
	}

	// Local metadata (NFO).
	applyNfo(r, it, replace)

	// Local images.
	applyLocalImages(r, it, res, opts.ReplaceAllImages)
	if isFile && it.Kind == model.KindBook {
		refreshBook(r, it)
	}

	// Dynamic image providers (embedded picture, screen grab).
	applyDynamicImages(it, res, lopts, opts)

	// Photos: dimensions from the host image decoder.
	if it.Kind == model.KindPhoto && it.Path != "" {
		if w, h, _, err := wasmserver.Image.Info(wasmserver.ImageSource{Path: it.Path}); err == nil && w > 0 {
			it.Width, it.Height = &w, &h
		}
	}

	// Owned extras for items in their own folder.
	if supportsExtras(it) {
		refreshExtras(r, it, res)
	}

	now := nowFn()
	it.DateLastRefreshed = &now
	if it.Kind == model.KindSeason && it.PresentationUniqueKey == "" || it.Kind == model.KindSeason && it.IndexNumber != nil && it.SeriesID != "" {
		if s, _ := library.GetItem(it.SeriesID); s != nil && it.IndexNumber != nil {
			it.PresentationUniqueKey = s.GetPresentationUniqueKey() + "-" + pad3(*it.IndexNumber)
			it.SeriesPresentationUniqueKey = s.GetPresentationUniqueKey()
		}
	}
	res.remote = lopts.EnableInternetProviders && supportsRemote(it) && !it.IsLocked
	return res, nil
}

func collectionTypeOf(it *library.Item) string {
	vfs, err := library.VirtualFolders()
	if err != nil {
		return ""
	}
	for _, vf := range vfs {
		for _, loc := range vf.Locations {
			if library.PhysicalFolderID(loc) == it.TopParentID || strings.HasPrefix(strings.ToLower(it.Path), strings.ToLower(loc)) {
				return vf.CollectionType
			}
		}
	}
	return ""
}

func canProbe(it *library.Item) bool {
	if it.Data.IsPlaceHolder || it.Data.VideoType == "Dvd" || it.Data.VideoType == "BluRay" {
		return false
	}
	if it.Data.Extra["IsShortcut"] == "true" {
		return false
	}
	return true
}

func supportsRemote(it *library.Item) bool {
	switch it.Kind {
	case model.KindMovie, model.KindSeries, model.KindSeason, model.KindEpisode, model.KindBoxSet, model.KindPerson:
		return it.ExtraType == ""
	}
	return false
}

func supportsExtras(it *library.Item) bool {
	if it.IsInMixedFolder || it.Path == "" || it.ExtraType != "" || it.OwnerID != "" {
		return false
	}
	switch it.Kind {
	case model.KindMovie, model.KindVideo, model.KindMusicVideo, model.KindSeries, model.KindSeason, model.KindMusicAlbum, model.KindMusicArtist, model.KindBoxSet:
		return true
	}
	return false
}

// ---- probe ----

func probeItem(it *library.Item, res *refreshResult, lopts *model.LibraryOptions, replace bool) error {
	raw, err := Probe(it.Path)
	if err != nil {
		return err
	}
	data, err := probing.Parse(raw)
	if err != nil {
		return err
	}
	isAudio := isAudioKind(it.Kind)
	vt := ""
	if !isAudio {
		vt = it.Data.VideoType
		if vt == "" {
			vt = "VideoFile"
		}
	}
	mi := probing.GetMediaInfo(data, vt, isAudio, it.Path)
	res.probed = true
	res.streams = mi.MediaStreams
	if res.streams == nil {
		res.streams = []model.MediaStream{}
	}
	res.chapters = mi.Chapters
	if mi.RunTimeTicks != nil {
		it.RunTimeTicks = mi.RunTimeTicks
	}
	if mi.Size != nil {
		it.Size = mi.Size
	}
	it.Data.Container = mi.Container
	it.TotalBitrate = mi.Bitrate
	if isAudio {
		applyAudioTags(it, mi, replace)
		for _, s := range mi.MediaStreams {
			if s.Type == model.StreamEmbeddedImage && !it.HasImage("Primary") {
				if p := ExtractEmbeddedImage(it.ID, it.Path, s.Index); p != "" {
					setImage(it, library.ImageInfo{Path: p, Type: "Primary", DateModified: nowFn()})
				}
				break
			}
		}
		return nil
	}
	if v := mi.VideoStream(); v != nil {
		it.Width, it.Height = v.Width, v.Height
	}
	if it.Data.Video3DFormat == "" && mi.Video3DFormat != "" {
		it.Data.Video3DFormat = mi.Video3DFormat
	}
	for _, s := range mi.MediaStreams {
		if s.Type == model.StreamSubtitle {
			it.Data.HasSubtitles = true
		}
	}
	applyEmbeddedVideoInfo(it, mi, lopts, replace)
	return nil
}

func applyEmbeddedVideoInfo(it *library.Item, mi *probing.MediaInfo, lopts *model.LibraryOptions, replace bool) {
	if !locked(it, "OfficialRating") && (it.OfficialRating == "" || replace) && mi.OfficialRating != "" {
		it.OfficialRating = mi.OfficialRating
	}
	if !locked(it, "Genres") && (len(it.Genres) == 0 || replace) && len(mi.Genres) > 0 {
		it.Genres = trimmedDistinct(mi.Genres)
	}
	if !locked(it, "Studios") && (len(it.Studios) == 0 || replace) && len(mi.Studios) > 0 {
		it.Studios = trimmedDistinct(mi.Studios)
	}
	if !it.IsLocked && it.Kind == model.KindMusicVideo {
		if it.Album == "" || replace {
			it.Album = mi.Album
		}
		if len(it.Artists) == 0 || replace {
			it.Artists = mi.Artists
		}
	}
	if mi.ProductionYear != nil && (it.ProductionYear == nil || replace) {
		it.ProductionYear = mi.ProductionYear
	}
	if mi.PremiereDate != nil && (it.PremiereDate == nil || replace) {
		it.PremiereDate = mi.PremiereDate
	}
	if mi.IndexNumber != nil && (it.IndexNumber == nil || replace) {
		it.IndexNumber = mi.IndexNumber
	}
	if mi.ParentIndexNumber != nil && (it.ParentIndexNumber == nil || replace) {
		it.ParentIndexNumber = mi.ParentIndexNumber
	}
	if !locked(it, "Name") {
		if strings.TrimSpace(mi.Name) != "" && lopts.EnableEmbeddedTitles && (it.ExtraType == "" || lopts.EnableEmbeddedExtrasTitles) {
			it.Name = mi.Name
		}
		if strings.TrimSpace(mi.ForcedSortName) != "" {
			it.ForcedSortName = mi.ForcedSortName
		}
	}
	if it.PremiereDate != nil && it.ProductionYear == nil {
		y := it.PremiereDate.Year()
		it.ProductionYear = &y
	}
	if !locked(it, "Overview") && (strings.TrimSpace(it.Overview) == "" || replace) && mi.Overview != "" {
		it.Overview = mi.Overview
	}
	// FetchPeople: only when the item has none yet.
	if !locked(it, "Cast") && len(mi.People) > 0 {
		existing, _ := library.GetPeople(it.ID)
		if len(existing) == 0 || replace {
			var people []library.PersonInfo
			for _, p := range mi.People {
				people = append(people, library.PersonInfo{Name: p.Name, Role: p.Role, Type: p.Type})
			}
			it.People = people
		}
	}
}

// applyAudioTags is FFProbeAudioInfo.FetchDataFromTags.
func applyAudioTags(it *library.Item, mi *probing.MediaInfo, replace bool) {
	if it.IsLocked {
		return
	}
	if !locked(it, "Cast") {
		var people []library.PersonInfo
		for _, p := range mi.People {
			people = append(people, library.PersonInfo{Name: p.Name, Role: p.Role, Type: p.Type})
		}
		if people == nil {
			people = []library.PersonInfo{}
		}
		it.People = people
	}
	if !locked(it, "Name") && strings.TrimSpace(mi.Name) != "" {
		it.Name = mi.Name
	}
	if mi.Album != "" {
		it.Album = mi.Album
	}
	if len(mi.Artists) > 0 {
		it.Artists = mi.Artists
	}
	if len(mi.AlbumArtists) > 0 {
		it.AlbumArtists = mi.AlbumArtists
	}
	if mi.IndexNumber != nil {
		it.IndexNumber = mi.IndexNumber
	}
	if mi.ParentIndexNumber != nil {
		it.ParentIndexNumber = mi.ParentIndexNumber
	}
	if mi.ProductionYear != nil {
		it.ProductionYear = mi.ProductionYear
	}
	if mi.PremiereDate != nil {
		it.PremiereDate = mi.PremiereDate
	}
	if !locked(it, "Genres") && len(mi.Genres) > 0 {
		it.Genres = trimmedDistinct(mi.Genres)
	}
	if !locked(it, "Studios") && len(mi.Studios) > 0 {
		it.Studios = trimmedDistinct(mi.Studios)
	}
	if !locked(it, "Overview") && mi.Overview != "" && (it.Overview == "" || replace) {
		it.Overview = mi.Overview
	}
	for k, v := range mi.ProviderIDs {
		setProviderID(it, k, v)
	}
}

func trimmedDistinct(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[strings.ToLower(s)] {
			continue
		}
		seen[strings.ToLower(s)] = true
		out = append(out, s)
	}
	return out
}

// addExternalStreams is SubtitleResolver / AudioResolver
// (MediaInfoResolver.GetExternalStreams): external subtitle and audio
// files named after the video, as MediaStreams with IsExternal.
func addExternalStreams(r *Resolver, it *library.Item, res *refreshResult) {
	if !res.probed {
		return
	}
	dir := naming.DirectoryName(it.Path)
	base := naming.FileNameWithoutExtension(it.Path)
	next := 0
	for _, s := range res.streams {
		if s.Index >= next {
			next = s.Index + 1
		}
	}
	subs := naming.NewExternalPathParser(r.Naming, naming.DlnaSubtitle)
	audio := naming.NewExternalPathParser(r.Naming, naming.DlnaAudio)
	var files []Entry
	files = append(files, r.entries(dir)...)
	for _, e := range r.entries(dir) {
		if e.IsDir && (strings.EqualFold(e.Name(), "subs") || strings.EqualFold(e.Name(), "subtitles")) {
			files = append(files, r.entries(e.Path)...)
		}
	}
	for _, f := range files {
		if f.IsDir || f.Path == it.Path {
			continue
		}
		fn := naming.FileNameWithoutExtension(f.Path)
		if !strings.HasPrefix(strings.ToLower(fn), strings.ToLower(base)) {
			continue
		}
		extra := fn[len(base):]
		if extra != "" && !strings.ContainsRune(".-_ [(", rune(extra[0])) {
			continue
		}
		var pr *naming.ExternalPathParserResult
		typ := model.StreamSubtitle
		if pr = subs.ParseFile(f.Path, extra); pr == nil {
			if naming.IsVideoFile(f.Path, r.Naming) {
				continue
			}
			if pr = audio.ParseFile(f.Path, extra); pr == nil {
				continue
			}
			typ = model.StreamAudio
		}
		codec := strings.ToLower(strings.TrimLeft(naming.Extension(f.Path), "."))
		s := model.MediaStream{Type: typ, Index: next, IsExternal: true, Path: f.Path, Codec: codec, Language: pr.Language, Title: pr.Title,
			IsDefault: pr.IsDefault, IsForced: pr.IsForced, IsHearingImpaired: pr.IsHearingImpaired, SupportsExternalStream: typ == model.StreamSubtitle}
		if typ == model.StreamSubtitle {
			s.LocalizedDefault, s.LocalizedForced, s.LocalizedExternal = "Default", "Forced", "External"
			s.LocalizedUndefined, s.LocalizedHearingImpaired = "Undefined", "Hearing Impaired"
			it.Data.HasSubtitles = true
		}
		res.streams = append(res.streams, s)
		next++
	}
}

// ---- episodes ----

// fillEpisodeNumbers is LibraryManager.FillMissingEpisodeNumbersFromPath.
func fillEpisodeNumbers(ep *library.Item, force bool) {
	if ep.IsLocked {
		return
	}
	var series *library.Item
	if ep.SeriesID != "" {
		series, _ = library.GetItem(ep.SeriesID)
	}
	var absolute *bool
	if series != nil && strings.EqualFold(series.Data.DisplayOrder, "absolute") {
		t := true
		absolute = &t
	}
	o := naming.DefaultOptions()
	isFolder := ep.Data.VideoType == "BluRay" || ep.Data.VideoType == "Dvd"
	info := naming.ResolveEpisode(o, ep.Path, isFolder, nil, nil, absolute, true)
	if info == nil {
		if parent, _ := library.GetItem(ep.ParentID); parent != nil && parent.Kind == model.KindFolder {
			info = naming.ResolveEpisode(o, parent.Path, true, nil, nil, absolute, true)
		}
	}
	if info != nil {
		if info.IsByDate {
			ep.IndexNumber = nil
			ep.Data.IndexNumberEnd = nil
			if ep.PremiereDate == nil && info.Year != nil && info.Month != nil && info.Day != nil {
				d := time.Date(*info.Year, time.Month(*info.Month), *info.Day, 0, 0, 0, 0, time.UTC)
				ep.PremiereDate = &d
			}
			if ep.ProductionYear == nil {
				ep.ProductionYear = info.Year
			}
		} else {
			if ep.IndexNumber == nil || force {
				ep.IndexNumber = info.EpisodeNumber
			}
			if ep.Data.IndexNumberEnd == nil || force {
				ep.Data.IndexNumberEnd = info.EndingEpisodeNumber
			}
			if ep.ParentIndexNumber == nil || force {
				ep.ParentIndexNumber = info.SeasonNumber
			}
		}
	}
	if ep.ParentIndexNumber == nil && ep.SeasonID != "" {
		if season, _ := library.GetItem(ep.SeasonID); season != nil {
			ep.ParentIndexNumber = season.IndexNumber
		}
	}
}

// ---- NFO ----

func fileExists(r *Resolver, path string) bool { return r.lookup(path) != nil }

func nfoFor(r *Resolver, it *library.Item) (nfo.Kind, []string) {
	switch it.Kind {
	case model.KindMovie, model.KindVideo, model.KindMusicVideo, model.KindTrailer:
		kind := nfo.KindMovie
		if it.Kind == model.KindMusicVideo {
			kind = nfo.KindMusicVideo
		} else if it.Kind != model.KindMovie {
			kind = nfo.KindVideo
		}
		folder := it.Data.VideoType == "Dvd" || it.Data.VideoType == "BluRay"
		return kind, nfo.MovieNfoPaths(nfo.MovieInfo{Path: it.Path, IsInMixedFolder: it.IsInMixedFolder, IsMovie: it.Kind == model.KindMovie,
			VideoType: it.Data.VideoType, IsPlaceHolder: it.Data.IsPlaceHolder, IsFolder: folder && !isFileEntry(r, it.Path)})
	case model.KindEpisode:
		return nfo.KindEpisode, []string{nfo.ChangeExtension(it.Path, ".nfo")}
	case model.KindSeries:
		return nfo.KindSeries, []string{naming.JoinPath(it.Path, "tvshow.nfo")}
	case model.KindSeason:
		if it.Path == "" {
			return nfo.KindSeason, nil
		}
		return nfo.KindSeason, []string{naming.JoinPath(it.Path, "season.nfo")}
	case model.KindMusicAlbum:
		return nfo.KindMusicAlbum, []string{naming.JoinPath(it.Path, "album.nfo")}
	case model.KindMusicArtist:
		return nfo.KindMusicArtist, []string{naming.JoinPath(it.Path, "artist.nfo")}
	}
	return 0, nil
}

func isFileEntry(r *Resolver, path string) bool {
	e := r.lookup(path)
	return e != nil && !e.IsDir
}

func applyNfo(r *Resolver, it *library.Item, replace bool) {
	kind, paths := nfoFor(r, it)
	for _, p := range paths {
		if !fileExists(r, p) {
			continue
		}
		data, err := ReadFile(p)
		if err != nil {
			continue
		}
		res := nfo.Parse(kind, data, nfo.Options{FileExists: func(path string) bool { return fileExists(r, path) }}, it.IndexNumber)
		mergeNfo(it, res)
		setExtra(it, "HasNfo", "true")
		break
	}
	// Season names from the series' tvshow.nfo (SeriesNfoSeasonProvider).
	if it.Kind == model.KindSeason && it.IndexNumber != nil {
		seriesPath := ""
		if s, _ := library.GetItem(it.SeriesID); s != nil {
			seriesPath = s.Path
		}
		for _, dir := range []string{it.Path, seriesPath} {
			if dir == "" {
				continue
			}
			p := naming.JoinPath(dir, "tvshow.nfo")
			if !fileExists(r, p) {
				continue
			}
			if data, err := ReadFile(p); err == nil {
				res := nfo.Parse(nfo.KindSeriesSeasonNames, data, nfo.Options{}, it.IndexNumber)
				if res.Item.Name != "" && !locked(it, "Name") {
					it.Name = res.Item.Name
				}
			}
			break
		}
	}
}

func setIf(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}

// mergeNfo is MetadataService.MergeData for a local provider result
// (replaceData = true for local metadata).
func mergeNfo(it *library.Item, res *nfo.Result) {
	n := res.Item
	if it.IsLocked && !n.IsLocked {
		// locked items keep their metadata
		return
	}
	if !locked(it, "Name") {
		setIf(&it.Name, n.Name)
	}
	setIf(&it.OriginalTitle, n.OriginalTitle)
	setIf(&it.ForcedSortName, n.ForcedSortName)
	if n.SortName != "" && it.ForcedSortName == "" {
		it.ForcedSortName = n.SortName
	}
	if !locked(it, "Overview") {
		setIf(&it.Overview, n.Overview)
	}
	setIf(&it.Tagline, n.Tagline)
	if !locked(it, "OfficialRating") {
		setIf(&it.OfficialRating, n.OfficialRating)
	}
	setIf(&it.CustomRating, n.CustomRating)
	setIf(&it.PreferredMetadataLanguage, n.PreferredMetadataLanguage)
	setIf(&it.PreferredMetadataCountryCode, n.PreferredMetadataCountryCode)
	setIf(&it.Data.AspectRatio, n.AspectRatio)
	setIf(&it.Data.Video3DFormat, n.Video3DFormat)
	setIf(&it.Data.DisplayOrder, n.DisplayOrder)
	setIf(&it.Data.AirTime, n.AirTime)
	setIf(&it.Data.Status, n.Status)
	if n.AirDays != nil {
		it.Data.AirDays = n.AirDays
	}
	if it.Kind == model.KindEpisode {
		setIf(&it.SeriesName, n.SeriesName)
	}
	if it.Kind == model.KindMusicVideo {
		setIf(&it.Album, n.Album)
		if len(n.Artists) > 0 {
			it.Artists = n.Artists
		}
	}
	if n.HasSubtitles {
		it.Data.HasSubtitles = true
	}
	if n.IsLocked {
		it.IsLocked = true
	}
	if n.CommunityRating != nil {
		it.CommunityRating = n.CommunityRating
	}
	if n.CriticRating != nil {
		it.CriticRating = n.CriticRating
	}
	for _, p := range []struct {
		dst **int
		v   *int
	}{{&it.ProductionYear, n.ProductionYear}, {&it.IndexNumber, n.IndexNumber}, {&it.ParentIndexNumber, n.ParentIndexNumber},
		{&it.Data.IndexNumberEnd, n.IndexNumberEnd}, {&it.Data.AirsBeforeEpisodeNumber, n.AirsBeforeEpisodeNumber}, {&it.Data.AirsAfterSeasonNumber, n.AirsAfterSeasonNumber},
		{&it.Data.AirsBeforeSeasonNumber, n.AirsBeforeSeasonNumber}} {
		if p.v != nil {
			*p.dst = p.v
		}
	}
	if n.Width != nil && it.Width == nil {
		it.Width = n.Width
	}
	if n.Height != nil && it.Height == nil {
		it.Height = n.Height
	}
	if n.RunTimeTicks != nil && *n.RunTimeTicks > 0 && (it.RunTimeTicks == nil || *it.RunTimeTicks == 0) {
		it.RunTimeTicks = n.RunTimeTicks
	}
	if n.PremiereDate != nil {
		it.PremiereDate = n.PremiereDate
	}
	if n.EndDate != nil {
		it.EndDate = n.EndDate
	}
	if n.DateCreated != nil {
		it.DateCreated = n.DateCreated
	}
	if len(n.Genres) > 0 && !locked(it, "Genres") {
		it.Genres = n.Genres
	}
	if len(n.Studios) > 0 && !locked(it, "Studios") {
		it.Studios = n.Studios
	}
	if len(n.Tags) > 0 && !locked(it, "Tags") {
		it.Tags = n.Tags
	}
	if len(n.ProductionLocations) > 0 && !locked(it, "ProductionLocations") {
		it.ProductionLocations = n.ProductionLocations
	}
	if len(n.LockedFields) > 0 {
		it.LockedFields = n.LockedFields
	}
	for _, t := range n.RemoteTrailers {
		found := false
		for _, x := range it.Data.RemoteTrailers {
			if strings.EqualFold(x.Url, t) {
				found = true
			}
		}
		if !found {
			it.Data.RemoteTrailers = append(it.Data.RemoteTrailers, model.MediaUrl{Url: t})
		}
	}
	for k, v := range n.ProviderIDs {
		setProviderID(it, k, v)
	}
	if n.CollectionName != "" {
		setExtra(it, "CollectionName", n.CollectionName)
	}
	if len(res.People) > 0 && !locked(it, "Cast") {
		var people []library.PersonInfo
		for _, p := range res.People {
			people = append(people, library.PersonInfo{Name: p.Name, Role: p.Role, Type: p.Type, SortOrder: p.SortOrder})
		}
		it.People = people
	}
	for _, img := range res.RemoteImages {
		if !it.HasImage(img.Type) || img.Type == "Backdrop" {
			setImage(it, library.ImageInfo{Path: img.URL, Type: img.Type, DateModified: nowFn()})
		}
	}
	for _, img := range res.Images {
		setImage(it, library.ImageInfo{Path: img.URL, Type: img.Type, DateModified: nowFn()})
	}
}

// setImage is BaseItem.SetImage: single-image types replace, backdrops append.
func setImage(it *library.Item, img library.ImageInfo) {
	multi := library.AllowsMultipleImages(img.Type)
	for i := range it.Images {
		if it.Images[i].Path == img.Path && it.Images[i].Type == img.Type {
			it.Images[i] = img
			return
		}
		if !multi && it.Images[i].Type == img.Type {
			it.Images[i] = img
			return
		}
	}
	it.Images = append(it.Images, img)
}

// ---- images ----

func applyLocalImages(r *Resolver, it *library.Item, res *refreshResult, replaceAll bool) {
	if it.Path == "" || library.IsVirtualDataPath(it.Path) || it.Kind == model.KindPhoto || it.Kind == model.KindAudio {
		return
	}
	seriesPath := ""
	if it.Kind == model.KindSeason {
		if s, _ := library.GetItem(it.SeriesID); s != nil {
			seriesPath = s.Path
		}
	}
	isFolder := it.IsFolder || (it.Data.VideoType == "Dvd" || it.Data.VideoType == "BluRay") && !isFileEntry(r, it.Path)
	li := localimages.Item{Kind: it.Kind, Path: it.Path, IsFolder: isFolder, IsInMixedFolder: it.IsInMixedFolder, IndexNumber: it.IndexNumber, Name: it.Name}
	list := func(p string) []localimages.File {
		var out []localimages.File
		for _, e := range r.entries(p) {
			out = append(out, localimages.File{Path: e.Path, IsDirectory: e.IsDir, Size: e.Size, MtimeMs: e.MtimeMs})
		}
		return out
	}
	found := localimages.Merge(localimages.GetImages(li, list, seriesPath))
	// Local images replace previous local images; remote URLs and blobs
	// stay unless a local file of the same single type exists.
	var keep []library.ImageInfo
	for _, img := range it.Images {
		local := img.IsLocalFile() && !strings.HasPrefix(img.Path, "blob:")
		if local || replaceAll && strings.HasPrefix(img.Path, "blob:") {
			continue
		}
		replaced := false
		for _, f := range found {
			if f.Type == img.Type && !library.AllowsMultipleImages(img.Type) {
				replaced = true
			}
		}
		if !replaced {
			keep = append(keep, img)
		}
	}
	it.Images = keep
	for _, f := range found {
		setImage(it, library.ImageInfo{Path: f.File.Path, Type: f.Type, DateModified: time.UnixMilli(f.File.MtimeMs).UTC()})
	}
}

// ---- extras ----

func refreshExtras(r *Resolver, it *library.Item, res *refreshResult) {
	dir := containingFolderPath(it)
	if it.Kind == model.KindSeries || it.Kind == model.KindSeason || it.Kind == model.KindMusicAlbum || it.Kind == model.KindMusicArtist || it.Kind == model.KindBoxSet {
		dir = it.Path
	}
	children := r.entries(dir)
	owner := *it
	owner.IsFolder = it.IsFolder
	extras := r.FindExtras(&owner, children)
	newIDs := map[string]bool{}
	var ids []string
	for _, x := range extras {
		if old, _ := library.GetItem(x.ID); old != nil {
			old.OwnerID, old.ParentID, old.ExtraType, old.IsInMixedFolder = it.ID, "", x.ExtraType, x.IsInMixedFolder
			if !fileChanged(old, x) {
				x = old
			} else {
				mergeResolved(old, x)
				x = old
			}
		}
		newIDs[x.ID] = true
		ids = append(ids, x.ID)
		res.extras = append(res.extras, x)
	}
	for _, old := range it.ExtraIDs {
		if !newIDs[old] {
			res.removedExtras = append(res.removedExtras, old)
		}
	}
	it.ExtraIDs = ids
	// LocalTrailerIds (BaseItem.LocalTrailers) are the trailer extras.
	it.Data.LocalTrailerIds = nil
	for _, x := range res.extras {
		if x.ExtraType == naming.ExtraTrailer.String() {
			it.Data.LocalTrailerIds = append(it.Data.LocalTrailerIds, x.ID)
		}
	}
}

// ---- post-scan (finalize) ----

// finalizeLibrary runs the post-scan steps in small batches: virtual
// seasons, album rollups, items by name; then marks the library done.
func finalizeLibrary(lib libRow) error {
	step := lib.Phase
	switch step {
	case "Walking", "Refreshing":
		if err := createSeasons(lib.LibraryId); err != nil {
			return err
		}
		if err := rollupAlbums(lib.LibraryId); err != nil {
			return err
		}
		_, err := jf.Exec(`UPDATE ScanLibraries SET Phase = 'ByName' WHERE LibraryId = ?`, lib.LibraryId)
		return err
	case "ByName":
		more, err := library.ValidateItemsByName(200)
		if err != nil {
			return err
		}
		if more {
			return nil
		}
		now := jf.DBTime(nowFn())
		if _, err := jf.Exec(`UPDATE ScanLibraries SET Phase = 'Completed', FinishedAt = ? WHERE LibraryId = ?`, now, lib.LibraryId); err != nil {
			return err
		}
		setLibraryStatus(lib.LibraryId, "Idle", 100)
		_, _ = jf.Exec(`UPDATE VirtualFolders SET RefreshProgress = NULL WHERE Id = ?`, lib.LibraryId)
		var open []struct{ N int }
		_ = jf.QueryRows(&open, `SELECT COUNT(*) AS N FROM ScanLibraries WHERE Phase <> 'Completed'`)
		if len(open) > 0 && open[0].N == 0 {
			jf.FinishJob(TaskName, "Completed", "")
		}
		return nil
	}
	_, err := jf.Exec(`UPDATE ScanLibraries SET Phase = 'Completed' WHERE LibraryId = ?`, lib.LibraryId)
	return err
}

func libraryTopParents(libraryID string) []string {
	vf, err := library.GetVirtualFolder(libraryID)
	if err != nil || vf == nil {
		return nil
	}
	var out []string
	for _, loc := range vf.Locations {
		out = append(out, library.PhysicalFolderID(loc))
	}
	return out
}

type idRow struct{ Id string }

func itemsOfKind(libraryID, kind string) []*library.Item {
	tops := libraryTopParents(libraryID)
	if len(tops) == 0 {
		return nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(tops)), ",")
	args := []any{library.TypeName(kind)}
	for _, t := range tops {
		args = append(args, t)
	}
	// Read in batches: the host refuses query results over 10,000 rows.
	var items []*library.Item
	for offset := 0; ; offset += library.QueryBatchRows {
		var rows []idRow
		if err := jf.QueryRows(&rows, `SELECT Id FROM BaseItems WHERE Type = ? AND TopParentId IN (`+ph+`) ORDER BY Id LIMIT ? OFFSET ?`,
			append(append([]any{}, args...), library.QueryBatchRows, offset)...); err != nil {
			return items
		}
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.Id
		}
		batch, _ := library.GetItems(ids)
		items = append(items, batch...)
		if len(rows) < library.QueryBatchRows {
			return items
		}
	}
}

// createSeasons is SeriesMetadataService.CreateSeasonsAsync +
// RemoveObsoleteSeasons, plus linking episodes to their seasons
// (Episode.FindSeasonId).
func createSeasons(libraryID string) error {
	o := model.NewLibraryOptions()
	if vf, _ := library.GetVirtualFolder(libraryID); vf != nil {
		o = vf.LibraryOptions
	}
	for _, series := range itemsOfKind(libraryID, model.KindSeries) {
		children, err := descendants(series.ID, 2)
		if err != nil {
			return err
		}
		var seasons, episodes []*library.Item
		for _, c := range children {
			switch c.Kind {
			case model.KindSeason:
				seasons = append(seasons, c)
			case model.KindEpisode:
				episodes = append(episodes, c)
			}
		}
		var save []*library.Item
		seen := map[string]bool{}
		for _, ep := range episodes {
			var num *int
			if ep.ParentIndexNumber != nil && *ep.ParentIndexNumber >= 0 {
				num = ep.ParentIndexNumber
			}
			key := "null"
			if num != nil {
				key = strconv.Itoa(*num)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			if findSeason(seasons, num) != nil {
				continue
			}
			name := ""
			switch {
			case num == nil:
				name = "Season Unknown"
			case *num == 0:
				name = o.SeasonZeroDisplayName
				if name == "" {
					name = "Specials"
				}
			default:
				name = "Season " + strconv.Itoa(*num)
			}
			n := -1
			if num != nil {
				n = *num
			}
			s := &library.Item{
				ID:   library.NewItemID(library.DashedID(series.ID)+strconv.Itoa(n)+name, model.KindSeason),
				Kind: model.KindSeason, Name: name, IndexNumber: num, ParentID: series.ID, IsFolder: true,
				SeriesID: series.ID, SeriesName: series.Name, SeriesPresentationUniqueKey: series.GetPresentationUniqueKey(),
			}
			setExtra(s, "VirtualSeason", "true")
			if num != nil {
				s.PresentationUniqueKey = series.GetPresentationUniqueKey() + "-" + pad3(*num)
			}
			seasons = append(seasons, s)
			save = append(save, s)
		}
		// link episodes
		for _, ep := range episodes {
			if ep.SeasonID != "" {
				continue
			}
			if s := findSeason(seasons, ep.ParentIndexNumber); s != nil {
				ep.SeasonID, ep.SeasonName = s.ID, s.Name
				if ep.SeriesID == "" {
					ep.SeriesID, ep.SeriesName = series.ID, series.Name
				}
				ep.SeriesPresentationUniqueKey = series.GetPresentationUniqueKey()
				ep.People = nil
				save = append(save, ep)
			}
		}
		// RemoveObsoleteSeasons: virtual seasons without episodes, or
		// duplicating a physical season number.
		physical := map[int]bool{}
		for _, s := range seasons {
			if s.Data.Extra["VirtualSeason"] != "true" && s.IndexNumber != nil {
				physical[*s.IndexNumber] = true
			}
		}
		var del []string
		for _, s := range seasons {
			if s.Data.Extra["VirtualSeason"] != "true" {
				continue
			}
			has := false
			for _, ep := range episodes {
				if ep.SeasonID == s.ID {
					has = true
				}
			}
			if (s.IndexNumber != nil && physical[*s.IndexNumber]) || !has {
				del = append(del, s.ID)
			}
		}
		if len(save)+len(del) == 0 {
			continue
		}
		if err := library.InTx(func() error {
			if len(save) > 0 {
				if err := library.SaveItems(save); err != nil {
					return err
				}
			}
			if len(del) > 0 {
				return library.DeleteItem(del...)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func findSeason(seasons []*library.Item, num *int) *library.Item {
	for _, s := range seasons {
		if (s.IndexNumber == nil && num == nil) || (s.IndexNumber != nil && num != nil && *s.IndexNumber == *num) {
			return s
		}
	}
	return nil
}

func descendants(id string, depth int) ([]*library.Item, error) {
	children, err := library.Children(id)
	if err != nil {
		return nil, err
	}
	out := append([]*library.Item(nil), children...)
	if depth > 1 {
		for _, c := range children {
			if c.IsFolder {
				sub, err := descendants(c.ID, depth-1)
				if err != nil {
					return nil, err
				}
				out = append(out, sub...)
			}
		}
	}
	return out, nil
}

// rollupAlbums is AlbumMetadataService.UpdateMetadataFromChildren plus the
// base folder rollups (cumulative runtime, DateLastMediaAdded, premiere
// date) and the album image from the first track's embedded picture.
func rollupAlbums(libraryID string) error {
	for _, album := range itemsOfKind(libraryID, model.KindMusicAlbum) {
		children, err := descendants(album.ID, 2)
		if err != nil {
			return err
		}
		var songs []*library.Item
		for _, c := range children {
			if c.Kind == model.KindAudio {
				songs = append(songs, c)
			}
		}
		if len(songs) == 0 {
			continue
		}
		if !album.IsLocked && !locked(album, "Name") {
			for _, s := range songs {
				if s.Album != "" {
					album.Name = s.Album
					break
				}
			}
		}
		album.Artists = byFrequency(songs, func(s *library.Item) []string { return s.Artists })
		album.AlbumArtists = byFrequency(songs, func(s *library.Item) []string { return s.AlbumArtists })
		for _, prov := range []string{"MusicBrainzAlbumArtist", "MusicBrainzAlbum", "MusicBrainzReleaseGroup"} {
			if id := byFrequency(songs, func(s *library.Item) []string { return []string{s.ProviderIDs[prov]} }); len(id) > 0 && id[0] != "" {
				setProviderID(album, prov, id[0])
			}
		}
		var ticks int64
		var last *time.Time
		var premiere *time.Time
		for _, s := range songs {
			if s.RunTimeTicks != nil {
				ticks += *s.RunTimeTicks
			}
			if s.DateCreated != nil && (last == nil || s.DateCreated.After(*last)) {
				last = s.DateCreated
			}
			if s.PremiereDate != nil && (premiere == nil || s.PremiereDate.Before(*premiere)) {
				premiere = s.PremiereDate
			}
			if album.ProductionYear == nil && s.ProductionYear != nil {
				album.ProductionYear = s.ProductionYear
			}
		}
		album.RunTimeTicks = &ticks
		album.DateLastMediaAdded = last
		if premiere != nil && !album.IsLocked {
			album.PremiereDate = premiere
			y := premiere.Year()
			album.ProductionYear = &y
		}
		if !album.HasImage("Primary") {
			for _, s := range songs {
				if img := s.GetImage("Primary", 0); img != nil {
					setImage(album, library.ImageInfo{Path: img.Path, Type: "Primary", DateModified: img.DateModified})
					break
				}
			}
		}
		// SetPeople: album artists and artists as people.
		var people []library.PersonInfo
		for _, a := range album.AlbumArtists {
			people = append(people, library.PersonInfo{Name: a, Type: "AlbumArtist"})
		}
		for _, a := range album.Artists {
			people = append(people, library.PersonInfo{Name: a, Type: "Artist"})
		}
		album.People = people
		if err := library.SaveItems([]*library.Item{album}); err != nil {
			return err
		}
	}
	return nil
}

func byFrequency(songs []*library.Item, get func(*library.Item) []string) []string {
	count := map[string]int{}
	first := map[string]string{}
	var order []string
	for _, s := range songs {
		for _, v := range get(s) {
			k := strings.ToLower(v)
			if v == "" {
				continue
			}
			if _, ok := count[k]; !ok {
				order = append(order, k)
				first[k] = v
			}
			count[k]++
		}
	}
	// stable sort by descending count
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && count[order[j]] > count[order[j-1]]; j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
	out := []string{}
	for _, k := range order {
		out = append(out, first[k])
	}
	return out
}
