// Port of Jellyfin.Api/Controllers/TvShowsController.cs,
// Emby.Server.Implementations/TV/TVSeriesManager.cs (NextUp),
// MediaBrowser.Controller/Entities/TV/Series.cs (GetSeasons, GetEpisodes,
// GetSeasonEpisodes, FilterEpisodesBySeason), Season.GetEpisodes,
// Sorting/AiredEpisodeOrderComparer.cs and
// BaseItemRepository.GetNextUpSeriesKeys.
package library

import (
	"math/rand"
	"slices"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	route("GET", "/Shows/NextUp", jf.Authenticated, getNextUp)
	route("GET", "/Shows/Upcoming", jf.Authenticated, getUpcomingEpisodes)
	route("GET", "/Shows/{seriesId}/Episodes", jf.Authenticated, getEpisodes)
	route("GET", "/Shows/{seriesId}/Seasons", jf.Authenticated, getSeasons)
}

// compareAired is AiredEpisodeOrderComparer.Compare.
func compareAired(x, y *Item) int {
	if x.Kind != model.KindEpisode || y.Kind != model.KindEpisode {
		switch {
		case x.Kind != model.KindEpisode && y.Kind != model.KindEpisode:
			return 0
		case x.Kind != model.KindEpisode:
			return 1
		}
		return -1
	}
	xs := derefOr(x.ParentIndexNumber, -1) == 0
	ys := derefOr(y.ParentIndexNumber, -1) == 0
	switch {
	case xs && ys:
		return cmpInt64(specialValue(x), specialValue(y))
	case !xs && !ys:
		xv := derefOr(x.ParentIndexNumber, -1)*1000 + derefOr(x.IndexNumber, -1)
		yv := derefOr(y.ParentIndexNumber, -1)*1000 + derefOr(y.IndexNumber, -1)
		if c := cmpInt64(int64(xv), int64(yv)); c != 0 {
			return c
		}
		if x.PremiereDate != nil && y.PremiereDate != nil {
			return x.PremiereDate.Compare(*y.PremiereDate)
		}
		return 0
	case !xs:
		return episodeToSpecial(x, y)
	}
	return -episodeToSpecial(y, x)
}

func episodeToSpecial(x, y *Item) int {
	xSeason := derefOr(x.ParentIndexNumber, -1)
	ySeason := -1
	if y.Data.AirsAfterSeasonNumber != nil {
		ySeason = *y.Data.AirsAfterSeasonNumber
	} else if y.Data.AirsBeforeSeasonNumber != nil {
		ySeason = *y.Data.AirsBeforeSeasonNumber
	}
	if xSeason != ySeason {
		return cmpInt64(int64(xSeason), int64(ySeason))
	}
	if y.Data.AirsAfterSeasonNumber != nil {
		return -1
	}
	if y.Data.AirsBeforeEpisodeNumber == nil {
		return 1
	}
	if x.IndexNumber == nil {
		return 0
	}
	if *x.IndexNumber == *y.Data.AirsBeforeEpisodeNumber {
		return 1
	}
	return cmpInt64(int64(*x.IndexNumber), int64(*y.Data.AirsBeforeEpisodeNumber))
}

func specialValue(it *Item) int64 {
	season := 0
	if it.Data.AirsAfterSeasonNumber != nil {
		season = *it.Data.AirsAfterSeasonNumber
	} else if it.Data.AirsBeforeSeasonNumber != nil {
		season = *it.Data.AirsBeforeSeasonNumber
	}
	v := int64(season) * 1000000000
	if it.Data.AirsAfterSeasonNumber != nil {
		v += 1000000
	}
	v += int64(derefOr(it.Data.AirsBeforeEpisodeNumber, 0)) * 1000
	v += int64(derefOr(it.IndexNumber, 0))
	return v
}

func derefOr(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

func cmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func displaySpecialsWithinSeasons() bool {
	cfg := serverConfig()
	return cfg != nil && cfg.DisplaySpecialsWithinSeasons
}

// seriesEpisodesQuery returns every episode of a series (Series.GetEpisodes
// query), optionally including missing ones.
func seriesEpisodesQuery(series *Item, u *jf.User, includeMissing bool) ([]*Item, error) {
	q := NewUserQuery(u)
	q.SeriesPresentationUniqueKey = series.PresentationUniqueKey
	q.IncludeItemTypes = []string{model.KindEpisode}
	q.OrderBy = []model.OrderBy{{SortBy: model.SortSortName, Order: model.Ascending}}
	q.GroupByPresentationUniqueKey = false
	q.EnableTotalRecordCount = false
	if !includeMissing {
		q.IsMissing = model.Ptr(false)
	}
	items, _, err := repoQuery(q, nil)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		// scanner did not set SeriesPresentationUniqueKey: fall back to
		// the ancestor tree
		q2 := NewUserQuery(u)
		q2.AncestorIds = []string{series.ID}
		q2.IncludeItemTypes = []string{model.KindEpisode}
		q2.OrderBy = q.OrderBy
		q2.GroupByPresentationUniqueKey = false
		q2.EnableTotalRecordCount = false
		q2.IsMissing = q.IsMissing
		items, _, err = repoQuery(q2, nil)
	}
	return items, err
}

// filterEpisodesBySeason is Series.FilterEpisodesBySeason.
func filterEpisodesBySeason(episodes []*Item, season *Item, includeSpecials bool) []*Item {
	seasonNumber := season.IndexNumber
	supportSpecials := includeSpecials && seasonNumber != nil && *seasonNumber != 0
	var out []*Item
	for _, e := range episodes {
		current := e.ParentIndexNumber
		if supportSpecials {
			switch {
			case e.Data.AirsAfterSeasonNumber != nil:
				current = e.Data.AirsAfterSeasonNumber
			case e.Data.AirsBeforeSeasonNumber != nil:
				current = e.Data.AirsBeforeSeasonNumber
			}
		}
		switch {
		case current != nil && seasonNumber != nil && *current == *seasonNumber:
			out = append(out, e)
		case current == nil && seasonNumber == nil && season.IsVirtualItem:
			out = append(out, e)
		case e.SeasonID == season.ID:
			out = append(out, e)
		}
	}
	return out
}

// SeasonEpisodes is Season.GetEpisodes / Series.GetSeasonEpisodes, with
// the q filters (played, favorites...) applied as UserViewBuilder.Filter.
func SeasonEpisodes(series, season *Item, u *jf.User, q *model.InternalItemsQuery) ([]*Item, error) {
	includeMissing := u == nil || u.Configuration.DisplayMissingEpisodes
	var all []*Item
	var err error
	if series != nil {
		all, err = seriesEpisodesQuery(series, u, includeMissing)
	} else {
		sub := NewUserQuery(u)
		sub.AncestorIds = []string{season.ID}
		sub.IncludeItemTypes = []string{model.KindEpisode}
		sub.EnableTotalRecordCount = false
		all, _, err = repoQuery(sub, nil)
	}
	if err != nil {
		return nil, err
	}
	eps := filterEpisodesBySeason(all, season, displaySpecialsWithinSeasons())
	if derefOr(season.IndexNumber, -1) == 0 {
		slices.SortStableFunc(eps, func(a, b *Item) int { return strings.Compare(a.SortName, b.SortName) })
	} else {
		slices.SortStableFunc(eps, compareAired)
	}
	if q != nil && u != nil {
		eps, err = filterByQuery(eps, q)
		if err != nil {
			return nil, err
		}
	}
	return eps, nil
}

// filterByQuery applies the user-data filters of a query to an in-memory
// list (UserViewBuilder.Filter) by re-querying the ids.
func filterByQuery(items []*Item, q *model.InternalItemsQuery) ([]*Item, error) {
	if q.IsPlayed == nil && q.IsFavorite == nil && q.IsResumable == nil && q.IsFolder == nil && q.IsVirtualItem == nil && q.IsMissing == nil {
		return items, nil
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	sub := &model.InternalItemsQuery{UserID: q.UserID, ItemIds: ids, IsPlayed: q.IsPlayed, IsFavorite: q.IsFavorite, IsResumable: q.IsResumable, IsFolder: q.IsFolder, IsVirtualItem: q.IsVirtualItem, IsMissing: q.IsMissing}
	keep, err := QueryItemIDs(sub)
	if err != nil {
		return nil, err
	}
	var out []*Item
	for _, it := range items {
		if slices.Contains(keep, it.ID) {
			out = append(out, it)
		}
	}
	return out, nil
}

// seriesSeasonsList is Series.GetSeasons(user, options).
func seriesSeasonsList(series *Item, u *jf.User) ([]*Item, error) {
	q := NewUserQuery(u)
	q.EnableTotalRecordCount = false
	items, _, err := seriesSeasons(series, q, u)
	return items, err
}

// SeriesEpisodes is Series.GetEpisodes(user, options, includeMissing):
// episodes in season order, specials placed per DisplaySpecialsWithinSeasons.
func SeriesEpisodes(series *Item, u *jf.User, includeMissing bool) ([]*Item, error) {
	all, err := seriesEpisodesQuery(series, u, includeMissing)
	if err != nil {
		return nil, err
	}
	seasons, err := seriesSeasonsList(series, u)
	if err != nil {
		return nil, err
	}
	within := displaySpecialsWithinSeasons()
	var out []*Item
	seen := map[string]bool{}
	for _, s := range seasons {
		eps := filterEpisodesBySeason(all, s, within)
		if derefOr(s.IndexNumber, -1) == 0 {
			slices.SortStableFunc(eps, func(a, b *Item) int { return strings.Compare(a.SortName, b.SortName) })
		} else {
			slices.SortStableFunc(eps, compareAired)
		}
		for _, e := range eps {
			if !seen[e.ID] {
				seen[e.ID] = true
				out = append(out, e)
			}
		}
	}
	for _, e := range all {
		if !seen[e.ID] {
			out = append(out, e)
		}
	}
	return out, nil
}

func getEpisodes(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	seriesID, err := routeID(c, "seriesId")
	if err != nil {
		return nil, err
	}
	opts := dtoOptions(c)
	includeMissing := (u != nil && u.Configuration.DisplayMissingEpisodes) || (c.Auth != nil && c.Auth.IsAPIKey)
	var episodes []*Item
	if sid := NormalizeID(c.Query("seasonId")); sid != "" {
		season, err := GetItem(sid)
		if err != nil {
			return nil, err
		}
		if season == nil || season.Kind != model.KindSeason {
			return nil, jf.NotFound("No season exists with Id " + sid)
		}
		series, _ := GetItem(season.SeriesID)
		if episodes, err = seasonEpisodesFor(series, season, u, includeMissing); err != nil {
			return nil, err
		}
	} else {
		series, err := GetItem(seriesID)
		if err != nil {
			return nil, err
		}
		if series == nil || series.Kind != model.KindSeries {
			return nil, jf.NotFound("Series not found")
		}
		if n := qInt(c, "season"); n != nil {
			seasons, err := seriesSeasonsList(series, u)
			if err != nil {
				return nil, err
			}
			for _, s := range seasons {
				if s.IndexNumber != nil && *s.IndexNumber == *n {
					if episodes, err = seasonEpisodesFor(series, s, u, includeMissing); err != nil {
						return nil, err
					}
					break
				}
			}
		} else if episodes, err = SeriesEpisodes(series, u, includeMissing); err != nil {
			return nil, err
		}
	}
	if m := c.QueryBool("isMissing"); m != nil {
		episodes = slices.DeleteFunc(episodes, func(e *Item) bool { return isMissingEpisode(e) != *m })
	}
	if start := NormalizeID(c.Query("startItemId")); start != "" {
		i := slices.IndexFunc(episodes, func(e *Item) bool { return e.ID == start })
		if i < 0 {
			episodes = nil
		} else {
			episodes = episodes[i:]
		}
	}
	if adj := NormalizeID(c.Query("adjacentTo")); adj != "" {
		episodes = filterForAdjacency(episodes, adj)
	}
	if strings.EqualFold(c.Query("sortBy"), model.SortRandom) {
		rand.Shuffle(len(episodes), func(i, j int) { episodes[i], episodes[j] = episodes[j], episodes[i] })
	}
	total := len(episodes)
	page := pageSlice(episodes, &model.InternalItemsQuery{StartIndex: qInt(c, "startIndex"), Limit: qInt(c, "limit")})
	return dtoResult(page, total, qInt(c, "startIndex"), opts, u)
}

func seasonEpisodesFor(series, season *Item, u *jf.User, includeMissing bool) ([]*Item, error) {
	eps, err := SeasonEpisodes(series, season, u, nil)
	if err != nil {
		return nil, err
	}
	if !includeMissing {
		eps = slices.DeleteFunc(eps, func(e *Item) bool { return e.IsVirtualItem })
	}
	return eps, nil
}

// isMissingEpisode is Episode.IsMissingEpisode.
func isMissingEpisode(e *Item) bool { return e.LocationType() == model.LocationVirtual }

// filterForAdjacency is UserViewBuilder.FilterForAdjacency.
func filterForAdjacency(items []*Item, id string) []*Item {
	i := slices.IndexFunc(items, func(e *Item) bool { return e.ID == id })
	if i < 0 {
		return nil
	}
	return items[max(i-1, 0):min(i+2, len(items))]
}

func getSeasons(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	seriesID, err := routeID(c, "seriesId")
	if err != nil {
		return nil, err
	}
	series, err := itemForUser(seriesID, u)
	if err != nil {
		return nil, err
	}
	if series.Kind != model.KindSeries {
		return nil, jf.NotFound("Series not found")
	}
	q := NewUserQuery(u)
	q.IsMissing = c.QueryBool("isMissing")
	q.IsSpecialSeason = c.QueryBool("isSpecialSeason")
	q.EnableTotalRecordCount = false
	seasons, _, err := seriesSeasons(series, q, u)
	if err != nil {
		return nil, err
	}
	if adj := NormalizeID(c.Query("adjacentTo")); adj != "" {
		seasons = filterForAdjacency(seasons, adj)
	}
	opts := dtoOptions(c)
	dtos, err := ToDtos(seasons, opts, u)
	if err != nil {
		return nil, err
	}
	return resultOf(dtos, len(dtos), nil)
}

func getUpcomingEpisodes(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	opts := dtoOptions(c)
	now := nowUTC()
	minPremiere := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	q := NewUserQuery(u)
	q.IncludeItemTypes = []string{model.KindEpisode}
	q.OrderBy = []model.OrderBy{{SortBy: model.SortPremiereDate, Order: model.Ascending}, {SortBy: model.SortSortName, Order: model.Ascending}}
	q.MinPremiereDate = &minPremiere
	q.StartIndex, q.Limit = qInt(c, "startIndex"), qInt(c, "limit")
	q.ParentId = NormalizeID(c.Query("parentId"))
	q.Recursive = true
	q.DtoOptions = opts
	q.EnableTotalRecordCount = false
	items, _, err := QueryItems(q)
	if err != nil {
		return nil, err
	}
	if u != nil {
		items = slices.DeleteFunc(items, func(it *Item) bool { return !IsVisible(it, u) })
	}
	return dtoResult(items, len(items), q.StartIndex, opts, u)
}

// NextUpQuery is MediaBrowser.Model.Querying.NextUpQuery.
type NextUpQuery struct {
	ParentID               string
	SeriesID               string
	StartIndex             *int
	Limit                  *int
	EnableTotalRecordCount bool
	NextUpDateCutoff       time.Time
	EnableResumable        bool
	EnableRewatching       bool
}

// GetNextUp is TVSeriesManager.GetNextUp.
//
// Upstream builds the result lazily (IEnumerable): without
// EnableTotalRecordCount, Skip/Take stops evaluating series once the page
// is full. The port does the same, reading the watched-series keys from
// SQL in batches (GetNextUpSeriesKeys ordered by last played date) so a
// large history never loads at once.
func GetNextUp(u *jf.User, req NextUpQuery, opts model.DtoOptions) ([]*Item, int, error) {
	if req.SeriesID != "" {
		series, err := GetItem(req.SeriesID)
		if err != nil {
			return nil, 0, err
		}
		if series != nil && series.Kind == model.KindSeries {
			key := series.GetPresentationUniqueKey()
			eps, err := nextUpEpisodes(req, u, func(offset, n int) ([]string, error) {
				if offset > 0 {
					return nil, nil
				}
				return []string{key}, nil
			})
			if err != nil {
				return nil, 0, err
			}
			return nextUpResult(eps, req)
		}
	}
	var parents []*Item
	if req.ParentID != "" {
		if p, err := GetItem(req.ParentID); err != nil {
			return nil, 0, err
		} else if p != nil {
			parents = []*Item{p}
		}
	} else {
		kids, err := userRootChildren(u)
		if err != nil {
			return nil, 0, err
		}
		excludes := normIDs(u.Configuration.LatestItemsExcludes)
		for _, k := range kids {
			if k.IsFolder && !slices.Contains(excludes, k.ID) {
				parents = append(parents, k)
			}
		}
	}
	eps, err := nextUpEpisodes(req, u, func(offset, n int) ([]string, error) {
		return nextUpSeriesKeys(u, parents, req.NextUpDateCutoff, offset, n)
	})
	if err != nil {
		return nil, 0, err
	}
	return nextUpResult(eps, req)
}

// nextUpKeyBatch is how many series keys one SQL query reads.
const nextUpKeyBatch = 200

// nextUpSeriesKeys is LibraryManager/BaseItemRepository.GetNextUpSeriesKeys,
// one batch of keys (most recently played first).
func nextUpSeriesKeys(u *jf.User, parents []*Item, cutoff time.Time, offset, limit int) ([]string, error) {
	q := NewUserQuery(u)
	if err := setTopParentIdsOrAncestors(q, parents); err != nil {
		return nil, err
	}
	if len(q.AncestorIds) == 0 && len(q.TopParentIds) == 0 {
		if err := addUserToQuery(q); err != nil {
			return nil, err
		}
	}
	b := &sqlb{}
	if len(q.TopParentIds) > 0 {
		b.in("b.TopParentId", normIDs(q.TopParentIds), false)
	} else if len(q.AncestorIds) > 0 {
		ph, args := inList(normIDs(q.AncestorIds))
		b.add("EXISTS (SELECT 1 FROM AncestorIds a WHERE a.ItemId = b.Id AND a.ParentItemId IN ("+ph+"))", args...)
	}
	b.add("b.Type = ?", TypeName(model.KindEpisode))
	var rows []struct{ K string }
	args := append(append([]any{u.ID}, b.args...), cutoff.UTC().Format(dbTimeLayout), limit, offset)
	err := jf.QueryRows(&rows, `SELECT b.SeriesPresentationUniqueKey AS K, MAX(ud.LastPlayedDate) AS D FROM BaseItems b JOIN UserData ud ON ud.ItemId = b.Id AND ud.UserId = ?
WHERE `+b.where()+` AND b.SeriesPresentationUniqueKey IS NOT NULL GROUP BY b.SeriesPresentationUniqueKey HAVING D IS NOT NULL AND D >= ? ORDER BY D DESC, K LIMIT ? OFFSET ?`, args...)
	keys := make([]string, len(rows))
	for i, r := range rows {
		keys[i] = r.K
	}
	return keys, err
}

type nextUpCandidate struct {
	key         string
	lastWatched time.Time
	get         func() (*Item, error)
}

// nextUpEpisodes is TVSeriesManager.GetNextUpEpisodes plus the lazy
// evaluation of GetResult: when the total isn't requested it stops once
// StartIndex+Limit episodes are found.
func nextUpEpisodes(req NextUpQuery, u *jf.User, keys func(offset, n int) ([]string, error)) ([]*Item, error) {
	need := -1
	if !req.EnableTotalRecordCount && req.Limit != nil {
		need = max(*req.Limit, 0)
		if req.StartIndex != nil {
			need += max(*req.StartIndex, 0)
		}
	}
	var out []*Item
	collect := func(c nextUpCandidate) (bool, error) {
		ep, err := c.get()
		if err != nil {
			return false, err
		}
		if ep != nil {
			out = append(out, ep)
		}
		return need >= 0 && len(out) >= need, nil
	}
	if need == 0 {
		return nil, nil
	}
	if !req.EnableRewatching {
		for offset := 0; ; offset += nextUpKeyBatch {
			batch, err := keys(offset, nextUpKeyBatch)
			if err != nil {
				return nil, err
			}
			for _, k := range batch {
				c, err := nextUpFor(k, u, req.EnableResumable, false)
				if err != nil {
					return nil, err
				}
				if done, err := collect(c); err != nil || done {
					return out, err
				}
			}
			if len(batch) < nextUpKeyBatch {
				return out, nil
			}
		}
	}
	// Rewatching orders every candidate by its last watched date, which
	// needs the last-watched lookup of all series (as upstream); episodes
	// are still resolved lazily.
	var cands []nextUpCandidate
	for offset := 0; ; offset += nextUpKeyBatch {
		batch, err := keys(offset, nextUpKeyBatch)
		if err != nil {
			return nil, err
		}
		for _, k := range batch {
			c, err := nextUpFor(k, u, req.EnableResumable, false)
			if err != nil {
				return nil, err
			}
			cands = append(cands, c)
		}
		if len(batch) < nextUpKeyBatch {
			break
		}
	}
	n := len(cands)
	for i := 0; i < n; i++ {
		c, err := nextUpFor(cands[i].key, u, false, true)
		if err != nil {
			return nil, err
		}
		cands = append(cands, c)
	}
	slices.SortStableFunc(cands, func(a, b nextUpCandidate) int { return b.lastWatched.Compare(a.lastWatched) })
	for _, c := range cands {
		if done, err := collect(c); err != nil || done {
			return out, err
		}
	}
	return out, nil
}

// nextUpFor is TVSeriesManager.GetNextUp(seriesKey, ...).
func nextUpFor(seriesKey string, u *jf.User, includeResumable, includePlayed bool) (nextUpCandidate, error) {
	last := NewUserQuery(u)
	last.SeriesPresentationUniqueKey = seriesKey
	last.IncludeItemTypes = []string{model.KindEpisode}
	last.IncludeVersions = true
	last.IsPlayed = model.Ptr(true)
	last.Limit = model.Ptr(1)
	last.ParentIndexNumberNotEquals = model.Ptr(0)
	last.EnableTotalRecordCount = false
	if includePlayed {
		last.OrderBy = []model.OrderBy{{SortBy: model.SortDatePlayed, Order: model.Descending}, {SortBy: model.SortParentIndexNumber, Order: model.Descending}, {SortBy: model.SortIndexNumber, Order: model.Descending}}
	} else {
		last.OrderBy = []model.OrderBy{{SortBy: model.SortParentIndexNumber, Order: model.Descending}, {SortBy: model.SortIndexNumber, Order: model.Descending}}
	}
	lastItems, _, err := repoQuery(last, nil)
	if err != nil {
		return nextUpCandidate{}, err
	}
	var lastWatched *Item
	if len(lastItems) > 0 {
		lastWatched = lastItems[0]
	}
	get := func() (*Item, error) {
		next := NewUserQuery(u)
		next.SeriesPresentationUniqueKey = seriesKey
		next.IncludeItemTypes = []string{model.KindEpisode}
		next.OrderBy = []model.OrderBy{{SortBy: model.SortParentIndexNumber, Order: model.Ascending}, {SortBy: model.SortIndexNumber, Order: model.Ascending}}
		next.Limit = model.Ptr(1)
		next.IsPlayed = model.Ptr(includePlayed)
		next.IsVirtualItem = model.Ptr(false)
		next.ParentIndexNumberNotEquals = model.Ptr(0)
		next.EnableTotalRecordCount = false
		if lastWatched != nil && lastWatched.ParentIndexNumber != nil {
			idx := lastWatched.Data.IndexNumberEnd
			if idx == nil {
				idx = lastWatched.IndexNumber
			}
			if idx != nil {
				next.MinParentAndIndexNumber = &[2]int{*lastWatched.ParentIndexNumber, *idx + 1}
			}
		}
		items, _, err := repoQuery(next, nil)
		if err != nil {
			return nil, err
		}
		var nextEp *Item
		if len(items) > 0 {
			nextEp = items[0]
		}
		if displaySpecialsWithinSeasons() {
			sq := NewUserQuery(u)
			sq.SeriesPresentationUniqueKey = seriesKey
			sq.ParentIndexNumber = model.Ptr(0)
			sq.IncludeItemTypes = []string{model.KindEpisode}
			sq.IsPlayed = model.Ptr(includePlayed)
			sq.IsVirtualItem = model.Ptr(false)
			sq.EnableTotalRecordCount = false
			specials, _, err := repoQuery(sq, nil)
			if err != nil {
				return nil, err
			}
			var considered []*Item
			for _, s := range specials {
				if s.Data.AirsBeforeSeasonNumber != nil || s.Data.AirsAfterSeasonNumber != nil {
					considered = append(considered, s)
				}
			}
			if lastWatched != nil {
				considered = append(considered, lastWatched)
			}
			if nextEp != nil {
				considered = append(considered, nextEp)
			}
			slices.SortStableFunc(considered, compareAired)
			if lastWatched != nil {
				i := slices.IndexFunc(considered, func(e *Item) bool { return e.ID == lastWatched.ID })
				considered = considered[i+1:]
			}
			nextEp = nil
			if len(considered) > 0 {
				nextEp = considered[0]
			}
		}
		if nextEp != nil && !includeResumable {
			d, err := GetUserData(u.ID, nextEp)
			if err != nil {
				return nil, err
			}
			if d.PlaybackPositionTicks > 0 {
				return nil, nil
			}
		}
		return nextEp, nil
	}
	c := nextUpCandidate{key: seriesKey, get: get}
	if lastWatched != nil {
		d, err := GetUserData(u.ID, lastWatched)
		if err != nil {
			return c, err
		}
		if d.LastPlayedDate != nil {
			c.lastWatched = *d.LastPlayedDate
		} else {
			c.lastWatched = time.Time{}.AddDate(0, 0, 1)
		}
	}
	return c, nil
}

func nextUpResult(items []*Item, req NextUpQuery) ([]*Item, int, error) {
	total := 0
	if req.EnableTotalRecordCount {
		total = len(items)
	}
	return pageSlice(items, &model.InternalItemsQuery{StartIndex: req.StartIndex, Limit: req.Limit}), total, nil
}

func getNextUp(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := requireUserFor(c)
	if err != nil {
		return nil, err
	}
	opts := dtoOptions(c)
	req := NextUpQuery{
		Limit: qInt(c, "limit"), ParentID: NormalizeID(c.Query("parentId")), SeriesID: NormalizeID(c.Query("seriesId")),
		StartIndex: qInt(c, "startIndex"), EnableTotalRecordCount: qBoolDefault(c, "enableTotalRecordCount", true),
		EnableResumable: qBoolDefault(c, "enableResumable", true), EnableRewatching: qBoolDefault(c, "enableRewatching", false),
	}
	if t := qDate(c, "nextUpDateCutoff"); t != nil {
		req.NextUpDateCutoff = *t
	}
	items, total, err := GetNextUp(u, req, opts)
	if err != nil {
		return nil, err
	}
	return dtoResult(items, total, req.StartIndex, opts, u)
}
