package media

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/model"
)

func TestMultiTrackHEVC(t *testing.T) {
	host := newFakeHost(t)
	lib := newFakeLibrary(t)
	tracks := h264aacStreams()
	video, audio, other := tracks[0], tracks[2], tracks[1]
	video.Index, video.Codec, video.Profile, video.BitDepth, video.Level, video.PixelFormat = 1, "hevc", "Main 10", ip32(10), f64(120), "yuv420p10le"
	other.Index, other.IsDefault = 0, false
	audio.Channels, audio.ChannelLayout, audio.IsDefault = ip32(6), "5.1", true
	streams := []model.MediaStream{other, video, audio}
	for i := 3; i < 39; i++ {
		streams = append(streams, model.MediaStream{Type: model.StreamSubtitle, Index: i, Codec: "subrip", Language: "eng"})
	}
	lib.addMovie("/media/multi.mkv", streams)
	var plan wasmserver.TranscodeBody
	wasmserver.TestHost = func(op string, args []byte) []byte {
		if op != "media.remuxPlan" {
			return host.handle(op, args)
		}
		if err := json.Unmarshal(args, &plan); err != nil {
			t.Fatal(err)
		}
		return ok([]float64{2, 3, 4})
	}
	q := "?MediaSourceId=" + movieID + "&VideoCodec=h264,hevc&AudioCodec=aac&AudioStreamIndex=2&SegmentContainer=mp4&PlaySessionId=Multi"
	playlist := func(query string) string {
		r := mustOK(t)(variantPlaylist(ctx("GET", "/Videos/"+movieID+"/main.m3u8"+query, map[string]string{"itemId": movieID}), true))
		return *r.Body
	}
	native := q + "&TranscodingMaxAudioChannels=6&SubtitleStreamIndex=5&SubtitleMethod=External"
	if !strings.Contains(playlist(native), "hls1/native/") || plan.Output != "hls-remux" || *plan.VideoStream != 1 || *plan.AudioStream != 2 {
		t.Fatalf("wrong plan %+v", plan)
	}
	r := mustOK(t)(hlsSegment(ctx("GET", "/x"+native, map[string]string{"itemId": movieID, "playlistId": "native", "segment": "2.mp4"}), true))
	b := r.Transcode
	if b == nil || b.Output != "hls-remux" || *b.VideoStream != 1 || *b.AudioStream != 2 || b.BurnSubtitle != nil || b.SegmentIndex != 2 {
		t.Fatalf("wrong segment %+v", b)
	}
	// The index finished after the original encoded playlist was issued.
	prior := mustOK(t)(hlsSegment(ctx("GET", "/x"+native, map[string]string{"itemId": movieID, "playlistId": "main", "segment": "1.mp4"}), true))
	if prior.Transcode == nil || prior.Transcode.Output != "hls" || prior.Transcode.VideoCodec == "copy" {
		t.Fatal("changed clocks mid-playlist")
	}
	if !strings.Contains(playlist(q+"&TranscodingMaxAudioChannels=2"), "hls1/audio/") || plan.Output != "hls-audio" || *plan.AudioStream != 2 {
		t.Fatal("missing downmix")
	}
	if !strings.Contains(playlist(strings.Replace(q, "Index=2", "Index=0", 1)), "hls1/audio/") || *plan.AudioStream != 0 {
		t.Fatal("wrong alternate track")
	}
	for _, query := range []string{q + "&MaxVideoBitDepth=8", q + "&SubtitleStreamIndex=3&SubtitleMethod=Encode", strings.Replace(q, ",hevc", "", 1), q + "&VideoStreamIndex=8", q + "&AllowVideoStreamCopy=false"} {
		if !strings.Contains(playlist(query), "hls1/main/") {
			t.Errorf("expected encoder for %s", query)
		}
	}
}

func TestPlaybackInfoSingleSourceExplicitZero(t *testing.T) {
	newFakeHost(t)
	library := newFakeLibrary(t)
	tracks := h264aacStreams()
	tracks[0].Index, tracks[1].Index = 1, 0
	tracks[1].IsDefault, tracks[2].IsDefault = false, true
	library.addMovie("/media/streams.mkv", []model.MediaStream{tracks[1], tracks[0], tracks[2]})
	for _, suffix := range []string{"", "&MediaSourceId=" + movieID} {
		c := withBody(ctx("POST", "/Items/"+movieID+"/PlaybackInfo?AudioStreamIndex=0&EnableDirectPlay=false"+suffix, map[string]string{"itemId": movieID}), chromeProfile(t))
		var info model.PlaybackInfoResponse
		decode(t, mustOK(t)(postPlaybackInfo(c)), &info)
		if len(info.MediaSources) != 1 || !strings.Contains(info.MediaSources[0].TranscodingUrl, "AudioStreamIndex=0") {
			t.Fatalf("explicit track 0 lost: %+v", info.MediaSources)
		}
	}
}
