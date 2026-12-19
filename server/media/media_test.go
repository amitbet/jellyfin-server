package media

import (
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"os"
	"strings"
	"testing"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/cmd/devserver/devhost"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/media/imaging"
	"github.com/amitbet/jellyfin-server/server/model"
)

// ---- media sources / DTO JSON ----

func TestSourcesForAndStreamJSON(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	it := l.addMovie("/media/Movies/My Movie (2020)/My Movie.mp4", h264aacStreams())
	sources := SourcesFor(it, nil)
	if len(sources) != 1 {
		t.Fatalf("sources = %d", len(sources))
	}
	s := sources[0]
	if s.Id != movieID || s.Container != "mp4" || s.Protocol != model.ProtocolFile || s.Name != "My Movie" {
		t.Fatalf("source %+v", s)
	}
	if s.Bitrate == nil || *s.Bitrate != 2032876+384000+164741 {
		t.Fatalf("inferred bitrate %v", s.Bitrate)
	}
	if s.VideoType == nil || *s.VideoType != model.VideoTypeVideoFile {
		t.Fatal("VideoType")
	}
	data, _ := json.Marshal(s)
	var raw map[string]any
	_ = json.Unmarshal(data, &raw)
	for _, k := range []string{"SupportsDirectPlay", "SupportsTranscoding", "MediaStreams", "MediaAttachments", "Formats", "RequiredHttpHeaders", "TranscodingSubProtocol", "HasSegments", "ETag"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("missing %s in %s", k, data)
		}
	}
	streams := raw["MediaStreams"].([]any)
	v := streams[0].(map[string]any)
	if v["DisplayTitle"] != "720p H264 SDR" || v["VideoRange"] != "SDR" || v["VideoRangeType"] != "SDR" || v["Type"] != "Video" {
		t.Fatalf("video stream JSON %v", v)
	}
	a := streams[1].(map[string]any)
	if a["DisplayTitle"] != "English - Dolby Digital - 5.1 - Default" {
		t.Fatalf("audio DisplayTitle %v", a["DisplayTitle"])
	}
	sub := streams[3].(map[string]any)
	if sub["DisplayTitle"] != "English - SRT - External" || sub["IsTextSubtitleStream"] != true || sub["SupportsExternalStream"] != true {
		t.Fatalf("subtitle JSON %v", sub)
	}
	// Jellyfin's ETag: MD5(DateModified.Ticks string) as a Guid.
	if s.ETag != "" && len(s.ETag) != 32 {
		t.Fatalf("ETag %q", s.ETag)
	}
}

func TestDisplayTitles(t *testing.T) {
	cases := []struct {
		s    model.MediaStream
		want string
	}{
		{model.MediaStream{Type: model.StreamAudio, Codec: "aac", Profile: "LC", Channels: ip32(2), Language: "ger"}, "Ger - AAC - 2 ch"},
		{model.MediaStream{Type: model.StreamAudio, Codec: "dts", Profile: "DTS-HD MA", ChannelLayout: "5.1(side)", Language: "fra", Title: "French DTS-HD MA"}, "French DTS-HD MA - 5.1(side)"},
		{model.MediaStream{Type: model.StreamSubtitle, Codec: "subrip", IsForced: true}, "Und - Forced - SUBRIP"},
		{model.MediaStream{Type: model.StreamVideo, Codec: "hevc", Width: ip32(3840), Height: ip32(2160), ColorTransfer: "smpte2084"}, "4K HEVC HDR"},
		{model.MediaStream{Type: model.StreamVideo, Codec: "hevc", Width: ip32(3840), Height: ip32(2160), DvProfile: ip32(8), RpuPresentFlag: ip32(1), BlPresentFlag: ip32(1), DvBlSignalCompatibilityId: ip32(1)}, "4K HEVC Dolby Vision Profile 8.1 (HDR10)"},
	}
	for _, c := range cases {
		if got := c.s.DisplayTitle(); got != c.want {
			t.Errorf("DisplayTitle = %q, want %q", got, c.want)
		}
	}
	// B codes are normalized to T codes when streams are loaded.
	if model.NormalizeLanguage("ger") != "deu" || model.NormalizeLanguage("eng") != "eng" {
		t.Fatal("NormalizeLanguage")
	}
	s := model.MediaStream{Type: model.StreamAudio, Codec: "aac", Language: "deu"}
	if s.DisplayTitle() != "German - AAC" {
		t.Fatalf("got %q", s.DisplayTitle())
	}
}

// ---- PlaybackInfo ----

func chromeProfile(t *testing.T) string {
	data, err := os.ReadFile("dlna/testdata/DeviceProfile-Chrome.json")
	if err != nil {
		t.Fatal(err)
	}
	return `{"DeviceProfile":` + string(data) + `}`
}

func TestPostedPlaybackInfoTranscode(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	streams := h264aacStreams()
	streams = streams[:2] // h264 + ac3 only: Chrome cannot play ac3
	l.addMovie("/media/movie.mp4", streams)
	c := withBody(ctx("POST", "/Items/"+movieID+"/PlaybackInfo?MaxStreamingBitrate=140000000", map[string]string{"itemId": movieID}), chromeProfile(t))
	r := mustOK(t)(postPlaybackInfo(c))
	var info model.PlaybackInfoResponse
	decode(t, r, &info)
	if len(info.PlaySessionId) != 32 || len(info.MediaSources) != 1 {
		t.Fatalf("info %+v", info)
	}
	ms := info.MediaSources[0]
	if ms.SupportsDirectPlay || ms.SupportsDirectStream || !ms.SupportsTranscoding {
		t.Fatalf("flags dp=%v ds=%v tc=%v", ms.SupportsDirectPlay, ms.SupportsDirectStream, ms.SupportsTranscoding)
	}
	if ms.TranscodingSubProtocol != model.StreamProtocolHLS || ms.TranscodingContainer != "mp4" {
		t.Fatalf("transcoding %s %s", ms.TranscodingSubProtocol, ms.TranscodingContainer)
	}
	u := ms.TranscodingUrl
	for _, want := range []string{"/videos/11d229b7-2d48-4b95-9f9b-49f6ab75e613/master.m3u8?", "MediaSourceId=" + movieID, "VideoCodec=av1,hevc,h264,vp9", "AudioStreamIndex=1",
		"PlaySessionId=" + info.PlaySessionId, "ApiKey=TOKEN", "SegmentContainer=mp4", "TranscodeReasons=AudioCodecNotSupported", "h264-level=41", "h264-profile=high"} {
		if !strings.Contains(u, want) {
			t.Errorf("TranscodingUrl lacks %q: %s", want, u)
		}
	}
}

func TestPostedPlaybackInfoDirectPlay(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	streams := h264aacStreams()
	l.addMovie("/media/movie.mp4", []model.MediaStream{streams[0], streams[2], streams[3]})
	c := withBody(ctx("POST", "/Items/"+movieID+"/PlaybackInfo", map[string]string{"itemId": movieID}), chromeProfile(t))
	r := mustOK(t)(postPlaybackInfo(c))
	var info model.PlaybackInfoResponse
	decode(t, r, &info)
	ms := info.MediaSources[0]
	if !ms.SupportsDirectPlay || ms.TranscodingUrl != "" {
		t.Fatalf("expected direct play, got dp=%v url=%q", ms.SupportsDirectPlay, ms.TranscodingUrl)
	}
	// The external srt is delivered as an external vtt URL (Chrome profile).
	var sub *model.MediaStream
	for _, s := range ms.MediaStreams {
		if s.Type == model.StreamSubtitle {
			sub = s
		}
	}
	if sub == nil || sub.DeliveryMethod == nil || *sub.DeliveryMethod != model.SubtitleExternal ||
		sub.DeliveryUrl != "/Videos/11d229b7-2d48-4b95-9f9b-49f6ab75e613/"+movieID+"/Subtitles/3/0/Stream.vtt?ApiKey=TOKEN" {
		t.Fatalf("subtitle delivery %+v", sub)
	}
}

func TestGetPlaybackInfoAndMissing(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", h264aacStreams())
	r := mustOK(t)(getPlaybackInfo(ctx("GET", "/Items/x/PlaybackInfo", map[string]string{"itemId": movieID})))
	var info model.PlaybackInfoResponse
	decode(t, r, &info)
	if len(info.MediaSources) != 1 || info.MediaSources[0].Container != "mkv" || info.PlaySessionId == "" {
		t.Fatalf("%+v", info)
	}
	if _, err := getPlaybackInfo(ctx("GET", "/", map[string]string{"itemId": "00000000000000000000000000000099"})); err == nil {
		t.Fatal("expected 404")
	}
}

func TestBitrateTest(t *testing.T) {
	newFakeHost(t)
	r := mustOK(t)(bitrateTest(ctx("GET", "/Playback/BitrateTest?size=1000", nil)))
	if r.BodyBase64 == nil || r.Headers["Content-Type"] != "application/octet-stream" {
		t.Fatalf("%+v", r)
	}
	if _, err := bitrateTest(ctx("GET", "/Playback/BitrateTest?size=0", nil)); err == nil {
		t.Fatal("size 0 must fail")
	}
	r = mustOK(t)(bitrateTest(ctx("GET", "/Playback/BitrateTest?size=12000000", nil)))
	if r.Blob == nil {
		t.Fatalf("large sizes stream from a blob: %+v", r)
	}
}

// ---- streams ----

func TestStaticStreamIsFile(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", h264aacStreams())
	for _, file := range []string{"stream", "stream.mkv"} {
		r := mustOK(t)(videoStreamRoute(ctx("GET", "/Videos/"+movieID+"/"+file+"?static=true&mediaSourceId="+movieID, map[string]string{"itemId": movieID, "file": file})))
		if r.File == nil || r.File.Path != "/media/movie.mkv" || r.File.ContentType != "video/x-matroska" || r.Transcode != nil {
			t.Fatalf("%s: %+v", file, r)
		}
	}
	if _, err := videoStreamRoute(ctx("GET", "/", map[string]string{"itemId": movieID, "file": "other"})); err == nil {
		t.Fatal("unknown file must 404")
	}
}

func TestProgressiveTranscode(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", h264aacStreams())
	q := "?mediaSourceId=" + movieID + "&VideoCodec=h264&AudioCodec=aac&AudioStreamIndex=1&VideoBitrate=3000000&AudioBitrate=192000&MaxWidth=1280&PlaySessionId=ps1&TranscodingMaxAudioChannels=2&StartTimeTicks=600000000&SubtitleStreamIndex=3&SubtitleMethod=Encode"
	r := mustOK(t)(videoStreamRoute(ctx("GET", "/Videos/"+movieID+"/stream.mp4"+q, map[string]string{"itemId": movieID, "file": "stream.mp4"})))
	b := r.Transcode
	if b == nil || r.File != nil {
		t.Fatalf("%+v", r)
	}
	if b.Output != "progressive" || b.Path != "/media/movie.mkv" || b.Container != "mp4" || !strings.HasPrefix(b.JobID, "ps1_") {
		t.Fatalf("body %+v", b)
	}
	// The source video bitrate (2.03 Mbps) is under the request: no bitrate
	// increase beyond ScaleBitrate's floor; the video is re-encoded
	// because subtitles are burned in.
	if b.VideoCodec != "h264" || b.AudioCodec != "aac" || b.AudioChannels != 2 || b.StartSeconds != 60 {
		t.Fatalf("codecs %+v", b)
	}
	if b.VideoStream == nil || *b.VideoStream != 0 || b.AudioStream == nil || *b.AudioStream != 1 {
		t.Fatalf("stream indexes %+v", b)
	}
	if b.BurnSubtitle != nil {
		t.Fatalf("external subtitles cannot be burned by the host: %+v", b.BurnSubtitle)
	}
	if b.VideoBitrate <= 0 || b.VideoBitrate > 3000000 || b.AudioBitrate != 192000 {
		t.Fatalf("bitrates v=%d a=%d", b.VideoBitrate, b.AudioBitrate)
	}
	if r.Headers["Content-Type"] != "video/mp4" {
		t.Fatalf("content type %v", r.Headers)
	}
	if jobs[b.JobID] == nil || jobs[b.JobID].playSessionID != "ps1" {
		t.Fatal("job not registered")
	}
}

func TestStreamCopyWhenCompatible(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", h264aacStreams())
	q := "?mediaSourceId=" + movieID + "&VideoCodec=h264&AudioCodec=aac&AudioStreamIndex=2&PlaySessionId=ps2"
	r := mustOK(t)(videoStreamRoute(ctx("GET", "/Videos/"+movieID+"/stream.ts"+q, map[string]string{"itemId": movieID, "file": "stream.ts"})))
	b := r.Transcode
	if b.VideoCodec != "copy" || b.AudioCodec != "copy" || b.Container != "ts" || b.VideoBitrate != 0 {
		t.Fatalf("expected remux: %+v", b)
	}
}

func TestAudioStaticAndUniversal(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	rt := int64(2400000000)
	l.items[movieID] = &library.Item{ID: movieID, Kind: "Audio", MediaType: "Audio", Name: "Song", Path: "/music/song.flac", RunTimeTicks: &rt}
	l.streams[movieID] = []model.MediaStream{{Type: model.StreamAudio, Index: 0, Codec: "flac", Channels: ip32(2), SampleRate: ip32(44100), BitRate: ip32(900000)}}
	r := mustOK(t)(universalAudio(ctx("GET", "/Audio/"+movieID+"/universal?container=opus,mp3|mp3,flac&transcodingContainer=ts&transcodingProtocol=hls&audioCodec=aac&maxStreamingBitrate=140000000", map[string]string{"itemId": movieID})))
	if r.File == nil || r.File.Path != "/music/song.flac" || r.File.ContentType != "audio/flac" {
		t.Fatalf("universal direct: %+v", r)
	}
	// A client without flac support gets an HLS master playlist.
	r = mustOK(t)(universalAudio(ctx("GET", "/Audio/"+movieID+"/universal?container=mp3&transcodingContainer=ts&transcodingProtocol=hls&audioCodec=aac&maxStreamingBitrate=140000000", map[string]string{"itemId": movieID})))
	if r.Body == nil || !strings.HasPrefix(*r.Body, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=") || !strings.Contains(*r.Body, `CODECS="mp4a.40.2"`) {
		t.Fatalf("universal hls: %+v", r.Body)
	}
	// Static audio stream.
	r = mustOK(t)(audioStreamRoute(ctx("GET", "/Audio/"+movieID+"/stream?static=true", map[string]string{"itemId": movieID, "file": "stream"})))
	if r.File == nil || r.File.Path != "/music/song.flac" {
		t.Fatalf("%+v", r)
	}
	// Transcoded audio stream.
	r = mustOK(t)(audioStreamRoute(ctx("GET", "/Audio/"+movieID+"/stream.mp3?audioBitRate=128000", map[string]string{"itemId": movieID, "file": "stream.mp3"})))
	if r.Transcode == nil || r.Transcode.Container != "mp3" || r.Transcode.AudioCodec != "mp3" || r.Transcode.VideoCodec != "" || r.Transcode.AudioBitrate != 128000 || r.Transcode.AudioChannels != 2 {
		t.Fatalf("%+v", r.Transcode)
	}
}

// ---- HLS ----

func TestMasterPlaylistGolden(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", h264aacStreams())
	q := "?MediaSourceId=" + movieID + "&VideoCodec=h264&AudioCodec=aac&AudioStreamIndex=1&VideoBitrate=4000000&AudioBitrate=192000&PlaySessionId=ps&SegmentContainer=mp4&TranscodingMaxAudioChannels=2&api_key=K"
	c := ctx("GET", "/Videos/"+movieID+"/master.m3u8"+q, map[string]string{"itemId": movieID})
	r := mustOK(t)(masterPlaylist(c, true))
	want := "#EXTM3U\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=4192000,AVERAGE-BANDWIDTH=4192000,VIDEO-RANGE=SDR,CODECS=\"avc1.424029,mp4a.40.2\",RESOLUTION=1280x720,FRAME-RATE=23.976\n" +
		"main.m3u8?api_key=K&AudioBitrate=192000&AudioCodec=aac&AudioStreamIndex=1&MediaSourceId=" + movieID + "&PlaySessionId=ps&SegmentContainer=mp4&TranscodingMaxAudioChannels=2&VideoBitrate=4000000&VideoCodec=h264\n"
	if *r.Body != want {
		t.Fatalf("master playlist:\n%s\nwant:\n%s", *r.Body, want)
	}
	if r.Headers["Content-Type"] != "application/x-mpegURL" {
		t.Fatal(r.Headers)
	}
}

func TestMainPlaylistGolden(t *testing.T) {
	pl, err := CreateMainPlaylist(6000, 150000000, "mp4", "hls1/main/", "?a=b")
	if err != nil {
		t.Fatal(err)
	}
	want := "#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:6\n#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXT-X-MAP:URI=\"hls1/main/-1.mp4?a=b&runtimeTicks=0&actualSegmentLengthTicks=0\"\n" +
		"#EXTINF:6.000000, nodesc\nhls1/main/0.mp4?a=b&runtimeTicks=0&actualSegmentLengthTicks=60000000\n" +
		"#EXTINF:6.000000, nodesc\nhls1/main/1.mp4?a=b&runtimeTicks=60000000&actualSegmentLengthTicks=60000000\n" +
		"#EXTINF:3.000000, nodesc\nhls1/main/2.mp4?a=b&runtimeTicks=120000000&actualSegmentLengthTicks=30000000\n" +
		"#EXT-X-ENDLIST\n"
	if pl != want {
		t.Fatalf("got:\n%s\nwant:\n%s", pl, want)
	}
	pl, _ = CreateMainPlaylist(3000, 30000000, "", "hls1/main/", "?x=1")
	if !strings.Contains(pl, "#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:3\n") || strings.Contains(pl, "EXT-X-MAP") || !strings.Contains(pl, "hls1/main/0.ts?x=1&") {
		t.Fatalf("ts playlist:\n%s", pl)
	}
	// A tail shorter than half a second (container audio past the last
	// video frame) is folded into the last segment: ffmpeg never writes it.
	pl, _ = CreateMainPlaylist(3000, 300230000, "mp4", "hls1/main/", "")
	if strings.Contains(pl, "hls1/main/10.mp4") || !strings.Contains(pl, "#EXTINF:3.023000, nodesc\nhls1/main/9.mp4?runtimeTicks=270000000&actualSegmentLengthTicks=30230000\n") {
		t.Fatalf("short tail:\n%s", pl)
	}
	pl, _ = CreateMainPlaylist(3000, 306000000, "mp4", "hls1/main/", "")
	if !strings.Contains(pl, "#EXTINF:0.600000, nodesc\nhls1/main/10.mp4") {
		t.Fatalf("a 0.6 s tail keeps its own segment:\n%s", pl)
	}
	// Upstream DynamicHlsPlaylistGeneratorTests.ComputeEqualLengthSegments cases.
	cases := []struct {
		ms   int
		rt   int64
		want []float64
	}{
		{6000, 1, []float64{0.0000001}},
		{3000, 30000000, []float64{3}},
		{6000, 30000000, []float64{3}},
		{3000, 50000000, []float64{3, 2}},
	}
	for _, c := range cases {
		got, err := ComputeEqualLengthSegments(c.ms, c.rt)
		if err != nil || len(got) != len(c.want) {
			t.Fatalf("%v %v", got, err)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("%d/%d: %v want %v", c.ms, c.rt, got, c.want)
			}
		}
	}
	if _, err := ComputeEqualLengthSegments(0, 1000000); err == nil {
		t.Fatal("0 length must fail")
	}
	if _, err := ComputeEqualLengthSegments(1000, 0); err == nil {
		t.Fatal("0 runtime must fail")
	}
}

func TestVariantPlaylistFractionalFramerate(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", h264aacStreams())
	q := "?MediaSourceId=" + movieID + "&VideoCodec=h264&AudioCodec=aac&VideoBitrate=1000000&PlaySessionId=ps&MaxFramerate=23.976"
	r := mustOK(t)(variantPlaylist(ctx("GET", "/Videos/"+movieID+"/main.m3u8"+q, map[string]string{"itemId": movieID}), true))
	// Transcoding 23.976 fps: 3 s segments stretch to ceil(3000*24/23.976) = 3004 ms.
	if !strings.Contains(*r.Body, "#EXTINF:3.004000, nodesc\nhls1/main/0.ts?") {
		t.Fatalf("%s", (*r.Body)[:300])
	}
}

func TestHlsSegment(t *testing.T) {
	h := newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", h264aacStreams())
	q := "?MediaSourceId=" + movieID + "&VideoCodec=h264&AudioCodec=aac&AudioStreamIndex=1&VideoBitrate=1000000&PlaySessionId=ps9&SegmentContainer=mp4&DeviceId=dev9&MaxFramerate=23.976&runtimeTicks=60040000&actualSegmentLengthTicks=30040000"
	r := mustOK(t)(hlsSegment(ctx("GET", "/Videos/"+movieID+"/hls1/main/2.mp4"+q, map[string]string{"itemId": movieID, "playlistId": "main", "segment": "2.mp4"}), true))
	b := r.Transcode
	if b == nil || b.Output != "hls" || b.SegmentIndex != 2 || b.SegmentFormat != "mp4" || b.Container != "mp4" || b.SegmentSeconds != 3.004 || !strings.HasPrefix(b.JobID, "ps9_") {
		t.Fatalf("%+v", b)
	}
	if b.StartSeconds != 0 || b.VideoCodec != "h264" || b.AudioCodec != "aac" || b.MaxWidth == 0 {
		t.Fatalf("%+v", b)
	}
	r = mustOK(t)(hlsSegment(ctx("GET", "/Videos/"+movieID+"/hls1/main/-1.mp4"+q, map[string]string{"itemId": movieID, "playlistId": "main", "segment": "-1.mp4"}), true))
	if r.Transcode.SegmentIndex != -1 || r.Transcode.JobID != b.JobID {
		t.Fatalf("init segment %+v", r.Transcode)
	}
	// DELETE /Videos/ActiveEncodings stops the session's jobs.
	mustOK(t)(stopEncodingProcess(ctx("DELETE", "/Videos/ActiveEncodings?deviceId=dev9&playSessionId=ps9", nil)))
	if len(h.stopped) == 0 || h.stopped[0] != b.JobID {
		t.Fatalf("stopped %v", h.stopped)
	}
	// Playback stop kills remaining jobs of the session.
	registerJob(&transcodeJob{id: "ps7_x", playSessionID: "ps7"})
	OnPlaybackStopped("ps7")
	if h.stopped[len(h.stopped)-1] != "ps7_x" || jobs["ps7_x"] != nil {
		t.Fatalf("OnPlaybackStopped %v", h.stopped)
	}
}

func TestCodecStrings(t *testing.T) {
	if H264String("high", 41) != "avc1.640029" || H264String("", 51) != "avc1.424033" || H264String("main", 40) != "avc1.4D4028" {
		t.Fatal("h264")
	}
	if H265String("main10", 150) != "hvc1.2.4.L150.B0" || H265String("main", 120) != "hvc1.1.4.L120.B0" {
		t.Fatal("h265")
	}
	if AV1String("main", 8, false, 10) != "av01.0.08M.10" || AV1String("", 0, false, 7) != "av01.0.19M.08" {
		t.Fatal("av1")
	}
	if got := VP9String(1920, 1080, "yuv420p10le", 23.976, 10); got != "vp09.02.40.10" {
		t.Fatalf("vp9 %s", got)
	}
}

// ---- subtitles ----

const sampleSrt = "1\n00:00:01,000 --> 00:00:02,500\nHello\nworld\n\n2\n00:01:00,000 --> 00:01:02,000\n<i>Second</i>\n"

func TestSubtitleConversions(t *testing.T) {
	ev := ParseSrt(sampleSrt)
	if len(ev) != 2 || ev[0].StartPositionTicks != 10000000 || ev[0].EndPositionTicks != 25000000 || ev[0].Text != "Hello\nworld" {
		t.Fatalf("%+v", ev)
	}
	vtt, _ := WriteSubtitle(ev, "vtt")
	want := "WEBVTT\n\nRegion: id:subtitle width:80% lines:3 regionanchor:50%,100% viewportanchor:50%,90%\n\n" +
		"00:00:01.000 --> 00:00:02.500 region:subtitle line:90%\nHello\nworld\n\n" +
		"00:01:00.000 --> 00:01:02.000 region:subtitle line:90%\n<i>Second</i>\n\n"
	if string(vtt) != want {
		t.Fatalf("vtt:\n%s", vtt)
	}
	back := ParseVtt(string(vtt))
	srt, _ := WriteSubtitle(back, "srt")
	if string(srt) != "1\n00:00:01,000 --> 00:00:02,500\nHello\nworld\n\n2\n00:01:00,000 --> 00:01:02,000\n<i>Second</i>\n\n" {
		t.Fatalf("srt round trip:\n%s", srt)
	}
	ass := "[Script Info]\nTitle: x\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:03.50,0:00:05.00,Default,,0,0,0,,{\\i1}Hi{\\i0}, there\\Nfriend\n"
	aev := ParseAss(ass)
	if len(aev) != 1 || aev[0].StartPositionTicks != 35000000 || aev[0].Text != "<i>Hi</i>, there\nfriend" {
		t.Fatalf("%+v", aev)
	}
	out, _ := WriteSubtitle(aev, "ass")
	if !strings.Contains(string(out), "Dialogue: 0,00:00:03.50,00:00:05.00,Default,<i>Hi</i>, there\\nfriend\n") {
		t.Fatalf("%s", out)
	}
	js, _ := WriteSubtitle(ev[:1], "json")
	if string(js) != `{"TrackEvents":[{"Id":"1","Text":"Hello\nworld","StartPositionTicks":10000000,"EndPositionTicks":25000000}]}` {
		t.Fatalf("%s", js)
	}
	// FilterEvents: drop earlier cues, stop after end, shift unless preserved.
	f := FilterEvents(ev, 20000000, 0, false)
	if len(f) != 1 || f[0].StartPositionTicks != 600000000-20000000 {
		t.Fatalf("%+v", f)
	}
	f = FilterEvents(ev, 0, 30000000, true)
	if len(f) != 1 || f[0].StartPositionTicks != 10000000 {
		t.Fatalf("%+v", f)
	}
}

func TestSubtitleCodePages(t *testing.T) {
	const hebrew = "אפשר להפסיד שם כסף"
	const legacy = "\xe0\xf4\xf9\xf8 \xec\xe4\xf4\xf1\xe9\xe3 \xf9\xed \xeb\xf1\xf3"
	for _, tc := range []struct{ lang, input, want string }{
		{"heb", legacy, hebrew},
		{"he-IL", legacy, hebrew},
		{"heb", hebrew, hebrew},
		{"fre", "caf\xe9", "café"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			h := newFakeHost(t)
			l := newFakeLibrary(t)
			streams := h264aacStreams()
			streams[3].Language = tc.lang
			streams[3].Path = "/media/movie.srt"
			l.addMovie("/media/movie.mkv", streams)
			h.files[streams[3].Path] = []byte("1\n00:00:01,000 --> 00:00:02,500\n" + tc.input + "\n")
			for _, file := range []string{"Stream.srt", "Stream.vtt"} {
				r := mustOK(t)(getSubtitleRoute(ctx("GET", "/", map[string]string{
					"itemId": movieID, "mediaSourceId": movieID, "index": "3", "file": file,
				})))
				if got := decodeBody(t, r); !strings.Contains(got, tc.want) {
					t.Errorf("%s: got %q, want %q", file, got, tc.want)
				}
			}
		})
	}
}

func TestSubtitleRoutes(t *testing.T) {
	h := newFakeHost(t)
	l := newFakeLibrary(t)
	streams := h264aacStreams()
	streams = append(streams, model.MediaStream{Type: model.StreamSubtitle, Index: 4, Codec: "subrip", Language: "fre"})
	l.addMovie("/media/movie.mkv", streams)
	h.files["/media/movie.eng.srt"] = []byte(sampleSrt)
	h.extracted["/media/movie.mkv|4|srt"] = "1\n00:00:05,000 --> 00:00:06,000\nBonjour\n"
	// External srt → vtt.
	r := mustOK(t)(getSubtitleWithTicks(ctx("GET", "/", map[string]string{"itemId": movieID, "mediaSourceId": movieID, "index": "3", "startPositionTicks": "0", "file": "Stream.vtt"})))
	data := decodeBody(t, r)
	if !strings.HasPrefix(data, "WEBVTT\n") || !strings.Contains(data, "00:00:01.000 --> 00:00:02.500") || r.Headers["Content-Type"] != "text/vtt" {
		t.Fatalf("%q %v", data, r.Headers)
	}
	// Same format: the original bytes.
	r = mustOK(t)(getSubtitleRoute(ctx("GET", "/", map[string]string{"itemId": movieID, "mediaSourceId": movieID, "index": "3", "file": "Stream.srt"})))
	if decodeBody(t, r) != sampleSrt {
		t.Fatal("srt passthrough")
	}
	// Embedded stream through the host, with the HLS time map.
	r = mustOK(t)(getSubtitleRoute(ctx("GET", "/?addVttTimeMap=true&copyTimestamps=true", map[string]string{"itemId": movieID, "mediaSourceId": movieID, "index": "4", "file": "Stream.vtt"})))
	data = decodeBody(t, r)
	if !strings.HasPrefix(data, "WEBVTT\nX-TIMESTAMP-MAP=MPEGTS:900000,LOCAL:00:00:00.000\n") || !strings.Contains(data, "Bonjour") {
		t.Fatalf("%q", data)
	}
	// fMP4 segments start at media time 0.
	r = mustOK(t)(getSubtitleRoute(ctx("GET", "/?addVttTimeMap=true&copyTimestamps=true&segmentContainer=mp4", map[string]string{"itemId": movieID, "mediaSourceId": movieID, "index": "4", "file": "Stream.vtt"})))
	if data = decodeBody(t, r); !strings.HasPrefix(data, "WEBVTT\nX-TIMESTAMP-MAP=MPEGTS:0,LOCAL:00:00:00.000\n") {
		t.Fatalf("%q", data)
	}
	// HLS subtitle playlist.
	pl, err := SubtitlePlaylist(650000000, 30, "TOK")
	if err != nil {
		t.Fatal(err)
	}
	want := "#EXTM3U\n#EXT-X-TARGETDURATION:30\n#EXT-X-VERSION:3\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n" +
		"#EXTINF:30,\nstream.vtt?CopyTimestamps=true&AddVttTimeMap=true&StartPositionTicks=0&EndPositionTicks=300000000&ApiKey=TOK\n" +
		"#EXTINF:30,\nstream.vtt?CopyTimestamps=true&AddVttTimeMap=true&StartPositionTicks=300000000&EndPositionTicks=600000000&ApiKey=TOK\n" +
		"#EXTINF:5,\nstream.vtt?CopyTimestamps=true&AddVttTimeMap=true&StartPositionTicks=600000000&EndPositionTicks=650000000&ApiKey=TOK\n#EXT-X-ENDLIST\n"
	if pl != want {
		t.Fatalf("%s", pl)
	}
	// Upload goes to a blob and becomes an external stream; delete removes it.
	c := withBody(ctx("POST", "/", map[string]string{"itemId": movieID}), `{"Language":"spa","Format":"srt","IsForced":false,"Data":"MQowMDowMDowMSwwMDAgLS0+IDAwOjAwOjAyLDAwMApIb2xhCg=="}`)
	c.Auth = nil
	if _, err := uploadSubtitle(c); err == nil {
		t.Fatal("anonymous upload must fail")
	}
}

func decodeBody(t *testing.T, r *wasmserver.Response) string {
	t.Helper()
	if r.BodyBase64 != nil {
		b, err := base64.StdEncoding.DecodeString(*r.BodyBase64)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if r.Body != nil {
		return *r.Body
	}
	t.Fatalf("no body: %+v", r)
	return ""
}

// ---- images ----

func TestImageSizeMath(t *testing.T) {
	s := imaging.Size{Width: 1000, Height: 1500}
	if got := NewImageSize(&imageOptions{Width: ip32(3000)}, s); got != s {
		t.Fatalf("upscaled: %+v", got)
	}
	if got := imaging.Resize(s, 0, 0, 300, 0); got != (imaging.Size{Width: 300, Height: 450}) {
		t.Fatal(got)
	}
	if got := imaging.Resize(s, 0, 0, 0, 300); got != (imaging.Size{Width: 200, Height: 300}) {
		t.Fatal(got)
	}
	if got := imaging.Resize(s, 400, 0, 0, 0); got != (imaging.Size{Width: 400, Height: 600}) {
		t.Fatal(got)
	}
	if got := imaging.Resize(imaging.Size{Width: 1920, Height: 1080}, 0, 0, 1280, 0); got != (imaging.Size{Width: 1280, Height: 720}) {
		t.Fatal(got)
	}
	// Convert.ToInt32 rounds half to even: 333 * (125/250) = 166.5 -> 166.
	if got := imaging.Resize(imaging.Size{Width: 250, Height: 333}, 125, 0, 0, 0); got.Height != 166 {
		t.Fatal(got)
	}
	if got := imaging.ResizeFill(s, 300, 300); got != (imaging.Size{Width: 300, Height: 450}) {
		t.Fatal(got)
	}
	if got := imaging.ResizeFill(imaging.Size{Width: 200, Height: 100}, 400, 400); got != (imaging.Size{Width: 200, Height: 100}) {
		t.Fatal("fill never upscales", got)
	}
	o := &imageOptions{FillWidth: ip32(400), FillHeight: ip32(600), Quality: 96, Formats: []model.ImageFormat{model.FormatJpg, model.FormatPng}}
	if got := NewImageSize(o, s); got != (imaging.Size{Width: 400, Height: 600}) {
		t.Fatal(got)
	}
	if o.HasDefaultOptions("/a/poster.jpg", &imaging.Size{Width: 400, Height: 600}) != true {
		t.Fatal("same size jpg is default")
	}
	if o.HasDefaultOptions("/a/poster.jpg", &s) {
		t.Fatal("bigger than fill is not default")
	}
	o.Quality = 80
	if o.HasDefaultOptions("/a/poster.jpg", &imaging.Size{Width: 400, Height: 600}) {
		t.Fatal("quality < 90 is not default")
	}
}

func TestItemImageRoutes(t *testing.T) {
	h := newFakeHost(t)
	l := newFakeLibrary(t)
	it := l.addMovie("/media/movie.mkv", nil)
	it.Images = []library.ImageInfo{{Path: "/media/poster.jpg", Type: "Primary", Width: 1000, Height: 1500}, {Path: "https://img.example/bd.jpg", Type: "Backdrop"}}
	// Resized: blob cache with a one-year Cache-Control when tagged.
	c := ctx("GET", "/Items/"+movieID+"/Images/Primary?fillHeight=600&fillWidth=400&quality=96&tag=abc", map[string]string{"itemId": movieID, "imageType": "Primary"})
	c.Req.Headers["accept"] = "image/webp,*/*"
	r := mustOK(t)(getItemImage(c))
	if r.Blob == nil || !strings.HasPrefix(r.Blob.Key, "media-imgcache-") || r.Headers["Cache-Control"] != "public, max-age=31536000" {
		t.Fatalf("%+v %v", r, r.Headers)
	}
	last := h.resizes[len(h.resizes)-1]
	if h.resizes[0]["maxWidth"].(float64) != 400 || h.resizes[0]["maxHeight"].(float64) != 600 || h.resizes[0]["format"] != "webp" || h.resizes[0]["quality"].(float64) != 96 {
		t.Fatalf("resize args %v", h.resizes[0])
	}
	_ = last
	n := len(h.resizes)
	// Placeholder generation belongs to the background worker.
	mustOK(t)(getItemImage(c))
	if n != 1 || len(h.resizes) != n {
		t.Fatalf("unexpected foreground resizes: %v", h.resizes)
	}
	// Default options: the original file.
	r = mustOK(t)(getItemImage(ctx("GET", "/", map[string]string{"itemId": movieID, "imageType": "Primary"})))
	if r.File == nil || r.File.Path != "/media/poster.jpg" || r.Headers["Cache-Control"] != "public" {
		t.Fatalf("%+v", r)
	}
	// Remote image: fetched once into a blob.
	r = mustOK(t)(getItemImage(ctx("GET", "/?maxWidth=100", map[string]string{"itemId": movieID, "imageType": "Backdrop", "imageIndex": "0"})))
	if r.Blob == nil {
		t.Fatalf("%+v", r)
	}
	found := false
	for k := range h.blobs {
		if strings.HasPrefix(k, "media-imgcache-remote-") {
			found = true
		}
	}
	if !found {
		t.Fatal("remote image not cached")
	}
	if _, err := getItemImage(ctx("GET", "/", map[string]string{"itemId": movieID, "imageType": "Logo"})); err == nil {
		t.Fatal("missing image must 404")
	}
	// Image infos.
	r = mustOK(t)(getItemImageInfos(ctx("GET", "/", map[string]string{"itemId": movieID})))
	var infos []model.ImageInfo
	decode(t, r, &infos)
	if len(infos) != 2 || infos[0].ImageType != model.ImagePrimary || infos[1].ImageIndex == nil || *infos[1].ImageIndex != 0 || infos[0].ImageTag == "" {
		t.Fatalf("%+v", infos)
	}
}

func TestBlurHash(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	// Solid red, 4x3 components: size flag 21 ('L') and DC 0xFF0000; the
	// discrete basis leaves small AC terms.
	got := EncodeBlurHash(img, 4, 3)
	if len(got) != 6+2*11 || got[0] != 'L' || got[2:6] != encode83(0xFF0000, 4) {
		t.Fatalf("got %s", got)
	}
	// Reference hash (woltapp/blurhash test image style): deterministic.
	if EncodeBlurHash(img, 4, 3) != got {
		t.Fatal("not deterministic")
	}
	if x, y := blurHashComponents(1000, 1500); x != 4 || y != 5 {
		t.Fatalf("components %d %d", x, y)
	}
	if x, y := blurHashComponents(1920, 1080); x != 6 || y != 4 {
		t.Fatalf("components %d %d", x, y)
	}
	// End to end through the host's 32 px resize.
	newFakeHost(t)
	newFakeLibrary(t)
	hash := BlurHash(&library.Item{ID: movieID}, library.ImageInfo{Path: "/media/poster.jpg", Width: 1000, Height: 1500})
	if len(hash) != 6+2*(4*5-1) {
		t.Fatalf("hash %q", hash)
	}
}

// ---- lyrics / segments ----

func TestLyrics(t *testing.T) {
	d := ParseLrc("[ar:Someone]\n[00:12.00]Line one\n[00:05.50][01:00.00]Chorus\n[00:20.00]<00:20.00>Word <00:21.00>by <00:22.00>word\n")
	if d == nil || len(d.Lyrics) != 4 {
		t.Fatalf("%+v", d)
	}
	if d.Lyrics[0].Text != "Chorus" || *d.Lyrics[0].Start != 55000000 || d.Lyrics[1].Text != "Line one" {
		t.Fatalf("%+v", d.Lyrics)
	}
	w := d.Lyrics[2]
	if w.Text != "Word by word" || w.Cues == nil || len(*w.Cues) != 3 || (*w.Cues)[1].Position != 5 || (*w.Cues)[1].EndPosition != 8 || *(*w.Cues)[2].End != 600000000 {
		t.Fatalf("%+v", w)
	}
	txt := parseLyricFile("song.txt", "a\r\n b \n")
	if len(txt.Lyrics) != 3 || txt.Lyrics[1].Text != "b" || txt.Lyrics[0].Start != nil {
		t.Fatalf("%+v", txt)
	}
	data, _ := json.Marshal(txt)
	if string(data) != `{"Metadata":{},"Lyrics":[{"Text":"a"},{"Text":"b"},{"Text":""}]}` {
		t.Fatalf("%s", data)
	}
	// Unparseable lrc falls back to plain text lines.
	if d := parseLyricFile("x.lrc", "no timestamps"); d == nil || len(d.Lyrics) != 1 || d.Lyrics[0].Start != nil {
		t.Fatalf("%+v", d)
	}
}

func TestLyricsRouteSidecar(t *testing.T) {
	h := newFakeHost(t)
	l := newFakeLibrary(t)
	l.items[movieID] = &library.Item{ID: movieID, Kind: "Audio", MediaType: "Audio", Path: "/music/a/song.flac"}
	h.files["/music/a/song.lrc"] = []byte("[00:01.00]Hello")
	r := mustOK(t)(getLyrics(ctx("GET", "/", map[string]string{"itemId": movieID})))
	var d model.LyricDto
	decode(t, r, &d)
	if len(d.Lyrics) != 1 || d.Lyrics[0].Text != "Hello" {
		t.Fatalf("%+v", d)
	}
}

func TestMediaSegments(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", nil)
	old := loadSegments
	loadSegments = func(string) ([]model.MediaSegmentDto, error) {
		return []model.MediaSegmentDto{{Id: "a", ItemId: movieID, Type: "Intro", StartTicks: 0, EndTicks: 10}, {Id: "b", ItemId: movieID, Type: "Outro", StartTicks: 90, EndTicks: 100}}, nil
	}
	defer func() { loadSegments = old }()
	r := mustOK(t)(getMediaSegments(ctx("GET", "/MediaSegments/x?includeSegmentTypes=Outro", map[string]string{"itemId": movieID})))
	var res struct {
		Items            []model.MediaSegmentDto
		TotalRecordCount int
	}
	decode(t, r, &res)
	if res.TotalRecordCount != 1 || res.Items[0].Type != "Outro" {
		t.Fatalf("%+v", res)
	}
}

func TestHlsNeverStreamCopiesVideo(t *testing.T) {
	newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", h264aacStreams())
	// Compatible codecs would be copied progressively, but HLS segments
	// must start at N x segmentSeconds, so the video is re-encoded.
	q := "?MediaSourceId=" + movieID + "&VideoCodec=h264&AudioCodec=aac&AudioStreamIndex=2&PlaySessionId=psc"
	r := mustOK(t)(hlsSegment(ctx("GET", "/x"+q, map[string]string{"itemId": movieID, "playlistId": "main", "segment": "0.ts"}), true))
	b := r.Transcode
	if b.VideoCodec != "h264" || b.AudioCodec != "copy" || b.Container != "ts" || b.SegmentFormat != "ts" || b.StartSeconds != 0 || b.VideoBitrate <= 0 {
		t.Fatalf("%+v", b)
	}
}

func TestMediaSourceInfoDefaults(t *testing.T) {
	var m model.MediaSourceInfo
	if err := json.Unmarshal([]byte(`{"Id":"x","MediaStreams":[{"Type":1,"Codec":"h264"},{"Codec":"aac"}]}`), &m); err != nil {
		t.Fatal(err)
	}
	if !m.SupportsDirectPlay || !m.SupportsTranscoding || !m.SupportsProbing || m.MediaStreams[0].Type != model.StreamVideo || m.MediaStreams[1].Type != model.StreamAudio {
		t.Fatalf("%+v", m)
	}
	data, _ := json.Marshal(m)
	for _, want := range []string{`"Protocol":"File"`, `"Type":"Default"`, `"TranscodingSubProtocol":"http"`, `"Formats":[]`, `"RequiredHttpHeaders":{}`, `"IsRemote":false`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %s in %s", want, data)
		}
	}
	tr, _ := json.Marshal(model.AudioCodecNotSupported | model.ContainerNotSupported)
	if string(tr) != `["ContainerNotSupported","AudioCodecNotSupported"]` {
		t.Fatalf("%s", tr)
	}
}

func TestMoviePosterPreview(t *testing.T) {
	newFakeHost(t)
	it := newFakeLibrary(t).addMovie("/media/movie.mkv", nil)
	path := originalArtwork + "poster.jpg"
	it.Images = []library.ImageInfo{{Path: path, Type: "Primary", Width: 2000, Height: 3000}}
	previous := netGet
	t.Cleanup(func() { netGet = previous })
	var downloads []string
	netGet = func(url string) ([]byte, string, error) {
		downloads = append(downloads, url)
		return previous(url)
	}
	for _, query := range []string{"?fillWidth=220&fillHeight=330", "?maxWidth=300", "?maxWidth=900"} {
		mustOK(t)(getItemImage(ctx("GET", "/"+query, map[string]string{"itemId": movieID, "imageType": "Primary"})))
	}
	if len(downloads) != 2 || downloads[0] != "https://image.tmdb.org/t/p/w500/poster.jpg" || downloads[1] != path {
		t.Fatalf("unexpected poster downloads %v", downloads)
	}
}

func TestWarmMoviePosters(t *testing.T) {
	host, err := devhost.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	previousHost, previousGet, previousRow := wasmserver.TestHost, netGet, lastPosterRow
	t.Cleanup(func() {
		wasmserver.TestHost, netGet, lastPosterRow = previousHost, previousGet, previousRow
		host.DB.Close()
	})
	wasmserver.TestHost = host.Call
	lastPosterRow = 0
	if err := jf.OnStart(&wasmserver.HookContext{}); err != nil {
		t.Fatal(err)
	}
	it := &library.Item{ID: movieID, Kind: model.KindMovie, Name: "Movie", Path: "/media/movie.mkv"}
	it.Images = []library.ImageInfo{{Path: originalArtwork + "poster.jpg", Type: "Primary"}, {Path: originalArtwork + "other.jpg", Type: "Backdrop"}}
	if err := library.SaveItem(it); err != nil {
		t.Fatal(err)
	}
	resizes := 0
	oldResize := imageResize
	t.Cleanup(func() { imageResize = oldResize })
	imageResize = func(src wasmserver.ImageSource, w, h, q int, format string) (*wasmserver.ImageResult, error) {
		resizes++
		return oldResize(src, w, h, q, format)
	}
	downloads := 0
	netGet = func(url string) ([]byte, string, error) {
		downloads++
		if url != "https://image.tmdb.org/t/p/w500/poster.jpg" {
			t.Fatalf("unexpected download %s", url)
		}
		return solidPNG(500, 750, color.White), "image/png", nil
	}
	if _, err := warmMoviePosters(0); err != nil {
		t.Fatal(err)
	}
	if !blobExists(remoteImageKey("https://image.tmdb.org/t/p/w500/poster.jpg")) {
		t.Fatal("poster was not prefetched")
	}
	if resizes != 1 {
		t.Fatalf("worker resized %d times", resizes)
	}
	c := ctx("GET", "/?fillWidth=400&fillHeight=600&quality=96&tag=abc", map[string]string{"imageType": "Primary", "itemId": movieID})
	c.Req.Headers["accept"] = "image/webp,*/*"
	r := mustOK(t)(getItemImage(c))
	if r.Blob == nil || resizes != 1 || r.Headers["Age"] != "" {
		t.Fatalf("expected cached grid poster, got %+v, resizes %d", r, resizes)
	}
	if downloads != 1 {
		t.Fatalf("expected one background download, got %d", downloads)
	}
}

func TestPlaybackExitStopsOnlyMatchingEncoders(t *testing.T) {
	h := newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", h264aacStreams())
	for _, j := range []*transcodeJob{
		{id: "ps1_a", playSessionID: "ps1", deviceID: "dev1", itemID: movieID},
		{id: "ps1_b", playSessionID: "ps1", deviceID: "dev1", itemID: movieID},
		{id: "other", playSessionID: "ps2", deviceID: "dev2", itemID: movieID},
		{id: "next", playSessionID: "ps3", deviceID: "dev1", itemID: "different"},
	} {
		registerJob(j)
	}
	library.PlaybackStoppedHook("dev1", "", movieID)
	if len(h.stopped) != 2 || jobs["other"] == nil || jobs["next"] == nil {
		t.Fatalf("stopped %v", h.stopped)
	}
	request := func() (*wasmserver.Response, error) {
		return hlsSegment(ctx("GET", "/?MediaSourceId="+movieID+"&VideoCodec=h264&AudioCodec=aac&PlaySessionId=ps1&DeviceId=dev1", map[string]string{"itemId": movieID, "playlistId": "main", "segment": "2.ts"}), true)
	}
	if r, err := request(); err == nil || r != nil {
		t.Fatal("late segment restarted encoder")
	}
	library.PlaybackStartedHook("ps1")
	r := mustOK(t)(request())
	if r.Transcode == nil {
		t.Fatal("explicit replay did not start")
	}
	mustOK(t)(stopEncodingProcess(ctx("DELETE", "/Videos/ActiveEncodings?playSessionId=ps1", nil)))
	if jobs[r.Transcode.JobID] != nil || recentlyStopped("ps1") {
		t.Fatal("seek failed to retire only the old encoding")
	}
	library.PlaybackStoppedHook("dev1", "ps1", movieID)
	if jobs["next"] == nil {
		t.Fatal("late stop killed the next session")
	}
}

func TestNativeHLSPlaylistAndSeek(t *testing.T) {
	host := newFakeHost(t)
	library := newFakeLibrary(t)
	tracks := h264aacStreams()
	tracks[2].Index = 1
	library.addMovie("/media/test.mp4", []model.MediaStream{tracks[0], tracks[2]})
	wasmserver.TestHost = func(op string, args []byte) []byte {
		if op == "media.remuxPlan" {
			var spec wasmserver.TranscodeBody
			if err := json.Unmarshal(args, &spec); err != nil || spec.SegmentSeconds != 6 || spec.Output != "hls-remux" {
				t.Fatalf("plan %s", args)
			}
			return ok([]float64{250.0 / 30, 250.0 / 30, 250.0 / 30, 5})
		}
		return host.handle(op, args)
	}
	q := "?MediaSourceId=" + movieID + "&VideoCodec=h264&AudioCodec=aac&AudioStreamIndex=1&PlaySessionId=native1&SegmentContainer=mp4"
	playlist := func(query string) string {
		r := mustOK(t)(variantPlaylist(ctx("GET", "/Videos/"+movieID+"/main.m3u8"+query, map[string]string{"itemId": movieID}), true))
		return *r.Body
	}
	pl := playlist(q)
	if strings.Count(pl, "#EXTINF:") != 4 || !strings.Contains(pl, "#EXT-X-TARGETDURATION:9") || !strings.Contains(pl, "hls1/native/3.mp4") || !strings.Contains(pl, "#EXTINF:5.000000") {
		t.Fatal(pl[:min(600, len(pl))])
	}
	r := mustOK(t)(hlsSegment(ctx("GET", "/Videos/"+movieID+"/hls1/native/3.mp4"+q, map[string]string{"itemId": movieID, "playlistId": "native", "segment": "3.mp4"}), true))
	b := r.Transcode
	if b == nil || b.Output != "hls-remux" || b.SegmentIndex != 3 || b.SegmentSeconds != 6 || b.VideoCodec != "copy" || b.AudioCodec != "copy" {
		t.Fatalf("%+v", b)
	}
	if strings.Contains(playlist(q+"&MaxWidth=640"), "hls1/native/") {
		t.Fatal("scaling requires an encoder")
	}
	wasmserver.TestHost = host.handle
	if strings.Contains(playlist(q), "hls1/native/") {
		t.Fatal("older host needs encoder fallback")
	}
}

func TestForcedSubtitlesOverrideRemembered(t *testing.T) {
	u := &jf.User{Configuration: jf.DefaultUserConfiguration()}
	u.Configuration.SubtitleMode = "OnlyForced"
	u.Configuration.RememberSubtitleSelections = true
	s := &model.MediaSourceInfo{MediaStreams: []*model.MediaStream{{Type: model.StreamSubtitle, Index: 1}, {Type: model.StreamSubtitle, Index: 2, IsForced: true}}}
	remembered := 1
	setDefaultSubtitleStreamIndex(s, &remembered, u, true)
	if s.DefaultSubtitleStreamIndex == nil || *s.DefaultSubtitleStreamIndex != 2 {
		t.Fatalf("expected forced subtitle, got %v", s.DefaultSubtitleStreamIndex)
	}
}

func TestFirefoxRetryRetiresOnlySupersededDownmix(t *testing.T) {
	h := newFakeHost(t)
	l := newFakeLibrary(t)
	l.addMovie("/media/movie.mkv", h264aacStreams())
	for _, j := range []*transcodeJob{
		{id: "old", playSessionID: "ps1", deviceID: "dev1", itemID: movieID, audioOnly: true},
		{id: "other", playSessionID: "ps2", deviceID: "dev1", itemID: movieID, audioOnly: true},
		{id: "device", playSessionID: "ps1", deviceID: "dev2", itemID: movieID, audioOnly: true},
		{id: "item", playSessionID: "ps1", deviceID: "dev1", itemID: "different", audioOnly: true},
		{id: "video", playSessionID: "ps1", deviceID: "dev1", itemID: movieID},
	} {
		registerJob(j)
	}
	for _, segment := range []string{"-1.mp4", "22.mp4"} {
		q := "/?MediaSourceId=" + movieID + "&VideoCodec=h264&AudioCodec=aac&PlaySessionId=ps1&DeviceId=dev1&SegmentContainer=mp4&AllowVideoStreamCopy=false&FirefoxSeekRetry=true"
		r := mustOK(t)(hlsSegment(ctx("GET", q, map[string]string{"itemId": movieID, "playlistId": "main", "segment": segment}), true))
		if r.Transcode == nil || r.Transcode.VideoCodec != "h264" {
			t.Fatal("missing H.264 retry")
		}
	}
	if len(h.stopped) != 1 || h.stopped[0] != "old" || recentlyStopped("ps1") {
		t.Fatalf("stopped %v", h.stopped)
	}
}
