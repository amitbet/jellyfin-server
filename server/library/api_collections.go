// Port of Jellyfin.Api/Controllers/CollectionController.cs,
// PlaylistsController.cs, Emby.Server.Implementations/Collections/
// CollectionManager.cs and Playlists/PlaylistManager.cs. Collections live
// in the "Collections" library (CollectionType boxsets, path
// CollectionsPath); playlists under the PlaylistsFolder. Membership is the
// LinkedChildren table (see links.go).
package library

import (
	"slices"
	"strconv"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	route("POST", "/Collections", jf.CollectionManagement, createCollection)
	route("POST", "/Collections/{collectionId}/Items", jf.CollectionManagement, func(c *jf.Ctx) (*wasmserver.Response, error) { return collectionItems(c, true) })
	route("DELETE", "/Collections/{collectionId}/Items", jf.CollectionManagement, func(c *jf.Ctx) (*wasmserver.Response, error) { return collectionItems(c, false) })

	route("POST", "/Playlists", jf.Authenticated, createPlaylist)
	route("POST", "/Playlists/{playlistId}", jf.Authenticated, updatePlaylist)
	route("GET", "/Playlists/{playlistId}", jf.Authenticated, getPlaylist)
	route("GET", "/Playlists/{playlistId}/Users", jf.Authenticated, getPlaylistUsers)
	route("GET", "/Playlists/{playlistId}/Users/{userId}", jf.Authenticated, getPlaylistUser)
	route("POST", "/Playlists/{playlistId}/Users/{userId}", jf.Authenticated, updatePlaylistUser)
	route("DELETE", "/Playlists/{playlistId}/Users/{userId}", jf.Authenticated, removePlaylistUser)
	route("POST", "/Playlists/{playlistId}/Items", jf.Authenticated, addPlaylistItems)
	route("POST", "/Playlists/{playlistId}/Items/{itemId}/Move/{newIndex}", jf.Authenticated, movePlaylistItem)
	route("DELETE", "/Playlists/{playlistId}/Items", jf.Authenticated, removePlaylistItems)
	route("GET", "/Playlists/{playlistId}/Items", jf.Authenticated, getPlaylistItems)
}

func requireCollectionManagement(c *jf.Ctx) (*jf.User, error) {
	u, err := jf.CurrentUser(c)
	if err != nil {
		return nil, err
	}
	if u != nil && !u.Policy.IsAdministrator && !u.Policy.EnableCollectionManagement {
		return nil, jf.Forbidden("Forbidden")
	}
	if u == nil && (c.Auth == nil || !c.Auth.IsAdmin) {
		return nil, jf.Forbidden("Forbidden")
	}
	return u, nil
}

// collectionsFolder is CollectionManager.GetCollectionsFolder(true).
func collectionsFolder() (string, error) {
	vfs, err := VirtualFolders()
	if err != nil {
		return "", err
	}
	for _, vf := range vfs {
		if slices.Contains(vf.Locations, CollectionsPath) {
			return PhysicalFolderID(CollectionsPath), nil
		}
	}
	opts := model.NewLibraryOptions()
	opts.PathInfos = []model.MediaPathInfo{{Path: CollectionsPath}}
	opts.SaveLocalMetadata = true
	if err := AddVirtualFolder("Collections", model.CollectionBoxSets, opts, false); err != nil && err != ErrLibraryExists {
		return "", err
	}
	return PhysicalFolderID(CollectionsPath), nil
}

// CreateCollection is CollectionManager.CreateCollectionAsync.
func CreateCollection(name string, ids []string, locked bool) (*Item, error) {
	parent, err := collectionsFolder()
	if err != nil {
		return nil, err
	}
	p := CollectionsPath + "/" + validFileName(name) + " [boxset]"
	bs := &Item{ID: NewItemID(p, model.KindBoxSet), Kind: model.KindBoxSet, Name: name, Path: p, ParentID: parent, IsFolder: true, IsLocked: locked}
	if err := SaveItem(bs); err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		if err := AddToCollection(bs.ID, ids); err != nil {
			return nil, err
		}
	} else {
		RefreshItemHook(bs.ID, RefreshOptions{MetadataRefreshMode: "Default", ImageRefreshMode: "Default"})
	}
	return GetItem(bs.ID)
}

// AddToCollection is CollectionManager.AddToCollectionAsync.
func AddToCollection(collectionID string, ids []string) error {
	bs, err := GetItem(collectionID)
	if err != nil {
		return err
	}
	if bs == nil || bs.Kind != model.KindBoxSet {
		return jf.BadRequest("No collection exists with the supplied collectionId " + collectionID)
	}
	var entries []LinkedChild
	for _, id := range normIDs(ids) {
		it, err := GetItem(id)
		if err != nil {
			return err
		}
		if it == nil {
			return jf.BadRequest("No item exists with the supplied Id " + id)
		}
		entries = append(entries, LinkedChild{ItemId: id})
	}
	if err := editLinks(bs.ID, func() error { return insertLinks(bs.ID, entries, nil) }); err != nil {
		return err
	}
	RefreshItemHook(bs.ID, RefreshOptions{MetadataRefreshMode: "FullRefresh", ImageRefreshMode: "Default"})
	return nil
}

// RemoveFromCollection is CollectionManager.RemoveFromCollectionAsync.
func RemoveFromCollection(collectionID string, ids []string) error {
	bs, err := GetItem(collectionID)
	if err != nil {
		return err
	}
	if bs == nil || bs.Kind != model.KindBoxSet {
		return jf.BadRequest("No collection exists with the supplied Id")
	}
	return removeLinks(bs.ID, normIDs(ids))
}

func createCollection(c *jf.Ctx) (*wasmserver.Response, error) {
	if _, err := requireCollectionManagement(c); err != nil {
		return nil, err
	}
	bs, err := CreateCollection(c.Query("name"), c.QueryAll("ids"), qBoolDefault(c, "isLocked", false))
	if err != nil {
		return nil, err
	}
	return jf.JSON(model.CollectionCreationResult{Id: bs.ID})
}

func collectionItems(c *jf.Ctx, add bool) (*wasmserver.Response, error) {
	if _, err := requireCollectionManagement(c); err != nil {
		return nil, err
	}
	id, err := routeID(c, "collectionId")
	if err != nil {
		return nil, err
	}
	ids := idList(c, "ids")
	if add {
		err = AddToCollection(id, ids)
	} else {
		err = RemoveFromCollection(id, ids)
	}
	if err != nil {
		return nil, err
	}
	return noContent()
}

// ---- playlists ----

// CreatePlaylistDto is Jellyfin.Api.Models.PlaylistDtos.CreatePlaylistDto.
type CreatePlaylistDto struct {
	Name      string                          `json:"Name"`
	Ids       []string                        `json:"Ids"`
	UserId    string                          `json:"UserId"`
	MediaType string                          `json:"MediaType"`
	Users     []model.PlaylistUserPermissions `json:"Users"`
	IsPublic  *bool                           `json:"IsPublic"`
}

// UpdatePlaylistDto is Jellyfin.Api.Models.PlaylistDtos.UpdatePlaylistDto.
type UpdatePlaylistDto struct {
	Name     *string                          `json:"Name"`
	Ids      []string                         `json:"Ids"`
	Users    *[]model.PlaylistUserPermissions `json:"Users"`
	IsPublic *bool                            `json:"IsPublic"`
}

// playlistForUser is PlaylistManager.GetPlaylistForUser: the playlist is
// found only when it is visible to userID (Playlist.IsVisible: open access,
// owner or shared with the user). An empty userID (API key without a
// user) sees every playlist.
func playlistForUser(c *jf.Ctx, userID string) (*Item, error) {
	id, err := routeID(c, "playlistId")
	if err != nil {
		return nil, err
	}
	pl, err := GetItem(id)
	if err != nil {
		return nil, err
	}
	if pl == nil || pl.Kind != model.KindPlaylist {
		return nil, jf.NotFound("Playlist not found")
	}
	if userID != "" {
		u, err := jf.GetUser(userID)
		if err != nil {
			return nil, err
		}
		if u == nil || !playlistVisible(pl, u) {
			return nil, jf.NotFound("Playlist not found")
		}
	}
	return pl, nil
}

func canEditPlaylist(pl *Item, userID string) bool {
	if pl.Data.OwnerUserId == userID {
		return true
	}
	for _, s := range pl.Data.Shares {
		if s.CanEdit && NormalizeID(s.UserId) == userID {
			return true
		}
	}
	return false
}

func callerID(c *jf.Ctx) string {
	if c.Auth == nil {
		return ""
	}
	return NormalizeID(c.Auth.UserID)
}

func newPlaylistEntries(ids []string, u *jf.User) ([]LinkedChild, error) {
	expanded, err := TranslateItemsForPlayback(normIDs(ids), u, "")
	if err != nil {
		return nil, err
	}
	var out []LinkedChild
	for _, id := range expanded {
		it, err := GetItem(id)
		if err != nil {
			return nil, err
		}
		if it == nil {
			continue
		}
		out = append(out, LinkedChild{Path: it.Path, ItemId: it.ID, Type: "Manual", PlaylistItemId: NewID()})
	}
	return out, nil
}

// CreatePlaylist is PlaylistManager.CreatePlaylist.
func CreatePlaylist(name string, ids []string, owner *jf.User, mediaType string, shares []model.PlaylistUserPermissions, public bool) (*Item, error) {
	if mediaType == "" || mediaType == model.MediaUnknown {
		for _, id := range ids {
			it, err := GetItem(id)
			if err != nil {
				return nil, err
			}
			if it == nil {
				return nil, jf.BadRequest("No item exists with the supplied Id")
			}
			switch {
			case it.MediaType != "" && it.MediaType != model.MediaUnknown:
				mediaType = it.MediaType
			case it.Kind == model.KindMusicArtist || it.Kind == model.KindMusicAlbum || it.Kind == model.KindMusicGenre:
				mediaType = model.MediaAudio
			case it.Kind == model.KindGenre:
				mediaType = model.MediaVideo
			}
			if mediaType != "" && mediaType != model.MediaUnknown {
				break
			}
		}
	}
	if mediaType == "" || mediaType == model.MediaUnknown {
		mediaType = model.MediaAudio
	}
	p := PlaylistsPath + "/" + validFileName(name)
	base := p
	for n := 1; ; n++ {
		if existing, err := FindByPath(p, nil); err != nil {
			return nil, err
		} else if existing == nil {
			break
		}
		p = base + " " + strconv.Itoa(n)
	}
	pl := &Item{ID: NewItemID(p, model.KindPlaylist), Kind: model.KindPlaylist, Name: name, Path: p, ParentID: PlaylistsFolderID, IsFolder: true, MediaType: mediaType}
	pl.Data.OwnerUserId = owner.ID
	pl.Data.OpenAccess = public
	pl.Data.PlaylistMediaType = mediaType
	for _, s := range shares {
		pl.Data.Shares = append(pl.Data.Shares, PlaylistShare{UserId: NormalizeID(s.UserId), CanEdit: s.CanEdit})
	}
	entries, err := newPlaylistEntries(ids, owner)
	if err != nil {
		return nil, err
	}
	if err := saveWithLinks(pl, entries, true); err != nil {
		return nil, err
	}
	return pl, nil
}

func createPlaylist(c *jf.Ctx) (*wasmserver.Response, error) {
	var body CreatePlaylistDto
	if data, _ := c.Req.Bytes(); len(data) > 0 {
		if err := c.Bind(&body); err != nil {
			return nil, err
		}
	}
	ids := idList(c, "ids")
	if len(ids) == 0 {
		ids = body.Ids
	}
	uidParam := c.Query("userId")
	if uidParam == "" {
		uidParam = body.UserId
	}
	u, err := jf.UserFor(c, uidParam)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, jf.BadRequest("userId is required")
	}
	name := c.Query("name")
	if name == "" {
		name = body.Name
	}
	mt := c.Query("mediaType")
	if mt == "" {
		mt = body.MediaType
	}
	public := body.IsPublic != nil && *body.IsPublic
	pl, err := CreatePlaylist(name, ids, u, model.EnumName([]string{model.MediaUnknown, model.MediaVideo, model.MediaAudio, model.MediaPhoto, model.MediaBook}, mt), body.Users, public)
	if err != nil {
		return nil, err
	}
	return jf.JSON(model.PlaylistCreationResult{Id: pl.ID})
}

func updatePlaylist(c *jf.Ctx) (*wasmserver.Response, error) {
	caller := callerID(c)
	pl, err := playlistForUser(c, caller)
	if err != nil {
		return nil, err
	}
	if !canEditPlaylist(pl, caller) {
		return nil, jf.Forbidden("Forbidden")
	}
	var body UpdatePlaylistDto
	if err := c.Bind(&body); err != nil {
		return nil, err
	}
	if body.Name != nil {
		pl.Name = *body.Name
	}
	var entries []LinkedChild
	if body.Ids != nil {
		u, _ := jf.GetUser(caller)
		entries, err = newPlaylistEntries(body.Ids, u)
		if err != nil {
			return nil, err
		}

	}
	if body.Users != nil {
		pl.Data.Shares = nil
		for _, s := range *body.Users {
			pl.Data.Shares = append(pl.Data.Shares, PlaylistShare{UserId: NormalizeID(s.UserId), CanEdit: s.CanEdit})
		}
	}
	if body.IsPublic != nil {
		pl.Data.OpenAccess = *body.IsPublic
	}
	if err := saveWithLinks(pl, entries, body.Ids != nil); err != nil {
		return nil, err
	}
	return noContent()
}

func sharesOut(pl *Item) []model.PlaylistUserPermissions {
	out := []model.PlaylistUserPermissions{}
	for _, s := range pl.Data.Shares {
		out = append(out, model.PlaylistUserPermissions{UserId: NormalizeID(s.UserId), CanEdit: s.CanEdit})
	}
	return out
}

func getPlaylist(c *jf.Ctx) (*wasmserver.Response, error) {
	pl, err := playlistForUser(c, callerID(c))
	if err != nil {
		return nil, err
	}
	ids := []string{}
	if err := batchedRows(model.NewQuery(), "SELECT ItemId FROM LinkedChildren WHERE ParentId=? ORDER BY Position", []any{pl.ID}, func(rows []member) bool {
		for _, r := range rows {
			ids = append(ids, r.ItemId)
		}
		return true
	}); err != nil {
		return nil, err
	}
	return jf.JSON(model.PlaylistDto{OpenAccess: pl.Data.OpenAccess, Shares: sharesOut(pl), ItemIds: ids})
}

func getPlaylistUsers(c *jf.Ctx) (*wasmserver.Response, error) {
	caller := callerID(c)
	pl, err := playlistForUser(c, caller)
	if err != nil {
		return nil, err
	}
	if pl.Data.OwnerUserId != caller {
		return nil, jf.Forbidden("Forbidden")
	}
	return jf.JSON(sharesOut(pl))
}

func getPlaylistUser(c *jf.Ctx) (*wasmserver.Response, error) {
	caller := callerID(c)
	pl, err := playlistForUser(c, caller)
	if err != nil {
		return nil, err
	}
	target, err := routeID(c, "userId")
	if err != nil {
		return nil, err
	}
	if pl.Data.OwnerUserId == caller {
		return jf.JSON(model.PlaylistUserPermissions{UserId: caller, CanEdit: true})
	}
	if !canEditPlaylist(pl, caller) && target != caller {
		return nil, jf.Forbidden("Forbidden")
	}
	for _, s := range sharesOut(pl) {
		if s.UserId == target {
			return jf.JSON(s)
		}
	}
	return nil, jf.NotFound("User permissions not found")
}

func updatePlaylistUser(c *jf.Ctx) (*wasmserver.Response, error) {
	caller := callerID(c)
	pl, err := playlistForUser(c, caller)
	if err != nil {
		return nil, err
	}
	if pl.Data.OwnerUserId != caller {
		return nil, jf.Forbidden("Forbidden")
	}
	target, err := routeID(c, "userId")
	if err != nil {
		return nil, err
	}
	var body struct {
		CanEdit *bool `json:"CanEdit"`
	}
	if data, _ := c.Req.Bytes(); len(data) > 0 {
		if err := c.Bind(&body); err != nil {
			return nil, err
		}
	}
	canEdit := body.CanEdit != nil && *body.CanEdit
	found := false
	for i := range pl.Data.Shares {
		if NormalizeID(pl.Data.Shares[i].UserId) == target {
			pl.Data.Shares[i].CanEdit = canEdit
			found = true
		}
	}
	if !found {
		pl.Data.Shares = append(pl.Data.Shares, PlaylistShare{UserId: target, CanEdit: canEdit})
	}
	if err := SaveItem(pl); err != nil {
		return nil, err
	}
	return noContent()
}

func removePlaylistUser(c *jf.Ctx) (*wasmserver.Response, error) {
	caller := callerID(c)
	pl, err := playlistForUser(c, caller)
	if err != nil {
		return nil, err
	}
	if !canEditPlaylist(pl, caller) {
		return nil, jf.Forbidden("Forbidden")
	}
	target, err := routeID(c, "userId")
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(pl.Data.Shares, func(s PlaylistShare) bool { return NormalizeID(s.UserId) == target })
	if i < 0 {
		return nil, jf.NotFound("User permissions not found")
	}
	pl.Data.Shares = slices.Delete(pl.Data.Shares, i, i+1)
	if err := SaveItem(pl); err != nil {
		return nil, err
	}
	return noContent()
}

func addPlaylistItems(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := requireUserFor(c)
	if err != nil {
		return nil, err
	}
	pl, err := playlistForUser(c, u.ID)
	if err != nil {
		return nil, err
	}
	if !canEditPlaylist(pl, u.ID) {
		return nil, jf.Forbidden("Forbidden")
	}
	entries, err := newPlaylistEntries(idList(c, "ids"), u)
	if err != nil {
		return nil, err
	}
	if err := editLinks(pl.ID, func() error { return insertLinks(pl.ID, entries, qInt(c, "position")) }); err != nil {
		return nil, err
	}
	return noContent()
}

// movePlaylistItem is PlaylistManager.MoveItemAsync.
func movePlaylistItem(c *jf.Ctx) (*wasmserver.Response, error) {
	caller := callerID(c)
	pl, err := playlistForUser(c, caller)
	if err != nil {
		return nil, err
	}
	if !canEditPlaylist(pl, caller) {
		return nil, jf.Forbidden("Forbidden")
	}
	entry := NormalizeID(c.Param("itemId"))
	n, perr := strconv.Atoi(c.Param("newIndex"))
	if perr != nil {
		return nil, jf.BadRequest("invalid newIndex")
	}
	if err := moveLink(pl.ID, entry, n); err != nil {
		return nil, err
	}
	return noContent()
}

func removePlaylistItems(c *jf.Ctx) (*wasmserver.Response, error) {
	caller := callerID(c)
	pl, err := playlistForUser(c, caller)
	if err != nil {
		return nil, err
	}
	if caller != "" {
		if !canEditPlaylist(pl, caller) {
			return nil, jf.Forbidden("Forbidden")
		}
	} else if c.Auth == nil || !c.Auth.IsAPIKey {
		return nil, jf.Forbidden("Forbidden")
	}
	entries := normIDs(c.QueryAll("entryIds"))
	if err := removeLinks(pl.ID, entries); err != nil {
		return nil, err
	}
	return noContent()
}

func getPlaylistItems(c *jf.Ctx) (*wasmserver.Response, error) {
	// userId ?? the caller; another user's id needs an administrator.
	caller, err := jf.UserIDFor(c, c.Query("userId"))
	if err != nil {
		return nil, err
	}
	pl, err := playlistForUser(c, caller)
	if err != nil {
		return nil, err
	}
	if caller != "" && !pl.Data.OpenAccess && pl.Data.OwnerUserId != caller && !slices.ContainsFunc(pl.Data.Shares, func(s PlaylistShare) bool { return NormalizeID(s.UserId) == caller }) {
		return nil, jf.Forbidden("Forbidden")
	}
	u, err := jf.GetUser(caller)
	if err != nil {
		return nil, err
	}
	q := NewUserQuery(u)
	q.StartIndex, q.Limit = qInt(c, "startIndex"), qInt(c, "limit")
	items, keys, total, err := linkedPage(pl, q, u)
	if err != nil {
		return nil, err
	}
	out, err := ToDtos(items, dtoOptions(c), u)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].PlaylistItemId = keys[i]
	}
	return resultOf(out, total, q.StartIndex)
}
