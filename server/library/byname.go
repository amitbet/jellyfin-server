// Port of the items-by-name machinery: LibraryManager.GetGenre/GetStudio/
// GetArtist/GetPerson/GetYear/GetMusicGenre (CreateItemByName,
// GetItemByNameId), the Genre/Studio/Person/MusicArtist/Year GetPath
// helpers, the GenresValidator / MusicGenresValidator / StudiosValidator /
// ArtistsValidator / PeopleValidator post-scan tasks, and
// BaseItemRepository.GetItemValues (Genres, MusicGenres, Studios, Artists,
// AlbumArtists queries).
package library

import (
	"strconv"
	"strings"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

var byNameDirs = map[string]string{
	model.KindGenre:       `metadata\Genre\`,
	model.KindMusicGenre:  `metadata\MusicGenre\`,
	model.KindStudio:      `metadata\Studio\`,
	model.KindPerson:      `metadata\People\`,
	model.KindMusicArtist: `metadata\artists\`,
	model.KindYear:        `metadata\Year\`,
}

// validFileName is FileSystem.GetValidFilename (invalid characters become
// spaces) followed by a trim.
func validFileName(name string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			return ' '
		}
		return r
	}, name))
}

// ByNamePath is <Type>.GetPath(name).
func ByNamePath(kind, name string) string { return byNameDirs[kind] + validFileName(name) }

// ByNameID is LibraryManager.GetGenreId/GetStudioId/... (GetItemByNameId
// with normalized, case-insensitive ids).
func ByNameID(kind, name string) string {
	return MD5Guid(TypeName(kind) + strings.ToLower(ByNamePath(kind, name)))
}

// GetOrCreateByName is LibraryManager.CreateItemByName: the Genre,
// MusicGenre, Studio, Person, MusicArtist or Year item for a name,
// created when missing. Music artists found as library folders (non
// by-name MusicArtist items with that exact name) win.
func GetOrCreateByName(kind, name string) (*Item, error) {
	if kind == model.KindMusicArtist {
		items, err := loadItems(`WHERE Type = ? AND Name = ? ORDER BY CASE WHEN ParentId IS NULL THEN 1 ELSE 0 END LIMIT 1`, TypeName(kind), name)
		if err != nil {
			return nil, err
		}
		if len(items) > 0 {
			return items[0], nil
		}
	}
	if kind == model.KindYear {
		if n, err := strconv.Atoi(name); err != nil || n <= 0 {
			return nil, jf.BadRequest("Years less than or equal to 0 are invalid.")
		}
	}
	id := ByNameID(kind, name)
	it, err := GetItem(id)
	if err != nil || it != nil {
		return it, err
	}
	it = &Item{ID: id, Kind: kind, Name: name, Path: ByNamePath(kind, name), IsFolder: kind == model.KindMusicArtist}
	if kind == model.KindYear {
		y, _ := strconv.Atoi(name)
		it.ProductionYear = &y
	}
	if err := SaveItem(it); err != nil {
		return nil, err
	}
	return it, nil
}

var musicKinds = []string{model.KindAudio, model.KindMusicAlbum, model.KindMusicVideo, model.KindMusicArtist}

// ValidateItemsByName creates missing Genre, MusicGenre, Studio,
// MusicArtist and Person items (the post-scan validators). It creates at
// most max items per call and reports whether more remain, so a scan job
// can call it in batches.
func ValidateItemsByName(max int) (bool, error) {
	if max <= 0 {
		max = 200
	}
	music := typeNamesOf(musicKinds)
	mph, margs := inList(music)
	type src struct {
		kind string
		sql  string
		args []any
	}
	sources := []src{
		{model.KindGenre, `SELECT DISTINCT v.Value AS Value FROM ItemValues v JOIN ItemValuesMap m ON m.ItemValueId = v.ItemValueId JOIN BaseItems b ON b.Id = m.ItemId WHERE v.Type = 2 AND b.Type NOT IN (` + mph + `)`, margs},
		{model.KindMusicGenre, `SELECT DISTINCT v.Value AS Value FROM ItemValues v JOIN ItemValuesMap m ON m.ItemValueId = v.ItemValueId JOIN BaseItems b ON b.Id = m.ItemId WHERE v.Type = 2 AND b.Type IN (` + mph + `)`, margs},
		{model.KindStudio, `SELECT DISTINCT Value FROM ItemValues WHERE Type = 3`, nil},
		{model.KindMusicArtist, `SELECT DISTINCT Value FROM ItemValues WHERE Type IN (0, 1)`, nil},
		{model.KindPerson, `SELECT DISTINCT Name AS Value FROM Peoples`, nil},
	}
	created := 0
	for _, s := range sources {
		var rows []struct{ Value string }
		if err := jf.QueryRows(&rows, s.sql+` LIMIT 9000`, s.args...); err != nil {
			return false, err
		}
		var want []*Item
		ids := make([]string, 0, len(rows))
		for _, r := range rows {
			if strings.TrimSpace(r.Value) == "" {
				continue
			}
			ids = append(ids, ByNameID(s.kind, r.Value))
		}
		existing := map[string]bool{}
		for start := 0; start < len(ids); start += 500 {
			end := min(start+500, len(ids))
			ph, args := inList(ids[start:end])
			var ex []struct{ Id string }
			if err := jf.QueryRows(&ex, `SELECT Id FROM BaseItems WHERE Id IN (`+ph+`)`, args...); err != nil {
				return false, err
			}
			for _, e := range ex {
				existing[e.Id] = true
			}
		}
		for _, r := range rows {
			if strings.TrimSpace(r.Value) == "" {
				continue
			}
			id := ByNameID(s.kind, r.Value)
			if existing[id] {
				continue
			}
			if s.kind == model.KindMusicArtist {
				var n []struct{ N int }
				if err := jf.QueryRows(&n, `SELECT COUNT(*) AS N FROM BaseItems WHERE Type = ? AND Name = ?`, TypeName(s.kind), r.Value); err != nil {
					return false, err
				}
				if len(n) > 0 && n[0].N > 0 {
					continue
				}
			}
			existing[id] = true
			want = append(want, &Item{ID: id, Kind: s.kind, Name: r.Value, Path: ByNamePath(s.kind, r.Value), IsFolder: s.kind == model.KindMusicArtist})
			if created+len(want) >= max {
				break
			}
		}
		if len(want) > 0 {
			if err := SaveItems(want); err != nil {
				return false, err
			}
			created += len(want)
		}
		if created >= max {
			return true, nil
		}
	}
	return false, nil
}

// ItemValueResult is one row of GetItemValues: the by-name item and its
// counts (nil when the query has no IncludeItemTypes).
type ItemValueResult struct {
	Item   *Item
	Counts *model.ItemCounts
}

// Item value types per query (BaseItemRepository._get*ValueTypes).
var (
	AllArtistsValueTypes  = []int{ivArtist, ivAlbumArtist}
	ArtistValueTypes      = []int{ivArtist}
	AlbumArtistValueTypes = []int{ivAlbumArtist}
	StudioValueTypes      = []int{ivStudios}
	GenreValueTypes       = []int{ivGenre}
)

// QueryItemValues is LibraryManager.GetGenres/GetMusicGenres/GetStudios/
// GetArtists/GetAlbumArtists/GetAllArtists (BaseItemRepository.GetItemValues):
// the by-name items of returnKind referenced by the items the query
// matches. Returns the page and the total (when EnableTotalRecordCount).
func QueryItemValues(q *model.InternalItemsQuery, valueTypes []int, returnKind string) ([]ItemValueResult, int, error) {
	if q.UserID != "" {
		if err := addUserToQuery(q); err != nil {
			return nil, 0, err
		}
	}
	if err := setTopParentOrAncestorIds(q); err != nil {
		return nil, 0, err
	}
	if q.Limit == nil {
		q.EnableTotalRecordCount = false
	}
	inner := &model.InternalItemsQuery{
		UserID: q.UserID, ExcludeItemTypes: q.ExcludeItemTypes, IncludeItemTypes: q.IncludeItemTypes, MediaTypes: q.MediaTypes,
		AncestorIds: q.AncestorIds, ItemIds: q.ItemIds, TopParentIds: q.TopParentIds, ParentId: q.ParentId,
		IsAiring: q.IsAiring, IsMovie: q.IsMovie, IsSports: q.IsSports, IsKids: q.IsKids, IsNews: q.IsNews, IsSeries: q.IsSeries,
		MaxParentalRating: q.MaxParentalRating, BlockUnratedItems: q.BlockUnratedItems,
		ExcludeInheritedTags: q.ExcludeInheritedTags, IncludeInheritedTags: q.IncludeInheritedTags,
	}
	ib := &sqlb{}
	ib.add("b.Id <> ?", PlaceholderID)
	translateQuery(inner, ib)
	tph, targs := inList(valueTypes)
	valuesSQL := `SELECT v.CleanValue FROM ItemValues v JOIN ItemValuesMap m ON m.ItemValueId = v.ItemValueId WHERE v.Type IN (` + tph + `) AND m.ItemId IN (SELECT b.Id FROM BaseItems b WHERE ` + ib.where() + `)`
	valuesArgs := append(append([]any{}, targs...), ib.args...)

	outer := &model.InternalItemsQuery{
		UserID: q.UserID, IsPlayed: q.IsPlayed, IsFavorite: q.IsFavorite, IsFavoriteOrLiked: q.IsFavoriteOrLiked, IsLiked: q.IsLiked,
		IsLocked: q.IsLocked, NameLessThan: q.NameLessThan, NameStartsWith: q.NameStartsWith, NameStartsWithOrGreater: q.NameStartsWithOrGreater,
		Tags: q.Tags, OfficialRatings: q.OfficialRatings, StudioIds: q.StudioIds, GenreIds: q.GenreIds, Genres: q.Genres,
		Years: q.Years, NameContains: q.NameContains, SearchTerm: q.SearchTerm, ExcludeItemIds: q.ExcludeItemIds, ImageTypes: q.ImageTypes,
	}
	ob := &sqlb{}
	ob.add("b.Type = ?", TypeName(returnKind))
	ob.add("b.CleanName IN ("+valuesSQL+")", valuesArgs...)
	translateQuery(outer, ob)
	tail := `FROM BaseItems b WHERE b.Id IN (SELECT MIN(b.Id) FROM BaseItems b WHERE ` + ob.where() + ` GROUP BY b.PresentationUniqueKey)`
	args := ob.args
	total := -1
	if q.EnableTotalRecordCount {
		var n []struct{ N int }
		if err := jf.QueryRows(&n, `SELECT COUNT(*) AS N `+tail, args...); err != nil {
			return nil, 0, err
		}
		if len(n) > 0 {
			total = n[0].N
		}
	}
	order, oargs := applyOrder(q)
	items := []*Item{}
	if err := batchedRows(q, `SELECT `+prefixed(itemCols)+` `+tail+order, append(append([]any{}, args...), oargs...), func(rows []itemRow) bool {
		for i := range rows {
			items = append(items, rows[i].toItem())
		}
		return true
	}); err != nil {
		return nil, 0, err
	}
	if err := attachRelations(items); err != nil {
		return nil, 0, err
	}
	out := make([]ItemValueResult, len(items))
	for i, it := range items {
		out[i] = ItemValueResult{Item: it}
		if len(q.IncludeItemTypes) > 0 {
			// counts of the matching items that reference this value
			cq := &model.InternalItemsQuery{UserID: q.UserID, ExcludeItemTypes: q.ExcludeItemTypes, IncludeItemTypes: q.IncludeItemTypes,
				MediaTypes: q.MediaTypes, AncestorIds: q.AncestorIds, ExcludeItemIds: q.ExcludeItemIds, ItemIds: q.ItemIds,
				TopParentIds: q.TopParentIds, ParentId: q.ParentId, IsPlayed: q.IsPlayed}
			cb := &sqlb{}
			cb.add("b.Id <> ?", PlaceholderID)
			translateQuery(cq, cb)
			cb.add(`EXISTS (SELECT 1 FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId WHERE m.ItemId = b.Id AND v.Type IN (`+tph+`) AND v.CleanValue = ?)`, append(append([]any{}, targs...), it.CleanName)...)
			var counts []struct {
				Type string
				N    int
			}
			if err := jf.QueryRows(&counts, `SELECT b.Type AS Type, COUNT(*) AS N FROM BaseItems b WHERE `+cb.where()+` GROUP BY b.Type`, cb.args...); err != nil {
				return nil, 0, err
			}
			c := &model.ItemCounts{}
			for _, r := range counts {
				switch KindOf(r.Type) {
				case model.KindSeries:
					c.SeriesCount = r.N
				case model.KindEpisode:
					c.EpisodeCount = r.N
				case model.KindMovie:
					c.MovieCount = r.N
				case model.KindMusicAlbum:
					c.AlbumCount = r.N
				case model.KindMusicArtist:
					c.ArtistCount = r.N
				case model.KindAudio:
					c.SongCount = r.N
				case model.KindTrailer:
					c.TrailerCount = r.N
				}
			}
			out[i].Counts = c
		}
	}
	if total < 0 {
		total = len(out)
	}
	return out, total, nil
}

// ItemValueNames is BaseItemRepository.GetItemValueNames.
func ItemValueNames(valueTypes []int, withKinds, excludeKinds []string) ([]string, error) {
	b := &sqlb{}
	tph, targs := inList(valueTypes)
	b.add("v.Type IN ("+tph+")", targs...)
	if len(withKinds) > 0 {
		b.in("b.Type", typeNamesOf(withKinds), false)
	}
	if len(excludeKinds) > 0 {
		b.in("b.Type", typeNamesOf(excludeKinds), true)
	}
	var rows []struct{ Value string }
	if err := jf.QueryRows(&rows, `SELECT MIN(v.Value) AS Value FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId JOIN BaseItems b ON b.Id = m.ItemId WHERE `+b.where()+` GROUP BY v.CleanValue ORDER BY v.CleanValue LIMIT 9000`, b.args...); err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Value
	}
	return out, nil
}
