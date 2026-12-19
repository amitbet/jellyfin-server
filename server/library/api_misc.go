// Ports of the smaller library controllers: Jellyfin.Api/Controllers/
// FilterController.cs, SearchController.cs (+ Library/SearchEngine.cs),
// SuggestionsController.cs, InstantMixController.cs (+ Library/MusicManager.cs),
// TrailersController.cs, MoviesController.cs, ItemRefreshController.cs,
// ItemLookupController.cs, ChannelsController.cs (no channels) and
// LiveTvController.cs (recording and tuner discovery placeholders).
package library

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	route("GET", "/Items/Filters", jf.Authenticated, getQueryFiltersLegacy)
	route("GET", "/Items/Filters2", jf.Authenticated, getQueryFilters)
	route("GET", "/Search/Hints", jf.Authenticated, getSearchHints)
	route("GET", "/Items/Suggestions", jf.Authenticated, getSuggestions)
	route("GET", "/Users/{userId}/Suggestions", jf.Authenticated, getSuggestions)
	for _, p := range []string{"/Songs/{itemId}/InstantMix", "/Albums/{itemId}/InstantMix", "/Playlists/{itemId}/InstantMix", "/Artists/{itemId}/InstantMix", "/Items/{itemId}/InstantMix"} {
		route("GET", p, jf.Authenticated, getInstantMixFromItem)
	}
	route("GET", "/MusicGenres/{name}/InstantMix", jf.Authenticated, getInstantMixFromGenreName)
	route("GET", "/Artists/InstantMix", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		c.Params["itemid"] = c.Query("id")
		return getInstantMixFromItem(c)
	})
	route("GET", "/MusicGenres/InstantMix", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		c.Params["itemid"] = c.Query("id")
		return getInstantMixFromItem(c)
	})
	route("GET", "/Trailers", jf.Authenticated, getTrailers)
	route("GET", "/Movies/Recommendations", jf.Authenticated, getMovieRecommendations)

	route("POST", "/Items/{itemId}/Refresh", jf.Elevated, refreshItem)
	route("GET", "/Items/{itemId}/ExternalIdInfos", jf.Elevated, getExternalIDInfos)
	for _, t := range []string{"Movie", "Trailer", "MusicVideo", "Series", "BoxSet", "MusicArtist", "MusicAlbum", "Person", "Book"} {
		kind := t
		route("POST", "/Items/RemoteSearch/"+t, jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
			body, _ := c.Req.Bytes()
			res, err := RemoteSearchHook(kind, body)
			if err != nil {
				return nil, err
			}
			if res == nil {
				res = []any{}
			}
			return jf.JSON(res)
		})
	}
	route("POST", "/Items/RemoteSearch/Apply/{itemId}", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		id, err := routeID(c, "itemId")
		if err != nil {
			return nil, err
		}
		if it, err := GetItem(id); err != nil {
			return nil, err
		} else if it == nil {
			return nil, jf.NotFound("Item not found")
		}
		body, _ := c.Req.Bytes()
		if err := ApplyRemoteSearchHook(id, body, qBoolDefault(c, "replaceAllImages", true)); err != nil {
			return nil, err
		}
		return noContent()
	})

	// Channels: no channel plugins are available.
	route("GET", "/Channels", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return resultOf(nil, 0, qInt(c, "startIndex")) })
	route("GET", "/Channels/Features", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return jf.JSON([]any{}) })
	route("GET", "/Channels/{channelId}/Features", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("Channel not found")
	})
	route("GET", "/Channels/{channelId}/Items", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("Channel not found")
	})
	route("GET", "/Channels/Items/Latest", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return resultOf(nil, 0, nil) })

	registerLiveTv()
}

// aggregateTail resolves a folder query the way Folder.GetItemList does
// for a recursive query and returns the SQL tail (FROM ... WHERE).
func aggregateTail(folder *Item, q *model.InternalItemsQuery) (string, []any, error) {
	if folder.Kind != model.KindUserRootFolder && folder.Kind != model.KindAggregateFolder {
		if err := setTopParentIdsOrAncestors(q, []*Item{folder}); err != nil {
			return "", nil, err
		}
	}
	if q.UserID != "" {
		if err := addUserToQuery(q); err != nil {
			return "", nil, err
		}
	}
	b := &sqlb{}
	b.add("b.Id <> ?", PlaceholderID)
	translateQuery(q, b)
	return "FROM BaseItems b WHERE " + b.where(), b.args, nil
}

func getQueryFiltersLegacy(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	include := kindList(c, "includeItemTypes")
	empty := model.QueryFiltersLegacy{Genres: []string{}, Tags: []string{}, OfficialRatings: []string{}, Years: []int{}}
	var folder *Item
	if !(len(include) == 1 && slices.Contains([]string{model.KindBoxSet, model.KindPlaylist, model.KindTrailer, model.KindProgram}, include[0])) {
		pid := NormalizeID(c.Query("parentId"))
		if pid == "" {
			pid = UserRootFolderID
		}
		if folder, err = GetItem(pid); err != nil {
			return nil, err
		}
	}
	if folder == nil || !folder.IsFolder {
		return jf.JSON(empty)
	}
	q := NewUserQuery(u)
	q.MediaTypes = enumList(c, "mediaTypes", []string{model.MediaUnknown, model.MediaVideo, model.MediaAudio, model.MediaPhoto, model.MediaBook})
	q.IncludeItemTypes = include
	q.Recursive = true
	tail, args, err := aggregateTail(folder, q)
	if err != nil {
		return nil, err
	}
	res := empty
	var years []struct{ Y int }
	if err := jf.QueryRows(&years, `SELECT DISTINCT b.ProductionYear AS Y `+tail+` AND b.ProductionYear > 0 ORDER BY 1`, args...); err != nil {
		return nil, err
	}
	for _, y := range years {
		res.Years = append(res.Years, y.Y)
	}
	var ratings []struct{ R string }
	if err := jf.QueryRows(&ratings, `SELECT MIN(b.OfficialRating) AS R `+tail+` AND trim(COALESCE(b.OfficialRating, '')) <> '' GROUP BY lower(b.OfficialRating) ORDER BY 1`, args...); err != nil {
		return nil, err
	}
	for _, r := range ratings {
		res.OfficialRatings = append(res.OfficialRatings, r.R)
	}
	values := func(t int) ([]string, error) {
		var rows []struct{ V string }
		err := jf.QueryRows(&rows, `SELECT MIN(v.Value) AS V FROM ItemValues v JOIN ItemValuesMap m ON m.ItemValueId = v.ItemValueId WHERE v.Type = ? AND m.ItemId IN (SELECT b.Id `+tail+`) GROUP BY lower(v.Value) ORDER BY 1`, append([]any{t}, args...)...)
		out := []string{}
		for _, r := range rows {
			out = append(out, r.V)
		}
		return out, err
	}
	if res.Genres, err = values(ivGenre); err != nil {
		return nil, err
	}
	if res.Tags, err = values(ivTags); err != nil {
		return nil, err
	}
	return jf.JSON(res)
}

func getQueryFilters(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	include := kindList(c, "includeItemTypes")
	var parent *Item
	if !(len(include) == 1 && slices.Contains([]string{model.KindBoxSet, model.KindPlaylist, model.KindTrailer, model.KindProgram}, include[0])) {
		if pid := NormalizeID(c.Query("parentId")); pid != "" {
			if parent, err = itemForUser(pid, u); err != nil {
				return nil, err
			}
		}
	}
	q := NewUserQuery(u)
	q.IncludeItemTypes = include
	q.IsAiring, q.IsMovie, q.IsSports = c.QueryBool("isAiring"), c.QueryBool("isMovie"), c.QueryBool("isSports")
	q.IsKids, q.IsNews, q.IsSeries = c.QueryBool("isKids"), c.QueryBool("isNews"), c.QueryBool("isSeries")
	recursive := qBoolDefault(c, "recursive", true)
	if recursive || (parent != nil && (parent.Kind == model.KindUserView || parent.Kind == model.KindCollectionFolder)) {
		if parent != nil {
			q.AncestorIds = []string{parent.ID}
		}
	} else if parent != nil {
		q.ParentId = parent.ID
	}
	kind := model.KindGenre
	if len(include) == 1 && slices.Contains([]string{model.KindMusicAlbum, model.KindMusicVideo, model.KindMusicArtist, model.KindAudio}, include[0]) {
		kind = model.KindMusicGenre
	}
	res, _, err := QueryItemValues(q, GenreValueTypes, kind)
	if err != nil {
		return nil, err
	}
	out := model.QueryFilters{Genres: []model.NameGuidPair{}, Tags: []string{}, AudioLanguages: []model.NameValuePair{}, SubtitleLanguages: []model.NameValuePair{}}
	// QueryItemValues has already applied the user and parent restrictions.
	q.GroupByPresentationUniqueKey = false
	tail, args := buildQuery(q, nil)
	var tags []struct{ Value string }
	if err := jf.QueryRows(&tags, `SELECT DISTINCT v.Value FROM ItemValues v JOIN ItemValuesMap m ON m.ItemValueId=v.ItemValueId WHERE v.Type=? AND m.ItemId IN (SELECT b.Id `+tail+`) ORDER BY v.Value COLLATE NOCASE`, append([]any{ivTags}, args...)...); err != nil {
		return nil, err
	}
	for _, tag := range tags {
		out.Tags = append(out.Tags, tag.Value)
	}
	if slices.Contains(include, model.KindSeries) || slices.Contains(include, model.KindSeason) {
		q.IncludeItemTypes = append(slices.Clone(include), model.KindEpisode)
	}
	if slices.Contains(q.IncludeItemTypes, model.KindMovie) || slices.Contains(q.IncludeItemTypes, model.KindEpisode) {
		q.IncludeVersions = true
		tail, args = buildQuery(q, nil)
		var rows []struct {
			StreamType int
			Language   string
		}
		if err := jf.QueryRows(&rows, `SELECT DISTINCT StreamType, COALESCE(NULLIF(Language,''),'und') AS Language FROM MediaStreamInfos WHERE StreamType IN (0,2) AND ItemId IN (SELECT b.Id `+tail+`)`, args...); err != nil {
			return nil, err
		}
		for _, row := range rows {
			pair := model.NameValuePair{Name: row.Language, Value: row.Language}
			if culture := jf.FindLanguageInfo(row.Language); culture != nil {
				pair.Name = culture.DisplayName + " (" + row.Language + ")"
			}
			if row.StreamType == model.StreamAudio.Number() {
				out.AudioLanguages = append(out.AudioLanguages, pair)
			} else {
				out.SubtitleLanguages = append(out.SubtitleLanguages, pair)
			}
		}
		byName := func(a, b model.NameValuePair) int { return strings.Compare(a.Name, b.Name) }
		slices.SortFunc(out.AudioLanguages, byName)
		slices.SortFunc(out.SubtitleLanguages, byName)
	}
	for _, r := range res {
		out.Genres = append(out.Genres, model.NameGuidPair{Name: r.Item.Name, Id: r.Item.ID})
	}
	return jf.JSON(out)
}

// getSearchHints is SearchController.GetSearchHints / SearchEngine.
func getSearchHints(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	term := strings.TrimSpace(c.Query("searchTerm"))
	if term == "" {
		return nil, jf.BadRequest("The searchTerm field is required.")
	}
	term = RemoveDiacritics(term)
	exclude := kindList(c, "excludeItemTypes")
	include := kindList(c, "includeItemTypes")
	mediaTypes := enumList(c, "mediaTypes", []string{model.MediaUnknown, model.MediaVideo, model.MediaAudio, model.MediaPhoto, model.MediaBook})
	includeMedia := qBoolDefault(c, "includeMedia", true)
	addIfMissing := func(list *[]string, k string) {
		if !slices.Contains(*list, k) {
			*list = append(*list, k)
		}
	}
	exclude = append(exclude, model.KindYear, model.KindFolder)
	byNameRule := func(flag string, kinds ...string) {
		if qBoolDefault(c, flag, true) && (len(include) == 0 || slices.Contains(include, kinds[0])) {
			if !includeMedia {
				for _, k := range kinds {
					addIfMissing(&include, k)
				}
			}
		} else {
			for _, k := range kinds {
				addIfMissing(&exclude, k)
			}
		}
	}
	byNameRule("includeGenres", model.KindGenre, model.KindMusicGenre)
	byNameRule("includePeople", model.KindPerson)
	byNameRule("includeStudios", model.KindStudio)
	byNameRule("includeArtists", model.KindMusicArtist)
	addIfMissing(&exclude, model.KindCollectionFolder)
	addIfMissing(&exclude, model.KindFolder)
	if len(include) > 0 {
		exclude, mediaTypes = nil, nil
	}
	parentID := NormalizeID(c.Query("parentId"))
	q := NewUserQuery(u)
	q.SearchTerm = term
	q.ExcludeItemTypes = exclude
	q.IncludeItemTypes = include
	q.Limit = qInt(c, "limit")
	q.IncludeItemsByName = model.Ptr(parentID == "")
	q.ParentId = parentID
	q.OrderBy = []model.OrderBy{{SortBy: model.SortSortName, Order: model.Ascending}}
	q.Recursive = true
	q.IsKids, q.IsMovie, q.IsNews, q.IsSeries, q.IsSports = c.QueryBool("isKids"), c.QueryBool("isMovie"), c.QueryBool("isNews"), c.QueryBool("isSeries"), c.QueryBool("isSports")
	q.MediaTypes = mediaTypes
	q.EnableTotalRecordCount = false
	var items []*Item
	if len(q.IncludeItemTypes) == 1 && q.IncludeItemTypes[0] == model.KindMusicArtist {
		if q.ParentId != "" {
			q.AncestorIds = []string{q.ParentId}
			q.ParentId = ""
		}
		q.IncludeItemsByName = model.Ptr(true)
		q.IncludeItemTypes = nil
		res, _, err := QueryItemValues(q, AllArtistsValueTypes, model.KindMusicArtist)
		if err != nil {
			return nil, err
		}
		for _, r := range res {
			items = append(items, r.Item)
		}
	} else {
		if items, _, err = QueryItems(q); err != nil {
			return nil, err
		}
		if u != nil {
			items = slices.DeleteFunc(items, func(it *Item) bool { return !IsVisible(it, u) })
		}
	}
	total := len(items)
	if s := qInt(c, "startIndex"); s != nil {
		items = items[min(*s, len(items)):]
	}
	ctx := newDtoCtx()
	hints := []model.SearchHint{}
	for _, it := range items {
		hints = append(hints, searchHint(ctx, it))
	}
	return jf.JSON(model.SearchHintResult{SearchHints: hints, TotalRecordCount: total})
}

func searchHint(ctx *dtoCtx, it *Item) model.SearchHint {
	h := model.SearchHint{Name: it.Name, IndexNumber: it.IndexNumber, ParentIndexNumber: it.ParentIndexNumber, Id: it.ID, ItemId: it.ID,
		Type: ClientTypeName(it), MediaType: it.MediaType, MatchedTerm: "", RunTimeTicks: it.RunTimeTicks, ProductionYear: it.ProductionYear,
		ChannelId: model.GID(it.ChannelID), EndDate: model.DatePtr(it.EndDate), Artists: []string{}}
	if h.MediaType == "" {
		h.MediaType = model.MediaUnknown
	}
	if it.IsFolder {
		h.IsFolder = model.Ptr(true)
	}
	if img := it.GetImage("Primary", 0); img != nil {
		h.PrimaryImageTag = ImageTag(it, *img)
		h.PrimaryImageAspectRatio = primaryImageAspectRatio(it)
	}
	parents := func() []*Item {
		var out []*Item
		p := ctx.item(it.ParentID)
		for guard := 0; p != nil && guard < 16; guard++ {
			out = append(out, p)
			p = ctx.item(p.ParentID)
		}
		return out
	}()
	withImage := func(t string, kinds ...string) *Item {
		if it.HasImage(t) {
			return it
		}
		for _, p := range parents {
			if (len(kinds) == 0 || slices.Contains(kinds, p.Kind)) && p.HasImage(t) {
				return p
			}
		}
		return nil
	}
	thumb := withImage("Thumb")
	if thumb != nil {
		h.ThumbImageTag = ImageTag(thumb, *thumb.GetImage("Thumb", 0))
		h.ThumbImageItemId = thumb.ID
	}
	if bd := withImage("Backdrop"); bd != nil {
		h.BackdropImageTag = ImageTag(bd, *bd.GetImage("Backdrop", 0))
		h.BackdropImageItemId = bd.ID
	}
	switch it.Kind {
	case model.KindEpisode, model.KindSeason:
		h.Series = it.SeriesName
	case model.KindLiveTvProgram:
		h.StartDate = model.DatePtr(it.StartDate)
	case model.KindSeries:
		h.Status = it.Data.Status
	case model.KindMusicAlbum:
		h.Artists = append([]string{}, it.Artists...)
		if len(it.AlbumArtists) > 0 {
			h.AlbumArtist = it.AlbumArtists[0]
		}
	case model.KindAudio:
		if len(it.AlbumArtists) > 0 {
			h.AlbumArtist = it.AlbumArtists[0]
		}
		h.Artists = append([]string{}, it.Artists...)
		if album := ctx.albumOf(it); album != nil {
			h.Album = album.Name
			h.AlbumId = model.GID(album.ID)
		} else {
			h.Album = it.Album
		}
	}
	return h
}

func getSuggestions(c *jf.Ctx) (*wasmserver.Response, error) {
	var u *jf.User
	if id := c.Param("userId"); id != "" || c.Query("userId") != "" {
		var err error
		if u, err = userFor(c); err != nil {
			return nil, err
		}
	}
	opts := allFieldsOptions(c)
	q := NewUserQuery(u)
	q.OrderBy = []model.OrderBy{{SortBy: model.SortRandom, Order: model.Descending}}
	q.MediaTypes = enumList(c, "mediaType", []string{model.MediaUnknown, model.MediaVideo, model.MediaAudio, model.MediaPhoto, model.MediaBook})
	q.IncludeItemTypes = kindList(c, "type")
	q.IsVirtualItem = model.Ptr(false)
	q.StartIndex, q.Limit = qInt(c, "startIndex"), qInt(c, "limit")
	q.DtoOptions = opts
	q.EnableTotalRecordCount = qBoolDefault(c, "enableTotalRecordCount", false)
	q.Recursive = true
	items, total, err := QueryItems(q)
	if err != nil {
		return nil, err
	}
	return dtoResult(items, total, q.StartIndex, opts, u)
}

// instantMixFromGenres is MusicManager.GetInstantMixFromGenres.
func instantMixFromGenres(genres []string, u *jf.User) ([]*Item, error) {
	var ids []string
	seen := map[string]bool{}
	for _, g := range genres {
		k := strings.ToLower(g)
		if g == "" || seen[k] {
			continue
		}
		seen[k] = true
		mg, err := GetOrCreateByName(model.KindMusicGenre, g)
		if err == nil && mg != nil {
			ids = append(ids, mg.ID)
		}
	}
	return instantMixFromGenreIDs(ids, u)
}

func instantMixFromGenreIDs(ids []string, u *jf.User) ([]*Item, error) {
	q := NewUserQuery(u)
	q.IncludeItemTypes = []string{model.KindAudio}
	q.GenreIds = ids
	q.Limit = model.Ptr(200)
	q.OrderBy = []model.OrderBy{{SortBy: model.SortRandom, Order: model.Ascending}}
	q.EnableTotalRecordCount = false
	if len(ids) == 0 {
		return nil, nil
	}
	items, _, err := QueryItems(q)
	return items, err
}

// InstantMix is MusicManager.GetInstantMixFromItem.
func InstantMix(it *Item, u *jf.User) ([]*Item, error) {
	switch it.Kind {
	case model.KindMusicGenre:
		return instantMixFromGenreIDs([]string{it.ID}, u)
	case model.KindPlaylist, model.KindMusicAlbum, model.KindMusicArtist:
		return instantMixFromGenres(it.Genres, u)
	case model.KindAudio:
		mix, err := instantMixFromGenres(it.Genres, u)
		if err != nil {
			return nil, err
		}
		out := []*Item{it}
		for _, m := range mix {
			if m.ID != it.ID {
				out = append(out, m)
			}
		}
		return out, nil
	}
	if it.IsFolder {
		tail, args, err := aggregateTail(it, &model.InternalItemsQuery{UserID: uid(u), IncludeItemTypes: []string{model.KindAudio}})
		if err != nil {
			return nil, err
		}
		var rows []struct{ V string }
		if err := jf.QueryRows(&rows, `SELECT DISTINCT v.Value AS V FROM ItemValues v JOIN ItemValuesMap m ON m.ItemValueId = v.ItemValueId WHERE v.Type = 2 AND m.ItemId IN (SELECT b.Id `+tail+`) LIMIT 500`, args...); err != nil {
			return nil, err
		}
		genres := append([]string{}, it.Genres...)
		for _, r := range rows {
			genres = append(genres, r.V)
		}
		return instantMixFromGenres(genres, u)
	}
	return nil, nil
}

func instantMixResult(c *jf.Ctx, items []*Item, u *jf.User) (*wasmserver.Response, error) {
	opts := dtoOptions(c)
	total := len(items)
	if l := qInt(c, "limit"); l != nil && *l < len(items) {
		items = items[:max(*l, 0)]
	}
	dtos, err := ToDtos(items, opts, u)
	if err != nil {
		return nil, err
	}
	return resultOf(dtos, total, nil)
}

func getInstantMixFromItem(c *jf.Ctx) (*wasmserver.Response, error) {
	u, it, err := optionalUserAndItem(c)
	if err != nil {
		return nil, err
	}
	items, err := InstantMix(it, u)
	if err != nil {
		return nil, err
	}
	return instantMixResult(c, items, u)
}

func getInstantMixFromGenreName(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	items, err := instantMixFromGenres([]string{c.Param("name")}, u)
	if err != nil {
		return nil, err
	}
	return instantMixResult(c, items, u)
}

func getTrailers(c *jf.Ctx) (*wasmserver.Response, error) {
	// TrailersController: GetItems with includeItemTypes = Trailer
	if c.Req.QueryAll == nil {
		c.Req.QueryAll = map[string][]string{}
	}
	for k := range c.Req.QueryAll {
		if strings.EqualFold(k, "includeItemTypes") {
			delete(c.Req.QueryAll, k)
		}
	}
	for k := range c.Req.Query {
		if strings.EqualFold(k, "includeItemTypes") {
			delete(c.Req.Query, k)
		}
	}
	c.Req.QueryAll["includeItemTypes"] = []string{model.KindTrailer}
	if c.Req.Query == nil {
		c.Req.Query = map[string]string{}
	}
	c.Req.Query["includeItemTypes"] = model.KindTrailer
	return getItems(c)
}

func getMovieRecommendations(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	opts := dtoOptions(c)
	categoryLimit, itemLimit := 5, 8
	if n := qInt(c, "categoryLimit"); n != nil {
		categoryLimit = *n
	}
	if n := qInt(c, "itemLimit"); n != nil {
		itemLimit = *n
	}
	parentID := NormalizeID(c.Query("parentId"))
	kinds := []string{model.KindMovie}
	if cfg := serverConfig(); cfg != nil && cfg.EnableExternalContentInSuggestions {
		kinds = append(kinds, model.KindTrailer, model.KindLiveTvProgram)
	}
	list := func(q *model.InternalItemsQuery) ([]*Item, error) {
		q.EnableTotalRecordCount = false
		items, _, err := QueryItems(q)
		if err != nil {
			return nil, err
		}
		if u != nil {
			items = slices.DeleteFunc(items, func(it *Item) bool { return !IsVisible(it, u) })
		}
		return items, nil
	}
	q := NewUserQuery(u)
	q.IncludeItemTypes = []string{model.KindMovie}
	q.OrderBy = []model.OrderBy{{SortBy: model.SortDatePlayed, Order: model.Descending}, {SortBy: model.SortRandom, Order: model.Descending}}
	q.Limit = model.Ptr(7)
	q.ParentId = parentID
	q.Recursive = true
	q.IsPlayed = model.Ptr(true)
	recent, err := list(q)
	if err != nil {
		return nil, err
	}
	var recentIDs []string
	for _, r := range recent {
		recentIDs = append(recentIDs, r.ID)
	}
	lq := NewUserQuery(u)
	lq.IncludeItemTypes = kinds
	lq.IsMovie = model.Ptr(true)
	lq.OrderBy = []model.OrderBy{{SortBy: model.SortRandom, Order: model.Descending}}
	lq.Limit = model.Ptr(10)
	lq.IsFavoriteOrLiked = model.Ptr(true)
	lq.ExcludeItemIds = recentIDs
	lq.EnableGroupByMetadataKey = true
	lq.ParentId = parentID
	lq.Recursive = true
	liked, err := list(lq)
	if err != nil {
		return nil, err
	}
	mostRecent := recent[:min(6, len(recent))]
	peopleOf := func(directors bool) ([]string, error) {
		var names []string
		seen := map[string]bool{}
		for _, m := range mostRecent {
			people, err := GetPeople(m.ID)
			if err != nil {
				return nil, err
			}
			for _, p := range people {
				isDir := p.Type == "Director"
				if directors != isDir || (!directors && p.ListOrder != nil && *p.ListOrder > 3) {
					continue
				}
				if k := strings.ToLower(p.Name); !seen[k] {
					seen[k] = true
					names = append(names, p.Name)
				}
			}
		}
		return names, nil
	}
	directors, err := peopleOf(true)
	if err != nil {
		return nil, err
	}
	actors, err := peopleOf(false)
	if err != nil {
		return nil, err
	}
	type gen func() (*model.RecommendationDto, bool, error)
	similar := func(baseline []*Item, typ string) gen {
		i := 0
		return func() (*model.RecommendationDto, bool, error) {
			for i < len(baseline) {
				b := baseline[i]
				i++
				sq := NewUserQuery(u)
				sq.Limit = model.Ptr(itemLimit)
				sq.IncludeItemTypes = kinds
				sq.IsMovie = model.Ptr(true)
				sq.EnableGroupByMetadataKey = true
				items, err := list(sq)
				if err != nil {
					return nil, false, err
				}
				if len(items) > 0 {
					dtos, err := ToDtos(items, opts, u)
					if err != nil {
						return nil, false, err
					}
					return &model.RecommendationDto{BaselineItemName: b.Name, CategoryId: b.ID, RecommendationType: typ, Items: dtos}, true, nil
				}
			}
			return nil, false, nil
		}
	}
	withPerson := func(names []string, director bool, typ string) gen {
		i := 0
		return func() (*model.RecommendationDto, bool, error) {
			for i < len(names) {
				name := names[i]
				i++
				pq := NewUserQuery(u)
				pq.Person = name
				pq.Limit = model.Ptr(itemLimit + 2)
				if director {
					pq.PersonTypes = []string{"Director"}
				}
				pq.IncludeItemTypes = kinds
				pq.IsMovie = model.Ptr(true)
				pq.EnableGroupByMetadataKey = true
				items, err := list(pq)
				if err != nil {
					return nil, false, err
				}
				seen := map[string]bool{}
				var dedup []*Item
				for _, it := range items {
					key := it.ProviderIDs["Imdb"]
					if key == "" {
						key = NewID()
					}
					if !seen[key] {
						seen[key] = true
						dedup = append(dedup, it)
					}
				}
				dedup = dedup[:min(itemLimit, len(dedup))]
				if len(dedup) > 0 {
					dtos, err := ToDtos(dedup, opts, u)
					if err != nil {
						return nil, false, err
					}
					return &model.RecommendationDto{BaselineItemName: name, CategoryId: MD5Guid(name), RecommendationType: typ, Items: dtos}, true, nil
				}
			}
			return nil, false, nil
		}
	}
	simRecent := similar(recent, "SimilarToRecentlyPlayed")
	simLiked := similar(liked, "SimilarToLikedItem")
	gens := []gen{simRecent, simRecent, simLiked, simLiked, withPerson(directors, true, "HasDirectorFromRecentlyPlayed"), withPerson(actors, false, "HasActorFromRecentlyPlayed")}
	var cats []model.RecommendationDto
	for len(cats) < categoryLimit {
		allEmpty := true
		for _, g := range gens {
			rec, ok, err := g()
			if err != nil {
				return nil, err
			}
			if ok {
				cats = append(cats, *rec)
				allEmpty = false
				if len(cats) >= categoryLimit {
					break
				}
			}
		}
		if allEmpty {
			break
		}
	}
	order := []string{"SimilarToRecentlyPlayed", "SimilarToLikedItem", "HasDirectorFromRecentlyPlayed", "HasActorFromRecentlyPlayed", "HasLikedDirector", "HasLikedActor"}
	slices.SortStableFunc(cats, func(a, b model.RecommendationDto) int {
		return slices.Index(order, a.RecommendationType) - slices.Index(order, b.RecommendationType)
	})
	if cats == nil {
		cats = []model.RecommendationDto{}
	}
	return jf.JSON(cats)
}

// refreshItem is ItemRefreshController.RefreshItem.
func refreshItem(c *jf.Ctx) (*wasmserver.Response, error) {
	id, err := routeID(c, "itemId")
	if err != nil {
		return nil, err
	}
	it, err := GetItem(id)
	if err != nil {
		return nil, err
	}
	if it == nil {
		return nil, jf.NotFound("Item not found")
	}
	mode := func(name string) string {
		v := c.Query(name)
		if v == "" {
			return "None"
		}
		return v
	}
	opts := RefreshOptions{MetadataRefreshMode: mode("metadataRefreshMode"), ImageRefreshMode: mode("imageRefreshMode"),
		ReplaceAllMetadata: qBoolDefault(c, "replaceAllMetadata", false), ReplaceAllImages: qBoolDefault(c, "replaceAllImages", false),
		RegenerateTrickplay: qBoolDefault(c, "regenerateTrickplay", false), Recursive: true}
	if opts.MetadataRefreshMode == "FullRefresh" && !opts.ReplaceAllMetadata {
		// ItemRefreshController: FullRefresh without replace keeps existing metadata
	}
	if it.Kind == model.KindCollectionFolder || it.Kind == model.KindUserRootFolder || it.Kind == model.KindAggregateFolder {
		lib := ""
		if it.Kind == model.KindCollectionFolder {
			lib = it.ID
		}
		ScanLibraryHook(lib, opts.MetadataRefreshMode == "FullRefresh")
	} else {
		RefreshItemHook(it.ID, opts)
	}
	return noContent()
}

// getExternalIDInfos lists the external id editors (ProviderManager.GetExternalIdInfos).
func getExternalIDInfos(c *jf.Ctx) (*wasmserver.Response, error) {
	id, err := routeID(c, "itemId")
	if err != nil {
		return nil, err
	}
	it, err := GetItem(id)
	if err != nil {
		return nil, err
	}
	if it == nil {
		return nil, jf.NotFound("Item not found")
	}
	return jf.JSON(externalIDInfos(it))
}

func externalIDInfos(it *Item) []model.ExternalIdInfo {
	t := func(s string) *string { return &s }
	switch it.Kind {
	case model.KindMovie, model.KindTrailer:
		return []model.ExternalIdInfo{{Name: "IMDb", Key: "Imdb", Type: t("Movie"), UrlFormatString: "https://www.imdb.com/title/{0}"}, {Name: "TheMovieDb", Key: "Tmdb", Type: t("Movie"), UrlFormatString: "https://www.themoviedb.org/movie/{0}"}}
	case model.KindSeries:
		return []model.ExternalIdInfo{{Name: "IMDb", Key: "Imdb", Type: t("Series"), UrlFormatString: "https://www.imdb.com/title/{0}"}, {Name: "TheMovieDb", Key: "Tmdb", Type: t("Series"), UrlFormatString: "https://www.themoviedb.org/tv/{0}"}, {Name: "TheTVDB", Key: "Tvdb", Type: t("Series"), UrlFormatString: "https://www.thetvdb.com/?tab=series&id={0}"}}
	case model.KindEpisode:
		return []model.ExternalIdInfo{{Name: "IMDb", Key: "Imdb", Type: t("Episode"), UrlFormatString: "https://www.imdb.com/title/{0}"}, {Name: "TheMovieDb", Key: "Tmdb", Type: t("Episode")}}
	case model.KindPerson:
		return []model.ExternalIdInfo{{Name: "IMDb", Key: "Imdb", Type: t("Person"), UrlFormatString: "https://www.imdb.com/name/{0}"}, {Name: "TheMovieDb", Key: "Tmdb", Type: t("Person"), UrlFormatString: "https://www.themoviedb.org/person/{0}"}}
	case model.KindBoxSet:
		return []model.ExternalIdInfo{{Name: "TheMovieDb", Key: "TmdbCollection", Type: t("BoxSet"), UrlFormatString: "https://www.themoviedb.org/collection/{0}"}}
	case model.KindMusicArtist:
		return []model.ExternalIdInfo{{Name: "MusicBrainz", Key: "MusicBrainzArtist", Type: t("Artist"), UrlFormatString: "https://musicbrainz.org/artist/{0}"}}
	case model.KindMusicAlbum:
		return []model.ExternalIdInfo{{Name: "MusicBrainz", Key: "MusicBrainzAlbum", Type: t("Album"), UrlFormatString: "https://musicbrainz.org/release/{0}"}, {Name: "MusicBrainz", Key: "MusicBrainzReleaseGroup", Type: t("ReleaseGroup"), UrlFormatString: "https://musicbrainz.org/release-group/{0}"}}
	case model.KindAudio:
		return []model.ExternalIdInfo{{Name: "MusicBrainz", Key: "MusicBrainzTrack", Type: t("Track"), UrlFormatString: "https://musicbrainz.org/track/{0}"}}
	}
	return []model.ExternalIdInfo{}
}

// ---- Live TV ----

func registerLiveTv() {
	emptyResult := func(c *jf.Ctx) (*wasmserver.Response, error) { return resultOf(nil, 0, qInt(c, "startIndex")) }
	emptyArray := func(c *jf.Ctx) (*wasmserver.Response, error) { return jf.JSON([]any{}) }
	registerLiveSources()
	for _, p := range []string{"/LiveTv/Recordings", "/LiveTv/Recordings/Series",
		"/LiveTv/Recordings/Folders", "/LiveTv/Recordings/Groups", "/LiveTv/Timers", "/LiveTv/SeriesTimers"} {
		route("GET", p, jf.LiveTvAccess, emptyResult)
	}
	for _, p := range []string{"/LiveTv/Timers/Defaults"} {
		route("GET", p, jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) { return jf.JSON(map[string]any{}) })
	}
	for _, p := range []string{"/LiveTv/Tuners/Discvover", "/LiveTv/Tuners/Discover", "/LiveTv/ListingProviders/Lineups", "/LiveTv/ListingProviders/SchedulesDirect/Countries", "/LiveTv/ChannelMappingOptions"} {
		route("GET", p, jf.Elevated, emptyArray)
	}
	notFound := func(c *jf.Ctx) (*wasmserver.Response, error) { return nil, jf.NotFound("Live TV is not enabled") }
	for _, p := range []string{"/LiveTv/Recordings/{recordingId}", "/LiveTv/Timers/{timerId}", "/LiveTv/SeriesTimers/{timerId}", "/LiveTv/Recordings/Groups/{groupId}"} {
		route("GET", p, jf.LiveTvAccess, notFound)
	}
}

var _ = json.Marshal
