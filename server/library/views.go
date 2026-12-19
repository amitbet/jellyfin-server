// Port of Emby.Server.Implementations/Library/UserViewManager.cs
// (GetUserViews, GetLatestItems), LibraryManager.GetNamedView /
// GetShadowView, MediaBrowser.Controller/Entities/UserView.cs (grouping
// rules) and BaseItemRepository.GetLatestItemList.
package library

import (
	"slices"
	"strings"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// UserViewQuery is MediaBrowser.Model.Library.UserViewQuery.
type UserViewQuery struct {
	IncludeExternalContent bool
	IncludeHidden          bool
	PresetViews            []string
}

func isEligibleForGrouping(viewType string) bool {
	return viewType == model.CollectionMovies || viewType == model.CollectionTvShows || viewType == ""
}

// namedView is LibraryManager.GetNamedView(user, name, parentId, viewType, sortName).
func namedView(u *jf.User, name, parentID, viewType, sortName string) (*Item, error) {
	idValues := "38_namedview_" + name + u.ID + parentID + viewType
	id := NewItemID(idValues, model.KindUserView)
	it, err := GetItem(id)
	if err != nil || it != nil {
		return it, err
	}
	it = &Item{ID: id, Kind: model.KindUserView, Name: name, Path: "metadata/views/" + id, IsFolder: true, ForcedSortName: sortName}
	it.Data.ViewType = viewType
	it.Data.UserId = u.ID
	it.Data.DisplayParentId = parentID
	if err := SaveItem(it); err != nil {
		return nil, err
	}
	return it, nil
}

// shadowView is LibraryManager.GetShadowView(parent, viewType, sortName).
func shadowView(parent *Item, viewType, sortName string) (*Item, error) {
	idValues := "38_namedview_" + parent.Name + DashedID(parent.ID) + viewType
	id := NewItemID(idValues, model.KindUserView)
	it, err := GetItem(id)
	if err != nil || it != nil {
		return it, err
	}
	it = &Item{ID: id, Kind: model.KindUserView, Name: parent.Name, Path: parent.Path, IsFolder: true, ForcedSortName: sortName, ParentID: parent.ID}
	it.Data.ViewType = viewType
	it.Data.DisplayParentId = parent.ID
	if err := SaveItem(it); err != nil {
		return nil, err
	}
	return it, nil
}

// GetUserViews is UserViewManager.GetUserViews.
func GetUserViews(u *jf.User, query UserViewQuery) ([]*Item, error) {
	folders, err := userRootChildren(u)
	if err != nil {
		return nil, err
	}
	var grouped []*Item
	var list []*Item
	for _, f := range folders {
		viewType := f.CollectionType()
		if viewType == model.CollectionPlaylists {
			n, err := CountItems(&model.InternalItemsQuery{UserID: u.ID, IncludeItemTypes: []string{model.KindPlaylist}, ParentId: f.ID})
			if err != nil {
				return nil, err
			}
			if n == 0 {
				continue
			}
			// UserView.IsUserSpecific: a per-user named view
			v, err := namedView(u, f.Name, f.ID, viewType, "")
			if err != nil {
				return nil, err
			}
			list = append(list, v)
			continue
		}
		if f.Kind == model.KindCollectionFolder && isEligibleForGrouping(viewType) && u.IsFolderGrouped(f.ID) {
			grouped = append(grouped, f)
			continue
		}
		if slices.Contains(query.PresetViews, viewType) {
			v, err := shadowView(f, viewType, "")
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		} else {
			list = append(list, f)
		}
	}
	for _, vt := range []string{model.CollectionMovies, model.CollectionTvShows} {
		var parents []*Item
		for _, g := range grouped {
			if ct := g.CollectionType(); ct == vt || ct == "" {
				parents = append(parents, g)
			}
		}
		if len(parents) == 0 {
			continue
		}
		if len(parents) == 1 && parents[0].CollectionType() == vt {
			if !slices.Contains(query.PresetViews, vt) {
				list = append(list, parents[0])
			} else {
				v, err := shadowView(parents[0], vt, "")
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			continue
		}
		name := "Movies"
		if vt == model.CollectionTvShows {
			name = "Shows"
		}
		v, err := namedView(u, name, "", vt, "")
		if err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	if cfg := serverConfig(); cfg != nil && cfg.EnableFolderView {
		id := NewItemID("metadata/views/folders_namedview_Folders", model.KindUserView)
		v, err := GetItem(id)
		if err != nil {
			return nil, err
		}
		if v == nil {
			v = &Item{ID: id, Kind: model.KindUserView, Name: "Folders", Path: "metadata/views/folders", IsFolder: true}
			v.Data.ViewType = model.CollectionFolders
			if err := SaveItem(v); err != nil {
				return nil, err
			}
		}
		list = append(list, v)
	}
	if query.IncludeExternalContent && u.Policy.EnableLiveTvAccess && tvEnabled() {
		v, err := namedView(u, "Live TV", "", model.CollectionLiveTv, "")
		if err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	if !query.IncludeHidden {
		list = slices.DeleteFunc(list, func(it *Item) bool { return slices.Contains(u.Configuration.MyMediaExcludes, it.ID) })
	}
	// order by OrderedViews, then by sort name
	orders := normIDs(u.Configuration.OrderedViews)
	index := func(it *Item) int {
		i := slices.Index(orders, it.ID)
		if i == -1 && it.Kind == model.KindUserView && it.Data.DisplayParentId != "" {
			i = slices.Index(orders, it.Data.DisplayParentId)
		}
		if i == -1 {
			return 1 << 30
		}
		return i
	}
	slices.SortStableFunc(list, func(a, b *Item) int {
		if ia, ib := index(a), index(b); ia != ib {
			return ia - ib
		}
		return strings.Compare(a.SortName, b.SortName)
	})
	return list, nil
}

// latestIndexContainer is BaseItem.LatestItemsIndexContainer.
func latestIndexContainer(it *Item) *Item {
	switch it.Kind {
	case model.KindEpisode:
		if s, _ := GetItem(it.SeriesID); s != nil {
			return s
		}
	case model.KindAudio:
		ctx := newDtoCtx()
		return ctx.albumOf(it)
	}
	return nil
}

// LatestGroup is one entry of UserViewManager.GetLatestItems.
type LatestGroup struct {
	Container *Item
	Items     []*Item
}

// LatestItemsQuery is MediaBrowser.Model.Querying.LatestItemsQuery.
type LatestItemsQuery struct {
	ParentID         string
	StartIndex       *int
	Limit            *int
	IncludeItemTypes []string
	IsPlayed         *bool
	GroupItems       bool
}

// GetLatestItems is UserViewManager.GetLatestItems.
func GetLatestItems(u *jf.User, req LatestItemsQuery, opts model.DtoOptions) ([]LatestGroup, error) {
	items, err := itemsForLatest(u, req, opts)
	if err != nil {
		return nil, err
	}
	limit := 20
	if req.Limit != nil {
		limit = *req.Limit
	}
	var list []LatestGroup
	for _, it := range items {
		var container *Item
		if !it.IsFolder && req.GroupItems {
			container = latestIndexContainer(it)
		}
		if container == nil {
			list = append(list, LatestGroup{Items: []*Item{it}})
		} else {
			found := false
			for i := range list {
				if list[i].Container != nil && list[i].Container.ID == container.ID {
					list[i].Items = append(list[i].Items, it)
					found = true
					break
				}
			}
			if !found {
				list = append(list, LatestGroup{Container: container, Items: []*Item{it}})
			}
		}
		if len(list) >= limit {
			break
		}
	}
	return list, nil
}

func itemsForLatest(u *jf.User, req LatestItemsQuery, opts model.DtoOptions) ([]*Item, error) {
	limit := 10
	if req.Limit != nil {
		limit = *req.Limit
	}
	var parents []*Item
	if req.ParentID != "" {
		p, err := GetItem(req.ParentID)
		if err != nil {
			return nil, err
		}
		if p != nil && p.IsFolder {
			parents = append(parents, p)
		}
	}
	isPlayed := req.IsPlayed
	for _, p := range parents {
		if p.Kind == model.KindCollectionFolder && p.CollectionType() == model.CollectionMusic {
			isPlayed = nil
		}
	}
	if len(parents) == 0 {
		kids, err := userRootChildren(u)
		if err != nil {
			return nil, err
		}
		for _, k := range kids {
			if !slices.Contains(normIDs(u.Configuration.LatestItemsExcludes), k.ID) {
				parents = append(parents, k)
			}
		}
	}
	if len(parents) == 0 {
		return nil, nil
	}
	include := req.IncludeItemTypes
	if len(include) == 0 {
		var views []*Item
		for _, p := range parents {
			if p.Kind == model.KindUserView {
				views = append(views, p)
			}
		}
		if len(views) > 0 {
			allMovies, allTv := true, true
			for _, v := range views {
				allMovies = allMovies && v.CollectionType() == model.CollectionMovies
				allTv = allTv && v.CollectionType() == model.CollectionTvShows
			}
			if allMovies {
				include = []string{model.KindMovie}
			} else if allTv {
				include = []string{model.KindEpisode}
			}
		}
	}
	var mediaTypes []string
	if len(include) == 0 {
		set := map[string]bool{}
		for _, p := range parents {
			if p.Kind != model.KindCollectionFolder && p.Kind != model.KindPlaylistsFolder {
				continue
			}
			switch p.CollectionType() {
			case model.CollectionBooks:
				set[model.MediaBook], set[model.MediaAudio] = true, true
			case model.CollectionMusic:
				set[model.MediaAudio] = true
			case model.CollectionPhotos, model.CollectionHomeVideos:
				set[model.MediaPhoto], set[model.MediaVideo] = true, true
			default:
				set[model.MediaVideo] = true
			}
		}
		for _, m := range []string{model.MediaVideo, model.MediaAudio, model.MediaPhoto, model.MediaBook} {
			if set[m] {
				mediaTypes = append(mediaTypes, m)
			}
		}
	}
	var exclude []string
	if len(include) == 0 && len(mediaTypes) == 0 {
		exclude = []string{model.KindPerson, model.KindStudio, model.KindYear, model.KindMusicGenre, model.KindGenre}
	}
	q := NewUserQuery(u)
	q.IncludeItemTypes = include
	q.OrderBy = []model.OrderBy{{SortBy: model.SortDateCreated, Order: model.Descending}, {SortBy: model.SortSortName, Order: model.Descending}, {SortBy: model.SortProductionYear, Order: model.Descending}}
	if len(include) == 0 {
		q.IsFolder = model.Ptr(false)
	}
	q.ExcludeItemTypes = exclude
	q.IsVirtualItem = model.Ptr(false)
	q.Limit = model.Ptr(limit * 5)
	q.IsPlayed = isPlayed
	q.DtoOptions = opts
	q.MediaTypes = mediaTypes
	q.EnableTotalRecordCount = false
	if req.GroupItems {
		ct := ""
		for _, p := range parents {
			if c := p.CollectionType(); c != "" {
				ct = c
				break
			}
		}
		if ct == model.CollectionTvShows || ct == model.CollectionMusic {
			q.Limit = model.Ptr(limit)
			if err := setTopParentIdsOrAncestors(q, parents); err != nil {
				return nil, err
			}
			return latestItemList(q, ct)
		}
	}
	if err := setTopParentIdsOrAncestors(q, parents); err != nil {
		return nil, err
	}
	items, _, err := repoQuery(q, nil)
	return items, err
}

// latestItemList is BaseItemRepository.GetLatestItemList: newest series /
// albums first, then every item added since the oldest of them.
func latestItemList(q *model.InternalItemsQuery, collectionType string) ([]*Item, error) {
	prepareFilterQuery(q)
	b := &sqlb{}
	b.add("b.Id <> ?", PlaceholderID)
	translateQuery(q, b)
	key := "b.Album"
	if collectionType == model.CollectionTvShows {
		key = "b.SeriesName"
	}
	limit := -1
	if q.Limit != nil {
		limit = *q.Limit
	}
	var rows []struct{ D *string }
	if err := jf.QueryRows(&rows, `SELECT MIN(MaxDate) AS D FROM (SELECT MAX(b.DateCreated) AS MaxDate FROM BaseItems b WHERE `+b.where()+` GROUP BY `+key+` ORDER BY MaxDate DESC LIMIT ?)`, append(b.args, limit)...); err != nil {
		return nil, err
	}
	if len(rows) == 0 || rows[0].D == nil {
		return nil, nil
	}
	q.Limit = nil
	extra := &sqlb{}
	extra.add("b.DateCreated >= ?", *rows[0].D)
	q.EnableTotalRecordCount = false
	items, _, err := repoQuery(q, extra)
	return items, err
}
