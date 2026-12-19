// Port of Jellyfin.Api/Controllers/LiveTvController.cs. Channel sources
// stay separate from BaseItems so ordinary item searches cannot expose URLs.
package library

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/api"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func registerLiveSources() {
	api.SaveLiveTVConfig = saveTV
	route("GET", "/LiveTv/TunerHosts/Types", jf.Elevated, func(*jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON([]map[string]string{{"Name": "M3U Tuner", "Id": "m3u"}})
	})
	route("GET", "/LiveTv/ListingProviders/Default", jf.Elevated, func(*jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(map[string]any{"Type": "xmltv", "EnableAllTuners": true, "ChannelMappings": []any{}})
	})
	for key, kind := range map[string]string{"TunerHosts": "m3u", "ListingProviders": "xmltv"} {
		for _, method := range []string{"POST", "DELETE"} {
			route(method, "/LiveTv/"+key, jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
				var cfg map[string]any
				if err := jf.NamedConfig("livetv", &cfg); err != nil {
					return nil, err
				}
				id := c.Query("id")
				var body map[string]any
				if method == "POST" {
					if err := c.Bind(&body); err != nil {
						return nil, err
					}
					if body == nil {
						return nil, jf.BadRequest("Missing provider")
					}
					typ, _ := body["Type"].(string)
					if !strings.EqualFold(typ, kind) {
						return nil, jf.BadRequest("Unsupported provider")
					}
					id, _ = body["Id"].(string)
					if id == "" {
						id = jf.NewID()
						body["Id"] = id
					}
				} else if id == "" {
					return nil, jf.BadRequest("Missing provider ID")
				}
				entries, _ := cfg[key].([]any)
				entries = slices.DeleteFunc(entries, func(v any) bool { m, _ := v.(map[string]any); return m["Id"] == id })
				if body != nil {
					entries = append(entries, body)
				}
				cfg[key] = entries
				if err := saveTV(cfg); err != nil {
					return nil, err
				}
				if body == nil {
					return noContent()
				}
				return jf.JSON(body)
			})
		}
	}
	route("GET", "/LiveTv/Info", jf.LiveTvAccess, func(c *jf.Ctx) (*wasmserver.Response, error) {
		enabled := tvEnabled()
		users := []string{}
		if enabled && c.Auth.UserID != "" {
			users = append(users, c.Auth.UserID)
		}
		return jf.JSON(map[string]any{"Services": []any{}, "EnabledUsers": users, "IsEnabled": enabled})
	})
	route("GET", "/LiveTv/GuideInfo", jf.LiveTvAccess, func(c *jf.Ctx) (*wasmserver.Response, error) {
		var row struct{ First, Last int64 }
		if _, err := jf.QueryOne(&row, "SELECT coalesce(min(Start),unixepoch()) AS First,coalesce(max(Stop),unixepoch()) AS Last FROM TvGuide"); err != nil {
			return nil, err
		}
		return jf.JSON(map[string]string{"StartDate": model.FormatDate(time.Unix(row.First, 0).UTC()), "EndDate": model.FormatDate(time.Unix(row.Last, 0).UTC())})
	})
	for _, path := range []string{"Channels", "Channels/{channelId}", "Programs", "Programs/Recommended", "Programs/{programId}"} {
		route("GET", "/LiveTv/"+path, jf.LiveTvAccess, func(c *jf.Ctx) (*wasmserver.Response, error) {
			if strings.HasPrefix(path, "Channels") {
				return tvChannels(c)
			}
			return tvPrograms(c, path == "Programs/Recommended", false)
		})
	}
	route("POST", "/LiveTv/Programs", jf.LiveTvAccess, func(c *jf.Ctx) (*wasmserver.Response, error) { return tvPrograms(c, false, true) })
}

func saveTV(cfg map[string]any) error {
	var opt tvOptions
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if json.Unmarshal(data, &opt) != nil {
		return jf.BadRequest("Invalid Live TV settings")
	}
	return InTx(func() error {
		if err := refreshTV(opt, true); err != nil {
			return err
		}
		return jf.SaveNamedConfig("livetv", cfg)
	})
}

type guideRow struct {
	Id, Title, Description, Rating, Genres, ChannelId, ChannelName, Number, Media string
	Start, Stop                                                                   int64
}

const guideSelect = "SELECT p.Id,p.Title,p.Description,p.Rating,p.Genres,p.Start,p.Stop,c.Id AS ChannelId,c.Name AS ChannelName,c.Number,c.Media FROM TvGuide p JOIN TvChannels c ON c.External=p.External"

func (p guideRow) dto(u *jf.User) *model.BaseItemDto {
	if !IsVisible(&Item{Kind: model.KindLiveTvProgram, OfficialRating: p.Rating}, u) {
		return nil
	}
	d := &model.BaseItemDto{Id: p.Id, Name: p.Title, ServerId: jf.SystemID(), Type: model.KindTvProgram, MediaType: p.Media, ChannelName: p.ChannelName, ChannelNumber: p.Number, ChannelId: model.Ptr(model.GuidN(p.ChannelId)), StartDate: model.Ptr(model.FormatDate(time.Unix(p.Start, 0).UTC())), EndDate: model.Ptr(model.FormatDate(time.Unix(p.Stop, 0).UTC())), RunTimeTicks: model.Ptr((p.Stop - p.Start) * TicksPerSecond), Overview: p.Description, OfficialRating: p.Rating}
	_ = json.Unmarshal([]byte(p.Genres), &d.Genres)
	return d
}
func tvChannels(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	id := c.Param("channelId")
	start := max(0, c.QueryInt("startIndex", 0))
	limit := max(0, c.QueryInt("limit", 1000))
	out := []model.BaseItemDto{}
	total := 0
	sql := currentChannels
	var args []any
	if id != "" {
		sql += " WHERE c.Id=?"
		args = append(args, NormalizeID(id))
		start = 0
		limit = 1
	}
	sql += " ORDER BY CAST(c.Number AS INTEGER),c.Number,c.Name,c.Id"
	includeCurrent := qBoolDefault(c, "addCurrentProgram", true)
	err = batchedRows(&model.InternalItemsQuery{}, sql, args, func(rows []tvChannel) bool {
		for _, ch := range rows {
			if !IsVisible(ch.item(), u) {
				continue
			}
			if term := c.Query("searchTerm"); term != "" && !strings.Contains(strings.ToLower(ch.Name), strings.ToLower(term)) {
				continue
			}
			total++
			if total <= start || len(out) >= limit {
				continue
			}
			typ := "TV"
			if ch.Media == "Audio" {
				typ = "Radio"
			}
			d := model.BaseItemDto{Id: ch.Id, Name: ch.Name, Number: ch.Number, ChannelNumber: ch.Number, ServerId: jf.SystemID(), Type: model.KindTvChannel, ChannelType: &typ, MediaType: ch.Media}
			if includeCurrent && ch.ProgramId != "" {
				p := guideRow{Id: ch.ProgramId, Title: ch.Title, Description: ch.Description, Rating: ch.Rating, Genres: ch.Genres, ChannelId: ch.Id, ChannelName: ch.Name, Media: ch.Media, Number: ch.Number, Start: ch.Start, Stop: ch.Stop}
				d.CurrentProgram = p.dto(u)
			}
			out = append(out, d)
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	return tvResults(out, total, start, id)
}
func tvResults(out []model.BaseItemDto, total, start int, id string) (*wasmserver.Response, error) {
	if id != "" {
		if len(out) == 0 {
			return nil, jf.NotFound("Live TV item not found")
		}
		return jf.JSON(out[0])
	}
	return resultOf(out, total, &start)
}
func tvPrograms(c *jf.Ctx, recommended, post bool) (*wasmserver.Response, error) {
	u, err := userFor(c)
	if err != nil {
		return nil, err
	}
	if u != nil && !u.Policy.EnableLiveTvAccess {
		return resultOf(nil, 0, nil)
	}
	q := struct {
		ChannelIds                                         []string
		MinStartDate, MaxStartDate, MinEndDate, MaxEndDate string
		IsAiring                                           *bool
		StartIndex, Limit                                  int
	}{c.QueryAll("channelIds"), c.Query("minStartDate"), c.Query("maxStartDate"), c.Query("minEndDate"), c.Query("maxEndDate"), c.QueryBool("isAiring"), c.QueryInt("startIndex", 0), c.QueryInt("limit", 1000)}
	if post {
		if err := c.Bind(&q); err != nil {
			return nil, err
		}
	}
	sql := guideSelect + " WHERE 1=1"
	var args []any
	id := c.Param("programId")
	if id != "" {
		sql += " AND p.Id=?"
		args = append(args, NormalizeID(id))
		q.StartIndex = 0
		q.Limit = 1
	}
	if len(q.ChannelIds) > 0 {
		for i, v := range q.ChannelIds {
			q.ChannelIds[i] = NormalizeID(v)
		}
		ph, ids := inList(q.ChannelIds)
		sql += " AND c.Id IN (" + ph + ")"
		args = append(args, ids...)
	}
	for op, v := range map[string]string{"p.Start>=": q.MinStartDate, "p.Start<=": q.MaxStartDate, "p.Stop>=": q.MinEndDate, "p.Stop<=": q.MaxEndDate} {
		if v == "" {
			continue
		}
		t, ok := model.ParseDate(v)
		if !ok {
			return nil, jf.BadRequest("Invalid guide date")
		}
		sql += " AND " + op + "?"
		args = append(args, t.Unix())
	}
	if recommended || q.IsAiring != nil {
		now := time.Now().Unix()
		if q.IsAiring != nil && !*q.IsAiring {
			sql += " AND NOT (p.Start<=? AND p.Stop>?)"
		} else {
			sql += " AND p.Start<=? AND p.Stop>?"
		}
		args = append(args, now, now)
	}
	total := 0
	out := []model.BaseItemDto{}
	q.StartIndex = max(q.StartIndex, 0)
	err = batchedRows(&model.InternalItemsQuery{}, sql+" ORDER BY p.Start,c.Id,p.Id", args, func(rows []guideRow) bool {
		for _, p := range rows {
			if d := p.dto(u); d != nil {
				total++
				if total > q.StartIndex && len(out) < q.Limit {
					out = append(out, *d)
				}
			}
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	return tvResults(out, total, q.StartIndex, id)
}
