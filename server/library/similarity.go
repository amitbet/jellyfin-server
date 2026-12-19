// Port of SimilarItemsManager, ListenBrainzSimilarArtistProvider and
// ListenBrainzLabsClient. The hosted server permits only the Labs endpoint.
package library

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

const localProvider = "Local Genre/Tag"
const brainzProvider = "ListenBrainz"

func similarityOptions(kind string) []model.LibraryOptionInfoDto {
	out := []model.LibraryOptionInfoDto{}
	switch kind {
	case model.KindMovie, model.KindSeries, model.KindMusicArtist, model.KindMusicAlbum, model.KindAudio:
		out = append(out, model.LibraryOptionInfoDto{Name: localProvider, DefaultEnabled: true})
	}
	if kind == model.KindMusicArtist {
		out = append(out, model.LibraryOptionInfoDto{Name: brainzProvider})
	}
	return out
}

type artistScore struct {
	ID    string  `json:"artist_mbid"`
	Score float64 `json:"score"`
}

// ListenBrainzRequest is replaceable for offline tests. Only a validated
// artist MBID and the upstream default algorithm are sent.
var ListenBrainzRequest = func(mbid string) ([]byte, error) {
	const endpoint = "https://labs.api.listenbrainz.org/similar-artists/json?artist_mbids="
	const algorithm = "&algorithm=session_based_days_1825_session_300_contribution_3_threshold_10_limit_100_filter_True_skip_30"
	resp, err := wasmserver.Net.Request(wasmserver.NetRequest{Method: "GET", URL: endpoint + mbid + algorithm, TimeoutMs: 4000, Headers: map[string]string{"Accept": "application/json"}})
	if err != nil || resp.Status != 200 {
		return nil, err
	}
	return resp.Bytes()
}

func init() {
	jf.AddMigration("1203_artist_similarity", `CREATE TABLE IF NOT EXISTS ArtistSimilarity(Mbid TEXT PRIMARY KEY, Updated INTEGER NOT NULL, Matches TEXT NOT NULL)`)
}

func artistMatches(mbid string) []string {
	var cached struct{ Matches string }
	var ids []string
	now := time.Now().Unix()
	if ok, _ := jf.QueryOne(&cached, "SELECT Matches FROM ArtistSimilarity WHERE Mbid=? AND Updated>?", mbid, now-86400); ok && json.Unmarshal([]byte(cached.Matches), &ids) == nil {
		return ids
	}
	data, err := ListenBrainzRequest(mbid)
	var scores []artistScore
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &scores) != nil {
		return nil
	}
	sort.SliceStable(scores, func(i, j int) bool { return scores[i].Score > scores[j].Score })
	for _, s := range scores {
		id := NormalizeID(s.ID)
		if id != "" && id != NormalizeID(mbid) && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
		if len(ids) >= 100 {
			break
		}
	}
	raw, _ := json.Marshal(ids)
	_, _ = jf.Exec("INSERT OR REPLACE INTO ArtistSimilarity VALUES(?,?,?)", mbid, now, string(raw))
	return ids
}

// By-name artists may have no physical parent. Resolve them through the
// user's visible tracks, so choosing a provider on one library never opts
// another library into remote lookups.
func similarArtists(it *Item, u *jf.User, limit int) ([]*Item, bool, error) {
	vfs, err := VirtualFolders()
	if err != nil {
		return nil, false, err
	}
	for _, vf := range vfs {
		opts := vf.LibraryOptions
		if opts == nil || !opts.Enabled || !opts.EnableInternetProviders {
			continue
		}
		var config *model.TypeOptions
		for i := range opts.TypeOptions {
			if opts.TypeOptions[i].Type == model.KindMusicArtist {
				config = &opts.TypeOptions[i]
				break
			}
		}
		if config == nil || !slices.Contains(config.SimilarItemProviders, brainzProvider) {
			continue
		}
		tops := physicalIDs(vf)
		if len(tops) == 0 || it.TopParentID != "" && !slices.Contains(tops, it.TopParentID) {
			continue
		}
		if u != nil {
			folder, err := GetItem(vf.ID)
			if err != nil {
				return nil, false, err
			}
			if folder == nil || !IsVisible(folder, u) {
				continue
			}
		}
		q := NewUserQuery(u)
		q.TopParentIds = tops
		q.IncludeItemTypes = []string{model.KindAudio}
		q.GroupByPresentationUniqueKey = false
		tail, args := buildQuery(q, nil)
		// Only single-artist credits can be matched to an unambiguous tag.
		tracks := `SELECT DISTINCT v.Value AS Name,lower(replace(p.ProviderValue,'-','')) AS Mbid FROM BaseItemProviders p
 JOIN ItemValuesMap m ON m.ItemId=p.ItemId JOIN ItemValues v ON v.ItemValueId=m.ItemValueId
 WHERE p.ProviderId='MusicBrainzArtist' AND v.Type=0 AND p.ItemId IN (SELECT b.Id ` + tail + `)
 AND NOT EXISTS(SELECT 1 FROM ItemValuesMap x JOIN ItemValues y ON y.ItemValueId=x.ItemValueId WHERE x.ItemId=m.ItemId AND y.Type=0 AND y.ItemValueId<>v.ItemValueId)`
		var source struct{ Mbid string }
		found, err := jf.QueryOne(&source, tracks+" AND v.CleanValue=? LIMIT 1", append(args, it.CleanName)...)
		if err != nil {
			return nil, false, err
		}
		if !found || NormalizeID(source.Mbid) == "" {
			continue
		}
		remote := func() ([]*Item, error) {
			ids := artistMatches(DashedID(source.Mbid))
			if len(ids) == 0 {
				return nil, nil
			}
			ph, params := inList(ids)
			var rows []struct{ Name, Mbid string }
			if err := jf.QueryRows(&rows, "SELECT * FROM ("+tracks+") WHERE Mbid IN ("+ph+")", append(args, params...)...); err != nil {
				return nil, err
			}
			byID := map[string]string{}
			for _, r := range rows {
				byID[r.Mbid] = r.Name
			}
			var out []*Item
			for _, id := range ids {
				name := byID[id]
				if name == "" || strings.EqualFold(name, it.Name) {
					continue
				}
				artist, err := GetOrCreateByName(model.KindMusicArtist, name)
				if err != nil {
					return nil, err
				}
				if artist != nil && IsVisibleStandalone(artist, u) {
					out = append(out, artist)
				}
				if limit > 0 && len(out) >= limit {
					break
				}
			}
			return out, nil
		}
		order := config.SimilarItemProviderOrder
		if len(order) == 0 {
			order = config.SimilarItemProviders
		}
		// Local matches have priority when the administrator puts them first.
		if slices.Contains(config.SimilarItemProviders, localProvider) && slices.Index(order, localProvider) >= 0 && slices.Index(order, localProvider) < slices.Index(order, brainzProvider) && len(it.Genres)+len(it.Tags) > 0 {
			return nil, false, nil
		}
		items, err := remote()
		return items, len(items) > 0 || !slices.Contains(config.SimilarItemProviders, localProvider), err
	}
	return nil, false, nil
}
