package media

import (
	"testing"

	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

// Finding 3: a play session's transcode job only supplies the media
// source of the item it was started for.
func TestJobBoundToItem(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", h264aacStreams())
	other := &library.Item{ID: "22d229b72d484b959f9b49f6ab75e613", Kind: "Movie", MediaType: "Video", Name: "Other", Path: "/media/other.mkv"}
	l.items[other.ID] = other
	l.streams[other.ID] = h264aacStreams()
	registerJob(&transcodeJob{id: "j1", playSessionID: "ps1", itemID: movieID,
		source: &model.MediaSourceInfo{Id: movieID, Path: "/media/movie.mkv", Protocol: model.ProtocolFile}})
	c := ctx("GET", "/Videos/"+other.ID+"/stream?static=true&playSessionId=ps1", map[string]string{"itemId": other.ID, "file": "stream"})
	r, err := parseStreamRequest(c, true, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := buildStreamState(c, r, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.MediaPath != "/media/other.mkv" {
		t.Fatalf("stream of %s used another item's job source: %s", other.ID, st.MediaPath)
	}
	// The job's own item still uses it.
	c = ctx("GET", "/Videos/"+movieID+"/stream?static=true&playSessionId=ps1", map[string]string{"itemId": movieID, "file": "stream"})
	r, _ = parseStreamRequest(c, true, "")
	if st, err = buildStreamState(c, r, false); err != nil || st.MediaPath != "/media/movie.mkv" {
		t.Fatalf("%v %v", st, err)
	}
}

// Finding 17: open live streams are bounded and bound to their item.
func TestLiveStreamsBounded(t *testing.T) {
	old := liveStreams
	liveStreams = map[string]*liveStream{}
	t.Cleanup(func() { liveStreams = old })
	for i := 0; i < maxLiveStreams+20; i++ {
		addLiveStream(newPlaySessionID(), movieID, &model.MediaSourceInfo{Id: movieID})
	}
	if len(liveStreams) != maxLiveStreams {
		t.Fatalf("%d live streams", len(liveStreams))
	}
	addLiveStream("ls", movieID, &model.MediaSourceInfo{Id: movieID})
	if liveStreamSource("ls", movieID) == nil || liveStreamSource("ls", "22d229b72d484b959f9b49f6ab75e613") != nil {
		t.Fatal("live stream not bound to its item")
	}
}

// Finding 5: size and quality buckets.
func TestImageBuckets(t *testing.T) {
	for in, want := range map[int]int{4: 4, 32: 32, 33: 34, 39: 40, 40: 40, 400: 400, 401: 416, 1000: 1024} {
		if got := bucketDim(in); got != want {
			t.Errorf("bucketDim(%d) = %d, want %d", in, got, want)
		}
	}
	for in, want := range map[int]int{-5: 4, 0: 4, 95: 96, 96: 96, 100: 100, 1000: 100} {
		if got := clampQuality(in); got != want {
			t.Errorf("clampQuality(%d) = %d, want %d", in, got, want)
		}
	}
}
