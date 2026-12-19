// Package remote runs the remote metadata providers (TMDb) after the local
// scan, as its own background job, so browsing works offline and the scan
// never waits on the network. It is the remote half of
// MediaBrowser.Providers/Manager/MetadataService.RefreshWithProviders
// (ExecuteRemoteProviders + MergeData) and ItemImageProvider's remote image
// selection, plus ItemLookupController's remote search hooks.
//
// Queue: the ScanRemote table (created by library/scan). Each onJob call
// handles a few items with a bounded number of TMDb requests; HTTP 429 sets
// NotBefore from Retry-After.
package remote

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/metadata/tmdb"
	"github.com/amitbet/jellyfin-server/server/model"
)

// JobName is the background job's name (hidden from ScheduledTasks).
const JobName = "Remote Metadata"

const (
	maxRequestsPerCall = 12
	maxItemsPerCall    = 4
	budget             = 2500 * time.Millisecond
)

var nowFn = func() time.Time { return time.Now().UTC() }

func init() {
	jf.AddJob(&jf.Job{Name: JobName, Hidden: true, DeferDuringPlayback: true, Run: run})
	library.RemoteSearchHook = remoteSearch
	library.ApplyRemoteSearchHook = applySearchResult
}

type row struct {
	ItemId     string
	LibraryId  *string
	ReplaceAll jf.Bool
	Attempts   int
}

func run(nowMs int64) (int64, error) {
	var rows []row
	if err := jf.QueryRows(&rows, `SELECT ItemId, LibraryId, ReplaceAll, Attempts FROM ScanRemote WHERE NotBefore <= ? ORDER BY Seq LIMIT ?`, nowMs, maxItemsPerCall); err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return 0, nil
		}
		return 0, err
	}
	if len(rows) == 0 {
		var pending []struct{ N int }
		_ = jf.QueryRows(&pending, `SELECT COUNT(*) AS N FROM ScanRemote`)
		if len(pending) > 0 && pending[0].N > 0 {
			return 5000, nil
		}
		return 0, nil
	}
	client := tmdb.NewClient(tmdb.DefaultConfig)
	client.MaxRequests = maxRequestsPerCall
	deadline := time.Now().Add(budget)
	for _, r := range rows {
		if time.Now().After(deadline) {
			break
		}
		err := refreshOne(client, r)
		var rl *tmdb.ErrRateLimited
		switch {
		case err == nil:
			_, _ = jf.Exec(`DELETE FROM ScanRemote WHERE ItemId = ? AND LibraryId IS ? AND ReplaceAll = ?`, r.ItemId, r.LibraryId, r.ReplaceAll)
		case errors.Is(err, errPostpone):
			_, _ = jf.Exec(`UPDATE ScanRemote SET NotBefore = ?, Seq = ? WHERE ItemId = ?`, nowMs+5000, nowFn().UnixNano(), r.ItemId)
		case errors.As(err, &rl):
			_, _ = jf.Exec(`UPDATE ScanRemote SET NotBefore = ? WHERE NotBefore < ?`, nowMs+rl.RetryAfter.Milliseconds(), nowMs+rl.RetryAfter.Milliseconds())
			return rl.RetryAfter.Milliseconds(), nil
		case errors.Is(err, tmdb.ErrBudget):
			return 200, nil
		default:
			wasmserver.Log("warn", "remote metadata", r.ItemId, err.Error())
			_, _ = jf.Exec(`UPDATE ScanRemote SET Attempts = Attempts + 1, NotBefore = ? WHERE ItemId = ?`, nowMs+60_000, r.ItemId)
			_, _ = jf.Exec(`DELETE FROM ScanRemote WHERE ItemId = ? AND Attempts >= 3`, r.ItemId)
		}
	}
	return 200, nil
}

var errPostpone = errors.New("postpone")

// fetcherEnabled honours LibraryOptions.TypeOptions[type].MetadataFetchers
// and EnableInternetProviders.
func fetcherEnabled(opts *model.LibraryOptions, kind string) bool {
	if opts == nil {
		return true
	}
	if !opts.EnableInternetProviders {
		return false
	}
	for _, t := range opts.TypeOptions {
		if strings.EqualFold(t.Type, kind) {
			for _, f := range t.MetadataFetchers {
				if strings.EqualFold(f, tmdb.ProviderName) {
					return true
				}
			}
			return false
		}
	}
	return true
}

func languageFor(it *library.Item, opts *model.LibraryOptions) (string, string) {
	lang, country := it.PreferredMetadataLanguage, it.PreferredMetadataCountryCode
	if lang == "" && opts != nil {
		lang = opts.PreferredMetadataLanguage
	}
	if country == "" && opts != nil {
		country = opts.MetadataCountryCode
	}
	if cfg := jf.ServerConfig(); cfg != nil {
		if lang == "" {
			lang = cfg.PreferredMetadataLanguage
		}
		if country == "" {
			country = cfg.MetadataCountryCode
		}
	}
	if lang == "" {
		lang = "en"
	}
	if country == "" {
		country = "US"
	}
	return lang, country
}

func lookupFor(it *library.Item, opts *model.LibraryOptions) (tmdb.LookupInfo, error) {
	lang, country := languageFor(it, opts)
	info := tmdb.LookupInfo{Kind: it.Kind, Name: it.Name, Year: it.ProductionYear, ProviderIDs: it.ProviderIDs, Language: lang, Country: country,
		IndexNumber: it.IndexNumber, ParentIndexNumber: it.ParentIndexNumber, IndexNumberEnd: it.Data.IndexNumberEnd}
	if it.Kind == model.KindSeason || it.Kind == model.KindEpisode {
		if it.SeriesID == "" {
			return info, nil
		}
		series, err := library.GetItem(it.SeriesID)
		if err != nil || series == nil {
			return info, err
		}
		info.SeriesProviderIDs = series.ProviderIDs
		if series.ProviderIDs["Tmdb"] == "" {
			var pending []struct{ N int }
			_ = jf.QueryRows(&pending, `SELECT COUNT(*) AS N FROM ScanRemote WHERE ItemId = ?`, series.ID)
			if len(pending) > 0 && pending[0].N > 0 {
				return info, errPostpone
			}
		}
	}
	return info, nil
}

func refreshOne(c *tmdb.Client, r row) error {
	it, err := library.GetItem(r.ItemId)
	if err != nil || it == nil || it.IsLocked {
		return err
	}
	opts, err := library.LibraryOptionsFor(it)
	if err != nil {
		return err
	}
	if !fetcherEnabled(opts, it.Kind) {
		return nil
	}
	info, err := lookupFor(it, opts)
	if err != nil {
		return err
	}
	res, err := c.GetMetadata(info)
	if err != nil {
		return err
	}
	if !res.HasMetadata {
		return nil
	}
	if r.LibraryId == nil {
		// A scan retry must preserve edits made while TMDb was responding.
		return library.InTx(func() error {
			current, err := library.GetItem(r.ItemId)
			if err != nil || current == nil || current.IsLocked {
				return err
			}
			if img := current.GetImage("Primary", 0); img != nil && !img.IsDynamicImage() {
				return nil
			}
			for _, image := range tmdb.OrderByLanguage(res.Images, info.Language) {
				if image.Type == "Primary" && image.URL != "" {
					applyImages(current, &tmdb.Result{Images: []tmdb.RemoteImage{image}}, false)
					return library.SaveImages(current.ID, current.Images)
				}
			}
			return nil
		})
	}
	replace := bool(r.ReplaceAll) || it.Data.Extra["HasNfo"] != "true"
	people := Apply(it, res, replace, bool(r.ReplaceAll))
	return library.InTx(func() error {
		if err := library.SaveItem(it); err != nil {
			return err
		}
		return savePersonItems(people)
	})
}

func locked(it *library.Item, field string) bool {
	for _, f := range it.LockedFields {
		if strings.EqualFold(f, field) {
			return true
		}
	}
	return false
}

func setStr(dst *string, v string, replace bool) {
	if v != "" && (replace || *dst == "") {
		*dst = v
	}
}

// Apply merges a provider result into an item (MetadataService.MergeData
// with replaceData) and picks remote images (ItemImageProvider). It
// returns the people with images/ids for the Person items.
func Apply(it *library.Item, res *tmdb.Result, replace, replaceImages bool) []tmdb.Person {
	if !locked(it, "Name") && strings.TrimSpace(res.Name) != "" && (replace || it.Name == "") {
		it.Name = res.Name
	}
	setStr(&it.Data.OriginalLanguage, res.OriginalLanguage, replace)
	setStr(&it.OriginalTitle, res.OriginalTitle, replace)
	if res.CommunityRating != nil && (replace || it.CommunityRating == nil) {
		it.CommunityRating = res.CommunityRating
	}
	if res.EndDate != nil && (replace || it.EndDate == nil) {
		it.EndDate = res.EndDate
	}
	if !locked(it, "Genres") && len(res.Genres) > 0 && (replace || len(it.Genres) == 0) {
		it.Genres = res.Genres
	}
	if res.IndexNumber != nil && (replace || it.IndexNumber == nil) {
		it.IndexNumber = res.IndexNumber
	}
	if !locked(it, "OfficialRating") {
		setStr(&it.OfficialRating, res.OfficialRating, replace)
	}
	if !locked(it, "Overview") {
		setStr(&it.Overview, res.Overview, replace)
	}
	if res.ParentIndexNumber != nil && (replace || it.ParentIndexNumber == nil) {
		it.ParentIndexNumber = res.ParentIndexNumber
	}
	if res.PremiereDate != nil && (replace || it.PremiereDate == nil) {
		it.PremiereDate = res.PremiereDate
	}
	if res.ProductionYear != nil && (replace || it.ProductionYear == nil) {
		it.ProductionYear = res.ProductionYear
	}
	if !locked(it, "Runtime") && res.RunTimeTicks != nil && (replace || it.RunTimeTicks == nil) && (it.Kind == model.KindSeries || it.RunTimeTicks == nil) {
		it.RunTimeTicks = res.RunTimeTicks
	}
	if !locked(it, "Studios") && len(res.Studios) > 0 && (replace || len(it.Studios) == 0) {
		it.Studios = res.Studios
	}
	if !locked(it, "Tags") && len(res.Tags) > 0 && (replace || len(it.Tags) == 0) {
		it.Tags = res.Tags
	}
	if !locked(it, "ProductionLocations") && len(res.ProductionLocations) > 0 && (replace || len(it.ProductionLocations) == 0) {
		it.ProductionLocations = res.ProductionLocations
	}
	setStr(&it.Tagline, res.Tagline, replace)
	if it.Kind == model.KindSeries && res.Status != "" && (replace || it.Data.Status == "") {
		it.Data.Status = res.Status
	}
	for k, v := range res.ProviderIDs {
		if it.ProviderIDs == nil {
			it.ProviderIDs = map[string]string{}
		}
		if _, ok := it.ProviderIDs[k]; !ok || replace {
			it.ProviderIDs[k] = v
		}
	}
	if res.CollectionName != "" {
		if it.Data.Extra == nil {
			it.Data.Extra = map[string]string{}
		}
		if it.Data.Extra["CollectionName"] == "" || replace {
			it.Data.Extra["CollectionName"] = res.CollectionName
		}
	}
	if len(res.Trailers) > 0 && (replace || len(it.Data.RemoteTrailers) == 0) {
		var t []model.MediaUrl
		for _, x := range res.Trailers {
			t = append(t, model.MediaUrl{Url: x.URL, Name: x.Name})
		}
		it.Data.RemoteTrailers = t
	}
	var withImages []tmdb.Person
	if !locked(it, "Cast") && len(res.People) > 0 {
		existing, _ := library.GetPeople(it.ID)
		if replace || len(existing) == 0 {
			var people []library.PersonInfo
			for _, p := range res.People {
				people = append(people, library.PersonInfo{Name: p.Name, Role: p.Role, Type: p.Type, SortOrder: p.SortOrder})
				if p.ImageURL != "" || p.TmdbID != "" {
					withImages = append(withImages, p)
				}
			}
			it.People = people
		}
	}
	applyImages(it, res, replaceImages)
	return withImages
}

// applyImages picks the best image per type (OrderByLanguageDescending)
// for types the item lacks; backdrops are limited to one (the default
// ImageOptions limit) unless the item has none.
func applyImages(it *library.Item, res *tmdb.Result, replaceImages bool) {
	lang := it.PreferredMetadataLanguage
	byType := map[string][]tmdb.RemoteImage{}
	for _, im := range res.Images {
		byType[im.Type] = append(byType[im.Type], im)
	}
	if replaceImages {
		var keep []library.ImageInfo
		for _, img := range it.Images {
			if img.IsLocalFile() {
				keep = append(keep, img)
			}
		}
		it.Images = keep
	}
	now := nowFn()
	for _, typ := range []string{"Primary", "Logo", "Backdrop"} {
		list := tmdb.OrderByLanguage(byType[typ], lang)
		if len(list) == 0 {
			continue
		}
		if cur := it.GetImage(typ, 0); cur != nil {
			if !cur.IsDynamicImage() {
				continue
			}
			// Remote image providers rank before the embedded image
			// extractor and the screen grabber (ProviderManager order).
			it.RemoveImage(*cur)
		}
		best := list[0]
		if typ == "Backdrop" {
			for _, b := range list {
				if b.Width == 0 || b.Width >= 1280 {
					best = b
					break
				}
			}
		}
		it.Images = append(it.Images, library.ImageInfo{Path: best.URL, Type: typ, DateModified: now, Width: best.Width, Height: best.Height})
	}
}

// savePersonItems gives Person items their TMDb id and image
// (LibraryManager.UpdatePeopleAsync downloads PersonInfo.ImageUrl).
func savePersonItems(people []tmdb.Person) error {
	var save []*library.Item
	for _, p := range people {
		pi, err := library.GetOrCreateByName(model.KindPerson, p.Name)
		if err != nil || pi == nil {
			continue
		}
		changed := false
		if p.TmdbID != "" && pi.ProviderIDs["Tmdb"] == "" {
			if pi.ProviderIDs == nil {
				pi.ProviderIDs = map[string]string{}
			}
			pi.ProviderIDs["Tmdb"] = p.TmdbID
			changed = true
		}
		if p.ImageURL != "" && !pi.HasImage("Primary") {
			pi.Images = append(pi.Images, library.ImageInfo{Path: p.ImageURL, Type: "Primary", DateModified: nowFn()})
			changed = true
		}
		if changed {
			pi.People = nil
			save = append(save, pi)
		}
	}
	if len(save) == 0 {
		return nil
	}
	return library.SaveItems(save)
}

// ---- ItemLookupController hooks ----

type searchQuery struct {
	SearchInfo struct {
		Name                string            `json:"Name"`
		Year                *int              `json:"Year"`
		ProviderIds         map[string]string `json:"ProviderIds"`
		MetadataLanguage    string            `json:"MetadataLanguage"`
		MetadataCountryCode string            `json:"MetadataCountryCode"`
		IndexNumber         *int              `json:"IndexNumber"`
		ParentIndexNumber   *int              `json:"ParentIndexNumber"`
		SeriesProviderIds   map[string]string `json:"SeriesProviderIds"`
	} `json:"SearchInfo"`
	ItemId                   string `json:"ItemId"`
	SearchProviderName       string `json:"SearchProviderName"`
	IncludeDisabledProviders bool   `json:"IncludeDisabledProviders"`
}

func remoteSearch(kind string, body json.RawMessage) ([]any, error) {
	var q searchQuery
	if err := json.Unmarshal(body, &q); err != nil {
		return nil, err
	}
	if q.SearchProviderName != "" && !strings.EqualFold(q.SearchProviderName, tmdb.ProviderName) {
		return []any{}, nil
	}
	lang, country := q.SearchInfo.MetadataLanguage, q.SearchInfo.MetadataCountryCode
	if lang == "" {
		lang = "en"
	}
	if country == "" {
		country = "US"
	}
	info := tmdb.LookupInfo{Kind: kind, Name: q.SearchInfo.Name, Year: q.SearchInfo.Year, ProviderIDs: q.SearchInfo.ProviderIds, Language: lang, Country: country,
		IndexNumber: q.SearchInfo.IndexNumber, ParentIndexNumber: q.SearchInfo.ParentIndexNumber, SeriesProviderIDs: q.SearchInfo.SeriesProviderIds}
	results, err := tmdb.NewClient(tmdb.DefaultConfig).Search(info)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(results))
	for _, r := range results {
		out = append(out, r)
	}
	return out, nil
}

// applySearchResult is ProviderManager.RefreshFullItem with a chosen
// RemoteSearchResult: the item takes the result's provider ids and is
// refreshed from TMDb with ReplaceAllMetadata.
func applySearchResult(itemID string, body json.RawMessage, replaceAllImages bool) error {
	var sr struct {
		ProviderIds map[string]string `json:"ProviderIds"`
	}
	if err := json.Unmarshal(body, &sr); err != nil {
		return err
	}
	it, err := library.GetItem(itemID)
	if err != nil || it == nil {
		return err
	}
	it.ProviderIDs = map[string]string{}
	for k, v := range sr.ProviderIds {
		if v != "" {
			it.ProviderIDs[k] = v
		}
	}
	it.People = nil
	if err := library.SaveItem(it); err != nil {
		return err
	}
	opts, _ := library.LibraryOptionsFor(it)
	info, err := lookupFor(it, opts)
	if err != nil && !errors.Is(err, errPostpone) {
		return err
	}
	c := tmdb.NewClient(tmdb.DefaultConfig)
	res, err := c.GetMetadata(info)
	if err != nil {
		return err
	}
	if !res.HasMetadata {
		return nil
	}
	people := Apply(it, res, true, replaceAllImages)
	return library.InTx(func() error {
		if err := library.SaveItem(it); err != nil {
			return err
		}
		return savePersonItems(people)
	})
}
