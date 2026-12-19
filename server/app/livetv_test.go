package app_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func TestLiveTVGuideAndAccess(t *testing.T) {
	e := start(t)
	e.setup()
	blocked, _ := e.newUser("blocked", func(p *jf.UserPolicy) { p.EnableLiveTvAccess = false })
	client, _ := e.newUser("viewer", nil)
	write := func(name, content string) string {
		file := filepath.Join(e.media, name)
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	const stream = "https://example.invalid/news.m3u8"
	playlist := write("channels.m3u", `#EXTM3U
#EXTINF:-1 tvg-id="east" tvg-chno="12",News
`+stream+`
#EXTINF:-1,Invalid
file:///secret
`)
	now := time.Now().UTC()
	format := func(d time.Duration) string { return now.Add(d).Format("20060102150405 -0700") }
	guide := write("tv.xml", fmt.Sprintf(`<tv><programme start="%s" stop="%s" channel="east"><title>Evening news</title><desc>Tonight</desc><category>News</category><rating><value>US:R</value></rating></programme></tv>`, format(-time.Hour), format(time.Hour)))
	var host struct{ Id string }
	tuner := map[string]string{"Type": "m3u", "Url": playlist}
	client.json("POST", "/LiveTv/TunerHosts", tuner, 403, nil)
	e.admin.json("POST", "/LiveTv/TunerHosts", tuner, 200, &host)
	if host.Id == "" {
		t.Fatal("missing tuner id")
	}
	e.admin.json("POST", "/LiveTv/ListingProviders", map[string]string{"Type": "xmltv", "Path": guide}, 200, nil)
	var page model.QueryResult[model.BaseItemDto]
	client.json("GET", "/LiveTv/Channels", nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].Number != "12" || page.Items[0].CurrentProgram == nil || page.Items[0].CurrentProgram.Name != "Evening news" {
		t.Fatalf("channels: %+v", page)
	}
	id := page.Items[0].Id
	client.json("GET", "/LiveTv/Channels/"+id, nil, 200, nil)
	client.json("GET", "/LiveTv/Programs/"+page.Items[0].CurrentProgram.Id, nil, 200, nil)
	client.json("POST", "/LiveTv/Programs", map[string]any{"ChannelIds": []string{id}, "IsAiring": true}, 200, &page)
	if len(page.Items) != 1 || page.Items[0].Name != "Evening news" {
		t.Fatalf("guide: %+v", page)
	}
	client.json("GET", "/UserViews", nil, 200, &page)
	found := false
	for _, v := range page.Items {
		if v.CollectionType != nil && *v.CollectionType == "livetv" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing TV view")
	}
	var info model.PlaybackInfoResponse
	client.json("POST", "/Items/"+id+"/PlaybackInfo", map[string]any{"DeviceProfile": map[string]any{}}, 200, &info)
	if len(info.MediaSources) != 1 || info.MediaSources[0].Path != stream || !info.MediaSources[0].IsInfiniteStream || info.MediaSources[0].SupportsTranscoding {
		t.Fatalf("sources: %+v", info)
	}
	child, _ := e.newUser("young", func(p *jf.UserPolicy) { p.MaxParentalRating = model.Ptr(12) })
	child.json("GET", "/Items/"+id+"/PlaybackInfo", nil, 404, nil)
	child.json("GET", "/LiveTv/Channels", nil, 200, &page)
	if page.TotalRecordCount != 0 {
		t.Fatal("current programme rating bypassed")
	}
	blocked.json("GET", "/LiveTv/Channels", nil, 403, nil)
	blocked.json("GET", "/Items/"+id+"/PlaybackInfo", nil, 404, nil)
	blocked.json("GET", "/System/Configuration/livetv", nil, 403, nil)
	code, _, headers := client.raw("GET", "/Videos/"+id+"/stream?static=true", nil, "")
	if code != 302 || headers.Get("Location") != stream {
		t.Fatalf("redirect: %d %v", code, headers)
	}
	e.admin.json("POST", "/LiveTv/ListingProviders", map[string]string{"Type": "xmltv", "Path": write("bad.xml", "<tv>")}, 400, nil)
	client.json("GET", "/LiveTv/Programs", nil, 200, &page)
	if len(page.Items) != 1 {
		t.Fatal("bad import erased guide")
	}
	e.admin.json("DELETE", "/LiveTv/TunerHosts?id="+host.Id, nil, 204, nil)
	client.json("GET", "/Items/"+id+"/PlaybackInfo", nil, 404, nil)
}
