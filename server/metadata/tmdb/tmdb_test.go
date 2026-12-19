package tmdb

import (
	"net/url"
	"strings"
	"testing"
)

func TestUtils(t *testing.T) {
	for in, want := range map[string]string{"en-us": "en-US", "pt-br": "pt-BR", "de-CH": "de", "fr": "fr", "": ""} {
		if got := NormalizeLanguage(in, ""); got != want {
			t.Errorf("NormalizeLanguage(%q)=%q want %q", in, got, want)
		}
	}
	if got := NormalizeLanguage("es-419", "AR"); got != "es-AR" {
		t.Errorf("es-419 AR: %q", got)
	}
	if got := ImageLanguagesParam("en-US", ""); got != "en-US,en,null,en" {
		// en-US != "en", so English is appended again (upstream behaviour)
		t.Errorf("ImageLanguagesParam en-US: %q", got)
	}
	if got := ImageLanguagesParam("en", ""); got != "en,null" {
		t.Errorf("ImageLanguagesParam en: %q", got)
	}
	if got := ImageLanguagesParam("de", ""); got != "de,null,en" {
		t.Errorf("ImageLanguagesParam de: %q", got)
	}
	if BuildParentalRating("US", "PG-13") != "PG-13" || BuildParentalRating("DE", "12") != "FSK-12" || BuildParentalRating("GB", "15") != "GB-15" {
		t.Error("BuildParentalRating")
	}
	if got := CleanName("Spider-Man: Far From Home"); got != "Spider Man Far From Home" {
		t.Errorf("CleanName %q", got)
	}
	if AdjustImageLanguage("en", "en-US") != "en-US" || AdjustImageLanguage("xx", "en") != "" {
		t.Error("AdjustImageLanguage")
	}
	if MapCrewToPersonType("Writing", "Screenplay") != "Writer" || MapCrewToPersonType("Sound", "Mixer") != "" {
		t.Error("MapCrewToPersonType")
	}
}

func TestOrderByLanguage(t *testing.T) {
	imgs := []RemoteImage{{URL: "fr", Language: "fr", Rating: 9}, {URL: "en", Language: "en", Rating: 5}, {URL: "none", Rating: 1}, {URL: "de", Language: "de", Rating: 2}, {URL: "de2", Language: "de", Rating: 8}}
	got := OrderByLanguage(imgs, "de")
	var urls []string
	for _, i := range got {
		urls = append(urls, i.URL)
	}
	if strings.Join(urls, ",") != "de2,de,none,en,fr" {
		t.Errorf("order %v", urls)
	}
}

const movieJSON = `{"id":27205,"title":"Inception","original_title":"Inception","original_language":"en","overview":"A thief.\n\nDreams.","tagline":"Your mind","imdb_id":"tt1375666",
"release_date":"2010-07-15","vote_average":8.369,"genres":[{"id":1,"name":"Action"},{"id":2,"name":"Science Fiction"}],
"production_companies":[{"id":1,"name":"Legendary"}],"production_countries":[{"name":"United States of America"}],
"belongs_to_collection":null,
"releases":{"countries":[{"iso_3166_1":"DE","certification":"12"},{"iso_3166_1":"US","certification":"PG-13"}]},
"keywords":{"keywords":[{"id":1,"name":"dream"}]},
"credits":{"cast":[{"id":6193,"name":"Leonardo DiCaprio","character":"Cobb","order":0,"profile_path":"/leo.jpg"},{"id":2,"name":"Ken Watanabe","character":"Saito","order":1,"profile_path":null}],
"crew":[{"id":525,"name":"Christopher Nolan","department":"Directing","job":"Director","profile_path":"/cn.jpg"},{"id":525,"name":"Christopher Nolan","department":"Writing","job":"Screenplay"},{"id":9,"name":"Hans Zimmer","department":"Sound","job":"Original Music Composer"}]},
"videos":{"results":[{"key":"abc","name":"Teaser","site":"YouTube","type":"Teaser"},{"key":"xyz","name":"Trailer","site":"YouTube","type":"Trailer"}]},
"images":{"posters":[{"file_path":"/p1.jpg","iso_639_1":"fr","vote_average":9,"width":2000,"height":3000},{"file_path":"/p2.jpg","iso_639_1":"en","vote_average":5,"width":2000,"height":3000}],
"backdrops":[{"file_path":"/b1.jpg","iso_639_1":null,"vote_average":6,"width":3840,"height":2160}],"logos":[]}}`

func TestMovieMetadata(t *testing.T) {
	var calls []string
	Requester = func(u string) (int, []byte, map[string]string, error) {
		calls = append(calls, u)
		pu, _ := url.Parse(u)
		switch {
		case strings.HasSuffix(pu.Path, "/search/movie"):
			if pu.Query().Get("query") != "Inception" || pu.Query().Get("year") != "2010" {
				t.Errorf("search query %s", pu.RawQuery)
			}
			return 200, []byte(`{"results":[{"id":27205,"title":"Inception","release_date":"2010-07-15"}]}`), nil, nil
		case strings.HasSuffix(pu.Path, "/movie/27205"):
			if !strings.Contains(pu.Query().Get("append_to_response"), "credits") || pu.Query().Get("language") != "en-US" {
				t.Errorf("movie query %s", pu.RawQuery)
			}
			return 200, []byte(movieJSON), nil, nil
		}
		return 404, nil, nil, nil
	}
	defer func() { Requester = nil }()
	c := NewClient(DefaultConfig)
	res, err := c.GetMetadata(LookupInfo{Kind: "Movie", Name: "Inception (2010)", Language: "en-US", Country: "US"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.HasMetadata || res.OriginalLanguage != "en" || res.Name != "Inception" || res.Overview != "A thief.\nDreams." || res.OfficialRating != "PG-13" ||
		res.ProviderIDs["Tmdb"] != "27205" || res.ProviderIDs["Imdb"] != "tt1375666" || *res.ProductionYear != 2010 {
		t.Errorf("result %+v", res)
	}
	if len(res.People) != 4 {
		t.Errorf("people %+v", res.People)
	}
	if res.People[0].Name != "Leonardo DiCaprio" || res.People[0].ImageURL != "https://image.tmdb.org/t/p/original/leo.jpg" {
		t.Errorf("actor %+v", res.People[0])
	}
	if len(res.Trailers) != 2 || res.Trailers[0].URL != "https://www.youtube.com/watch?v=xyz" {
		t.Errorf("trailers %+v", res.Trailers)
	}
	best := OrderByLanguage(res.Images, "en-US")
	if best[0].URL != "https://image.tmdb.org/t/p/original/b1.jpg" && best[0].Type != "Backdrop" {
		t.Logf("images %+v", best)
	}
	// cached: a second call makes no new request
	n := len(calls)
	if _, err := c.GetMetadata(LookupInfo{Kind: "Movie", Name: "Inception (2010)", Language: "en-US", Country: "US"}); err != nil || len(calls) != n {
		t.Errorf("cache miss: %d -> %d", n, len(calls))
	}
}

func TestRateLimit(t *testing.T) {
	Requester = func(u string) (int, []byte, map[string]string, error) {
		return 429, nil, map[string]string{"retry-after": "7"}, nil
	}
	defer func() { Requester = nil }()
	_, err := NewClient(DefaultConfig).GetMetadata(LookupInfo{Kind: "Movie", Name: "X"})
	rl, ok := err.(*ErrRateLimited)
	if !ok || rl.RetryAfter.Seconds() != 7 {
		t.Errorf("err %v", err)
	}
}

func TestSeriesOriginalLanguage(t *testing.T) {
	previous := Requester
	t.Cleanup(func() { Requester = previous })
	Requester = func(string) (int, []byte, map[string]string, error) {
		return 200, []byte(`{"id":42,"name":"Example","original_language":"fr"}`), nil, nil
	}
	result, err := NewClient(DefaultConfig).GetMetadata(LookupInfo{Kind: "Series", ProviderIDs: map[string]string{"Tmdb": "42"}, Language: "en-US"})
	if err != nil {
		t.Fatal(err)
	}
	if result.OriginalLanguage != "fr" {
		t.Fatalf("original language: %q", result.OriginalLanguage)
	}
}
