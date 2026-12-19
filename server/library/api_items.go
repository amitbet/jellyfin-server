// Port of Jellyfin.Api/Controllers/ItemsController.cs.
package library

import (
	"slices"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	route("GET", "/Items", jf.Authenticated, getItems)
	route("GET", "/Users/{userId}/Items", jf.Authenticated, getItems)
	route("GET", "/UserItems/Resume", jf.Authenticated, getResumeItems)
	route("GET", "/Users/{userId}/Items/Resume", jf.Authenticated, getResumeItems)
	route("GET", "/UserItems/{itemId}/UserData", jf.Authenticated, getItemUserData)
	route("GET", "/Users/{userId}/Items/{itemId}/UserData", jf.Authenticated, getItemUserData)
	route("POST", "/UserItems/{itemId}/UserData", jf.Authenticated, updateItemUserData)
	route("POST", "/Users/{userId}/Items/{itemId}/UserData", jf.Authenticated, updateItemUserData)
}

// itemsQueryFromRequest maps the /Items query string onto an
// InternalItemsQuery (ItemsController.GetItems).
func itemsQueryFromRequest(c *jf.Ctx, u *jf.User, opts model.DtoOptions) *model.InternalItemsQuery {
	q := NewUserQuery(u)
	q.IsPlayed = c.QueryBool("isPlayed")
	q.MediaTypes = enumList(c, "mediaTypes", []string{model.MediaUnknown, model.MediaVideo, model.MediaAudio, model.MediaPhoto, model.MediaBook})
	q.IncludeItemTypes = kindList(c, "includeItemTypes")
	q.ExcludeItemTypes = kindList(c, "excludeItemTypes")
	q.Recursive = qBoolDefault(c, "recursive", false)
	q.OrderBy = orderBy(c)
	q.IsFavorite = c.QueryBool("isFavorite")
	q.Limit = qInt(c, "limit")
	q.StartIndex = qInt(c, "startIndex")
	q.IsMissing = c.QueryBool("isMissing")
	q.IsUnaired = c.QueryBool("isUnaired")
	q.CollapseBoxSetItems = c.QueryBool("collapseBoxSetItems")
	q.NameLessThan = c.Query("nameLessThan")
	q.NameStartsWith = c.Query("nameStartsWith")
	q.NameStartsWithOrGreater = c.Query("nameStartsWithOrGreater")
	q.HasImdbId = c.QueryBool("hasImdbId")
	q.IsPlaceHolder = c.QueryBool("isPlaceHolder")
	q.IsLocked = c.QueryBool("isLocked")
	q.MinWidth, q.MinHeight, q.MaxWidth, q.MaxHeight = qInt(c, "minWidth"), qInt(c, "minHeight"), qInt(c, "maxWidth"), qInt(c, "maxHeight")
	q.Is3D = c.QueryBool("is3D")
	q.HasTvdbId = c.QueryBool("hasTvdbId")
	q.HasTmdbId = c.QueryBool("hasTmdbId")
	q.IsMovie, q.IsSeries, q.IsNews, q.IsKids, q.IsSports = c.QueryBool("isMovie"), c.QueryBool("isSeries"), c.QueryBool("isNews"), c.QueryBool("isKids"), c.QueryBool("isSports")
	q.HasOverview = c.QueryBool("hasOverview")
	q.HasOfficialRating = c.QueryBool("hasOfficialRating")
	q.HasParentalRating = c.QueryBool("hasParentalRating")
	q.HasSpecialFeature = c.QueryBool("hasSpecialFeature")
	q.HasSubtitles = c.QueryBool("hasSubtitles")
	q.AudioLanguages = c.QueryAll("audioLanguages")
	q.SubtitleLanguages = c.QueryAll("subtitleLanguages")
	if len(q.SubtitleLanguages) > 0 && q.HasSubtitles != nil {
		if *q.HasSubtitles {
			q.HasSubtitles = nil
		} else {
			q.SubtitleLanguages = nil
		}
	}
	q.HasThemeSong = c.QueryBool("hasThemeSong")
	q.HasThemeVideo = c.QueryBool("hasThemeVideo")
	q.HasTrailer = c.QueryBool("hasTrailer")
	q.IsHD = c.QueryBool("isHd")
	q.Is4K = c.QueryBool("is4K")
	q.Tags = pipeList(c, "tags")
	q.OfficialRatings = pipeList(c, "officialRatings")
	q.Genres = pipeList(c, "genres")
	q.ArtistIds = idList(c, "artistIds")
	q.AlbumArtistIds = idList(c, "albumArtistIds")
	q.ContributingArtistIds = idList(c, "contributingArtistIds")
	q.GenreIds = idList(c, "genreIds")
	q.StudioIds = idList(c, "studioIds")
	q.Person = c.Query("person")
	q.PersonIds = idList(c, "personIds")
	q.PersonTypes = c.QueryAll("personTypes")
	q.Years = intList(c, "years")
	q.ImageTypes = enumList(c, "imageTypes", model.ImageTypeNames)
	q.VideoTypes = enumList(c, "videoTypes", model.VideoTypes)
	q.AdjacentTo = qID(c, "adjacentTo")
	q.ItemIds = idList(c, "ids")
	q.MinCommunityRating = qFloat(c, "minCommunityRating")
	q.MinCriticRating = qFloat(c, "minCriticRating")
	q.ParentId = NormalizeID(c.Query("parentId"))
	q.IndexNumber = qInt(c, "indexNumber")
	q.ParentIndexNumber = qInt(c, "parentIndexNumber")
	q.EnableTotalRecordCount = qBoolDefault(c, "enableTotalRecordCount", true)
	q.ExcludeItemIds = idList(c, "excludeItemIds")
	q.DtoOptions = opts
	q.SearchTerm = c.Query("searchTerm")
	q.MinDateLastSaved = qDate(c, "minDateLastSaved")
	q.MinDateLastSavedForUser = qDate(c, "minDateLastSavedForUser")
	q.MinPremiereDate = qDate(c, "minPremiereDate")
	q.MaxPremiereDate = qDate(c, "maxPremiereDate")
	if len(q.ItemIds) > 0 || q.SearchTerm != "" {
		q.CollapseBoxSetItems = model.Ptr(false)
	}
	for _, f := range enumList(c, "filters", []string{model.FilterIsFolder, model.FilterIsNotFolder, model.FilterIsUnplayed, model.FilterIsPlayed, model.FilterIsFavorite, model.FilterIsResumable, model.FilterLikes, model.FilterDislikes, model.FilterIsFavoriteOrLikes}) {
		switch f {
		case model.FilterDislikes:
			q.IsLiked = model.Ptr(false)
		case model.FilterIsFavorite:
			q.IsFavorite = model.Ptr(true)
		case model.FilterIsFavoriteOrLikes:
			q.IsFavoriteOrLiked = model.Ptr(true)
		case model.FilterIsFolder:
			q.IsFolder = model.Ptr(true)
		case model.FilterIsNotFolder:
			q.IsFolder = model.Ptr(false)
		case model.FilterIsPlayed:
			q.IsPlayed = model.Ptr(true)
		case model.FilterIsResumable:
			q.IsResumable = model.Ptr(true)
		case model.FilterIsUnplayed:
			q.IsPlayed = model.Ptr(false)
		case model.FilterLikes:
			q.IsLiked = model.Ptr(true)
		}
	}
	if s := enumList(c, "seriesStatus", model.SeriesStatuses); len(s) > 0 {
		q.SeriesStatuses = s
	}
	locs := []string{model.LocationFileSystem, model.LocationRemote, model.LocationVirtual, model.LocationOffline}
	if slices.Contains(enumList(c, "excludeLocationTypes", locs), model.LocationVirtual) {
		q.IsVirtualItem = model.Ptr(false)
	}
	if lt := enumList(c, "locationTypes", locs); len(lt) > 0 && len(lt) < 4 {
		q.IsVirtualItem = model.Ptr(slices.Contains(lt, model.LocationVirtual))
	}
	if r := c.Query("minOfficialRating"); r != "" {
		q.MinParentalRating = RatingScoreFor(r)
	}
	if r := c.Query("maxOfficialRating"); r != "" {
		q.MaxParentalRating = RatingScoreFor(r)
	}
	if artists := pipeList(c, "artists"); len(artists) > 0 {
		q.ArtistIds = nil
		for _, name := range artists {
			if a, err := GetOrCreateByName(model.KindMusicArtist, name); err == nil && a != nil {
				q.ArtistIds = append(q.ArtistIds, a.ID)
			}
		}
	}
	if ex := idList(c, "excludeArtistIds"); len(ex) > 0 {
		q.ExcludeArtistIds = ex
	}
	if ids := idList(c, "albumIds"); len(ids) > 0 {
		q.AlbumIds = ids
	}
	if albums := pipeList(c, "albums"); len(albums) > 0 {
		q.AlbumIds = nil
		for _, name := range albums {
			ids, _ := QueryItemIDs(&model.InternalItemsQuery{IncludeItemTypes: []string{model.KindMusicAlbum}, Name: name, Limit: model.Ptr(1)})
			q.AlbumIds = append(q.AlbumIds, ids...)
		}
	}
	if studios := pipeList(c, "studios"); len(studios) > 0 {
		q.StudioIds = nil
		for _, name := range studios {
			if s, err := GetOrCreateByName(model.KindStudio, name); err == nil && s != nil {
				q.StudioIds = append(q.StudioIds, s.ID)
			}
		}
	}
	if len(q.OrderBy) == 0 && len(q.ArtistIds) > 0 && len(q.IncludeItemTypes) == 1 && q.IncludeItemTypes[0] == model.KindMusicAlbum {
		q.OrderBy = []model.OrderBy{{SortBy: model.SortProductionYear, Order: model.Descending}, {SortBy: model.SortSortName, Order: model.Ascending}}
	}
	return q
}

func getItems(c *jf.Ctx) (*wasmserver.Response, error) {
	isAPIKey := c.Auth != nil && c.Auth.IsAPIKey
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	if !isAPIKey && u == nil {
		return nil, jf.BadRequest("userId is required")
	}
	opts := dtoOptions(c)
	if u != nil && len(u.Policy.AllowedTags) > 0 && !opts.ContainsField("Tags") {
		opts.Fields = append(opts.Fields, "Tags")
	}
	includeTypes := kindList(c, "includeItemTypes")
	parentID := NormalizeID(c.Query("parentId"))
	if len(includeTypes) == 1 && includeTypes[0] == model.KindBoxSet {
		parentID = ""
	}
	var parent *Item
	if parentID != "" {
		if parent, err = GetItem(parentID); err != nil {
			return nil, err
		}
		if parent == nil {
			return nil, jf.NotFound("Item not found")
		}
	}
	folder := parent
	if folder == nil || !(folder.IsFolder || folder.Kind == model.KindPlaylistsFolder) {
		if folder, err = GetItem(UserRootFolderID); err != nil {
			return nil, err
		}
		if folder == nil {
			return nil, jf.NotFound("root folder missing")
		}
	}
	if parent == nil {
		parent = folder
	}
	recursive := c.QueryBool("recursive")
	if recursive == nil && folder.Kind == model.KindCollectionFolder && len(includeTypes) > 0 {
		recursive = model.Ptr(true)
	}
	if folder.CollectionType() == model.CollectionPlaylists {
		recursive = model.Ptr(true)
		includeTypes = []string{model.KindPlaylist}
	}
	if parent.Kind != model.KindUserRootFolder && !isAPIKey && u != nil && !IsVisibleStandalone(parent, u) {
		return nil, jf.Unauthorized(u.Name + " is not permitted to access Library " + parent.Name + ".")
	}
	ids := idList(c, "ids")
	startIndex := qInt(c, "startIndex")
	if (recursive != nil && *recursive) || len(ids) > 0 || parent.Kind != model.KindUserRootFolder {
		q := itemsQueryFromRequest(c, u, opts)
		q.IncludeItemTypes = includeTypes
		if recursive != nil {
			q.Recursive = *recursive
		}
		q.ParentId = parentID
		if parentID == "" {
			q.ParentId = ""
		}
		items, total, err := FolderItems(folder, q, u)
		if err != nil {
			return nil, err
		}
		return dtoResult(items, total, startIndex, opts, u)
	}
	// folder.GetChildren(user, true) of the user root
	var kids []*Item
	if u != nil {
		if kids, err = userRootChildren(u); err != nil {
			return nil, err
		}
	} else {
		if kids, err = Children(UserRootFolderID); err != nil {
			return nil, err
		}
	}
	return dtoResult(kids, len(kids), startIndex, opts, u)
}

func getResumeItems(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := requireUserFor(c)
	if err != nil {
		return nil, err
	}
	opts := dtoOptions(c)
	parentID := NormalizeID(c.Query("parentId"))
	var ancestors []string
	if parentID == "" && len(u.Configuration.LatestItemsExcludes) > 0 {
		kids, err := userRootChildren(u)
		if err != nil {
			return nil, err
		}
		for _, k := range kids {
			if !slices.Contains(u.Configuration.LatestItemsExcludes, k.ID) {
				ancestors = append(ancestors, k.ID)
			}
		}
	}
	var exclude []string
	if qBoolDefault(c, "excludeActiveSessions", false) {
		exclude = activeSessionItems(u.ID)
	}
	q := NewUserQuery(u)
	q.OrderBy = []model.OrderBy{{SortBy: model.SortDatePlayed, Order: model.Descending}}
	q.IsResumable = model.Ptr(true)
	q.StartIndex, q.Limit = qInt(c, "startIndex"), qInt(c, "limit")
	q.ParentId = parentID
	q.Recursive = true
	q.DtoOptions = opts
	q.MediaTypes = enumList(c, "mediaTypes", []string{model.MediaUnknown, model.MediaVideo, model.MediaAudio, model.MediaPhoto, model.MediaBook})
	q.IsVirtualItem = model.Ptr(false)
	q.CollapseBoxSetItems = model.Ptr(false)
	q.EnableTotalRecordCount = qBoolDefault(c, "enableTotalRecordCount", true)
	q.AncestorIds = ancestors
	q.IncludeItemTypes = kindList(c, "includeItemTypes")
	q.ExcludeItemTypes = kindList(c, "excludeItemTypes")
	q.SearchTerm = c.Query("searchTerm")
	q.ExcludeItemIds = exclude
	items, total, err := QueryItems(q)
	if err != nil {
		return nil, err
	}
	return dtoResult(items, total, q.StartIndex, opts, u)
}

// activeSessionItems lists items the user is playing in other sessions.
func activeSessionItems(userID string) []string {
	sessions, err := jf.ListSessions()
	if err != nil {
		return nil
	}
	var out []string
	for _, s := range sessions {
		if s.UserID == userID && len(s.NowPlayingItem) > 0 {
			var item struct{ Id string }
			if jsonUnmarshal(s.NowPlayingItem, &item) == nil && item.Id != "" {
				out = append(out, NormalizeID(item.Id))
				if s.PlayState.MediaSourceID != nil {
					out = append(out, NormalizeID(*s.PlayState.MediaSourceID))
				}
			}
		}
	}
	return out
}

func getItemUserData(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := requireUserFor(c)
	if err != nil {
		return nil, err
	}
	id, err := routeID(c, "itemId")
	if err != nil {
		return nil, err
	}
	it, err := itemForUser(id, u)
	if err != nil {
		return nil, err
	}
	d, err := GetUserData(u.ID, it)
	if err != nil {
		return nil, err
	}
	dto, err := UserDataDto(it, d, nil, u, model.NewDtoOptions(true))
	if err != nil {
		return nil, err
	}
	return jf.JSON(dto)
}

func updateItemUserData(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := requireUserFor(c)
	if err != nil {
		return nil, err
	}
	id, err := routeID(c, "itemId")
	if err != nil {
		return nil, err
	}
	var body model.UpdateUserItemDataDto
	if err := c.Bind(&body); err != nil {
		return nil, err
	}
	it, err := itemForUser(id, u)
	if err != nil {
		return nil, err
	}
	d, err := ApplyUserDataUpdate(u.ID, it, body, "UpdateUserData")
	if err != nil {
		return nil, err
	}
	dto, err := UserDataDto(it, d, nil, u, model.NewDtoOptions(true))
	if err != nil {
		return nil, err
	}
	return jf.JSON(dto)
}
