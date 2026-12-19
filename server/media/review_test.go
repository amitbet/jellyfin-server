package media

import (
	"strings"
	"testing"

	"github.com/amitbet/jellyfin-server/server/media/dlna"
	"github.com/amitbet/jellyfin-server/server/model"
)

// An external (sidecar) audio track cannot be muxed by the single-input
// host transcoder: the default embedded track is used instead, never -an.
func TestExternalAudioFallsBackToEmbedded(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	streams := append(h264aacStreams(), model.MediaStream{Type: model.StreamAudio, Index: 4, Codec: "aac", Language: "fra", Channels: ip32(2), IsExternal: true, Path: "/media/movie.fra.m4a"})
	l.addMovie("/media/movie.mkv", streams)
	for _, seg := range []string{"0.ts", "0.mp4"} {
		q := "?MediaSourceId=" + movieID + "&VideoCodec=h264&AudioCodec=aac&AudioStreamIndex=4&PlaySessionId=pse&TranscodingMaxAudioChannels=2"
		if seg == "0.mp4" {
			q += "&SegmentContainer=mp4"
		}
		r := mustOK(t)(hlsSegment(ctx("GET", "/x"+q, map[string]string{"itemId": movieID, "playlistId": "main", "segment": seg}), true))
		b := r.Transcode
		if b.AudioCodec == "" || b.AudioStream == nil || *b.AudioStream != 1 {
			t.Fatalf("%s: audio %q stream %v: want the default embedded track 1", seg, b.AudioCodec, b.AudioStream)
		}
		if b.VideoCodec == "copy" || b.VideoCodec == "" {
			t.Fatalf("%s: HLS video codec %q", seg, b.VideoCodec)
		}
	}
	if got := embeddedAudioStream(ptrStreams(streams)); got == nil || got.Index != 1 {
		t.Fatalf("embeddedAudioStream = %v", got)
	}
}

func ptrStreams(s []model.MediaStream) []*model.MediaStream {
	out := make([]*model.MediaStream, len(s))
	for i := range s {
		out[i] = &s[i]
	}
	return out
}

// Segment URLs need "?" when the playlist request had no query.
func TestMainPlaylistQuerySeparator(t *testing.T) {
	for _, c := range []struct{ container, query, seg, init string }{
		{"ts", "", "hls1/main/0.ts?runtimeTicks=0&actualSegmentLengthTicks=30000000", ""},
		{"mp4", "", "hls1/main/0.mp4?runtimeTicks=0&actualSegmentLengthTicks=30000000", `#EXT-X-MAP:URI="hls1/main/-1.mp4?runtimeTicks=0&actualSegmentLengthTicks=0"`},
		{"ts", "?a=b", "hls1/main/0.ts?a=b&runtimeTicks=0&actualSegmentLengthTicks=30000000", ""},
		{"mp4", "?a=b", "hls1/main/0.mp4?a=b&runtimeTicks=0&actualSegmentLengthTicks=30000000", `#EXT-X-MAP:URI="hls1/main/-1.mp4?a=b&runtimeTicks=0&actualSegmentLengthTicks=0"`},
	} {
		pl, err := CreateMainPlaylist(3000, 60000000, c.container, "hls1/main/", c.query)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(pl, "\n"+c.seg+"\n") || c.init != "" && !strings.Contains(pl, c.init+"\n") || strings.Contains(pl, "&runtimeTicks") && c.query == "" {
			t.Errorf("%s %q:\n%s", c.container, c.query, pl)
		}
	}
	if got := appendParam("", "SegmentContainer", "ts"); got != "?SegmentContainer=ts" {
		t.Errorf("appendParam = %q", got)
	}
}

// A sidecar subtitle the client can't take as External text would be
// burned in upstream; the host can't, so it is delivered External.
func TestExternalSubtitleNeverBurnedIn(t *testing.T) {
	sub := &model.MediaStream{Type: model.StreamSubtitle, Index: 3, Codec: "srt", IsExternal: true, Path: "/m/a.srt", SupportsExternalStream: true}
	ms := &model.MediaSourceInfo{}
	hls := model.StreamProtocolHLS
	// Only an Encode profile: upstream would burn in.
	p := dlna.GetSubtitleProfile(ms, sub, []model.SubtitleProfile{{Format: "ass", Method: model.SubtitleEncode}}, model.PlayTranscode, nil, "ts", &hls)
	if p.Method != model.SubtitleExternal || p.Format != "vtt" {
		t.Fatalf("%+v", p)
	}
	// An embedded image subtitle is still burned in.
	pgs := &model.MediaStream{Type: model.StreamSubtitle, Index: 4, Codec: "PGSSUB"}
	p = dlna.GetSubtitleProfile(ms, pgs, nil, model.PlayTranscode, nil, "ts", &hls)
	if p.Method != model.SubtitleEncode {
		t.Fatalf("%+v", p)
	}
}
