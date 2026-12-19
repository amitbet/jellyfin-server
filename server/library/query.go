// Port of the item query pipeline:
//   - Jellyfin.Server.Implementations/Item/BaseItemRepository.cs
//     (TranslateQuery, ApplyGroupingFilter, ApplyOrder, ApplyQueryPaging,
//     GetItems, GetItemList, GetCount, GetItemCounts, GetItemValues,
//     GetLatestItemList, GetNextUpSeriesKeys, PrepareFilterQuery)
//   - Item/OrderMapper.cs (MapOrderByField, MapSearchRelevanceOrder)
//   - JellyfinQueryHelperExtensions (WhereReferencedItem...)
//   - Emby.Server.Implementations/Library/LibraryManager.cs (GetItemsResult,
//     SetTopParentIdsOrAncestors, SetTopParentOrAncestorIds,
//     AddUserToQuery, GetTopParentIdsForQuery)
//   - MediaBrowser.Controller/Entities/Folder.cs (GetItems,
//     GetItemsInternal, QueryRecursive, children of CollectionFolder,
//     UserRootFolder, BoxSet and Playlist).
//
// Everything is one SQL statement with LIMIT/OFFSET so large libraries are
// never loaded into memory. Jellyfin's in-memory post filters (Is3D,
// HasSubtitles, VideoTypes, SeriesStatus, IsPlayed for series...) are
// expressed in SQL with the same Data LIKE / MediaStreams predicates the
// repository uses.
package library

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

const (
	hdWidth   = 1200
	uhdWidth  = 3800
	uhdHeight = 2100
)

type sqlb struct {
	conds []string
	args  []any
}

func (b *sqlb) add(cond string, args ...any) {
	b.conds = append(b.conds, cond)
	b.args = append(b.args, args...)
}

func (b *sqlb) where() string {
	if len(b.conds) == 0 {
		return "1=1"
	}
	return strings.Join(b.conds, " AND ")
}

// in returns "col IN (?,..)" for values (or a false predicate).
func (b *sqlb) in(col string, values []string, not bool) {
	if len(values) == 0 {
		if !not {
			b.add("0")
		}
		return
	}
	ph, args := inList(values)
	op := "IN"
	if not {
		op = "NOT IN"
	}
	b.add(col+" "+op+" ("+ph+")", args...)
}

func boolSQL(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

// udCol is a correlated user-data column for the query's user
// (e.UserData.FirstOrDefault(f => f.UserId == user)).
func udCol(col string) string {
	return "(SELECT ud." + col + " FROM UserData ud WHERE ud.ItemId = b.Id AND ud.UserId = ? LIMIT 1)"
}

func typeNamesOf(kinds []string) []string {
	var out []string
	for _, k := range kinds {
		if n, ok := typeNames[k]; ok {
			out = append(out, n)
		}
	}
	return out
}

// valueRef is WhereReferencedItem(MultipleTypes): the item maps an item
// value of one of types whose CleanValue equals the CleanName of one of
// the referenced items.
func valueRef(types []int, ids []string) (string, []any) {
	tph, targs := inList(types)
	iph, iargs := inList(ids)
	return `EXISTS (SELECT 1 FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId WHERE m.ItemId = b.Id AND v.Type IN (` + tph + `) AND v.CleanValue IN (SELECT r.CleanName FROM BaseItems r WHERE r.Id IN (` + iph + `)))`, append(targs, iargs...)
}

func valueClean(t int, values []string) (string, []any) {
	ph, args := inList(values)
	return `EXISTS (SELECT 1 FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId WHERE m.ItemId = b.Id AND v.Type = ` + fmt.Sprint(t) + ` AND v.CleanValue IN (` + ph + `))`, args
}

func cleanAll(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = CleanValue(v)
	}
	return out
}

func providerCond(provider string, want bool) string {
	cond := `EXISTS (SELECT 1 FROM BaseItemProviders p WHERE p.ItemId = b.Id AND lower(p.ProviderId) = '` + strings.ToLower(provider) + `')`
	if want {
		return cond
	}
	return "NOT " + cond
}

// translateQuery is BaseItemRepository.TranslateQuery.
func translateQuery(q *model.InternalItemsQuery, b *sqlb) {
	user := q.UserID
	now := nowUTC().Format(dbTimeLayout)

	if q.IsHD != nil || q.Is4K != nil {
		includeSD := q.IsHD != nil && !*q.IsHD
		includeHD := q.IsHD != nil && *q.IsHD
		include4K := q.Is4K != nil && *q.Is4K
		b.add(fmt.Sprintf(`((%s AND b.Width < %d) OR (%s AND b.Width >= %d AND NOT (b.Width >= %d OR b.Height >= %d)) OR (%s AND (b.Width >= %d OR b.Height >= %d)))`,
			boolSQL(includeSD), hdWidth, boolSQL(includeHD), hdWidth, uhdWidth, uhdHeight, boolSQL(include4K), uhdWidth, uhdHeight))
	}
	if q.MinWidth != nil {
		b.add("b.Width >= ?", *q.MinWidth)
	}
	if q.MinHeight != nil {
		b.add("b.Height >= ?", *q.MinHeight)
	}
	if q.MaxWidth != nil {
		b.add("b.Width <= ?", *q.MaxWidth)
	}
	if q.MaxHeight != nil {
		b.add("b.Height <= ?", *q.MaxHeight)
	}
	if q.IsLocked != nil {
		b.add("b.IsLocked = ?", b2i(*q.IsLocked))
	}
	tags := append([]string(nil), q.Tags...)
	excludeTags := append([]string(nil), q.ExcludeTags...)
	if q.IsMovie != nil {
		all := *q.IsMovie && (len(q.IncludeItemTypes) == 0 || q.HasInclude(model.KindMovie) || q.HasInclude(model.KindTrailer))
		if !all {
			b.add("b.IsMovie = ?", b2i(*q.IsMovie))
		}
	}
	if q.IsSeries != nil {
		b.add("b.IsSeries = ?", b2i(*q.IsSeries))
	}
	for _, f := range []struct {
		v   *bool
		tag string
	}{{q.IsSports, "Sports"}, {q.IsNews, "News"}, {q.IsKids, "Kids"}} {
		if f.v != nil {
			if *f.v {
				tags = append(tags, f.tag)
			} else {
				excludeTags = append(excludeTags, f.tag)
			}
		}
	}
	if q.SearchTerm != "" {
		clean := CleanValue(q.SearchTerm)
		orig := strings.ToLower(q.SearchTerm)
		if strings.ContainsAny(clean, "%_[]^") {
			clean = "%" + strings.Trim(clean, "%") + "%"
			b.add("(b.CleanName LIKE ? OR (b.OriginalTitle IS NOT NULL AND lower(b.OriginalTitle) LIKE ?))", clean, orig)
		} else {
			b.add("(instr(b.CleanName, ?) > 0 OR (b.OriginalTitle IS NOT NULL AND instr(lower(b.OriginalTitle), ?) > 0))", clean, orig)
		}
	}
	if q.IsFolder != nil {
		b.add("b.IsFolder = ?", b2i(*q.IsFolder))
	}
	if len(q.IncludeItemTypes) == 0 {
		if ex := typeNamesOf(q.ExcludeItemTypes); len(ex) > 0 {
			b.in("b.Type", ex, true)
		}
	} else {
		b.in("b.Type", typeNamesOf(q.IncludeItemTypes), false)
	}
	if len(q.ChannelIds) > 0 {
		b.in("b.ChannelId", q.ChannelIds, false)
	}
	if !IsEmptyID(q.ParentId) {
		b.add("b.ParentId = ?", NormalizeID(q.ParentId))
	}
	if strings.TrimSpace(q.Path) != "" {
		b.add("b.Path = ?", q.Path)
	}
	if q.PresentationUniqueKey != "" {
		b.add("b.PresentationUniqueKey = ?", q.PresentationUniqueKey)
	}
	if q.MinCommunityRating != nil {
		b.add("b.CommunityRating >= ?", *q.MinCommunityRating)
	}
	if q.MinCriticRating != nil {
		// not applied by TranslateQuery in 10.11 (UserViewBuilder only)
		b.add("b.CriticRating >= ?", *q.MinCriticRating)
	}
	if q.MinIndexNumber != nil {
		b.add("b.IndexNumber >= ?", *q.MinIndexNumber)
	}
	if q.MinParentAndIndexNumber != nil {
		p := *q.MinParentAndIndexNumber
		b.add("((b.ParentIndexNumber = ? AND b.IndexNumber >= ?) OR b.ParentIndexNumber > ?)", p[0], p[1], p[0])
	}
	if q.MinDateCreated != nil {
		b.add("b.DateCreated >= ?", dbTime(q.MinDateCreated))
	}
	if q.MinDateLastSaved != nil {
		b.add("b.DateLastSaved IS NOT NULL AND b.DateLastSaved >= ?", dbTime(q.MinDateLastSaved))
	}
	if q.MinDateLastSavedForUser != nil {
		b.add("b.DateLastSaved IS NOT NULL AND b.DateLastSaved >= ?", dbTime(q.MinDateLastSavedForUser))
	}
	if q.IndexNumber != nil {
		b.add("b.IndexNumber = ?", *q.IndexNumber)
	}
	if q.ParentIndexNumber != nil {
		b.add("b.ParentIndexNumber = ?", *q.ParentIndexNumber)
	}
	if q.ParentIndexNumberNotEquals != nil {
		b.add("(b.ParentIndexNumber <> ? OR b.ParentIndexNumber IS NULL)", *q.ParentIndexNumberNotEquals)
	}
	minEnd, maxEnd := q.MinEndDate, q.MaxEndDate
	if q.HasAired != nil {
		t := nowUTC()
		if *q.HasAired {
			maxEnd = &t
		} else {
			minEnd = &t
		}
	}
	if minEnd != nil {
		b.add("b.EndDate >= ?", dbTime(minEnd))
	}
	if maxEnd != nil {
		b.add("b.EndDate <= ?", dbTime(maxEnd))
	}
	if q.MinStartDate != nil {
		b.add("b.StartDate >= ?", dbTime(q.MinStartDate))
	}
	if q.MaxStartDate != nil {
		b.add("b.StartDate <= ?", dbTime(q.MaxStartDate))
	}
	if q.MinPremiereDate != nil {
		b.add("b.PremiereDate >= ?", dbTime(q.MinPremiereDate))
	}
	if q.MaxPremiereDate != nil {
		b.add("b.PremiereDate <= ?", dbTime(q.MaxPremiereDate))
	}
	if len(q.TrailerTypes) > 0 {
		var ids []int
		for _, t := range q.TrailerTypes {
			if i := model.EnumIndex(model.TrailerTypes, t); i >= 0 {
				ids = append(ids, i+1)
			}
		}
		ph, args := inList(ids)
		b.add("EXISTS (SELECT 1 FROM BaseItemTrailerTypes t WHERE t.ItemId = b.Id AND t.Id IN ("+ph+"))", args...)
	}
	if q.IsAiring != nil {
		if *q.IsAiring {
			b.add("b.StartDate <= ? AND b.EndDate >= ?", now, now)
		} else {
			b.add("b.StartDate > ? AND b.EndDate < ?", now, now)
		}
	}
	if len(q.PersonIds) > 0 {
		ph, args := inList(q.PersonIds)
		b.add("EXISTS (SELECT 1 FROM PeopleBaseItemMap m JOIN Peoples p ON p.Id = m.PeopleId WHERE m.ItemId = b.Id AND p.Name IN (SELECT r.Name FROM BaseItems r WHERE r.Id IN ("+ph+")))", args...)
	}
	if q.Person != "" {
		b.add("EXISTS (SELECT 1 FROM PeopleBaseItemMap m JOIN Peoples p ON p.Id = m.PeopleId WHERE m.ItemId = b.Id AND p.Name = ?)", q.Person)
	}
	if len(q.PersonTypes) > 0 && (len(q.PersonIds) > 0 || q.Person != "") {
		// UserViewBuilder.Filter: the person must have one of the roles
		ph, args := inList(q.PersonTypes)
		b.add("EXISTS (SELECT 1 FROM PeopleBaseItemMap m JOIN Peoples p ON p.Id = m.PeopleId WHERE m.ItemId = b.Id AND p.PersonType IN ("+ph+"))", args...)
	}
	if q.ExternalSeriesId != "" {
		b.add("b.ExternalSeriesId = ?", q.ExternalSeriesId)
	}
	if q.ExternalId != "" {
		b.add("b.ExternalId = ?", q.ExternalId)
	}
	if strings.TrimSpace(q.Name) != "" {
		if q.UseRawName != nil && *q.UseRawName {
			b.add("b.Name = ?", q.Name)
		} else {
			b.add("b.CleanName = ?", CleanValue(q.Name))
		}
	}
	if nc := q.NameContains; strings.TrimSpace(nc) != "" {
		if strings.ContainsAny(nc, "%_[]^") {
			nc = "%" + strings.Trim(nc, "%") + "%"
			b.add("(b.CleanName LIKE ? OR b.OriginalTitle LIKE ?)", nc, nc)
		} else {
			b.add("(instr(b.CleanName, ?) > 0 OR instr(lower(b.OriginalTitle), ?) > 0)", nc, nc)
		}
	}
	if strings.TrimSpace(q.NameStartsWith) != "" {
		b.add("substr(b.SortName, 1, ?) = ?", len([]rune(q.NameStartsWith)), strings.ToLower(q.NameStartsWith))
	}
	if strings.TrimSpace(q.NameStartsWithOrGreater) != "" {
		b.add("b.SortName >= ?", strings.ToLower(q.NameStartsWithOrGreater))
	}
	if strings.TrimSpace(q.NameLessThan) != "" {
		b.add("b.SortName < ?", strings.ToLower(q.NameLessThan))
	}
	if len(q.ImageTypes) > 0 {
		var ids []int
		for _, t := range q.ImageTypes {
			if i := model.EnumIndex(model.ImageTypeNames, t); i >= 0 {
				ids = append(ids, i)
			}
		}
		ph, args := inList(ids)
		b.add("EXISTS (SELECT 1 FROM BaseItemImageInfos i WHERE i.ItemId = b.Id AND i.ImageType IN ("+ph+"))", args...)
	}
	if q.IsLiked != nil {
		if *q.IsLiked {
			b.add(udCol("Rating")+" >= ?", user, MinLikeValue)
		} else {
			b.add(udCol("Rating")+" < ?", user, MinLikeValue)
		}
	}
	if q.IsFavoriteOrLiked != nil {
		b.add("COALESCE("+udCol("IsFavorite")+", 0) = ?", user, b2i(*q.IsFavoriteOrLiked))
	}
	if q.IsFavorite != nil {
		b.add("COALESCE("+udCol("IsFavorite")+", 0) = ?", user, b2i(*q.IsFavorite))
	}
	if q.IsPlayed != nil {
		if len(q.IncludeItemTypes) == 1 && q.IncludeItemTypes[0] == model.KindSeries {
			// Series.IsPlayed: every aired episode played (the post filter
			// UserViewBuilder applies for series).
			unplayed := `EXISTS (SELECT 1 FROM BaseItems e WHERE e.SeriesPresentationUniqueKey = b.PresentationUniqueKey AND e.Type = '` + TypeName(model.KindEpisode) + `' AND e.IsFolder = 0 AND e.IsVirtualItem = 0 AND COALESCE((SELECT ud.Played FROM UserData ud WHERE ud.ItemId = e.Id AND ud.UserId = ? LIMIT 1), 0) = 0)`
			if *q.IsPlayed {
				b.add("NOT "+unplayed, user)
			} else {
				b.add(unplayed, user)
			}
		} else {
			b.add("COALESCE("+udCol("Played")+", 0) = ?", user, b2i(*q.IsPlayed))
		}
	}
	if q.IsResumable != nil {
		if *q.IsResumable {
			b.add(udCol("PlaybackPositionTicks")+" > 0", user)
		} else {
			b.add(udCol("PlaybackPositionTicks")+" = 0", user)
		}
	}
	if len(q.ArtistIds) > 0 {
		c, a := valueRef([]int{ivArtist, ivAlbumArtist}, q.ArtistIds)
		b.add(c, a...)
	}
	if len(q.AlbumArtistIds) > 0 {
		c, a := valueRef([]int{ivAlbumArtist}, q.AlbumArtistIds)
		b.add(c, a...)
	}
	if len(q.ContributingArtistIds) > 0 {
		c1, a1 := valueRef([]int{ivArtist}, q.ContributingArtistIds)
		c2, a2 := valueRef([]int{ivAlbumArtist}, q.ContributingArtistIds)
		b.add(c1+" AND NOT "+c2, append(a1, a2...)...)
	}
	if len(q.AlbumIds) > 0 {
		ph, args := inList(q.AlbumIds)
		b.add("EXISTS (SELECT 1 FROM BaseItems a WHERE a.Id IN ("+ph+") AND a.Name = b.Album)", args...)
	}
	if len(q.ExcludeArtistIds) > 0 {
		c, a := valueRef([]int{ivArtist, ivAlbumArtist}, q.ExcludeArtistIds)
		b.add("NOT "+c, a...)
	}
	if len(q.GenreIds) > 0 {
		c, a := valueRef([]int{ivGenre}, q.GenreIds)
		b.add(c, a...)
	}
	if len(q.Genres) > 0 {
		c, a := valueClean(ivGenre, cleanAll(q.Genres))
		b.add(c, a...)
	}
	if len(tags) > 0 {
		c, a := valueClean(ivTags, cleanAll(tags))
		b.add(c, a...)
	}
	if len(excludeTags) > 0 {
		c, a := valueClean(ivTags, cleanAll(excludeTags))
		b.add("NOT "+c, a...)
	}
	if len(q.StudioIds) > 0 {
		c, a := valueRef([]int{ivStudios}, q.StudioIds)
		b.add(c, a...)
	}
	if len(q.OfficialRatings) > 0 {
		b.in("b.OfficialRating", q.OfficialRatings, false)
	}
	// parental ratings
	var minC, maxC string
	var minA, maxA []any
	if q.MinParentalRating != nil {
		sub := 0
		if q.MinParentalRating.SubScore != nil {
			sub = *q.MinParentalRating.SubScore
		}
		minC = "(b.InheritedParentalRatingValue IS NULL OR b.InheritedParentalRatingValue > ? OR (b.InheritedParentalRatingValue = ? AND COALESCE(b.InheritedParentalRatingSubValue, 0) >= ?))"
		minA = []any{q.MinParentalRating.Score, q.MinParentalRating.Score, sub}
	}
	if q.MaxParentalRating != nil {
		sub := 0
		if q.MaxParentalRating.SubScore != nil {
			sub = *q.MaxParentalRating.SubScore
		}
		maxC = "(b.InheritedParentalRatingValue IS NULL OR b.InheritedParentalRatingValue < ? OR (b.InheritedParentalRatingValue = ? AND COALESCE(b.InheritedParentalRatingSubValue, 0) <= ?))"
		maxA = []any{q.MaxParentalRating.Score, q.MaxParentalRating.Score, sub}
	}
	switch {
	case q.HasParentalRating != nil && *q.HasParentalRating:
		if minC != "" {
			b.add(minC, minA...)
		}
		if maxC != "" {
			b.add(maxC, maxA...)
		}
	case len(q.BlockUnratedItems) > 0:
		ph, args := inList(q.BlockUnratedItems)
		b.add("(b.InheritedParentalRatingValue IS NOT NULL OR b.UnratedType IS NULL OR b.UnratedType NOT IN ("+ph+"))", args...)
		if minC != "" {
			b.add(minC, minA...)
		}
		if maxC != "" {
			b.add(maxC, maxA...)
		}
	case minC != "" || maxC != "":
		if minC != "" {
			b.add(minC, minA...)
		}
		if maxC != "" {
			b.add(maxC, maxA...)
		}
	case q.HasParentalRating != nil && !*q.HasParentalRating:
		b.add("b.InheritedParentalRatingValue IS NULL")
	}
	if q.HasOfficialRating != nil {
		if *q.HasOfficialRating {
			b.add("b.OfficialRating IS NOT NULL AND b.OfficialRating <> ''")
		} else {
			b.add("(b.OfficialRating IS NULL OR b.OfficialRating = '')")
		}
	}
	if q.HasOverview != nil {
		if *q.HasOverview {
			b.add("b.Overview IS NOT NULL AND b.Overview <> ''")
		} else {
			b.add("(b.Overview IS NULL OR b.Overview = '')")
		}
	}
	if q.HasOwnerId != nil {
		if *q.HasOwnerId {
			b.add("b.OwnerId IS NOT NULL")
		} else {
			b.add("b.OwnerId IS NULL")
		}
	}
	langCond := func(lang, extra string) {
		l := strings.ToLower(lang)
		b.add("NOT EXISTS (SELECT 1 FROM MediaStreamInfos s WHERE s.ItemId = b.Id AND "+extra+" AND lower(s.Language) IN (?, ?))", l, languageThreeLetter(l))
	}
	if q.HasNoAudioTrackWithLanguage != "" {
		langCond(q.HasNoAudioTrackWithLanguage, "s.StreamType = 0")
	}
	if q.HasNoInternalSubtitleTrackWithLanguage != "" {
		langCond(q.HasNoInternalSubtitleTrackWithLanguage, "s.StreamType = 2 AND s.IsExternal = 0")
	}
	if q.HasNoExternalSubtitleTrackWithLanguage != "" {
		langCond(q.HasNoExternalSubtitleTrackWithLanguage, "s.StreamType = 2 AND s.IsExternal = 1")
	}
	if q.HasNoSubtitleTrackWithLanguage != "" {
		langCond(q.HasNoSubtitleTrackWithLanguage, "s.StreamType = 2")
	}
	if q.HasSubtitles != nil {
		b.add("EXISTS (SELECT 1 FROM MediaStreamInfos s WHERE s.ItemId = b.Id AND s.StreamType = 2) = ?", b2i(*q.HasSubtitles))
	}
	if q.HasChapterImages != nil {
		b.add("EXISTS (SELECT 1 FROM Chapters c WHERE c.ItemId = b.Id AND c.ImagePath IS NOT NULL) = ?", b2i(*q.HasChapterImages))
	}
	if q.HasDeadParentId != nil && *q.HasDeadParentId {
		b.add("b.ParentId IS NOT NULL AND NOT EXISTS (SELECT 1 FROM BaseItems p WHERE p.Id = b.ParentId)")
	}
	if q.IsDeadArtist != nil && *q.IsDeadArtist {
		b.add("NOT EXISTS (SELECT 1 FROM ItemValues v WHERE v.Type IN (0, 1) AND v.Value = b.Name)")
	}
	if q.IsDeadStudio != nil && *q.IsDeadStudio {
		b.add("NOT EXISTS (SELECT 1 FROM ItemValues v WHERE v.Type = 3 AND v.Value = b.Name)")
	}
	if q.IsDeadGenre != nil && *q.IsDeadGenre {
		b.add("NOT EXISTS (SELECT 1 FROM ItemValues v WHERE v.Type = 2 AND v.Value = b.Name)")
	}
	if q.IsDeadPerson != nil && *q.IsDeadPerson {
		b.add("NOT EXISTS (SELECT 1 FROM Peoples p WHERE p.Name = b.Name)")
	}
	if len(q.Years) > 0 {
		ph, args := inList(q.Years)
		b.add("b.ProductionYear IN ("+ph+")", args...)
	}
	isVirtual := q.IsVirtualItem
	if isVirtual == nil {
		isVirtual = q.IsMissing
	}
	if isVirtual != nil {
		b.add("b.IsVirtualItem = ?", b2i(*isVirtual))
	}
	if q.IsSpecialSeason != nil {
		if *q.IsSpecialSeason {
			b.add("b.IndexNumber = 0")
		} else {
			b.add("b.IndexNumber <> 0")
		}
	}
	if q.IsUnaired != nil {
		if *q.IsUnaired {
			b.add("b.PremiereDate >= ?", now)
		} else {
			b.add("b.PremiereDate < ?", now)
		}
	}
	if len(q.MediaTypes) > 0 {
		b.in("b.MediaType", q.MediaTypes, false)
	}
	if len(q.ItemIds) > 0 {
		b.in("b.Id", normIDs(q.ItemIds), false)
	}
	if q.AllowedTopParentIds != nil {
		allowed := normIDs(q.AllowedTopParentIds)
		if len(allowed) == 0 {
			b.add("COALESCE(b.TopParentId, '') = ''")
		} else {
			ph, args := inList(allowed)
			b.add("(COALESCE(b.TopParentId, '') = '' OR b.TopParentId IN ("+ph+"))", args...)
		}
	}
	if len(q.ExcludeItemIds) > 0 {
		b.in("b.Id", normIDs(q.ExcludeItemIds), true)
	}
	if len(q.ExcludeProviderIds) > 0 {
		var keys []string
		for k, v := range q.ExcludeProviderIds {
			keys = append(keys, k+":"+v)
		}
		ph, args := inList(keys)
		b.add("NOT EXISTS (SELECT 1 FROM BaseItemProviders p WHERE p.ItemId = b.Id AND p.ProviderId || ':' || p.ProviderValue IN ("+ph+"))", args...)
	}
	if len(q.HasAnyProviderId) > 0 {
		var any, sel []string
		for k, v := range q.HasAnyProviderId {
			if v == "" {
				any = append(any, k)
			} else {
				sel = append(sel, k+":"+v)
			}
		}
		if len(any) > 0 {
			ph, args := inList(any)
			b.add("EXISTS (SELECT 1 FROM BaseItemProviders p WHERE p.ItemId = b.Id AND p.ProviderId IN ("+ph+"))", args...)
		}
		if len(sel) > 0 {
			ph, args := inList(sel)
			b.add("EXISTS (SELECT 1 FROM BaseItemProviders p WHERE p.ItemId = b.Id AND p.ProviderId || ':' || p.ProviderValue IN ("+ph+"))", args...)
		}
	}
	if q.HasImdbId != nil {
		b.add(providerCond("imdb", *q.HasImdbId))
	}
	if q.HasTmdbId != nil {
		b.add(providerCond("tmdb", *q.HasTmdbId))
	}
	if q.HasTvdbId != nil {
		b.add(providerCond("tvdb", *q.HasTvdbId))
	}
	if len(q.TopParentIds) > 0 {
		byName := itemByNameTypesInQuery(q)
		if q.IncludeItemsByName != nil && *q.IncludeItemsByName && len(byName) > 0 {
			ph1, a1 := inList(typeNamesOf(byName))
			ph2, a2 := inList(normIDs(q.TopParentIds))
			b.add("(b.Type IN ("+ph1+") OR b.TopParentId IN ("+ph2+"))", append(a1, a2...)...)
		} else {
			b.in("b.TopParentId", normIDs(q.TopParentIds), false)
		}
	}
	if len(q.AncestorIds) > 0 {
		ph, args := inList(normIDs(q.AncestorIds))
		b.add("EXISTS (SELECT 1 FROM AncestorIds a WHERE a.ItemId = b.Id AND a.ParentItemId IN ("+ph+"))", args...)
	}
	if q.AncestorWithPresentationUniqueKey != "" {
		b.add("EXISTS (SELECT 1 FROM AncestorIds a JOIN BaseItems p ON p.Id = a.ParentItemId WHERE a.ItemId = b.Id AND p.PresentationUniqueKey = ?)", q.AncestorWithPresentationUniqueKey)
	}
	if q.SeriesPresentationUniqueKey != "" {
		b.add("b.SeriesPresentationUniqueKey = ?", q.SeriesPresentationUniqueKey)
	}
	if len(q.ExcludeInheritedTags) > 0 {
		ph, args := inList(q.ExcludeInheritedTags)
		ph2, args2 := inList(q.ExcludeInheritedTags)
		b.add(`NOT EXISTS (SELECT 1 FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId WHERE m.ItemId = b.Id AND v.Type IN (4, 6) AND v.CleanValue IN (`+ph+`))
AND (b.SeriesId IS NULL OR NOT EXISTS (SELECT 1 FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId WHERE m.ItemId = b.SeriesId AND v.Type = 4 AND v.CleanValue IN (`+ph2+`)))`, append(args, args2...)...)
	}
	if len(q.IncludeInheritedTags) > 0 {
		ph, args := inList(q.IncludeInheritedTags)
		ph2, args2 := inList(q.IncludeInheritedTags)
		playlistOnly := len(q.IncludeItemTypes) == 1 && q.IncludeItemTypes[0] == model.KindPlaylist
		cond := `(EXISTS (SELECT 1 FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId WHERE m.ItemId = b.Id AND v.Type IN (4, 6) AND v.CleanValue IN (` + ph + `))
OR (b.SeriesId IS NOT NULL AND EXISTS (SELECT 1 FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId WHERE m.ItemId = b.SeriesId AND v.Type = 4 AND v.CleanValue IN (` + ph2 + `)))`
		all := append(args, args2...)
		if playlistOnly {
			cond += ` OR instr(b.Data, ?) > 0`
			all = append(all, `"OwnerUserId":"`+user+`"`)
		}
		b.add(cond+")", all...)
	}
	if len(q.SeriesStatuses) > 0 {
		var ors []string
		var args []any
		for _, s := range q.SeriesStatuses {
			ors = append(ors, "instr(b.Data, ?) > 0")
			args = append(args, `"Status":"`+s+`"`)
		}
		b.add("("+strings.Join(ors, " OR ")+")", args...)
	}
	if len(q.BoxSetLibraryFolders) > 0 {
		var ors []string
		var args []any
		for _, s := range q.BoxSetLibraryFolders {
			ors = append(ors, "instr(b.Data, ?) > 0")
			args = append(args, NormalizeID(s))
		}
		b.add("("+strings.Join(ors, " OR ")+")", args...)
	}
	if len(q.VideoTypes) > 0 {
		var ors []string
		var args []any
		for _, v := range q.VideoTypes {
			if v == "VideoFile" {
				// VideoFile is the default and omitted from Data here
				ors = append(ors, "(b.Data IS NULL OR instr(b.Data, '\"VideoType\":') = 0 OR instr(b.Data, ?) > 0)")
			} else {
				ors = append(ors, "instr(b.Data, ?) > 0")
			}
			args = append(args, `"VideoType":"`+v+`"`)
		}
		b.add("("+strings.Join(ors, " OR ")+")", args...)
	}
	if q.Is3D != nil {
		if *q.Is3D {
			b.add("instr(b.Data, 'Video3DFormat') > 0")
		} else {
			b.add("(b.Data IS NULL OR instr(b.Data, 'Video3DFormat') = 0)")
		}
	}
	if q.IsPlaceHolder != nil {
		if *q.IsPlaceHolder {
			b.add(`instr(b.Data, 'IsPlaceHolder":true') > 0`)
		} else {
			b.add(`(b.Data IS NULL OR instr(b.Data, 'IsPlaceHolder":true') = 0)`)
		}
	}
	if q.HasSpecialFeature != nil {
		if *q.HasSpecialFeature {
			b.add("b.ExtraIds IS NOT NULL")
		} else {
			b.add("b.ExtraIds IS NULL")
		}
	}
	if q.HasTrailer != nil || q.HasThemeSong != nil || q.HasThemeVideo != nil {
		if (q.HasTrailer != nil && *q.HasTrailer) || (q.HasThemeSong != nil && *q.HasThemeSong) || (q.HasThemeVideo != nil && *q.HasThemeVideo) {
			b.add("b.ExtraIds IS NOT NULL")
		} else {
			b.add("b.ExtraIds IS NULL")
		}
	}
	if q.AiredDuringSeason != nil {
		// Episode.AiredSeasonNumber = AirsAfter ?? AirsBefore ?? ParentIndexNumber
		s := *q.AiredDuringSeason
		b.add(`(b.ParentIndexNumber = ? OR instr(b.Data, ?) > 0 OR instr(b.Data, ?) > 0)`, s, fmt.Sprintf(`"AirsAfterSeasonNumber":%d`, s), fmt.Sprintf(`"AirsBeforeSeasonNumber":%d`, s))
	}
}

// languageThreeLetter is LocalizationManager.FindLanguageInfo(...).ThreeLetterISOLanguageName.
func languageThreeLetter(l string) string {
	if info := jf.FindLanguageInfo(l); info != nil && info.ThreeLetterISOLanguageName != nil {
		return strings.ToLower(*info.ThreeLetterISOLanguageName)
	}
	return l
}

func normIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if n := NormalizeID(id); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// itemByNameTypesInQuery is BaseItemRepository.GetItemByNameTypesInQuery.
func itemByNameTypesInQuery(q *model.InternalItemsQuery) []string {
	var out []string
	for _, k := range []string{model.KindPerson, model.KindGenre, model.KindMusicGenre, model.KindMusicArtist, model.KindStudio} {
		if q.HasExclude(k) {
			continue
		}
		if len(q.IncludeItemTypes) == 0 || q.HasInclude(k) {
			out = append(out, k)
		}
	}
	return out
}

// enableGroupByPresentationUniqueKey is the repository method of that name.
func enableGroupByPresentationUniqueKey(q *model.InternalItemsQuery) bool {
	if !q.GroupByPresentationUniqueKey || q.GroupBySeriesPresentationUniqueKey || q.PresentationUniqueKey != "" || q.UserID == "" {
		return false
	}
	if len(q.IncludeItemTypes) == 0 {
		return true
	}
	for _, k := range []string{model.KindEpisode, model.KindVideo, model.KindMovie, model.KindMusicVideo, model.KindSeries, model.KindSeason} {
		if q.HasInclude(k) {
			return true
		}
	}
	return false
}

// orderExpr is OrderMapper.MapOrderByField; returns SQL and its args.
func orderExpr(sortBy string, q *model.InternalItemsQuery) (string, []any) {
	user := q.UserID
	switch sortBy {
	case model.SortAirTime:
		return "b.SortName", nil
	case model.SortRuntime:
		return "b.RunTimeTicks", nil
	case model.SortRandom:
		return "RANDOM()", nil
	case model.SortDatePlayed:
		return udCol("LastPlayedDate"), []any{user}
	case model.SortPlayCount:
		return udCol("PlayCount"), []any{user}
	case model.SortIsFavoriteOrLiked:
		return udCol("IsFavorite"), []any{user}
	case model.SortIsFolder:
		return "b.IsFolder", nil
	case model.SortIsPlayed:
		return udCol("Played"), []any{user}
	case model.SortIsUnplayed:
		return "NOT " + udCol("Played"), []any{user}
	case model.SortDateLastContentAdded:
		return "b.DateLastMediaAdded", nil
	case model.SortArtist:
		return "(SELECT v.CleanValue FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId WHERE m.ItemId = b.Id AND v.Type = 0 LIMIT 1)", nil
	case model.SortAlbumArtist:
		return "(SELECT v.CleanValue FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId WHERE m.ItemId = b.Id AND v.Type = 1 LIMIT 1)", nil
	case model.SortStudio:
		return "(SELECT v.CleanValue FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId WHERE m.ItemId = b.Id AND v.Type = 3 LIMIT 1)", nil
	case model.SortOfficialRating:
		return "b.InheritedParentalRatingValue", nil
	case model.SortSeriesSortName:
		return "b.SeriesName", nil
	case model.SortAlbum:
		return "b.Album", nil
	case model.SortDateCreated:
		return "b.DateCreated", nil
	case model.SortPremiereDate:
		return "COALESCE(b.PremiereDate, CASE WHEN b.ProductionYear IS NOT NULL THEN printf('%04d-01-01 00:00:00.0000000', b.ProductionYear) END)", nil
	case model.SortStartDate:
		return "b.StartDate", nil
	case model.SortName:
		return "b.CleanName", nil
	case model.SortCommunityRating:
		return "b.CommunityRating", nil
	case model.SortProductionYear:
		return "b.ProductionYear", nil
	case model.SortCriticRating:
		return "b.CriticRating", nil
	case model.SortVideoBitRate:
		return "b.TotalBitrate", nil
	case model.SortParentIndexNumber:
		return "b.ParentIndexNumber", nil
	case model.SortIndexNumber:
		return "b.IndexNumber", nil
	case model.SortSeriesDatePlayed:
		if user != "" {
			return "(SELECT MAX(ud.LastPlayedDate) FROM BaseItems w JOIN UserData ud ON ud.ItemId = w.Id WHERE w.SeriesPresentationUniqueKey = b.PresentationUniqueKey AND ud.UserId = ? AND ud.Played = 1)", []any{user}
		}
		return "(SELECT MAX(ud.LastPlayedDate) FROM BaseItems w JOIN UserData ud ON ud.ItemId = w.Id WHERE w.SeriesPresentationUniqueKey = b.PresentationUniqueKey AND ud.Played = 1)", nil
	}
	return "b.SortName", nil
}

// applyOrder is BaseItemRepository.ApplyOrder.
func applyOrder(q *model.InternalItemsQuery) (string, []any) {
	var orderBy []model.OrderBy
	for _, o := range q.OrderBy {
		if o.SortBy != model.SortDefault && o.SortBy != "" {
			orderBy = append(orderBy, o)
		}
	}
	hasSearch := q.SearchTerm != ""
	if hasSearch {
		orderBy = append([]model.OrderBy{{SortBy: model.SortSortName, Order: model.Ascending}}, orderBy...)
	} else if len(orderBy) == 0 {
		// b.Id breaks ties so LIMIT/OFFSET batches and pages are stable.
		return " ORDER BY b.SortName, b.Id", nil
	}
	var parts []string
	var args []any
	if hasSearch {
		clean := CleanValue(q.SearchTerm)
		parts = append(parts, "CASE WHEN b.CleanName = ? THEN 0 WHEN substr(b.CleanName, 1, ?) = ? THEN 1 WHEN substr(b.CleanName, 1, ?) = ? THEN 2 ELSE 3 END")
		args = append(args, clean, len([]rune(clean))+1, clean+" ", len([]rune(clean)), clean)
	}
	dir := func(o string) string {
		if o == model.Descending {
			return " DESC"
		}
		return " ASC"
	}
	for i, o := range orderBy {
		expr, a := orderExpr(o.SortBy, q)
		parts = append(parts, expr+dir(o.Order))
		args = append(args, a...)
		if i == 0 && o.SortBy == model.SortSortName {
			parts = append(parts, "b.Name"+dir(o.Order))
		}
	}
	return " ORDER BY " + strings.Join(parts, ", ") + ", b.Id", args
}

// buildQuery assembles TranslateQuery + ApplyGroupingFilter. It returns
// the FROM/WHERE tail (without ORDER BY) and its args.
func buildQuery(q *model.InternalItemsQuery, extra *sqlb) (string, []any) {
	b := &sqlb{}
	b.add("b.Id <> ?", PlaceholderID)
	translateQuery(q, b)
	if extra != nil {
		b.conds = append(b.conds, extra.conds...)
		b.args = append(b.args, extra.args...)
	}
	inner := "FROM BaseItems b WHERE " + b.where()
	groupPUK := enableGroupByPresentationUniqueKey(q)
	var group string
	switch {
	case groupPUK && q.GroupBySeriesPresentationUniqueKey:
		group = "b.PresentationUniqueKey, b.SeriesPresentationUniqueKey"
	case groupPUK:
		group = "b.PresentationUniqueKey"
	case q.GroupBySeriesPresentationUniqueKey:
		group = "b.SeriesPresentationUniqueKey"
	}
	if group == "" {
		return inner, b.args
	}
	return "FROM BaseItems b WHERE b.Id IN (SELECT MIN(b.Id) " + inner + " GROUP BY " + group + ")", b.args
}

// prepareFilterQuery is BaseItemRepository.PrepareFilterQuery.
func prepareFilterQuery(q *model.InternalItemsQuery) {
	if q.Limit != nil && q.EnableGroupByMetadataKey {
		q.Limit = model.Ptr(*q.Limit + 4)
	}
	if q.IsResumable != nil && *q.IsResumable {
		q.IsVirtualItem = model.Ptr(false)
	}
}

// QueryBatchRows is the most rows one SQL query reads. The agent refuses a
// db.query result over 10,000 rows, so unpaged or large pages are read in
// LIMIT/OFFSET batches of this size.
var QueryBatchRows = 2000

// pageBounds returns the query's offset and row limit (-1: unlimited).
func pageBounds(q *model.InternalItemsQuery) (offset, limit int) {
	limit = -1
	if q.Limit != nil {
		limit = max(*q.Limit, 0)
	}
	if q.StartIndex != nil {
		offset = max(*q.StartIndex, 0)
	}
	return offset, limit
}

// batchedRows runs sql (which must end without LIMIT) for the query's page
// in batches of at most QueryBatchRows rows, calling add with each batch.
// add returns false to stop early.
func batchedRows[T any](q *model.InternalItemsQuery, sql string, args []any, add func([]T) bool) error {
	offset, limit := pageBounds(q)
	for limit != 0 {
		n := QueryBatchRows
		if limit > 0 && limit < n {
			n = limit
		}
		var rows []T
		if err := jf.QueryRows(&rows, sql+" LIMIT ? OFFSET ?", append(append([]any{}, args...), n, offset)...); err != nil {
			return err
		}
		if !add(rows) || len(rows) < n {
			return nil
		}
		offset += n
		if limit > 0 {
			limit -= n
		}
	}
	return nil
}

// repoQuery runs the repository query (GetItems / GetItemList): items for
// the page and the total when EnableTotalRecordCount.
func repoQuery(q *model.InternalItemsQuery, extra *sqlb) ([]*Item, int, error) {
	prepareFilterQuery(q)
	tail, args := buildQuery(q, extra)
	total := -1
	if q.EnableTotalRecordCount {
		var n []struct{ N int }
		if err := jf.QueryRows(&n, "SELECT COUNT(*) AS N "+tail, args...); err != nil {
			return nil, 0, err
		}
		if len(n) > 0 {
			total = n[0].N
		}
	}
	if q.Limit != nil && *q.Limit == 0 {
		if total < 0 {
			total = 0
		}
		return []*Item{}, total, nil
	}
	order, oargs := applyOrder(q)
	all := append(append([]any{}, args...), oargs...)
	items := []*Item{}
	err := batchedRows(q, "SELECT "+prefixed(itemCols)+" "+tail+order, all, func(rows []itemRow) bool {
		batch := make([]*Item, len(rows))
		for i := range rows {
			batch[i] = rows[i].toItem()
		}
		items = append(items, batch...)
		return true
	})
	if err != nil {
		return nil, 0, err
	}
	if err := attachRelations(items); err != nil {
		return nil, 0, err
	}
	if total < 0 {
		total = len(items)
	}
	return items, total, nil
}

func prefixed(cols string) string {
	parts := strings.Split(cols, ", ")
	for i, p := range parts {
		parts[i] = "b." + p
	}
	return strings.Join(parts, ", ")
}

// ---- LibraryManager level ----

// QueryItems is LibraryManager.GetItemsResult: resolves a recursive
// ParentId into TopParentIds/AncestorIds, applies the user's libraries
// (AddUserToQuery) and runs the repository query. Returns the page and
// the total (TotalRecordCount; equals the page length when
// EnableTotalRecordCount is false).
func QueryItems(q *model.InternalItemsQuery) ([]*Item, int, error) {
	if q.Recursive && !IsEmptyID(q.ParentId) {
		parent, err := GetItem(q.ParentId)
		if err != nil {
			return nil, 0, err
		}
		if parent != nil {
			if err := setTopParentIdsOrAncestors(q, []*Item{parent}); err != nil {
				return nil, 0, err
			}
		}
	}
	if q.UserID != "" {
		if err := addUserToQuery(q); err != nil {
			return nil, 0, err
		}
	}
	items, total, err := repoQuery(q, nil)
	if err != nil || q.AllowedTopParentIds == nil {
		return items, total, err
	}
	return filterLibraryless(items, total, q.UserID)
}

// filterLibraryless applies IsVisibleStandalone to the items of an ItemIds
// query that belong to no library (box sets, playlists, library folders),
// which the SQL library restriction lets through.
func filterLibraryless(items []*Item, total int, userID string) ([]*Item, int, error) {
	u, err := jf.GetUser(userID)
	if err != nil || u == nil {
		return items, total, err
	}
	n := len(items)
	vis := NewVisibility(u)
	items = slices.DeleteFunc(items, func(it *Item) bool { return it.TopParentID == "" && !vis.Visible(it) })
	return items, total - (n - len(items)), nil
}

// QueryItemIDs is LibraryManager.GetItemIds.
func QueryItemIDs(q *model.InternalItemsQuery) ([]string, error) {
	if q.UserID != "" {
		if err := addUserToQuery(q); err != nil {
			return nil, err
		}
	}
	prepareFilterQuery(q)
	tail, args := buildQuery(q, nil)
	order, oargs := applyOrder(q)
	ids := []string{}
	err := batchedRows(q, "SELECT b.Id AS Id "+tail+order, append(append([]any{}, args...), oargs...), func(rows []struct{ Id string }) bool {
		for _, r := range rows {
			ids = append(ids, r.Id)
		}
		return true
	})
	return ids, err
}

// CountItems is LibraryManager.GetCount.
func CountItems(q *model.InternalItemsQuery) (int, error) {
	if q.Recursive && !IsEmptyID(q.ParentId) {
		if parent, err := GetItem(q.ParentId); err != nil {
			return 0, err
		} else if parent != nil {
			if err := setTopParentIdsOrAncestors(q, []*Item{parent}); err != nil {
				return 0, err
			}
		}
	}
	if q.UserID != "" {
		if err := addUserToQuery(q); err != nil {
			return 0, err
		}
	}
	b := &sqlb{}
	b.add("b.Id <> ?", PlaceholderID)
	prepareFilterQuery(q)
	translateQuery(q, b)
	var n []struct{ N int }
	if err := jf.QueryRows(&n, "SELECT COUNT(*) AS N FROM BaseItems b WHERE "+b.where(), b.args...); err != nil || len(n) == 0 {
		return 0, err
	}
	return n[0].N, nil
}

// GetItemCounts is LibraryManager.GetItemCounts.
func GetItemCounts(q *model.InternalItemsQuery) (model.ItemCounts, error) {
	var c model.ItemCounts
	if q.Recursive && !IsEmptyID(q.ParentId) {
		if parent, err := GetItem(q.ParentId); err != nil {
			return c, err
		} else if parent != nil {
			if err := setTopParentIdsOrAncestors(q, []*Item{parent}); err != nil {
				return c, err
			}
		}
	}
	if q.UserID != "" {
		if err := addUserToQuery(q); err != nil {
			return c, err
		}
	}
	b := &sqlb{}
	b.add("b.Id <> ?", PlaceholderID)
	translateQuery(q, b)
	var rows []struct {
		Type string
		N    int
	}
	if err := jf.QueryRows(&rows, "SELECT b.Type AS Type, COUNT(*) AS N FROM BaseItems b WHERE "+b.where()+" GROUP BY b.Type", b.args...); err != nil {
		return c, err
	}
	for _, r := range rows {
		switch KindOf(r.Type) {
		case model.KindMusicAlbum:
			c.AlbumCount = r.N
		case model.KindMusicArtist:
			c.ArtistCount = r.N
		case model.KindEpisode:
			c.EpisodeCount = r.N
		case model.KindMovie:
			c.MovieCount = r.N
		case model.KindMusicVideo:
			c.MusicVideoCount = r.N
		case model.KindLiveTvProgram:
			c.ProgramCount = r.N
		case model.KindSeries:
			c.SeriesCount = r.N
		case model.KindAudio:
			c.SongCount = r.N
		case model.KindTrailer:
			c.TrailerCount = r.N
		case model.KindBoxSet:
			c.BoxSetCount = r.N
		case model.KindBook:
			c.BookCount = r.N
		}
	}
	return c, nil
}

// setTopParentIdsOrAncestors is LibraryManager.SetTopParentIdsOrAncestors.
func setTopParentIdsOrAncestors(q *model.InternalItemsQuery, parents []*Item) error {
	allViews := true
	for _, p := range parents {
		if p.Kind != model.KindCollectionFolder && p.Kind != model.KindUserView {
			allViews = false
		}
	}
	if allViews {
		var ids []string
		for _, p := range parents {
			t, err := topParentIdsForQuery(p, q.UserID)
			if err != nil {
				return err
			}
			ids = append(ids, t...)
		}
		if len(ids) == 0 {
			ids = []string{NewID()}
		}
		q.TopParentIds = ids
	} else {
		var ids []string
		for _, p := range parents {
			ids = append(ids, p.ID)
		}
		if len(ids) == 0 {
			ids = []string{NewID()}
		}
		q.AncestorIds = ids
	}
	q.ParentId, q.ParentType = "", ""
	return nil
}

// setTopParentOrAncestorIds is LibraryManager.SetTopParentOrAncestorIds
// (items-by-name queries).
func setTopParentOrAncestorIds(q *model.InternalItemsQuery) error {
	if len(q.AncestorIds) == 0 {
		return nil
	}
	parents, err := GetItems(q.AncestorIds)
	if err != nil {
		return err
	}
	if len(parents) != len(q.AncestorIds) {
		return jf.BadRequest("Failed to find parent")
	}
	for _, p := range parents {
		if p.Kind != model.KindCollectionFolder && p.Kind != model.KindUserView {
			return nil
		}
	}
	var ids []string
	for _, p := range parents {
		t, err := topParentIdsForQuery(p, q.UserID)
		if err != nil {
			return err
		}
		ids = append(ids, t...)
	}
	q.TopParentIds = ids
	q.AncestorIds = nil
	if len(ids) == 0 {
		q.TopParentIds = []string{NewID()}
	}
	return nil
}

// topParentIdsForQuery is LibraryManager.GetTopParentIdsForQuery.
func topParentIdsForQuery(it *Item, userID string) ([]string, error) {
	switch it.Kind {
	case model.KindUserView:
		if it.Data.ViewType == model.CollectionLiveTv {
			return []string{it.ID}, nil
		}
		parentID := it.Data.DisplayParentId
		if parentID == "" {
			parentID = it.ParentID
		}
		if parentID != "" {
			p, err := GetItem(parentID)
			if err != nil || p == nil {
				return nil, err
			}
			return topParentIdsForQuery(p, userID)
		}
		// grouped views: every grouped library of the view type
		u, _ := jf.GetUser(userID)
		if u == nil || len(u.Configuration.GroupedFolders) == 0 {
			return nil, nil
		}
		cfs, err := userCollectionFolders(u)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, cf := range cfs {
			if (cf.Data.CollectionType == "" || cf.Data.CollectionType == it.Data.ViewType) && u.IsFolderGrouped(cf.ID) {
				out = append(out, cf.Data.PhysicalFolderIds...)
			}
		}
		return out, nil
	case model.KindCollectionFolder:
		return append([]string(nil), it.Data.PhysicalFolderIds...), nil
	}
	if it.TopParentID != "" {
		return []string{it.TopParentID}, nil
	}
	if it.ParentID == AggregateFolderID {
		return []string{it.ID}, nil
	}
	return nil, nil
}

// addUserToQuery is LibraryManager.AddUserToQuery: restrict a query with
// no location to the user's libraries.
func addUserToQuery(q *model.InternalItemsQuery) error {
	if len(q.ItemIds) > 0 && q.AllowedTopParentIds == nil {
		// Not upstream (which skips Ids queries): an Ids lookup must not
		// return items from libraries the user cannot open.
		u, err := jf.GetUser(q.UserID)
		if err != nil {
			return err
		}
		if u != nil {
			ids, err := UserTopParentIDs(u)
			if err != nil {
				return err
			}
			if ids == nil {
				ids = []string{}
			}
			q.AllowedTopParentIds = ids
		}
	}
	if len(q.AncestorIds) > 0 || !IsEmptyID(q.ParentId) || len(q.ChannelIds) > 0 || len(q.TopParentIds) > 0 ||
		q.AncestorWithPresentationUniqueKey != "" || q.SeriesPresentationUniqueKey != "" || len(q.ItemIds) > 0 {
		return nil
	}
	u, err := jf.GetUser(q.UserID)
	if err != nil {
		return err
	}
	var ids []string
	if u != nil {
		views, err := userRootChildren(u)
		if err != nil {
			return err
		}
		for _, v := range views {
			t, err := topParentIdsForQuery(v, u.ID)
			if err != nil {
				return err
			}
			ids = append(ids, t...)
		}
	}
	if len(ids) == 0 {
		ids = []string{NewID()}
	}
	q.TopParentIds = ids
	return nil
}

// userCollectionFolders returns the CollectionFolders the user may see.
func userCollectionFolders(u *jf.User) ([]*Item, error) {
	cfs, err := loadItems(`WHERE Type = ? AND ParentId = ? ORDER BY SortName`, TypeName(model.KindCollectionFolder), UserRootFolderID)
	if err != nil {
		return nil, err
	}
	var out []*Item
	for _, cf := range cfs {
		if IsVisible(cf, u) {
			out = append(out, cf)
		}
	}
	return out, nil
}

// userRootChildren is UserRootFolder.GetChildren(user, true): the visible
// collection folders plus the playlists folder.
func userRootChildren(u *jf.User) ([]*Item, error) {
	out, err := userCollectionFolders(u)
	if err != nil {
		return nil, err
	}
	pl, err := GetItem(PlaylistsFolderID)
	if err != nil {
		return nil, err
	}
	if pl != nil {
		out = append(out, pl)
	}
	return out, nil
}

// ---- Folder.GetItems ----

// FolderItems is Folder.GetItems(query) for any folder-like item,
// including UserRootFolder, CollectionFolder, UserView, BoxSet, Playlist,
// Season and Series. Returns the page and TotalRecordCount.
func FolderItems(folder *Item, q *model.InternalItemsQuery, u *jf.User) ([]*Item, int, error) {
	if u != nil && q.UserID == "" {
		SetUser(q, u)
	}
	if len(q.ItemIds) > 0 {
		items, total, err := QueryItems(q)
		if err != nil {
			return nil, 0, err
		}
		if len(q.OrderBy) == 0 && len(q.ItemIds) > 1 {
			sortByRequest(items, q.ItemIds)
		}
		return items, total, nil
	}
	switch folder.Kind {
	case model.KindPlaylistsFolder:
		if u != nil {
			q.Recursive = true
			q.IncludeItemTypes = []string{model.KindPlaylist}
			return postFilterVisible(q, u)
		}
	case model.KindBoxSet, model.KindPlaylist:
		return linkedChildrenItems(folder, q, u)
	case model.KindSeason:
		return seasonItems(folder, q, u)
	case model.KindSeries:
		if !q.Recursive {
			return seriesSeasons(folder, q, u)
		}
	}
	if q.Recursive {
		if folder.Kind != model.KindUserRootFolder && folder.Kind != model.KindAggregateFolder && IsEmptyID(q.ParentId) {
			q.ParentId, q.ParentType = folder.ID, folder.Kind
		}
		if len(q.IncludeItemTypes) == 1 && q.IncludeItemTypes[0] == model.KindBoxSet {
			return postFilterVisible(q, u)
		}
		if !IsEmptyID(q.AdjacentTo) {
			return adjacentItems(q)
		}
		return QueryItems(q)
	}
	// direct children
	extra := &sqlb{}
	switch folder.Kind {
	case model.KindUserRootFolder, model.KindAggregateFolder:
		if u == nil {
			extra.add("b.ParentId = ?", folder.ID)
			break
		}
		kids, err := userRootChildren(u)
		if err != nil {
			return nil, 0, err
		}
		var visible []*Item
		for _, k := range kids {
			if k.Kind == model.KindPlaylistsFolder {
				if n, _ := CountItems(&model.InternalItemsQuery{UserID: u.ID, IncludeItemTypes: []string{model.KindPlaylist}, ParentId: k.ID, IncludeInheritedTags: q.IncludeInheritedTags, ExcludeInheritedTags: q.ExcludeInheritedTags}); n == 0 {
					continue
				}
			}
			visible = append(visible, k)
		}
		return pageSlice(visible, q), len(visible), nil
	case model.KindCollectionFolder:
		extra.in("b.ParentId", folder.Data.PhysicalFolderIds, false)
	case model.KindUserView:
		parentID := folder.Data.DisplayParentId
		if parentID == "" {
			parentID = folder.ParentID
		}
		if p, err := GetItem(parentID); err != nil {
			return nil, 0, err
		} else if p != nil {
			sub := *q
			return FolderItems(p, &sub, u)
		}
		extra.add("0")
	default:
		extra.add("b.ParentId = ?", folder.ID)
	}
	q.ParentId = ""
	q.GroupByPresentationUniqueKey = false
	if !IsEmptyID(q.AdjacentTo) {
		q2 := *q
		return adjacentWith(&q2, extra)
	}
	return repoQuery(q, extra)
}

func pageSlice(items []*Item, q *model.InternalItemsQuery) []*Item {
	start := 0
	if q.StartIndex != nil {
		start = min(*q.StartIndex, len(items))
	}
	items = items[start:]
	if q.Limit != nil && *q.Limit < len(items) {
		items = items[:max(*q.Limit, 0)]
	}
	return items
}

func sortByRequest(items []*Item, ids []string) {
	pos := map[string]int{}
	for i, id := range ids {
		pos[NormalizeID(id)] = i
	}
	slices.SortStableFunc(items, func(a, b *Item) int { return pos[a.ID] - pos[b.ID] })
}

// playlistVisibleSQL is Playlist.IsVisible(user) (playlistVisible) as SQL:
// non-playlists pass; playlists need open access, no owner, the user as
// owner, or a share with the user.
func playlistVisibleSQL(u *jf.User) *sqlb {
	b := &sqlb{}
	b.add(`(b.Type <> ? OR COALESCE(json_extract(b.Data, '$.OpenAccess'), 0) = 1 OR COALESCE(json_extract(b.Data, '$.OwnerUserId'), '') IN ('', ?)
 OR EXISTS (SELECT 1 FROM json_each(b.Data, '$.Shares') s WHERE lower(replace(json_extract(s.value, '$.UserId'), '-', '')) = ?))`,
		TypeName(model.KindPlaylist), u.ID, u.ID)
	return b
}

// postFilterVisible is Folder.QueryWithPostFiltering2: the items the user
// can see, paged. Visibility is filtered in SQL (parental ratings and tags
// through the user query, playlists through playlistVisibleSQL) so paging
// and the total stay in SQL; IsVisible re-checks the page.
func postFilterVisible(q *model.InternalItemsQuery, u *jf.User) ([]*Item, int, error) {
	if q.Recursive && !IsEmptyID(q.ParentId) {
		parent, err := GetItem(q.ParentId)
		if err != nil {
			return nil, 0, err
		}
		if parent != nil {
			if err := setTopParentIdsOrAncestors(q, []*Item{parent}); err != nil {
				return nil, 0, err
			}
		}
	}
	var extra *sqlb
	if u != nil {
		SetUser(q, u)
		extra = playlistVisibleSQL(u)
	}
	if q.UserID != "" {
		if err := addUserToQuery(q); err != nil {
			return nil, 0, err
		}
	}
	q.EnableTotalRecordCount = true
	items, total, err := repoQuery(q, extra)
	if err != nil {
		return nil, 0, err
	}
	if u != nil {
		n := len(items)
		items = slices.DeleteFunc(items, func(it *Item) bool { return !IsVisible(it, u) })
		total -= n - len(items)
	}
	return items, total, nil
}

// linkedChildrenItems returns a BoxSet's or Playlist's members (the
// LinkedChildren) filtered and sorted by the query; playlists keep their
// order when no sort is requested.
//
// With a sort, the ids go to SQL as one JSON array parameter (json_each),
// so filtering, ordering, paging and the total happen in SQL whatever the
// number of members. In list order, members are read in id batches of at
// most QueryBatchRows and only the requested page is kept.
func linkedChildrenItems(folder *Item, q *model.InternalItemsQuery, u *jf.User) ([]*Item, int, error) {
	var ids []string
	for _, c := range folder.Data.LinkedChildren {
		if id := NormalizeID(c.ItemId); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return []*Item{}, 0, nil
	}
	if u != nil && q.UserID == "" {
		SetUser(q, u)
	}
	sub := *q
	sub.Recursive = false
	sub.ParentId = ""
	sub.ItemIds = nil
	sub.GroupByPresentationUniqueKey = false
	vis := NewVisibility(u)
	visible := vis.Visible

	if len(q.OrderBy) > 0 {
		raw, _ := json.Marshal(ids)
		extra := &sqlb{}
		extra.add("b.Id IN (SELECT value FROM json_each(?))", string(raw))
		if u != nil {
			p := playlistVisibleSQL(u)
			extra.conds, extra.args = append(extra.conds, p.conds...), append(extra.args, p.args...)
		}
		sub.EnableTotalRecordCount = true
		items, total, err := repoQuery(&sub, extra)
		if err != nil {
			return nil, 0, err
		}
		n := len(items)
		items = slices.DeleteFunc(items, func(it *Item) bool { return !visible(it) })
		return items, total - (n - len(items)), nil
	}

	start, limit := pageBounds(q)
	sub.StartIndex, sub.Limit = nil, nil
	sub.EnableTotalRecordCount = false
	page := []*Item{}
	total := 0
	seen := map[string]bool{}
	for i := 0; i < len(ids); i += QueryBatchRows {
		chunk := ids[i:min(i+QueryBatchRows, len(ids))]
		cq := sub
		cq.ItemIds = chunk
		items, _, err := repoQuery(&cq, nil)
		if err != nil {
			return nil, 0, err
		}
		byID := make(map[string]*Item, len(items))
		for _, it := range items {
			byID[it.ID] = it
		}
		for _, id := range chunk {
			it := byID[id]
			if it == nil || !visible(it) {
				continue
			}
			// A playlist may list an item twice; a box set lists it once.
			if folder.Kind != model.KindPlaylist {
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			if total >= start && (limit < 0 || len(page) < limit) {
				page = append(page, it)
			}
			total++
		}
	}
	return page, total, nil
}

// adjacentItems is UserViewBuilder.FilterForAdjacency over a recursive
// query: the item and its neighbours in the sorted result.
func adjacentItems(q *model.InternalItemsQuery) ([]*Item, int, error) {
	if q.Recursive && !IsEmptyID(q.ParentId) {
		if parent, err := GetItem(q.ParentId); err != nil {
			return nil, 0, err
		} else if parent != nil {
			if err := setTopParentIdsOrAncestors(q, []*Item{parent}); err != nil {
				return nil, 0, err
			}
		}
	}
	if q.UserID != "" {
		if err := addUserToQuery(q); err != nil {
			return nil, 0, err
		}
	}
	return adjacentWith(q, nil)
}

func adjacentWith(q *model.InternalItemsQuery, extra *sqlb) ([]*Item, int, error) {
	target := NormalizeID(q.AdjacentTo)
	tail, args := buildQuery(q, extra)
	order, oargs := applyOrder(q)
	var rows []struct{ Id string }
	if err := jf.QueryRows(&rows, "SELECT b.Id AS Id "+tail+order, append(args, oargs...)...); err != nil {
		return nil, 0, err
	}
	idx := -1
	for i, r := range rows {
		if r.Id == target {
			idx = i
			break
		}
	}
	if idx < 0 {
		return []*Item{}, 0, nil
	}
	var ids []string
	for i := max(idx-1, 0); i <= min(idx+1, len(rows)-1); i++ {
		ids = append(ids, rows[i].Id)
	}
	items, err := GetItems(ids)
	return items, len(items), err
}

// seasonItems is Season.GetItemsInternal: the season's episodes
// (Season.GetEpisodes, including specials that air in it).
func seasonItems(season *Item, q *model.InternalItemsQuery, u *jf.User) ([]*Item, int, error) {
	if q.Recursive || len(q.IncludeItemTypes) > 0 && !q.HasInclude(model.KindEpisode) {
		sub := *q
		sub.ParentId = season.ID
		sub.Recursive = true
		return QueryItems(&sub)
	}
	series, err := GetItem(season.SeriesID)
	if err != nil {
		return nil, 0, err
	}
	all, err := SeasonEpisodes(series, season, u, q)
	if err != nil {
		return nil, 0, err
	}
	return pageSlice(all, q), len(all), nil
}

// seriesSeasons is Series.GetItemsInternal for direct children: seasons
// (hiding missing ones unless the user displays missing episodes).
func seriesSeasons(series *Item, q *model.InternalItemsQuery, u *jf.User) ([]*Item, int, error) {
	sub := *q
	sub.ParentId = ""
	sub.Recursive = false
	sub.AncestorWithPresentationUniqueKey = ""
	sub.SeriesPresentationUniqueKey = series.PresentationUniqueKey
	if len(sub.IncludeItemTypes) == 0 {
		sub.IncludeItemTypes = []string{model.KindSeason}
	}
	sub.GroupByPresentationUniqueKey = false
	if len(sub.OrderBy) == 0 {
		sub.OrderBy = []model.OrderBy{{SortBy: model.SortIndexNumber, Order: model.Ascending}}
	}
	if u != nil && !u.Configuration.DisplayMissingEpisodes && sub.IsMissing == nil && sub.IsVirtualItem == nil {
		sub.IsVirtualItem = model.Ptr(false)
	}
	return repoQuery(&sub, nil)
}
