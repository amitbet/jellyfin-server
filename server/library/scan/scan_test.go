package scan_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/cmd/devserver/devhost"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/library/scan"
	"github.com/amitbet/jellyfin-server/server/metadata/tmdb"
	"github.com/amitbet/jellyfin-server/server/model"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if content == "" {
		content = "x"
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeProbe returns ffprobe-shaped JSON for a file by extension.
func fakeProbe(path string) ([]byte, error) {
	name := filepath.Base(path)
	if strings.HasSuffix(name, ".mp3") {
		m := map[string]any{
			"streams": []any{
				map[string]any{"index": 0, "codec_name": "mp3", "codec_type": "audio", "sample_rate": "44100", "channels": 2, "bit_rate": "320000", "duration": "200.5"},
			},
			"format": map[string]any{"format_name": "mp3", "duration": "200.5", "size": "8000000", "bit_rate": "320000",
				"tags": map[string]any{"title": "Song Title", "album": "Great Album", "artist": "The Band", "album_artist": "The Band", "track": "1/10", "disc": "1", "date": "2001", "genre": "Rock"}},
		}
		return json.Marshal(m)
	}
	m := map[string]any{
		"streams": []any{
			map[string]any{"index": 0, "codec_name": "h264", "codec_type": "video", "width": 1920, "height": 1080, "r_frame_rate": "24/1", "avg_frame_rate": "24/1", "pix_fmt": "yuv420p", "disposition": map[string]any{"default": 1}},
			map[string]any{"index": 1, "codec_name": "aac", "codec_type": "audio", "channels": 2, "sample_rate": "48000", "tags": map[string]any{"language": "eng"}},
		},
		"format":   map[string]any{"format_name": "matroska,webm", "duration": "5400.0", "size": "1000", "bit_rate": "5000000"},
		"chapters": []any{map[string]any{"id": 1, "start_time": "0.000000", "tags": map[string]any{"title": "Intro"}}},
	}
	return json.Marshal(m)
}

type env struct {
	t     *testing.T
	media string
}

func setup(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	media := filepath.Join(dir, "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatal(err)
	}
	host, err := devhost.New(filepath.Join(dir, "data"), []string{media})
	if err != nil {
		t.Fatal(err)
	}
	wasmserver.TestHost = host.Call
	t.Cleanup(func() { wasmserver.TestHost = nil })
	scan.Probe = fakeProbe
	scan.ExtractEmbeddedImage = func(itemID, path string, stream int) string { return "" }
	scan.GrabVideoFrame = func(itemID, path string, at float64, stream int, kind string) string { return "" }
	if err := jf.OnStart(&wasmserver.HookContext{}); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, media: media}
}

func (e *env) addLibrary(name, ct, sub string) string {
	e.t.Helper()
	p := filepath.Join(e.media, sub)
	_ = os.MkdirAll(p, 0o755)
	opts := model.NewLibraryOptions()
	opts.EnableInternetProviders = false
	opts.PathInfos = []model.MediaPathInfo{{Path: p}}
	if err := library.AddVirtualFolder(name, ct, opts, false); err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *env) runScan() {
	e.t.Helper()
	if err := scan.RequestScan("", false); err != nil {
		e.t.Fatal(err)
	}
	e.drain()
}

func (e *env) drain() {
	e.t.Helper()
	for i := 0; i < 500; i++ {
		if _, err := jf.OnJob(&wasmserver.HookContext{}); err != nil {
			e.t.Fatal(err)
		}
		var rows []struct{ N int }
		_ = jf.QueryRows(&rows, `SELECT (SELECT COUNT(*) FROM ScanFolders) + (SELECT COUNT(*) FROM ScanRefresh) + (SELECT COUNT(*) FROM ScanLibraries WHERE Phase <> 'Completed') AS N`)
		if len(rows) > 0 && rows[0].N == 0 {
			return
		}
	}
	e.t.Fatal("scan did not finish")
}

func (e *env) find(kind, name string) *library.Item {
	e.t.Helper()
	var rows []struct{ Id string }
	if err := jf.QueryRows(&rows, `SELECT Id FROM BaseItems WHERE Type = ? AND Name = ?`, library.TypeName(kind), name); err != nil {
		e.t.Fatal(err)
	}
	if len(rows) == 0 {
		return nil
	}
	it, err := library.GetItem(rows[0].Id)
	if err != nil {
		e.t.Fatal(err)
	}
	return it
}

func (e *env) count(kind string) int {
	var rows []struct{ N int }
	_ = jf.QueryRows(&rows, `SELECT COUNT(*) AS N FROM BaseItems WHERE Type = ?`, library.TypeName(kind))
	return rows[0].N
}

func (e *env) dump() {
	var rows []struct {
		Type, Name string
		Path       *string
	}
	_ = jf.QueryRows(&rows, `SELECT Type, Name, Path FROM BaseItems ORDER BY Path`)
	for _, r := range rows {
		p := ""
		if r.Path != nil {
			p = *r.Path
		}
		e.t.Logf("%-55s %-25s %s", r.Type, r.Name, p)
	}
}

func TestScanMoviesTvMusic(t *testing.T) {
	e := setup(t)
	movies := e.addLibrary("Movies", model.CollectionMovies, "Movies")
	tv := e.addLibrary("Shows", model.CollectionTvShows, "TV")
	music := e.addLibrary("Music", model.CollectionMusic, "Music")

	write(t, filepath.Join(movies, "Inception (2010)", "Inception (2010).mkv"), "")
	write(t, filepath.Join(movies, "Inception (2010)", "poster.jpg"), "img")
	write(t, filepath.Join(movies, "Inception (2010)", "Inception (2010)-trailer.mkv"), "")
	write(t, filepath.Join(movies, "Inception (2010)", "Inception (2010).en.srt"), "1")
	write(t, filepath.Join(movies, "Inception (2010)", "movie.nfo"),
		`<movie><title>Inception</title><plot>Dreams.</plot><uniqueid type="tmdb">27205</uniqueid><genre>Sci-Fi</genre><actor><name>Leonardo DiCaprio</name><role>Cobb</role></actor><set><name>Nolan Set</name></set></movie>`)
	write(t, filepath.Join(movies, "Avatar.2009.1080p.BluRay.mkv"), "")
	write(t, filepath.Join(movies, "Extras Folder", "sample.mkv"), "")

	write(t, filepath.Join(tv, "Breaking Bad", "tvshow.nfo"), `<tvshow><title>Breaking Bad</title><uniqueid type="tvdb">81189</uniqueid><namedseason number="1">Pilot Season</namedseason></tvshow>`)
	write(t, filepath.Join(tv, "Breaking Bad", "Season 1", "Breaking Bad S01E01.mkv"), "")
	write(t, filepath.Join(tv, "Breaking Bad", "Season 1", "Breaking Bad S01E02.mkv"), "")
	write(t, filepath.Join(tv, "Breaking Bad", "Season 1", "Breaking Bad S01E02-thumb.jpg"), "img")
	write(t, filepath.Join(tv, "Flat Show", "Flat Show S02E03.mkv"), "")

	write(t, filepath.Join(music, "The Band", "Great Album", "01 - Song.mp3"), "")
	write(t, filepath.Join(music, "The Band", "Great Album", "folder.jpg"), "img")

	e.runScan()
	defer func() {
		if t.Failed() {
			e.dump()
		}
	}()

	// Movies
	inception := e.find(model.KindMovie, "Inception")
	if inception == nil {
		t.Fatal("no Inception movie")
	}
	if inception.IsInMixedFolder || inception.ProviderIDs["Tmdb"] != "27205" || inception.Overview != "Dreams." {
		t.Errorf("inception %+v", inception)
	}
	if img := inception.GetImage("Primary", 0); img == nil || !strings.HasSuffix(img.Path, "poster.jpg") {
		t.Errorf("inception images %+v", inception.Images)
	}
	if inception.RunTimeTicks == nil || *inception.RunTimeTicks != 5400*10_000_000 || inception.Width == nil || *inception.Width != 1920 {
		t.Errorf("probe values runtime=%v width=%v", inception.RunTimeTicks, inception.Width)
	}
	streams, _ := library.GetMediaStreams(inception.ID)
	if len(streams) != 3 || !streams[2].IsExternal || streams[2].Language != "eng" {
		t.Errorf("streams %+v", streams)
	}
	chapters, _ := library.GetChapters(inception.ID)
	if len(chapters) != 1 {
		t.Errorf("chapters %+v", chapters)
	}
	people, _ := library.GetPeople(inception.ID)
	if len(people) != 1 || people[0].Name != "Leonardo DiCaprio" {
		t.Errorf("people %+v", people)
	}
	if len(inception.ExtraIDs) != 1 {
		t.Errorf("extras %v", inception.ExtraIDs)
	} else if tr, _ := library.GetItem(inception.ExtraIDs[0]); tr == nil || tr.Kind != model.KindTrailer || tr.OwnerID != inception.ID || tr.ExtraType != "Trailer" {
		t.Errorf("trailer %+v", tr)
	}
	avatar := e.find(model.KindMovie, "Avatar")
	if avatar == nil || avatar.ProductionYear == nil || *avatar.ProductionYear != 2009 || !avatar.IsInMixedFolder {
		t.Errorf("avatar %+v", avatar)
	}
	if e.find(model.KindPerson, "Leonardo DiCaprio") == nil {
		t.Error("person item not created")
	}

	// TV
	bb := e.find(model.KindSeries, "Breaking Bad")
	if bb == nil || bb.ProviderIDs["Tvdb"] != "81189" {
		t.Fatalf("series %+v", bb)
	}
	season := e.find(model.KindSeason, "Pilot Season")
	if season == nil || season.IndexNumber == nil || *season.IndexNumber != 1 || season.SeriesID != bb.ID {
		t.Fatalf("season %+v", season)
	}
	ep2 := e.find(model.KindEpisode, "Breaking Bad S01E02")
	if ep2 == nil || ep2.IndexNumber == nil || *ep2.IndexNumber != 2 || ep2.ParentIndexNumber == nil || *ep2.ParentIndexNumber != 1 ||
		ep2.SeasonID != season.ID || ep2.SeriesID != bb.ID || ep2.ParentID != season.ID {
		t.Errorf("episode %+v", ep2)
	}
	if ep2 != nil && ep2.GetImage("Primary", 0) == nil {
		t.Errorf("episode thumb missing: %+v", ep2.Images)
	}
	flat := e.find(model.KindSeries, "Flat Show")
	virt := e.find(model.KindSeason, "Season 2")
	flatEp := e.find(model.KindEpisode, "Flat Show S02E03")
	if flat == nil || virt == nil || flatEp == nil || virt.ParentID != flat.ID || flatEp.SeasonID != virt.ID || *flatEp.IndexNumber != 3 {
		t.Errorf("virtual season: series=%v season=%+v ep=%+v", flat != nil, virt, flatEp)
	}

	// Music
	song := e.find(model.KindAudio, "Song Title")
	if song == nil || song.Album != "Great Album" || len(song.Artists) != 1 || song.Artists[0] != "The Band" || song.IndexNumber == nil || *song.IndexNumber != 1 {
		t.Fatalf("song %+v", song)
	}
	album := e.find(model.KindMusicAlbum, "Great Album")
	if album == nil || len(album.AlbumArtists) != 1 || album.GetImage("Primary", 0) == nil || song.ParentID != album.ID {
		t.Errorf("album %+v", album)
	}
	artist := e.find(model.KindMusicArtist, "The Band")
	if artist == nil {
		t.Errorf("artist folder not resolved")
	}

	// Rescan with no changes: nothing updated.
	e.runScan()
	for _, p := range scan.Progress() {
		if p.Added != 0 || p.Updated != 0 || p.Removed != 0 {
			t.Errorf("idle rescan changed items: %+v", p)
		}
	}

	// Removing a file removes its item.
	if err := os.Remove(filepath.Join(movies, "Avatar.2009.1080p.BluRay.mkv")); err != nil {
		t.Fatal(err)
	}
	e.runScan()
	if e.find(model.KindMovie, "Avatar") != nil {
		t.Error("deleted movie still present")
	}
	if e.count(model.KindEpisode) != 3 {
		t.Errorf("episodes %d", e.count(model.KindEpisode))
	}
}

func TestRefreshItemQueuesWork(t *testing.T) {
	e := setup(t)
	movies := e.addLibrary("Movies", model.CollectionMovies, "Movies")
	write(t, filepath.Join(movies, "Heat (1995)", "Heat (1995).mkv"), "")
	e.runScan()
	heat := e.find(model.KindMovie, "Heat (1995)")
	if heat == nil {
		t.Fatal("no movie")
	}
	write(t, filepath.Join(movies, "Heat (1995)", "movie.nfo"), `<movie><title>Heat</title><plot>Cops.</plot></movie>`)
	if err := scan.RefreshItem(heat.ID, scan.RefreshOptions{MetadataRefreshMode: "FullRefresh"}); err != nil {
		t.Fatal(err)
	}
	e.drain()
	heat, _ = library.GetItem(heat.ID)
	if heat.Overview != "Cops." {
		t.Errorf("overview %q", heat.Overview)
	}
}

func TestResolverExtrasAndStacks(t *testing.T) {
	e := setup(t)
	movies := e.addLibrary("Movies", model.CollectionMovies, "Movies")
	write(t, filepath.Join(movies, "Kill Bill (2003)", "Kill Bill (2003) part1.mkv"), "")
	write(t, filepath.Join(movies, "Kill Bill (2003)", "Kill Bill (2003) part2.mkv"), "")
	write(t, filepath.Join(movies, "Kill Bill (2003)", "featurettes", "Making of.mkv"), "")
	write(t, filepath.Join(movies, "Iron Man (2008)", "Iron Man (2008) - 1080p.mkv"), "")
	write(t, filepath.Join(movies, "Iron Man (2008)", "Iron Man (2008) - 720p.mkv"), "")
	e.runScan()
	kb := e.find(model.KindMovie, "Kill Bill (2003)")
	if kb == nil || len(kb.Data.AdditionalParts) != 1 {
		e.dump()
		t.Fatalf("stacked movie %+v", kb)
	}
	if len(kb.ExtraIDs) != 1 {
		t.Errorf("featurette extras %v", kb.ExtraIDs)
	}
	im := e.find(model.KindMovie, "Iron Man (2008)")
	if im == nil || len(im.Data.LocalAlternateVersions) != 1 {
		e.dump()
		t.Errorf("multi-version %+v", im)
	}
}

func TestRemoteMetadataAfterScan(t *testing.T) {
	e := setup(t)
	p := filepath.Join(e.media, "Movies")
	write(t, filepath.Join(p, "Heat (1995)", "Heat (1995).mkv"), "")
	opts := model.NewLibraryOptions()
	opts.EnableInternetProviders = true
	opts.PathInfos = []model.MediaPathInfo{{Path: p}}
	if err := library.AddVirtualFolder("Movies", model.CollectionMovies, opts, false); err != nil {
		t.Fatal(err)
	}
	tmdb.Requester = func(u string) (int, []byte, map[string]string, error) {
		switch {
		case strings.Contains(u, "/search/movie"):
			return 200, []byte(`{"results":[{"id":949,"title":"Heat"}]}`), nil, nil
		case strings.Contains(u, "/movie/949"):
			return 200, []byte(`{"id":949,"title":"Heat","overview":"Cops and robbers.","release_date":"1995-12-15","vote_average":7.9,
				"genres":[{"id":1,"name":"Crime"}],"credits":{"cast":[{"id":1158,"name":"Al Pacino","character":"Hanna","order":0,"profile_path":"/al.jpg"}],"crew":[]},
				"images":{"posters":[{"file_path":"/heat.jpg","iso_639_1":"en","vote_average":5}],"backdrops":[],"logos":[]}}`), nil, nil
		}
		return 404, nil, nil, nil
	}
	defer func() { tmdb.Requester = nil }()
	e.runScan()
	// drain the remote queue
	for i := 0; i < 50; i++ {
		if _, err := jf.OnJob(&wasmserver.HookContext{Now: time.Now().UnixMilli()}); err != nil {
			t.Fatal(err)
		}
		var rows []struct{ N int }
		_ = jf.QueryRows(&rows, `SELECT COUNT(*) AS N FROM ScanRemote`)
		if rows[0].N == 0 {
			break
		}
	}
	heat := e.find(model.KindMovie, "Heat")
	if heat == nil {
		e.dump()
		t.Fatal("remote name not applied")
	}
	if heat.Overview != "Cops and robbers." || heat.ProviderIDs["Tmdb"] != "949" || heat.GetImage("Primary", 0) == nil ||
		heat.GetImage("Primary", 0).Path != "https://image.tmdb.org/t/p/original/heat.jpg" {
		t.Errorf("heat %+v", heat)
	}
	al := e.find(model.KindPerson, "Al Pacino")
	if al == nil || al.ProviderIDs["Tmdb"] != "1158" || al.GetImage("Primary", 0) == nil {
		t.Errorf("person %+v", al)
	}
}

func TestRescanRepairsOnlyMissingMoviePoster(t *testing.T) {
	e := setup(t)
	p := filepath.Join(e.media, "Movies")
	write(t, filepath.Join(p, "Heat (1995)", "Heat (1995).mkv"), "")
	opts := model.NewLibraryOptions()
	opts.EnableInternetProviders = true
	opts.PathInfos = []model.MediaPathInfo{{Path: p}}
	if err := library.AddVirtualFolder("Movies", model.CollectionMovies, opts, false); err != nil {
		t.Fatal(err)
	}
	scan.GrabVideoFrame = func(id, path string, at float64, stream int, kind string) string {
		return "blob:" + library.DynamicImageKey(id, kind)
	}
	previous := tmdb.Requester
	t.Cleanup(func() { tmdb.Requester = previous })
	calls := 0
	tmdb.Requester = func(u string) (int, []byte, map[string]string, error) {
		calls++
		if strings.Contains(u, "/search/movie") {
			return 200, []byte(`{"results":[{"id":949}]}`), nil, nil
		}
		if calls == 2 {
			return 200, []byte(`{"id":949,"title":"Heat","overview":"Original"}`), nil, nil
		}
		return 200, []byte(`{"id":949,"title":"Other","overview":"Changed","poster_path":"/heat.jpg","images":{"posters":[]}}`), nil, nil
	}
	run := func() {
		e.runScan()
		if _, err := jf.OnJob(&wasmserver.HookContext{Now: time.Now().UnixMilli()}); err != nil {
			t.Fatal(err)
		}
	}
	run()
	heat := e.find(model.KindMovie, "Heat")
	if heat == nil || !heat.HasImage("Primary") || !heat.GetImage("Primary", 0).IsDynamicImage() {
		t.Fatalf("expected frame before retry, got %+v", heat)
	}
	run()
	heat = e.find(model.KindMovie, "Heat")
	if heat == nil || heat.Overview != "Original" || !heat.HasImage("Primary") || heat.GetImage("Primary", 0).Path != tmdb.ImageBaseURL+"original/heat.jpg" {
		t.Fatalf("expected repaired poster with preserved metadata, got %+v", heat)
	}
	before := calls
	run()
	if calls != before {
		t.Fatal("unchanged movie with a poster fetched again")
	}
}

func TestScanKeyframeHintsDoNotReprobe(t *testing.T) {
	e := setup(t)
	dir := e.addLibrary("Movies", model.CollectionMovies, "Movies")
	p := filepath.Join(dir, "Movie (2024).mkv")
	write(t, p, "abc")
	original := wasmserver.TestHost
	type hint struct {
		Path           string
		Size, Modified int64
	}
	var hints []hint
	wasmserver.TestHost = func(op string, args []byte) []byte {
		if op != "media.indexKeyframes" {
			return original(op, args)
		}
		var b struct{ Files []hint }
		if err := json.Unmarshal(args, &b); err != nil {
			t.Fatal(err)
		}
		hints = append(hints, b.Files...)
		return []byte(`{"result":1}`)
	}
	probes := 0
	scan.Probe = func(file string) ([]byte, error) { probes++; return fakeProbe(file) }
	t.Cleanup(func() { scan.Probe = fakeProbe })
	e.runScan()
	e.runScan()
	if probes != 1 || len(hints) != 1 || hints[0].Modified == 0 || hints[0].Path != p || hints[0].Size != 3 {
		t.Fatalf("probes=%d hints=%+v", probes, hints)
	}
	now := time.Now().Add(time.Minute)
	if err := os.Chtimes(p, now, now); err != nil {
		t.Fatal(err)
	}
	e.runScan()
	if probes != 2 || len(hints) != 2 || hints[1] == hints[0] {
		t.Fatalf("missing refresh probes=%d hints=%+v", probes, hints)
	}
}

func TestEpisodeVersions(t *testing.T) {
	e := setup(t)
	tv := e.addLibrary("Shows", model.CollectionTvShows, "Shows")
	dir := filepath.Join(tv, "Orbit", "Season 1")
	for _, file := range []string{"Orbit S01E01 - 720p.mkv", "Orbit S01E01 - 1080p.mkv", "Orbit S01E02.mkv"} {
		write(t, filepath.Join(dir, file), "")
	}
	e.runScan()
	alt, err := library.FindByPath(filepath.Join(dir, "Orbit S01E01 - 720p.mkv"), nil)
	if err != nil || alt == nil || alt.PrimaryVersionID == "" {
		e.dump()
		t.Fatalf("missing alternate %v %+v", err, alt)
	}
	primary, err := library.GetItem(alt.PrimaryVersionID)
	if err != nil || primary == nil || len(primary.Data.LocalAlternateVersions) != 1 || primary.Data.LocalAlternateVersions[0] != alt.Path {
		t.Fatalf("wrong primary %v %+v", err, primary)
	}
	q := model.NewQuery()
	q.IncludeItemTypes = []string{model.KindEpisode}
	_, n, err := library.QueryItems(q)
	if err != nil || n != 2 {
		t.Fatalf("listed %d episodes: %v", n, err)
	}
	if streams, err := library.GetMediaStreams(alt.ID); err != nil || len(streams) == 0 {
		t.Fatalf("missing streams %v", err)
	}
	if err := os.Remove(primary.Path); err != nil {
		t.Fatal(err)
	}
	e.runScan()
	promoted, err := library.GetItem(alt.ID)
	if err != nil || promoted == nil || promoted.PrimaryVersionID != "" {
		t.Fatalf("did not promote remaining file %v", err)
	}
}

func TestScanAllLibrariesTask(t *testing.T) {
	e := setup(t)
	task := func() jf.TaskInfo {
		t.Helper()
		for _, info := range jf.TaskInfos() {
			if info.Key == "RefreshLibrary" && !info.IsHidden {
				return info
			}
		}
		t.Fatal("missing dashboard scan task")
		return jf.TaskInfo{}
	}
	job := jf.JobByTaskID(task().ID)
	if err := job.Trigger(); err != nil {
		t.Fatal(err)
	}
	if task().State != "Idle" {
		t.Fatal("scan without libraries should stay idle")
	}
	for _, name := range []string{"Movies", "Kids"} {
		dir := e.addLibrary(name, "movies", name)
		write(t, filepath.Join(dir, name+" (2025).mkv"), "")
	}
	if err := job.Trigger(); err != nil {
		t.Fatal(err)
	}
	if info := task(); info.State != "Running" || info.CurrentProgressPercentage == nil || *info.CurrentProgressPercentage != 0 {
		t.Fatalf("before first worker tick: %+v", info)
	}
	e.drain()
	if n := e.count(model.KindMovie); n != 2 {
		t.Fatalf("found %d movies, want one per library", n)
	}
	if info := task(); info.State != "Idle" || info.LastExecutionResult == nil || info.LastExecutionResult.Status != "Completed" {
		t.Fatalf("after scan: %+v", info)
	}
}
