package media

import (
	"encoding/json"
	"github.com/amitbet/dynapp-agent/wasmserver"
	"strings"
	"testing"
)

func TestAudioOnlyPlaylist(t *testing.T) {
	host := newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/test.mkv", h264aacStreams())
	wasmserver.TestHost = func(op string, args []byte) []byte {
		if op != "media.remuxPlan" {
			return host.handle(op, args)
		}
		var spec wasmserver.TranscodeBody
		if json.Unmarshal(args, &spec) != nil || spec.Output != "hls-audio" || spec.AudioCodec != "aac" || spec.VideoCodec != "copy" || *spec.AudioStream != 1 {
			t.Fatal(string(args))
		}
		return ok([]float64{8.33, 8.34, 8.33, 5})
	}
	q := "?MediaSourceId=" + movieID + "&VideoCodec=h264&AudioCodec=aac&AudioStreamIndex=1&SegmentContainer=mp4&TranscodingMaxAudioChannels=2&PlaySessionId=audioTest"
	playlist := func(query string) string {
		r := mustOK(t)(variantPlaylist(ctx("GET", "/Videos/"+movieID+"/main.m3u8"+query, map[string]string{"itemId": movieID}), true))
		return *r.Body
	}
	if pl := playlist(q); !strings.Contains(pl, "hls1/audio/3.mp4") || !strings.Contains(pl, "#EXT-X-TARGETDURATION:9") {
		t.Fatal(pl[:min(len(pl), 400)])
	}
	r := mustOK(t)(hlsSegment(ctx("GET", "/x"+q, map[string]string{"itemId": movieID, "playlistId": "audio", "segment": "2.mp4"}), true))
	b := r.Transcode
	if b == nil || b.VideoCodec != "copy" || b.AudioCodec != "aac" || b.AudioChannels != 2 || b.Output != "hls-audio" || b.VideoBitrate != 0 || b.SegmentIndex != 2 {
		t.Fatalf("%+v", b)
	}
	for _, extra := range []string{"&MaxWidth=640", "&AllowVideoStreamCopy=false", "&VideoBitrate=100000"} {
		if strings.Contains(playlist(q+extra), "hls1/audio/") {
			t.Fatal(extra)
		}
	}
	wasmserver.TestHost = host.handle
	if strings.Contains(playlist(q), "hls1/audio/") {
		t.Fatal("missing fallback")
	}
}
