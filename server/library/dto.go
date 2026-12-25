// Port of Emby.Server.Implementations/Dto/DtoService.cs: BaseItemDto
// building (GetBaseItemDtos, GetBaseItemDtoInternal, AttachBasicFields,
// AttachUserSpecificInfo, AttachPeople, AttachStudios, AttachGenreItems,
// AddInheritedImages, AttachPrimaryImageAspectRatio, SetItemByNameInfo).
//
// API:
//
//	library.ToDto(it *Item, opts model.DtoOptions, u *jf.User) (*model.BaseItemDto, error)
//	library.ToDtos(items []*Item, opts model.DtoOptions, u *jf.User) ([]model.BaseItemDto, error)
//	library.ToDtoOwned(it, opts, u, owner *Item)         owner = the item an extra/trailer belongs to
//
// u may be nil (API key): no user data, no visibility filtering.
package library

import (
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// dtoCtx caches lookups made while building a page of DTOs.
type dtoCtx struct {
	items    map[string]*Item
	userData map[string]*UserItemData
	artists  map[string]string // name → MusicArtist id ("" = none)
	cfs      []*Item
	media    *MediaBatch
	lyrics   map[string]bool
}

func newDtoCtx() *dtoCtx {
	return &dtoCtx{items: map[string]*Item{}, userData: map[string]*UserItemData{}, artists: map[string]string{}}
}

func (c *dtoCtx) item(id string) *Item {
	id = NormalizeID(id)
	if id == "" {
		return nil
	}
	if it, ok := c.items[id]; ok {
		return it
	}
	it, _ := GetItem(id)
	c.items[id] = it
	return it
}

// ToDtos is DtoService.GetBaseItemDtos: items the user cannot see are
// dropped.
func ToDtos(items []*Item, opts model.DtoOptions, u *jf.User) ([]model.BaseItemDto, error) {
	ctx := newDtoCtx()
	var visible []*Item
	for _, it := range items {
		ctx.items[it.ID] = it
		if u == nil || IsVisible(it, u) {
			visible = append(visible, it)
		}
	}
	if u != nil && opts.EnableUserData && len(visible) > 0 {
		m, err := GetUserDataBatch(u.ID, visible)
		if err != nil {
			return nil, err
		}
		ctx.userData = m
	}
	ctx.preloadMovieParents(visible, opts)
	if sources := opts.ContainsField("MediaSources"); sources || opts.ContainsField("MediaStreams") {
		if ctx.media = loadMediaBatch(visible, sources); ctx.media != nil && u != nil {
			ctx.media.userID, ctx.media.userData = NormalizeID(u.ID), ctx.userData
		}
	}
	ctx.lyrics = lyrics(visible)
	out := make([]model.BaseItemDto, 0, len(visible))
	for _, it := range visible {
		dto, err := ctx.build(it, opts, u, nil)
		if err != nil {
			return nil, err
		}
		if opts.ContainsField("ItemCounts") {
			if err := setItemByNameInfo(dto, u); err != nil {
				return nil, err
			}
		}
		out = append(out, *dto)
	}
	return out, nil
}

// ToDto is DtoService.GetBaseItemDto.
func ToDto(it *Item, opts model.DtoOptions, u *jf.User) (*model.BaseItemDto, error) {
	return ToDtoOwned(it, opts, u, nil)
}

// ToDtoOwned is GetBaseItemDto with an owner item.
func ToDtoOwned(it *Item, opts model.DtoOptions, u *jf.User, owner *Item) (*model.BaseItemDto, error) {
	ctx := newDtoCtx()
	ctx.items[it.ID] = it
	dto, err := ctx.build(it, opts, u, owner)
	if err != nil {
		return nil, err
	}
	if opts.ContainsField("ItemCounts") {
		if err := setItemByNameInfo(dto, u); err != nil {
			return nil, err
		}
	}
	return dto, nil
}

// ClientTypeName is BaseItem.GetClientTypeName (the DTO Type).
func ClientTypeName(it *Item) string {
	switch it.Kind {
	case model.KindPlaylistsFolder:
		return model.KindManualPlaylistsFolder
	}
	if it.IsFolder && it.ChannelID != "" && it.Kind != model.KindChannel && it.Kind != model.KindSeason && it.Kind != model.KindSeries {
		return model.KindChannelFolderItem
	}
	return it.Kind
}

func (c *dtoCtx) build(it *Item, opts model.DtoOptions, u *jf.User, owner *Item) (*model.BaseItemDto, error) {
	dto := &model.BaseItemDto{ServerId: jf.SystemID()}
	if it.ChannelID != "" {
		dto.SourceType = "Channel"
	}
	if opts.ContainsField("People") && supportsPeople(it) {
		if err := c.attachPeople(dto, it, u); err != nil {
			return nil, err
		}
	}
	if opts.ContainsField("PrimaryImageAspectRatio") {
		dto.PrimaryImageAspectRatio = primaryImageAspectRatio(it)
	}
	if opts.ContainsField("DisplayPreferencesId") {
		dto.DisplayPreferencesId = displayPreferencesID(it)
	}
	if u != nil {
		if err := c.attachUserSpecificInfo(dto, it, u, opts); err != nil {
			return nil, err
		}
	}
	if IsVideoKind(it.Kind) && opts.ContainsField("Trickplay") {
		dto.Trickplay = TrickplayFor(it, u)
	}
	if HasMediaSources(it.Kind) && opts.ContainsField("MediaSources") {
		uid := ""
		if u != nil {
			uid = u.ID
		}
		if ms := MediaSourcesFor(it, uid, c.media); ms != nil {
			dto.MediaSources = ms
		}
	}
	if opts.ContainsField("Studios") {
		dto.Studios = []model.NameGuidPair{}
		for _, s := range it.Studios {
			if s != "" {
				dto.Studios = append(dto.Studios, model.NameGuidPair{Name: s, Id: ByNameID(model.KindStudio, s)})
			}
		}
	}
	if err := c.attachBasicFields(dto, it, owner, opts); err != nil {
		return nil, err
	}
	if opts.ContainsField("CanDelete") {
		dto.CanDelete = model.Ptr(CanDelete(it, u))
	}
	if opts.ContainsField("CanDownload") {
		dto.CanDownload = model.Ptr(CanDownload(it, u))
	}
	if opts.ContainsField("Etag") {
		var ticks int64
		if it.DateLastSaved != nil {
			ticks = jf.ToTicks(*it.DateLastSaved)
		}
		dto.Etag = MD5Guid(strconv.FormatInt(ticks, 10))
	}
	if it.Kind == model.KindAudio {
		has, ok := c.lyrics[NormalizeID(it.ID)]
		if !ok {
			has = lyrics([]*Item{it})[NormalizeID(it.ID)]
		}
		dto.HasLyrics = model.Ptr(has)
	}
	return dto, nil
}

func supportsPeople(it *Item) bool {
	switch it.Kind {
	case model.KindPerson, model.KindGenre, model.KindMusicGenre, model.KindStudio, model.KindYear, model.KindUserView,
		model.KindCollectionFolder, model.KindMusicArtist, model.KindBasePluginFolder:
		return false
	}
	return true
}

// displayPreferencesID is BaseItem.DisplayPreferencesId (the item id; user
// views use their own).
func displayPreferencesID(it *Item) string { return it.ID }

func (c *dtoCtx) attachUserSpecificInfo(dto *model.BaseItemDto, it *Item, u *jf.User, opts model.DtoOptions) error {
	d := c.userData[it.ID]
	if d == nil && opts.EnableUserData {
		var err error
		if d, err = GetUserData(u.ID, it); err != nil {
			return err
		}
	}
	if it.IsFolder {
		if opts.EnableUserData {
			ud, err := UserDataDto(it, d, dto, u, opts)
			if err != nil {
				return err
			}
			dto.UserData = ud
		}
		if dto.ChildCount == nil && it.ChannelID == "" {
			if it.Kind == model.KindMusicAlbum || it.Kind == model.KindSeason || it.Kind == model.KindPlaylist {
				dto.ChildCount = dto.RecursiveItemCount
				if it.Kind == model.KindPlaylist && dto.ChildCount == nil {
					n, err := recursiveChildCount(it, u)
					if err != nil {
						return err
					}
					dto.ChildCount = &n
				}
			}
			if opts.ContainsField("ChildCount") && dto.ChildCount == nil {
				n, err := childCount(it, u)
				if err != nil {
					return err
				}
				dto.ChildCount = &n
			}
		}
		if opts.ContainsField("CumulativeRunTimeTicks") {
			dto.CumulativeRunTimeTicks = it.RunTimeTicks
		}
		if opts.ContainsField("DateLastMediaAdded") {
			dto.DateLastMediaAdded = dateOrMin(it.DateLastMediaAdded)
		}
	} else if opts.EnableUserData {
		ud, err := UserDataDto(it, d, dto, u, opts)
		if err != nil {
			return err
		}
		dto.UserData = ud
	}
	if opts.ContainsField("PlayAccess") {
		dto.PlayAccess = model.Ptr(PlayAccess(u))
	}
	return nil
}

// dateOrMin formats a non-nullable DateTime (DateTime.MinValue when unset).
func dateOrMin(t *time.Time) *string {
	if t == nil {
		s := "0001-01-01T00:00:00.0000000Z"
		return &s
	}
	return model.DatePtr(t)
}

// childCount is DtoService.GetChildCount / Folder.GetChildCount.
func childCount(it *Item, u *jf.User) (int, error) {
	switch it.Kind {
	case model.KindSeries:
		return CountItems(&model.InternalItemsQuery{UserID: u.ID, SeriesPresentationUniqueKey: it.PresentationUniqueKey, IncludeItemTypes: []string{model.KindSeason}, IsVirtualItem: model.Ptr(false)})
	}
	q := NewUserQuery(u)
	q.Recursive = false
	q.Limit = model.Ptr(0)
	q.DtoOptions = model.NewDtoOptions(false)
	_, n, err := FolderItems(it, q, u)
	return n, err
}

func (c *dtoCtx) attachPeople(dto *model.BaseItemDto, it *Item, u *jf.User) error {
	people, err := GetPeople(it.ID)
	if err != nil {
		return err
	}
	rank := func(t string) int {
		switch t {
		case "Actor":
			return 0
		case "GuestStar":
			return 1
		case "Director":
			return 2
		case "Writer":
			return 3
		case "Producer", "Composer":
			return 4
		}
		return 10
	}
	// OrderBy(SortOrder ?? int.MaxValue).ThenBy(type rank), stable
	sortStable(people, func(a, b PersonInfo) bool {
		sa, sb := 1<<31-1, 1<<31-1
		if a.SortOrder != nil {
			sa = *a.SortOrder
		}
		if b.SortOrder != nil {
			sb = *b.SortOrder
		}
		if sa != sb {
			return sa < sb
		}
		return rank(a.Type) < rank(b.Type)
	})
	dto.People = []model.BaseItemPerson{}
	// Fetch cast and crew in batches. Cache missing IDs as well so repeated
	// credits and other items on the same page don't repeat the lookup.
	var ids []string
	for _, p := range people {
		id := ByNameID(model.KindPerson, p.Name)
		if _, known := c.items[id]; !known {
			ids = append(ids, id)
			c.items[id] = nil
		}
	}
	persons, err := GetItems(ids)
	if err != nil {
		return err
	}
	for _, person := range persons {
		c.items[person.ID] = person
	}
	for _, p := range people {
		bp := model.BaseItemPerson{Id: ByNameID(model.KindPerson, p.Name), Name: p.Name, Role: p.Role, Type: p.Type}
		if bp.Type == "" {
			bp.Type = "Unknown"
		}
		person := c.items[bp.Id]
		if person == nil || !IsVisible(person, u) {
			// Keep a stable link without exposing the person's artwork.
			dto.People = append(dto.People, bp)
			continue
		}
		if img := person.GetImage("Primary", 0); img != nil {
			tag := ImageTag(person, *img)
			bp.PrimaryImageTag = tag
			if img.BlurHash != "" {
				bp.ImageBlurHashes = map[string]map[string]string{"Primary": {tag: img.BlurHash}}
				if dto.ImageBlurHashes == nil {
					dto.ImageBlurHashes = map[string]map[string]string{}
				}
				if dto.ImageBlurHashes["Primary"] == nil {
					dto.ImageBlurHashes["Primary"] = map[string]string{}
				}
				dto.ImageBlurHashes["Primary"][tag] = img.BlurHash
			}
		}
		dto.People = append(dto.People, bp)
	}
	return nil
}

func sortStable[T any](s []T, less func(a, b T) bool) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && less(s[j], s[j-1]); j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// tagAndBlurhash is DtoService.GetTagAndFillBlurhash.
func tagAndBlurhash(dto *model.BaseItemDto, it *Item, img ImageInfo) string {
	tag := ImageTag(it, img)
	if img.BlurHash != "" {
		if dto.ImageBlurHashes == nil {
			dto.ImageBlurHashes = map[string]map[string]string{}
		}
		if dto.ImageBlurHashes[img.Type] == nil {
			dto.ImageBlurHashes[img.Type] = map[string]string{}
		}
		dto.ImageBlurHashes[img.Type][tag] = img.BlurHash
	}
	return tag
}

func tagsAndBlurhashes(dto *model.BaseItemDto, it *Item, imageType string, images []ImageInfo) []string {
	tags := []string{}
	hashes := map[string]string{}
	for _, img := range images {
		tag := ImageTag(it, img)
		tags = append(tags, tag)
		if img.BlurHash != "" {
			hashes[tag] = img.BlurHash
		}
	}
	if len(hashes) > 0 {
		if dto.ImageBlurHashes == nil {
			dto.ImageBlurHashes = map[string]map[string]string{}
		}
		dto.ImageBlurHashes[imageType] = hashes
	}
	return tags
}

func firstN(images []ImageInfo, n int) []ImageInfo {
	if n < len(images) {
		return images[:n]
	}
	return images
}

func (c *dtoCtx) attachBasicFields(dto *model.BaseItemDto, it *Item, owner *Item, opts model.DtoOptions) error {
	if opts.ContainsField("DateCreated") {
		dto.DateCreated = model.DatePtr(it.DateCreated)
	}
	if opts.ContainsField("Settings") {
		dto.LockedFields = append([]string{}, it.LockedFields...)
		dto.LockData = model.Ptr(it.IsLocked)
		dto.ForcedSortName = it.ForcedSortName
	}
	dto.Container = it.Data.Container
	dto.EndDate = model.DatePtr(it.EndDate)
	if opts.ContainsField("ExternalUrls") {
		dto.ExternalUrls = externalUrls(it)
	}
	if opts.ContainsField("Tags") {
		dto.Tags = append([]string{}, it.Tags...)
	}
	if IsVideoKind(it.Kind) || it.Kind == model.KindPhoto {
		dto.AspectRatio = it.Data.AspectRatio
	}
	dto.ImageBlurHashes = map[string]map[string]string{}
	if limit := opts.GetImageLimit("Backdrop"); limit > 0 {
		dto.BackdropImageTags = tagsAndBlurhashes(dto, it, "Backdrop", firstN(it.ImagesOf("Backdrop"), limit))
	}
	if opts.ContainsField("Genres") {
		dto.Genres = append([]string{}, it.Genres...)
		dto.GenreItems = []model.NameGuidPair{}
		genreKind := model.KindGenre
		if it.Kind == model.KindAudio || it.Kind == model.KindMusicAlbum || it.Kind == model.KindMusicVideo || it.Kind == model.KindMusicArtist {
			genreKind = model.KindMusicGenre
		}
		for _, g := range it.Genres {
			if g != "" {
				dto.GenreItems = append(dto.GenreItems, model.NameGuidPair{Name: g, Id: ByNameID(genreKind, g)})
			}
		}
	}
	if opts.EnableImages {
		dto.ImageTags = map[string]string{}
		for _, img := range it.Images {
			if AllowsMultipleImages(img.Type) || opts.GetImageLimit(img.Type) <= 0 {
				continue
			}
			dto.ImageTags[img.Type] = tagAndBlurhash(dto, it, img)
		}
	}
	dto.Id = it.ID
	dto.IndexNumber = it.IndexNumber
	dto.ParentIndexNumber = it.ParentIndexNumber
	if it.IsFolder {
		dto.IsFolder = model.Ptr(true)
	} else if HasMediaSources(it.Kind) {
		dto.IsFolder = model.Ptr(false)
	}
	dto.MediaType = it.MediaType
	if dto.MediaType == "" {
		dto.MediaType = model.MediaUnknown
	}
	if it.Kind != model.KindLiveTvProgram {
		dto.LocationType = model.Ptr(it.LocationType())
	}
	if it.Audio != "" {
		dto.Audio = model.Ptr(it.Audio)
	}
	if opts.ContainsField("Settings") {
		if it.PreferredMetadataCountryCode != "" {
			dto.PreferredMetadataCountryCode = model.Ptr(it.PreferredMetadataCountryCode)
		}
		if it.PreferredMetadataLanguage != "" {
			dto.PreferredMetadataLanguage = model.Ptr(it.PreferredMetadataLanguage)
		}
	}
	dto.CriticRating = it.CriticRating
	if it.Kind == model.KindBoxSet || it.Kind == model.KindSeries {
		dto.DisplayOrder = it.Data.DisplayOrder
	}
	switch it.Kind {
	case model.KindCollectionFolder, model.KindUserView, model.KindPlaylistsFolder:
		if ct := it.CollectionType(); ct != "" {
			dto.CollectionType = model.Ptr(ct)
		}
	}
	if opts.ContainsField("RemoteTrailers") {
		dto.RemoteTrailers = append([]model.MediaUrl{}, it.Data.RemoteTrailers...)
	}
	dto.Name = it.Name
	dto.OfficialRating = it.OfficialRating
	if opts.ContainsField("Overview") {
		dto.Overview = it.Overview
	}
	dto.OriginalLanguage = it.Data.OriginalLanguage
	if opts.ContainsField("OriginalTitle") {
		dto.OriginalTitle = it.OriginalTitle
	}
	if opts.ContainsField("ParentId") {
		dto.ParentId = model.GID(it.DisplayParentID())
	}
	c.addInheritedImages(dto, it, opts, owner)
	if opts.ContainsField("Path") {
		dto.Path = it.Path
	}
	if opts.ContainsField("EnableMediaSourceDisplay") {
		dto.EnableMediaSourceDisplay = model.Ptr(true)
	}
	dto.PremiereDate = model.DatePtr(it.PremiereDate)
	dto.ProductionYear = it.ProductionYear
	if opts.ContainsField("ProviderIds") {
		dto.ProviderIds = map[string]string{}
		for k, v := range it.ProviderIDs {
			dto.ProviderIds[k] = v
		}
	}
	dto.RunTimeTicks = it.RunTimeTicks
	if opts.ContainsField("SortName") {
		dto.SortName = it.SortName
	}
	if opts.ContainsField("CustomRating") {
		dto.CustomRating = it.CustomRating
	}
	if opts.ContainsField("Taglines") {
		dto.Taglines = []string{}
		if it.Tagline != "" {
			dto.Taglines = []string{it.Tagline}
		}
	}
	dto.Type = ClientTypeName(it)
	if it.CommunityRating != nil && *it.CommunityRating > 0 {
		dto.CommunityRating = it.CommunityRating
	}
	if it.Data.IsPlaceHolder {
		dto.IsPlaceHolder = model.Ptr(true)
	}
	if it.LUFS != nil {
		v := -18 - *it.LUFS
		dto.NormalizationGain = &v
	} else if it.NormalizationGain != nil {
		dto.NormalizationGain = it.NormalizationGain
	}
	if it.Kind == model.KindAudio {
		dto.Album = it.Album
		if it.ExtraType != "" {
			dto.ExtraType = model.Ptr(it.ExtraType)
		}
		if album := c.albumOf(it); album != nil {
			dto.AlbumId = model.GID(album.ID)
			if img := album.GetImage("Primary", 0); img != nil {
				dto.AlbumPrimaryImageTag = tagAndBlurhash(dto, album, *img)
			}
		}
	}
	if hasArtist(it) {
		dto.Artists = append([]string{}, it.Artists...)
		dto.ArtistItems = c.artistPairs(it.Artists)
	}
	if hasAlbumArtist(it) {
		if len(it.AlbumArtists) > 0 {
			dto.AlbumArtist = it.AlbumArtists[0]
		}
		dto.AlbumArtists = c.artistPairs(it.AlbumArtists)
	}
	if (IsVideoKind(it.Kind) || it.Kind == model.KindAudioBook || it.Kind == model.KindAudio) && opts.ContainsField("Chapters") {
		chapters, err := GetChapters(it.ID)
		if err != nil {
			return err
		}
		for i := range chapters {
			if chapters[i].ImagePath != "" {
				chapters[i].ImageTag = ImageTag(it, ImageInfo{Path: chapters[i].ImagePath, DateModified: chapters[i].ImageDateModified.Time})
			}
		}
		if chapters == nil {
			chapters = []model.ChapterInfo{}
		}
		dto.Chapters = chapters
	}
	if IsVideoKind(it.Kind) {
		vt := it.Data.VideoType
		if vt == "" {
			vt = "VideoFile"
		}
		dto.VideoType = model.Ptr(vt)
		if it.Data.Video3DFormat != "" {
			dto.Video3DFormat = model.Ptr(it.Data.Video3DFormat)
		}
		if it.Data.IsoType != "" {
			dto.IsoType = model.Ptr(it.Data.IsoType)
		}
		if it.Data.HasSubtitles {
			dto.HasSubtitles = model.Ptr(true)
		}
		if n := len(it.Data.AdditionalParts); n > 0 {
			dto.PartCount = model.Ptr(n + 1)
		}
		if opts.ContainsField("MediaSourceCount") {
			if n := 1 + len(it.Data.LocalAlternateVersions) + len(it.Data.LinkedAlternateVersions); n != 1 {
				dto.MediaSourceCount = model.Ptr(n)
			}
		}
		if it.ExtraType != "" {
			dto.ExtraType = model.Ptr(it.ExtraType)
		}
	}
	if opts.ContainsField("MediaStreams") && HasMediaSources(it.Kind) {
		streams, ok := c.media.Streams(it.ID)
		if !ok {
			var err error
			if streams, err = GetMediaStreams(it.ID); err != nil {
				return err
			}
		}
		if streams == nil {
			streams = []model.MediaStream{}
		}
		dto.MediaStreams = streams
	}
	if opts.ContainsField("SpecialFeatureCount") || opts.ContainsField("LocalTrailerCount") {
		extras, err := c.extras(it)
		if err != nil {
			return err
		}
		if opts.ContainsField("SpecialFeatureCount") {
			n := 0
			for _, e := range extras {
				if isDisplayExtraType(e.ExtraType) {
					n++
				}
			}
			dto.SpecialFeatureCount = &n
		}
		if opts.ContainsField("LocalTrailerCount") {
			n := 0
			if it.Kind == model.KindMovie || it.Kind == model.KindSeries || it.Kind == model.KindBoxSet || it.Kind == model.KindMusicVideo || it.Kind == model.KindTrailer {
				n = len(it.Data.LocalTrailerIds)
			}
			for _, e := range extras {
				if e.ExtraType == "Trailer" && !containsID(it.Data.LocalTrailerIds, e.ID) {
					n++
				}
			}
			dto.LocalTrailerCount = &n
		}
	}
	if it.Kind == model.KindEpisode {
		dto.IndexNumberEnd = it.Data.IndexNumberEnd
		dto.SeriesName = it.SeriesName
		if opts.ContainsField("SpecialEpisodeNumbers") {
			dto.AirsAfterSeasonNumber = it.Data.AirsAfterSeasonNumber
			dto.AirsBeforeEpisodeNumber = it.Data.AirsBeforeEpisodeNumber
			dto.AirsBeforeSeasonNumber = it.Data.AirsBeforeSeasonNumber
		}
		dto.SeasonName = it.SeasonName
		dto.SeasonId = model.GID(it.SeasonID)
		dto.SeriesId = model.GID(it.SeriesID)
		if series := c.item(it.SeriesID); series != nil {
			if img := series.GetImage("Primary", 0); img != nil {
				dto.SeriesPrimaryImageTag = tagAndBlurhash(dto, series, *img)
			}
			if dto.ImageTags == nil || dto.ImageTags["Primary"] == "" {
				dto.PrimaryImageAspectRatio = primaryImageAspectRatio(series)
			}
			if opts.ContainsField("SeriesStudio") && len(series.Studios) > 0 {
				dto.SeriesStudio = series.Studios[0]
			}
		}
	}
	if it.Kind == model.KindSeries {
		dto.AirDays = append([]string{}, it.Data.AirDays...)
		dto.AirTime = it.Data.AirTime
		dto.Status = it.Data.Status
	}
	if it.Kind == model.KindSeason {
		dto.SeriesName = it.SeriesName
		dto.SeriesId = model.GID(it.SeriesID)
		if series := c.item(it.SeriesID); series != nil {
			if opts.ContainsField("SeriesStudio") && len(series.Studios) > 0 {
				dto.SeriesStudio = series.Studios[0]
			}
			if img := series.GetImage("Primary", 0); img != nil {
				dto.SeriesPrimaryImageTag = tagAndBlurhash(dto, series, *img)
			}
			if dto.ImageTags == nil || dto.ImageTags["Primary"] == "" {
				dto.PrimaryImageAspectRatio = primaryImageAspectRatio(series)
			}
		}
	}
	if it.Kind == model.KindMusicVideo {
		if it.Album != "" {
			ids, _ := QueryItemIDs(&model.InternalItemsQuery{IncludeItemTypes: []string{model.KindMusicAlbum}, Name: it.Album, Limit: model.Ptr(1)})
			if len(ids) > 0 {
				dto.AlbumId = model.GID(ids[0])
			}
		}
		dto.Album = it.Album
	}
	if it.Kind == model.KindBook || it.Kind == model.KindAudioBook {
		dto.SeriesName = it.Data.SeriesName
	}
	if opts.ContainsField("ProductionLocations") && (len(it.ProductionLocations) > 0 || it.Kind == model.KindMovie) {
		dto.ProductionLocations = append([]string{}, it.ProductionLocations...)
	}
	if opts.ContainsField("Width") && it.Width != nil && *it.Width > 0 {
		dto.Width = it.Width
	}
	if opts.ContainsField("Height") && it.Height != nil && *it.Height > 0 {
		dto.Height = it.Height
	}
	if opts.ContainsField("IsHD") && it.IsHD() {
		dto.IsHD = model.Ptr(true)
	}
	if it.Kind == model.KindPhoto {
		d := it.Data
		dto.CameraMake, dto.CameraModel, dto.Software = d.CameraMake, d.CameraModel, d.Software
		dto.ExposureTime, dto.FocalLength, dto.Aperture, dto.ShutterSpeed = d.ExposureTime, d.FocalLength, d.Aperture, d.ShutterSpeed
		if d.Orientation != "" {
			dto.ImageOrientation = model.Ptr(d.Orientation)
		}
		dto.Latitude, dto.Longitude, dto.Altitude, dto.IsoSpeedRating = d.Latitude, d.Longitude, d.Altitude, d.IsoSpeedRating
		if album := c.item(it.ParentID); album != nil && album.Kind == model.KindPhotoAlbum {
			dto.Album = album.Name
			dto.AlbumId = model.GID(album.ID)
		}
	}
	dto.ChannelId = model.GID(it.ChannelID)
	return nil
}

func containsID(ids []string, id string) bool {
	for _, x := range ids {
		if NormalizeID(x) == id {
			return true
		}
	}
	return false
}

// isDisplayExtraType is BaseItem.DisplayExtraTypes.
func isDisplayExtraType(t string) bool {
	switch t {
	case "Unknown", "BehindTheScenes", "Clip", "DeletedScene", "Interview", "Sample", "Scene", "Featurette", "Short":
		return true
	}
	return false
}

func hasArtist(it *Item) bool {
	switch it.Kind {
	case model.KindAudio, model.KindMusicAlbum, model.KindMusicVideo, model.KindAudioBook:
		return true
	}
	return false
}

func hasAlbumArtist(it *Item) bool {
	return it.Kind == model.KindAudio || it.Kind == model.KindMusicAlbum
}

// albumOf is Audio.AlbumEntity (the parent MusicAlbum).
func (c *dtoCtx) albumOf(it *Item) *Item {
	p := c.item(it.ParentID)
	for depth := 0; p != nil && depth < 4; depth++ {
		if p.Kind == model.KindMusicAlbum {
			return p
		}
		p = c.item(p.ParentID)
	}
	return nil
}

// artistPairs is the ArtistItems/AlbumArtists lookup (LibraryManager.GetArtists):
// only artists that exist as MusicArtist items.
func (c *dtoCtx) artistPairs(names []string) []model.NameGuidPair {
	out := []model.NameGuidPair{}
	seen := map[string]bool{}
	for _, name := range names {
		if strings.TrimSpace(name) == "" || seen[name] {
			continue
		}
		seen[name] = true
		id, ok := c.artists[name]
		if !ok {
			var rows []struct{ Id string }
			_ = jf.QueryRows(&rows, `SELECT Id FROM BaseItems WHERE Type = ? AND Name = ? LIMIT 1`, TypeName(model.KindMusicArtist), name)
			if len(rows) > 0 {
				id = rows[0].Id
			}
			c.artists[name] = id
		}
		if id != "" {
			out = append(out, model.NameGuidPair{Name: name, Id: id})
		}
	}
	return out
}

// extras returns the item's extras (BaseItem.GetExtras): items owned by it.
func (c *dtoCtx) extras(it *Item) ([]*Item, error) {
	if len(it.ExtraIDs) == 0 {
		return nil, nil
	}
	return GetItems(it.ExtraIDs)
}

// A page of movies can have one folder per title. Batch the first level
// of inherited artwork instead of loading each folder during DTO creation.
func (c *dtoCtx) preloadMovieParents(items []*Item, opts model.DtoOptions) {
	logo, thumb := opts.GetImageLimit("Logo") > 0, opts.GetImageLimit("Thumb") > 0
	if !logo && !thumb {
		return
	}
	var ids []string
	for _, it := range items {
		if it.Kind != model.KindMovie || ((!logo || it.GetImage("Logo", 0) != nil) && (!thumb || it.GetImage("Thumb", 0) != nil)) {
			continue
		}
		id := NormalizeID(it.DisplayParentID())
		if _, ok := c.items[id]; !ok && id != "" && id != PlaceholderID {
			c.items[id] = nil
			ids = append(ids, id)
		}
	}
	parents, err := GetItems(ids)
	if err != nil {
		// Leave individual lookups available if a batch fails.
		for _, id := range ids {
			delete(c.items, id)
		}
		return
	}
	for _, parent := range parents {
		c.items[parent.ID] = parent
	}
}

// imageDisplayParent is DtoService.GetImageDisplayParent.
func (c *dtoCtx) imageDisplayParent(current, original *Item) *Item {
	if current.Kind == model.KindMusicAlbum && len(current.AlbumArtists) > 0 {
		pairs := c.artistPairs(current.AlbumArtists[:1])
		if len(pairs) > 0 {
			if a := c.item(pairs[0].Id); a != nil {
				return a
			}
		}
	}
	var parent *Item
	if id := current.DisplayParentID(); id != "" {
		parent = c.item(id)
	}
	if parent == nil && current.OwnerID != "" {
		parent = c.item(current.OwnerID)
	}
	if parent == nil {
		switch original.Kind {
		case model.KindUserRootFolder, model.KindUserView, model.KindAggregateFolder, model.KindCollectionFolder, model.KindChannel:
		default:
			parent = c.collectionFolderOf(original)
		}
	}
	return parent
}

func (c *dtoCtx) collectionFolderOf(it *Item) *Item {
	if c.cfs == nil {
		c.cfs, _ = loadItems(`WHERE Type = ?`, TypeName(model.KindCollectionFolder))
	}
	for _, cf := range c.cfs {
		for _, pf := range cf.Data.PhysicalFolderIds {
			if pf == it.TopParentID {
				return cf
			}
		}
	}
	return nil
}

// addInheritedImages is DtoService.AddInheritedImages.
func (c *dtoCtx) addInheritedImages(dto *model.BaseItemDto, it *Item, opts model.DtoOptions, owner *Item) {
	if !it.SupportsInheritedParentImages() {
		return
	}
	logoLimit := opts.GetImageLimit("Logo")
	thumbLimit := opts.GetImageLimit("Thumb")
	backdropLimit := opts.GetImageLimit("Backdrop")
	if logoLimit == 0 && thumbLimit == 0 && backdropLimit == 0 {
		return
	}
	has := func(t string) bool { return dto.ImageTags != nil && dto.ImageTags[t] != "" }
	var parent *Item
	isFirst := true
	for guard := 0; guard < 32 && ((!has("Logo") && logoLimit > 0) || (!has("Thumb") && thumbLimit > 0) || (parent != nil && parent.Kind == model.KindSeries)); guard++ {
		if parent == nil && isFirst {
			parent = c.imageDisplayParent(it, it)
			if parent == nil {
				parent = owner
			}
		}
		if parent == nil {
			break
		}
		if logoLimit > 0 && !has("Logo") && dto.ParentLogoItemId == nil {
			if img := parent.GetImage("Logo", 0); img != nil {
				dto.ParentLogoItemId = model.GID(parent.ID)
				dto.ParentLogoImageTag = tagAndBlurhash(dto, parent, *img)
			}
		}
		if thumbLimit > 0 && !has("Thumb") && (dto.ParentThumbItemId == nil || parent.Kind == model.KindSeries) && parent.Kind != model.KindCollectionFolder && parent.Kind != model.KindUserView {
			if img := parent.GetImage("Thumb", 0); img != nil {
				dto.ParentThumbItemId = model.GID(parent.ID)
				dto.ParentThumbImageTag = tagAndBlurhash(dto, parent, *img)
			}
		}
		if backdropLimit > 0 && len(dto.BackdropImageTags) == 0 && len(dto.ParentBackdropImageTags) == 0 {
			if imgs := firstN(parent.ImagesOf("Backdrop"), backdropLimit); len(imgs) > 0 {
				dto.ParentBackdropItemId = model.GID(parent.ID)
				dto.ParentBackdropImageTags = tagsAndBlurhashes(dto, parent, "Backdrop", imgs)
			}
		}
		isFirst = false
		if !parent.SupportsInheritedParentImages() {
			break
		}
		parent = c.imageDisplayParent(parent, it)
	}
}

// primaryImageAspectRatio is DtoService.GetPrimaryImageAspectRatio.
func primaryImageAspectRatio(it *Item) *float64 {
	img := it.GetImage("Primary", 0)
	if img == nil {
		return nil
	}
	if img.IsLocalFile() && img.Width > 0 && img.Height > 0 {
		v := float64(img.Width) / float64(img.Height)
		return &v
	}
	v := defaultPrimaryImageAspectRatio(it)
	return &v
}

// defaultPrimaryImageAspectRatio is BaseItem.GetDefaultPrimaryImageAspectRatio.
func defaultPrimaryImageAspectRatio(it *Item) float64 {
	switch it.Kind {
	case model.KindPerson, model.KindYear, model.KindSeason, model.KindSeries, model.KindMovie, model.KindTrailer, model.KindBoxSet:
		return 2.0 / 3
	case model.KindStudio, model.KindEpisode:
		return 16.0 / 9
	case model.KindAudio, model.KindGenre, model.KindMusicGenre, model.KindMusicArtist, model.KindMusicAlbum, model.KindPlaylist:
		return 1
	case model.KindPhoto:
		if it.Width != nil && it.Height != nil && *it.Width > 0 && *it.Height > 0 {
			return float64(*it.Width) / float64(*it.Height)
		}
	}
	return 0
}

// externalUrls is ProviderManager.GetExternalUrls for the built-in
// providers (IMDb, TMDb, TVDb, MusicBrainz).
func externalUrls(it *Item) []model.ExternalUrl {
	out := []model.ExternalUrl{}
	get := func(k string) string {
		for key, v := range it.ProviderIDs {
			if strings.EqualFold(key, k) {
				return v
			}
		}
		return ""
	}
	if v := get("Imdb"); v != "" {
		out = append(out, model.ExternalUrl{Name: "IMDb", Url: "https://www.imdb.com/title/" + v})
	}
	if v := get("Tmdb"); v != "" {
		switch it.Kind {
		case model.KindMovie:
			out = append(out, model.ExternalUrl{Name: "TheMovieDb", Url: "https://www.themoviedb.org/movie/" + v})
		case model.KindSeries:
			out = append(out, model.ExternalUrl{Name: "TheMovieDb", Url: "https://www.themoviedb.org/tv/" + v})
		case model.KindPerson:
			out = append(out, model.ExternalUrl{Name: "TheMovieDb", Url: "https://www.themoviedb.org/person/" + v})
		case model.KindBoxSet:
			out = append(out, model.ExternalUrl{Name: "TheMovieDb", Url: "https://www.themoviedb.org/collection/" + v})
		}
	}
	if v := get("Tvdb"); v != "" && it.Kind == model.KindSeries {
		out = append(out, model.ExternalUrl{Name: "TheTVDB", Url: "https://www.thetvdb.com/?tab=series&id=" + v})
	}
	if v := get("MusicBrainzArtist"); v != "" {
		out = append(out, model.ExternalUrl{Name: "MusicBrainz", Url: "https://musicbrainz.org/artist/" + v})
	}
	if v := get("MusicBrainzAlbum"); v != "" {
		out = append(out, model.ExternalUrl{Name: "MusicBrainz", Url: "https://musicbrainz.org/release/" + v})
	}
	return out
}

// relatedItemKinds is DtoService._relatedItemKinds.
var relatedItemKinds = map[string][]string{
	model.KindGenre:       {model.KindAudio, model.KindEpisode, model.KindMovie, model.KindLiveTvProgram, model.KindMusicAlbum, model.KindMusicArtist, model.KindMusicVideo, model.KindSeries, model.KindTrailer},
	model.KindMusicArtist: {model.KindAudio, model.KindMusicAlbum, model.KindMusicVideo},
	model.KindMusicGenre:  {model.KindAudio, model.KindMusicAlbum, model.KindMusicArtist, model.KindMusicVideo},
	model.KindPerson:      {model.KindAudio, model.KindEpisode, model.KindMovie, model.KindLiveTvProgram, model.KindMusicAlbum, model.KindMusicArtist, model.KindMusicVideo, model.KindSeries, model.KindTrailer},
	model.KindStudio:      {model.KindAudio, model.KindEpisode, model.KindMovie, model.KindLiveTvProgram, model.KindMusicAlbum, model.KindMusicArtist, model.KindMusicVideo, model.KindSeries, model.KindTrailer},
	model.KindYear:        {model.KindAudio, model.KindEpisode, model.KindMovie, model.KindLiveTvProgram, model.KindMusicAlbum, model.KindMusicArtist, model.KindMusicVideo, model.KindSeries, model.KindTrailer},
}

// setItemByNameInfo is DtoService.SetItemByNameInfo(dto, user).
func setItemByNameInfo(dto *model.BaseItemDto, u *jf.User) error {
	kinds, ok := relatedItemKinds[dto.Type]
	if !ok {
		return nil
	}
	q := NewUserQuery(u)
	q.Recursive = true
	q.IncludeItemTypes = kinds
	switch dto.Type {
	case model.KindGenre, model.KindMusicGenre:
		q.GenreIds = []string{dto.Id}
	case model.KindMusicArtist:
		q.ArtistIds = []string{dto.Id}
	case model.KindPerson:
		q.PersonIds = []string{dto.Id}
	case model.KindStudio:
		q.StudioIds = []string{dto.Id}
	case model.KindYear:
		y, err := strconv.Atoi(dto.Name)
		if err != nil {
			return nil
		}
		q.Years = []int{y}
	}
	c, err := GetItemCounts(q)
	if err != nil {
		return err
	}
	dto.AlbumCount, dto.ArtistCount, dto.EpisodeCount = &c.AlbumCount, &c.ArtistCount, &c.EpisodeCount
	dto.MovieCount, dto.MusicVideoCount, dto.ProgramCount = &c.MovieCount, &c.MusicVideoCount, &c.ProgramCount
	dto.SeriesCount, dto.SongCount, dto.TrailerCount = &c.SeriesCount, &c.SongCount, &c.TrailerCount
	total := c.TotalItemCount()
	dto.ChildCount = &total
	return nil
}
