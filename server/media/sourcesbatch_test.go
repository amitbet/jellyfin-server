package media

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/cmd/devserver/devhost"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

// A page of items reads media sources, streams and lyrics in batches and
// gives the same DTOs as items built one by one.
func TestMediaBatchMatchesSingleItems(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "media")
	for _, d := range []string{"Movies", "Music"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dev, err := devhost.New(filepath.Join(dir, "data"), []string{root})
	if err != nil {
		t.Fatal(err)
	}
	oldHost := wasmserver.TestHost
	wasmserver.TestHost = dev.Call
	t.Cleanup(func() { wasmserver.TestHost = oldHost })
	wasmserver.Serve(&wasmserver.Server{Handle: jf.Handle, OnStart: jf.OnStart, OnJob: jf.OnJob})
	srv := &devhost.Server{Host: dev, WSPaths: jf.WebSocketPaths}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	resp, err := http.Post(ts.URL+"/Startup/User", "application/json", bytes.NewReader([]byte(`{"Name":"admin","Password":"pw"}`)))
	if err != nil || resp.StatusCode != 204 {
		t.Fatal(resp, err)
	}
	resp.Body.Close()
	user, err := jf.GetUserByName("admin")
	if err != nil || user == nil {
		t.Fatal(err)
	}
	user.Configuration.RememberAudioSelections = true
	var items []*library.Item
	for i := 0; i < 230; i++ {
		kind, mediaType, folder := model.KindMovie, model.MediaVideo, "Movies"
		if i%5 == 4 {
			kind, mediaType, folder = model.KindAudio, model.MediaAudio, "Music"
		}
		p := filepath.Join(root, folder, fmt.Sprintf("Batch %03d", i), "m.mkv")
		items = append(items, &library.Item{ID: library.NewItemID(p, kind), Kind: kind, Name: fmt.Sprintf("Batch %03d", i),
			ParentID: library.PhysicalFolderID(filepath.Join(root, folder)), Path: p, MediaType: mediaType})
	}
	// Two versions of one film, on different pages of the batch.
	items[3].Data.LocalAlternateVersions = []string{items[200].Path}
	if err := library.SaveItems(items); err != nil {
		t.Fatal(err)
	}
	for i, it := range items {
		if i%7 == 0 {
			continue // no streams
		}
		streams := []model.MediaStream{{Index: 0, Type: model.StreamVideo, Codec: "h264", Width: model.Ptr(640 + i)}, {Index: 1, Type: model.StreamAudio, Codec: "aac", Language: "eng"}, {Index: 2, Type: model.StreamAudio, Codec: "ac3", Language: "fre"}}
		if i%2 == 0 {
			streams = append(streams, model.MediaStream{Index: 3, Type: model.MediaStreamTypeFromNumber(5), Codec: "lrc", IsExternal: true})
		}
		if err := library.SaveMediaStreams(it.ID, streams); err != nil {
			t.Fatal(err)
		}
		if i%3 == 0 {
			if err := library.SaveAttachments(it.ID, []model.MediaAttachment{{Index: 5, FileName: "b.ttf"}, {Index: 4, FileName: fmt.Sprint(i)}}); err != nil {
				t.Fatal(err)
			}
		}
		if i%4 == 0 {
			if _, err := jf.Exec(`INSERT INTO MediaSegments (Id, ItemId, Type, StartTicks, EndTicks, SegmentProviderId) VALUES (?, ?, 1, 0, 1, 'x')`, library.NewItemID(it.Path, "segment"), it.ID); err != nil {
				t.Fatal(err)
			}
		}
		if i%6 == 0 {
			if err := library.SaveUserData(user.ID, it, &library.UserItemData{AudioStreamIndex: model.Ptr(2)}, "UpdateUserRating"); err != nil {
				t.Fatal(err)
			}
		}
	}
	host := wasmserver.TestHost
	defer func() { wasmserver.TestHost = host }()
	queries := 0
	wasmserver.TestHost = func(op string, args []byte) []byte {
		if op == "db.query" {
			queries++
		}
		return host(op, args)
	}
	for _, u := range []*jf.User{user, nil} {
		for _, fields := range [][]string{{"MediaSources"}, {"MediaStreams"}, {"MediaSources", "MediaStreams"}, {}} {
			opts := model.DtoOptions{Fields: fields, EnableUserData: true}
			queries = 0
			page, err := library.ToDtos(items, opts, u)
			if err != nil || len(page) != len(items) {
				t.Fatal(len(page), err)
			}
			batched := queries
			if len(fields) > 0 && fields[0] == "MediaSources" && page[3].MediaSources == nil {
				t.Fatal("no media sources")
			}
			for i, it := range items {
				single, err := library.ToDto(it, opts, u)
				if err != nil {
					t.Fatal(err)
				}
				a, _ := json.Marshal(page[i])
				b, _ := json.Marshal(single)
				if string(a) != string(b) {
					t.Fatalf("%v, item %d:\npage   %s\nsingle %s", fields, i, a, b)
				}
			}
			t.Logf("%v: %d queries for %d items, %d one by one", fields, batched, len(items), queries-batched)
			if batched > 60 {
				t.Errorf("%v: not batched: %d queries", fields, batched)
			}
		}
	}
}
