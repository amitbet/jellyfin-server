// Port of MediaBrowser.Providers/Books/{ComicInfo/ComicInfoReader,
// ComicBookInfo/ComicBookInfoProvider,OpenPackagingFormat/OpfReader}.cs.
package scan

import (
	"encoding/json"
	"encoding/xml"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
	"github.com/amitbet/jellyfin-server/server/naming"
)

func bookItem(file, name string, mixed bool) *library.Item {
	b := naming.ParseBook(name)
	if b.Series == "" && mixed {
		b.Series = naming.FileName(naming.DirectoryName(file))
	}
	it := &library.Item{Kind: model.KindBook, Path: file, Name: b.Name, SeriesName: b.Series, IndexNumber: b.Index, ParentIndexNumber: b.Volume, ProductionYear: b.Year, IsInMixedFolder: mixed}
	it.Data.SeriesName = b.Series
	return it
}

type bookMeta struct {
	title, series, overview, publisher, lang, original, sortName string
	year, issue, volume                                          *int
	date                                                         *time.Time
	rating                                                       *float64
	genres, tags                                                 []string
	people                                                       []library.PersonInfo
	ids                                                          map[string]string
}

func (m bookMeta) apply(it *library.Item) {
	if it.IsLocked {
		return
	}
	if !locked(it, "Name") {
		setIf(&it.Name, m.title)
		setIf(&it.OriginalTitle, m.original)
	}
	if !locked(it, "SortName") {
		setIf(&it.ForcedSortName, m.sortName)
	}
	if !locked(it, "Overview") {
		setIf(&it.Overview, m.overview)
	}
	if !locked(it, "Genres") && len(m.genres) > 0 {
		it.Genres = m.genres
	}
	if !locked(it, "Tags") && len(m.tags) > 0 {
		it.Tags = m.tags
	}
	if !locked(it, "Studios") && m.publisher != "" {
		it.Studios = []string{m.publisher}
	}
	if !locked(it, "Cast") && len(m.people) > 0 {
		it.People = m.people
	}
	if !locked(it, "ProductionYear") && m.year != nil {
		it.ProductionYear = m.year
	}
	if !locked(it, "PremiereDate") && m.date != nil {
		it.PremiereDate = m.date
	}
	if !locked(it, "IndexNumber") && m.issue != nil {
		it.IndexNumber = m.issue
	}
	if !locked(it, "ParentIndexNumber") && m.volume != nil {
		it.ParentIndexNumber = m.volume
	}
	if !locked(it, "CommunityRating") && m.rating != nil {
		it.CommunityRating = m.rating
	}
	if !locked(it, "SeriesName") {
		setIf(&it.Data.SeriesName, m.series)
		setIf(&it.SeriesName, m.series)
	}
	setIf(&it.Data.OriginalLanguage, m.lang)
	for key, value := range m.ids {
		if it.ProviderIDs == nil {
			it.ProviderIDs = map[string]string{}
		}
		it.ProviderIDs[key] = value
	}
}
func bookNumber(s string) *int {
	n, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(s), ".0"), 10, 32)
	if err != nil {
		return nil
	}
	return model.Ptr(int(n))
}
func (m *bookMeta) credit(name, role string) {
	name = strings.TrimSpace(name)
	if name == "" || len(m.people) >= 256 {
		return
	}
	if role == "" {
		role = "Author"
	}
	if !slices.Contains(model.PersonKinds, role) {
		role = "Unknown"
	}
	m.people = append(m.people, library.PersonInfo{Name: name, Type: role})
}

func comicXML(data []byte) bookMeta {
	var c struct {
		XMLName                                                                                                         xml.Name `xml:"ComicInfo"`
		Title, Series, Number, Volume, Year, Month, Day, Genre, Summary, Publisher, LanguageISO, Manga, AlternateSeries string
		Writer, Penciller, Inker, Colorist, Letterer, CoverArtist, Editor, Translator                                   string
	}
	if xml.Unmarshal(data, &c) != nil {
		return bookMeta{}
	}
	m := bookMeta{title: c.Title, series: c.Series, issue: bookNumber(c.Number), volume: bookNumber(c.Volume), year: bookNumber(c.Year), overview: c.Summary, publisher: c.Publisher, lang: c.LanguageISO, genres: trimmedDistinct(strings.Split(c.Genre, ","))}
	if strings.EqualFold(c.Manga, "Yes") {
		m.original = c.AlternateSeries
	}
	if d, err := time.Parse("2006-1-2", c.Year+"-"+c.Month+"-"+c.Day); err == nil {
		m.date = &d
	}
	for _, f := range []struct{ names, role string }{{c.Writer, "Author"}, {c.Penciller, "Penciller"}, {c.Inker, "Inker"}, {c.Colorist, "Colorist"}, {c.Letterer, "Letterer"}, {c.CoverArtist, "CoverArtist"}, {c.Editor, "Editor"}, {c.Translator, "Translator"}} {
		for _, name := range strings.Split(f.names, ",") {
			m.credit(name, f.role)
		}
	}
	return m
}

func comicComment(comment string) bookMeta {
	var doc struct {
		Info struct {
			Title, Series, Publisher, Genre, Comments, Language string
			PublicationYear, PublicationMonth, Issue, Volume    *int
			Tags                                                []string
			Credits                                             []struct{ Person, Role string }
		} `json:"ComicBookInfo/1.0"`
	}
	if json.Unmarshal([]byte(comment), &doc) != nil {
		return bookMeta{}
	}
	c := doc.Info
	m := bookMeta{title: c.Title, series: c.Series, publisher: c.Publisher, genres: trimmedDistinct(strings.Split(c.Genre, ",")), overview: c.Comments, lang: c.Language, year: c.PublicationYear, issue: c.Issue, volume: c.Volume, tags: c.Tags}
	if m.year != nil && *m.year > 0 && *m.year < 10000 && c.PublicationMonth != nil && *c.PublicationMonth >= 1 && *c.PublicationMonth <= 12 {
		d := time.Date(*m.year, time.Month(*c.PublicationMonth), 1, 0, 0, 0, 0, time.UTC)
		m.date = &d
	}
	for _, credit := range c.Credits {
		if credit.Role == "Colourist" {
			credit.Role = "Colorist"
		}
		m.credit(credit.Person, credit.Role)
	}
	return m
}

type opfNode struct {
	Value    string `xml:",chardata"`
	ID       string `xml:"id,attr"`
	Role     string `xml:"role,attr"`
	Scheme   string `xml:"scheme,attr"`
	Name     string `xml:"name,attr"`
	Content  string `xml:"content,attr"`
	Property string `xml:"property,attr"`
	Refines  string `xml:"refines,attr"`
}

func opf(data []byte) (bookMeta, string) {
	var doc struct {
		Titles       []opfNode `xml:"metadata>title"`
		Creators     []opfNode `xml:"metadata>creator"`
		Contributors []opfNode `xml:"metadata>contributor"`
		Identifiers  []opfNode `xml:"metadata>identifier"`
		Subjects     []string  `xml:"metadata>subject"`
		Description  string    `xml:"metadata>description"`
		Publisher    string    `xml:"metadata>publisher"`
		Language     string    `xml:"metadata>language"`
		Date         string    `xml:"metadata>date"`
		Meta         []opfNode `xml:"metadata>meta"`
		Files        []struct {
			ID         string `xml:"id,attr"`
			Href       string `xml:"href,attr"`
			Properties string `xml:"properties,attr"`
		} `xml:"manifest>item"`
	}
	if xml.Unmarshal(data, &doc) != nil {
		return bookMeta{}, ""
	}
	m := bookMeta{overview: doc.Description, publisher: doc.Publisher, lang: doc.Language, ids: map[string]string{}}
	for _, subject := range doc.Subjects {
		m.genres = append(m.genres, strings.Split(subject, ",")...)
	}
	m.genres = trimmedDistinct(m.genres)
	for _, layout := range []string{time.RFC3339, "2006-01-02", "2006-01", "2006"} {
		if d, err := time.Parse(layout, strings.TrimSpace(doc.Date)); err == nil && d.Year() > 0 {
			m.date = &d
			m.year = model.Ptr(d.Year())
			break
		}
	}
	for _, id := range doc.Identifiers {
		scheme := strings.ToUpper(id.Scheme)
		if strings.HasPrefix(strings.ToLower(id.Value), "urn:isbn:") {
			scheme = "ISBN"
			id.Value = id.Value[9:]
		}
		if key := map[string]string{"ISBN": "ISBN", "GOOGLE": "GoogleBooks", "AMAZON": "ASIN", "ASIN": "ASIN"}[scheme]; key != "" {
			m.ids[key] = id.Value
		}
	}
	var cover, mainTitle string
	roles := map[string]string{}
	for _, node := range doc.Meta {
		ref := strings.TrimPrefix(node.Refines, "#")
		switch node.Name {
		case "calibre:series":
			m.series = node.Content
		case "calibre:series_index":
			m.issue = bookNumber(node.Content)
		case "calibre:rating":
			if v := bookNumber(node.Content); v != nil {
				m.rating = model.Ptr(float64(*v))
			}
		case "calibre:title_sort":
			m.sortName = node.Content
		case "cover":
			cover = node.Content
		}
		switch node.Property {
		case "title-type":
			if node.Value == "main" {
				mainTitle = ref
			}
		case "role":
			roles[ref] = node.Value
		case "belongs-to-collection":
			m.series = node.Value
		case "group-position":
			m.issue = bookNumber(node.Value)
		}
	}
	for _, t := range doc.Titles {
		if m.title == "" || mainTitle != "" && t.ID == mainTitle {
			m.title = strings.TrimSpace(t.Value)
		}
	}
	for _, c := range append(doc.Creators, doc.Contributors...) {
		role := c.Role
		if roles[c.ID] != "" {
			role = roles[c.ID]
		}
		m.credit(c.Value, map[string]string{"arr": "Arranger", "art": "Artist", "edt": "Editor", "ill": "Illustrator", "lyr": "Lyricist", "mus": "AlbumArtist", "oth": "Unknown", "nrt": "Narrator", "trl": "Translator"}[role])
	}
	href := ""
	for _, f := range doc.Files {
		if slices.Contains(strings.Fields(f.Properties), "cover-image") {
			href = f.Href
			break
		}
		if cover != "" && (f.ID == cover || f.Href == path.Join("Images", cover)) || href == "" && (f.ID == "cover" || f.ID == "cover-image") {
			href = f.Href
		}
	}
	decoded, _ := url.PathUnescape(href)
	return m, decoded
}
