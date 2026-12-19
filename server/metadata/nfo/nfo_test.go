// Port of tests/Jellyfin.XbmcMetadata.Tests (Parsers/*.cs and
// Location/MovieNfoLocationTests.cs). Fixtures copied from "Test Data".
package nfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func parseFile(t *testing.T, kind Kind, name string, keys []string, fileExists func(string) bool) *Result {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return Parse(kind, b, Options{ExternalIDKeys: keys, FileExists: fileExists}, nil)
}

func date(y, m, d, h, mi, s int) time.Time {
	return time.Date(y, time.Month(m), d, h, mi, s, 0, time.UTC)
}

func eqTime(t *testing.T, what string, got *time.Time, want time.Time) {
	t.Helper()
	if got == nil || !got.Equal(want) {
		t.Errorf("%s: got %v want %v", what, got, want)
	}
}

func eqInt(t *testing.T, what string, got *int, want int) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s: got %v want %d", what, got, want)
	}
}

func eqStr(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %q want %q", what, got, want)
	}
}

func has(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func byType(people []Person, typ string) []Person {
	var out []Person
	for _, p := range people {
		if p.Type == typ {
			out = append(out, p)
		}
	}
	return out
}

func imagesOf(images []Image, typ string) []Image {
	var out []Image
	for _, i := range images {
		if i.Type == typ {
			out = append(out, i)
		}
	}
	return out
}

func TestMovieNfo_Valid(t *testing.T) {
	local := "/media/movies/Justice League (2017).jpg"
	r := parseFile(t, KindMovie, "Justice League.nfo", []string{"Tmdb"}, func(p string) bool { return p == local })
	it := r.Item
	eqStr(t, "original", it.OriginalTitle, "Justice League")
	eqStr(t, "tagline", it.Tagline, "Justice for all.")
	eqStr(t, "imdb", it.ProviderIDs["Imdb"], "tt0974015")
	eqStr(t, "tmdb", it.ProviderIDs["Tmdb"], "141052")
	if len(it.Genres) != 4 || !has(it.Genres, "Action") || !has(it.Genres, "Adventure") || !has(it.Genres, "Fantasy") || !has(it.Genres, "Sci-Fi") {
		t.Errorf("genres %v", it.Genres)
	}
	eqTime(t, "premiere", it.PremiereDate, date(2017, 11, 15, 0, 0, 0))
	eqTime(t, "end", it.EndDate, date(2017, 11, 16, 0, 0, 0))
	if len(it.Studios) != 1 || it.Studios[0] != "DC Comics" {
		t.Errorf("studios %v", it.Studios)
	}
	eqStr(t, "aspect", it.AspectRatio, "1.777778")
	eqStr(t, "3d", it.Video3DFormat, "HalfSideBySide")
	eqInt(t, "width", it.Width, 1920)
	eqInt(t, "height", it.Height, 1080)
	if it.RunTimeTicks == nil || *it.RunTimeTicks != 6268*10_000_000 {
		t.Errorf("runtime %v", it.RunTimeTicks)
	}
	if !it.HasSubtitles {
		t.Error("subtitles")
	}
	if it.CriticRating == nil || float32(*it.CriticRating) != 7.6 {
		t.Errorf("critic %v", it.CriticRating)
	}
	eqStr(t, "custom", it.CustomRating, "8.7")
	eqStr(t, "lang", it.PreferredMetadataLanguage, "en")
	eqStr(t, "country", it.PreferredMetadataCountryCode, "us")
	if len(it.RemoteTrailers) != 1 || it.RemoteTrailers[0] != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Errorf("trailers %v", it.RemoteTrailers)
	}
	if len(r.People) != 20 {
		t.Errorf("people %d", len(r.People))
	}
	writers := byType(r.People, "Writer")
	var wn []string
	for _, w := range writers {
		wn = append(wn, w.Name)
	}
	if len(writers) != 3 || !has(wn, "Jerry Siegel") || !has(wn, "Joe Shuster") || !has(wn, "Test") {
		t.Errorf("writers %v", wn)
	}
	if d := byType(r.People, "Director"); len(d) != 1 || d[0].Name != "Zack Snyder" {
		t.Errorf("directors %v", d)
	}
	actors := byType(r.People, "Actor")
	if len(actors) != 15 {
		t.Errorf("actors %d", len(actors))
	}
	found := false
	for _, a := range actors {
		if a.Role == "Aquaman" {
			found = true
			eqStr(t, "aquaman", a.Name, "Jason Momoa")
			eqInt(t, "aquaman order", a.SortOrder, 5)
			eqStr(t, "aquaman image", a.ImageURL, "https://m.media-amazon.com/images/M/MV5BMTI5MTU5NjM1MV5BMl5BanBnXkFtZTcwODc4MDk0Mw@@._V1_SX1024_SY1024_.jpg")
		}
	}
	if !found {
		t.Error("no aquaman")
	}
	if l := byType(r.People, "Lyricist"); len(l) == 0 || l[0].Name != "Test Lyricist" {
		t.Error("lyricist")
	}
	eqTime(t, "dateadded", it.DateCreated, date(2019, 8, 6, 9, 1, 18))
	if r.UserData.PlayCount == nil || *r.UserData.PlayCount != 2 || r.UserData.Played == nil || !*r.UserData.Played {
		t.Errorf("userdata %+v", r.UserData)
	}
	eqTime(t, "lastplayed", r.UserData.LastPlayed, date(2021, 2, 11, 7, 47, 23))
	eqStr(t, "tmdbcol", it.ProviderIDs["TmdbCollection"], "702342")
	eqStr(t, "collection", it.CollectionName, "Justice League Collection")
	if len(r.RemoteImages) != 7 {
		t.Errorf("remote images %d: %v", len(r.RemoteImages), r.RemoteImages)
	}
	for typ, url := range map[string]string{
		"Primary":  "http://image.tmdb.org/t/p/original/9rtrRGeRnL0JKtu9IMBWsmlmmZz.jpg",
		"Logo":     "https://assets.fanart.tv/fanart/movies/141052/hdmovielogo/justice-league-5865bf95cbadb.png",
		"Banner":   "https://assets.fanart.tv/fanart/movies/141052/moviebanner/justice-league-586017e95adbd.jpg",
		"Thumb":    "https://assets.fanart.tv/fanart/movies/141052/moviethumb/justice-league-585fb155c3743.jpg",
		"Art":      "https://assets.fanart.tv/fanart/movies/141052/hdmovieclearart/justice-league-5865c23193041.png",
		"Disc":     "https://assets.fanart.tv/fanart/movies/141052/moviedisc/justice-league-5a3af26360617.png",
		"Backdrop": "https://assets.fanart.tv/fanart/movies/141052/moviebackground/justice-league-5793f518c6d6e.jpg",
	} {
		imgs := imagesOf(r.RemoteImages, typ)
		if len(imgs) != 1 || imgs[0].URL != url {
			t.Errorf("%s images %v", typ, imgs)
		}
	}
	if len(r.Images) != 1 || filepath.Base(r.Images[0].URL) != "Justice League (2017).jpg" {
		t.Errorf("local images %v", r.Images)
	}
}

func TestMovieNfo_UrlFiles(t *testing.T) {
	for _, c := range []struct{ file, provider, id string }{{"Tmdb.nfo", "Tmdb", "30287"}, {"Imdb.nfo", "Imdb", "tt0944947"}} {
		r := parseFile(t, KindMovie, c.file, []string{"Tmdb"}, nil)
		eqStr(t, c.file, r.Item.ProviderIDs[c.provider], c.id)
	}
	r := parseFile(t, KindMovie, "Radarr.nfo", []string{"Tmdb"}, nil)
	eqStr(t, "radarr tmdb", r.Item.ProviderIDs["Tmdb"], "583689")
	eqStr(t, "radarr imdb", r.Item.ProviderIDs["Imdb"], "tt4154796")
}

func TestMovieNfo_Fanart(t *testing.T) {
	r := parseFile(t, KindMovie, "Fanart.nfo", []string{"Tmdb"}, nil)
	b := imagesOf(r.RemoteImages, "Backdrop")
	if len(b) != 1 || b[0].URL != "https://assets.fanart.tv/fanart/movies/141052/moviebackground/justice-league-5a5332c7b5e77.jpg" {
		t.Errorf("backdrops %v", b)
	}
}

func TestMovieNfo_EscapedCharacters(t *testing.T) {
	r := parseFile(t, KindMovie, "Lilo & Stitch.nfo", []string{"Tmdb"}, nil)
	eqStr(t, "name", r.Item.Name, "Lilo & Stitch")
	eqStr(t, "original", r.Item.OriginalTitle, "Lilo & Stitch")
	eqStr(t, "collection", r.Item.CollectionName, "Lilo & Stitch Collection")
	if !strings.HasPrefix(r.Item.Overview, ">>") || !strings.HasSuffix(r.Item.Overview, "<<") {
		t.Errorf("overview %q", r.Item.Overview)
	}
	// Parse_TmdbcolUniqueId_NormalizedToTmdbCollection
	eqStr(t, "tmdbcol", r.Item.ProviderIDs["TmdbCollection"], "97020")
	if _, ok := r.Item.ProviderIDs["tmdbcol"]; ok {
		t.Error("tmdbcol key kept")
	}
}

func TestMusicVideoNfo(t *testing.T) {
	r := parseFile(t, KindMusicVideo, "Dancing Queen.nfo", []string{"Tmdb"}, nil)
	eqStr(t, "name", r.Item.Name, "Dancing Queen")
	if len(r.Item.Artists) != 1 || r.Item.Artists[0] != "ABBA" {
		t.Errorf("artists %v", r.Item.Artists)
	}
	eqStr(t, "album", r.Item.Album, "Arrival")
}

func TestEpisodeNfo_Valid(t *testing.T) {
	r := parseFile(t, KindEpisode, "The Bone Orchard.nfo", []string{"Imdb"}, nil)
	it := r.Item
	eqStr(t, "name", it.Name, "The Bone Orchard")
	eqStr(t, "series", it.SeriesName, "American Gods")
	eqInt(t, "index", it.IndexNumber, 1)
	eqInt(t, "parent", it.ParentIndexNumber, 1)
	eqStr(t, "overview", it.Overview, "When Shadow Moon is released from prison early after the death of his wife, he meets Mr. Wednesday and is recruited as his bodyguard. Shadow discovers that this may be more than he bargained for.")
	if it.RunTimeTicks == nil || *it.RunTimeTicks != 0 {
		t.Errorf("runtime %v", it.RunTimeTicks)
	}
	eqStr(t, "rating", it.OfficialRating, "16")
	for _, g := range []string{"Drama", "Mystery", "Sci-Fi & Fantasy"} {
		if !has(it.Genres, g) {
			t.Errorf("genre %s missing", g)
		}
	}
	eqTime(t, "premiere", it.PremiereDate, date(2017, 4, 30, 0, 0, 0))
	eqInt(t, "year", it.ProductionYear, 2017)
	if len(it.Studios) != 1 || it.Studios[0] != "Starz" {
		t.Errorf("studios %v", it.Studios)
	}
	eqInt(t, "end", it.IndexNumberEnd, 1)
	eqInt(t, "airsafter", it.AirsAfterSeasonNumber, 2)
	eqInt(t, "airsbefore season", it.AirsBeforeSeasonNumber, 3)
	eqInt(t, "airsbefore ep", it.AirsBeforeEpisodeNumber, 1)
	eqStr(t, "imdb", it.ProviderIDs["Imdb"], "tt5017734")
	eqStr(t, "tmdb", it.ProviderIDs["Tmdb"], "1276153")
	w := byType(r.People, "Writer")
	if len(w) != 2 {
		t.Errorf("writers %v", w)
	}
	if d := byType(r.People, "Director"); len(d) != 1 || d[0].Name != "David Slade" {
		t.Errorf("directors %v", d)
	}
	actors := byType(r.People, "Actor")
	if len(actors) != 11 {
		t.Errorf("actors %d", len(actors))
	}
	for _, a := range actors {
		if a.Role == "Shadow Moon" {
			eqStr(t, "shadow", a.Name, "Ricky Whittle")
			eqInt(t, "shadow order", a.SortOrder, 0)
			eqStr(t, "shadow img", a.ImageURL, "http://image.tmdb.org/t/p/original/cjeDbVfBp6Qvb3C74Dfy7BKDTQN.jpg")
		}
	}
	eqTime(t, "dateadded", it.DateCreated, date(2017, 10, 7, 14, 25, 47))
}

func TestEpisodeNfo_MultiEpisode(t *testing.T) {
	r := parseFile(t, KindEpisode, "Rising.nfo", []string{"Imdb"}, nil)
	it := r.Item
	eqStr(t, "name", it.Name, "Rising (1) / Rising (2)")
	eqInt(t, "index", it.IndexNumber, 1)
	eqInt(t, "end", it.IndexNumberEnd, 2)
	eqInt(t, "parent", it.ParentIndexNumber, 1)
	eqStr(t, "overview", it.Overview, "A new Stargate team embarks on a dangerous mission to a distant galaxy, where they discover a mythical lost city -- and a deadly new enemy. / Sheppard tries to convince Weir to mount a rescue mission to free Colonel Sumner, Teyla, and the others captured by the Wraith.")
	eqTime(t, "premiere", it.PremiereDate, date(2004, 7, 16, 0, 0, 0))
	eqInt(t, "year", it.ProductionYear, 2004)

	r = parseFile(t, KindEpisode, "Stargate Atlantis S01E01-E04.nfo", []string{"Imdb"}, nil)
	it = r.Item
	eqStr(t, "name", it.Name, "Rising / Hide and Seek / Thirty-Eight Minutes")
	eqStr(t, "original", it.OriginalTitle, "Rising (1) / Rising (2) / Hide and Seek / Thirty-Eight Minutes")
	eqInt(t, "index", it.IndexNumber, 1)
	eqInt(t, "end", it.IndexNumberEnd, 4)
	eqInt(t, "parent", it.ParentIndexNumber, 1)
	eqStr(t, "overview", it.Overview, "A new Stargate team embarks on a dangerous mission to a distant galaxy, where they discover a mythical lost city -- and a deadly new enemy.")
	eqTime(t, "premiere", it.PremiereDate, date(2004, 7, 16, 0, 0, 0))
	eqInt(t, "year", it.ProductionYear, 2004)
}

func TestEpisodeNfo_SonarrThumb(t *testing.T) {
	r := parseFile(t, KindEpisode, "Sonarr-Thumb.nfo", []string{"Imdb"}, nil)
	p := imagesOf(r.RemoteImages, "Primary")
	if len(p) != 1 || p[0].URL != "https://artworks.thetvdb.com/banners/episodes/359095/7081317.jpg" {
		t.Errorf("primary %v", p)
	}
}

func TestSeriesNfo(t *testing.T) {
	r := parseFile(t, KindSeries, "American Gods.nfo", []string{"Tmdb", "Tvdb", "Imdb"}, nil)
	it := r.Item
	eqStr(t, "original", it.OriginalTitle, "American Gods")
	eqStr(t, "tagline", it.Tagline, "")
	if it.RunTimeTicks == nil || *it.RunTimeTicks != 0 {
		t.Errorf("runtime %v", it.RunTimeTicks)
	}
	eqStr(t, "tmdb", it.ProviderIDs["Tmdb"], "46639")
	eqStr(t, "tvdb", it.ProviderIDs["Tvdb"], "253573")
	eqStr(t, "imdb", it.ProviderIDs["Imdb"], "tt11111")
	if len(it.Genres) != 3 {
		t.Errorf("genres %v", it.Genres)
	}
	eqTime(t, "premiere", it.PremiereDate, date(2017, 4, 30, 0, 0, 0))
	if len(it.Studios) != 1 || it.Studios[0] != "Starz" {
		t.Errorf("studios %v", it.Studios)
	}
	eqStr(t, "airtime", it.AirTime, "9 PM")
	if len(it.AirDays) != 1 || it.AirDays[0] != "Friday" {
		t.Errorf("airdays %v", it.AirDays)
	}
	eqStr(t, "status", it.Status, "Ended")
	if len(r.People) != 6 || len(byType(r.People, "Actor")) != 6 {
		t.Errorf("people %v", r.People)
	}
	for _, a := range r.People {
		if a.Role == "Mad Sweeney" {
			eqStr(t, "sweeney", a.Name, "Pablo Schreiber")
			eqInt(t, "order", a.SortOrder, 3)
			eqStr(t, "img", a.ImageURL, "http://image.tmdb.org/t/p/original/uo8YljeePz3pbj7gvWXdB4gOOW4.jpg")
		}
	}
	eqTime(t, "dateadded", it.DateCreated, date(2017, 10, 7, 14, 25, 47))

	r = parseFile(t, KindSeries, "Tvdb.nfo", []string{"Tmdb", "Tvdb", "Imdb"}, nil)
	eqStr(t, "tvdb url", r.Item.ProviderIDs["Tvdb"], "121361")
}

func TestSeasonNfo(t *testing.T) {
	r := parseFile(t, KindSeason, "Season 01.nfo", nil, nil)
	it := r.Item
	eqStr(t, "name", it.Name, "Season 1")
	eqInt(t, "index", it.IndexNumber, 1)
	if it.IsLocked {
		t.Error("locked")
	}
	eqInt(t, "year", it.ProductionYear, 2019)
	eqTime(t, "premiere", it.PremiereDate, date(2019, 11, 8, 0, 0, 0))
	eqTime(t, "dateadded", it.DateCreated, date(2020, 6, 14, 17, 26, 51))
	if len(r.People) != 10 || len(byType(r.People, "Actor")) != 10 {
		t.Errorf("people %d", len(r.People))
	}
	for _, a := range r.People {
		if a.Role == "Nini" {
			eqStr(t, "nini", a.Name, "Olivia Rodrigo")
			eqInt(t, "order", a.SortOrder, 0)
			eqStr(t, "img", a.ImageURL, "/config/metadata/People/O/Olivia Rodrigo/poster.jpg")
		}
	}
}

func TestMusicAlbumNfo(t *testing.T) {
	r := parseFile(t, KindMusicAlbum, "The Best of 1980-1990.nfo", []string{"MusicBrainzArtist"}, nil)
	it := r.Item
	eqStr(t, "name", it.Name, "The Best of 1980-1990")
	eqInt(t, "year", it.ProductionYear, 1989)
	if len(it.Genres) != 1 || it.Genres[0] != "Pop" {
		t.Errorf("genres %v", it.Genres)
	}
	if !has(it.Tags, "Rock/Pop") {
		t.Errorf("tags %v", it.Tags)
	}
	if !strings.HasPrefix(it.Overview, "The Best of 1980-1990 is the first greatest hits compilation") || !strings.Contains(it.Overview, "2002.\nA limited edition") || !strings.HasSuffix(it.Overview, "and Early Demos.") {
		t.Errorf("overview %q", it.Overview)
	}
}

func TestMusicArtistNfo(t *testing.T) {
	r := parseFile(t, KindMusicArtist, "U2.nfo", []string{"MusicBrainzArtist"}, nil)
	it := r.Item
	eqStr(t, "name", it.Name, "U2")
	eqStr(t, "sort", it.SortName, "U2")
	eqStr(t, "mbid", it.ProviderIDs["MusicBrainzArtist"], "a3cb23fc-acd3-4ce0-8f36-1e5aa6a18432")
	if len(it.Genres) != 1 || it.Genres[0] != "Rock" {
		t.Errorf("genres %v", it.Genres)
	}
}

func TestSeriesSeasonNames(t *testing.T) {
	data := []byte(`<tvshow><title>X</title><namedseason number="1">Pilot Season</namedseason><namedseason number="2">Two</namedseason></tvshow>`)
	r := Parse(KindSeriesSeasonNames, data, Options{}, ip(2))
	eqStr(t, "season name", r.Item.Name, "Two")
}

func TestMovieNfoLocations(t *testing.T) {
	paths := MovieNfoPaths(MovieInfo{Path: "/media/movies/Avengers Endgame.mp4", IsInMixedFolder: true, IsMovie: true, VideoType: "VideoFile"})
	if len(paths) != 1 || paths[0] != "/media/movies/Avengers Endgame.nfo" {
		t.Errorf("mixed %v", paths)
	}
	paths = MovieNfoPaths(MovieInfo{Path: "/media/movies/Avengers Endgame/Avengers Endgame.mp4", IsMovie: true, VideoType: "VideoFile"})
	if len(paths) != 2 || !has(paths, "/media/movies/Avengers Endgame/Avengers Endgame.nfo") || !has(paths, "/media/movies/Avengers Endgame/movie.nfo") {
		t.Errorf("separate %v", paths)
	}
	paths = MovieNfoPaths(MovieInfo{Path: "/media/movies/Avengers Endgame", IsMovie: true, VideoType: "Dvd"})
	if len(paths) != 3 || !has(paths, "/media/movies/Avengers Endgame/Avengers Endgame.nfo") || !has(paths, "/media/movies/Avengers Endgame/VIDEO_TS/VIDEO_TS.nfo") || !has(paths, "/media/movies/Avengers Endgame/movie.nfo") {
		t.Errorf("dvd %v", paths)
	}
}
