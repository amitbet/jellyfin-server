// Port of Jellyfin.Api/Controllers/UserLibraryController.cs and
// UserViewsController.cs.
package library

import (
	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	route("GET", "/Items/{itemId}", jf.Authenticated, getItem)
	route("GET", "/Users/{userId}/Items/{itemId}", jf.Authenticated, getItem)
	route("GET", "/Items/Root", jf.Authenticated, getRootFolder)
	route("GET", "/Users/{userId}/Items/Root", jf.Authenticated, getRootFolder)
	route("GET", "/Items/{itemId}/Intros", jf.Authenticated, getIntros)
	route("GET", "/Users/{userId}/Items/{itemId}/Intros", jf.Authenticated, getIntros)
	route("POST", "/UserFavoriteItems/{itemId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return markFavorite(c, true) })
	route("POST", "/Users/{userId}/FavoriteItems/{itemId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return markFavorite(c, true) })
	route("DELETE", "/UserFavoriteItems/{itemId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return markFavorite(c, false) })
	route("DELETE", "/Users/{userId}/FavoriteItems/{itemId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return markFavorite(c, false) })
	route("DELETE", "/UserItems/{itemId}/Rating", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return updateRating(c, true) })
	route("DELETE", "/Users/{userId}/Items/{itemId}/Rating", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return updateRating(c, true) })
	route("POST", "/UserItems/{itemId}/Rating", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return updateRating(c, false) })
	route("POST", "/Users/{userId}/Items/{itemId}/Rating", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return updateRating(c, false) })
	route("GET", "/Items/{itemId}/LocalTrailers", jf.Authenticated, getLocalTrailers)
	route("GET", "/Users/{userId}/Items/{itemId}/LocalTrailers", jf.Authenticated, getLocalTrailers)
	route("GET", "/Items/{itemId}/SpecialFeatures", jf.Authenticated, getSpecialFeatures)
	route("GET", "/Users/{userId}/Items/{itemId}/SpecialFeatures", jf.Authenticated, getSpecialFeatures)
	route("GET", "/Items/Latest", jf.Authenticated, getLatestMedia)
	route("GET", "/Users/{userId}/Items/Latest", jf.Authenticated, getLatestMedia)

	route("GET", "/UserViews", jf.Authenticated, getUserViews)
	route("GET", "/Users/{userId}/Views", jf.Authenticated, getUserViews)
	route("GET", "/UserViews/GroupingOptions", jf.Authenticated, getGroupingOptions)
	route("GET", "/Users/{userId}/GroupingOptions", jf.Authenticated, getGroupingOptions)
}

// userAndItem resolves the user and the {itemId} item (empty id = user
// root folder).
func userAndItem(c *jf.Ctx) (*jf.User, *Item, error) {
	u, err := requireUserFor(c)
	if err != nil {
		return nil, nil, err
	}
	raw := c.Param("itemId")
	id := NormalizeID(raw)
	if id == "" && raw != "" {
		return nil, nil, jf.BadRequest("The value '" + raw + "' is not valid.")
	}
	if IsEmptyID(id) {
		id = UserRootFolderID
	}
	it, err := itemForUser(id, u)
	return u, it, err
}

func allFieldsOptions(c *jf.Ctx) model.DtoOptions {
	opts := model.NewDtoOptions(true)
	addClientFields(c, &opts)
	return opts
}

func getItem(c *jf.Ctx) (*wasmserver.Response, error) {
	u, it, err := userAndItem(c)
	if err != nil {
		return nil, err
	}
	if it.Kind == model.KindPerson && (it.Overview == "" || !it.HasImage("Primary")) {
		RefreshItemHook(it.ID, RefreshOptions{MetadataRefreshMode: "FullRefresh", ImageRefreshMode: "FullRefresh"})
	}
	dto, err := ToDto(it, allFieldsOptions(c), u)
	if err != nil {
		return nil, err
	}
	return jf.JSON(dto)
}

func getRootFolder(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := requireUserFor(c)
	if err != nil {
		return nil, err
	}
	root, err := GetItem(UserRootFolderID)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, jf.NotFound("root folder missing")
	}
	dto, err := ToDto(root, allFieldsOptions(c), u)
	if err != nil {
		return nil, err
	}
	return jf.JSON(dto)
}

// getIntros: no intro providers are installed (LibraryManager.GetIntros
// returns nothing without IIntroProvider plugins).
func getIntros(c *jf.Ctx) (*wasmserver.Response, error) {
	if _, _, err := userAndItem(c); err != nil {
		return nil, err
	}
	return resultOf(nil, 0, nil)
}

func markFavorite(c *jf.Ctx, fav bool) (*wasmserver.Response, error) {
	u, it, err := userAndItem(c)
	if err != nil {
		return nil, err
	}
	d, err := GetUserData(u.ID, it)
	if err != nil {
		return nil, err
	}
	d.IsFavorite = fav
	if err := SaveUserData(u.ID, it, d, "UpdateUserRating"); err != nil {
		return nil, err
	}
	dto := userDataDto(it, d)
	return jf.JSON(dto)
}

func updateRating(c *jf.Ctx, del bool) (*wasmserver.Response, error) {
	u, it, err := userAndItem(c)
	if err != nil {
		return nil, err
	}
	d, err := GetUserData(u.ID, it)
	if err != nil {
		return nil, err
	}
	if del {
		d.Likes = nil
	} else {
		d.Likes = c.QueryBool("likes")
	}
	if err := SaveUserData(u.ID, it, d, "UpdateUserRating"); err != nil {
		return nil, err
	}
	dto := userDataDto(it, d)
	return jf.JSON(dto)
}

func dtoList(items []*Item, opts model.DtoOptions, u *jf.User, owner *Item) (*wasmserver.Response, error) {
	out := []model.BaseItemDto{}
	for _, it := range items {
		if u != nil && !IsVisible(it, u) {
			continue
		}
		dto, err := ToDtoOwned(it, opts, u, owner)
		if err != nil {
			return nil, err
		}
		out = append(out, *dto)
	}
	return jf.JSON(out)
}

func getLocalTrailers(c *jf.Ctx) (*wasmserver.Response, error) {
	u, it, err := userAndItem(c)
	if err != nil {
		return nil, err
	}
	trailers, err := localTrailers(it)
	if err != nil {
		return nil, err
	}
	return dtoList(trailers, allFieldsOptions(c), u, it)
}

// localTrailers is IHasTrailers.LocalTrailers (or extras of type Trailer).
func localTrailers(it *Item) ([]*Item, error) {
	ids := append([]string(nil), it.Data.LocalTrailerIds...)
	extras, err := GetItems(it.ExtraIDs)
	if err != nil {
		return nil, err
	}
	for _, e := range extras {
		if e.ExtraType == "Trailer" && !containsID(ids, e.ID) {
			ids = append(ids, e.ID)
		}
	}
	return GetItems(ids)
}

func getSpecialFeatures(c *jf.Ctx) (*wasmserver.Response, error) {
	u, it, err := userAndItem(c)
	if err != nil {
		return nil, err
	}
	extras, err := GetItems(it.ExtraIDs)
	if err != nil {
		return nil, err
	}
	var out []*Item
	for _, e := range extras {
		if e.ExtraType != "" && isDisplayExtraType(e.ExtraType) {
			out = append(out, e)
		}
	}
	return dtoList(out, allFieldsOptions(c), u, it)
}

func getLatestMedia(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := requireUserFor(c)
	if err != nil {
		return nil, err
	}
	isPlayed := c.QueryBool("isPlayed")
	if isPlayed == nil && u.Configuration.HidePlayedInLatest {
		isPlayed = model.Ptr(false)
	}
	opts := dtoOptions(c)
	limit := 20
	if n := qInt(c, "limit"); n != nil {
		limit = *n
	}
	groups, err := GetLatestItems(u, LatestItemsQuery{
		GroupItems: qBoolDefault(c, "groupItems", true), IncludeItemTypes: kindList(c, "includeItemTypes"),
		IsPlayed: isPlayed, Limit: &limit, ParentID: NormalizeID(c.Query("parentId")),
	}, opts)
	if err != nil {
		return nil, err
	}
	out := []model.BaseItemDto{}
	for _, g := range groups {
		it := g.Items[0]
		count := 0
		if g.Container != nil && (len(g.Items) > 1 || g.Container.Kind == model.KindMusicAlbum) {
			it = g.Container
			count = len(g.Items)
		}
		dto, err := ToDto(it, opts, u)
		if err != nil {
			return nil, err
		}
		dto.ChildCount = &count
		out = append(out, *dto)
	}
	return jf.JSON(out)
}

func getUserViews(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := requireUserFor(c)
	if err != nil {
		return nil, err
	}
	q := UserViewQuery{IncludeHidden: qBoolDefault(c, "includeHidden", false), IncludeExternalContent: true}
	if b := c.QueryBool("includeExternalContent"); b != nil {
		q.IncludeExternalContent = *b
	}
	for _, v := range c.QueryAll("presetViews") {
		q.PresetViews = append(q.PresetViews, v)
	}
	views, err := GetUserViews(u, q)
	if err != nil {
		return nil, err
	}
	opts := model.NewDtoOptions(true)
	addClientFields(c, &opts)
	out := make([]model.BaseItemDto, 0, len(views))
	for _, v := range views {
		dto, err := ToDto(v, opts, u)
		if err != nil {
			return nil, err
		}
		out = append(out, *dto)
	}
	return resultOf(out, len(out), nil)
}

// SpecialViewOptionDto is Jellyfin.Api.Models.UserViewDtos.SpecialViewOptionDto.
type SpecialViewOptionDto struct {
	Name string `json:"Name,omitempty"`
	Id   string `json:"Id,omitempty"`
}

func getGroupingOptions(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := requireUserFor(c)
	if err != nil {
		return nil, err
	}
	cfs, err := userCollectionFolders(u)
	if err != nil {
		return nil, err
	}
	out := []SpecialViewOptionDto{}
	for _, cf := range cfs {
		if isEligibleForGrouping(cf.CollectionType()) {
			out = append(out, SpecialViewOptionDto{Name: cf.Name, Id: cf.ID})
		}
	}
	sortStable(out, func(a, b SpecialViewOptionDto) bool { return a.Name < b.Name })
	return jf.JSON(out)
}
