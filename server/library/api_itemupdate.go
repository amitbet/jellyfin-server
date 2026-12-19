// Port of Jellyfin.Api/Controllers/ItemUpdateController.cs.
package library

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	route("POST", "/Items/{itemId}", jf.Elevated, updateItem)
	route("GET", "/Items/{itemId}/MetadataEditor", jf.Elevated, getMetadataEditorInfo)
	route("POST", "/Items/{itemId}/ContentType", jf.Elevated, updateItemContentType)
}

// itemUpdateDto is the subset of BaseItemDto ItemUpdateController reads.
type itemUpdateDto struct {
	Name                         string                 `json:"Name"`
	ForcedSortName               string                 `json:"ForcedSortName"`
	OriginalTitle                string                 `json:"OriginalTitle"`
	CriticRating                 *float64               `json:"CriticRating"`
	CommunityRating              *float64               `json:"CommunityRating"`
	IndexNumber                  *int                   `json:"IndexNumber"`
	ParentIndexNumber            *int                   `json:"ParentIndexNumber"`
	Overview                     string                 `json:"Overview"`
	Genres                       []string               `json:"Genres"`
	AirsAfterSeasonNumber        *int                   `json:"AirsAfterSeasonNumber"`
	AirsBeforeEpisodeNumber      *int                   `json:"AirsBeforeEpisodeNumber"`
	AirsBeforeSeasonNumber       *int                   `json:"AirsBeforeSeasonNumber"`
	Taglines                     []string               `json:"Taglines"`
	Studios                      []model.NameGuidPair   `json:"Studios"`
	DateCreated                  *string                `json:"DateCreated"`
	EndDate                      *string                `json:"EndDate"`
	PremiereDate                 *string                `json:"PremiereDate"`
	ProductionYear               *int                   `json:"ProductionYear"`
	OfficialRating               string                 `json:"OfficialRating"`
	CustomRating                 string                 `json:"CustomRating"`
	Tags                         []string               `json:"Tags"`
	ProductionLocations          []string               `json:"ProductionLocations"`
	PreferredMetadataCountryCode string                 `json:"PreferredMetadataCountryCode"`
	PreferredMetadataLanguage    string                 `json:"PreferredMetadataLanguage"`
	DisplayOrder                 string                 `json:"DisplayOrder"`
	AspectRatio                  string                 `json:"AspectRatio"`
	LockData                     *bool                  `json:"LockData"`
	LockedFields                 []string               `json:"LockedFields"`
	RunTimeTicks                 *int64                 `json:"RunTimeTicks"`
	ProviderIds                  map[string]string      `json:"ProviderIds"`
	Video3DFormat                string                 `json:"Video3DFormat"`
	AlbumArtists                 []model.NameGuidPair   `json:"AlbumArtists"`
	ArtistItems                  []model.NameGuidPair   `json:"ArtistItems"`
	Album                        string                 `json:"Album"`
	Status                       string                 `json:"Status"`
	AirDays                      []string               `json:"AirDays"`
	AirTime                      string                 `json:"AirTime"`
	People                       []model.BaseItemPerson `json:"People"`
}

func parseOptDate(s *string) *time.Time {
	if s == nil || *s == "" {
		return nil
	}
	if t, ok := model.ParseDate(*s); ok {
		return &t
	}
	return nil
}

func updateItem(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := jf.CurrentUser(c)
	if err != nil {
		return nil, err
	}
	id, err := routeID(c, "itemId")
	if err != nil {
		return nil, err
	}
	it, err := itemForUser(id, u)
	if err != nil {
		return nil, err
	}
	var req itemUpdateDto
	raw, _ := c.Req.Bytes()
	if err := c.Bind(&req); err != nil {
		return nil, err
	}
	var present map[string]json.RawMessage
	_ = json.Unmarshal(raw, &present)
	has := func(k string) bool {
		for key := range present {
			if strings.EqualFold(key, k) {
				return true
			}
		}
		return false
	}
	newLock := req.LockData != nil && *req.LockData
	lockChanged := it.IsLocked != newLock
	displayOrderChanged := it.Kind == model.KindSeries && !strings.EqualFold(it.Data.DisplayOrder, req.DisplayOrder)
	if req.People != nil {
		var people []PersonInfo
		for _, p := range req.People {
			people = append(people, PersonInfo{Name: p.Name, Role: p.Role, Type: p.Type})
		}
		it.People = people
	}
	// UpdateItem(request, item)
	it.Name = req.Name
	it.ForcedSortName = req.ForcedSortName
	it.OriginalTitle = strings.TrimSpace(req.OriginalTitle)
	it.CriticRating = req.CriticRating
	it.CommunityRating = req.CommunityRating
	it.IndexNumber = req.IndexNumber
	it.ParentIndexNumber = req.ParentIndexNumber
	it.Overview = req.Overview
	it.Genres = nz(req.Genres)
	if it.Kind == model.KindEpisode {
		it.Data.AirsAfterSeasonNumber, it.Data.AirsBeforeEpisodeNumber, it.Data.AirsBeforeSeasonNumber = req.AirsAfterSeasonNumber, req.AirsBeforeEpisodeNumber, req.AirsBeforeSeasonNumber
	}
	if req.Taglines != nil {
		it.Tagline = ""
		if len(req.Taglines) > 0 {
			it.Tagline = req.Taglines[0]
		}
	}
	if req.Studios != nil {
		it.Studios = []string{}
		for _, s := range req.Studios {
			it.Studios = append(it.Studios, s.Name)
		}
	}
	if d := parseOptDate(req.DateCreated); d != nil {
		it.DateCreated = d
	}
	it.EndDate = parseOptDate(req.EndDate)
	it.PremiereDate = parseOptDate(req.PremiereDate)
	it.ProductionYear = req.ProductionYear
	official := strings.TrimSpace(req.OfficialRating)
	it.OfficialRating = official
	it.CustomRating = req.CustomRating
	added, removed := diffTags(it.Tags, nz(req.Tags))
	it.Tags = nz(req.Tags)
	if req.ProductionLocations != nil {
		it.ProductionLocations = req.ProductionLocations
	}
	it.PreferredMetadataCountryCode = req.PreferredMetadataCountryCode
	it.PreferredMetadataLanguage = req.PreferredMetadataLanguage
	if it.Kind == model.KindSeries || it.Kind == model.KindBoxSet {
		it.Data.DisplayOrder = req.DisplayOrder
	}
	if IsVideoKind(it.Kind) || it.Kind == model.KindPhoto {
		it.Data.AspectRatio = req.AspectRatio
	}
	it.IsLocked = newLock
	if req.LockedFields != nil {
		it.LockedFields = req.LockedFields
	}
	if it.Kind == model.KindSeries {
		it.RunTimeTicks = req.RunTimeTicks
	}
	providers := map[string]string{}
	for k, v := range req.ProviderIds {
		if v != "" {
			providers[k] = v
		}
	}
	it.ProviderIDs = providers
	if IsVideoKind(it.Kind) {
		it.Data.Video3DFormat = req.Video3DFormat
	}
	if req.AlbumArtists != nil && hasAlbumArtist(it) {
		it.AlbumArtists = nil
		for _, a := range req.AlbumArtists {
			it.AlbumArtists = append(it.AlbumArtists, strings.TrimSpace(a.Name))
		}
	}
	if req.ArtistItems != nil && hasArtist(it) {
		it.Artists = nil
		for _, a := range req.ArtistItems {
			it.Artists = append(it.Artists, strings.TrimSpace(a.Name))
		}
	}
	switch it.Kind {
	case model.KindAudio, model.KindMusicVideo:
		it.Album = req.Album
	case model.KindSeries:
		it.Data.Status = model.EnumName(model.SeriesStatuses, req.Status)
		if req.AirDays != nil {
			it.Data.AirDays = req.AirDays
			it.Data.AirTime = req.AirTime
		}
	}
	_ = has
	if err := InTx(func() error {
		if err := SaveItem(it); err != nil {
			return err
		}
		// cascade rating/tags to seasons, episodes and tracks
		var children []*Item
		switch it.Kind {
		case model.KindSeries:
			kids, err := loadItems(`WHERE (SeriesId = ? OR ParentId = ?) AND Type IN (?, ?)`, it.ID, it.ID, TypeName(model.KindSeason), TypeName(model.KindEpisode))
			if err != nil {
				return err
			}
			children = kids
		case model.KindSeason:
			kids, err := loadItems(`WHERE (SeasonId = ? OR ParentId = ?) AND Type = ?`, it.ID, it.ID, TypeName(model.KindEpisode))
			if err != nil {
				return err
			}
			children = kids
		case model.KindMusicAlbum:
			kids, err := Children(it.ID)
			if err != nil {
				return err
			}
			children = kids
		}
		for _, ch := range children {
			if !slices.Contains(ch.LockedFields, "OfficialRating") {
				ch.OfficialRating = official
			}
			ch.CustomRating = req.CustomRating
			if !slices.Contains(ch.LockedFields, "Tags") {
				ch.Tags = applyTagDiff(ch.Tags, added, removed)
			}
		}
		if len(children) > 0 {
			if err := SaveItems(children); err != nil {
				return err
			}
		}
		if lockChanged && it.IsFolder {
			ids, err := traverseDown([]string{it.ID}, false)
			if err != nil {
				return err
			}
			for _, id := range ids {
				if id == it.ID {
					continue
				}
				if _, err := jf.Exec(`UPDATE BaseItems SET IsLocked = ? WHERE Id = ?`, b2i(newLock), id); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if displayOrderChanged {
		RefreshItemHook(it.ID, RefreshOptions{MetadataRefreshMode: "FullRefresh", ImageRefreshMode: "FullRefresh", ReplaceAllMetadata: true})
	}
	NotifyLibraryChanged(nil, []string{it.ID}, nil)
	return noContent()
}

func diffTags(current, next []string) (added, removed []string) {
	for _, t := range current {
		if !slices.Contains(next, t) {
			removed = append(removed, t)
		}
	}
	for _, t := range next {
		if !slices.Contains(current, t) {
			added = append(added, t)
		}
	}
	return
}

func applyTagDiff(tags, added, removed []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range append(append([]string{}, tags...), added...) {
		if slices.Contains(removed, t) || seen[strings.ToLower(t)] {
			continue
		}
		seen[strings.ToLower(t)] = true
		out = append(out, t)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func contentTypeOptions(forItem bool) []model.NameValuePair {
	var list []model.NameValuePair
	if forItem {
		list = append(list, model.NameValuePair{Name: "Inherit", Value: ""})
	}
	list = append(list, model.NameValuePair{Name: "Movies", Value: "movies"}, model.NameValuePair{Name: "Music", Value: "music"}, model.NameValuePair{Name: "Shows", Value: "tvshows"})
	if !forItem {
		list = append(list, model.NameValuePair{Name: "Books", Value: "books"})
	}
	list = append(list, model.NameValuePair{Name: "HomeVideos", Value: "homevideos"}, model.NameValuePair{Name: "MusicVideos", Value: "musicvideos"}, model.NameValuePair{Name: "Photos", Value: "photos"})
	if !forItem {
		list = append(list, model.NameValuePair{Name: "MixedContent", Value: ""})
	}
	for i := range list {
		if s := jf.LocalizedString(list[i].Name, ""); s != "" {
			list[i].Name = s
		}
	}
	return list
}

func configuredContentType(it *Item) string {
	cfg := serverConfig()
	if cfg == nil {
		return ""
	}
	p := it.ContainingFolderPath()
	for _, ct := range cfg.ContentTypes {
		if ct.Name != "" && (strings.EqualFold(ct.Name, p) || strings.HasPrefix(strings.ToLower(p)+"/", strings.ToLower(ct.Name)+"/")) {
			return ct.Value
		}
	}
	return ""
}

func getMetadataEditorInfo(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := jf.CurrentUser(c)
	if err != nil {
		return nil, err
	}
	id, err := routeID(c, "itemId")
	if err != nil {
		return nil, err
	}
	it, err := itemForUser(id, u)
	if err != nil {
		return nil, err
	}
	info := model.MetadataEditorInfo{ParentalRatingOptions: jf.ParentalRatings(), ExternalIdInfos: externalIDInfos(it), Countries: jf.Countries(),
		Cultures: jf.Cultures(), ContentTypeOptions: []model.NameValuePair{}}
	if !it.IsVirtualItem && it.Kind != model.KindCollectionFolder && it.Kind != model.KindUserView && it.Kind != model.KindAggregateFolder &&
		it.Kind != model.KindLiveTvChannel && !IsItemByName(it.Kind) && it.ChannelID == "" {
		inherited := ""
		if cf := newDtoCtx().collectionFolderOf(it); cf != nil {
			inherited = cf.CollectionType()
		}
		configured := configuredContentType(it)
		if inherited == "" || configured != "" {
			info.ContentTypeOptions = contentTypeOptions(true)
			if configured != "" {
				info.ContentType = &configured
			}
			if inherited == "" || inherited == model.CollectionTvShows {
				info.ContentTypeOptions = slices.DeleteFunc(info.ContentTypeOptions, func(p model.NameValuePair) bool {
					return strings.TrimSpace(p.Value) != "" && !strings.EqualFold(p.Value, "TvShows")
				})
			}
		}
	}
	return jf.JSON(info)
}

func updateItemContentType(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := jf.CurrentUser(c)
	if err != nil {
		return nil, err
	}
	id, err := routeID(c, "itemId")
	if err != nil {
		return nil, err
	}
	it, err := itemForUser(id, u)
	if err != nil {
		return nil, err
	}
	cfg := jf.ServerConfig()
	p := it.ContainingFolderPath()
	var types []jf.NameValuePair
	for _, t := range cfg.ContentTypes {
		if strings.TrimSpace(t.Name) != "" && !strings.EqualFold(t.Name, p) {
			types = append(types, t)
		}
	}
	if ct := c.Query("contentType"); strings.TrimSpace(ct) != "" {
		types = append(types, jf.NameValuePair{Name: p, Value: ct})
	}
	cfg.ContentTypes = types
	if err := jf.SaveServerConfig(cfg); err != nil {
		return nil, err
	}
	return noContent()
}
