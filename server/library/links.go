// Port of Jellyfin.Server.Implementations LinkedChildrenService and the
// LinkedChild migration. Keep the guest's normalized text GUIDs.
package library

import (
	"encoding/json"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	// A restart between copying and clearing the JSON replays the same keys.
	jf.AddMigration("1201_linked_children",
		`CREATE TABLE IF NOT EXISTS LinkedChildren (
 ParentId TEXT NOT NULL, ItemId TEXT NOT NULL, Position INTEGER NOT NULL,
 EntryId TEXT NOT NULL, LinkType TEXT NOT NULL, PRIMARY KEY(ParentId,EntryId))`,
		`CREATE INDEX IF NOT EXISTS IX_Links_Position ON LinkedChildren(ParentId,Position)`,
		`CREATE INDEX IF NOT EXISTS IX_Links_Item ON LinkedChildren(ItemId,ParentId)`,
		`INSERT OR IGNORE INTO LinkedChildren(ParentId,ItemId,Position,EntryId,LinkType)
 SELECT b.Id, lower(replace(j.value->>'ItemId','-','')),j.key,
 lower(replace(coalesce(nullif(j.value->>'PlaylistItemId',''),j.value->>'ItemId'),'-','')),
 coalesce(j.value->>'Type','Manual')
 FROM BaseItems b,json_each(b.Data,'$.LinkedChildren') j
 WHERE b.Type IN ('MediaBrowser.Controller.Playlists.Playlist','MediaBrowser.Controller.Entities.Movies.BoxSet')
 AND length(replace(j.value->>'ItemId','-',''))=32`,
		`UPDATE BaseItems SET Data=json_remove(Data,'$.LinkedChildren')
 WHERE Type IN ('MediaBrowser.Controller.Playlists.Playlist','MediaBrowser.Controller.Entities.Movies.BoxSet')
 AND json_type(Data,'$.LinkedChildren')='array'`)
}

// Positions may have gaps after deletion. Resolve the ordinal before shifting
// just the suffix, so appends and deletes don't rewrite existing entries.
func insertLinks(parent string, entries []LinkedChild, pos *int) error {
	if len(entries) == 0 {
		return nil
	}
	var row struct{ N int }
	found := false
	var err error
	if pos != nil {
		found, err = jf.QueryOne(&row, "SELECT Position AS N FROM LinkedChildren WHERE ParentId=? ORDER BY Position LIMIT 1 OFFSET ?", parent, max(0, *pos))
		if err != nil {
			return err
		}
	}
	if found {
		_, err = jf.Exec("UPDATE LinkedChildren SET Position=Position+? WHERE ParentId=? AND Position>=?", len(entries), parent, row.N)
	} else {
		_, err = jf.QueryOne(&row, "SELECT coalesce(max(Position)+1,0) AS N FROM LinkedChildren WHERE ParentId=?", parent)
	}
	if err != nil {
		return err
	}
	for i := 0; i < len(entries); i += 300 {
		raw, err := json.Marshal(entries[i:min(i+300, len(entries))])
		if err != nil {
			return err
		}
		if _, err = jf.Exec(`INSERT OR IGNORE INTO LinkedChildren(ParentId,ItemId,Position,EntryId,LinkType)
 SELECT ?,value->>'ItemId',?+key,coalesce(value->>'PlaylistItemId',value->>'ItemId'),'Manual' FROM json_each(?)`, parent, row.N+i, string(raw)); err != nil {
			return err
		}
	}
	return nil
}

func saveWithLinks(it *Item, entries []LinkedChild, replace bool) error {
	return InTx(func() error {
		if err := SaveItem(it); err != nil {
			return err
		}
		if !replace {
			return nil
		}
		if _, err := jf.Exec("DELETE FROM LinkedChildren WHERE ParentId=?", it.ID); err != nil {
			return err
		}
		return insertLinks(it.ID, entries, nil)
	})
}

func editLinks(parent string, fn func() error) error {
	return InTx(func() error {
		if err := fn(); err != nil {
			return err
		}
		_, err := jf.Exec("UPDATE BaseItems SET DateLastSaved=? WHERE Id=?", nowUTC().Format(dbTimeLayout), parent)
		return err
	})
}

func removeLinks(parent string, ids []string) error {
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return editLinks(parent, func() error {
		_, err := jf.Exec("DELETE FROM LinkedChildren WHERE ParentId=? AND EntryId IN (SELECT value FROM json_each(?))", parent, string(raw))
		return err
	})
}

func moveLink(parent, entry string, index int) error {
	return editLinks(parent, func() error {
		var old struct {
			EntryId, ItemId string
			Position        int
		}
		ok, err := jf.QueryOne(&old, `SELECT EntryId,ItemId,Position FROM LinkedChildren WHERE ParentId=? AND (EntryId=? OR ItemId=?) ORDER BY EntryId=? DESC,Position LIMIT 1`, parent, entry, entry, entry)
		if err != nil || !ok {
			return err
		}
		if _, err = jf.Exec("DELETE FROM LinkedChildren WHERE ParentId=? AND EntryId=?", parent, old.EntryId); err != nil {
			return err
		}
		return insertLinks(parent, []LinkedChild{{ItemId: old.ItemId, PlaylistItemId: old.EntryId}}, &index)
	})
}

type member struct{ ItemId, EntryId string }

func linkedPage(folder *Item, q *model.InternalItemsQuery, u *jf.User) ([]*Item, []string, int, error) {
	sub := *q
	sub.Recursive = false
	sub.IncludeVersions = true // Membership refers to a specific file, even after regrouping.
	sub.ParentId = ""
	sub.GroupByPresentationUniqueKey = false
	sub.GroupBySeriesPresentationUniqueKey = false
	SetUser(&sub, u)
	prepareFilterQuery(&sub)
	b := &sqlb{}
	b.add("l.ParentId=?", folder.ID)
	translateQuery(&sub, b)
	if u != nil {
		p := playlistVisibleSQL(u)
		b.conds = append(b.conds, p.conds...)
		b.args = append(b.args, p.args...)
	}
	tail := " FROM LinkedChildren l JOIN BaseItems b ON b.Id=l.ItemId WHERE " + b.where()
	order := " ORDER BY l.Position"
	var orderArgs []any
	if len(q.OrderBy) > 0 {
		order, orderArgs = applyOrder(&sub)
		order += ", l.Position"
	}
	// Restricted accounts need standalone checks on ancestors before paging.
	fast := u == nil || u.Policy.EnableAllFolders && len(u.Policy.BlockedMediaFolders) == 0 && u.Policy.MaxParentalRating == nil && len(u.Policy.AllowedTags)+len(u.Policy.BlockedTags)+len(u.Policy.BlockUnratedItems) == 0
	start, limit := pageBounds(q)
	var count struct{ N int }
	if fast {
		if _, err := jf.QueryOne(&count, "SELECT count(*) AS N"+tail, b.args...); err != nil {
			return nil, nil, 0, err
		}
	} else {
		sub.StartIndex = nil
		sub.Limit = nil
	}
	var page []*Item
	var keys []string
	var loadErr error
	vis := NewVisibility(u)
	err := batchedRows(&sub, "SELECT l.ItemId,l.EntryId"+tail+order, append(b.args, orderArgs...), func(rows []member) bool {
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.ItemId
		}
		items, err := GetItems(ids)
		if err != nil {
			loadErr = err
			return false
		}
		byID := map[string]*Item{}
		for _, it := range items {
			byID[it.ID] = it
		}
		for _, r := range rows {
			it := byID[r.ItemId]
			if it == nil || !vis.Visible(it) {
				if fast {
					count.N--
				}
				continue
			}
			if !fast {
				count.N++
				if count.N <= start || limit >= 0 && len(page) >= limit {
					continue
				}
			}
			page = append(page, it)
			keys = append(keys, r.EntryId)
		}
		return true
	})
	if err != nil {
		return nil, nil, 0, err
	}
	return page, keys, count.N, loadErr
}
