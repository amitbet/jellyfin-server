// Port of Jellyfin.Api/Controllers/DisplayPreferencesController.cs and
// Jellyfin.Server.Implementations/Users/DisplayPreferencesManager.cs.
// The EF DisplayPreferences, ItemDisplayPreferences, HomeSection and
// CustomItemDisplayPreferences rows for one (user, item, client) are kept
// together as one JSON document.
package api

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
)

func init() {
	jf.AddMigration("0010_core_displayprefs", `CREATE TABLE IF NOT EXISTS _DisplayPreferences (UserId TEXT NOT NULL,
		ItemId TEXT NOT NULL, Client TEXT NOT NULL, Data TEXT NOT NULL, PRIMARY KEY(UserId, ItemId, Client))`)
}

type homeSection struct {
	Order int    `json:"Order"`
	Type  string `json:"Type"`
}

type storedPrefs struct {
	IndexBy                    *string            `json:"IndexBy,omitempty"`
	ShowSidebar                bool               `json:"ShowSidebar"`
	ShowBackdrop               bool               `json:"ShowBackdrop"`
	ScrollDirection            string             `json:"ScrollDirection"`
	ChromecastVersion          string             `json:"ChromecastVersion"`
	EnableNextVideoInfoOverlay bool               `json:"EnableNextVideoInfoOverlay"`
	SkipForwardLength          int                `json:"SkipForwardLength"`
	SkipBackwardLength         int                `json:"SkipBackwardLength"`
	DashboardTheme             *string            `json:"DashboardTheme,omitempty"`
	TvHome                     *string            `json:"TvHome,omitempty"`
	HomeSections               []homeSection      `json:"HomeSections"`
	SortBy                     string             `json:"SortBy"`
	SortOrder                  string             `json:"SortOrder"`
	RememberIndexing           bool               `json:"RememberIndexing"`
	RememberSorting            bool               `json:"RememberSorting"`
	Custom                     map[string]*string `json:"Custom"`
}

func defaultPrefs() storedPrefs {
	return storedPrefs{ShowBackdrop: true, ScrollDirection: "Horizontal", ChromecastVersion: "Stable",
		SkipForwardLength: 30000, SkipBackwardLength: 10000, SortBy: "SortName", SortOrder: "Ascending", Custom: map[string]*string{}}
}

// DisplayPreferencesDto ports MediaBrowser.Model/Dto/DisplayPreferencesDto.cs.
type DisplayPreferencesDto struct {
	ID                 *string            `json:"Id,omitempty"`
	ViewType           *string            `json:"ViewType,omitempty"`
	SortBy             *string            `json:"SortBy,omitempty"`
	IndexBy            *string            `json:"IndexBy,omitempty"`
	RememberIndexing   bool               `json:"RememberIndexing"`
	PrimaryImageHeight int                `json:"PrimaryImageHeight"`
	PrimaryImageWidth  int                `json:"PrimaryImageWidth"`
	CustomPrefs        map[string]*string `json:"CustomPrefs"`
	ScrollDirection    string             `json:"ScrollDirection"`
	ShowBackdrop       bool               `json:"ShowBackdrop"`
	RememberSorting    bool               `json:"RememberSorting"`
	SortOrder          string             `json:"SortOrder"`
	ShowSidebar        bool               `json:"ShowSidebar"`
	Client             *string            `json:"Client,omitempty"`
}

func prefsItemID(id string) string {
	if n, ok := jf.ParseID(id); ok {
		return n
	}
	return jf.MD5ID(id)
}

func loadPrefs(userID, itemID, client string) (storedPrefs, error) {
	p := defaultPrefs()
	var row struct {
		Data string `json:"Data"`
	}
	ok, err := jf.QueryOne(&row, `SELECT Data FROM _DisplayPreferences WHERE UserId = ? AND ItemId = ? AND Client = ?`, userID, itemID, client)
	if err != nil {
		return p, err
	}
	if ok {
		_ = json.Unmarshal([]byte(row.Data), &p)
	}
	if p.Custom == nil {
		p.Custom = map[string]*string{}
	}
	return p, nil
}

func sp(s string) *string { return &s }

var homeDefaults = []string{"SmallLibraryTiles", "Resume", "ResumeAudio", "ResumeBook", "LiveTv", "NextUp", "LatestMedia", "None"}

var homeSectionTypes = map[string]string{}

func init() {
	for _, t := range []string{"None", "SmallLibraryTiles", "LibraryButtons", "ActiveRecordings", "Resume", "ResumeAudio",
		"LatestMedia", "NextUp", "LiveTv", "ResumeBook"} {
		homeSectionTypes[strings.ToLower(t)] = t
	}
}

func init() {
	jf.Route("GET", "/DisplayPreferences/{displayPreferencesId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		userID, err := jf.UserIDFor(c, c.Query("userId"))
		if err != nil {
			return nil, err
		}
		client := c.Query("client")
		itemID := prefsItemID(c.Param("displayPreferencesId"))
		p, err := loadPrefs(userID, itemID, client)
		if err != nil {
			return nil, err
		}
		dto := DisplayPreferencesDto{ID: sp(jf.DashedID(itemID)), SortBy: sp(p.SortBy), SortOrder: p.SortOrder, IndexBy: p.IndexBy,
			RememberIndexing: p.RememberIndexing, RememberSorting: p.RememberSorting, ScrollDirection: p.ScrollDirection,
			ShowBackdrop: p.ShowBackdrop, ShowSidebar: p.ShowSidebar, PrimaryImageHeight: 250, PrimaryImageWidth: 250,
			CustomPrefs: map[string]*string{}, Client: sp(client)}
		sort.Slice(p.HomeSections, func(i, j int) bool { return p.HomeSections[i].Order < p.HomeSections[j].Order })
		for _, h := range p.HomeSections {
			dto.CustomPrefs["homesection"+strconv.Itoa(h.Order)] = sp(strings.ToLower(h.Type))
		}
		dto.CustomPrefs["chromecastVersion"] = sp(strings.ToLower(p.ChromecastVersion))
		dto.CustomPrefs["skipForwardLength"] = sp(strconv.Itoa(p.SkipForwardLength))
		dto.CustomPrefs["skipBackLength"] = sp(strconv.Itoa(p.SkipBackwardLength))
		if p.EnableNextVideoInfoOverlay {
			dto.CustomPrefs["enableNextVideoInfoOverlay"] = sp("True")
		} else {
			dto.CustomPrefs["enableNextVideoInfoOverlay"] = sp("False")
		}
		dto.CustomPrefs["tvhome"] = p.TvHome
		dto.CustomPrefs["dashboardTheme"] = p.DashboardTheme
		for k, v := range p.Custom {
			if _, exists := dto.CustomPrefs[k]; !exists {
				dto.CustomPrefs[k] = v
			}
		}
		return jf.JSON(dto)
	})
	jf.Route("POST", "/DisplayPreferences/{displayPreferencesId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		userID, err := jf.UserIDFor(c, c.Query("userId"))
		if err != nil {
			return nil, err
		}
		var dto DisplayPreferencesDto
		if err := c.Bind(&dto); err != nil {
			return nil, err
		}
		if dto.CustomPrefs == nil {
			dto.CustomPrefs = map[string]*string{}
		}
		client := c.Query("client")
		itemID := prefsItemID(c.Param("displayPreferencesId"))
		p, err := loadPrefs(userID, itemID, client)
		if err != nil {
			return nil, err
		}
		take := func(k string) (string, bool) {
			v, ok := dto.CustomPrefs[k]
			delete(dto.CustomPrefs, k)
			if !ok || v == nil {
				return "", ok
			}
			return *v, ok
		}
		p.IndexBy = nil
		if dto.IndexBy != nil {
			for _, k := range []string{"PremiereDate", "ProductionYear", "CommunityRating"} {
				if strings.EqualFold(*dto.IndexBy, k) {
					p.IndexBy = sp(k)
				}
			}
		}
		p.ShowBackdrop, p.ShowSidebar = dto.ShowBackdrop, dto.ShowSidebar
		if dto.ScrollDirection != "" {
			p.ScrollDirection = dto.ScrollDirection
		}
		p.ChromecastVersion = "Stable"
		if v, _ := take("chromecastVersion"); strings.EqualFold(v, "unstable") {
			p.ChromecastVersion = "Unstable"
		}
		v, _ := take("enableNextVideoInfoOverlay")
		p.EnableNextVideoInfoOverlay = v == "" || strings.EqualFold(v, "true")
		p.SkipBackwardLength = 10000
		if v, _ := take("skipBackLength"); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				p.SkipBackwardLength = n
			}
		}
		p.SkipForwardLength = 30000
		if v, _ := take("skipForwardLength"); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				p.SkipForwardLength = n
			}
		}
		theme, _ := take("dashboardTheme")
		p.DashboardTheme = sp(theme)
		tv, _ := take("tvhome")
		p.TvHome = sp(tv)
		p.HomeSections = nil
		for k, v := range dto.CustomPrefs {
			if !strings.HasPrefix(strings.ToLower(k), "homesection") {
				continue
			}
			order, err := strconv.Atoi(k[len("homesection"):])
			if err != nil {
				return nil, jf.BadRequest("invalid home section " + k)
			}
			t := ""
			if v != nil {
				t = homeSectionTypes[strings.ToLower(*v)]
			}
			if t == "" {
				t = "None"
				if order < 8 && order >= 0 {
					t = homeDefaults[order]
				}
			}
			delete(dto.CustomPrefs, k)
			p.HomeSections = append(p.HomeSections, homeSection{Order: order, Type: t})
		}
		for k := range dto.CustomPrefs {
			if strings.HasPrefix(strings.ToLower(k), "landing-") {
				if v := dto.CustomPrefs[k]; v == nil || !validViewType(*v) {
					delete(dto.CustomPrefs, k)
				}
			}
		}
		p.SortBy = "SortName"
		if dto.SortBy != nil {
			p.SortBy = *dto.SortBy
		}
		if dto.SortOrder != "" {
			p.SortOrder = dto.SortOrder
		}
		p.RememberIndexing, p.RememberSorting = dto.RememberIndexing, dto.RememberSorting
		for k, v := range dto.CustomPrefs {
			if v == nil {
				delete(p.Custom, k)
			} else {
				p.Custom[k] = v
			}
		}
		data, _ := json.Marshal(p)
		_, err = jf.Exec(`INSERT INTO _DisplayPreferences(UserId, ItemId, Client, Data) VALUES(?,?,?,?)
			ON CONFLICT(UserId, ItemId, Client) DO UPDATE SET Data = excluded.Data`, userID, itemID, client, string(data))
		return noErr(err)
	})
}

func validViewType(v string) bool {
	for _, t := range []string{"Albums", "AlbumArtists", "Artists", "Channels", "Collections", "Episodes", "Favorites",
		"Genres", "Guide", "Movies", "Networks", "Playlists", "Programs", "Recordings", "Schedule", "Series", "Shows", "Songs",
		"Suggestions", "Trailers", "Upcoming"} {
		if strings.EqualFold(t, v) {
			return true
		}
	}
	return false
}
