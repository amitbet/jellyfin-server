// User-specific item rules: InternalItemsQuery.SetUser,
// BaseItem.IsVisible / IsParentalAllowed / IsVisibleViaTags,
// Folder.IsVisible (EnabledFolders / BlockedMediaFolders),
// CollectionFolder.IsVisible (LibraryOptions.Enabled), BaseItem.CanDelete,
// CanDownload and GetPlayAccess.
package library

import (
	"slices"
	"strings"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// SetUser is InternalItemsQuery.SetUser: scopes the query to the user's
// parental controls and tag rules.
func SetUser(q *model.InternalItemsQuery, u *jf.User) {
	if u == nil {
		return
	}
	q.UserID = u.ID
	if u.Policy.MaxParentalRating != nil {
		q.MaxParentalRating = &model.RatingScore{Score: *u.Policy.MaxParentalRating, SubScore: u.Policy.MaxParentalSubRating}
	}
	q.BlockUnratedItems = nil
	for _, b := range u.Policy.BlockUnratedItems {
		if !strings.EqualFold(b, "Other") {
			q.BlockUnratedItems = append(q.BlockUnratedItems, b)
		}
	}
	q.ExcludeInheritedTags = cleanTags(u.Policy.BlockedTags)
	q.IncludeInheritedTags = cleanTags(u.Policy.AllowedTags)
}

func cleanTags(tags []string) []string {
	var out []string
	for _, t := range tags {
		if strings.TrimSpace(t) != "" {
			out = append(out, CleanValue(t))
		}
	}
	return out
}

// NewUserQuery is new InternalItemsQuery(user).
func NewUserQuery(u *jf.User) *model.InternalItemsQuery {
	q := model.NewQuery()
	SetUser(q, u)
	return q
}

// IsVisible is BaseItem.IsVisible(user) with the Folder and
// CollectionFolder overrides.
func IsVisible(it *Item, u *jf.User) bool { return isVisible(it, u, false) }

// isVisible is BaseItem.IsVisible(user, skipAllowedTagsCheck).
func isVisible(it *Item, u *jf.User, skipAllowedTags bool) bool {
	if u == nil || it == nil {
		return it != nil
	}
	if it.Kind == model.KindCollectionFolder {
		if len(u.Policy.BlockedMediaFolders) > 0 {
			if slices.Contains(u.Policy.BlockedMediaFolders, it.ID) {
				return false
			}
		} else if !u.Policy.EnableAllFolders && !slices.Contains(u.Policy.EnabledFolders, it.ID) {
			return false
		}
		if vf, _ := GetVirtualFolder(it.ID); vf != nil && vf.LibraryOptions != nil && !vf.LibraryOptions.Enabled {
			return false
		}
	}
	if it.Kind == model.KindPlaylist && !playlistVisible(it, u) {
		return false
	}
	return isParentalAllowed(it, u, skipAllowedTags)
}

// isParentalAllowed is BaseItem.IsParentalAllowed.
func isParentalAllowed(it *Item, u *jf.User, skipAllowedTags bool) bool {
	if !isVisibleViaTags(it, u, skipAllowedTags) {
		return false
	}
	rating := it.ParentalRating()
	if rating == "" {
		return !blockUnrated(it, u)
	}
	score := RatingScoreFor(rating)
	if score == nil {
		return !blockUnrated(it, u)
	}
	max := u.Policy.MaxParentalRating
	if max == nil {
		return true
	}
	if score.Score != *max {
		return score.Score < *max
	}
	sub := 0
	if score.SubScore != nil {
		sub = *score.SubScore
	}
	return u.Policy.MaxParentalSubRating == nil || sub <= *u.Policy.MaxParentalSubRating
}

// blockUnrated is BaseItem.GetBlockUnratedValue.
func blockUnrated(it *Item, u *jf.User) bool {
	if it.IsFolder || IsItemByName(it.Kind) {
		// Series, MusicAlbum and BoxSet override this to check their own
		// unrated type.
		switch it.Kind {
		case model.KindSeries, model.KindMusicAlbum, model.KindBoxSet, model.KindMusicArtist:
		default:
			return false
		}
	}
	return slices.ContainsFunc(u.Policy.BlockUnratedItems, func(s string) bool { return strings.EqualFold(s, unratedType(it)) })
}

// isVisibleViaTags is BaseItem.IsVisibleViaTags, using the stored
// InheritedTags item values.
func isVisibleViaTags(it *Item, u *jf.User, skipAllowedTags bool) bool {
	if len(u.Policy.BlockedTags) == 0 && len(u.Policy.AllowedTags) == 0 {
		return true
	}
	tags := inheritedTagsOf(it)
	has := func(list []string) bool {
		for _, t := range list {
			for _, have := range tags {
				if strings.EqualFold(t, have) {
					return true
				}
			}
		}
		return false
	}
	if has(u.Policy.BlockedTags) {
		return false
	}
	if skipAllowedTags {
		return true
	}
	switch it.Kind {
	case model.KindUserRootFolder, model.KindAggregateFolder, model.KindUserView, model.KindCollectionFolder:
		return true
	}
	if it.ParentID == UserRootFolderID || it.ParentID == AggregateFolderID || it.ParentID == "" {
		return true
	}
	if len(u.Policy.AllowedTags) > 0 && !has(u.Policy.AllowedTags) {
		return false
	}
	return true
}

func inheritedTagsOf(it *Item) []string {
	var rows []struct{ Value string }
	_ = jf.QueryRows(&rows, `SELECT v.Value AS Value FROM ItemValuesMap m JOIN ItemValues v ON v.ItemValueId = m.ItemValueId WHERE m.ItemId = ? AND v.Type IN (4, 6)`, it.ID)
	out := append([]string(nil), it.Tags...)
	for _, r := range rows {
		out = append(out, r.Value)
	}
	return out
}

// CanDelete is BaseItem.CanDelete(user).
func CanDelete(it *Item, u *jf.User) bool {
	switch it.Kind {
	case model.KindCollectionFolder, model.KindUserRootFolder, model.KindAggregateFolder, model.KindUserView, model.KindPlaylistsFolder:
		return false
	}
	if it.IsVirtualItem && it.Kind != model.KindEpisode {
		return false
	}
	if it.LocationType() != model.LocationFileSystem && it.Kind != model.KindPlaylist && it.Kind != model.KindBoxSet {
		return false
	}
	if u == nil {
		return false
	}
	if it.Kind == model.KindPlaylist {
		return it.Data.OwnerUserId == u.ID || u.Policy.IsAdministrator
	}
	if it.Kind == model.KindBoxSet {
		return u.Policy.IsAdministrator || u.Policy.EnableCollectionManagement
	}
	// Media is read-only to the hosted server (wasmserver.FS has no
	// delete), so deleting library files is not offered.
	return false
}

// CanDownload is BaseItem.CanDownload(user).
func CanDownload(it *Item, u *jf.User) bool {
	if it.LocationType() != model.LocationFileSystem || it.IsFolder || !HasMediaSources(it.Kind) && it.Kind != model.KindBook && it.Kind != model.KindPhoto {
		return false
	}
	return u == nil || u.Policy.EnableContentDownloading
}

// PlayAccess is BaseItem.GetPlayAccess.
func PlayAccess(u *jf.User) string {
	if u != nil && !u.Policy.EnableMediaPlayback {
		return "None"
	}
	return "Full"
}

func playlistVisible(it *Item, u *jf.User) bool {
	if it.Data.OpenAccess || it.Data.OwnerUserId == "" || it.Data.OwnerUserId == u.ID {
		return true
	}
	for _, s := range it.Data.Shares {
		if NormalizeID(s.UserId) == u.ID {
			return true
		}
	}
	return false
}

// IsVisibleStandalone is BaseItem.IsVisibleStandalone(user) /
// IsVisibleStandaloneInternal(user, checkFolders: true) with the Playlist
// and BoxSet overrides, plus LibraryManager.ItemIsVisible's
// UserRootFolder exception: the item is visible, none of its parents
// hides it (parental rating, blocked tags), and the libraries containing
// it include one the user may open (enabled, not blocked). A nil user
// (API key) sees everything. Use NewVisibility to check many items.
func IsVisibleStandalone(it *Item, u *jf.User) bool { return NewVisibility(u).Visible(it) }

// Visibility checks IsVisibleStandalone for one user, caching parents and
// library lookups across items.
type Visibility struct {
	u       *jf.User
	items   map[string]*Item
	parents map[string]bool // parent id -> visible (skipAllowedTags)
	tree    *treeCache
	mine    map[string]bool // visible CollectionFolder ids
	tops    []string        // their physical folder ids
	loaded  bool
}

// NewVisibility returns a checker for u (nil: API key, sees everything).
func NewVisibility(u *jf.User) *Visibility {
	return &Visibility{u: u, items: map[string]*Item{}, parents: map[string]bool{}, tree: newTreeCache(nil)}
}

func (v *Visibility) load() error {
	if v.loaded {
		return nil
	}
	cfs, err := userCollectionFolders(v.u)
	if err != nil {
		return err
	}
	v.mine = map[string]bool{}
	for _, cf := range cfs {
		v.mine[cf.ID] = true
		v.tops = append(v.tops, cf.Data.PhysicalFolderIds...)
	}
	v.loaded = true
	return nil
}

func (v *Visibility) item(id string) (*Item, error) {
	if it, ok := v.items[id]; ok {
		return it, nil
	}
	it, err := GetItem(id)
	if err != nil {
		return nil, err
	}
	v.items[id] = it
	return it, nil
}

// Visible is IsVisibleStandalone(it, user).
func (v *Visibility) Visible(it *Item) bool {
	if it == nil {
		return false
	}
	u := v.u
	if u == nil || it.Kind == model.KindUserRootFolder {
		return true
	}
	switch it.Kind {
	case model.KindPlaylist:
		// Playlists live in the server's data folder (IsSharedItem).
		return isVisible(it, u, false)
	case model.KindBoxSet:
		if IsVirtualDataPath(it.Path) || it.Path == "" {
			return isVisible(it, u, false) && v.boxSetLibrariesVisible(it)
		}
	}
	if !isVisible(it, u, false) {
		return false
	}
	// GetParents: nearest first, each must be visible (allowed tags are
	// checked on the item only).
	top := it
	seen := map[string]bool{it.ID: true}
	for cur := it; cur.ParentID != "" && !seen[cur.ParentID] && len(seen) < 64; {
		seen[cur.ParentID] = true
		p, err := v.item(cur.ParentID)
		if err != nil {
			return false
		}
		if p == nil {
			break
		}
		ok, cached := v.parents[p.ID]
		if !cached {
			ok = isVisible(p, u, true)
			v.parents[p.ID] = ok
		}
		if !ok {
			return false
		}
		top, cur = p, p
	}
	if top.Path == "" {
		return true
	}
	// checkFolders: when the item belongs to libraries
	// (LibraryManager.GetCollectionFolders), one must be the user's.
	cfs, err := v.tree.collectionFoldersOf(it)
	if err != nil {
		return false
	}
	if len(cfs) == 0 {
		return true
	}
	if err := v.load(); err != nil {
		return false
	}
	for _, cf := range cfs {
		if v.mine[cf.id] {
			return true
		}
	}
	return false
}

// boxSetLibrariesVisible is BoxSet.IsVisible's library check: a box set
// with members shows only when one member's library is visible to the user.
func (v *Visibility) boxSetLibrariesVisible(it *Item) bool {
	var ids []string
	for _, l := range it.Data.LinkedChildren {
		if id := NormalizeID(l.ItemId); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return true
	}
	tops, err := topParentsOf(ids)
	if err != nil {
		return false
	}
	if len(tops) == 0 {
		return true
	}
	if err := v.load(); err != nil {
		return false
	}
	for _, t := range tops {
		if slices.Contains(v.tops, t) {
			return true
		}
	}
	return false
}

func topParentsOf(ids []string) ([]string, error) {
	var out []string
	for start := 0; start < len(ids); start += 500 {
		chunk := ids[start:min(start+500, len(ids))]
		ph, args := inList(chunk)
		var rows []struct{ TopParentId *string }
		if err := jf.QueryRows(&rows, `SELECT DISTINCT TopParentId FROM BaseItems WHERE Id IN (`+ph+`) AND TopParentId IS NOT NULL AND TopParentId <> ''`, args...); err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.TopParentId != nil && !slices.Contains(out, *r.TopParentId) {
				out = append(out, *r.TopParentId)
			}
		}
	}
	return out, nil
}

// UserTopParentIDs returns the physical folder ids (TopParentId values) of
// the libraries a user may open.
func UserTopParentIDs(u *jf.User) ([]string, error) {
	cfs, err := userCollectionFolders(u)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, cf := range cfs {
		out = append(out, cf.Data.PhysicalFolderIds...)
	}
	return out, nil
}
