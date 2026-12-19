// Port of tests/Jellyfin.MediaEncoding.Tests/Probing/ProbeResultNormalizerTests.cs
// (fixtures copied from "Test Data/Probing").
package probing

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/amitbet/jellyfin-server/server/model"
)

func load(t *testing.T, name string, videoType string, isAudio bool) *MediaInfo {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return GetMediaInfo(r, videoType, isAudio, name)
}

func eqI(t *testing.T, what string, got *int, want int) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s: got %v want %d", what, deref(got), want)
	}
}

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func eqS(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %q want %q", what, got, want)
	}
}

func eqF32(t *testing.T, what string, got *float32, want float32) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s: got %v want %v", what, got, want)
	}
}

func eqB(t *testing.T, what string, got *bool, want bool) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s: got %v want %v", what, got, want)
	}
}

func eqLevel(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("level: got %v want %v", got, want)
	}
}

func TestGetFrameRate(t *testing.T) {
	for _, c := range []struct {
		in   string
		want *float32
	}{
		{"2997/125", f32(23.976)}, {"1/50", f32(0.02)}, {"25/1", f32(25)}, {"120/1", f32(120)},
		{"1704753000/71073479", f32(23.98578237601117)}, {"0/0", nil}, {"1/1000", f32(0.001)},
		{"1/90000", f32(1.1111111e-05)}, {"1/48000", f32(2.0833333e-05)},
	} {
		got := GetFrameRate(c.in)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%s: got %v want %v", c.in, got, c.want)
		}
	}
}

func f32(v float32) *float32 { return &v }

func TestGetMediaInfo_MetaData(t *testing.T) {
	res := load(t, "video_metadata.json", "VideoFile", false)
	eqS(t, "container", res.Container, "mkv")
	if len(res.MediaStreams) != 3 {
		t.Fatalf("streams %d", len(res.MediaStreams))
	}
	v := res.VideoStream()
	eqS(t, "aspect", v.AspectRatio, "4:3")
	eqF32(t, "avg fps", v.AverageFrameRate, 25)
	eqI(t, "bitdepth", v.BitDepth, 8)
	eqI(t, "bitrate", v.BitRate, 69432)
	eqS(t, "codec", v.Codec, "h264")
	eqS(t, "codec tb", v.CodecTimeBase, "1/50")
	eqI(t, "height", v.Height, 240)
	eqI(t, "width", v.Width, 320)
	if v.Index != 0 || v.IsExternal || v.IsForced || v.IsHearingImpaired || v.IsInterlaced || !v.IsDefault || v.IsTextSubtitleStream() {
		t.Errorf("flags %+v", v)
	}
	eqB(t, "anamorphic", v.IsAnamorphic, false)
	eqB(t, "avc", v.IsAVC, true)
	eqLevel(t, v.Level, 13)
	eqS(t, "nal", v.NalLengthSize, "4")
	eqS(t, "pixfmt", v.PixelFormat, "yuv444p")
	eqS(t, "profile", v.Profile, "High 4:4:4 Predictive")
	eqF32(t, "real fps", v.RealFrameRate, 25)
	eqI(t, "refs", v.RefFrames, 1)
	eqS(t, "tb", v.TimeBase, "1/1000")
	if v.Type != model.StreamVideo {
		t.Error("type")
	}
	eqI(t, "dvmaj", v.DvVersionMajor, 1)
	eqI(t, "dvmin", v.DvVersionMinor, 0)
	eqI(t, "dvprof", v.DvProfile, 5)
	eqI(t, "dvlevel", v.DvLevel, 6)
	eqI(t, "rpu", v.RpuPresentFlag, 1)
	eqI(t, "el", v.ElPresentFlag, 0)
	eqI(t, "bl", v.BlPresentFlag, 1)
	eqI(t, "compat", v.DvBlSignalCompatibilityId, 0)
	eqI(t, "rotation", v.Rotation, -180)
	a1, a2 := res.MediaStreams[1], res.MediaStreams[2]
	eqS(t, "a1 codec", a1.Codec, "eac3")
	eqS(t, "a1 spatial", string(a1.AudioSpatialFormat()), "DolbyAtmos")
	eqS(t, "a2 codec", a2.Codec, "dts")
	eqS(t, "a2 spatial", string(a2.AudioSpatialFormat()), "DTSX")
	if len(res.Chapters) != 0 {
		t.Error("chapters")
	}
	eqS(t, "overview", res.Overview, "Just color bars")
}

func TestGetMediaInfo_Mp4MetaData(t *testing.T) {
	old := Localize
	Localize = func(s string) string { return s }
	defer func() { Localize = old }()
	res := load(t, "video_mp4_metadata.json", "VideoFile", false)
	if len(res.MediaStreams) != 6 {
		t.Fatalf("streams %d", len(res.MediaStreams))
	}
	v := res.VideoStream()
	if v != &res.MediaStreams[0] || v.Index != 0 {
		t.Error("video stream")
	}
	eqS(t, "codec", v.Codec, "h264")
	eqS(t, "profile", v.Profile, "High")
	eqI(t, "h", v.Height, 358)
	eqI(t, "w", v.Width, 720)
	eqS(t, "ar", v.AspectRatio, "2.40:1")
	eqS(t, "pix", v.PixelFormat, "yuv420p")
	eqLevel(t, v.Level, 31)
	eqI(t, "refs", v.RefFrames, 1)
	eqB(t, "avc", v.IsAVC, true)
	eqF32(t, "rfps", v.RealFrameRate, 120)
	eqS(t, "tb", v.TimeBase, "1/90000")
	eqI(t, "bitrate", v.BitRate, 1147365)
	eqI(t, "bitdepth", v.BitDepth, 8)
	if !v.IsDefault {
		t.Error("default")
	}
	eqS(t, "lang", v.Language, "und")
	s := res.MediaStreams
	check := func(i int, typ model.MediaStreamType, codec, lang, title string) {
		t.Helper()
		if s[i].Type != typ || (codec != "" && s[i].Codec != codec) || s[i].Language != lang || s[i].Title != title {
			t.Errorf("stream %d: %+v", i, s[i])
		}
	}
	check(1, model.StreamAudio, "aac", "eng", "Surround 6.1")
	eqI(t, "ch1", s[1].Channels, 7)
	if !s[1].IsDefault {
		t.Error("s1 default")
	}
	check(2, model.StreamAudio, "aac", "eng", "Commentary")
	eqI(t, "ch2", s[2].Channels, 2)
	if s[2].IsDefault {
		t.Error("s2 default")
	}
	check(3, model.StreamSubtitle, "DVDSUB", "spa", "")
	check(4, model.StreamSubtitle, "mov_text", "eng", "")
	check(5, model.StreamSubtitle, "mov_text", "eng", "Commentary")
	if s[3].IsHearingImpaired || !s[4].IsHearingImpaired || s[5].IsHearingImpaired {
		t.Error("hearing impaired")
	}
}

func TestGetMediaInfo_TS(t *testing.T) {
	res := load(t, "video_ts.json", "VideoFile", false)
	if len(res.MediaStreams) != 2 || *res.MediaStreams[0].IsAVC {
		t.Errorf("got %d streams", len(res.MediaStreams))
	}
}

func TestGetMediaInfo_WebM(t *testing.T) {
	res := load(t, "video_webm.json", "VideoFile", false)
	eqS(t, "container", res.Container, "mkv,webm")
	if len(res.MediaStreams) != 2 || *res.MediaStreams[0].IsAVC {
		t.Error("streams")
	}
}

func TestGetMediaInfo_WebMLikeMkv(t *testing.T) {
	res := load(t, "video_web_like_mkv_with_subtitle.json", "VideoFile", false)
	eqS(t, "container", res.Container, "mkv")
	if len(res.MediaStreams) != 3 {
		t.Error("streams")
	}
}

type videoWant struct {
	streams        int
	codec, profile string
	h, w           int
	interlaced     bool
	ar, pix        string
	level          float64
	rfps           float32
	tb             string
	bitrate        int // 0 = skip
}

func checkVideo(t *testing.T, res *MediaInfo, w videoWant) {
	t.Helper()
	if len(res.MediaStreams) != w.streams {
		t.Fatalf("streams %d want %d", len(res.MediaStreams), w.streams)
	}
	v := res.VideoStream()
	if v != &res.MediaStreams[0] || v.Index != 0 || v.Type != model.StreamVideo {
		t.Fatal("video stream")
	}
	eqS(t, "codec", v.Codec, w.codec)
	eqS(t, "profile", v.Profile, w.profile)
	eqI(t, "h", v.Height, w.h)
	eqI(t, "w", v.Width, w.w)
	if v.IsInterlaced != w.interlaced {
		t.Error("interlaced")
	}
	eqS(t, "ar", v.AspectRatio, w.ar)
	eqS(t, "pix", v.PixelFormat, w.pix)
	eqLevel(t, v.Level, w.level)
	eqI(t, "refs", v.RefFrames, 1)
	eqB(t, "avc", v.IsAVC, true)
	eqF32(t, "rfps", v.RealFrameRate, w.rfps)
	eqS(t, "tb", v.TimeBase, w.tb)
	if w.bitrate != 0 {
		eqI(t, "bitrate", v.BitRate, w.bitrate)
	}
	eqI(t, "bitdepth", v.BitDepth, 8)
	if !v.IsDefault {
		t.Error("default")
	}
}

func TestGetMediaInfo_ProgressiveNoFieldOrder(t *testing.T) {
	checkVideo(t, load(t, "video_progressive_no_field_order.json", "VideoFile", false),
		videoWant{2, "h264", "Main", 1080, 1920, false, "16:9", "yuv420p", 41, 23.9760246, "1/24000", 3948341})
}

func TestGetMediaInfo_ProgressiveNoFieldOrder2(t *testing.T) {
	checkVideo(t, load(t, "video_progressive_no_field_order2.json", "VideoFile", false),
		videoWant{1, "h264", "High", 720, 1280, false, "16:9", "yuv420p", 31, 25, "1/12800", 53288})
}

func TestGetMediaInfo_Interlaced(t *testing.T) {
	checkVideo(t, load(t, "video_interlaced.json", "VideoFile", false),
		videoWant{1, "h264", "High", 720, 1280, true, "16:9", "yuv420p", 40, 25, "1/12800", 56945})
}

func TestGetMediaInfo_SingleFrameMjpeg(t *testing.T) {
	res := load(t, "video_single_frame_mjpeg.json", "VideoFile", false)
	checkVideo(t, res, videoWant{3, "h264", "High", 1080, 1920, false, "16:9", "yuv420p", 42, 50, "1/1000", 0})
	eqS(t, "mjpeg", res.MediaStreams[2].Codec, "mjpeg")
}

func utc(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func TestGetMediaInfo_MusicVideo(t *testing.T) {
	res := load(t, "music_video_metadata.json", "VideoFile", false)
	eqS(t, "name", res.Name, "The Title")
	eqS(t, "sort", res.ForcedSortName, "Title, The")
	if len(res.Artists) != 1 || res.Artists[0] != "The Artist" {
		t.Errorf("artists %v", res.Artists)
	}
	eqS(t, "album", res.Album, "Album")
	eqI(t, "year", res.ProductionYear, 2021)
	if res.PremiereDate == nil || !res.PremiereDate.Equal(utc("2021-01-01T00:00:00Z")) {
		t.Errorf("premiere %v", res.PremiereDate)
	}
}

func TestGetMediaInfo_YearOnly(t *testing.T) {
	res := load(t, "music_year_only_metadata.json", "", true)
	eqS(t, "name", res.Name, "Baker Street")
	if len(res.Artists) != 1 || res.Artists[0] != "Gerry Rafferty" {
		t.Errorf("artists %v", res.Artists)
	}
	eqS(t, "album", res.Album, "City to City")
	eqI(t, "year", res.ProductionYear, 1978)
	if res.PremiereDate == nil || !res.PremiereDate.Equal(utc("1978-01-01T00:00:00Z")) {
		t.Errorf("premiere %v", res.PremiereDate)
	}
	for _, g := range []string{"Electronic", "Ambient", "Pop", "Jazz"} {
		if !containsFold(res.Genres, g) {
			t.Errorf("missing genre %s in %v", g, res.Genres)
		}
	}
}

func TestGetMediaInfo_Music(t *testing.T) {
	res := load(t, "music_metadata.json", "", true)
	eqS(t, "name", res.Name, "UP NO MORE")
	if len(res.Artists) != 1 || res.Artists[0] != "TWICE" {
		t.Errorf("artists %v", res.Artists)
	}
	eqS(t, "album", res.Album, "Eyes wide open")
	eqI(t, "year", res.ProductionYear, 2020)
	if res.PremiereDate == nil || !res.PremiereDate.Equal(utc("2020-10-26T00:00:00Z")) {
		t.Errorf("premiere %v", res.PremiereDate)
	}
	if len(res.People) != 22 {
		t.Fatalf("people %d", len(res.People))
	}
	want := []Person{{"Krysta Youngs", "", "Composer"}, {"Julia Ross", "", "Composer"}, {"Yiwoomin", "", "Composer"}, {"Ji-hyo Park", "", "Lyricist"}, {"Yiwoomin", "Electric Piano", "Actor"}}
	for i, w := range want {
		if res.People[i] != w {
			t.Errorf("person %d: %+v want %+v", i, res.People[i], w)
		}
	}
	if len(res.Genres) != 4 {
		t.Errorf("genres %v", res.Genres)
	}
	for _, g := range []string{"Electronic", "Trance", "Dance", "Jazz"} {
		if !containsFold(res.Genres, g) {
			t.Errorf("missing genre %s", g)
		}
	}
}

// TestRealFFProbe runs the normalizer on a tiny generated file when ffmpeg
// and ffprobe are installed.
func TestRealFFProbe(t *testing.T) {
	ffmpeg, err1 := exec.LookPath("ffmpeg")
	ffprobe, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		t.Skip("ffmpeg/ffprobe not installed")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "clip.mkv")
	cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=25:duration=1", "-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-c:v", "mpeg4", "-c:a", "aac", "-metadata", "title=Generated", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg failed: %v %s", err, b)
	}
	b, err := exec.Command(ffprobe, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", "-show_chapters", out).Output()
	if err != nil {
		t.Fatal(err)
	}
	r, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	res := GetMediaInfo(r, "VideoFile", false, out)
	if res.Container != "mkv,webm" && res.Container != "mkv" {
		t.Errorf("container %q", res.Container)
	}
	v := res.VideoStream()
	if v == nil || *v.Width != 320 || *v.Height != 240 || res.Name != "Generated" || res.RunTimeTicks == nil || *res.RunTimeTicks < 9_000_000 {
		t.Errorf("unexpected %+v", res)
	}
	if len(res.MediaStreams) != 2 || res.MediaStreams[1].Type != model.StreamAudio {
		t.Errorf("streams %+v", res.MediaStreams)
	}
}
