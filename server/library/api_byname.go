// Port of Jellyfin.Api/Controllers/GenresController.cs,
// MusicGenresController.cs, StudiosController.cs, PersonsController.cs,
// ArtistsController.cs and YearsController.cs, plus
// RequestHelpers.CreateQueryResult.
package library

import (
	"slices"
	"strconv"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	route("GET", "/Genres", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return getGenresLike(c, "genres") })
	route("GET", "/Genres/{name}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return getByName(c, model.KindGenre) })
	route("GET", "/MusicGenres", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return getGenresLike(c, "musicgenres") })
	route("GET", "/MusicGenres/{name}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return getByName(c, model.KindMusicGenre) })
	route("GET", "/Studios", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return getGenresLike(c, "studios") })
	route("GET", "/Studios/{name}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return getByName(c, model.KindStudio) })
	route("GET", "/Artists", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return getArtists(c, ArtistValueTypes) })
	route("GET", "/Artists/AlbumArtists", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return getArtists(c, AlbumArtistValueTypes) })
	route("GET", "/Artists/{name}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return getByName(c, model.KindMusicArtist) })
	route("GET", "/Persons", jf.Authenticated, getPersons)
	route("GET", "/Persons/{name}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return getByName(c, model.KindPerson) })
	route("GET", "/Years", jf.Authenticated, getYears)
	route("GET", "/Years/{name}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return getByName(c, model.KindYear) })
}

// itemByNameResult is RequestHelpers.CreateQueryResult.
func itemByNameResult(res []ItemValueResult, total int, startIndex *int, opts model.DtoOptions, includeTypes bool, u *jf.User) (*wasmserver.Response, error) {
	out := make([]model.BaseItemDto, 0, len(res))
	for _, r := range res {
		dto, err := ToDto(r.Item, opts, u)
		if err != nil {
			return nil, err
		}
		if includeTypes && r.Counts != nil {
			c := r.Counts
			dto.ChildCount = model.Ptr(c.ItemCount)
			dto.ProgramCount, dto.SeriesCount, dto.EpisodeCount = model.Ptr(c.ProgramCount), model.Ptr(c.SeriesCount), model.Ptr(c.EpisodeCount)
			dto.MovieCount, dto.TrailerCount, dto.AlbumCount = model.Ptr(c.MovieCount), model.Ptr(c.TrailerCount), model.Ptr(c.AlbumCount)
			dto.SongCount, dto.ArtistCount = model.Ptr(c.SongCount), model.Ptr(c.ArtistCount)
		}
		out = append(out, *dto)
	}
	return resultOf(out, total, startIndex)
}

// byNameQuery builds the common InternalItemsQuery of the by-name list
// endpoints and resolves parentId into AncestorIds / ItemIds.
func byNameQuery(c *jf.Ctx, u *jf.User, opts model.DtoOptions) (*model.InternalItemsQuery, *Item, error) {
	q := NewUserQuery(u)
	q.ExcludeItemTypes = kindList(c, "excludeItemTypes")
	q.IncludeItemTypes = kindList(c, "includeItemTypes")
	q.MediaTypes = enumList(c, "mediaTypes", []string{model.MediaUnknown, model.MediaVideo, model.MediaAudio, model.MediaPhoto, model.MediaBook})
	q.StartIndex, q.Limit = qInt(c, "startIndex"), qInt(c, "limit")
	q.IsFavorite = c.QueryBool("isFavorite")
	q.NameLessThan, q.NameStartsWith, q.NameStartsWithOrGreater = c.Query("nameLessThan"), c.Query("nameStartsWith"), c.Query("nameStartsWithOrGreater")
	q.DtoOptions = opts
	q.SearchTerm = c.Query("searchTerm")
	q.EnableTotalRecordCount = qBoolDefault(c, "enableTotalRecordCount", true)
	q.OrderBy = orderBy(c)
	var parent *Item
	if pid := NormalizeID(c.Query("parentId")); pid != "" {
		p, err := GetItem(pid)
		if err != nil {
			return nil, nil, err
		}
		parent = p
		if p != nil && (p.IsFolder || p.Kind == model.KindCollectionFolder) {
			q.AncestorIds = []string{pid}
		} else {
			q.ItemIds = []string{pid}
		}
	}
	return q, parent, nil
}

func getGenresLike(c *jf.Ctx, which string) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	opts := dtoOptions(c)
	opts.EnableUserData = false
	if which != "genres" {
		if b := c.QueryBool("enableUserData"); b != nil {
			opts.EnableUserData = *b
		} else {
			opts.EnableUserData = true
		}
	}
	q, parent, err := byNameQuery(c, u, opts)
	if err != nil {
		return nil, err
	}
	var res []ItemValueResult
	var total int
	switch which {
	case "musicgenres":
		res, total, err = QueryItemValues(q, GenreValueTypes, model.KindMusicGenre)
	case "studios":
		res, total, err = QueryItemValues(q, StudioValueTypes, model.KindStudio)
	default:
		if parent != nil && parent.Kind == model.KindCollectionFolder && (parent.CollectionType() == model.CollectionMusic || parent.CollectionType() == model.CollectionMusicVideos) {
			res, total, err = QueryItemValues(q, GenreValueTypes, model.KindMusicGenre)
		} else {
			res, total, err = QueryItemValues(q, GenreValueTypes, model.KindGenre)
		}
	}
	if err != nil {
		return nil, err
	}
	return itemByNameResult(res, total, q.StartIndex, opts, len(q.IncludeItemTypes) > 0, u)
}

func getArtists(c *jf.Ctx, valueTypes []int) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	opts := dtoOptions(c)
	q, _, err := byNameQuery(c, u, opts)
	if err != nil {
		return nil, err
	}
	q.Tags = pipeList(c, "tags")
	q.OfficialRatings = pipeList(c, "officialRatings")
	q.Genres = pipeList(c, "genres")
	q.GenreIds = idList(c, "genreIds")
	q.StudioIds = idList(c, "studioIds")
	q.Person = c.Query("person")
	q.PersonIds = idList(c, "personIds")
	q.PersonTypes = c.QueryAll("personTypes")
	q.Years = intList(c, "years")
	q.MinCommunityRating = qFloat(c, "minCommunityRating")
	if studios := pipeList(c, "studios"); len(studios) > 0 {
		q.StudioIds = nil
		for _, s := range studios {
			if st, err := GetOrCreateByName(model.KindStudio, s); err == nil && st != nil {
				q.StudioIds = append(q.StudioIds, st.ID)
			}
		}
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
	res, total, err := QueryItemValues(q, valueTypes, model.KindMusicArtist)
	if err != nil {
		return nil, err
	}
	return itemByNameResult(res, total, q.StartIndex, opts, len(q.IncludeItemTypes) > 0, u)
}

// getByName answers /Genres/{name}, /Studios/{name}, /Artists/{name},
// /Persons/{name}, /MusicGenres/{name} and /Years/{year}.
func getByName(c *jf.Ctx, kind string) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	name := c.Param("name")
	opts := allFieldsOptions(c)
	var it *Item
	switch kind {
	case model.KindPerson:
		it, err = GetItem(ByNameID(model.KindPerson, name))
		if err == nil && it == nil {
			var n []struct{ N int }
			if err = jf.QueryRows(&n, `SELECT COUNT(*) AS N FROM Peoples WHERE Name = ?`, name); err == nil && len(n) > 0 && n[0].N > 0 {
				it, err = GetOrCreateByName(model.KindPerson, name)
			}
		}
		if err == nil && it == nil {
			return nil, jf.NotFound("Person not found")
		}
	case model.KindYear:
		y, perr := strconv.Atoi(name)
		if perr != nil {
			return nil, jf.BadRequest("The value '" + name + "' is not valid.")
		}
		it, err = GetOrCreateByName(model.KindYear, strconv.Itoa(y))
	default:
		if strings.Contains(name, "-") && (kind == model.KindGenre || kind == model.KindMusicGenre) {
			// GetItemFromSlugName: '-' stands for '&', '/' or '?'
			for _, r := range []string{"&", "/", "?"} {
				ids, _ := QueryItemIDs(&model.InternalItemsQuery{Name: strings.ReplaceAll(name, "-", r), IncludeItemTypes: []string{kind}, Limit: model.Ptr(1)})
				if len(ids) > 0 {
					it, err = GetItem(ids[0])
					break
				}
			}
		}
		if it == nil && err == nil {
			it, err = GetOrCreateByName(kind, name)
		}
	}
	if err != nil {
		return nil, err
	}
	if kind == model.KindPerson && (it.Overview == "" || !it.HasImage("Primary")) {
		RefreshItemHook(it.ID, RefreshOptions{MetadataRefreshMode: "FullRefresh", ImageRefreshMode: "FullRefresh"})
	}
	dto, err := ToDto(it, opts, u)
	if err != nil {
		return nil, err
	}
	return jf.JSON(dto)
}

// getPersons is PersonsController.GetPersons (LibraryManager.GetPeopleItems).
func getPersons(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	opts := dtoOptions(c)
	b := &sqlb{}
	isFav := c.QueryBool("isFavorite")
	if isFav == nil && slices.Contains(enumList(c, "filters", []string{model.FilterIsFavorite}), model.FilterIsFavorite) {
		isFav = model.Ptr(true)
	}
	if u != nil && isFav != nil {
		b.add(`p.Name IN (SELECT bi.Name FROM UserData ud JOIN BaseItems bi ON bi.Id = ud.ItemId WHERE bi.Type = ? AND ud.UserId = ? AND ud.IsFavorite = ?)`, TypeName(model.KindPerson), u.ID, b2i(*isFav))
	}
	if aid := NormalizeID(c.Query("appearsInItemId")); aid != "" {
		b.add(`EXISTS (SELECT 1 FROM PeopleBaseItemMap m WHERE m.PeopleId = p.Id AND m.ItemId = ?)`, aid)
	}
	if types := c.QueryAll("personTypes"); len(types) > 0 {
		b.in("p.PersonType", types, false)
	}
	if types := c.QueryAll("excludePersonTypes"); len(types) > 0 {
		b.in("p.PersonType", types, true)
	}
	if s := c.Query("searchTerm"); strings.TrimSpace(s) != "" {
		b.add(`instr(upper(p.Name), ?) > 0`, strings.ToUpper(s))
	}
	if prefix := c.Query("nameStartsWith"); prefix != "" {
		b.add("instr(lower(p.Name),lower(?))=1", prefix)
	}
	if lower := c.Query("nameStartsWithOrGreater"); lower != "" {
		b.add("p.Name >= ? COLLATE NOCASE", lower)
	}
	if upper := c.Query("nameLessThan"); upper != "" {
		b.add("p.Name < ? COLLATE NOCASE", upper)
	}
	if parent := qID(c, "parentId"); parent != "" {
		if _, err := itemForUser(parent, u); err != nil {
			return nil, err
		}
		q := NewUserQuery(u)
		q.AncestorIds = []string{parent}
		if err := setTopParentOrAncestorIds(q); err != nil {
			return nil, err
		}
		q.GroupByPresentationUniqueKey = false
		tail, args := buildQuery(q, nil)
		b.add("EXISTS (SELECT 1 FROM PeopleBaseItemMap m WHERE m.PeopleId=p.Id AND m.ItemId IN (SELECT b.Id "+tail+"))", args...)
	}
	start := max(0, c.QueryInt("startIndex", 0))
	limit := max(-1, c.QueryInt("limit", -1))
	from := ` FROM Peoples p WHERE ` + b.where()
	var count struct{ N int }
	if _, err := jf.QueryOne(&count, `SELECT COUNT(DISTINCT p.Name) AS N`+from, b.args...); err != nil {
		return nil, err
	}
	var rows []struct{ Name string }
	if err := jf.QueryRows(&rows, `SELECT DISTINCT p.Name AS Name`+from+` ORDER BY p.Name COLLATE NOCASE LIMIT ? OFFSET ?`, append(b.args, limit, start)...); err != nil {
		return nil, err
	}
	var items []*Item
	for _, r := range rows {
		it, err := GetOrCreateByName(model.KindPerson, r.Name)
		if err != nil {
			return nil, err
		}
		if it != nil && (u == nil || IsVisible(it, u)) {
			items = append(items, it)
		}
	}
	dtos, err := ToDtos(items, opts, u)
	if err != nil {
		return nil, err
	}
	return resultOf(dtos, count.N, &start)
}

// getYears is YearsController.GetYears: the distinct production years of
// the matching items.
func getYears(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	opts := dtoOptions(c)
	recursive := qBoolDefault(c, "recursive", true)
	q := NewUserQuery(u)
	q.ExcludeItemTypes = kindList(c, "excludeItemTypes")
	q.IncludeItemTypes = kindList(c, "includeItemTypes")
	q.MediaTypes = enumList(c, "mediaTypes", []string{model.MediaUnknown, model.MediaVideo, model.MediaAudio, model.MediaPhoto, model.MediaBook})
	parentID := NormalizeID(c.Query("parentId"))
	if parentID == "" {
		parentID = UserRootFolderID
	}
	parent, err := GetItem(parentID)
	if err != nil {
		return nil, err
	}
	b := &sqlb{}
	b.add("b.Id <> ?", PlaceholderID)
	if parent != nil && recursive {
		if parent.Kind != model.KindUserRootFolder {
			if err := setTopParentIdsOrAncestors(q, []*Item{parent}); err != nil {
				return nil, err
			}
		}
		if u != nil {
			if err := addUserToQuery(q); err != nil {
				return nil, err
			}
		}
	} else if parent != nil {
		b.add("b.ParentId = ?", parent.ID)
	}
	translateQuery(q, b)
	var rows []struct{ Y int }
	if err := jf.QueryRows(&rows, `SELECT DISTINCT b.ProductionYear AS Y FROM BaseItems b WHERE `+b.where()+` AND b.ProductionYear > 0`, b.args...); err != nil {
		return nil, err
	}
	var years []*Item
	for _, r := range rows {
		it, err := GetOrCreateByName(model.KindYear, strconv.Itoa(r.Y))
		if err != nil {
			return nil, err
		}
		years = append(years, it)
	}
	sortItems(years, orderBy(c))
	total := len(years)
	page := pageSlice(years, &model.InternalItemsQuery{StartIndex: qInt(c, "startIndex"), Limit: qInt(c, "limit")})
	return dtoResult(page, total, qInt(c, "startIndex"), opts, u)
}

// sortItems is LibraryManager.Sort for the in-memory cases (SortName,
// Name, ProductionYear; default SortName).
func sortItems(items []*Item, order []model.OrderBy) {
	if len(order) == 0 {
		order = []model.OrderBy{{SortBy: model.SortSortName, Order: model.Ascending}}
	}
	slices.SortStableFunc(items, func(a, b *Item) int {
		for _, o := range order {
			var c int
			switch o.SortBy {
			case model.SortProductionYear:
				c = derefOr(a.ProductionYear, 0) - derefOr(b.ProductionYear, 0)
			case model.SortName:
				c = strings.Compare(a.CleanName, b.CleanName)
			case model.SortDateCreated:
				if a.DateCreated != nil && b.DateCreated != nil {
					c = a.DateCreated.Compare(*b.DateCreated)
				}
			default:
				c = strings.Compare(a.SortName, b.SortName)
			}
			if o.Order == model.Descending {
				c = -c
			}
			if c != 0 {
				return c
			}
		}
		return 0
	})
}
