// Port of the TMDb metadata and image providers (TmdbMovieProvider,
// TmdbMovieImageProvider, TmdbSeriesProvider, TmdbSeriesImageProvider,
// TmdbSeasonProvider, TmdbSeasonImageProvider, TmdbEpisodeProvider,
// TmdbEpisodeImageProvider, TmdbPersonProvider, TmdbPersonImageProvider,
// TmdbBoxSetProvider, TmdbBoxSetImageProvider) and their remote search
// (GetSearchResults).
package tmdb

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/jellyfin-server/server/naming"
)

// LookupInfo is ItemLookupInfo (MovieInfo, SeriesInfo, SeasonInfo,
// EpisodeInfo, PersonLookupInfo, BoxSetInfo).
type LookupInfo struct {
	Kind              string // Movie, Series, Season, Episode, Person, BoxSet
	Name              string
	Year              *int
	ProviderIDs       map[string]string
	SeriesProviderIDs map[string]string
	Language          string
	Country           string
	IndexNumber       *int
	ParentIndexNumber *int
	IndexNumberEnd    *int
}

// Person is a PersonInfo with its image and TMDb id.
type Person struct {
	Name      string
	Role      string
	Type      string
	SortOrder *int
	ImageURL  string
	TmdbID    string
}

// Trailer is a MediaUrl.
type Trailer struct{ URL, Name string }

// Result is MetadataResult<T> plus the item's remote images.
type Result struct {
	HasMetadata         bool
	Name                string
	OriginalTitle       string
	OriginalLanguage    string
	Overview            string
	Tagline             string
	OfficialRating      string
	Status              string
	HomePageURL         string
	CollectionName      string
	CommunityRating     *float64
	PremiereDate        *time.Time
	EndDate             *time.Time
	ProductionYear      *int
	RunTimeTicks        *int64
	IndexNumber         *int
	ParentIndexNumber   *int
	Genres              []string
	Studios             []string
	Tags                []string
	ProductionLocations []string
	ProviderIDs         map[string]string
	People              []Person
	Trailers            []Trailer
	Images              []RemoteImage
}

func (r *Result) setID(name, value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	if r.ProviderIDs == nil {
		r.ProviderIDs = map[string]string{}
	}
	r.ProviderIDs[name] = value
}

func f64(v float64) *float64 { f := float64(float32(v)); return &f }

func yearOf(t *time.Time) *int {
	if t == nil {
		return nil
	}
	y := t.Year()
	return &y
}

func idOf(m map[string]string, k string) string {
	for key, v := range m {
		if strings.EqualFold(key, k) {
			return v
		}
	}
	return ""
}

// ParseName is LibraryManager.ParseName: (name, year).
func ParseName(name string) (string, *int) {
	o := naming.DefaultOptions()
	r := naming.CleanDateTime(name, o)
	n := r.Name
	if c, ok := naming.TryCleanString(n, o); ok {
		n = c
	}
	return n, r.Year
}

// GetMetadata runs the provider for info.Kind.
func (c *Client) GetMetadata(info LookupInfo) (*Result, error) {
	switch info.Kind {
	case "Movie":
		return c.movieMetadata(info)
	case "Series":
		return c.seriesMetadata(info)
	case "Season":
		return c.seasonMetadata(info)
	case "Episode":
		return c.episodeMetadata(info)
	case "Person":
		return c.personMetadata(info)
	case "BoxSet":
		return c.boxSetMetadata(info)
	}
	return &Result{}, nil
}

func (c *Client) addCredits(res *Result, credits *Credits, guests bool) {
	if credits == nil {
		return
	}
	cfg := c.Config
	cast := append([]Cast(nil), credits.Cast...)
	sort.SliceStable(cast, func(i, j int) bool { return cast[i].Order < cast[j].Order })
	add := func(list []Cast, typ string) {
		n := 0
		for _, a := range list {
			if cfg.HideMissingCastMembers && a.ProfilePath == "" {
				continue
			}
			if n >= cfg.MaxCastMembers {
				break
			}
			n++
			if strings.TrimSpace(a.Name) == "" {
				continue
			}
			order := a.Order
			p := Person{Name: strings.TrimSpace(a.Name), Role: strings.TrimSpace(a.Character), Type: typ, SortOrder: &order, ImageURL: ImageURL(cfg.ProfileSize, a.ProfilePath)}
			if a.ID > 0 {
				p.TmdbID = strconv.Itoa(a.ID)
			}
			res.People = addPerson(res.People, p)
		}
	}
	add(cast, "Actor")
	if guests {
		g := append([]Cast(nil), credits.GuestStars...)
		sort.SliceStable(g, func(i, j int) bool { return g[i].Order < g[j].Order })
		add(g, "GuestStar")
	}
	n := 0
	for _, cr := range credits.Crew {
		typ := MapCrewToPersonType(cr.Department, cr.Job)
		if typ == "" {
			continue
		}
		if cfg.HideMissingCrewMembers && cr.ProfilePath == "" {
			continue
		}
		if n >= cfg.MaxCrewMembers {
			break
		}
		n++
		if strings.TrimSpace(cr.Name) == "" {
			continue
		}
		p := Person{Name: strings.TrimSpace(cr.Name), Role: strings.TrimSpace(cr.Job), Type: typ, ImageURL: ImageURL(cfg.ProfileSize, cr.ProfilePath)}
		if cr.ID > 0 {
			p.TmdbID = strconv.Itoa(cr.ID)
		}
		res.People = addPerson(res.People, p)
	}
}

// addPerson is PeopleHelper.AddPerson (dedupe by name and type).
func addPerson(people []Person, p Person) []Person {
	switch {
	case strings.EqualFold(p.Role, "GuestStar"):
		p.Type = "GuestStar"
	case strings.EqualFold(p.Role, "Director"):
		p.Type = "Director"
	case strings.EqualFold(p.Role, "Producer"):
		p.Type = "Producer"
	case strings.EqualFold(p.Role, "Writer"):
		p.Type = "Writer"
	}
	for i := range people {
		e := &people[i]
		if !strings.EqualFold(e.Name, p.Name) {
			continue
		}
		if p.Type == "GuestStar" && e.Type == "Actor" {
			e.Type = "GuestStar"
			return people
		}
		if p.Type == "Actor" && (e.Type == "Actor" || e.Type == "GuestStar") || e.Type == p.Type {
			if e.Role == "" {
				e.Role = p.Role
			}
			if p.SortOrder != nil {
				e.SortOrder = p.SortOrder
			}
			if p.ImageURL != "" {
				e.ImageURL = p.ImageURL
			}
			return people
		}
	}
	return append(people, p)
}

func trailers(videos []Video) []Trailer {
	sorted := append([]Video(nil), videos...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return strings.EqualFold(sorted[i].Type, "trailer") && !strings.EqualFold(sorted[j].Type, "trailer")
	})
	var out []Trailer
	for _, v := range sorted {
		if IsTrailerType(v) {
			out = append(out, Trailer{URL: "https://www.youtube.com/watch?v=" + v.Key, Name: v.Name})
		}
	}
	return out
}

// ---- movies ----

func (c *Client) movieMetadata(info LookupInfo) (*Result, error) {
	tmdbID := idOf(info.ProviderIDs, "Tmdb")
	imdbID := idOf(info.ProviderIDs, "Imdb")
	if tmdbID == "" && imdbID == "" {
		name, year := ParseName(info.Name)
		y := 0
		if info.Year != nil {
			y = *info.Year
		} else if year != nil {
			y = *year
		}
		results, err := c.SearchMovie(CleanName(name), y, info.Language, info.Country)
		if err != nil {
			return nil, err
		}
		if len(results) > 0 {
			tmdbID = strconv.Itoa(results[0].ID)
		}
	}
	if tmdbID == "" && imdbID != "" {
		f, err := c.FindByExternalID(imdbID, "imdb_id", info.Language, info.Country)
		if err != nil && !IsNotFound(err) {
			return nil, err
		}
		if f != nil && len(f.MovieResults) > 0 {
			tmdbID = strconv.Itoa(f.MovieResults[0].ID)
		}
	}
	id, err := strconv.Atoi(tmdbID)
	if err != nil {
		return &Result{}, nil
	}
	m, err := c.GetMovie(id, info.Language, ImageLanguagesParam(info.Language, info.Country), info.Country)
	if err != nil {
		if IsNotFound(err) {
			return &Result{}, nil
		}
		return nil, err
	}
	res := &Result{HasMetadata: true, Name: m.Title, OriginalLanguage: m.OriginalLanguage, OriginalTitle: m.OriginalTitle, Tagline: m.Tagline,
		Overview: strings.ReplaceAll(m.Overview, "\n\n", "\n")}
	if res.Name == "" {
		res.Name = m.OriginalTitle
	}
	for _, pc := range m.ProductionCountries {
		res.ProductionLocations = append(res.ProductionLocations, pc.Name)
	}
	res.setID("Tmdb", tmdbID)
	res.setID("Imdb", m.ImdbID)
	if m.BelongsToCollection != nil {
		res.setID("TmdbCollection", strconv.Itoa(m.BelongsToCollection.ID))
		res.CollectionName = m.BelongsToCollection.Name
	}
	res.CommunityRating = f64(m.VoteAverage)
	if m.Releases != nil {
		var ours, us string
		for _, rel := range m.Releases.Countries {
			if strings.TrimSpace(rel.Certification) == "" {
				continue
			}
			if ours == "" && strings.EqualFold(rel.Iso31661, info.Country) {
				ours = BuildParentalRating(rel.Iso31661, rel.Certification)
			}
			if us == "" && strings.EqualFold(rel.Iso31661, "US") {
				us = rel.Certification
			}
		}
		if ours != "" {
			res.OfficialRating = ours
		} else {
			res.OfficialRating = us
		}
	}
	res.PremiereDate = ParseDate(m.ReleaseDate)
	res.ProductionYear = yearOf(res.PremiereDate)
	for _, s := range m.ProductionCompanies {
		res.Studios = append(res.Studios, s.Name)
	}
	for _, g := range m.Genres {
		if g := strings.TrimSpace(g.Name); g != "" {
			res.Genres = appendUnique(res.Genres, g)
		}
	}
	if m.Keywords != nil {
		for _, k := range m.Keywords.Keywords {
			res.Tags = appendUnique(res.Tags, k.Name)
		}
	}
	c.addCredits(res, m.Credits, false)
	if m.Videos != nil {
		res.Trailers = trailers(m.Videos.Results)
	}
	// The language-filtered images list can omit the movie's default poster.
	if (m.Images == nil || len(m.Images.Posters) == 0) && m.PosterPath != "" {
		res.Images = append(res.Images, RemoteImage{URL: ImageURL(c.Config.PosterSize, m.PosterPath), Type: "Primary"})
	}
	if m.Images != nil {
		res.Images = append(res.Images, convertImages(m.Images.Posters, c.Config.PosterSize, "Primary", info.Language)...)
		res.Images = append(res.Images, convertImages(m.Images.Backdrops, c.Config.BackdropSize, "Backdrop", info.Language)...)
		res.Images = append(res.Images, convertImages(m.Images.Logos, c.Config.LogoSize, "Logo", info.Language)...)
	}
	return res, nil
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return list
		}
	}
	return append(list, v)
}

// ---- series ----

func (c *Client) seriesMetadata(info LookupInfo) (*Result, error) {
	tmdbID := idOf(info.ProviderIDs, "Tmdb")
	find := func(id, source string) error {
		f, err := c.FindByExternalID(id, source, info.Language, info.Country)
		if err != nil && !IsNotFound(err) {
			return err
		}
		if f != nil && len(f.TvResults) > 0 {
			tmdbID = strconv.Itoa(f.TvResults[0].ID)
		}
		return nil
	}
	if imdb := idOf(info.ProviderIDs, "Imdb"); tmdbID == "" && imdb != "" {
		if err := find(imdb, "imdb_id"); err != nil {
			return nil, err
		}
	}
	if tvdb := idOf(info.ProviderIDs, "Tvdb"); tmdbID == "" && tvdb != "" {
		if err := find(tvdb, "tvdb_id"); err != nil {
			return nil, err
		}
	}
	if tmdbID == "" {
		name, year := ParseName(info.Name)
		y := 0
		if info.Year != nil {
			y = *info.Year
		} else if year != nil {
			y = *year
		}
		results, err := c.SearchSeries(CleanName(name), y, info.Language, info.Country)
		if err != nil {
			return nil, err
		}
		if len(results) > 0 {
			tmdbID = strconv.Itoa(results[0].ID)
		}
	}
	id, err := strconv.Atoi(tmdbID)
	if err != nil {
		return &Result{}, nil
	}
	s, err := c.GetSeries(id, info.Language, ImageLanguagesParam(info.Language, info.Country), info.Country)
	if err != nil {
		if IsNotFound(err) {
			return &Result{}, nil
		}
		return nil, err
	}
	res := &Result{HasMetadata: true, Name: s.Name, OriginalLanguage: s.OriginalLang, OriginalTitle: s.OriginalName, Overview: s.Overview, HomePageURL: s.Homepage}
	res.setID("Tmdb", strconv.Itoa(s.ID))
	res.CommunityRating = f64(s.VoteAverage)
	for _, n := range s.Networks {
		res.Studios = append(res.Studios, n.Name)
	}
	for _, g := range s.Genres {
		res.Genres = append(res.Genres, g.Name)
	}
	if s.Keywords != nil {
		for _, k := range s.Keywords.Results {
			res.Tags = appendUnique(res.Tags, k.Name)
		}
	}
	if len(s.EpisodeRunTime) > 0 {
		t := int64(s.EpisodeRunTime[0]) * 60 * 10_000_000
		res.RunTimeTicks = &t
	} else {
		var zero int64
		res.RunTimeTicks = &zero
	}
	if st, ok := naming.TryParseSeriesStatus(s.Status); ok {
		res.Status = string(st)
	}
	res.EndDate = ParseDate(s.LastAirDate)
	res.PremiereDate = ParseDate(s.FirstAirDate)
	if ids := s.ExternalIDs; ids != nil {
		res.setID("Imdb", ids.ImdbID)
		if ids.TvrageID != nil {
			res.setID("TvRage", strconv.Itoa(*ids.TvrageID))
		}
		if ids.TvdbID != nil {
			res.setID("Tvdb", strconv.Itoa(*ids.TvdbID))
		}
	}
	if s.ContentRatings != nil {
		var ours, us, first string
		for i, cr := range s.ContentRatings.Results {
			if i == 0 {
				first = cr.Rating
			}
			if ours == "" && strings.EqualFold(cr.Iso31661, info.Country) {
				ours = BuildParentalRating(cr.Iso31661, cr.Rating)
			}
			if us == "" && strings.EqualFold(cr.Iso31661, "US") {
				us = cr.Rating
			}
		}
		switch {
		case ours != "":
			res.OfficialRating = ours
		case us != "":
			res.OfficialRating = us
		default:
			res.OfficialRating = first
		}
	}
	if s.Videos != nil {
		for _, v := range s.Videos.Results {
			if IsTrailerType(v) {
				res.Trailers = append(res.Trailers, Trailer{URL: "https://www.youtube.com/watch?v=" + v.Key})
			}
		}
	}
	c.addCredits(res, s.Credits, false)
	if s.Images != nil {
		res.Images = append(res.Images, convertImages(s.Images.Posters, c.Config.PosterSize, "Primary", info.Language)...)
		res.Images = append(res.Images, convertImages(s.Images.Backdrops, c.Config.BackdropSize, "Backdrop", info.Language)...)
		res.Images = append(res.Images, convertImages(s.Images.Logos, c.Config.LogoSize, "Logo", info.Language)...)
	}
	return res, nil
}

func (c *Client) seasonMetadata(info LookupInfo) (*Result, error) {
	seriesID := idOf(info.SeriesProviderIDs, "Tmdb")
	if strings.TrimSpace(seriesID) == "" || info.IndexNumber == nil {
		return &Result{}, nil
	}
	sid, err := strconv.Atoi(seriesID)
	if err != nil {
		return &Result{}, nil
	}
	s, err := c.GetSeason(sid, *info.IndexNumber, info.Language, ImageLanguagesParam(info.Language, info.Country), info.Country)
	if err != nil {
		if IsNotFound(err) {
			return &Result{}, nil
		}
		return nil, err
	}
	res := &Result{HasMetadata: true, Overview: s.Overview, IndexNumber: info.IndexNumber}
	res.PremiereDate = ParseDate(s.AirDate)
	res.ProductionYear = yearOf(res.PremiereDate)
	if c.Config.ImportSeasonName {
		res.Name = s.Name
	}
	if s.ExternalIDs != nil && s.ExternalIDs.TvdbID != nil {
		res.setID("Tvdb", strconv.Itoa(*s.ExternalIDs.TvdbID))
	}
	c.addCredits(res, s.Credits, false)
	if s.Images != nil {
		res.Images = append(res.Images, convertImages(s.Images.Posters, c.Config.PosterSize, "Primary", info.Language)...)
	}
	return res, nil
}

func (c *Client) episodeMetadata(info LookupInfo) (*Result, error) {
	seriesID, err := strconv.Atoi(idOf(info.SeriesProviderIDs, "Tmdb"))
	if err != nil || seriesID <= 0 || info.IndexNumber == nil {
		return &Result{}, nil
	}
	season := 1
	if info.ParentIndexNumber != nil {
		season = *info.ParentIndexNumber
	}
	imgLangs := ImageLanguagesParam(info.Language, info.Country)
	var ep *TvEpisode
	if info.IndexNumberEnd != nil {
		var list []*TvEpisode
		for e := *info.IndexNumber; e <= *info.IndexNumberEnd; e++ {
			x, err := c.GetEpisode(seriesID, season, e, info.Language, imgLangs, info.Country)
			if err != nil && !IsNotFound(err) {
				return nil, err
			}
			if x != nil {
				list = append(list, x)
			}
		}
		if len(list) == 0 {
			return &Result{}, nil
		}
		cp := *list[0]
		for _, x := range list[1:] {
			cp.Name += " / " + x.Name
			cp.Overview += " / " + x.Overview
		}
		ep = &cp
	} else {
		ep, err = c.GetEpisode(seriesID, season, *info.IndexNumber, info.Language, imgLangs, info.Country)
		if err != nil {
			if IsNotFound(err) {
				return &Result{}, nil
			}
			return nil, err
		}
	}
	res := &Result{HasMetadata: true, Name: ep.Name, Overview: ep.Overview, IndexNumber: info.IndexNumber}
	sn := season
	res.ParentIndexNumber = &sn
	res.PremiereDate = ParseDate(ep.AirDate)
	res.ProductionYear = yearOf(res.PremiereDate)
	res.CommunityRating = f64(ep.VoteAverage)
	if ids := ep.ExternalIDs; ids != nil {
		if ids.TvdbID != nil {
			res.setID("Tvdb", strconv.Itoa(*ids.TvdbID))
		}
		res.setID("Imdb", ids.ImdbID)
		if ids.TvrageID != nil {
			res.setID("TvRage", strconv.Itoa(*ids.TvrageID))
		}
	}
	if ep.Videos != nil {
		for _, v := range ep.Videos.Results {
			if IsTrailerType(v) {
				res.Trailers = append(res.Trailers, Trailer{URL: "https://www.youtube.com/watch?v=" + v.Key})
			}
		}
	}
	c.addCredits(res, ep.Credits, true)
	if ep.Images != nil {
		res.Images = append(res.Images, convertImages(ep.Images.Stills, c.Config.StillSize, "Primary", info.Language)...)
	}
	return res, nil
}

// ---- people ----

func (c *Client) personMetadata(info LookupInfo) (*Result, error) {
	tmdbID := idOf(info.ProviderIDs, "Tmdb")
	if tmdbID == "" {
		results, err := c.SearchPerson(info.Name)
		if err != nil {
			return nil, err
		}
		if len(results) > 0 {
			tmdbID = strconv.Itoa(results[0].ID)
		}
	}
	id, err := strconv.Atoi(tmdbID)
	if err != nil {
		return &Result{}, nil
	}
	p, err := c.GetPerson(id, info.Language, info.Country)
	if err != nil {
		if IsNotFound(err) {
			return &Result{}, nil
		}
		return nil, err
	}
	res := &Result{HasMetadata: true, Name: p.Name, Overview: p.Biography, HomePageURL: p.Homepage}
	res.PremiereDate = ParseDate(p.Birthday)
	res.EndDate = ParseDate(p.Deathday)
	if p.PlaceOfBirth != "" {
		res.ProductionLocations = []string{p.PlaceOfBirth}
	}
	res.setID("Tmdb", strconv.Itoa(p.ID))
	imdb := p.ImdbID
	if imdb == "" && p.ExternalIDs != nil {
		imdb = p.ExternalIDs.ImdbID
	}
	res.setID("Imdb", imdb)
	if p.Images != nil {
		res.Images = convertImages(p.Images.Profiles, c.Config.ProfileSize, "Primary", info.Language)
	} else if p.ProfilePath != "" {
		res.Images = []RemoteImage{{URL: ImageURL(c.Config.ProfileSize, p.ProfilePath), Type: "Primary"}}
	}
	return res, nil
}

// ---- collections ----

var collectionSuffixRe = regexp.MustCompile(`(?i)\s*collection\s*$`)

func (c *Client) boxSetMetadata(info LookupInfo) (*Result, error) {
	tmdbID := idOf(info.ProviderIDs, "Tmdb")
	if tmdbID == "" {
		name, _ := ParseName(info.Name)
		results, err := c.SearchCollection(CleanName(name), info.Language, info.Country)
		if err != nil {
			return nil, err
		}
		if len(results) > 0 {
			tmdbID = strconv.Itoa(results[0].ID)
		}
	}
	id, err := strconv.Atoi(tmdbID)
	if err != nil {
		return &Result{}, nil
	}
	col, err := c.GetCollection(id, info.Language, ImageLanguagesParam(info.Language, info.Country), info.Country)
	if err != nil {
		if IsNotFound(err) {
			return &Result{}, nil
		}
		return nil, err
	}
	res := &Result{HasMetadata: true, Name: col.Name, Overview: col.Overview}
	res.setID("Tmdb", strconv.Itoa(col.ID))
	if col.Images != nil {
		res.Images = append(res.Images, convertImages(col.Images.Posters, c.Config.PosterSize, "Primary", info.Language)...)
		res.Images = append(res.Images, convertImages(col.Images.Backdrops, c.Config.BackdropSize, "Backdrop", info.Language)...)
	}
	_ = collectionSuffixRe
	return res, nil
}

// ---- remote search (ItemLookupController) ----

// SearchResult is RemoteSearchResult.
type RemoteSearchResult struct {
	Name               string            `json:"Name,omitempty"`
	ProviderIds        map[string]string `json:"ProviderIds"`
	ProductionYear     *int              `json:"ProductionYear,omitempty"`
	IndexNumber        *int              `json:"IndexNumber,omitempty"`
	IndexNumberEnd     *int              `json:"IndexNumberEnd,omitempty"`
	ParentIndexNumber  *int              `json:"ParentIndexNumber,omitempty"`
	PremiereDate       *string           `json:"PremiereDate,omitempty"`
	ImageUrl           string            `json:"ImageUrl,omitempty"`
	SearchProviderName string            `json:"SearchProviderName,omitempty"`
	Overview           string            `json:"Overview,omitempty"`
	Artists            []any             `json:"Artists"`
}

func isoDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format("2006-01-02T15:04:05.0000000Z")
	return &s
}

// Search is the providers' GetSearchResults.
func (c *Client) Search(info LookupInfo) ([]RemoteSearchResult, error) {
	mk := func(name string, id int, date, overview, image string) RemoteSearchResult {
		d := ParseDate(date)
		r := RemoteSearchResult{Name: name, ProviderIds: map[string]string{"Tmdb": strconv.Itoa(id)}, ProductionYear: yearOf(d), PremiereDate: isoDate(d),
			SearchProviderName: ProviderName, Overview: overview, Artists: []any{}}
		if image != "" {
			r.ImageUrl = ImageURL(c.Config.PosterSize, image)
		}
		return r
	}
	switch info.Kind {
	case "Movie":
		if id, err := strconv.Atoi(idOf(info.ProviderIDs, "Tmdb")); err == nil {
			m, err := c.GetMovie(id, info.Language, ImageLanguagesParam(info.Language, info.Country), info.Country)
			if err != nil {
				return nil, err
			}
			r := mk(m.Title, m.ID, m.ReleaseDate, m.Overview, m.PosterPath)
			if m.ImdbID != "" {
				r.ProviderIds["Imdb"] = m.ImdbID
			}
			return []RemoteSearchResult{r}, nil
		}
		name, year := ParseName(info.Name)
		y := 0
		if info.Year != nil {
			y = *info.Year
		} else if year != nil {
			y = *year
		}
		results, err := c.SearchMovie(CleanName(name), y, info.Language, info.Country)
		if err != nil {
			return nil, err
		}
		out := []RemoteSearchResult{}
		for _, s := range results {
			out = append(out, mk(s.Title, s.ID, s.ReleaseDate, s.Overview, s.PosterPath))
		}
		return out, nil
	case "Series":
		if id, err := strconv.Atoi(idOf(info.ProviderIDs, "Tmdb")); err == nil {
			s, err := c.GetSeries(id, info.Language, ImageLanguagesParam(info.Language, info.Country), info.Country)
			if err != nil {
				return nil, err
			}
			return []RemoteSearchResult{mk(s.Name, s.ID, s.FirstAirDate, s.Overview, s.PosterPath)}, nil
		}
		name, year := ParseName(info.Name)
		y := 0
		if info.Year != nil {
			y = *info.Year
		} else if year != nil {
			y = *year
		}
		results, err := c.SearchSeries(CleanName(name), y, info.Language, info.Country)
		if err != nil {
			return nil, err
		}
		out := []RemoteSearchResult{}
		for _, s := range results {
			out = append(out, mk(s.Name, s.ID, s.FirstAirDate, s.Overview, s.PosterPath))
		}
		return out, nil
	case "Person":
		results, err := c.SearchPerson(info.Name)
		if err != nil {
			return nil, err
		}
		out := []RemoteSearchResult{}
		for _, s := range results {
			r := mk(s.Name, s.ID, "", "", "")
			if s.ProfilePath != "" {
				r.ImageUrl = ImageURL(c.Config.ProfileSize, s.ProfilePath)
			}
			out = append(out, r)
		}
		return out, nil
	case "BoxSet":
		name, _ := ParseName(info.Name)
		results, err := c.SearchCollection(CleanName(name), info.Language, info.Country)
		if err != nil {
			return nil, err
		}
		out := []RemoteSearchResult{}
		for _, s := range results {
			out = append(out, mk(s.Name, s.ID, "", s.Overview, s.PosterPath))
		}
		return out, nil
	}
	return []RemoteSearchResult{}, nil
}
