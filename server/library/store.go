// Port of Jellyfin.Server.Implementations/Item/BaseItemRepository.cs
// (RetrieveItem, SaveItems/UpdateOrInsertItems, SaveImages, DeleteItem),
// Item/PeopleRepository.cs, Item/MediaStreamRepository.cs,
// Item/ChapterRepository.cs and the parts of LibraryManager that build the
// folder tree (root folder, user root folder, collection folders).
//
// Library store API (stable; the scan and media packages use it):
//
//	Items
//	  GetItem(id string) (*Item, error)                    nil, nil when missing
//	  GetItems(ids []string) ([]*Item, error)              found items, in the order asked
//	  FindByPath(path string, isFolder *bool) (*Item, error)
//	  SaveItems(items []*Item) error                       upsert in one transaction; maintains
//	                                                       TopParentId, AncestorIds, ItemValues(Map),
//	                                                       providers, images, locked fields, trailer
//	                                                       types and (when Item.People != nil) people
//	  SaveItem(it *Item) error
//	  DeleteItem(ids ...string) error                      recursive; user data detached to the placeholder
//	  Children(parentID string) ([]*Item, error)           direct children (ParentId), any user
//	  QueryItems(q *model.InternalItemsQuery) ([]*Item, int, error)   see query.go
//	  QueryItemIDs(q) ([]string, error); CountItems(q) (int, error); GetItemCounts(q) (model.ItemCounts, error)
//	Media
//	  SaveMediaStreams(itemID string, streams []model.MediaStream) error
//	  GetMediaStreams(itemID string) ([]model.MediaStream, error)
//	  SaveAttachments(itemID string, a []model.MediaAttachment) error; GetAttachments(itemID)
//	  SaveChapters(itemID string, chapters []model.ChapterInfo) error
//	  GetChapters(itemID string) ([]model.ChapterInfo, error)
//	  SaveImages(itemID string, images []ImageInfo) error
//	  ImageTag(it *Item, img ImageInfo) string             ImageProcessor.GetImageCacheTag
//	People
//	  GetPeople(itemID string) ([]PersonInfo, error); UpdatePeople(itemID string, people []PersonInfo) error
//	Items by name (Genre, MusicGenre, Studio, Person, MusicArtist, Year)
//	  ByNameID(kind, name string) string; GetOrCreateByName(kind, name string) (*Item, error)
//	  ValidateItemsByName() error                          create missing by-name items after a scan
//	User data (userdata.go)
//	  GetUserData(userID string, it *Item) (*UserItemData, error)
//	  SaveUserData(userID string, it *Item, d *UserItemData, reason string) error
//	Folder tree and libraries (folders.go)
//	  AggregateFolderID, UserRootFolderID; PhysicalFolderID(path) string; CollectionFolderID(name) string
//	  EnsureRootFolders() error                            creates root, user root, collection and physical folders
//	  VirtualFolders() ([]VirtualFolder, error); GetVirtualFolder(name); AddVirtualFolder(...) ...
//	Hooks (hooks.go): RefreshItemHook, ScanLibraryHook, MediaSourcesFor, Publish
//
// Folder tree convention (as in Jellyfin): AggregateFolder (root) →
// physical Folder per library path (ParentId = root; it is the items'
// TopParent) → content. A CollectionFolder per library (ParentId = root)
// lists its physical folders in Data.PhysicalFolderIds; its children are
// the physical folders' children. Scanners save content with ParentId =
// PhysicalFolderID(path) (or a sub-folder); SaveItems computes the rest.
package library

import (
	"slices"
	"strings"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// ---- read ----

// loadItems runs SELECT itemCols FROM BaseItems <tail> and attaches the
// related rows (providers, images, locked fields, trailer types).
func loadItems(tail string, args ...any) ([]*Item, error) {
	var rows []itemRow
	if err := jf.QueryRows(&rows, `SELECT `+itemCols+` FROM BaseItems `+tail, args...); err != nil {
		return nil, err
	}
	items := make([]*Item, len(rows))
	for i := range rows {
		items[i] = rows[i].toItem()
	}
	if err := attachRelations(items); err != nil {
		return nil, err
	}
	return items, nil
}

func attachRelations(items []*Item) error {
	if len(items) == 0 {
		return nil
	}
	byID := make(map[string]*Item, len(items))
	ids := make([]string, 0, len(items))
	for _, it := range items {
		if _, dup := byID[it.ID]; !dup {
			ids = append(ids, it.ID)
		}
		byID[it.ID] = it
	}
	// Each item has a few provider ids and images; batches of ids keep
	// every relation query well under the host's 10,000-row limit.
	chunk := max(min(500, QueryBatchRows/4), 1)
	for start := 0; start < len(ids); start += chunk {
		end := min(start+chunk, len(ids))
		ph, args := inList(ids[start:end])
		var provs []struct {
			ItemId, ProviderId, ProviderValue string
		}
		if err := jf.QueryRows(&provs, `SELECT ItemId, ProviderId, ProviderValue FROM BaseItemProviders WHERE ItemId IN (`+ph+`)`, args...); err != nil {
			return err
		}
		for _, p := range provs {
			it := byID[p.ItemId]
			if it.ProviderIDs == nil {
				it.ProviderIDs = map[string]string{}
			}
			it.ProviderIDs[p.ProviderId] = p.ProviderValue
		}
		var imgs []imageRow
		if err := jf.QueryRows(&imgs, `SELECT ItemId, Path, DateModified, ImageType, Width, Height, Blurhash FROM BaseItemImageInfos WHERE ItemId IN (`+ph+`) ORDER BY rowid`, args...); err != nil {
			return err
		}
		for _, r := range imgs {
			it := byID[r.ItemId]
			it.Images = append(it.Images, r.info())
		}
		var fields []struct {
			ItemId string
			Id     int
		}
		if err := jf.QueryRows(&fields, `SELECT ItemId, Id FROM BaseItemMetadataFields WHERE ItemId IN (`+ph+`)`, args...); err != nil {
			return err
		}
		for _, f := range fields {
			if f.Id >= 0 && f.Id < len(model.MetadataFields) {
				byID[f.ItemId].LockedFields = append(byID[f.ItemId].LockedFields, model.MetadataFields[f.Id])
			}
		}
		var tt []struct {
			ItemId string
			Id     int
		}
		if err := jf.QueryRows(&tt, `SELECT ItemId, Id FROM BaseItemTrailerTypes WHERE ItemId IN (`+ph+`)`, args...); err != nil {
			return err
		}
		for _, t := range tt {
			if t.Id >= 1 && t.Id <= len(model.TrailerTypes) {
				byID[t.ItemId].TrailerTypes = append(byID[t.ItemId].TrailerTypes, model.TrailerTypes[t.Id-1])
			}
		}
	}
	for _, it := range items {
		if it.ProviderIDs == nil {
			it.ProviderIDs = map[string]string{}
		}
	}
	return nil
}

// GetItem is BaseItemRepository.RetrieveItem (LibraryManager.GetItemById).
func GetItem(id string) (*Item, error) {
	id = NormalizeID(id)
	if id == "" || id == PlaceholderID {
		return nil, nil
	}
	if it := virtualItem(id); it != nil {
		return it, nil
	}
	items, err := loadItems(`WHERE Id = ?`, id)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return items[0], nil
}

// GetItems loads several items, keeping the requested order.
func GetItems(ids []string) ([]*Item, error) {
	norm := make([]string, 0, len(ids))
	for _, id := range ids {
		if n := NormalizeID(id); n != "" {
			norm = append(norm, n)
		}
	}
	if len(norm) == 0 {
		return nil, nil
	}
	byID := map[string]*Item{}
	chunk := min(500, QueryBatchRows)
	for start := 0; start < len(norm); start += chunk {
		end := min(start+chunk, len(norm))
		ph, args := inList(norm[start:end])
		items, err := loadItems(`WHERE Id IN (`+ph+`)`, args...)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			byID[it.ID] = it
		}
	}
	out := make([]*Item, 0, len(norm))
	seen := map[string]bool{}
	for _, id := range norm {
		if it := byID[id]; it != nil && !seen[id] {
			out = append(out, it)
			seen[id] = true
		} else if v := virtualItem(id); v != nil && !seen[id] {
			out = append(out, v)
			seen[id] = true
		}
	}
	return out, nil
}

// FindByPath is LibraryManager.FindByPath (newest item with the path).
func FindByPath(path string, isFolder *bool) (*Item, error) {
	tail := `WHERE Path = ?`
	args := []any{path}
	if isFolder != nil {
		tail += ` AND IsFolder = ?`
		args = append(args, b2i(*isFolder))
	}
	items, err := loadItems(tail+` ORDER BY DateCreated DESC LIMIT 1`, args...)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return items[0], nil
}

// Children returns the direct children of a folder (ParentId), sorted by
// SortName.
func Children(parentID string) ([]*Item, error) {
	var out []*Item
	for offset := 0; ; offset += QueryBatchRows {
		items, err := loadItems(`WHERE ParentId = ? ORDER BY SortName, Id LIMIT ? OFFSET ?`, NormalizeID(parentID), QueryBatchRows, offset)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
		if len(items) < QueryBatchRows {
			return out, nil
		}
	}
}

// ---- write ----

// SaveItem saves one item.
func SaveItem(it *Item) error { return SaveItems([]*Item{it}) }

// SaveItems is BaseItemRepository.SaveItems: upsert every item and
// maintain its ancestors, item values, providers, images, locked fields,
// trailer types and people, in one transaction.
func SaveItems(items []*Item) error {
	// last one wins for duplicate ids; never the placeholder
	last := map[string]int{}
	for i, it := range items {
		it.ID = NormalizeID(it.ID)
		last[it.ID] = i
	}
	var list []*Item
	for i, it := range items {
		if it.ID == "" || it.ID == PlaceholderID || last[it.ID] != i {
			continue
		}
		it.ParentID = NormalizeID(it.ParentID)
		it.SeriesID = NormalizeID(it.SeriesID)
		it.SeasonID = NormalizeID(it.SeasonID)
		list = append(list, it)
	}
	if len(list) == 0 {
		return nil
	}
	return InTx(func() error {
		tree := newTreeCache(list)
		for _, it := range list {
			it.prepareForSave()
			tree.put(it)
		}
		for _, it := range list {
			top, err := tree.topParent(it)
			if err != nil {
				return err
			}
			it.TopParentID = top
		}
		for _, it := range list {
			if err := upsertItem(it); err != nil {
				return err
			}
		}
		for _, it := range list {
			inherited, err := tree.inheritedTags(it)
			if err != nil {
				return err
			}
			if err := saveItemValues(it, inherited); err != nil {
				return err
			}
			if it.SupportsAncestors() {
				ancestors, err := tree.ancestorIDs(it)
				if err != nil {
					return err
				}
				if err := saveAncestors(it.ID, ancestors); err != nil {
					return err
				}
			}
			if it.People != nil {
				if err := updatePeople(it.ID, it.People); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

var upsertSQL = func() string {
	cols := strings.Split(itemCols, ", ")
	var set []string
	for _, c := range cols[1:] {
		set = append(set, c+" = excluded."+c)
	}
	return `INSERT INTO BaseItems (` + itemCols + `) VALUES (` + strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",") +
		`) ON CONFLICT(Id) DO UPDATE SET ` + strings.Join(set, ", ")
}()

func upsertItem(it *Item) error {
	if _, err := jf.Exec(upsertSQL, it.columnArgs()...); err != nil {
		return err
	}
	for _, table := range []string{"BaseItemProviders", "BaseItemImageInfos", "BaseItemMetadataFields", "BaseItemTrailerTypes"} {
		if _, err := jf.Exec(`DELETE FROM `+table+` WHERE ItemId = ?`, it.ID); err != nil {
			return err
		}
	}
	for k, v := range it.ProviderIDs {
		if k == "" || v == "" {
			continue
		}
		if _, err := jf.Exec(`INSERT OR REPLACE INTO BaseItemProviders (ItemId, ProviderId, ProviderValue) VALUES (?, ?, ?)`, it.ID, k, v); err != nil {
			return err
		}
	}
	if err := insertImages(it.ID, it.Images); err != nil {
		return err
	}
	for _, f := range it.LockedFields {
		if i := model.EnumIndex(model.MetadataFields, f); i >= 0 {
			if _, err := jf.Exec(`INSERT OR IGNORE INTO BaseItemMetadataFields (Id, ItemId) VALUES (?, ?)`, i, it.ID); err != nil {
				return err
			}
		}
	}
	for _, t := range it.TrailerTypes {
		if i := model.EnumIndex(model.TrailerTypes, t); i >= 0 {
			if _, err := jf.Exec(`INSERT OR IGNORE INTO BaseItemTrailerTypes (Id, ItemId) VALUES (?, ?)`, i+1, it.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func insertImages(itemID string, images []ImageInfo) error {
	for _, img := range images {
		t := model.EnumIndex(model.ImageTypeNames, img.Type)
		if t < 0 {
			continue
		}
		var mod any
		if !img.DateModified.IsZero() {
			mod = img.DateModified.UTC().Format(dbTimeLayout)
		}
		if _, err := jf.Exec(`INSERT INTO BaseItemImageInfos (Id, Path, DateModified, ImageType, Width, Height, Blurhash, ItemId) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			NewID(), img.Path, mod, t, img.Width, img.Height, nullStr(img.BlurHash), itemID); err != nil {
			return err
		}
	}
	return nil
}

// SaveImages is BaseItemRepository.SaveImages: replace the item's images.
func SaveImages(itemID string, images []ImageInfo) error {
	itemID = NormalizeID(itemID)
	return InTx(func() error {
		var n []struct{ N int }
		if err := jf.QueryRows(&n, `SELECT COUNT(*) AS N FROM BaseItems WHERE Id = ?`, itemID); err != nil {
			return err
		}
		if len(n) == 0 || n[0].N == 0 {
			return nil
		}
		if _, err := jf.Exec(`DELETE FROM BaseItemImageInfos WHERE ItemId = ?`, itemID); err != nil {
			return err
		}
		return insertImages(itemID, images)
	})
}

// itemValuesToSave is BaseItemRepository.GetItemValuesToSave.
func itemValuesToSave(it *Item, inheritedTags []string) [][2]any {
	var list [][2]any
	add := func(t int, values []string) {
		for _, v := range values {
			if strings.TrimSpace(v) != "" {
				list = append(list, [2]any{t, v})
			}
		}
	}
	add(ivArtist, it.Artists)
	add(ivAlbumArtist, it.AlbumArtists)
	add(ivGenre, it.Genres)
	add(ivStudios, it.Studios)
	add(ivTags, it.Tags)
	add(ivInheritedTags, inheritedTags)
	return list
}

// ItemValueType values.
const (
	ivArtist        = 0
	ivAlbumArtist   = 1
	ivGenre         = 2
	ivStudios       = 3
	ivTags          = 4
	ivInheritedTags = 6
)

func saveItemValues(it *Item, inherited []string) error {
	if _, err := jf.Exec(`DELETE FROM ItemValuesMap WHERE ItemId = ?`, it.ID); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, v := range itemValuesToSave(it, inherited) {
		t, value := v[0].(int), v[1].(string)
		if _, err := jf.Exec(`INSERT OR IGNORE INTO ItemValues (ItemValueId, Type, Value, CleanValue) VALUES (?, ?, ?, ?)`, NewID(), t, value, CleanValue(value)); err != nil {
			return err
		}
		var ids []struct{ ItemValueId string }
		if err := jf.QueryRows(&ids, `SELECT ItemValueId FROM ItemValues WHERE Type = ? AND Value = ?`, t, value); err != nil {
			return err
		}
		if len(ids) == 0 || seen[ids[0].ItemValueId] {
			continue
		}
		seen[ids[0].ItemValueId] = true
		if _, err := jf.Exec(`INSERT OR IGNORE INTO ItemValuesMap (ItemValueId, ItemId) VALUES (?, ?)`, ids[0].ItemValueId, it.ID); err != nil {
			return err
		}
	}
	return nil
}

func saveAncestors(itemID string, ancestors []string) error {
	if _, err := jf.Exec(`DELETE FROM AncestorIds WHERE ItemId = ?`, itemID); err != nil {
		return err
	}
	for _, a := range ancestors {
		// only ancestors that exist (validAncestorIds)
		if _, err := jf.Exec(`INSERT OR IGNORE INTO AncestorIds (ItemId, ParentItemId) SELECT ?, Id FROM BaseItems WHERE Id = ?`, itemID, a); err != nil {
			return err
		}
	}
	return nil
}

// ---- folder tree walking (GetParents / GetTopParent / GetAncestorIds) ----

type treeNode struct {
	id, parentID, kind string
	tags               []string
	physicalFolders    []string
}

type treeCache struct {
	nodes  map[string]*treeNode
	cfs    []*treeNode
	cfDone bool
}

func newTreeCache(batch []*Item) *treeCache {
	return &treeCache{nodes: map[string]*treeNode{}}
}

func (t *treeCache) put(it *Item) {
	t.nodes[it.ID] = &treeNode{id: it.ID, parentID: it.ParentID, kind: it.Kind, tags: it.Tags, physicalFolders: it.Data.PhysicalFolderIds}
}

func (t *treeCache) get(id string) (*treeNode, error) {
	if n, ok := t.nodes[id]; ok {
		return n, nil
	}
	var rows []struct {
		Id       string
		ParentId *string
		Type     string
		Tags     *string
	}
	if err := jf.QueryRows(&rows, `SELECT Id, ParentId, Type, Tags FROM BaseItems WHERE Id = ?`, id); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		t.nodes[id] = nil
		return nil, nil
	}
	n := &treeNode{id: rows[0].Id, parentID: str(rows[0].ParentId), kind: KindOf(rows[0].Type), tags: splitPipe(rows[0].Tags, true)}
	t.nodes[id] = n
	return n, nil
}

// parents returns the parent chain, nearest first (BaseItem.GetParents).
func (t *treeCache) parents(it *treeNode) ([]*treeNode, error) {
	var out []*treeNode
	seen := map[string]bool{it.id: true}
	cur := it
	for cur != nil && cur.parentID != "" && !seen[cur.parentID] {
		seen[cur.parentID] = true
		p, err := t.get(cur.parentID)
		if err != nil {
			return nil, err
		}
		if p == nil {
			break
		}
		out = append(out, p)
		cur = p
	}
	return out, nil
}

func (t *treeCache) isTopParent(n *treeNode) bool {
	switch n.kind {
	case model.KindBasePluginFolder, model.KindChannel:
		return true
	}
	return n.parentID == AggregateFolderID
}

func (t *treeCache) topParent(it *Item) (string, error) {
	n := t.nodes[it.ID]
	if t.isTopParent(n) {
		return it.ID, nil
	}
	parents, err := t.parents(n)
	if err != nil {
		return "", err
	}
	for _, p := range parents {
		if t.isTopParent(p) {
			return p.id, nil
		}
	}
	return "", nil
}

func (t *treeCache) collectionFolders() ([]*treeNode, error) {
	if t.cfDone {
		return t.cfs, nil
	}
	cfs, err := loadItems(`WHERE Type = ?`, TypeName(model.KindCollectionFolder))
	if err != nil {
		return nil, err
	}
	for _, cf := range cfs {
		t.cfs = append(t.cfs, &treeNode{id: cf.ID, parentID: cf.ParentID, kind: cf.Kind, tags: cf.Tags, physicalFolders: cf.Data.PhysicalFolderIds})
	}
	t.cfDone = true
	return t.cfs, nil
}

// collectionFoldersOf is LibraryManager.GetCollectionFolders(item): the
// libraries whose physical folders contain the item's top parent.
func (t *treeCache) collectionFoldersOf(it *Item) ([]*treeNode, error) {
	top := it.TopParentID
	if top == "" {
		return nil, nil
	}
	cfs, err := t.collectionFolders()
	if err != nil {
		return nil, err
	}
	var out []*treeNode
	for _, cf := range cfs {
		for _, pf := range cf.physicalFolders {
			if pf == top {
				out = append(out, cf)
				break
			}
		}
	}
	return out, nil
}

func (t *treeCache) ancestorIDs(it *Item) ([]string, error) {
	parents, err := t.parents(t.nodes[it.ID])
	if err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range parents {
		if !seen[p.id] {
			out = append(out, p.id)
			seen[p.id] = true
		}
	}
	cfs, err := t.collectionFoldersOf(it)
	if err != nil {
		return nil, err
	}
	for _, cf := range cfs {
		if !seen[cf.id] {
			out = append(out, cf.id)
			seen[cf.id] = true
		}
	}
	return out, nil
}

// inheritedTags is BaseItem.GetInheritedTags.
func (t *treeCache) inheritedTags(it *Item) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(tags []string) {
		for _, tag := range tags {
			k := strings.ToLower(tag)
			if !seen[k] {
				seen[k] = true
				out = append(out, tag)
			}
		}
	}
	add(it.Tags)
	parents, err := t.parents(t.nodes[it.ID])
	if err != nil {
		return nil, err
	}
	for _, p := range parents {
		add(p.tags)
	}
	cfs, err := t.collectionFoldersOf(it)
	if err != nil {
		return nil, err
	}
	for _, cf := range cfs {
		add(cf.tags)
	}
	return out, nil
}

// ---- delete ----

// DeleteItem is BaseItemRepository.DeleteItem: removes the items and all
// their descendants; user data is detached to the placeholder item.
func DeleteItem(ids ...string) error {
	var roots []string
	for _, id := range ids {
		if n := NormalizeID(id); n != "" && n != PlaceholderID {
			roots = append(roots, n)
		}
	}
	if len(roots) == 0 {
		return nil
	}
	return InTx(func() error {
		related, err := traverseDown(roots, false)
		if err != nil {
			return err
		}
		now := nowUTC().Format(dbTimeLayout)
		for start := 0; start < len(related); start += 400 {
			end := min(start+400, len(related))
			ph, args := inList(related[start:end])
			// drop placeholder rows that would collide with the detached ones
			if _, err := jf.Exec(`DELETE FROM UserData WHERE ItemId = ? AND EXISTS (SELECT 1 FROM UserData u WHERE u.ItemId IN (`+ph+`) AND u.UserId = UserData.UserId AND u.CustomDataKey = UserData.CustomDataKey)`, append([]any{PlaceholderID}, args...)...); err != nil {
				return err
			}
			if _, err := jf.Exec(`UPDATE OR IGNORE UserData SET ItemId = ?, RetentionDate = ? WHERE ItemId IN (`+ph+`)`, append([]any{PlaceholderID, now}, args...)...); err != nil {
				return err
			}
			var people []struct{ PeopleId string }
			if err := jf.QueryRows(&people, `SELECT DISTINCT PeopleId FROM PeopleBaseItemMap WHERE ItemId IN (`+ph+`)`, args...); err != nil {
				return err
			}
			for _, stmt := range []string{
				`DELETE FROM LinkedChildren WHERE ParentId IN (` + ph + `)`,
				`DELETE FROM LinkedChildren WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM AncestorIds WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM AncestorIds WHERE ParentItemId IN (` + ph + `)`,
				`DELETE FROM AttachmentStreamInfos WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM BaseItemImageInfos WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM BaseItemMetadataFields WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM BaseItemProviders WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM BaseItemTrailerTypes WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM Chapters WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM ItemValuesMap WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM KeyframeData WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM MediaSegments WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM MediaStreamInfos WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM PeopleBaseItemMap WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM TrickplayInfos WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM UserData WHERE ItemId IN (` + ph + `)`,
				`DELETE FROM BaseItems WHERE Id IN (` + ph + `)`,
			} {
				if _, err := jf.Exec(stmt, args...); err != nil {
					return err
				}
			}
			for _, p := range people {
				if _, err := jf.Exec(`DELETE FROM Peoples WHERE Id = ? AND NOT EXISTS (SELECT 1 FROM PeopleBaseItemMap m WHERE m.PeopleId = Peoples.Id)`, p.PeopleId); err != nil {
					return err
				}
			}
		}
		_, err = jf.Exec(`DELETE FROM ItemValues WHERE NOT EXISTS (SELECT 1 FROM ItemValuesMap m WHERE m.ItemValueId = ItemValues.ItemValueId)`)
		return err
	})
}

// traverseDown is TraverseHirachyDown: the ids and all descendants (by
// ParentId). foldersOnly restricts the walk to folders/virtual items.
func traverseDown(roots []string, foldersOnly bool) ([]string, error) {
	seen := map[string]bool{}
	var all []string
	stack := append([]string(nil), roots...)
	for _, r := range roots {
		if !seen[r] {
			seen[r] = true
			all = append(all, r)
		}
	}
	for len(stack) > 0 {
		batch := stack
		if len(batch) > 400 {
			batch = stack[:400]
		}
		stack = stack[len(batch):]
		ph, args := inList(batch)
		filter := ""
		if foldersOnly {
			filter = ` AND (IsFolder = 1 OR IsVirtualItem = 1)`
		}
		var rows []struct{ Id string }
		if err := jf.QueryRows(&rows, `SELECT Id FROM BaseItems WHERE ParentId IN (`+ph+`)`+filter, args...); err != nil {
			return nil, err
		}
		for _, r := range rows {
			if !seen[r.Id] {
				seen[r.Id] = true
				all = append(all, r.Id)
				stack = append(stack, r.Id)
			}
		}
	}
	return all, nil
}

// ---- media streams, attachments, chapters ----

type streamRow struct {
	ItemId                    string   `json:"ItemId"`
	StreamIndex               int      `json:"StreamIndex"`
	StreamType                int      `json:"StreamType"`
	Codec                     *string  `json:"Codec"`
	Language                  *string  `json:"Language"`
	ChannelLayout             *string  `json:"ChannelLayout"`
	Profile                   *string  `json:"Profile"`
	AspectRatio               *string  `json:"AspectRatio"`
	Path                      *string  `json:"Path"`
	IsInterlaced              jf.Bool  `json:"IsInterlaced"`
	BitRate                   *int     `json:"BitRate"`
	Channels                  *int     `json:"Channels"`
	SampleRate                *int     `json:"SampleRate"`
	IsDefault                 jf.Bool  `json:"IsDefault"`
	IsForced                  jf.Bool  `json:"IsForced"`
	IsExternal                jf.Bool  `json:"IsExternal"`
	Height                    *int     `json:"Height"`
	Width                     *int     `json:"Width"`
	AverageFrameRate          *float32 `json:"AverageFrameRate"`
	RealFrameRate             *float32 `json:"RealFrameRate"`
	Level                     *float64 `json:"Level"`
	PixelFormat               *string  `json:"PixelFormat"`
	BitDepth                  *int     `json:"BitDepth"`
	IsAnamorphic              *jf.Bool `json:"IsAnamorphic"`
	RefFrames                 *int     `json:"RefFrames"`
	CodecTag                  *string  `json:"CodecTag"`
	Comment                   *string  `json:"Comment"`
	NalLengthSize             *string  `json:"NalLengthSize"`
	IsAvc                     *jf.Bool `json:"IsAvc"`
	Title                     *string  `json:"Title"`
	TimeBase                  *string  `json:"TimeBase"`
	CodecTimeBase             *string  `json:"CodecTimeBase"`
	ColorPrimaries            *string  `json:"ColorPrimaries"`
	ColorSpace                *string  `json:"ColorSpace"`
	ColorTransfer             *string  `json:"ColorTransfer"`
	DvVersionMajor            *int     `json:"DvVersionMajor"`
	DvVersionMinor            *int     `json:"DvVersionMinor"`
	DvProfile                 *int     `json:"DvProfile"`
	DvLevel                   *int     `json:"DvLevel"`
	RpuPresentFlag            *int     `json:"RpuPresentFlag"`
	ElPresentFlag             *int     `json:"ElPresentFlag"`
	BlPresentFlag             *int     `json:"BlPresentFlag"`
	DvBlSignalCompatibilityId *int     `json:"DvBlSignalCompatibilityId"`
	IsHearingImpaired         *jf.Bool `json:"IsHearingImpaired"`
	Rotation                  *int     `json:"Rotation"`
	Hdr10PlusPresentFlag      *jf.Bool `json:"Hdr10PlusPresentFlag"`
}

const streamCols = `ItemId, StreamIndex, StreamType, Codec, Language, ChannelLayout, Profile, AspectRatio, Path, IsInterlaced, BitRate, Channels, SampleRate, IsDefault, IsForced, IsExternal, Height, Width, AverageFrameRate, RealFrameRate, Level, PixelFormat, BitDepth, IsAnamorphic, RefFrames, CodecTag, Comment, NalLengthSize, IsAvc, Title, TimeBase, CodecTimeBase, ColorPrimaries, ColorSpace, ColorTransfer, DvVersionMajor, DvVersionMinor, DvProfile, DvLevel, RpuPresentFlag, ElPresentFlag, BlPresentFlag, DvBlSignalCompatibilityId, IsHearingImpaired, Rotation, Hdr10PlusPresentFlag`

func optBool(b *bool) any {
	if b == nil {
		return nil
	}
	return b2i(*b)
}

func boolPtr(b *jf.Bool) *bool {
	if b == nil {
		return nil
	}
	v := bool(*b)
	return &v
}

func nullF32(p *float32) any {
	if p == nil {
		return nil
	}
	return float64(*p)
}

// SaveMediaStreams is MediaStreamRepository.SaveMediaStreams: replaces the
// item's streams.
func SaveMediaStreams(itemID string, streams []model.MediaStream) error {
	itemID = NormalizeID(itemID)
	return InTx(func() error {
		if _, err := jf.Exec(`DELETE FROM MediaStreamInfos WHERE ItemId = ?`, itemID); err != nil {
			return err
		}
		ph := strings.TrimSuffix(strings.Repeat("?,", len(strings.Split(streamCols, ", "))), ",")
		for _, s := range streams {
			hi := s.IsHearingImpaired
			if _, err := jf.Exec(`INSERT OR REPLACE INTO MediaStreamInfos (`+streamCols+`) VALUES (`+ph+`)`,
				itemID, s.Index, s.Type.Number(), nullStr(s.Codec), nullStr(s.Language), nullStr(s.ChannelLayout), nullStr(s.Profile),
				nullStr(s.AspectRatio), nullStr(s.Path), b2i(s.IsInterlaced), nullInt(s.BitRate), nullInt(s.Channels), nullInt(s.SampleRate),
				b2i(s.IsDefault), b2i(s.IsForced), b2i(s.IsExternal), nullInt(s.Height), nullInt(s.Width), nullF32(s.AverageFrameRate),
				nullF32(s.RealFrameRate), nullF(s.Level), nullStr(s.PixelFormat), nullInt(s.BitDepth), optBool(s.IsAnamorphic),
				nullInt(s.RefFrames), nullStr(s.CodecTag), nullStr(s.Comment), nullStr(s.NalLengthSize), optBool(s.IsAVC), nullStr(s.Title),
				nullStr(s.TimeBase), nullStr(s.CodecTimeBase), nullStr(s.ColorPrimaries), nullStr(s.ColorSpace), nullStr(s.ColorTransfer),
				nullInt(s.DvVersionMajor), nullInt(s.DvVersionMinor), nullInt(s.DvProfile), nullInt(s.DvLevel), nullInt(s.RpuPresentFlag),
				nullInt(s.ElPresentFlag), nullInt(s.BlPresentFlag), nullInt(s.DvBlSignalCompatibilityId), optBool(&hi), nullInt(s.Rotation),
				optBool(s.Hdr10PlusPresentFlag)); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetMediaStreams is MediaStreamRepository.GetMediaStreams for an item,
// ordered by index.
func GetMediaStreams(itemID string) ([]model.MediaStream, error) {
	var rows []streamRow
	if err := jf.QueryRows(&rows, `SELECT `+streamCols+` FROM MediaStreamInfos WHERE ItemId = ? ORDER BY StreamIndex`, NormalizeID(itemID)); err != nil {
		return nil, err
	}
	out := make([]model.MediaStream, len(rows))
	for i := range rows {
		out[i] = rows[i].toStream()
	}
	return out, nil
}

func (r *streamRow) toStream() model.MediaStream {
	s := model.MediaStream{
		Index: r.StreamIndex, Type: model.MediaStreamTypeFromNumber(r.StreamType), Codec: str(r.Codec), Language: str(r.Language),
		ChannelLayout: str(r.ChannelLayout), Profile: str(r.Profile), AspectRatio: str(r.AspectRatio), Path: str(r.Path),
		IsInterlaced: bool(r.IsInterlaced), BitRate: r.BitRate, Channels: r.Channels, SampleRate: r.SampleRate,
		IsDefault: bool(r.IsDefault), IsForced: bool(r.IsForced), IsExternal: bool(r.IsExternal), Height: r.Height, Width: r.Width,
		AverageFrameRate: r.AverageFrameRate, RealFrameRate: r.RealFrameRate, Level: r.Level, PixelFormat: str(r.PixelFormat),
		BitDepth: r.BitDepth, IsAnamorphic: boolPtr(r.IsAnamorphic), RefFrames: r.RefFrames, CodecTag: str(r.CodecTag),
		Comment: str(r.Comment), NalLengthSize: str(r.NalLengthSize), IsAVC: boolPtr(r.IsAvc), Title: str(r.Title),
		TimeBase: str(r.TimeBase), CodecTimeBase: str(r.CodecTimeBase), ColorPrimaries: str(r.ColorPrimaries),
		ColorSpace: str(r.ColorSpace), ColorTransfer: str(r.ColorTransfer), DvVersionMajor: r.DvVersionMajor,
		DvVersionMinor: r.DvVersionMinor, DvProfile: r.DvProfile, DvLevel: r.DvLevel, RpuPresentFlag: r.RpuPresentFlag,
		ElPresentFlag: r.ElPresentFlag, BlPresentFlag: r.BlPresentFlag, DvBlSignalCompatibilityId: r.DvBlSignalCompatibilityId,
		Rotation: r.Rotation, Hdr10PlusPresentFlag: boolPtr(r.Hdr10PlusPresentFlag),
	}
	if r.IsHearingImpaired != nil {
		s.IsHearingImpaired = bool(*r.IsHearingImpaired)
	}
	return s
}

// SaveAttachments replaces the item's attachments (AttachmentStreamInfos).
func SaveAttachments(itemID string, attachments []model.MediaAttachment) error {
	itemID = NormalizeID(itemID)
	return InTx(func() error {
		if _, err := jf.Exec(`DELETE FROM AttachmentStreamInfos WHERE ItemId = ?`, itemID); err != nil {
			return err
		}
		for _, a := range attachments {
			if _, err := jf.Exec(`INSERT OR REPLACE INTO AttachmentStreamInfos (ItemId, "Index", Codec, CodecTag, Comment, Filename, MimeType) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				itemID, a.Index, nullStr(a.Codec), nullStr(a.CodecTag), nullStr(a.Comment), nullStr(a.FileName), nullStr(a.MimeType)); err != nil {
				return err
			}
		}
		return nil
	})
}

type attachmentRow struct {
	ItemId                                       string
	Index                                        int
	Codec, CodecTag, Comment, Filename, MimeType *string
}

const attachmentCols = `ItemId, "Index" AS "Index", Codec, CodecTag, Comment, Filename, MimeType`

func (r *attachmentRow) toAttachment() model.MediaAttachment {
	return model.MediaAttachment{Index: r.Index, Codec: str(r.Codec), CodecTag: str(r.CodecTag), Comment: str(r.Comment), FileName: str(r.Filename), MimeType: str(r.MimeType)}
}

// GetAttachments returns the item's attachments ordered by index.
func GetAttachments(itemID string) ([]model.MediaAttachment, error) {
	var rows []attachmentRow
	if err := jf.QueryRows(&rows, `SELECT `+attachmentCols+` FROM AttachmentStreamInfos WHERE ItemId = ? ORDER BY "Index"`, NormalizeID(itemID)); err != nil {
		return nil, err
	}
	out := make([]model.MediaAttachment, len(rows))
	for i := range rows {
		out[i] = rows[i].toAttachment()
	}
	return out, nil
}

// SaveChapters is ChapterRepository.SaveChapters: replaces the chapters.
func SaveChapters(itemID string, chapters []model.ChapterInfo) error {
	itemID = NormalizeID(itemID)
	return InTx(func() error {
		if _, err := jf.Exec(`DELETE FROM Chapters WHERE ItemId = ?`, itemID); err != nil {
			return err
		}
		for i, c := range chapters {
			var mod any
			if !c.ImageDateModified.IsZero() {
				mod = c.ImageDateModified.UTC().Format(dbTimeLayout)
			}
			if _, err := jf.Exec(`INSERT INTO Chapters (ItemId, ChapterIndex, StartPositionTicks, Name, ImagePath, ImageDateModified) VALUES (?, ?, ?, ?, ?, ?)`,
				itemID, i, c.StartPositionTicks, nullStr(c.Name), nullStr(c.ImagePath), mod); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetChapters is ChapterRepository.GetChapters (ImageTag filled from the
// item path when the chapter has an image).
func GetChapters(itemID string) ([]model.ChapterInfo, error) {
	var rows []struct {
		StartPositionTicks int64
		Name               *string
		ImagePath          *string
		ImageDateModified  *string
	}
	if err := jf.QueryRows(&rows, `SELECT StartPositionTicks, Name, ImagePath, ImageDateModified FROM Chapters WHERE ItemId = ? ORDER BY ChapterIndex`, NormalizeID(itemID)); err != nil {
		return nil, err
	}
	out := make([]model.ChapterInfo, len(rows))
	for i, r := range rows {
		c := model.ChapterInfo{StartPositionTicks: r.StartPositionTicks, Name: str(r.Name), ImagePath: str(r.ImagePath)}
		if t := parseDBTime(r.ImageDateModified); t != nil {
			c.ImageDateModified = jf.NewTime(*t)
		}
		out[i] = c
	}
	return out, nil
}

// ImageTag is ImageProcessor.GetImageCacheTag(item, image):
// MD5(item.Path + image.DateModified.Ticks).
func ImageTag(it *Item, img ImageInfo) string {
	var ticks int64
	if !img.DateModified.IsZero() {
		ticks = jf.ToTicks(img.DateModified)
	}
	return MD5Guid(it.Path + itoa64(ticks))
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [24]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// ---- people ----

// GetPeople is LibraryManager.GetPeople(item): the item's people in list
// order.
func GetPeople(itemID string) ([]PersonInfo, error) {
	var rows []struct {
		Id         string
		Name       string
		PersonType *string
		Role       *string
		SortOrder  *int
		ListOrder  *int
	}
	if err := jf.QueryRows(&rows, `SELECT p.Id AS Id, p.Name AS Name, p.PersonType AS PersonType, m.Role AS Role, m.SortOrder AS SortOrder, m.ListOrder AS ListOrder
FROM PeopleBaseItemMap m JOIN Peoples p ON p.Id = m.PeopleId WHERE m.ItemId = ? ORDER BY m.ListOrder, p.PersonType, p.Name`, NormalizeID(itemID)); err != nil {
		return nil, err
	}
	out := make([]PersonInfo, len(rows))
	for i, r := range rows {
		out[i] = PersonInfo{ID: r.Id, Name: r.Name, Type: str(r.PersonType), Role: str(r.Role), SortOrder: r.SortOrder, ListOrder: r.ListOrder}
	}
	return out, nil
}

// UpdatePeople is PeopleRepository.UpdatePeople.
func UpdatePeople(itemID string, people []PersonInfo) error {
	return InTx(func() error { return updatePeople(NormalizeID(itemID), people) })
}

func updatePeople(itemID string, people []PersonInfo) error {
	seen := map[string]bool{}
	var list []PersonInfo
	for _, p := range people {
		if p.Type == "" {
			p.Type = "Unknown"
		}
		key := p.Name + "-" + p.Type
		if strings.TrimSpace(p.Name) == "" || seen[key] {
			continue
		}
		seen[key] = true
		list = append(list, p)
	}
	list = slices.DeleteFunc(list, func(p PersonInfo) bool { return p.Type == "Artist" || p.Type == "AlbumArtist" })
	previous, err := GetPeople(itemID)
	if err != nil {
		return err
	}
	if slices.EqualFunc(previous, list, func(a, b PersonInfo) bool {
		return a.Name == b.Name && a.Type == b.Type && a.Role == b.Role &&
			(a.SortOrder == b.SortOrder || a.SortOrder != nil && b.SortOrder != nil && *a.SortOrder == *b.SortOrder)
	}) {
		return nil
	}

	if _, err := jf.Exec(`DELETE FROM PeopleBaseItemMap WHERE ItemId = ?`, itemID); err != nil {
		return err
	}
	order := 0
	for _, p := range list {
		var rows []struct{ Id string }
		if err := jf.QueryRows(&rows, `SELECT Id FROM Peoples WHERE Name = ? AND PersonType = ? LIMIT 1`, p.Name, p.Type); err != nil {
			return err
		}
		pid := ""
		if len(rows) > 0 {
			pid = rows[0].Id
		} else {
			pid = NewID()
			if _, err := jf.Exec(`INSERT INTO Peoples (Id, Name, PersonType) VALUES (?, ?, ?)`, pid, p.Name, p.Type); err != nil {
				return err
			}
		}
		if _, err := jf.Exec(`INSERT OR REPLACE INTO PeopleBaseItemMap (ItemId, PeopleId, Role, SortOrder, ListOrder) VALUES (?, ?, ?, ?, ?)`,
			itemID, pid, p.Role, nullInt(p.SortOrder), order); err != nil {
			return err
		}
		order++
	}
	for _, p := range previous {
		if _, err := jf.Exec(`DELETE FROM Peoples WHERE Id = ? AND NOT EXISTS (SELECT 1 FROM PeopleBaseItemMap m WHERE m.PeopleId = Peoples.Id)`, p.ID); err != nil {
			return err
		}
	}
	return nil
}

type imageRow struct {
	Type, Name   string
	ItemId       string
	Path         string
	DateModified *string
	ImageType    int
	Width        int
	Height       int
	Blurhash     *string
}

func (r imageRow) info() ImageInfo {
	info := ImageInfo{Path: r.Path, Width: r.Width, Height: r.Height, BlurHash: str(r.Blurhash)}
	if r.ImageType >= 0 && r.ImageType < len(model.ImageTypeNames) {
		info.Type = model.ImageTypeNames[r.ImageType]
	}
	if t := parseDBTime(r.DateModified); t != nil {
		info.DateModified = *t
	}
	return info
}

// GetImageItem loads just the fields needed to serve artwork in one query.
func GetImageItem(id string) (*Item, error) {
	var rows []imageRow
	if err := jf.QueryRows(&rows, `SELECT b.Type, b.Name, i.Path, i.DateModified, i.ImageType, i.Width, i.Height
		FROM BaseItemImageInfos i JOIN BaseItems b ON b.Id=i.ItemId WHERE i.ItemId=? ORDER BY i.rowid`, id); err != nil || len(rows) == 0 {
		return nil, err
	}
	it := &Item{ID: id, Kind: KindOf(rows[0].Type), Name: rows[0].Name}
	for _, r := range rows {
		it.Images = append(it.Images, r.info())
	}
	return it, nil
}
