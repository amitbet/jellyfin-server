// Package tmdb is the remote metadata provider for movies, series, seasons,
// episodes, people and collections, using the TMDb v3 API through
// wasmserver.Net (server.net connect list must allow api.themoviedb.org).
//
// Port of MediaBrowser.Providers/Plugins/Tmdb: TmdbUtils.cs,
// TmdbClientManager.cs (the TMDbLib calls it makes, as plain REST),
// Movies/TmdbMovieProvider.cs + TmdbMovieImageProvider.cs,
// TV/TmdbSeriesProvider.cs, TmdbSeasonProvider.cs, TmdbEpisodeProvider.cs
// (+ image providers), People/TmdbPersonProvider.cs (+ image provider) and
// BoxSets/TmdbBoxSetProvider.cs (+ image provider), plus
// MediaBrowser.Model/Extensions/EnumerableExtensions.OrderByLanguageDescending.
package tmdb

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
)

const (
	// APIKey is TmdbUtils.ApiKey (Jellyfin's built-in key).
	APIKey = "4219e299c89411838049ab0dab19ebd5"
	// BaseURL is the TMDb v3 API root.
	BaseURL = "https://api.themoviedb.org/3/"
	// ImageBaseURL is the secure image base TMDbLib's GetImageUrl uses.
	ImageBaseURL = "https://image.tmdb.org/t/p/"
	// ProviderName is TmdbUtils.ProviderName.
	ProviderName = "TheMovieDb"
)

// ErrRateLimited reports HTTP 429; RetryAfter says when to try again.
type ErrRateLimited struct{ RetryAfter time.Duration }

func (e *ErrRateLimited) Error() string { return "tmdb: rate limited" }

// Config mirrors the plugin's PluginConfiguration defaults.
type Config struct {
	APIKey                                                     string
	IncludeAdult                                               bool
	ExcludeTagsSeries                                          bool
	ExcludeTagsMovies                                          bool
	ImportSeasonName                                           bool
	MaxCastMembers                                             int
	MaxCrewMembers                                             int
	HideMissingCastMembers                                     bool
	HideMissingCrewMembers                                     bool
	PosterSize, BackdropSize, LogoSize, ProfileSize, StillSize string
}

// DefaultConfig is PluginConfiguration's defaults.
var DefaultConfig = Config{MaxCastMembers: 15, MaxCrewMembers: 15}

// Requester sends one GET; tests replace it.
var Requester = func(u string) (int, []byte, map[string]string, error) {
	resp, err := wasmserver.Net.Request(wasmserver.NetRequest{URL: u, Method: "GET", Headers: map[string]string{"Accept": "application/json"}, TimeoutMs: 15000})
	if err != nil {
		return 0, nil, nil, err
	}
	b, err := resp.Bytes()
	return resp.Status, b, resp.Headers, err
}

// Client is a TMDb client with a per-instance response cache and request
// budget (the caller creates one per job batch).
type Client struct {
	Config   Config
	cache    map[string][]byte
	Requests int
	// MaxRequests bounds the HTTP calls of this client (0 = unlimited).
	MaxRequests int
}

// NewClient creates a client.
func NewClient(cfg Config) *Client {
	if cfg.MaxCastMembers == 0 {
		cfg.MaxCastMembers = 15
	}
	if cfg.MaxCrewMembers == 0 {
		cfg.MaxCrewMembers = 15
	}
	return &Client{Config: cfg, cache: map[string][]byte{}}
}

// ErrBudget is returned when MaxRequests is reached.
var ErrBudget = errors.New("tmdb: request budget used")

func (c *Client) get(path string, params url.Values, out any) error {
	if params == nil {
		params = url.Values{}
	}
	key := c.Config.APIKey
	if key == "" {
		key = APIKey
	}
	params.Set("api_key", key)
	u := BaseURL + path + "?" + params.Encode()
	if b, ok := c.cache[u]; ok {
		return json.Unmarshal(b, out)
	}
	if c.MaxRequests > 0 && c.Requests >= c.MaxRequests {
		return ErrBudget
	}
	c.Requests++
	status, body, headers, err := Requester(u)
	if err != nil {
		return err
	}
	switch {
	case status == 429:
		retry := 10 * time.Second
		for k, v := range headers {
			if strings.EqualFold(k, "Retry-After") {
				if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
					retry = time.Duration(n) * time.Second
				}
			}
		}
		return &ErrRateLimited{RetryAfter: retry}
	case status == 404:
		return errNotFound
	case status < 200 || status >= 300:
		return fmt.Errorf("tmdb: HTTP %d for %s", status, path)
	}
	c.cache[u] = body
	return json.Unmarshal(body, out)
}

var errNotFound = errors.New("tmdb: not found")

// IsNotFound reports a 404.
func IsNotFound(err error) bool { return errors.Is(err, errNotFound) }

// ---- TmdbUtils ----

var nonWordRe = regexp.MustCompile(`[^\p{L}\p{Mn}\p{Nd}\p{Pc}·]+|_+`)

// CleanName is TmdbUtils.CleanName ([\W_-[·]]+ → " ").
func CleanName(name string) string {
	out := nonWordRe.ReplaceAllString(name, " ")
	return out
}

// NormalizeLanguage is TmdbUtils.NormalizeLanguage.
func NormalizeLanguage(language, countryCode string) string {
	if language == "" {
		return language
	}
	if strings.EqualFold(language, "es-419") && countryCode != "" {
		if strings.EqualFold(countryCode, "AR") {
			language = "es-AR"
		} else {
			language = "es-MX"
		}
	}
	parts := strings.Split(language, "-")
	if len(parts) == 2 {
		if strings.EqualFold(parts[1], "CH") {
			return parts[0]
		}
		language = parts[0] + "-" + strings.ToUpper(parts[1])
	}
	return language
}

// ImageLanguagesParam is TmdbUtils.GetImageLanguagesParam.
func ImageLanguagesParam(preferred, countryCode string) string {
	var langs []string
	if preferred != "" {
		preferred = NormalizeLanguage(preferred, countryCode)
		langs = append(langs, preferred)
		if len(preferred) == 5 {
			langs = append(langs, preferred[:2])
		}
	}
	langs = append(langs, "null")
	if !strings.EqualFold(preferred, "en") {
		langs = append(langs, "en")
	}
	return strings.Join(langs, ",")
}

// AdjustImageLanguage is TmdbUtils.AdjustImageLanguage.
func AdjustImageLanguage(imageLanguage, requestLanguage string) string {
	if imageLanguage != "" && requestLanguage != "" && len(requestLanguage) > 2 && len(imageLanguage) == 2 &&
		strings.HasPrefix(strings.ToLower(requestLanguage), strings.ToLower(imageLanguage)) {
		return requestLanguage
	}
	if strings.EqualFold(imageLanguage, "xx") {
		return ""
	}
	return imageLanguage
}

// BuildParentalRating is TmdbUtils.BuildParentalRating.
func BuildParentalRating(countryCode, rating string) string {
	prefix := countryCode + "-"
	if strings.EqualFold(countryCode, "US") {
		prefix = ""
	}
	r := prefix + rating
	if strings.HasPrefix(strings.ToUpper(r), "DE-") {
		r = "FSK-" + r[3:]
	}
	return r
}

// MapCrewToPersonType is TmdbUtils.MapCrewToPersonType ("" = Unknown).
func MapCrewToPersonType(department, job string) string {
	switch {
	case strings.EqualFold(department, "directing") && strings.EqualFold(job, "director"):
		return "Director"
	case strings.EqualFold(department, "production") && strings.EqualFold(job, "producer"):
		return "Producer"
	case strings.EqualFold(department, "writing") && (strings.EqualFold(job, "writer") || strings.EqualFold(job, "screenplay")):
		return "Writer"
	}
	return ""
}

// IsTrailerType is TmdbUtils.IsTrailerType.
func IsTrailerType(v Video) bool {
	return strings.EqualFold(v.Site, "youtube") && (strings.EqualFold(v.Type, "trailer") || strings.EqualFold(v.Type, "teaser"))
}

// ImageURL is TmdbClientManager.GetUrl.
func ImageURL(size, path string) string {
	if path == "" {
		return ""
	}
	if size == "" {
		size = "original"
	}
	return ImageBaseURL + size + path
}

// ---- API shapes (the subset the providers read) ----

// ImageData is a TMDb image.
type ImageData struct {
	FilePath    string  `json:"file_path"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	Language    *string `json:"iso_639_1"`
	VoteAverage float64 `json:"vote_average"`
	VoteCount   int     `json:"vote_count"`
	AspectRatio float64 `json:"aspect_ratio"`
}

// Images is the "images" append.
type Images struct {
	Posters   []ImageData `json:"posters"`
	Backdrops []ImageData `json:"backdrops"`
	Logos     []ImageData `json:"logos"`
	Profiles  []ImageData `json:"profiles"`
	Stills    []ImageData `json:"stills"`
}

// Cast is a cast member.
type Cast struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	Order       int    `json:"order"`
	ProfilePath string `json:"profile_path"`
}

// Crew is a crew member.
type Crew struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Department  string `json:"department"`
	Job         string `json:"job"`
	ProfilePath string `json:"profile_path"`
}

// Credits is the "credits" append.
type Credits struct {
	Cast       []Cast `json:"cast"`
	Crew       []Crew `json:"crew"`
	GuestStars []Cast `json:"guest_stars"`
}

// Video is a TMDb video.
type Video struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Site string `json:"site"`
	Type string `json:"type"`
}

// NamedItem is {id, name}.
type NamedItem struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// ExternalIDs is the "external_ids" append.
type ExternalIDs struct {
	ImdbID   string `json:"imdb_id"`
	TvdbID   *int   `json:"tvdb_id"`
	TvrageID *int   `json:"tvrage_id"`
}

// Movie is GET /movie/{id}.
type Movie struct {
	OriginalLanguage    string      `json:"original_language"`
	ID                  int         `json:"id"`
	Title               string      `json:"title"`
	OriginalTitle       string      `json:"original_title"`
	Overview            string      `json:"overview"`
	Tagline             string      `json:"tagline"`
	ImdbID              string      `json:"imdb_id"`
	ReleaseDate         string      `json:"release_date"`
	VoteAverage         float64     `json:"vote_average"`
	Runtime             *int        `json:"runtime"`
	Genres              []NamedItem `json:"genres"`
	ProductionCompanies []NamedItem `json:"production_companies"`
	ProductionCountries []struct {
		Name string `json:"name"`
	} `json:"production_countries"`
	BelongsToCollection *NamedItem `json:"belongs_to_collection"`
	Releases            *struct {
		Countries []struct {
			Iso31661      string `json:"iso_3166_1"`
			Certification string `json:"certification"`
		} `json:"countries"`
	} `json:"releases"`
	Keywords *struct {
		Keywords []NamedItem `json:"keywords"`
	} `json:"keywords"`
	Credits *Credits `json:"credits"`
	Videos  *struct {
		Results []Video `json:"results"`
	} `json:"videos"`
	Images     *Images `json:"images"`
	PosterPath string  `json:"poster_path"`
}

// TvShow is GET /tv/{id}.
type TvShow struct {
	ID             int         `json:"id"`
	Name           string      `json:"name"`
	OriginalName   string      `json:"original_name"`
	Overview       string      `json:"overview"`
	VoteAverage    float64     `json:"vote_average"`
	Networks       []NamedItem `json:"networks"`
	Genres         []NamedItem `json:"genres"`
	Homepage       string      `json:"homepage"`
	EpisodeRunTime []int       `json:"episode_run_time"`
	Status         string      `json:"status"`
	FirstAirDate   string      `json:"first_air_date"`
	LastAirDate    string      `json:"last_air_date"`
	Keywords       *struct {
		Results []NamedItem `json:"results"`
	} `json:"keywords"`
	ExternalIDs    *ExternalIDs `json:"external_ids"`
	ContentRatings *struct {
		Results []struct {
			Iso31661 string `json:"iso_3166_1"`
			Rating   string `json:"rating"`
		} `json:"results"`
	} `json:"content_ratings"`
	Credits *Credits `json:"credits"`
	Videos  *struct {
		Results []Video `json:"results"`
	} `json:"videos"`
	Images       *Images `json:"images"`
	PosterPath   string  `json:"poster_path"`
	OriginalLang string  `json:"original_language"`
}

// TvSeason is GET /tv/{id}/season/{n}.
type TvSeason struct {
	ID          int          `json:"id"`
	Name        string       `json:"name"`
	Overview    string       `json:"overview"`
	AirDate     string       `json:"air_date"`
	ExternalIDs *ExternalIDs `json:"external_ids"`
	Credits     *Credits     `json:"credits"`
	Images      *Images      `json:"images"`
}

// TvEpisode is GET /tv/{id}/season/{n}/episode/{e}.
type TvEpisode struct {
	ID          int          `json:"id"`
	Name        string       `json:"name"`
	Overview    string       `json:"overview"`
	AirDate     string       `json:"air_date"`
	VoteAverage float64      `json:"vote_average"`
	ExternalIDs *ExternalIDs `json:"external_ids"`
	Credits     *Credits     `json:"credits"`
	Videos      *struct {
		Results []Video `json:"results"`
	} `json:"videos"`
	Images *Images `json:"images"`
}

// PersonDetails is GET /person/{id}.
type PersonDetails struct {
	ID           int          `json:"id"`
	Name         string       `json:"name"`
	Biography    string       `json:"biography"`
	Birthday     string       `json:"birthday"`
	Deathday     string       `json:"deathday"`
	PlaceOfBirth string       `json:"place_of_birth"`
	Homepage     string       `json:"homepage"`
	ImdbID       string       `json:"imdb_id"`
	ProfilePath  string       `json:"profile_path"`
	ExternalIDs  *ExternalIDs `json:"external_ids"`
	Images       *Images      `json:"images"`
}

// Collection is GET /collection/{id}.
type Collection struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Overview     string `json:"overview"`
	PosterPath   string `json:"poster_path"`
	BackdropPath string `json:"backdrop_path"`
	Parts        []struct {
		ID          int    `json:"id"`
		Title       string `json:"title"`
		ReleaseDate string `json:"release_date"`
	} `json:"parts"`
	Images *Images `json:"images"`
}

// SearchResult is one search hit (movie, tv, person or collection).
type SearchResult struct {
	ID            int     `json:"id"`
	Title         string  `json:"title"`
	Name          string  `json:"name"`
	OriginalTitle string  `json:"original_title"`
	OriginalName  string  `json:"original_name"`
	ReleaseDate   string  `json:"release_date"`
	FirstAirDate  string  `json:"first_air_date"`
	Overview      string  `json:"overview"`
	PosterPath    string  `json:"poster_path"`
	ProfilePath   string  `json:"profile_path"`
	Popularity    float64 `json:"popularity"`
}

// FindContainer is GET /find/{id}.
type FindContainer struct {
	MovieResults  []SearchResult `json:"movie_results"`
	TvResults     []SearchResult `json:"tv_results"`
	PersonResults []SearchResult `json:"person_results"`
}

// ---- TmdbClientManager ----

func lang(language, country string) url.Values {
	v := url.Values{}
	if l := NormalizeLanguage(language, country); l != "" {
		v.Set("language", l)
	}
	return v
}

// GetMovie is TmdbClientManager.GetMovieAsync.
func (c *Client) GetMovie(id int, language, imageLanguages, country string) (*Movie, error) {
	v := lang(language, country)
	appends := "credits,releases,images,videos"
	if !c.Config.ExcludeTagsMovies {
		appends += ",keywords"
	}
	v.Set("append_to_response", appends)
	if imageLanguages != "" {
		v.Set("include_image_language", imageLanguages)
	}
	var m Movie
	if err := c.get("movie/"+strconv.Itoa(id), v, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// GetCollection is TmdbClientManager.GetCollectionAsync.
func (c *Client) GetCollection(id int, language, imageLanguages, country string) (*Collection, error) {
	v := lang(language, country)
	v.Set("append_to_response", "images")
	if imageLanguages != "" {
		v.Set("include_image_language", imageLanguages)
	}
	var m Collection
	if err := c.get("collection/"+strconv.Itoa(id), v, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// GetSeries is TmdbClientManager.GetSeriesAsync.
func (c *Client) GetSeries(id int, language, imageLanguages, country string) (*TvShow, error) {
	v := lang(language, country)
	appends := "credits,images,external_ids,videos,content_ratings"
	if !c.Config.ExcludeTagsSeries {
		appends += ",keywords"
	}
	v.Set("append_to_response", appends)
	if imageLanguages != "" {
		v.Set("include_image_language", imageLanguages)
	}
	var m TvShow
	if err := c.get("tv/"+strconv.Itoa(id), v, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// GetSeason is TmdbClientManager.GetSeasonAsync.
func (c *Client) GetSeason(tvID, season int, language, imageLanguages, country string) (*TvSeason, error) {
	v := lang(language, country)
	v.Set("append_to_response", "credits,images,external_ids,videos")
	if imageLanguages != "" {
		v.Set("include_image_language", imageLanguages)
	}
	var m TvSeason
	if err := c.get(fmt.Sprintf("tv/%d/season/%d", tvID, season), v, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// GetEpisode is TmdbClientManager.GetEpisodeAsync (episode groups for
// alternate display orders are not ported; aired order is used).
func (c *Client) GetEpisode(tvID, season, episode int, language, imageLanguages, country string) (*TvEpisode, error) {
	v := lang(language, country)
	v.Set("append_to_response", "credits,images,external_ids,videos")
	if imageLanguages != "" {
		v.Set("include_image_language", imageLanguages)
	}
	var m TvEpisode
	if err := c.get(fmt.Sprintf("tv/%d/season/%d/episode/%d", tvID, season, episode), v, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// GetPerson is TmdbClientManager.GetPersonAsync.
func (c *Client) GetPerson(id int, language, country string) (*PersonDetails, error) {
	v := lang(language, country)
	v.Set("append_to_response", "tv_credits,movie_credits,images,external_ids")
	var m PersonDetails
	if err := c.get("person/"+strconv.Itoa(id), v, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// FindByExternalID is TmdbClientManager.FindByExternalIdAsync. source is
// "imdb_id", "tvdb_id" or "tvrage_id".
func (c *Client) FindByExternalID(id, source, language, country string) (*FindContainer, error) {
	v := lang(language, country)
	v.Set("external_source", source)
	var m FindContainer
	if err := c.get("find/"+url.PathEscape(id), v, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

type searchContainer struct {
	Results []SearchResult `json:"results"`
}

func (c *Client) search(kind, name string, year int, yearParam, language, country string, adult bool) ([]SearchResult, error) {
	v := lang(language, country)
	v.Set("query", name)
	if adult || c.Config.IncludeAdult {
		v.Set("include_adult", "true")
	} else {
		v.Set("include_adult", "false")
	}
	if year > 0 && yearParam != "" {
		v.Set(yearParam, strconv.Itoa(year))
	}
	var m searchContainer
	if err := c.get("search/"+kind, v, &m); err != nil {
		return nil, err
	}
	return m.Results, nil
}

// SearchMovie is TmdbClientManager.SearchMovieAsync.
func (c *Client) SearchMovie(name string, year int, language, country string) ([]SearchResult, error) {
	return c.search("movie", name, year, "year", language, country, false)
}

// SearchSeries is TmdbClientManager.SearchSeriesAsync.
func (c *Client) SearchSeries(name string, year int, language, country string) ([]SearchResult, error) {
	return c.search("tv", name, year, "first_air_date_year", language, country, false)
}

// SearchPerson is TmdbClientManager.SearchPersonAsync.
func (c *Client) SearchPerson(name string) ([]SearchResult, error) {
	return c.search("person", name, 0, "", "", "", false)
}

// SearchCollection is TmdbClientManager.SearchCollectionAsync.
func (c *Client) SearchCollection(name, language, country string) ([]SearchResult, error) {
	return c.search("collection", name, 0, "", language, country, false)
}

// ---- images ----

// RemoteImage is RemoteImageInfo.
type RemoteImage struct {
	URL       string
	Type      string
	Language  string
	Width     int
	Height    int
	Rating    float64
	VoteCount int
}

func convertImages(images []ImageData, size, typ, requestLanguage string) []RemoteImage {
	var out []RemoteImage
	for _, im := range images {
		l := ""
		if im.Language != nil {
			l = *im.Language
		}
		ri := RemoteImage{URL: ImageURL(size, im.FilePath), Type: typ, Language: AdjustImageLanguage(l, requestLanguage), Rating: im.VoteAverage, VoteCount: im.VoteCount}
		if size == "" || size == "original" {
			ri.Width, ri.Height = im.Width, im.Height
		}
		out = append(out, ri)
	}
	return out
}

// OrderByLanguage is EnumerableExtensions.OrderByLanguageDescending.
func OrderByLanguage(images []RemoteImage, requested string) []RemoteImage {
	if strings.TrimSpace(requested) == "" {
		requested = "en"
	}
	score := func(i RemoteImage) int {
		switch {
		case strings.EqualFold(requested, i.Language):
			return 4
		case i.Language == "":
			return 3
		case strings.EqualFold(i.Language, "en"):
			return 2
		}
		return 0
	}
	out := append([]RemoteImage(nil), images...)
	sort.SliceStable(out, func(a, b int) bool {
		sa, sb := score(out[a]), score(out[b])
		if sa != sb {
			return sa > sb
		}
		ra, rb := roundTo1(out[a].Rating), roundTo1(out[b].Rating)
		if ra != rb {
			return ra > rb
		}
		return out[a].VoteCount > out[b].VoteCount
	})
	return out
}

func roundTo1(f float64) float64 { return float64(int64(f*10+0.5)) / 10 }

// ParseDate parses a TMDb yyyy-MM-dd date (nil when empty or invalid).
func ParseDate(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil
	}
	return &t
}
