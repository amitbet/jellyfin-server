package library_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

// TVSeriesManager.GetNextUp: series keys come from played episodes, most
// recently played first; seriesId returns the first episode when nothing
// is played; enableResumable, enableRewatching and paging (with and
// without the total count) behave as upstream.
func TestNextUpPaging(t *testing.T) {
	e := setup(t)
	c := e.c
	shows := library.PhysicalFolderID(filepath.Join(e.media, "Shows"))
	var items []*library.Item
	eps := map[string][]*library.Item{}
	for s := 1; s <= 5; s++ {
		name := fmt.Sprintf("Show%d", s)
		path := filepath.Join(e.media, "Shows", name)
		series := &library.Item{ID: library.NewItemID(path, model.KindSeries), Kind: model.KindSeries, Name: name, ParentID: shows, Path: path, IsFolder: true, PresentationUniqueKey: name}
		items = append(items, series)
		for n := 1; n <= 2; n++ {
			p := filepath.Join(path, fmt.Sprintf("S01E%02d.mkv", n))
			ep := &library.Item{ID: library.NewItemID(p, model.KindEpisode), Kind: model.KindEpisode, Name: fmt.Sprintf("%s E%d", name, n), ParentID: series.ID, Path: p,
				IndexNumber: ptr(n), ParentIndexNumber: ptr(1), SeriesID: series.ID, SeriesName: name, SeriesPresentationUniqueKey: name, RunTimeTicks: ptr(int64(26000000000))}
			items = append(items, ep)
			eps[name] = append(eps[name], ep)
		}
	}
	if err := library.SaveItems(items); err != nil {
		t.Fatal(err)
	}
	userID := library.NormalizeID(e.userID)
	nextUp := func(q string) ([]string, int) {
		var res struct {
			Items            []map[string]any
			TotalRecordCount int
		}
		raw := c.json("GET", "/Shows/NextUp?userId="+e.userID+q, nil, 200, nil)
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, it := range res.Items {
			out = append(out, it["Name"].(string))
		}
		return out, res.TotalRecordCount
	}

	got, total := nextUp("")
	eq(t, "nothing played", got, []string{})
	if total != 0 {
		t.Errorf("total %d", total)
	}
	got, _ = nextUp("&seriesId=" + items[0].ID)
	eq(t, "series with nothing played", got, []string{"Show1 E1"})

	// Show1 played longest ago ... Show5 most recently.
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for s := 1; s <= 5; s++ {
		d := base.Add(time.Duration(s) * time.Hour)
		if err := library.MarkPlayed(userID, eps[fmt.Sprintf("Show%d", s)][0], &d, true); err != nil {
			t.Fatal(err)
		}
	}
	got, total = nextUp("")
	eq(t, "all", got, []string{"Show5 E2", "Show4 E2", "Show3 E2", "Show2 E2", "Show1 E2"})
	if total != 5 {
		t.Errorf("total %d", total)
	}
	got, total = nextUp("&startIndex=1&limit=2&enableTotalRecordCount=false")
	eq(t, "page without total", got, []string{"Show4 E2", "Show3 E2"})
	if total != 0 {
		t.Errorf("total without count %d", total)
	}
	got, total = nextUp("&startIndex=3&limit=2")
	eq(t, "page with total", got, []string{"Show2 E2", "Show1 E2"})
	if total != 5 {
		t.Errorf("total %d", total)
	}
	got, _ = nextUp("&nextUpDateCutoff=2025-01-01T03:30:00Z")
	eq(t, "date cutoff", got, []string{"Show5 E2", "Show4 E2"})

	// A started next episode is hidden when enableResumable=false.
	d, err := library.GetUserData(userID, eps["Show5"][1])
	if err != nil {
		t.Fatal(err)
	}
	d.PlaybackPositionTicks = 1000
	if err := library.SaveUserData(userID, eps["Show5"][1], d, "PlaybackProgress"); err != nil {
		t.Fatal(err)
	}
	got, _ = nextUp("&limit=2&enableResumable=false&enableTotalRecordCount=false")
	eq(t, "not resumable", got, []string{"Show4 E2", "Show3 E2"})

	// Rewatching: Show1 is fully watched, then E1 is watched again; the
	// played episode after the most recently played one comes next.
	d6, d7 := base.Add(10*time.Hour), base.Add(11*time.Hour)
	if err := library.MarkPlayed(userID, eps["Show1"][1], &d6, true); err != nil {
		t.Fatal(err)
	}
	if err := library.MarkPlayed(userID, eps["Show1"][0], &d7, true); err != nil {
		t.Fatal(err)
	}
	got, _ = nextUp("&enableRewatching=true&limit=1&enableTotalRecordCount=false")
	eq(t, "rewatching", got, []string{"Show1 E2"})
	got, _ = nextUp("&limit=1&enableTotalRecordCount=false")
	eq(t, "finished series leaves next up", got, []string{"Show5 E2"})
}
