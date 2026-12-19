package library_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"

	_ "github.com/amitbet/jellyfin-server/server/api"
	"github.com/amitbet/jellyfin-server/server/cmd/devserver/devhost"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

var update = flag.Bool("update", false, "rewrite golden files")

type client struct {
	t     *testing.T
	base  string
	token string
}

func (c *client) do(method, path string, body any) (int, []byte) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	h := `MediaBrowser Client="Jellyfin Web", Device="Firefox", DeviceId="dev-lib", Version="10.11.11"`
	if c.token != "" {
		h += `, Token="` + c.token + `"`
	}
	req.Header.Set("Authorization", h)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func (c *client) json(method, path string, body any, want int, out any) []byte {
	c.t.Helper()
	code, data := c.do(method, path, body)
	if code != want {
		c.t.Fatalf("%s %s: status %d, want %d: %s", method, path, code, want, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("%s %s: %v: %s", method, path, err, data)
		}
	}
	return data
}

type env struct {
	c      *client
	userID string
	media  string
	ids    map[string]string
}

func ptr[T any](v T) *T { return &v }

func date(s string) *time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return &t
}

// setup starts a dev host with a signed-in admin, a Movies, a Shows and a
// Music library and a small catalog saved through the store API.
func setup(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	media := filepath.Join(dir, "media")
	for _, d := range []string{"Movies", "Shows", "Music"} {
		_ = os.MkdirAll(filepath.Join(media, d), 0o755)
	}
	host, err := devhost.New(filepath.Join(dir, "data"), []string{media})
	if err != nil {
		t.Fatal(err)
	}
	wasmserver.TestHost = host.Call
	t.Cleanup(func() { wasmserver.TestHost = nil })
	wasmserver.Serve(&wasmserver.Server{Handle: jf.Handle, OnStart: jf.OnStart, OnJob: jf.OnJob})
	srv := &devhost.Server{Host: host, WSPaths: jf.WebSocketPaths}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	c := &client{t: t, base: ts.URL}
	c.json("POST", "/Startup/Configuration", map[string]string{"UICulture": "en-US", "MetadataCountryCode": "US", "PreferredMetadataLanguage": "en"}, 204, nil)
	c.json("POST", "/Startup/User", map[string]string{"Name": "admin", "Password": "pw"}, 204, nil)
	c.json("POST", "/Startup/Complete", nil, 204, nil)
	var auth struct {
		AccessToken string
		User        struct{ Id string }
	}
	c.json("POST", "/Users/AuthenticateByName", map[string]string{"Username": "admin", "Pw": "pw"}, 200, &auth)
	c.token = auth.AccessToken
	e := &env{c: c, userID: auth.User.Id, media: media, ids: map[string]string{}}

	for _, lib := range []struct{ name, ct, dir string }{{"Movies", "movies", "Movies"}, {"Shows", "tvshows", "Shows"}, {"Music", "music", "Music"}} {
		c.json("POST", "/Library/VirtualFolders?name="+lib.name+"&collectionType="+lib.ct+"&paths="+filepath.Join(media, lib.dir), map[string]any{"LibraryOptions": map[string]any{}}, 204, nil)
	}
	e.seed(t)
	return e
}

func (e *env) seed(t *testing.T) {
	movies := library.PhysicalFolderID(filepath.Join(e.media, "Movies"))
	shows := library.PhysicalFolderID(filepath.Join(e.media, "Shows"))
	music := library.PhysicalFolderID(filepath.Join(e.media, "Music"))
	mod := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	mk := func(key, kind, name, parent string, f func(*library.Item)) *library.Item {
		path := filepath.Join(e.media, key)
		it := &library.Item{ID: library.NewItemID(path, kind), Kind: kind, Name: name, ParentID: parent, Path: path, IsFolder: library.IsFolderKind(kind),
			DateCreated: &mod, DateModified: &mod}
		if f != nil {
			f(it)
		}
		e.ids[key] = it.ID
		return it
	}
	items := []*library.Item{
		mk("Movies/Alien (1979)/Alien.mkv", model.KindMovie, "Alien", movies, func(it *library.Item) {
			it.ProductionYear, it.PremiereDate, it.OfficialRating = ptr(1979), date("1979-05-25"), "R"
			it.Genres, it.Studios, it.Tags = []string{"Horror", "Science Fiction"}, []string{"20th Century Fox"}, []string{"classic"}
			it.CommunityRating, it.RunTimeTicks = ptr(8.5), ptr(int64(70000000000))
			it.ProviderIDs = map[string]string{"Imdb": "tt0078748", "Tmdb": "348"}
			it.Width, it.Height = ptr(1920), ptr(1080)
			it.Overview = "In space no one can hear you scream."
			it.Images = []library.ImageInfo{{Path: "/m/alien/poster.jpg", Type: "Primary", DateModified: mod, Width: 1000, Height: 1500, BlurHash: "LEHV6nWB2yk8"}, {Path: "/m/alien/fanart.jpg", Type: "Backdrop", DateModified: mod}}
			it.People = []library.PersonInfo{{Name: "Ridley Scott", Type: "Director"}, {Name: "Sigourney Weaver", Type: "Actor", Role: "Ripley"}}
			it.Data.Container = "mkv"
		}),
		mk("Movies/Blade Runner (1982)/br.mkv", model.KindMovie, "Blade Runner", movies, func(it *library.Item) {
			it.ProductionYear, it.OfficialRating = ptr(1982), "R"
			it.Genres = []string{"Science Fiction"}
			it.CommunityRating, it.RunTimeTicks = ptr(8.1), ptr(int64(70000000000))
			it.People = []library.PersonInfo{{Name: "Ridley Scott", Type: "Director"}}
		}),
		mk("Movies/Cars (2006)/cars.mp4", model.KindMovie, "Cars", movies, func(it *library.Item) {
			it.ProductionYear, it.OfficialRating = ptr(2006), "G"
			it.Genres = []string{"Animation", "Family"}
			it.CommunityRating, it.RunTimeTicks = ptr(7.2), ptr(int64(70000000000))
			it.Width, it.Height = ptr(3840), ptr(2160)
		}),
		mk("Movies/The Thing (1982)/thing.mkv", model.KindMovie, "The Thing", movies, func(it *library.Item) {
			it.ProductionYear, it.OfficialRating = ptr(1982), "R"
			it.Genres = []string{"Horror"}
			it.RunTimeTicks = ptr(int64(65000000000))
		}),
	}
	series := mk("Shows/Firefly", model.KindSeries, "Firefly", shows, func(it *library.Item) {
		it.ProductionYear, it.OfficialRating, it.Genres = ptr(2002), "TV-14", []string{"Science Fiction", "Western"}
		it.Data.Status, it.Data.AirDays, it.Data.AirTime = "Ended", []string{"Friday"}, "20:00"
		it.Images = []library.ImageInfo{{Path: "/s/firefly/poster.jpg", Type: "Primary", DateModified: mod, Width: 680, Height: 1000}, {Path: "/s/firefly/logo.png", Type: "Logo", DateModified: mod}, {Path: "/s/firefly/fanart.jpg", Type: "Backdrop", DateModified: mod}}
	})
	series.PresentationUniqueKey = "firefly"
	season := mk("Shows/Firefly/Season 1", model.KindSeason, "Season 1", series.ID, func(it *library.Item) {
		it.IndexNumber, it.SeriesID, it.SeriesName, it.SeriesPresentationUniqueKey = ptr(1), series.ID, "Firefly", "firefly"
	})
	items = append(items, series, season)
	for i, name := range []string{"Serenity", "The Train Job", "Bushwhacked"} {
		n := i + 1
		items = append(items, mk(fmt.Sprintf("Shows/Firefly/Season 1/S01E%02d.mkv", n), model.KindEpisode, name, season.ID, func(it *library.Item) {
			it.IndexNumber, it.ParentIndexNumber = ptr(n), ptr(1)
			it.SeriesID, it.SeriesName, it.SeasonID, it.SeasonName, it.SeriesPresentationUniqueKey = series.ID, "Firefly", season.ID, "Season 1", "firefly"
			it.RunTimeTicks = ptr(int64(26000000000))
			it.PremiereDate = date(fmt.Sprintf("2002-09-%02d", 20+n))
		}))
	}
	album := mk("Music/Pink Floyd/The Wall", model.KindMusicAlbum, "The Wall", music, func(it *library.Item) {
		it.ProductionYear, it.Genres = ptr(1979), []string{"Rock"}
		it.Artists, it.AlbumArtists = []string{"Pink Floyd"}, []string{"Pink Floyd"}
		it.Images = []library.ImageInfo{{Path: "/a/wall.jpg", Type: "Primary", DateModified: mod, Width: 500, Height: 500}}
	})
	items = append(items, album, mk("Music/Pink Floyd/The Wall/01.flac", model.KindAudio, "In the Flesh?", album.ID, func(it *library.Item) {
		it.IndexNumber, it.ParentIndexNumber, it.Album = ptr(1), ptr(1), "The Wall"
		it.Artists, it.AlbumArtists, it.Genres = []string{"Pink Floyd"}, []string{"Pink Floyd"}, []string{"Rock"}
		it.RunTimeTicks = ptr(int64(1990000000))
	}))
	if err := library.SaveItems(items); err != nil {
		t.Fatal(err)
	}
	if _, err := library.ValidateItemsByName(1000); err != nil {
		t.Fatal(err)
	}
}

// normalize replaces volatile values (ids, tags, dates, server id) so
// golden files are stable.
func normalize(t *testing.T, data []byte, e *env) string {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for k, id := range e.ids {
		names[id] = "<id:" + k + ">"
	}
	names[e.userID] = "<user>"
	names[jf.SystemID()] = "<server>"
	hex := regexp.MustCompile(`^[0-9a-f]{32}$`)
	dashed := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	var walk func(any) any
	walk = func(x any) any {
		switch t := x.(type) {
		case map[string]any:
			out := map[string]any{}
			for k, val := range t {
				nk := k
				if n, ok := names[k]; ok {
					nk = n
				} else if hex.MatchString(k) {
					nk = "<hex>"
				}
				out[nk] = walk(val)
			}
			return out
		case []any:
			for i := range t {
				t[i] = walk(t[i])
			}
			return t
		case string:
			if n, ok := names[t]; ok {
				return n
			}
			if hex.MatchString(t) {
				return "<hex>"
			}
			if dashed.MatchString(t) {
				if n, ok := names[strings.ReplaceAll(t, "-", "")]; ok {
					return n
				}
				return "<dashed>"
			}
			if strings.HasPrefix(t, e.media) {
				return "<media>" + strings.TrimPrefix(t, e.media)
			}
			if len(t) == 28 && strings.HasSuffix(t, "Z") && t[4] == '-' {
				return "<date>"
			}
			return t
		}
		return x
	}
	b, _ := json.MarshalIndent(walk(v), "", "  ")
	return string(b) + "\n"
}

func golden(t *testing.T, name string, got string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name+".json")
	if *update {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden %s (run go test -update): %v", path, err)
	}
	if string(want) != got {
		t.Errorf("%s differs from golden:\n%s", name, got)
	}
}

func names(t *testing.T, data []byte) []string {
	var res struct {
		Items            []struct{ Name string }
		TotalRecordCount int
	}
	if err := json.Unmarshal(data, &res); err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, it := range res.Items {
		out = append(out, it.Name)
	}
	return out
}

func eq(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

func TestDtoGoldens(t *testing.T) {
	e := setup(t)
	c := e.c
	var views struct{ Items []map[string]any }
	data := c.json("GET", "/UserViews?userId="+e.userID, nil, 200, &views)
	var cf, music string
	for _, v := range views.Items {
		if v["Name"] == "Movies" {
			cf = v["Id"].(string)
			if v["CollectionType"] != "movies" || v["Type"] != "CollectionFolder" {
				t.Fatalf("movies view %v", v)
			}
		}
		if v["Name"] == "Music" {
			music = v["Id"].(string)
		}
	}
	if cf == "" || music == "" {
		t.Fatalf("views: %s", data)
	}
	e.ids["view:Movies"] = cf
	e.ids["view:Music"] = music
	var cfDto map[string]any
	raw := c.json("GET", "/Items/"+cf, nil, 200, &cfDto)
	golden(t, "collectionfolder", normalize(t, raw, e))

	for _, g := range []struct{ name, key string }{
		{"movie", "Movies/Alien (1979)/Alien.mkv"},
		{"series", "Shows/Firefly"},
		{"season", "Shows/Firefly/Season 1"},
		{"episode", "Shows/Firefly/Season 1/S01E01.mkv"},
		{"musicalbum", "Music/Pink Floyd/The Wall"},
		{"audio", "Music/Pink Floyd/The Wall/01.flac"},
	} {
		raw := c.json("GET", "/Users/"+e.userID+"/Items/"+e.ids[g.key], nil, 200, nil)
		golden(t, g.name, normalize(t, raw, e))
	}
	// a list page as jellyfin-web asks for it
	raw = c.json("GET", "/Items?ParentId="+cf+"&IncludeItemTypes=Movie&Recursive=true&SortBy=SortName&SortOrder=Ascending&Fields=PrimaryImageAspectRatio,MediaSourceCount&ImageTypeLimit=1&EnableImageTypes=Primary,Backdrop,Banner,Thumb&StartIndex=0&Limit=2&userId="+e.userID, nil, 200, nil)
	golden(t, "items_page", normalize(t, raw, e))

	raw = c.json("GET", "/UserViews?userId="+e.userID, nil, 200, nil)
	golden(t, "userviews", normalize(t, raw, e))
}

func TestStreamLanguageFilters(t *testing.T) {
	e := setup(t)
	for _, path := range []string{"Movies/Alien (1979)/Alien.mkv", "Shows/Firefly/Season 1/S01E01.mkv"} {
		if err := library.SaveMediaStreams(e.ids[path], []model.MediaStream{{Type: model.StreamAudio, Language: "eng"}, {Index: 1, Type: model.StreamSubtitle}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"Movie", "Series"} {
		var f model.QueryFilters
		e.c.json("GET", "/Items/Filters2?includeItemTypes="+kind, nil, 200, &f)
		if len(f.AudioLanguages) != 1 || f.AudioLanguages[0].Value != "eng" || len(f.SubtitleLanguages) != 1 || f.SubtitleLanguages[0].Value != "und" {
			t.Fatalf("%s filters: %+v", kind, f)
		}
		if kind == "Movie" {
			eq(t, "tags", f.Tags, []string{"classic"})
		}
	}
	items := func(filter string) []string {
		return names(t, e.c.json("GET", "/Items?recursive=true&includeItemTypes=Movie,Series&sortBy=SortName&"+filter, nil, 200, nil))
	}
	eq(t, "languages", items("audioLanguages=spa,eng&subtitleLanguages=und&hasSubtitles=true"), []string{"Alien", "Firefly"})
	eq(t, "wrong type", items("subtitleLanguages=eng"), []string{})
	eq(t, "no subtitles takes priority", items("subtitleLanguages=eng&hasSubtitles=false"), []string{"Blade Runner", "Cars", "The Thing"})
}

func TestQueries(t *testing.T) {
	e := setup(t)
	c := e.c
	base := "/Items?Recursive=true&IncludeItemTypes=Movie&userId=" + e.userID
	eq(t, "sort name", names(t, c.json("GET", base+"&SortBy=SortName", nil, 200, nil)), []string{"Alien", "Blade Runner", "Cars", "The Thing"})
	eq(t, "sort desc", names(t, c.json("GET", base+"&SortBy=SortName&SortOrder=Descending", nil, 200, nil)), []string{"The Thing", "Cars", "Blade Runner", "Alien"})
	eq(t, "rating", names(t, c.json("GET", base+"&SortBy=CommunityRating,SortName&SortOrder=Descending", nil, 200, nil)), []string{"Alien", "Blade Runner", "Cars", "The Thing"})
	eq(t, "year then name", names(t, c.json("GET", base+"&SortBy=ProductionYear,SortName&SortOrder=Ascending", nil, 200, nil)), []string{"Alien", "Blade Runner", "The Thing", "Cars"})
	var page struct {
		Items            []struct{ Name string }
		TotalRecordCount int
		StartIndex       int
	}
	c.json("GET", base+"&SortBy=SortName&StartIndex=1&Limit=2", nil, 200, &page)
	if page.TotalRecordCount != 4 || page.StartIndex != 1 || len(page.Items) != 2 || page.Items[0].Name != "Blade Runner" {
		t.Errorf("paging: %+v", page)
	}
	eq(t, "genres", names(t, c.json("GET", base+"&Genres=Horror&SortBy=SortName", nil, 200, nil)), []string{"Alien", "The Thing"})
	eq(t, "genres or", names(t, c.json("GET", base+"&Genres=Horror|Animation&SortBy=SortName", nil, 200, nil)), []string{"Alien", "Cars", "The Thing"})
	eq(t, "years", names(t, c.json("GET", base+"&Years=1982&SortBy=SortName", nil, 200, nil)), []string{"Blade Runner", "The Thing"})
	eq(t, "rating filter", names(t, c.json("GET", base+"&OfficialRatings=G", nil, 200, nil)), []string{"Cars"})
	eq(t, "name starts", names(t, c.json("GET", base+"&NameStartsWith=b", nil, 200, nil)), []string{"Blade Runner"})
	eq(t, "name less than", names(t, c.json("GET", base+"&NameLessThan=b&SortBy=SortName", nil, 200, nil)), []string{"Alien"})
	eq(t, "search", names(t, c.json("GET", base+"&SearchTerm=thing", nil, 200, nil)), []string{"The Thing"})
	eq(t, "min rating", names(t, c.json("GET", base+"&MinCommunityRating=8&SortBy=SortName", nil, 200, nil)), []string{"Alien", "Blade Runner"})
	eq(t, "4k", names(t, c.json("GET", base+"&Is4K=true", nil, 200, nil)), []string{"Cars"})
	eq(t, "hd", names(t, c.json("GET", base+"&IsHD=true", nil, 200, nil)), []string{"Alien"})
	eq(t, "imdb", names(t, c.json("GET", base+"&HasImdbId=true", nil, 200, nil)), []string{"Alien"})
	eq(t, "studios", names(t, c.json("GET", base+"&Studios=20th%20Century%20Fox", nil, 200, nil)), []string{"Alien"})
	eq(t, "tags", names(t, c.json("GET", base+"&Tags=classic", nil, 200, nil)), []string{"Alien"})
	eq(t, "image types", names(t, c.json("GET", base+"&ImageTypes=Backdrop", nil, 200, nil)), []string{"Alien"})
	director := library.ByNameID(model.KindPerson, "Ridley Scott")
	eq(t, "person ids", names(t, c.json("GET", base+"&PersonIds="+director+"&SortBy=SortName", nil, 200, nil)), []string{"Alien", "Blade Runner"})
	eq(t, "person", names(t, c.json("GET", base+"&Person=Sigourney%20Weaver", nil, 200, nil)), []string{"Alien"})
	eq(t, "exclude", names(t, c.json("GET", base+"&ExcludeItemIds="+e.ids["Movies/Alien (1979)/Alien.mkv"]+"&SortBy=SortName", nil, 200, nil)), []string{"Blade Runner", "Cars", "The Thing"})
	eq(t, "ids order", names(t, c.json("GET", "/Items?userId="+e.userID+"&Ids="+e.ids["Movies/Cars (2006)/cars.mp4"]+","+e.ids["Movies/Alien (1979)/Alien.mkv"], nil, 200, nil)), []string{"Cars", "Alien"})
	eq(t, "series status", names(t, c.json("GET", "/Items?Recursive=true&IncludeItemTypes=Series&SeriesStatus=Ended&userId="+e.userID, nil, 200, nil)), []string{"Firefly"})
	eq(t, "series status none", names(t, c.json("GET", "/Items?Recursive=true&IncludeItemTypes=Series&SeriesStatus=Continuing&userId="+e.userID, nil, 200, nil)), []string{})
	genre := library.ByNameID(model.KindGenre, "Horror")
	eq(t, "genre ids", names(t, c.json("GET", base+"&GenreIds="+genre+"&SortBy=SortName", nil, 200, nil)), []string{"Alien", "The Thing"})
	artist := library.ByNameID(model.KindMusicArtist, "Pink Floyd")
	eq(t, "artist ids", names(t, c.json("GET", "/Items?Recursive=true&IncludeItemTypes=Audio&ArtistIds="+artist+"&userId="+e.userID, nil, 200, nil)), []string{"In the Flesh?"})
	eq(t, "album ids", names(t, c.json("GET", "/Items?Recursive=true&IncludeItemTypes=Audio&AlbumIds="+e.ids["Music/Pink Floyd/The Wall"]+"&userId="+e.userID, nil, 200, nil)), []string{"In the Flesh?"})

	// direct children of a season and the series
	eq(t, "season children", names(t, c.json("GET", "/Items?ParentId="+e.ids["Shows/Firefly/Season 1"]+"&userId="+e.userID, nil, 200, nil)), []string{"Serenity", "The Train Job", "Bushwhacked"})
	eq(t, "series children", names(t, c.json("GET", "/Items?ParentId="+e.ids["Shows/Firefly"]+"&userId="+e.userID, nil, 200, nil)), []string{"Season 1"})

	// user data filters
	alien := e.ids["Movies/Alien (1979)/Alien.mkv"]
	var ud map[string]any
	c.json("POST", "/UserFavoriteItems/"+alien, nil, 200, &ud)
	if ud["IsFavorite"] != true {
		t.Fatalf("favorite: %v", ud)
	}
	eq(t, "favorites", names(t, c.json("GET", base+"&Filters=IsFavorite", nil, 200, nil)), []string{"Alien"})
	eq(t, "not favorite", names(t, c.json("GET", base+"&IsFavorite=false&SortBy=SortName", nil, 200, nil)), []string{"Blade Runner", "Cars", "The Thing"})
	c.json("POST", "/UserPlayedItems/"+e.ids["Movies/Cars (2006)/cars.mp4"], nil, 200, &ud)
	if ud["Played"] != true || ud["PlayCount"].(float64) != 1 {
		t.Fatalf("played: %v", ud)
	}
	eq(t, "played", names(t, c.json("GET", base+"&Filters=IsPlayed", nil, 200, nil)), []string{"Cars"})
	eq(t, "unplayed", names(t, c.json("GET", base+"&Filters=IsUnplayed&SortBy=SortName", nil, 200, nil)), []string{"Alien", "Blade Runner", "The Thing"})
	eq(t, "date played", names(t, c.json("GET", base+"&SortBy=DatePlayed,SortName&SortOrder=Descending&Limit=1", nil, 200, nil)), []string{"Cars"})

	// counts
	var counts model.ItemCounts
	c.json("GET", "/Items/Counts?userId="+e.userID, nil, 200, &counts)
	if counts.MovieCount != 4 || counts.EpisodeCount != 3 || counts.SeriesCount != 1 || counts.SongCount != 1 || counts.AlbumCount != 1 {
		t.Errorf("counts %+v", counts)
	}

	// items by name
	eq(t, "genres endpoint", names(t, c.json("GET", "/Genres?ParentId="+library.CollectionFolderID("Movies")+"&SortBy=SortName&userId="+e.userID, nil, 200, nil)), []string{"Animation", "Family", "Horror", "Science Fiction"})
	eq(t, "music genres", names(t, c.json("GET", "/MusicGenres?userId="+e.userID, nil, 200, nil)), []string{"Rock"})
	eq(t, "studios endpoint", names(t, c.json("GET", "/Studios?userId="+e.userID, nil, 200, nil)), []string{"20th Century Fox"})
	eq(t, "album artists", names(t, c.json("GET", "/Artists/AlbumArtists?userId="+e.userID, nil, 200, nil)), []string{"Pink Floyd"})
	eq(t, "people page", names(t, c.json("GET", "/Persons?parentId="+library.CollectionFolderID("Movies")+"&startIndex=1&limit=1", nil, 200, nil)), []string{"Sigourney Weaver"})
	eq(t, "persons", names(t, c.json("GET", "/Persons?userId="+e.userID, nil, 200, nil)), []string{"Ridley Scott", "Sigourney Weaver"})
	eq(t, "years", names(t, c.json("GET", "/Years?IncludeItemTypes=Movie&SortBy=SortName&userId="+e.userID, nil, 200, nil)), []string{"1979", "1982", "2006"})
	var filters model.QueryFiltersLegacy
	c.json("GET", "/Items/Filters?ParentId="+library.CollectionFolderID("Movies")+"&IncludeItemTypes=Movie&userId="+e.userID, nil, 200, &filters)
	if fmt.Sprint(filters.Years) != "[1979 1982 2006]" || strings.Join(filters.Genres, ",") != "Animation,Family,Horror,Science Fiction" || strings.Join(filters.OfficialRatings, ",") != "G,R" {
		t.Errorf("filters %+v", filters)
	}
	var hints model.SearchHintResult
	c.json("GET", "/Search/Hints?searchTerm=fire&userId="+e.userID, nil, 200, &hints)
	if hints.TotalRecordCount != 1 || hints.SearchHints[0].Name != "Firefly" {
		t.Errorf("search hints %+v", hints)
	}
}

func TestTvAndPlaystate(t *testing.T) {
	e := setup(t)
	c := e.c
	series := e.ids["Shows/Firefly"]
	eq(t, "episodes", names(t, c.json("GET", "/Shows/"+series+"/Episodes?userId="+e.userID, nil, 200, nil)), []string{"Serenity", "The Train Job", "Bushwhacked"})
	eq(t, "seasons", names(t, c.json("GET", "/Shows/"+series+"/Seasons?userId="+e.userID, nil, 200, nil)), []string{"Season 1"})
	eq(t, "next up empty", names(t, c.json("GET", "/Shows/NextUp?userId="+e.userID, nil, 200, nil)), []string{})

	ep1 := e.ids["Shows/Firefly/Season 1/S01E01.mkv"]
	ep2 := e.ids["Shows/Firefly/Season 1/S01E02.mkv"]
	c.json("POST", "/Sessions/Playing", map[string]any{"ItemId": ep1, "PositionTicks": 0, "PlayMethod": "DirectPlay"}, 204, nil)
	var sessions []map[string]any
	c.json("GET", "/Sessions", nil, 200, &sessions)
	playing := false
	for _, s := range sessions {
		if np, ok := s["NowPlayingItem"].(map[string]any); ok && np["Id"] == ep1 {
			playing = true
		}
	}
	if !playing {
		t.Errorf("session has no NowPlayingItem: %v", sessions)
	}
	// 10 minutes into a 43-minute episode: resumable
	c.json("POST", "/Sessions/Playing/Progress", map[string]any{"ItemId": ep1, "PositionTicks": int64(6000000000), "PlayMethod": "DirectPlay"}, 204, nil)
	var ud model.UserItemDataDto
	c.json("GET", "/UserItems/"+ep1+"/UserData", nil, 200, &ud)
	if ud.PlaybackPositionTicks != 6000000000 || ud.Played {
		t.Errorf("progress user data %+v", ud)
	}
	eq(t, "resume", names(t, c.json("GET", "/UserItems/Resume?userId="+e.userID, nil, 200, nil)), []string{"Serenity"})
	// stop near the end: played, position reset
	c.json("POST", "/Sessions/Playing/Stopped", map[string]any{"ItemId": ep1, "PositionTicks": int64(25900000000)}, 204, nil)
	c.json("GET", "/UserItems/"+ep1+"/UserData", nil, 200, &ud)
	if ud.PlaybackPositionTicks != 0 || !ud.Played || ud.PlayCount != 1 || ud.LastPlayedDate == nil {
		t.Errorf("stopped user data %+v", ud)
	}
	sessions = nil
	c.json("GET", "/Sessions", nil, 200, &sessions)
	for _, s := range sessions {
		if _, ok := s["NowPlayingItem"]; ok {
			t.Errorf("NowPlayingItem not cleared: %v", s)
		}
	}
	eq(t, "resume after stop", names(t, c.json("GET", "/UserItems/Resume?userId="+e.userID, nil, 200, nil)), []string{})
	eq(t, "next up", names(t, c.json("GET", "/Shows/NextUp?userId="+e.userID, nil, 200, nil)), []string{"The Train Job"})
	_ = ep2
	// series user data rolls up from episodes
	var seriesDto model.BaseItemDto
	c.json("GET", "/Items/"+series+"?userId="+e.userID, nil, 200, &seriesDto)
	if seriesDto.UserData == nil || seriesDto.UserData.UnplayedItemCount == nil || *seriesDto.UserData.UnplayedItemCount != 2 {
		t.Errorf("series user data %+v", seriesDto.UserData)
	}
	// mark the season played: all episodes played, series counts as played
	c.json("POST", "/UserPlayedItems/"+e.ids["Shows/Firefly/Season 1"], nil, 200, nil)
	eq(t, "played series", names(t, c.json("GET", "/Items?Recursive=true&IncludeItemTypes=Series&IsPlayed=true&userId="+e.userID, nil, 200, nil)), []string{"Firefly"})
	c.json("DELETE", "/UserPlayedItems/"+series, nil, 200, nil)
	eq(t, "unplayed series", names(t, c.json("GET", "/Items?Recursive=true&IncludeItemTypes=Series&IsPlayed=false&userId="+e.userID, nil, 200, nil)), []string{"Firefly"})

	// latest groups episodes under their series
	var latest []map[string]any
	c.json("GET", "/Items/Latest?ParentId="+library.CollectionFolderID("Shows")+"&userId="+e.userID, nil, 200, &latest)
	if len(latest) != 1 || latest[0]["Name"] != "Firefly" || latest[0]["ChildCount"].(float64) != 3 {
		t.Errorf("latest %v", latest)
	}
}

func TestLibraryStructureAndCollections(t *testing.T) {
	e := setup(t)
	c := e.c
	var vfs []model.VirtualFolderInfo
	c.json("GET", "/Library/VirtualFolders", nil, 200, &vfs)
	got := []string{}
	for _, v := range vfs {
		got = append(got, v.Name+":"+*v.CollectionType)
	}
	sort.Strings(got)
	eq(t, "virtual folders", got, []string{"Movies:movies", "Music:music", "Shows:tvshows"})
	c.json("POST", "/Library/VirtualFolders/Name?name=Music&newName=Tunes", nil, 204, nil)
	c.json("DELETE", "/Library/VirtualFolders?name=Tunes", nil, 204, nil)
	c.json("GET", "/Library/VirtualFolders", nil, 200, &vfs)
	if len(vfs) != 2 {
		t.Errorf("after delete: %+v", vfs)
	}
	// music items went with the library
	eq(t, "music gone", names(t, c.json("GET", "/Items?Recursive=true&IncludeItemTypes=Audio&userId="+e.userID, nil, 200, nil)), []string{})

	alien, cars := e.ids["Movies/Alien (1979)/Alien.mkv"], e.ids["Movies/Cars (2006)/cars.mp4"]
	var created model.CollectionCreationResult
	c.json("POST", "/Collections?name=Favourites&ids="+alien+","+cars, nil, 200, &created)
	eq(t, "boxset items", names(t, c.json("GET", "/Items?ParentId="+created.Id+"&userId="+e.userID, nil, 200, nil)), []string{"Alien", "Cars"})
	c.json("DELETE", "/Collections/"+created.Id+"/Items?ids="+cars, nil, 204, nil)
	eq(t, "boxset after remove", names(t, c.json("GET", "/Items?ParentId="+created.Id+"&userId="+e.userID, nil, 200, nil)), []string{"Alien"})
	eq(t, "boxsets", names(t, c.json("GET", "/Items?IncludeItemTypes=BoxSet&Recursive=true&userId="+e.userID, nil, 200, nil)), []string{"Favourites"})

	eq(t, "membership", names(t, c.json("GET", "/Items/"+alien+"/Collections", nil, 200, nil)), []string{"Favourites"})
	eq(t, "former member", names(t, c.json("GET", "/Items/"+cars+"/Collections", nil, 200, nil)), []string{})
	c.json("POST", "/Collections?name=Classics&ids="+alien, nil, 200, nil)
	var page model.QueryResult[model.BaseItemDto]
	c.json("GET", "/Items/"+alien+"/Collections?startIndex=1&limit=1&fields=SortName", nil, 200, &page)
	if page.TotalRecordCount != 2 || page.StartIndex != 1 || len(page.Items) != 1 || page.Items[0].Name != "Favourites" {
		t.Fatalf("collections page: %+v", page)
	}
	var pl model.PlaylistCreationResult
	c.json("POST", "/Playlists", map[string]any{"Name": "Watch", "Ids": []string{cars, alien}, "UserId": e.userID}, 200, &pl)
	var items struct {
		Items []struct{ Name, PlaylistItemId string }
	}
	c.json("GET", "/Playlists/"+pl.Id+"/Items?userId="+e.userID, nil, 200, &items)
	if len(items.Items) != 2 || items.Items[0].Name != "Cars" || items.Items[0].PlaylistItemId == "" {
		t.Fatalf("playlist items %+v", items)
	}
	c.json("POST", "/Playlists/"+pl.Id+"/Items/"+items.Items[1].PlaylistItemId+"/Move/0", nil, 204, nil)
	eq(t, "moved", names(t, c.json("GET", "/Playlists/"+pl.Id+"/Items?userId="+e.userID, nil, 200, nil)), []string{"Alien", "Cars"})
	c.json("DELETE", "/Playlists/"+pl.Id+"/Items?entryIds="+items.Items[0].PlaylistItemId, nil, 204, nil)
	eq(t, "removed", names(t, c.json("GET", "/Playlists/"+pl.Id+"/Items?userId="+e.userID, nil, 200, nil)), []string{"Alien"})
	c.json("POST", "/Playlists/"+pl.Id+"/Items?ids="+cars+"&position=0", nil, 204, nil)
	eq(t, "inserted", names(t, c.json("GET", "/Playlists/"+pl.Id+"/Items", nil, 200, nil)), []string{"Cars", "Alien"})
	var views struct{ Items []map[string]any }
	c.json("GET", "/UserViews?userId="+e.userID, nil, 200, &views)
	found := false
	for _, v := range views.Items {
		if v["CollectionType"] == "playlists" {
			found = true
		}
	}
	if !found {
		t.Errorf("no playlists view: %v", views.Items)
	}

	// metadata edit
	var dto map[string]any
	c.json("GET", "/Items/"+alien+"?userId="+e.userID, nil, 200, &dto)
	dto["Name"] = "Alien (Director's Cut)"
	dto["Genres"] = []string{"Horror"}
	c.json("POST", "/Items/"+alien, dto, 204, nil)
	c.json("GET", "/Items/"+alien+"?userId="+e.userID, nil, 200, &dto)
	if dto["Name"] != "Alien (Director's Cut)" || fmt.Sprint(dto["Genres"]) != "[Horror]" {
		t.Errorf("edit: %v %v", dto["Name"], dto["Genres"])
	}
}

func TestStoreDelete(t *testing.T) {
	e := setup(t)
	series := e.ids["Shows/Firefly"]
	ep := e.ids["Shows/Firefly/Season 1/S01E01.mkv"]
	it, _ := library.GetItem(ep)
	if err := library.MarkPlayed(e.userID, it, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := library.DeleteItem(series); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"Shows/Firefly", "Shows/Firefly/Season 1", "Shows/Firefly/Season 1/S01E03.mkv"} {
		if it, _ := library.GetItem(e.ids[k]); it != nil {
			t.Errorf("%s survived delete", k)
		}
	}
	// re-adding the episode reattaches nothing automatically, but the
	// detached user data is kept on the placeholder
	var n []struct{ N int }
	if err := jf.QueryRows(&n, `SELECT COUNT(*) AS N FROM UserData WHERE ItemId = ?`, library.PlaceholderID); err != nil || n[0].N != 1 {
		t.Errorf("placeholder user data %v %v", n, err)
	}
}

func TestSortNameAndIDs(t *testing.T) {
	if got := library.CreateSortName("The 2 Towers"); got != "0000000002 towers" {
		t.Errorf("sort name %q", got)
	}
	if got := library.ModifySortChunks("episode 10"); got != "episode 0000000010" {
		t.Errorf("chunks %q", got)
	}
	// LibraryManager.GetNewItemId for the root folder path, as Jellyfin computes it
	if got := library.MD5Guid("abc"); len(got) != 32 {
		t.Errorf("md5 guid %q", got)
	}
	if library.CleanValue("Amélie") != "amelie" {
		t.Errorf("clean value %q", library.CleanValue("Amélie"))
	}
}

func TestLinkedChildrenUpgrade(t *testing.T) {
	e := setup(t)
	id := e.ids["Movies/Alien (1979)/Alien.mkv"]
	var pl model.PlaylistCreationResult
	e.c.json("POST", "/Playlists", map[string]any{"Name": "Legacy", "Ids": []string{}, "UserId": e.userID}, 200, &pl)
	first, second := library.NewID(), library.NewID()
	raw, err := json.Marshal([]library.LinkedChild{{ItemId: id, Type: "Manual", PlaylistItemId: first}, {ItemId: id, Type: "Manual", PlaylistItemId: second}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = jf.Exec("UPDATE BaseItems SET Data=json_set(Data,'$.LinkedChildren',json(?)) WHERE Id=?", string(raw), pl.Id); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = jf.Exec("DELETE FROM _migrations WHERE name='1201_linked_children'"); err != nil {
			t.Fatal(err)
		}
		if err = jf.OnStart(&wasmserver.HookContext{}); err != nil {
			t.Fatal(err)
		}
	}
	var page model.QueryResult[model.BaseItemDto]
	url := "/Playlists/" + pl.Id + "/Items"
	e.c.json("GET", url+"?limit=1&startIndex=1", nil, 200, &page)
	if page.TotalRecordCount != 2 || len(page.Items) != 1 || page.Items[0].PlaylistItemId != second {
		t.Fatalf("migrated page: %+v", page)
	}
	e.c.json("DELETE", url+"?entryIds="+first, nil, 204, nil)
	e.c.json("POST", url+"?position=0&ids="+id, nil, 204, nil)
	e.c.json("GET", url, nil, 200, &page)
	if len(page.Items) != 2 || page.Items[1].PlaylistItemId != second {
		t.Fatal("entry identity lost on edit")
	}
	if err := library.DeleteItem(id); err != nil {
		t.Fatal(err)
	}
	e.c.json("GET", url, nil, 200, &page)
	if page.TotalRecordCount != 0 || len(page.Items) != 0 {
		t.Fatal("deleted item still linked")
	}
}

func TestVersionProgress(t *testing.T) {
	e := setup(t)
	primary, err := library.GetItem(e.ids["Shows/Firefly/Season 1/S01E01.mkv"])
	if err != nil {
		t.Fatal(err)
	}
	alt := *primary
	alt.ID = library.NewID()
	alt.Path += ".alternate.mkv"
	alt.Name = "Alternate"
	alt.PrimaryVersionID = primary.ID
	alt.PresentationUniqueKey = alt.ID
	primary.Data.LocalAlternateVersions = []string{alt.Path}
	if err := library.SaveItems([]*library.Item{primary, &alt}); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"ItemId": primary.ID, "MediaSourceId": alt.ID, "PositionTicks": int64(6000000000)}
	e.c.json("POST", "/Sessions/Playing", body, 204, nil)
	e.c.json("POST", "/Sessions/Playing/Stopped", body, 204, nil)
	d, err := library.GetUserData(e.userID, &alt)
	if err != nil || d.PlaybackPositionTicks != 6000000000 {
		t.Fatalf("alternate data: %+v %v", d, err)
	}
	d, err = library.GetUserData(e.userID, primary)
	if err != nil || d.PlaybackPositionTicks != 0 {
		t.Fatal("wrong version received position")
	}
	eq(t, "version resume", names(t, e.c.json("GET", "/UserItems/Resume?userId="+e.userID, nil, 200, nil)), []string{"Alternate"})
}

func TestArtistSimilarityOptIn(t *testing.T) {
	e := setup(t)
	const source = "87654321-0000-0000-0000-000000000001"
	const target = "87654321-0000-0000-0000-000000000002"
	song, err := library.GetItem(e.ids["Music/Pink Floyd/The Wall/01.flac"])
	if err != nil {
		t.Fatal(err)
	}
	song.ProviderIDs = map[string]string{"MusicBrainzArtist": source}
	other := *song
	other.ID = library.NewID()
	other.Name = "Other song"
	other.Path += ".other.flac"
	other.Artists = []string{"Other artist"}
	other.ProviderIDs = map[string]string{"MusicBrainzArtist": target}
	if err := library.SaveItems([]*library.Item{song, &other}); err != nil {
		t.Fatal(err)
	}
	old := library.ListenBrainzRequest
	t.Cleanup(func() { library.ListenBrainzRequest = old })
	calls := 0
	library.ListenBrainzRequest = func(id string) ([]byte, error) {
		calls++
		if id != source {
			t.Errorf("artist ID %q", id)
		}
		return []byte(`[{"artist_mbid":"` + target + `","score":9}]`), nil
	}
	route := "/Artists/" + library.ByNameID(model.KindMusicArtist, "Pink Floyd") + "/Similar"
	e.c.json("GET", route, nil, 200, nil)
	if calls != 0 {
		t.Fatal("contacted provider by default")
	}
	vf, err := library.GetVirtualFolder("Music")
	if err != nil {
		t.Fatal(err)
	}
	vf.LibraryOptions.EnableInternetProviders = false
	vf.LibraryOptions.TypeOptions = []model.TypeOptions{{Type: model.KindMusicArtist, SimilarItemProviders: []string{"ListenBrainz"}}}
	if err := library.UpdateLibraryOptions(vf.ID, vf.LibraryOptions); err != nil {
		t.Fatal(err)
	}
	e.c.json("GET", route, nil, 200, nil)
	if calls != 0 {
		t.Fatal("contacted provider while internet providers disabled")
	}
	vf.LibraryOptions.EnableInternetProviders = true
	if err := library.UpdateLibraryOptions(vf.ID, vf.LibraryOptions); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		eq(t, "similar artist", names(t, e.c.json("GET", route, nil, 200, nil)), []string{"Other artist"})
	}
	if calls != 1 {
		t.Fatalf("provider requests: %d", calls)
	}
}

func TestRenameKeepsPreferences(t *testing.T) {
	e := setup(t)
	u, err := jf.GetUser(e.userID)
	if err != nil {
		t.Fatal(err)
	}
	old := library.CollectionFolderID("Music")
	u.Configuration.OrderedViews = []string{old}
	u.Policy.BlockedMediaFolders = []string{old}
	if err := jf.SaveUser(u); err != nil {
		t.Fatal(err)
	}
	if err := library.RenameVirtualFolder("Music", "Records", false); err != nil {
		t.Fatal(err)
	}
	u, err = jf.GetUser(e.userID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{library.CollectionFolderID("Records")}
	eq(t, "order", u.Configuration.OrderedViews, want)
	eq(t, "block", u.Policy.BlockedMediaFolders, want)
}

func TestRatingLevelsUpgrade(t *testing.T) {
	e := setup(t)
	id := e.ids["Movies/Alien (1979)/Alien.mkv"]
	if _, err := jf.Exec("UPDATE BaseItems SET OfficialRating='-12', CustomRating='NR / US:R', InheritedParentalRatingValue=0 WHERE Id=?", id); err != nil {
		t.Fatal(err)
	}
	if _, err := jf.Exec("DELETE FROM _migrations WHERE name='1204_rating_levels'"); err != nil {
		t.Fatal(err)
	}
	if err := jf.OnStart(&wasmserver.HookContext{}); err != nil {
		t.Fatal(err)
	}
	it, err := library.GetItem(id)
	if err != nil || it == nil || it.InheritedParentalRatingValue == nil || *it.InheritedParentalRatingValue != 17 {
		t.Fatalf("upgraded rating: %+v %v", it, err)
	}
}
