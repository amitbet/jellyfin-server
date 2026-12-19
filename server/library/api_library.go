// Port of Jellyfin.Api/Controllers/LibraryController.cs and
// LibraryStructureController.cs.
package library

import (
	"encoding/json"
	"path"
	"slices"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// MetadataPlugins describes the metadata plugins of an item type for
// /Libraries/AvailableOptions. The scan package may replace it.
var MetadataPlugins = func(itemType string) (fetchers, imageFetchers []string, imageTypes []string) {
	switch itemType {
	case "Movie", "Episode", "Trailer":
		// Videos: EmbeddedImageProvider and VideoImageProvider support them.
		return []string{"TheMovieDb"}, []string{"TheMovieDb", "Embedded Image Extractor", "Screen Grabber"}, []string{"Primary", "Backdrop", "Logo", "Thumb"}
	case "Series", "Season", "BoxSet", "Person":
		return []string{"TheMovieDb"}, []string{"TheMovieDb"}, []string{"Primary", "Backdrop", "Logo", "Thumb"}
	case "MusicArtist", "MusicAlbum", "Audio", "MusicVideo":
		return []string{"MusicBrainz"}, []string{"Embedded Image Extractor"}, []string{"Primary", "Backdrop"}
	}
	return nil, []string{"Embedded Image Extractor", "Screen Grabber"}, []string{"Primary"}
}

func init() {
	route("GET", "/Items/{itemId}/Collections", jf.Authenticated, getItemCollections)
	route("GET", "/Items/{itemId}/File", jf.Authenticated, getFile)
	route("GET", "/Items/{itemId}/CriticReviews", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return resultOf(nil, 0, nil) })
	route("GET", "/Items/{itemId}/ThemeSongs", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return themeMedia(c, "ThemeSong") })
	route("GET", "/Items/{itemId}/ThemeVideos", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return themeMedia(c, "ThemeVideo") })
	route("GET", "/Items/{itemId}/ThemeMedia", jf.Authenticated, getThemeMedia)
	route("POST", "/Library/Refresh", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		ScanLibraryHook("", false)
		return noContent()
	})
	route("DELETE", "/Items/{itemId}", jf.Authenticated, deleteItem)
	route("DELETE", "/Items", jf.Authenticated, deleteItems)
	route("GET", "/Items/Counts", jf.Authenticated, getItemCounts)
	route("GET", "/Items/{itemId}/Ancestors", jf.Authenticated, getAncestors)
	route("GET", "/Library/PhysicalPaths", jf.Elevated, getPhysicalPaths)
	route("GET", "/Library/MediaFolders", jf.Elevated, getMediaFolders)
	for _, p := range []string{"/Library/Series/Added", "/Library/Series/Updated", "/Library/Movies/Added", "/Library/Movies/Updated", "/Library/Media/Updated"} {
		route("POST", p, jf.Authenticated, postUpdated)
	}
	route("GET", "/Items/{itemId}/Download", jf.Download, getDownload)
	for _, p := range []string{"/Artists/{itemId}/Similar", "/Items/{itemId}/Similar", "/Albums/{itemId}/Similar", "/Shows/{itemId}/Similar", "/Movies/{itemId}/Similar", "/Trailers/{itemId}/Similar"} {
		route("GET", p, jf.Authenticated, getSimilarItems)
	}
	route("GET", "/Libraries/AvailableOptions", jf.FirstTimeSetupOrDefault, getLibraryOptionsInfo)

	// LibraryStructureController
	route("GET", "/Library/VirtualFolders", jf.FirstTimeSetupOrElevated, getVirtualFolders)
	route("POST", "/Library/VirtualFolders", jf.FirstTimeSetupOrElevated, addVirtualFolder)
	route("DELETE", "/Library/VirtualFolders", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		if err := RemoveVirtualFolder(c.Query("name"), qBoolDefault(c, "refreshLibrary", false)); err != nil {
			return nil, err
		}
		return noContent()
	})
	route("POST", "/Library/VirtualFolders/Name", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		name, newName := c.Query("name"), c.Query("newName")
		if strings.TrimSpace(name) == "" || strings.TrimSpace(newName) == "" {
			return nil, jf.BadRequest("name and newName are required")
		}
		if err := RenameVirtualFolder(name, newName, qBoolDefault(c, "refreshLibrary", false)); err != nil {
			if err == ErrLibraryExists {
				return nil, &jf.HTTPError{Status: 409, Message: "The media library already exists."}
			}
			return nil, err
		}
		return noContent()
	})
	route("POST", "/Library/VirtualFolders/Paths", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var dto model.MediaPathDto
		if err := c.Bind(&dto); err != nil {
			return nil, err
		}
		info := model.MediaPathInfo{Path: dto.Path}
		if dto.PathInfo != nil {
			info = *dto.PathInfo
		}
		if info.Path == "" {
			return nil, jf.BadRequest("PathInfo and Path can't both be null.")
		}
		if err := AddMediaPath(dto.Name, info, qBoolDefault(c, "refreshLibrary", false)); err != nil {
			return nil, err
		}
		return noContent()
	})
	route("POST", "/Library/VirtualFolders/Paths/Update", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var dto model.UpdateMediaPathRequestDto
		if err := c.Bind(&dto); err != nil {
			return nil, err
		}
		if strings.TrimSpace(dto.Name) == "" {
			return nil, jf.BadRequest("Name must not be null or empty")
		}
		if err := UpdateMediaPath(dto.Name, dto.PathInfo); err != nil {
			return nil, err
		}
		return noContent()
	})
	route("DELETE", "/Library/VirtualFolders/Paths", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		name, p := c.Query("name"), c.Query("path")
		if strings.TrimSpace(name) == "" || strings.TrimSpace(p) == "" {
			return nil, jf.BadRequest("name and path are required")
		}
		if err := RemoveMediaPath(name, p, qBoolDefault(c, "refreshLibrary", false)); err != nil {
			return nil, err
		}
		return noContent()
	})
	route("POST", "/Library/VirtualFolders/LibraryOptions", jf.FirstTimeSetupOrElevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var raw struct {
			Id             string          `json:"Id"`
			LibraryOptions json.RawMessage `json:"LibraryOptions"`
		}
		if err := c.Bind(&raw); err != nil {
			return nil, err
		}
		dto := model.UpdateLibraryOptionsDto{Id: raw.Id, LibraryOptions: model.NewLibraryOptions()}
		if len(raw.LibraryOptions) > 0 && string(raw.LibraryOptions) != "null" {
			if err := jf.UnmarshalBody(raw.LibraryOptions, dto.LibraryOptions); err != nil {
				return nil, jf.BadRequest(err.Error())
			}
		}
		vf, err := GetVirtualFolder(NormalizeID(dto.Id))
		if err != nil {
			return nil, err
		}
		if vf == nil {
			return nil, jf.NotFound("Library not found")
		}
		if dto.LibraryOptions != nil {
			for _, p := range dto.LibraryOptions.PathInfos {
				if p.Path != "" && !slices.Contains(vf.Locations, p.Path) {
					if err := AddMediaPath(vf.Name, p, false); err != nil {
						return nil, err
					}
				}
			}
		}
		if err := UpdateLibraryOptions(vf.ID, dto.LibraryOptions); err != nil {
			return nil, err
		}
		return noContent()
	})
}

// VirtualFolderInfos is LibraryManager.GetVirtualFolders(true).
func VirtualFolderInfos() ([]model.VirtualFolderInfo, error) {
	vfs, err := VirtualFolders()
	if err != nil {
		return nil, err
	}
	out := []model.VirtualFolderInfo{}
	for _, vf := range vfs {
		info := model.VirtualFolderInfo{Name: vf.Name, Locations: append([]string{}, vf.Locations...), ItemId: vf.ID, LibraryOptions: vf.LibraryOptions, RefreshStatus: "Idle"}
		slices.Sort(info.Locations)
		if vf.CollectionType != "" {
			info.CollectionType = model.Ptr(vf.CollectionType)
		}
		if vf.RefreshStatus != "" {
			info.RefreshStatus = vf.RefreshStatus
			info.RefreshProgress = vf.RefreshProgress
		}
		if cf, _ := GetItem(vf.ID); cf != nil && cf.HasImage("Primary") {
			info.PrimaryImageItemId = vf.ID
		}
		out = append(out, info)
	}
	return out, nil
}

func getVirtualFolders(c *jf.Ctx) (*wasmserver.Response, error) {
	infos, err := VirtualFolderInfos()
	if err != nil {
		return nil, err
	}
	return jf.JSON(infos)
}

func addVirtualFolder(c *jf.Ctx) (*wasmserver.Response, error) {
	// LibraryOptions keep their constructor defaults for missing members.
	opts := model.NewLibraryOptions()
	if data, _ := c.Req.Bytes(); len(data) > 0 {
		var body struct {
			LibraryOptions json.RawMessage `json:"LibraryOptions"`
		}
		if err := c.Bind(&body); err != nil {
			return nil, err
		}
		if len(body.LibraryOptions) > 0 && string(body.LibraryOptions) != "null" {
			if err := jf.UnmarshalBody(body.LibraryOptions, opts); err != nil {
				return nil, jf.BadRequest(err.Error())
			}
		}
	}
	if paths := c.QueryAll("paths"); len(paths) > 0 {
		opts.PathInfos = nil
		for _, p := range paths {
			opts.PathInfos = append(opts.PathInfos, model.MediaPathInfo{Path: p})
		}
	}
	ct := ""
	if v := c.Query("collectionType"); v != "" {
		ct = strings.ToLower(v)
		if ct == "mixed" {
			ct = ""
		}
	}
	if err := AddVirtualFolder(c.Query("name"), ct, opts, qBoolDefault(c, "refreshLibrary", false)); err != nil {
		if err == ErrLibraryExists {
			return nil, jf.BadRequest(err.Error())
		}
		return nil, err
	}
	return noContent()
}

func optionalUserAndItem(c *jf.Ctx) (*jf.User, *Item, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, nil, err
	}
	raw := c.Param("itemId")
	id := NormalizeID(raw)
	if id == "" && raw != "" {
		return nil, nil, jf.BadRequest("The value '" + raw + "' is not valid.")
	}
	if IsEmptyID(id) {
		if u == nil {
			id = AggregateFolderID
		} else {
			id = UserRootFolderID
		}
	}
	it, err := itemForUser(id, u)
	return u, it, err
}

func getFile(c *jf.Ctx) (*wasmserver.Response, error) {
	_, it, err := optionalUserAndItem(c)
	if err != nil {
		return nil, err
	}
	if it.Path == "" || it.IsFolder {
		return nil, jf.NotFound("Item has no file")
	}
	return &wasmserver.Response{File: &wasmserver.FileBody{Path: it.Path}}, nil
}

func getDownload(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := jf.CurrentUser(c)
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
	if !CanDownload(it, u) {
		return nil, jf.BadRequest("Item does not support downloading")
	}
	if u != nil {
		_ = jf.LogActivity(jf.ActivityEntry{Name: u.Name + " is downloading " + it.Name, Type: "UserDownloadingContent", UserID: u.ID, ItemID: it.ID})
	}
	name := strings.ReplaceAll(path.Base(strings.ReplaceAll(it.Path, "\\", "/")), "\"", "")
	return &wasmserver.Response{File: &wasmserver.FileBody{Path: it.Path, Download: name}}, nil
}

// themeItems is BaseItem.GetThemeSongs/GetThemeVideos (extras of the type).
func themeItems(it *Item, extraType string, order []model.OrderBy, u *jf.User) ([]*Item, error) {
	if len(it.ExtraIDs) == 0 {
		return nil, nil
	}
	q := NewUserQuery(u)
	q.ItemIds = it.ExtraIDs
	q.OrderBy = order
	q.GroupByPresentationUniqueKey = false
	q.EnableTotalRecordCount = false
	items, _, err := repoQuery(q, nil)
	if err != nil {
		return nil, err
	}
	var out []*Item
	for _, e := range items {
		if e.ExtraType == extraType {
			out = append(out, e)
		}
	}
	return out, nil
}

func themeResult(c *jf.Ctx, it *Item, extraType string, u *jf.User, inherit bool) (model.ThemeMediaResult, error) {
	order := orderBy(c)
	var items []*Item
	var err error
	for guard := 0; guard < 32; guard++ {
		if items, err = themeItems(it, extraType, order, u); err != nil {
			return model.ThemeMediaResult{}, err
		}
		if len(items) > 0 || !inherit || it.ParentID == "" {
			break
		}
		p, err := GetItem(it.ParentID)
		if err != nil {
			return model.ThemeMediaResult{}, err
		}
		if p == nil {
			break
		}
		it = p
	}
	opts := allFieldsOptions(c)
	res := model.ThemeMediaResult{Items: []model.BaseItemDto{}, OwnerId: it.ID}
	for _, t := range items {
		dto, err := ToDtoOwned(t, opts, u, it)
		if err != nil {
			return res, err
		}
		res.Items = append(res.Items, *dto)
	}
	res.TotalRecordCount = len(res.Items)
	return res, nil
}

func themeMedia(c *jf.Ctx, extraType string) (*wasmserver.Response, error) {
	u, it, err := optionalUserAndItem(c)
	if err != nil {
		return nil, err
	}
	res, err := themeResult(c, it, extraType, u, qBoolDefault(c, "inheritFromParent", false))
	if err != nil {
		return nil, err
	}
	return jf.JSON(res)
}

func getThemeMedia(c *jf.Ctx) (*wasmserver.Response, error) {
	u, it, err := optionalUserAndItem(c)
	if err != nil {
		return nil, err
	}
	inherit := qBoolDefault(c, "inheritFromParent", false)
	songs, err := themeResult(c, it, "ThemeSong", u, inherit)
	if err != nil {
		return nil, err
	}
	videos, err := themeResult(c, it, "ThemeVideo", u, inherit)
	if err != nil {
		return nil, err
	}
	return jf.JSON(model.AllThemeMediaResult{ThemeSongsResult: songs, ThemeVideosResult: videos,
		SoundtrackSongsResult: model.ThemeMediaResult{Items: []model.BaseItemDto{}, OwnerId: "00000000000000000000000000000000"}})
}

// deleteItem is LibraryController.DeleteItem: only playlists and
// collections can be deleted (media folders are read-only to the hosted
// server).
func deleteItem(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := jf.CurrentUser(c)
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
	if !CanDelete(it, u) {
		return nil, jf.Unauthorized("Unauthorized access")
	}
	if err := DeleteItem(it.ID); err != nil {
		return nil, err
	}
	NotifyLibraryChanged(nil, nil, []string{it.ID})
	return noContent()
}

func deleteItems(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := jf.CurrentUser(c)
	if err != nil {
		return nil, err
	}
	ids := idList(c, "ids")
	if len(ids) == 0 {
		return noContent()
	}
	for _, id := range ids {
		it, err := itemForUser(id, u)
		if err != nil {
			return nil, err
		}
		if !CanDelete(it, u) {
			return nil, jf.Unauthorized("Unauthorized access")
		}
	}
	if err := DeleteItem(ids...); err != nil {
		return nil, err
	}
	NotifyLibraryChanged(nil, nil, ids)
	return noContent()
}

func getItemCounts(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	q := NewUserQuery(u)
	q.IncludeItemTypes = []string{model.KindMusicAlbum, model.KindEpisode, model.KindMovie, model.KindSeries, model.KindAudio, model.KindMusicVideo, model.KindBoxSet, model.KindBook}
	q.Recursive = true
	q.IsVirtualItem = model.Ptr(false)
	q.IsFavorite = c.QueryBool("isFavorite")
	res, err := GetItemCounts(q)
	if err != nil {
		return nil, err
	}
	return jf.JSON(res)
}

// GetItemCollections returns manual box set memberships visible to this user.
func getItemCollections(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, jf.Unauthorized("User context missing")
	}
	id, err := routeID(c, "itemId")
	if err != nil {
		return nil, err
	}
	if _, err = itemForUser(id, u); err != nil {
		return nil, err
	}
	sets, err := loadItems(`WHERE Type = ? AND Id IN (
 SELECT ParentId FROM LinkedChildren WHERE ItemId=? AND LinkType='Manual')
 ORDER BY SortName COLLATE NOCASE, Name COLLATE NOCASE, Id`, TypeName(model.KindBoxSet), id)
	if err != nil {
		return nil, err
	}
	vis := NewVisibility(u)
	sets = slices.DeleteFunc(sets, func(it *Item) bool { return !vis.Visible(it) })
	q := &model.InternalItemsQuery{StartIndex: qInt(c, "startIndex"), Limit: qInt(c, "limit")}
	return dtoResult(pageSlice(sets, q), len(sets), q.StartIndex, dtoOptions(c), u)
}

func getAncestors(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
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
	opts := allFieldsOptions(c)
	out := []model.BaseItemDto{}
	parent, _ := GetItem(it.ParentID)
	for guard := 0; parent != nil && guard < 64; guard++ {
		if u != nil {
			// TranslateParentItem: a physical folder maps to its library
			if parent.ParentID == AggregateFolderID {
				cfs, err := userCollectionFolders(u)
				if err != nil {
					return nil, err
				}
				var cf *Item
				for _, f := range cfs {
					if slices.Contains(f.Data.PhysicalLocations, parent.Path) {
						cf = f
						break
					}
				}
				if cf == nil {
					break
				}
				parent = cf
			} else if parent.ID == AggregateFolderID {
				break
			}
		}
		dto, err := ToDto(parent, opts, u)
		if err != nil {
			return nil, err
		}
		out = append(out, *dto)
		parent, _ = GetItem(parent.ParentID)
	}
	return jf.JSON(out)
}

func getPhysicalPaths(c *jf.Ctx) (*wasmserver.Response, error) {
	vfs, err := VirtualFolders()
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, vf := range vfs {
		out = append(out, vf.Locations...)
	}
	return jf.JSON(out)
}

func getMediaFolders(c *jf.Ctx) (*wasmserver.Response, error) {
	cfs, err := loadItems(`WHERE Type = ? AND ParentId = ? ORDER BY SortName`, TypeName(model.KindCollectionFolder), UserRootFolderID)
	if err != nil {
		return nil, err
	}
	var items []*Item
	for _, cf := range cfs {
		if vf, _ := GetVirtualFolder(cf.ID); vf != nil && vf.LibraryOptions != nil && !vf.LibraryOptions.Enabled {
			continue
		}
		items = append(items, cf)
	}
	if h := c.QueryBool("isHidden"); h != nil && *h {
		items = nil // collection folders are never hidden
	}
	dtos, err := ToDtos(items, allFieldsOptions(c), nil)
	if err != nil {
		return nil, err
	}
	return resultOf(dtos, len(dtos), nil)
}

// postUpdated is LibraryController.PostUpdatedMedia & co: queue a scan.
func postUpdated(c *jf.Ctx) (*wasmserver.Response, error) {
	ScanLibraryHook("", false)
	return noContent()
}

func getSimilarItems(c *jf.Ctx) (*wasmserver.Response, error) {
	u, it, err := optionalUserAndItem(c)
	if err != nil {
		return nil, err
	}
	if it.Kind == model.KindEpisode || (IsItemByName(it.Kind) && it.Kind != model.KindMusicArtist) {
		return resultOf(nil, 0, nil)
	}
	opts := dtoOptions(c)
	if it.Kind == model.KindMusicArtist {
		items, used, err := similarArtists(it, u, c.QueryInt("limit", 0))
		if err != nil {
			return nil, err
		}
		if used {
			return dtoResult(items, len(items), nil, opts, u)
		}
	}
	isMovie := it.Kind == model.KindMovie || it.IsMovie || it.Kind == model.KindTrailer
	isSeries := it.Kind == model.KindSeries || it.IsSeries
	var include []string
	switch {
	case isMovie:
		include = []string{model.KindMovie}
		if cfg := serverConfig(); cfg != nil && cfg.EnableExternalContentInSuggestions {
			include = append(include, model.KindTrailer, model.KindLiveTvProgram)
		}
	case isSeries:
		include = []string{model.KindSeries}
	default:
		include = []string{ClientTypeName(it)}
	}
	q := NewUserQuery(u)
	q.Genres = it.Genres
	q.Tags = it.Tags
	q.Limit = qInt(c, "limit")
	q.IncludeItemTypes = include
	q.DtoOptions = opts
	q.EnableTotalRecordCount = !isMovie
	q.EnableGroupByMetadataKey = isMovie
	q.ExcludeItemIds = []string{it.ID}
	q.OrderBy = []model.OrderBy{{SortBy: model.SortRandom, Order: model.Ascending}}
	if ex := idList(c, "excludeArtistIds"); len(ex) > 0 {
		q.ExcludeArtistIds = ex
	}
	q.EnableTotalRecordCount = false
	items, _, err := QueryItems(q)
	if err != nil {
		return nil, err
	}
	if u != nil {
		items = slices.DeleteFunc(items, func(x *Item) bool { return !IsVisible(x, u) })
	}
	return dtoResult(items, len(items), nil, opts, u)
}

func getLibraryOptionsInfo(c *jf.Ctx) (*wasmserver.Response, error) {
	isNew := qBoolDefault(c, "isNewLibrary", false)
	var types []string
	switch strings.ToLower(c.Query("libraryContentType")) {
	case "boxsets":
		types = []string{"BoxSet"}
	case "playlists":
		types = []string{"Playlist"}
	case "movies":
		types = []string{"Movie"}
	case "tvshows":
		types = []string{"Series", "Season", "Episode"}
	case "books":
		types = []string{"Book"}
	case "music":
		types = []string{"MusicArtist", "MusicAlbum", "Audio", "MusicVideo"}
	case "homevideos", "photos":
		types = []string{"Video", "Photo"}
	case "musicvideos":
		types = []string{"MusicVideo"}
	default:
		types = []string{"Series", "Season", "Episode", "Movie"}
	}
	res := model.LibraryOptionsResultDto{
		MetadataSavers:        []model.LibraryOptionInfoDto{{Name: "Nfo", DefaultEnabled: !isNew}},
		MetadataReaders:       []model.LibraryOptionInfoDto{{Name: "Nfo", DefaultEnabled: true}},
		SubtitleFetchers:      []model.LibraryOptionInfoDto{},
		LyricFetchers:         []model.LibraryOptionInfoDto{},
		MediaSegmentProviders: []model.LibraryOptionInfoDto{},
		TypeOptions:           []model.LibraryTypeOptionsDto{},
	}
	for _, t := range types {
		fetchers, imageFetchers, imageTypes := MetadataPlugins(t)
		opt := model.LibraryTypeOptionsDto{Type: t, SimilarItemProviders: similarityOptions(t), MetadataFetchers: []model.LibraryOptionInfoDto{}, ImageFetchers: []model.LibraryOptionInfoDto{},
			SupportedImageTypes: append([]string{}, imageTypes...), DefaultImageOptions: defaultImageOptions(t)}
		for _, f := range fetchers {
			def := true
			if isNew {
				def = f == "TheTVDB" || f == "TheAudioDB" || f == "MusicBrainz" || (f == "TheMovieDb" && t != "Season" && t != "Episode" && t != "MusicVideo")
			}
			opt.MetadataFetchers = append(opt.MetadataFetchers, model.LibraryOptionInfoDto{Name: f, DefaultEnabled: def})
		}
		for _, f := range imageFetchers {
			def := true
			if isNew {
				def = f == "TheTVDB" || f == "Screen Grabber" || f == "TheAudioDB" || f == "Image Extractor" || f == "Embedded Image Extractor" ||
					(f == "TheMovieDb" && t != "Series" && t != "Season" && t != "Episode" && t != "MusicVideo")
			}
			opt.ImageFetchers = append(opt.ImageFetchers, model.LibraryOptionInfoDto{Name: f, DefaultEnabled: def})
		}
		res.TypeOptions = append(res.TypeOptions, opt)
	}
	return jf.JSON(res)
}

// defaultImageOptions is TypeOptions.DefaultImageOptions.
func defaultImageOptions(t string) []model.ImageOption {
	switch t {
	case "Movie":
		return []model.ImageOption{{Type: "Backdrop", Limit: 1, MinWidth: 1280}, {Type: "Art", Limit: 0}, {Type: "Disc", Limit: 0}, {Type: "Primary", Limit: 1}, {Type: "Banner", Limit: 0}, {Type: "Thumb", Limit: 0}, {Type: "Logo", Limit: 0}}
	case "MusicVideo":
		return []model.ImageOption{{Type: "Backdrop", Limit: 1, MinWidth: 1280}, {Type: "Art", Limit: 0}, {Type: "Disc", Limit: 0}, {Type: "Primary", Limit: 1}, {Type: "Banner", Limit: 0}, {Type: "Thumb", Limit: 0}, {Type: "Logo", Limit: 0}}
	case "Series":
		return []model.ImageOption{{Type: "Backdrop", Limit: 1, MinWidth: 1280}, {Type: "Art", Limit: 0}, {Type: "Primary", Limit: 1}, {Type: "Banner", Limit: 0}, {Type: "Thumb", Limit: 0}, {Type: "Logo", Limit: 0}}
	case "MusicAlbum":
		return []model.ImageOption{{Type: "Backdrop", Limit: 0, MinWidth: 1280}, {Type: "Disc", Limit: 0}}
	case "MusicArtist":
		return []model.ImageOption{{Type: "Backdrop", Limit: 1, MinWidth: 1280}, {Type: "Art", Limit: 0}, {Type: "Banner", Limit: 0}, {Type: "Thumb", Limit: 0}, {Type: "Logo", Limit: 0}}
	case "BoxSet":
		return []model.ImageOption{{Type: "Backdrop", Limit: 1, MinWidth: 1280}, {Type: "Primary", Limit: 1}, {Type: "Thumb", Limit: 1}, {Type: "Logo", Limit: 1}, {Type: "Art", Limit: 0}, {Type: "Disc", Limit: 0}, {Type: "Banner", Limit: 0}}
	case "Season":
		return []model.ImageOption{{Type: "Backdrop", Limit: 0, MinWidth: 1280}, {Type: "Primary", Limit: 1}, {Type: "Banner", Limit: 0}, {Type: "Thumb", Limit: 0}}
	case "Episode":
		return []model.ImageOption{{Type: "Backdrop", Limit: 0, MinWidth: 1280}, {Type: "Primary", Limit: 1}}
	}
	return []model.ImageOption{}
}
