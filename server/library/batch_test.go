package library_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/amitbet/jellyfin-server/server/cmd/devserver/devhost"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

// The agent refuses db.query results over 10,000 rows. With the limit
// scaled down, unpaged /Items, large pages, playlists and the playlist
// folder (visibility filtered in SQL) still return everything, in order.
func TestQueriesStayUnderHostRowLimit(t *testing.T) {
	e := setup(t)
	c := e.c
	oldMax, oldBatch := devhost.MaxQueryRows, library.QueryBatchRows
	devhost.MaxQueryRows, library.QueryBatchRows = 50, 20
	t.Cleanup(func() { devhost.MaxQueryRows, library.QueryBatchRows = oldMax, oldBatch })

	movies := library.PhysicalFolderID(filepath.Join(e.media, "Movies"))
	var items []*library.Item
	var ids []string
	for i := 0; i < 120; i++ {
		p := filepath.Join(e.media, "Movies", fmt.Sprintf("Bulk %03d", i), "m.mkv")
		it := &library.Item{ID: library.NewItemID(p, model.KindMovie), Kind: model.KindMovie, Name: fmt.Sprintf("Bulk %03d", i), ParentID: movies, Path: p, MediaType: model.MediaVideo}
		items = append(items, it)
		ids = append(ids, it.ID)
	}
	for i := 0; i < len(items); i += 40 {
		if err := library.SaveItems(items[i:min(i+40, len(items))]); err != nil {
			t.Fatal(err)
		}
	}
	type result struct {
		Items            []struct{ Name, Id string }
		TotalRecordCount int
	}
	get := func(path string) result {
		var r result
		if err := json.Unmarshal(c.json("GET", path, nil, 200, nil), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := get("/Items?userId=" + e.userID + "&Recursive=true&IncludeItemTypes=Movie&SearchTerm=bulk")
	if len(r.Items) != 120 || r.TotalRecordCount != 120 || r.Items[0].Name != "Bulk 000" || r.Items[119].Name != "Bulk 119" {
		t.Fatalf("unpaged: %d items, total %d", len(r.Items), r.TotalRecordCount)
	}
	r = get("/Items?userId=" + e.userID + "&Recursive=true&IncludeItemTypes=Movie&SearchTerm=bulk&startIndex=30&limit=45")
	if len(r.Items) != 45 || r.TotalRecordCount != 120 || r.Items[0].Name != "Bulk 030" || r.Items[44].Name != "Bulk 074" {
		t.Fatalf("page: %d items, total %d, first %v", len(r.Items), r.TotalRecordCount, r.Items[0])
	}

	// A 120-item playlist in list order (id batches) and sorted (json_each).
	admin, err := jf.GetUser(library.NormalizeID(e.userID))
	if err != nil || admin == nil {
		t.Fatal(err)
	}
	rev := make([]string, len(ids))
	for i, id := range ids {
		rev[len(ids)-1-i] = id
	}
	pl, err := library.CreatePlaylist("Big", rev, admin, model.MediaVideo, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	r = get("/Playlists/" + pl.ID + "/Items?userId=" + e.userID)
	if len(r.Items) != 120 || r.TotalRecordCount != 120 || r.Items[0].Name != "Bulk 119" || r.Items[119].Name != "Bulk 000" {
		t.Fatalf("playlist order: %d items, total %d", len(r.Items), r.TotalRecordCount)
	}
	r = get("/Playlists/" + pl.ID + "/Items?userId=" + e.userID + "&startIndex=25&limit=30")
	if len(r.Items) != 30 || r.TotalRecordCount != 120 || r.Items[0].Name != "Bulk 094" {
		t.Fatalf("playlist page: %d items, total %d, first %v", len(r.Items), r.TotalRecordCount, r.Items)
	}
	r = get("/Items?userId=" + e.userID + "&ParentId=" + pl.ID + "&SortBy=SortName&startIndex=100")
	if len(r.Items) != 20 || r.TotalRecordCount != 120 || r.Items[0].Name != "Bulk 100" {
		t.Fatalf("sorted playlist: %d items, total %d", len(r.Items), r.TotalRecordCount)
	}

	// Another user's private playlist is filtered in SQL, so the page and
	// the total agree.
	other := &jf.User{ID: "0123456789abcdef0123456789abcdef"}
	if _, err := library.CreatePlaylist("Private", ids[:2], other, model.MediaVideo, nil, false); err != nil {
		t.Fatal(err)
	}
	shared, err := library.CreatePlaylist("Shared", ids[:2], other, model.MediaVideo, []model.PlaylistUserPermissions{{UserId: e.userID}}, false)
	if err != nil {
		t.Fatal(err)
	}
	r = get("/Items?userId=" + e.userID + "&ParentId=" + library.PlaylistsFolderID + "&SortBy=SortName")
	names := []string{}
	for _, it := range r.Items {
		names = append(names, it.Name)
	}
	eq(t, "visible playlists", names, []string{"Big", "Shared"})
	if r.TotalRecordCount != 2 {
		t.Errorf("playlist folder total %d", r.TotalRecordCount)
	}
	_ = shared
}
