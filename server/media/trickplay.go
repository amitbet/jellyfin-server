// Port of TrickplayController, TrickplayManager.GetHlsPlaylist and
// DynamicHlsHelper.AddTrickplay. The host can seek to one frame per call.
// A 1x1 tile keeps extraction bounded and requires no media-folder writes.
package media

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	library.TrickplayFor = trickplayFor
	jf.Route("GET", "/Videos/{itemId}/Trickplay/{width}/tiles.m3u8", jf.Authenticated, trickplay)
	jf.Route("GET", "/Videos/{itemId}/Trickplay/{width}/{index}", jf.Authenticated, trickplay)
}

func previews(it *library.Item) []model.TrickplayInfoDto {
	if it == nil || !library.IsVideoKind(it.Kind) || it.Path == "" || GetPathProtocol(it.Path) != model.ProtocolFile || it.Width == nil || it.Height == nil || *it.Width <= 0 || *it.Height <= 0 || it.RunTimeTicks == nil || *it.RunTimeTicks <= 0 {
		return nil
	}
	opt, err := library.LibraryOptionsFor(it)
	if err != nil || opt == nil || !opt.Enabled || !opt.EnableTrickplayImageExtraction {
		return nil
	}
	cfg := jf.ServerConfig().TrickplayOptions
	interval := max(1000, cfg.Interval)
	count := (*it.RunTimeTicks-1)/10000/int64(interval) + 1
	if count > 20000 {
		return nil
	}
	var out []model.TrickplayInfoDto
	for _, w := range cfg.WidthResolutions {
		if w <= 0 || w > 1280 {
			continue
		}
		w = min(w, *it.Width)
		h := max(2, int(float64(*it.Height)*float64(w)/float64(*it.Width)/2+0.5)*2)
		if h > 1280 {
			continue
		}
		out = append(out, model.TrickplayInfoDto{Width: w, Height: h, Interval: interval, ThumbnailCount: int(count), TileWidth: 1, TileHeight: 1, Bandwidth: max(1, int(int64(8000)*int64(w*h)/int64(interval)))})
	}
	slices.SortFunc(out, func(a, b model.TrickplayInfoDto) int { return a.Width - b.Width })
	return slices.Compact(out)
}

func trickplayFor(it *library.Item, u *jf.User) map[string]map[string]any {
	out := map[string]map[string]any{}
	if library.PlayAccess(u) == "None" {
		return out
	}
	for _, v := range mediaSourceItems(it) {
		if v.it.ID != it.ID && !library.IsVisibleStandalone(v.it, u) {
			continue
		}
		for _, d := range previews(v.it) {
			if out[v.it.ID] == nil {
				out[v.it.ID] = map[string]any{}
			}
			out[v.it.ID][strconv.Itoa(d.Width)] = d
		}
	}
	return out
}
func appendTrickplay(b *strings.Builder, id, token string, u *jf.User) {
	if library.PlayAccess(u) == "None" {
		return
	}
	it, err := loadItemFor(id, u)
	if err != nil {
		return
	}
	for _, d := range previews(it) {
		fmt.Fprintf(b, "#EXT-X-IMAGE-STREAM-INF:BANDWIDTH=%d,RESOLUTION=%dx%d,CODECS=\"jpeg\",URI=\"Trickplay/%d/tiles.m3u8?MediaSourceId=%s&ApiKey=%s\"\n", d.Bandwidth, d.Width, d.Height, d.Width, it.ID, url.QueryEscape(token))
	}
}

func trickplay(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := jf.CurrentUser(c)
	if err != nil {
		return nil, err
	}
	if library.PlayAccess(u) == "None" {
		return nil, jf.Forbidden("Playback disabled")
	}
	it, err := loadItemFor(c.Param("itemId"), u)
	if err != nil {
		return nil, err
	}
	if src := c.Query("mediaSourceId"); src != "" {
		id := jf.FormatID(src)
		found := false
		for _, v := range mediaSourceItems(it) {
			if v.it.ID == id && library.IsVisibleStandalone(v.it, u) {
				it = v.it
				found = true
				break
			}
		}
		if !found {
			return nil, jf.NotFound("Unknown media source")
		}
	}
	for _, d := range previews(it) {
		if strconv.Itoa(d.Width) != c.Param("width") {
			continue
		}
		if name := c.Param("index"); name != "" {
			i, err := strconv.Atoi(strings.TrimSuffix(name, ".jpg"))
			if err != nil || i < 0 || i >= d.ThumbnailCount {
				break
			}
			frame, err := wasmserver.Media.ExtractImage(it.Path, float64(i)*float64(d.Interval)/1000, -1, d.Width)
			if err != nil || len(frame) == 0 {
				return nil, jf.NotFound("Preview unavailable")
			}
			res := wasmserver.Binary(200, frame, "image/jpeg")
			res.Headers["Cache-Control"] = "private, max-age=3600"
			return res, nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-TARGETDURATION:%d\n#EXT-X-VERSION:7\n#EXT-X-MEDIA-SEQUENCE:1\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-IMAGES-ONLY\n", (d.Interval+999)/1000)
		token := url.QueryEscape(c.Auth.Token)
		for i := 0; i < d.ThumbnailCount; i++ {
			duration := min(float64(d.Interval)/1000, float64(*it.RunTimeTicks)/1e7-float64(i)*float64(d.Interval)/1000)
			fmt.Fprintf(&b, "#EXTINF:%.3f,\n#EXT-X-TILES:RESOLUTION=%dx%d,LAYOUT=1x1,DURATION=%.3f\n%d.jpg?MediaSourceId=%s&ApiKey=%s\n", duration, d.Width, d.Height, float64(d.Interval)/1000, i, it.ID, token)
		}
		b.WriteString("#EXT-X-ENDLIST\n")
		resp := m3u8Response(b.String())
		resp.Headers["Cache-Control"] = "private, no-store"
		return resp, nil
	}
	return nil, jf.NotFound("No trickplay data")
}
