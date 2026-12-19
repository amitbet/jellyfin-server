// Package nfo parses Kodi NFO files (read-only; media folders are never
// written).
//
// Port of MediaBrowser.XbmcMetadata/Parsers (BaseNfoParser.cs,
// MovieNfoParser.cs, EpisodeNfoParser.cs, SeasonNfoParser.cs,
// SeriesNfoParser.cs, SeriesNfoSeasonParser.cs), the NFO file location
// rules of MediaBrowser.XbmcMetadata/Providers/*NfoProvider.cs and
// Savers/MovieNfoSaver.GetMovieSavePaths, plus
// MediaBrowser.Controller/Extensions/XmlReaderExtensions.cs,
// MediaBrowser.Controller/Entities/PeopleHelper.cs,
// MediaBrowser.Common/Providers/ProviderIdParsers.cs and
// MediaBrowser.Controller/Library/TVUtils.GetAirDays.
package nfo

import (
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/jellyfin-server/server/naming"
)

// Kind selects the parser (the C# generic parameter).
type Kind int

const (
	KindMovie Kind = iota
	KindMusicVideo
	KindVideo // other videos (owned extras etc.) - MovieNfoParser without movie-only bits
	KindSeries
	KindSeason
	KindEpisode
	KindMusicAlbum
	KindMusicArtist
	KindSeriesSeasonNames // SeriesNfoSeasonParser: only <namedseason>
)

// Person is MediaBrowser.Controller.Entities.PersonInfo.
type Person struct {
	Name      string
	Role      string
	Type      string // PersonKind name
	SortOrder *int
	ImageURL  string
}

// Image is a remote (URL) or local (file) image from <thumb>/<fanart>.
type Image struct {
	URL  string
	Type string // ImageType name
}

// UserData holds <watched>/<playcount>/<lastplayed> (applied by the caller
// for the configured NFO user, XbmcMetadataOptions.UserId).
type UserData struct {
	Played     *bool
	PlayCount  *int
	LastPlayed *time.Time
}

// Item carries the BaseItem fields an NFO can set.
type Item struct {
	Name, OriginalTitle, SortName, ForcedSortName, Overview, Tagline  string
	OfficialRating, CustomRating, AspectRatio, DisplayOrder, AirTime  string
	PreferredMetadataLanguage, PreferredMetadataCountryCode           string
	SeriesName, Album, CollectionName, Video3DFormat, Status          string
	IsLocked, HasSubtitles                                            bool
	CommunityRating, CriticRating                                     *float64
	ProductionYear, IndexNumber, ParentIndexNumber, IndexNumberEnd    *int
	AirsBeforeEpisodeNumber, AirsAfterSeasonNumber                    *int
	AirsBeforeSeasonNumber, Width, Height                             *int
	RunTimeTicks                                                      *int64
	PremiereDate, EndDate, DateCreated                                *time.Time
	Genres, Studios, Tags, ProductionLocations, Artists, LockedFields []string
	AirDays                                                           []string // nil = not set
	RemoteTrailers                                                    []string
	ProviderIDs                                                       map[string]string
}

// Result is MetadataResult<T>.
type Result struct {
	Item         Item
	People       []Person
	RemoteImages []Image
	Images       []Image // local files
	UserData     UserData
}

// Options are the NFO parser dependencies.
type Options struct {
	// ExternalIDKeys are the provider keys registered for the item type
	// (ProviderManager.GetExternalIdInfos); "<Key>Id" elements map to them.
	ExternalIDKeys []string
	// ReleaseDateFormat is XbmcMetadataOptions.ReleaseDateFormat.
	ReleaseDateFormat string
	// FileExists is IDirectoryService.GetFile(path) != null, for local
	// artwork paths in <thumb>.
	FileExists func(path string) bool
}

// DefaultExternalIDKeys are the provider keys Jellyfin registers.
var DefaultExternalIDKeys = []string{"Imdb", "Tmdb", "Tvdb", "TmdbCollection", "Zap2It", "TvRage", "AudioDbArtist", "AudioDbAlbum",
	"MusicBrainzAlbum", "MusicBrainzAlbumArtist", "MusicBrainzArtist", "MusicBrainzReleaseGroup", "MusicBrainzTrack", "MusicBrainzRecording"}

const youTubeWatchURL = "https://www.youtube.com/watch?v="

type parser struct {
	kind  Kind
	opts  Options
	valid map[string]string // lower-case element -> provider
	res   *Result
}

// Parse parses NFO bytes for an item kind. indexNumber is the item's
// existing IndexNumber (BaseNfoProvider sets it before parsing).
func Parse(kind Kind, data []byte, opts Options, indexNumber *int) *Result {
	if opts.ReleaseDateFormat == "" {
		opts.ReleaseDateFormat = "yyyy-MM-dd"
	}
	if opts.ExternalIDKeys == nil {
		opts.ExternalIDKeys = DefaultExternalIDKeys
	}
	p := &parser{kind: kind, opts: opts, valid: map[string]string{}, res: &Result{}}
	p.res.Item.IndexNumber = indexNumber
	for _, k := range opts.ExternalIDKeys {
		if _, ok := p.valid[strings.ToLower(k+"Id")]; !ok {
			p.valid[strings.ToLower(k+"Id")] = k
		}
	}
	p.valid["collectionnumber"] = "TmdbCollection"
	p.valid["tmdbcolid"] = "TmdbCollection"
	p.valid["tmdbcol"] = "TmdbCollection"
	p.valid["imdb_id"] = "Imdb"
	p.res.People = []Person{}

	text := string(data)
	switch kind {
	case KindEpisode:
		p.fetchEpisode(text)
	case KindMovie, KindMusicVideo, KindVideo, KindSeries:
		p.fetchWithURL(text)
	default:
		p.fetchXML(text)
	}
	return p.res
}

func (p *parser) fetchXML(xml string) {
	root, err := ParseXML([]byte(xml))
	if err != nil {
		return
	}
	for _, n := range root.Children {
		p.node(n, &p.res.Item)
	}
}

// fetchWithURL handles SupportsUrlAfterClosingXmlTag (movie and series).
func (p *parser) fetchWithURL(xml string) {
	index := strings.LastIndex(xml, "</")
	if index != -1 {
		if j := strings.IndexByte(xml[index:], '>'); j >= 0 {
			index += j
		} else {
			index = -1
		}
	}
	if index != -1 {
		p.parseProviderLinks(xml[index:])
		if index == 0 {
			return
		}
		xml = xml[:index+1]
	} else {
		p.parseProviderLinks(xml)
		return
	}
	p.fetchXML(xml)
}

func (p *parser) fetchEpisode(xmlFile string) {
	const srch = "</episodedetails>"
	lower := strings.ToLower(xmlFile)
	xml := xmlFile
	if i := strings.Index(lower, srch); i != -1 {
		xml = xmlFile[:i+len(srch)]
		xmlFile = xmlFile[i+len(srch):]
	} else {
		xmlFile = ""
	}
	p.fetchXML(xml)
	it := &p.res.Item
	name, orig, overview := it.Name, it.OriginalTitle, it.Overview
	for {
		i := strings.Index(strings.ToLower(xmlFile), srch)
		if i == -1 {
			break
		}
		block := xmlFile[:i+len(srch)]
		xmlFile = xmlFile[i+len(srch):]
		sub := &parser{kind: KindEpisode, opts: p.opts, valid: p.valid, res: &Result{}}
		sub.fetchXML(block)
		a := sub.res.Item
		if a.Name != "" {
			name += " / " + a.Name
		}
		if a.Overview != "" {
			overview += " / " + a.Overview
		}
		if a.OriginalTitle != "" {
			orig += " / " + a.OriginalTitle
		}
		if a.IndexNumber != nil {
			v := *a.IndexNumber
			if it.IndexNumberEnd != nil && *it.IndexNumberEnd > v {
				v = *it.IndexNumberEnd
			}
			it.IndexNumberEnd = &v
		}
	}
	it.Name, it.OriginalTitle, it.Overview = name, orig, overview
}

// ---- ProviderIdParsers ----

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// TryFindImdbID is ProviderIdParsers.TryFindImdbId.
func TryFindImdbID(text string) (string, bool) {
	for len(text) >= 9 {
		tt := strings.Index(text, "tt")
		if tt == -1 {
			return "", false
		}
		text = text[tt:]
		i := 2
		limit := len(text)
		if limit > 10 {
			limit = 10
		}
		for ; i < limit; i++ {
			if !isDigit(text[i]) {
				break
			}
		}
		if i <= 10 && i >= 9 {
			return text[:i], true
		}
		text = text[i:]
	}
	return "", false
}

func tryFindProviderID(text, search string) (string, bool) {
	i := strings.Index(text, search)
	if i == -1 {
		return "", false
	}
	text = text[i+len(search):]
	j := 0
	for j < len(text) && isDigit(text[j]) {
		j++
	}
	if j >= 1 {
		return text[:j], true
	}
	return "", false
}

// TryFindTmdbMovieID is ProviderIdParsers.TryFindTmdbMovieId.
func TryFindTmdbMovieID(text string) (string, bool) {
	return tryFindProviderID(text, "themoviedb.org/movie/")
}

// TryFindTmdbSeriesID is ProviderIdParsers.TryFindTmdbSeriesId.
func TryFindTmdbSeriesID(text string) (string, bool) {
	return tryFindProviderID(text, "themoviedb.org/tv/")
}

// TryFindTvdbID is ProviderIdParsers.TryFindTvdbId.
func TryFindTvdbID(text string) (string, bool) {
	return tryFindProviderID(text, "thetvdb.com/?tab=series&id=")
}

func (p *parser) parseProviderLinks(xml string) {
	if id, ok := TryFindImdbID(xml); ok {
		p.setProviderID("Imdb", id)
	}
	if p.kind == KindMovie {
		if id, ok := TryFindTmdbMovieID(xml); ok {
			p.setProviderID("Tmdb", id)
		}
	}
	if p.kind == KindSeries {
		if id, ok := TryFindTmdbSeriesID(xml); ok {
			p.setProviderID("Tmdb", id)
		}
		if id, ok := TryFindTvdbID(xml); ok {
			p.setProviderID("Tvdb", id)
		}
	}
}

// providerNames normalizes known MetadataProvider names (TrySetProviderId
// matches the enum names case-insensitively).
var providerNames = map[string]string{}

func init() {
	for _, k := range DefaultExternalIDKeys {
		providerNames[strings.ToLower(k)] = k
	}
}

func (p *parser) setProviderID(name, value string) {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(value) == "" || strings.Contains(name, "=") {
		return
	}
	if n, ok := providerNames[strings.ToLower(name)]; ok {
		name = n
	}
	it := &p.res.Item
	if it.ProviderIDs == nil {
		it.ProviderIDs = map[string]string{}
	}
	for k := range it.ProviderIDs {
		if strings.EqualFold(k, name) {
			delete(it.ProviderIDs, k)
		}
	}
	it.ProviderIDs[name] = value
}

// ---- XmlReaderExtensions ----

func normalized(n *Node) string { return strings.TrimSpace(n.Text()) }

func tryInt(s string) (int, bool) {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 32)
	return int(v), err == nil
}

func ip(v int) *int { return &v }

var dateTimeLayouts = []string{
	"2006-01-02 15:04:05", "2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05.9999999Z07:00", "2006-01-02T15:04:05",
	"2006-01-02T15:04:05.9999999", "2006-01-02 15:04", "2006-01-02", "2006/01/02 15:04:05", "2006/01/02", "01/02/2006 15:04:05", "01/02/2006",
}

// tryReadDateTime is DateTime.TryParse(Invariant, AssumeUniversal|AdjustToUniversal).
func tryReadDateTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, l := range dateTimeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// netToGoLayout converts a .NET custom date format (yyyy, MM, dd, HH, mm, ss).
func netToGoLayout(f string) string {
	r := strings.NewReplacer("yyyy", "2006", "MM", "01", "dd", "02", "HH", "15", "mm", "04", "ss", "05")
	return r.Replace(f)
}

func (p *parser) tryReadDateExact(s string) (time.Time, bool) {
	t, err := time.Parse(netToGoLayout(p.opts.ReleaseDateFormat), strings.TrimSpace(s))
	if err != nil || strings.TrimSpace(s) != s {
		if err == nil {
			// .NET TryParseExact does not allow surrounding whitespace.
			return time.Time{}, false
		}
		return time.Time{}, false
	}
	return t.UTC(), true
}

// stringArray is XmlReaderExtensions.GetStringArray.
func stringArray(value string) []string {
	seps := ","
	if strings.Contains(value, "|") || strings.Contains(value, ";") {
		seps = "|;"
	}
	value = strings.Trim(strings.TrimSpace(value), seps)
	var out []string
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune(seps, r) }) {
		if strings.TrimSpace(part) != "" {
			out = append(out, strings.TrimSpace(part))
		}
	}
	return out
}

var personKinds = []string{"Unknown", "Actor", "Director", "Composer", "Writer", "GuestStar", "Producer", "Conductor", "Lyricist", "Arranger", "Engineer", "Mixer", "Remixer", "Creator", "Artist", "AlbumArtist", "Author", "Illustrator", "Penciller", "Inker", "Colorist", "Letterer", "CoverArtist", "Editor", "Translator"}

func parsePersonKind(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for i, k := range personKinds {
		if strings.EqualFold(k, s) || s == strconv.Itoa(i) {
			return k, true
		}
	}
	return "", false
}

// personFromNode is XmlReaderExtensions.GetPersonFromXmlNode.
func personFromNode(n *Node) *Person {
	if len(n.Children) == 0 {
		return nil
	}
	per := Person{Type: "Actor"}
	for _, c := range n.Children {
		switch c.Name {
		case "name", "Name":
			per.Name = normalized(c)
		case "role", "Role":
			per.Role = normalized(c)
		case "type", "Type":
			if k, ok := parsePersonKind(c.Text()); ok {
				per.Type = k
			} else {
				per.Type = "Unknown"
			}
		case "order", "sortorder", "SortOrder":
			if v, ok := tryInt(c.Text()); ok {
				per.SortOrder = &v
			}
		case "thumb":
			per.ImageURL = normalized(c)
		}
	}
	if strings.TrimSpace(per.Name) == "" {
		return nil
	}
	return &per
}

// AddPerson is PeopleHelper.AddPerson.
func AddPerson(people []Person, person Person) []Person {
	person.Name = strings.TrimSpace(person.Name)
	switch {
	case strings.EqualFold(person.Role, "GuestStar"):
		person.Type = "GuestStar"
	case strings.EqualFold(person.Role, "Director"):
		person.Type = "Director"
	case strings.EqualFold(person.Role, "Producer"):
		person.Type = "Producer"
	case strings.EqualFold(person.Role, "Writer"):
		person.Type = "Writer"
	}
	merge := func(e *Person) {
		if person.SortOrder != nil {
			e.SortOrder = person.SortOrder
		}
		if person.ImageURL != "" {
			e.ImageURL = person.ImageURL
		}
	}
	if person.Type == "GuestStar" {
		for i := range people {
			if strings.EqualFold(people[i].Name, person.Name) && people[i].Type == "Actor" {
				people[i].Type = "GuestStar"
				merge(&people[i])
				return people
			}
		}
	}
	if person.Type == "Actor" {
		for i := range people {
			if strings.EqualFold(people[i].Name, person.Name) && (people[i].Type == "Actor" || people[i].Type == "GuestStar") {
				if people[i].Role == "" && person.Role != "" {
					people[i].Role = person.Role
				}
				merge(&people[i])
				return people
			}
		}
		return append(people, person)
	}
	for i := range people {
		if strings.EqualFold(people[i].Name, person.Name) && people[i].Type == person.Type {
			merge(&people[i])
			return people
		}
	}
	return append(people, person)
}

func addUnique(list []string, v string) []string {
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return list
		}
	}
	return append(list, v)
}

var metadataFields = []string{"Cast", "Genres", "ProductionLocations", "Studios", "Tags", "Name", "Overview", "Runtime", "OfficialRating"}

// GetAirDays is TVUtils.GetAirDays (nil = not set).
func GetAirDays(day string) []string {
	if day == "" {
		return nil
	}
	days := []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	if strings.EqualFold(day, "Daily") {
		return days
	}
	for i, d := range days {
		if strings.EqualFold(strings.TrimSpace(day), d) || strings.TrimSpace(day) == strconv.Itoa(i) {
			return []string{d}
		}
	}
	return []string{}
}

// ---- FetchDataFromXmlNode ----

func (p *parser) node(n *Node, it *Item) {
	// Type-specific handlers first (the overrides).
	switch p.kind {
	case KindSeriesSeasonNames:
		if n.Name == "namedseason" {
			num, ok := tryInt(n.Attr("number"))
			name := n.Text()
			if ok && strings.TrimSpace(name) != "" && it.IndexNumber != nil && num == *it.IndexNumber {
				it.Name = name
			}
		}
		return
	case KindMovie, KindMusicVideo, KindVideo:
		switch n.Name {
		case "id":
			p.setProviderID("Tmdb", n.Attr("TMDB"))
			p.setProviderID("Tvdb", n.Attr("TVDB"))
			imdb := n.Attr("IMDB")
			if content := n.Text(); imdb == "" && strings.HasPrefix(content, "tt") {
				imdb = content
			}
			p.setProviderID("Imdb", imdb)
			return
		case "set":
			if p.kind != KindMovie {
				return
			}
			p.setProviderID("TmdbCollection", n.Attr("tmdbcolid"))
			if strings.TrimSpace(n.Inner) != "" {
				if len(n.Children) == 0 || strings.TrimSpace(n.TextFirst) != "" {
					// <set>Name</set>: the first depth-1 text node wins.
					it.CollectionName = n.TextFirst
				} else {
					for _, c := range n.Children {
						if c.Name == "name" {
							it.CollectionName = c.Text()
						}
					}
				}
			}
			return
		case "artist":
			if a := normalized(n); a != "" && p.kind == KindMusicVideo {
				it.Artists = append(it.Artists, a)
			}
			return
		case "album":
			if a := normalized(n); a != "" && p.kind == KindMusicVideo {
				it.Album = a
			}
			return
		}
	case KindSeries:
		switch n.Name {
		case "id":
			p.setProviderID("Tmdb", n.Attr("TMDB"))
			p.setProviderID("Tvdb", n.Attr("TVDB"))
			imdb := n.Attr("IMDB")
			if content := n.Text(); imdb == "" && strings.HasPrefix(content, "tt") {
				imdb = content
			}
			p.setProviderID("Imdb", imdb)
			return
		case "airs_dayofweek":
			it.AirDays = GetAirDays(n.Text())
			return
		case "airs_time":
			it.AirTime = normalized(n)
			return
		case "status":
			if s := n.Text(); strings.TrimSpace(s) != "" {
				if st, ok := naming.TryParseSeriesStatus(s); ok {
					it.Status = string(st)
				}
			}
			return
		case "namedseason":
			return
		}
	case KindSeason:
		switch n.Name {
		case "seasonnumber":
			if v, ok := tryInt(n.Text()); ok {
				it.IndexNumber = ip(v)
			}
			return
		case "seasonname":
			it.Name = normalized(n)
			return
		}
	case KindEpisode:
		setInt := func(dst **int) {
			if v, ok := tryInt(n.Text()); ok {
				*dst = ip(v)
			}
		}
		switch n.Name {
		case "season":
			setInt(&it.ParentIndexNumber)
			return
		case "episode":
			setInt(&it.IndexNumber)
			return
		case "episodenumberend":
			setInt(&it.IndexNumberEnd)
			return
		case "airsbefore_episode", "displayepisode":
			setInt(&it.AirsBeforeEpisodeNumber)
			return
		case "airsafter_season", "displayafterseason":
			setInt(&it.AirsAfterSeasonNumber)
			return
		case "airsbefore_season", "displayseason":
			setInt(&it.AirsBeforeSeasonNumber)
			return
		case "showtitle":
			it.SeriesName = normalized(n)
			return
		}
	}
	p.baseNode(n, it)
}

func (p *parser) isVideo() bool {
	return p.kind == KindMovie || p.kind == KindMusicVideo || p.kind == KindVideo || p.kind == KindEpisode
}

func (p *parser) baseNode(n *Node, it *Item) {
	res := p.res
	switch n.Name {
	case "dateadded":
		if t, ok := tryReadDateTime(n.Text()); ok {
			it.DateCreated = &t
		}
	case "originaltitle":
		it.OriginalTitle = normalized(n)
	case "name", "title", "localtitle":
		it.Name = normalized(n)
	case "sortname":
		it.SortName = normalized(n)
	case "criticrating":
		if v, err := strconv.ParseFloat(strings.TrimSpace(n.Text()), 32); err == nil {
			it.CriticRating = &v
		}
	case "sorttitle":
		it.ForcedSortName = normalized(n)
	case "biography", "plot", "review":
		it.Overview = normalized(n)
	case "language":
		it.PreferredMetadataLanguage = normalized(n)
	case "watched":
		b := strings.EqualFold(strings.TrimSpace(n.Text()), "true") || strings.TrimSpace(n.Text()) == "1"
		res.UserData.Played = &b
	case "playcount":
		if v, ok := tryInt(n.Text()); ok {
			res.UserData.PlayCount = &v
		}
	case "lastplayed":
		if t, ok := tryReadDateTime(n.Text()); ok {
			res.UserData.LastPlayed = &t
		}
	case "countrycode":
		it.PreferredMetadataCountryCode = normalized(n)
	case "lockedfields":
		if v := n.Text(); strings.TrimSpace(v) != "" {
			it.LockedFields = nil
			for _, f := range strings.Split(v, "|") {
				for _, m := range metadataFields {
					if strings.EqualFold(m, strings.TrimSpace(f)) {
						it.LockedFields = append(it.LockedFields, m)
					}
				}
			}
		}
	case "tagline":
		it.Tagline = normalized(n)
	case "country":
		if v := n.Text(); strings.TrimSpace(v) != "" {
			it.ProductionLocations = nil
			for _, c := range strings.Split(v, "/") {
				if c = strings.TrimSpace(c); c != "" {
					it.ProductionLocations = append(it.ProductionLocations, c)
				}
			}
		}
	case "mpaa":
		it.OfficialRating = normalized(n)
	case "customrating":
		it.CustomRating = normalized(n)
	case "runtime":
		v := n.Text()
		if i := strings.IndexByte(v, ' '); i >= 0 {
			v = v[:i]
		}
		if m, ok := tryInt(v); ok {
			t := int64(m) * 60 * 10_000_000
			it.RunTimeTicks = &t
		}
	case "aspectratio":
		if a := normalized(n); a != "" && p.isVideo() {
			it.AspectRatio = a
		}
	case "lockdata":
		it.IsLocked = strings.EqualFold(n.Text(), "true")
	case "studio":
		if s := normalized(n); s != "" {
			it.Studios = addUnique(it.Studios, s)
		}
	case "director":
		for _, name := range stringArray(n.Text()) {
			res.People = AddPerson(res.People, Person{Name: name, Type: "Director"})
		}
	case "credits":
		if v := n.Text(); strings.TrimSpace(v) != "" {
			for _, part := range strings.Split(v, "/") {
				if part = strings.TrimSpace(part); part != "" {
					res.People = AddPerson(res.People, Person{Name: part, Type: "Writer"})
				}
			}
		}
	case "writer":
		for _, name := range stringArray(n.Text()) {
			res.People = AddPerson(res.People, Person{Name: name, Type: "Writer"})
		}
	case "actor":
		if per := personFromNode(n); per != nil {
			res.People = AddPerson(res.People, *per)
		}
	case "trailer":
		t := normalized(n)
		const old = "plugin://plugin.video.youtube/?action=play_video&videoid="
		const proper = "plugin://plugin.video.youtube/play/?video_id="
		switch {
		case hasPrefixFold(t, old):
			it.RemoteTrailers = addUnique(it.RemoteTrailers, youTubeWatchURL+t[len(old):])
		case hasPrefixFold(t, proper):
			it.RemoteTrailers = addUnique(it.RemoteTrailers, youTubeWatchURL+t[len(proper):])
		}
	case "displayorder":
		if d := normalized(n); d != "" && p.kind == KindSeries {
			it.DisplayOrder = d
		}
	case "year":
		if v, ok := tryInt(n.Text()); ok && v > 1850 {
			it.ProductionYear = ip(v)
		}
	case "rating":
		r := strings.ReplaceAll(n.Text(), ",", ".")
		if v, ok := parseDecimal(r); ok {
			it.CommunityRating = &v
		}
	case "ratings":
		for _, rn := range n.Children {
			if rn.Name != "rating" || len(rn.Children) == 0 {
				continue
			}
			name := rn.Attr("name")
			for _, c := range rn.Children {
				if c.Name != "value" {
					continue
				}
				v, ok := parseDecimal(c.Text())
				if !ok {
					continue
				}
				if name != "" && containsFold(name, "tomato") && !containsFold(name, "audience") {
					if !containsFold(name, "avg") {
						vv := v
						it.CriticRating = &vv
					}
				} else {
					vv := v
					it.CommunityRating = &vv
				}
			}
		}
	case "aired", "formed", "premiered", "releasedate":
		if t, ok := p.tryReadDateExact(n.Text()); ok {
			it.PremiereDate = &t
			if it.ProductionYear == nil {
				it.ProductionYear = ip(t.Year())
			}
		}
	case "enddate":
		if t, ok := p.tryReadDateExact(n.Text()); ok {
			it.EndDate = &t
		}
	case "genre":
		if v := n.Text(); strings.TrimSpace(v) != "" {
			for _, g := range strings.Split(v, "/") {
				if g = strings.TrimSpace(g); g != "" {
					it.Genres = addUnique(it.Genres, g)
				}
			}
		}
	case "style", "tag":
		if t := normalized(n); t != "" {
			it.Tags = addUnique(it.Tags, t)
		}
	case "fileinfo":
		for _, sd := range n.Children {
			if sd.Name != "streamdetails" {
				continue
			}
			for _, c := range sd.Children {
				switch c.Name {
				case "video":
					if !p.isVideo() {
						continue
					}
					for _, v := range c.Children {
						switch v.Name {
						case "format3d":
							switch strings.ToUpper(v.Text()) {
							case "HSBS":
								it.Video3DFormat = "HalfSideBySide"
							case "HTAB":
								it.Video3DFormat = "HalfTopAndBottom"
							case "FTAB":
								it.Video3DFormat = "FullTopAndBottom"
							case "FSBS":
								it.Video3DFormat = "FullSideBySide"
							case "MVC":
								it.Video3DFormat = "MVC"
							}
						case "aspect":
							it.AspectRatio = normalized(v)
						case "width":
							if w, ok := tryInt(v.Text()); ok {
								it.Width = ip(w)
							}
						case "height":
							if h, ok := tryInt(v.Text()); ok {
								it.Height = ip(h)
							}
						case "durationinseconds":
							if s, ok := tryInt(v.Text()); ok {
								t := int64(s) * 10_000_000
								it.RunTimeTicks = &t
							}
						}
					}
				case "subtitle":
					for _, v := range c.Children {
						if v.Name == "language" && p.isVideo() {
							it.HasSubtitles = true
						}
					}
				}
			}
		}
	case "uniqueid":
		if len(n.Children) == 0 && n.Text() == "" && n.Inner == "" {
			return
		}
		provider := n.Attr("type")
		id := n.Text()
		if provider != "" {
			if norm, ok := p.valid[strings.ToLower(provider)]; ok {
				p.setProviderID(norm, id)
			} else {
				p.setProviderID(provider, id)
			}
		}
	case "thumb":
		p.thumb(n, "thumb")
	case "fanart":
		for _, c := range n.Children {
			if c.Name == "thumb" {
				p.thumb(c, "fanart")
				break
			}
		}
	default:
		if prov, ok := p.valid[strings.ToLower(n.Name)]; ok {
			p.setProviderID(prov, n.Text())
		}
	}
}

func parseDecimal(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "eE+-") {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 32)
	if err != nil {
		return 0, false
	}
	return float64(float32(v)), true
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// imageTypeForAspect is BaseNfoParser.GetImageType.
func imageTypeForAspect(aspect string) string {
	switch aspect {
	case "banner":
		return "Banner"
	case "clearlogo":
		return "Logo"
	case "discart":
		return "Disc"
	case "landscape":
		return "Thumb"
	case "clearart":
		return "Art"
	case "fanart":
		return "Backdrop"
	}
	return "Primary"
}

func (p *parser) thumb(n *Node, parent string) {
	art := n.Attr("aspect")
	val := n.Text()
	if strings.TrimSpace(art) == "" && parent == "fanart" {
		art = "fanart"
	} else if strings.TrimSpace(art) == "" {
		art = "poster"
	}
	if val == "" || strings.Contains(art, ".") {
		return
	}
	typ := imageTypeForAspect(art)
	isFile, ok := absoluteURI(val)
	if !ok {
		return
	}
	if isFile {
		for _, i := range p.res.Images {
			if i.Type == typ {
				return
			}
		}
		if p.opts.FileExists == nil || !p.opts.FileExists(val) {
			return
		}
		p.res.Images = append(p.res.Images, Image{URL: val, Type: typ})
		return
	}
	for _, i := range p.res.RemoteImages {
		if i.Type == typ {
			return
		}
	}
	p.res.RemoteImages = append(p.res.RemoteImages, Image{URL: val, Type: typ})
}

// absoluteURI approximates Uri.TryCreate(val, UriKind.Absolute): returns
// (isFile, ok).
func absoluteURI(v string) (bool, bool) {
	if strings.HasPrefix(v, "/") || (len(v) >= 3 && v[1] == ':' && (v[2] == '\\' || v[2] == '/')) || strings.HasPrefix(v, `\\`) {
		return true, true
	}
	if strings.HasPrefix(strings.ToLower(v), "file://") {
		return true, true
	}
	i := strings.Index(v, "://")
	if i <= 0 {
		return false, false
	}
	for _, c := range v[:i] {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.') {
			return false, false
		}
	}
	return false, true
}

// ---- NFO file locations ----

// MovieInfo is the ItemInfo subset GetMovieSavePaths uses.
type MovieInfo struct {
	Path            string
	IsInMixedFolder bool
	IsMovie         bool   // ItemType == Movie
	VideoType       string // VideoFile, Dvd, BluRay, Iso
	IsPlaceHolder   bool
	IsFolder        bool // path is a folder (DVD/BluRay folder rips)
}

// MovieNfoPaths is MovieNfoSaver.GetMovieSavePaths.
func MovieNfoPaths(m MovieInfo) []string {
	path := m.Path
	// Video.ContainingFolderPath: folder rips are their own folder.
	if !(m.IsFolder || (!m.IsPlaceHolder && (m.VideoType == "Dvd" || m.VideoType == "BluRay"))) {
		path = naming.DirectoryName(m.Path)
	}
	var out []string
	if m.VideoType == "Dvd" && !m.IsPlaceHolder {
		out = append(out, naming.JoinPath(naming.JoinPath(path, "VIDEO_TS"), "VIDEO_TS.nfo"))
	}
	if !m.IsInMixedFolder && m.IsMovie {
		out = append(out, naming.JoinPath(path, "movie.nfo"))
	}
	if !m.IsPlaceHolder && (m.VideoType == "Dvd" || m.VideoType == "BluRay") {
		out = append(out, naming.JoinPath(path, naming.FileName(path)+".nfo"))
	} else {
		out = append(out, ChangeExtension(m.Path, ".nfo"))
	}
	return out
}

// ChangeExtension is Path.ChangeExtension.
func ChangeExtension(p, ext string) string {
	e := naming.Extension(p)
	return p[:len(p)-len(e)] + ext
}
