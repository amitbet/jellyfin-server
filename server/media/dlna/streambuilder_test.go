// Port of tests/Jellyfin.Model.Tests/Dlna/StreamBuilderTests.cs. The cases
// are generated into streambuilder_cases_test.go from the upstream
// [InlineData] rows; testdata/ holds the upstream "Test Data" JSON.
package dlna

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/amitbet/jellyfin-server/server/model"
)

type sbCase struct {
	device, source string
	playMethod     model.PlayMethod // "" = null
	why            model.TranscodeReason
	mode, protocol string
}

// noTranscoder is Moq's default ITranscoderSupport mock: every bool is false.
type noTranscoder struct{}

func (noTranscoder) CanEncodeToAudioCodec(string) bool    { return false }
func (noTranscoder) CanEncodeToSubtitleCodec(string) bool { return false }
func (noTranscoder) CanExtractSubtitles(string) bool      { return false }

func loadJSON(t *testing.T, name string, v any) {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func mediaOptions(t *testing.T, device, source string) *MediaOptions {
	var ms model.MediaSourceInfo
	loadJSON(t, "MediaSourceInfo-"+source, &ms)
	var dp model.DeviceProfile
	loadJSON(t, "DeviceProfile-"+device, &dp)
	o := NewMediaOptions()
	o.ItemID = "11d229b72d484b959f9b49f6ab75e613"
	o.MediaSourceID = ms.Id
	o.MediaSources = []*model.MediaSourceInfo{&ms}
	o.DeviceID = "test-deviceId"
	o.Profile = &dp
	o.AllowAudioStreamCopy = true
	o.AllowVideoStreamCopy = true
	o.EnableDirectStream = false
	return o
}

func parseURI(s *StreamInfo) (filename, ext string) {
	href := strings.SplitN(s.ToURL("media:", "ACCESSTOKEN", ""), "?", 2)[0]
	base := path.Base(href)
	ext = path.Ext(base)
	filename = strings.TrimSuffix(base, ext)
	return filename, strings.TrimPrefix(ext, ".")
}

func runCase(t *testing.T, c sbCase, setup func(o *MediaOptions)) {
	o := mediaOptions(t, c.device, c.source)
	if setup != nil {
		setup(o)
	}
	audioIndexInput := o.AudioStreamIndex
	b := NewStreamBuilder(noTranscoder{})
	si := b.GetOptimalVideoStream(o)
	if si == nil {
		t.Fatal("no stream info")
	}
	if c.playMethod != "" && si.PlayMethod != c.playMethod {
		t.Fatalf("PlayMethod = %s, want %s (reasons %v)", si.PlayMethod, c.playMethod, si.TranscodeReasons)
	}
	if si.TranscodeReasons != c.why {
		t.Fatalf("TranscodeReasons = [%v], want [%v]", si.TranscodeReasons, c.why)
	}
	protocol := c.protocol
	if protocol == "" {
		protocol = "HLS.ts"
	}
	tv, ta := si.TargetVideoStream(), si.TargetAudioStream()
	var ms *model.MediaSourceInfo
	for _, m := range o.MediaSources {
		if m.Id == si.MediaSourceID() {
			ms = m
		}
	}
	if ms == nil {
		t.Fatal("media source not found")
	}
	idx := audioIndexInput
	if idx == nil {
		idx = ms.DefaultAudioStreamIndex
	}
	_ = ms.GetDefaultAudioStream(idx)
	filename, ext := parseURI(si)
	codecOf := func(s *model.MediaStream) string {
		if s == nil {
			return ""
		}
		return s.Codec
	}
	switch c.playMethod {
	case model.PlayDirectPlay:
		if !contains(strings.Split(ms.Container, ","), ext) {
			t.Fatalf("extension %q not in %q", ext, ms.Container)
		}
		if tv != nil && tv.Codec != "" {
			if tvc := si.TargetVideoCodec(); len(tvc) != 1 || tvc[0] != tv.Codec {
				t.Fatalf("TargetVideoCodec %v", tvc)
			}
		}
		if ta != nil && ta.Codec != "" {
			if tac := si.TargetAudioCodec(); len(tac) != 1 || tac[0] != ta.Codec {
				t.Fatalf("TargetAudioCodec %v", tac)
			}
		}
		if c.mode == "DirectStream" && si.Container != ext {
			t.Fatalf("container %q != extension %q", si.Container, ext)
		}
	case model.PlayTranscode:
		if si.Container == "" || len(si.VideoCodecs) == 0 || len(si.AudioCodecs) == 0 {
			t.Fatalf("container %q video %v audio %v", si.Container, si.VideoCodecs, si.AudioCodecs)
		}
		switch protocol {
		case "http":
			if si.Container != ext || filename != "stream" || si.SubProtocol != model.StreamProtocolHTTP {
				t.Fatalf("http: container %q ext %q file %q proto %s", si.Container, ext, filename, si.SubProtocol)
			}
		case "HLS.mp4":
			if si.Container != "mp4" || ext != "m3u8" || filename != "master" || si.SubProtocol != model.StreamProtocolHLS {
				t.Fatalf("HLS.mp4: container %q ext %q file %q proto %s", si.Container, ext, filename, si.SubProtocol)
			}
		default:
			if si.Container != "ts" || ext != "m3u8" || filename != "master" || si.SubProtocol != model.StreamProtocolHLS {
				t.Fatalf("HLS.ts: container %q ext %q file %q proto %s", si.Container, ext, filename, si.SubProtocol)
			}
		}
		if c.mode == "Transcode" {
			if si.TranscodeReasons&(ContainerReasons|model.DirectPlayError|model.VideoRangeTypeNotSupported) == 0 {
				for _, s := range ms.MediaStreams {
					if s.Type == model.StreamVideo && contains(si.VideoCodecs, s.Codec) {
						t.Fatalf("video codec %s should be transcoded, got %v", s.Codec, si.VideoCodecs)
					}
				}
			}
			return
		}
		if tvc := si.TargetVideoCodec(); len(tvc) != 1 || tvc[0] != codecOf(tv) {
			t.Fatalf("TargetVideoCodec %v want %s", tvc, codecOf(tv))
		}
		if c.mode == "DirectStream" {
			if ta != nil && !ta.IsExternal {
				if c.why&model.AudioChannelsNotSupported == 0 {
					if contains(si.AudioCodecs, ta.Codec) {
						t.Fatalf("audio codec %s should not be in %v", ta.Codec, si.AudioCodecs)
					}
				} else if fmt.Sprint(deref(ta.Channels)) != fmt.Sprint(deref(si.TranscodingMaxAudioChannels)) {
					t.Fatalf("channels %d != %d", deref(ta.Channels), deref(si.TranscodingMaxAudioChannels))
				}
			}
		} else if c.mode == "Remux" {
			if len(si.AudioCodecs) != 1 || si.AudioCodecs[0] != codecOf(ta) {
				t.Fatalf("remux audio codecs %v want %s", si.AudioCodecs, codecOf(ta))
			}
		}
		if si.EstimateContentLength || si.TranscodeSeekInfo != model.SeekAuto {
			t.Fatal("EstimateContentLength/TranscodeSeekInfo")
		}
		wantProfile := ""
		if tv != nil {
			wantProfile = strings.ToLower(tv.Profile)
		}
		var profiles []string
		if p := si.TargetVideoProfile(); p != "" {
			for _, s := range strings.Split(p, ",") {
				profiles = append(profiles, strings.ToLower(s))
			}
		}
		if !contains(profiles, wantProfile) {
			t.Fatalf("TargetVideoProfile %v lacks %q", profiles, wantProfile)
		}
		if fmt.Sprint(ptrF(tv.Level)) != fmt.Sprint(ptrF(si.TargetVideoLevel())) {
			t.Fatalf("TargetVideoLevel %v want %v", ptrF(si.TargetVideoLevel()), ptrF(tv.Level))
		}
		if fmt.Sprint(deref(tv.BitDepth), tv.BitDepth == nil) != fmt.Sprint(deref(si.TargetVideoBitDepth()), si.TargetVideoBitDepth() == nil) {
			t.Fatalf("TargetVideoBitDepth")
		}
		if deref(si.VideoBitrate) < deref(tv.BitRate) {
			t.Fatalf("VideoBitrate %d < %d", deref(si.VideoBitrate), deref(tv.BitRate))
		}
		if c.why&model.AudioCodecNotSupported != 0 {
			if o.AudioStreamIndex != nil && *o.AudioStreamIndex >= 0 {
				if ta != nil && !ta.IsExternal && contains(si.AudioCodecs, ta.Codec) {
					t.Fatalf("audio codec %s in %v", ta.Codec, si.AudioCodecs)
				}
			} else if ta != nil {
				for _, s := range ms.MediaStreams {
					if s.Type != model.StreamAudio {
						continue
					}
					cand := s.Language == ta.Language
					if ta.IsDefault {
						cand = s.IsDefault
					}
					if cand && !s.IsExternal && contains(si.AudioCodecs, s.Codec) {
						t.Fatalf("candidate audio codec %s in %v", s.Codec, si.AudioCodecs)
					}
				}
			}
		}
	case "":
		if si.SubProtocol != model.StreamProtocolHTTP || filename != "stream" || si.EstimateContentLength || si.TranscodeSeekInfo != model.SeekAuto {
			t.Fatalf("null play method: proto %s file %s", si.SubProtocol, filename)
		}
	}
}

func ptrF(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func caseName(c sbCase) string { return c.device + "/" + c.source }

func TestBuildVideoItemSimple(t *testing.T) {
	for _, c := range casesBuildVideoItemSimple {
		t.Run(caseName(c), func(t *testing.T) { runCase(t, c, nil) })
	}
}

func TestBuildVideoItemWithFirstExplicitStream(t *testing.T) {
	for _, c := range casesBuildVideoItemWithFirstExplicitStream {
		t.Run(caseName(c), func(t *testing.T) {
			var want, wantSub *int
			runCase(t, c, func(o *MediaOptions) {
				o.AudioStreamIndex = intp(1)
				o.SubtitleStreamIndex = intp(len(o.MediaSources[0].MediaStreams) - 1)
				want, wantSub = o.AudioStreamIndex, o.SubtitleStreamIndex
			})
			checkIndexes(t, c, want, wantSub)
		})
	}
}

func TestBuildVideoItemWithDirectPlayExplicitStreams(t *testing.T) {
	for _, c := range casesBuildVideoItemWithDirectPlayExplicitStreams {
		t.Run(caseName(c), func(t *testing.T) {
			var want, wantSub *int
			runCase(t, c, func(o *MediaOptions) {
				if n := len(o.MediaSources[0].MediaStreams); n > 0 {
					o.AudioStreamIndex = intp(n - 2)
					o.SubtitleStreamIndex = intp(n - 1)
				}
				want, wantSub = o.AudioStreamIndex, o.SubtitleStreamIndex
			})
			checkIndexes(t, c, want, wantSub)
		})
	}
}

// checkIndexes re-runs the builder and asserts the chosen indexes
// (Assert.Equal(streamInfo?.AudioStreamIndex, options.AudioStreamIndex)).
func checkIndexes(t *testing.T, c sbCase, wantAudio, wantSub *int) {
	o := mediaOptions(t, c.device, c.source)
	o.AudioStreamIndex, o.SubtitleStreamIndex = wantAudio, wantSub
	si := NewStreamBuilder(noTranscoder{}).GetOptimalVideoStream(o)
	if fmt.Sprint(deref(si.AudioStreamIndex), si.AudioStreamIndex == nil) != fmt.Sprint(deref(wantAudio), wantAudio == nil) {
		t.Fatalf("AudioStreamIndex %v want %v", deref(si.AudioStreamIndex), deref(wantAudio))
	}
	if fmt.Sprint(deref(si.SubtitleStreamIndex), si.SubtitleStreamIndex == nil) != fmt.Sprint(deref(wantSub), wantSub == nil) {
		t.Fatalf("SubtitleStreamIndex %v want %v", deref(si.SubtitleStreamIndex), deref(wantSub))
	}
}
