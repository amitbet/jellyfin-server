// Port of MediaBrowser.Model/Dlna/StreamBuilder.cs, MediaOptions.cs and
// ResolutionNormalizer.cs.
package dlna

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/amitbet/jellyfin-server/server/model"
)

// TranscoderSupport is MediaBrowser.Model/Dlna/ITranscoderSupport.cs.
type TranscoderSupport interface {
	CanEncodeToAudioCodec(codec string) bool
	CanEncodeToSubtitleCodec(codec string) bool
	CanExtractSubtitles(codec string) bool
}

// HostEncoder is the production TranscoderSupport: the codecs the host's
// TranscodeBody can produce (MediaEncoder answers from ffmpeg -encoders;
// the host fixes the list to aac, mp3, opus, flac, ac3).
type HostEncoder struct{}

func (HostEncoder) CanEncodeToAudioCodec(codec string) bool {
	switch strings.ToLower(codec) {
	case "aac", "mp3", "opus", "flac", "ac3":
		return true
	}
	return false
}
func (HostEncoder) CanEncodeToSubtitleCodec(string) bool { return true }
func (HostEncoder) CanExtractSubtitles(string) bool      { return true }

// MediaOptions is MediaBrowser.Model/Dlna/MediaOptions.cs.
type MediaOptions struct {
	EnableDirectPlay                    bool
	EnableDirectStream                  bool
	ForceDirectPlay                     bool
	ForceDirectStream                   bool
	AllowAudioStreamCopy                bool
	AllowVideoStreamCopy                bool
	AlwaysBurnInSubtitleWhenTranscoding bool
	ItemID                              string
	MediaSources                        []*model.MediaSourceInfo
	Profile                             *model.DeviceProfile
	MediaSourceID                       string
	DeviceID                            string
	MaxAudioChannels                    *int
	MaxBitrate                          *int
	Context                             model.EncodingContext
	AudioTranscodingBitrate             *int
	AudioStreamIndex                    *int
	SubtitleStreamIndex                 *int
}

// NewMediaOptions returns the C# defaults.
func NewMediaOptions() *MediaOptions {
	return &MediaOptions{Context: model.ContextStreaming, EnableDirectPlay: true, EnableDirectStream: true}
}

// GetMaxBitrate is MediaOptions.GetMaxBitrate.
func (o *MediaOptions) GetMaxBitrate(isAudio bool) *int {
	if o.MaxBitrate != nil {
		return o.MaxBitrate
	}
	if o.Profile == nil {
		return nil
	}
	if o.Context == model.ContextStatic {
		if isAudio && o.Profile.MaxStaticMusicBitrate != nil {
			return o.Profile.MaxStaticMusicBitrate
		}
		return o.Profile.MaxStaticBitrate
	}
	return o.Profile.MaxStreamingBitrate
}

func maxBitrateValue(p *int) int64 {
	if p == nil {
		return 0
	}
	return int64(*p)
}

// Reason groups (StreamBuilder aliases).
const (
	ContainerReasons    = model.ContainerNotSupported | model.ContainerBitrateExceedsLimit
	AudioCodecReasons   = model.AudioBitrateNotSupported | model.AudioChannelsNotSupported | model.AudioProfileNotSupported | model.AudioSampleRateNotSupported | model.SecondaryAudioNotSupported | model.AudioBitDepthNotSupported | model.AudioIsExternal
	AudioReasons        = model.AudioCodecNotSupported | AudioCodecReasons
	VideoCodecReasons   = model.VideoResolutionNotSupported | model.AnamorphicVideoNotSupported | model.InterlacedVideoNotSupported | model.VideoBitDepthNotSupported | model.VideoBitrateNotSupported | model.VideoFramerateNotSupported | model.VideoLevelNotSupported | model.RefFramesNotSupported | model.VideoRangeTypeNotSupported | model.VideoProfileNotSupported
	VideoReasons        = model.VideoCodecNotSupported | VideoCodecReasons
	DirectStreamReasons = AudioReasons | model.ContainerNotSupported | model.VideoCodecTagNotSupported
)

var (
	supportedHlsVideoCodecs    = []string{"h264", "hevc", "vp9", "av1"}
	supportedHlsAudioCodecsTs  = []string{"aac", "ac3", "eac3", "mp3"}
	supportedHlsAudioCodecsMp4 = []string{"aac", "ac3", "eac3", "mp3", "alac", "flac", "opus", "dts", "truehd"}
)

// contains is the case-sensitive Array/Enumerable.Contains.
func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// StreamBuilder is MediaBrowser.Model/Dlna/StreamBuilder.cs.
type StreamBuilder struct {
	Transcoder TranscoderSupport
}

// NewStreamBuilder creates a builder (nil transcoder = HostEncoder).
func NewStreamBuilder(t TranscoderSupport) *StreamBuilder {
	if t == nil {
		t = HostEncoder{}
	}
	return &StreamBuilder{Transcoder: t}
}

func intp(v int) *int { return &v }

// GetOptimalAudioStream is StreamBuilder.GetOptimalAudioStream(MediaOptions).
func (b *StreamBuilder) GetOptimalAudioStream(o *MediaOptions) *StreamInfo {
	var streams []*StreamInfo
	for _, ms := range o.MediaSources {
		if !(o.MediaSourceID == "" || strings.EqualFold(ms.Id, o.MediaSourceID)) {
			continue
		}
		if si := b.getOptimalAudioStream(ms, o); si != nil {
			si.DeviceID = o.DeviceID
			si.DeviceProfileID = o.Profile.Id
			streams = append(streams, si)
		}
	}
	return getOptimalStream(streams, maxBitrateValue(o.GetMaxBitrate(true)))
}

func (b *StreamBuilder) getOptimalAudioStream(item *model.MediaSourceInfo, o *MediaOptions) *StreamInfo {
	pi := newStreamInfo()
	pi.ItemID, pi.MediaType, pi.MediaSource, pi.RunTimeTicks, pi.Context, pi.DeviceProfile =
		o.ItemID, model.DlnaAudio, item, item.RunTimeTicks, o.Context, o.Profile
	if o.ForceDirectPlay {
		pi.PlayMethod = model.PlayDirectPlay
		pi.Container = NormalizeMediaSourceFormatIntoSingleContainer(item.Container, o.Profile, model.DlnaAudio, nil)
		return pi
	}
	if o.ForceDirectStream {
		pi.PlayMethod = model.PlayDirectStream
		pi.Container = NormalizeMediaSourceFormatIntoSingleContainer(item.Container, o.Profile, model.DlnaAudio, nil)
		return pi
	}
	audioStream := item.GetDefaultAudioStream(nil)
	if audioStream == nil {
		// C# throws ArgumentNullException; there is nothing to play.
		return nil
	}
	dpProfile, dpMethod, reasons := b.getAudioDirectPlayProfile(item, audioStream, o)
	if dpMethod == model.PlayDirectPlay {
		fail := b.getCompatibilityAudioCodec(o, item, item.Container, audioStream, "", false, false)
		reasons |= fail
		if fail == 0 {
			pi.PlayMethod = dpMethod
			pi.Container = NormalizeMediaSourceFormatIntoSingleContainer(item.Container, o.Profile, model.DlnaAudio, dpProfile)
			return pi
		}
	}
	if dpMethod == model.PlayDirectStream {
		remux := "ts"
		if item.TranscodingContainerSet {
			remux = item.TranscodingContainer
		}
		if dpProfile != nil && (strings.EqualFold(dpProfile.Container, "ts") || strings.EqualFold(dpProfile.Container, "mp4")) {
			remux = dpProfile.Container
		}
		supported := true
		if item.TranscodingSubProtocol == model.StreamProtocolHLS {
			codec := ""
			if dpProfile != nil {
				codec = dpProfile.AudioCodec
				if codec == "" {
					codec = dpProfile.Container
				}
			}
			if strings.EqualFold(remux, "mp4") {
				supported = contains(supportedHlsAudioCodecsMp4, codec)
			} else {
				supported = contains(supportedHlsAudioCodecsTs, codec)
			}
		}
		if supported {
			pi.PlayMethod = dpMethod
			pi.Container = remux
			pi.TranscodeReasons = reasons
			pi.SubProtocol = item.TranscodingSubProtocol
			item.SetTranscodingContainer(remux)
			return pi
		}
		reasons |= model.AudioCodecNotSupported
		pi.TranscodeReasons = reasons
	}
	var tp *model.TranscodingProfile
	for i := range o.Profile.TranscodingProfiles {
		p := &o.Profile.TranscodingProfiles[i]
		// C# `tcProfile.AudioCodec ?? tcProfile.Container`. AudioCodec is
		// never null after deserialization, but "" stands for a missing
		// value here, so fall back to the container like the intent.
		codec := p.AudioCodec
		if codec == "" {
			codec = p.Container
		}
		if p.Type == pi.MediaType && p.Context == o.Context && b.Transcoder.CanEncodeToAudioCodec(codec) {
			tp = p
			break
		}
	}
	if tp != nil {
		if !item.SupportsTranscoding {
			return nil
		}
		setStreamInfoOptionsFromTranscodingProfile(item, pi, tp)
		conds := getProfileConditionsForAudio(o.Profile.CodecProfiles, tp.Container, tp.AudioCodec, audioStream.Channels, audioStream.BitRate, audioStream.SampleRate, audioStream.BitDepth, false)
		b.applyTranscodingConditions(pi, conds, "", true, true)
		pi.GlobalMaxAudioChannels = o.MaxAudioChannels
		configured := o.GetMaxBitrate(true)
		var tb int64 = 128000
		switch {
		case o.AudioTranscodingBitrate != nil:
			tb = int64(*o.AudioTranscodingBitrate)
		case o.Context == model.ContextStreaming && o.Profile.MusicStreamingTranscodingBitrate != nil:
			tb = int64(*o.Profile.MusicStreamingTranscodingBitrate)
		case configured != nil:
			tb = int64(*configured)
		}
		if configured != nil && int64(*configured) < tb {
			tb = int64(*configured)
		}
		lb := tb
		if pi.AudioBitrate != nil && int64(*pi.AudioBitrate) < lb {
			lb = int64(*pi.AudioBitrate)
		}
		if lb > math.MaxInt32 {
			lb = math.MaxInt32
		}
		pi.AudioBitrate = intp(int(lb))
		if len(pi.AudioCodecs) == 0 && strings.TrimSpace(tp.AudioCodec) != "" {
			pi.AudioCodecs = []string{tp.AudioCodec}
		}
	}
	pi.TranscodeReasons = reasons
	return pi
}

// GetOptimalVideoStream is StreamBuilder.GetOptimalVideoStream(MediaOptions).
func (b *StreamBuilder) GetOptimalVideoStream(o *MediaOptions) *StreamInfo {
	var streams []*StreamInfo
	for _, ms := range o.MediaSources {
		if o.MediaSourceID != "" && !strings.EqualFold(ms.Id, o.MediaSourceID) {
			continue
		}
		if si := b.buildVideoItem(ms, o); si != nil {
			streams = append(streams, si)
		}
	}
	for _, s := range streams {
		s.DeviceID = o.DeviceID
		s.DeviceProfileID = o.Profile.Id
	}
	return getOptimalStream(streams, maxBitrateValue(o.GetMaxBitrate(false)))
}

func getOptimalStream(streams []*StreamInfo, maxBitrate int64) *StreamInfo {
	if len(streams) == 0 {
		return nil
	}
	type keyed struct {
		s    *StreamInfo
		k    [4]int64
		orig int
	}
	ks := make([]keyed, len(streams))
	for i, s := range streams {
		var k [4]int64
		isFile := s.MediaSource != nil && s.MediaSource.Protocol == model.ProtocolFile
		if !(s.PlayMethod == model.PlayDirectPlay && isFile) {
			k[0] = 1
		}
		if s.PlayMethod != model.PlayDirectStream && s.PlayMethod != model.PlayDirectPlay {
			k[1] = 1
		}
		if !isFile {
			k[2] = 1
		}
		if maxBitrate > 0 && s.MediaSource != nil && s.MediaSource.Bitrate != nil {
			d := int64(*s.MediaSource.Bitrate) - maxBitrate
			if d < 0 {
				d = -d
			}
			k[3] = d
		}
		ks[i] = keyed{s, k, i}
	}
	sort.SliceStable(ks, func(i, j int) bool {
		for n := 0; n < 4; n++ {
			if ks[i].k[n] != ks[j].k[n] {
				return ks[i].k[n] < ks[j].k[n]
			}
		}
		return ks[i].orig < ks[j].orig
	})
	return ks[0].s
}

func getTranscodeReasonForFailedCondition(c *model.ProfileCondition) model.TranscodeReason {
	switch c.Property {
	case model.PropAudioBitrate:
		return model.AudioBitrateNotSupported
	case model.PropAudioChannels:
		return model.AudioChannelsNotSupported
	case model.PropAudioProfile:
		return model.AudioProfileNotSupported
	case model.PropAudioSampleRate:
		return model.AudioSampleRateNotSupported
	case model.PropHeight, model.PropWidth:
		return model.VideoResolutionNotSupported
	case model.PropIsAnamorphic:
		return model.AnamorphicVideoNotSupported
	case model.PropIsInterlaced:
		return model.InterlacedVideoNotSupported
	case model.PropIsSecondaryAudio:
		return model.SecondaryAudioNotSupported
	case model.PropNumStreams:
		return model.StreamCountExceedsLimit
	case model.PropRefFrames:
		return model.RefFramesNotSupported
	case model.PropVideoBitDepth:
		return model.VideoBitDepthNotSupported
	case model.PropAudioBitDepth:
		return model.AudioBitDepthNotSupported
	case model.PropVideoBitrate:
		return model.VideoBitrateNotSupported
	case model.PropVideoCodecTag:
		return model.VideoCodecTagNotSupported
	case model.PropVideoFramerate:
		return model.VideoFramerateNotSupported
	case model.PropVideoLevel:
		return model.VideoLevelNotSupported
	case model.PropVideoProfile:
		return model.VideoProfileNotSupported
	case model.PropVideoRangeType:
		return model.VideoRangeTypeNotSupported
	}
	return 0
}

// NormalizeMediaSourceFormatIntoSingleContainer picks the first container
// of a "mov,mp4,m4a" list that a direct play profile supports.
func NormalizeMediaSourceFormatIntoSingleContainer(input string, profile *model.DeviceProfile, t model.DlnaProfileType, playProfile *model.DirectPlayProfile) string {
	if profile == nil || input == "" || !strings.Contains(input, ",") {
		return input
	}
	profiles := profile.DirectPlayProfiles
	if playProfile != nil {
		profiles = []model.DirectPlayProfile{*playProfile}
	}
	for _, f := range Split(input) {
		for i := range profiles {
			if profiles[i].Type != t {
				continue
			}
			if SupportsContainer(&profiles[i], f) {
				return f
			}
		}
	}
	return input
}

func (b *StreamBuilder) getAudioDirectPlayProfile(item *model.MediaSourceInfo, audio *model.MediaStream, o *MediaOptions) (*model.DirectPlayProfile, model.PlayMethod, model.TranscodeReason) {
	var dp *model.DirectPlayProfile
	for i := range o.Profile.DirectPlayProfiles {
		p := &o.Profile.DirectPlayProfiles[i]
		if p.Type == model.DlnaAudio && isAudioDirectPlaySupported(p, item, audio) {
			dp = p
			break
		}
	}
	var reasons model.TranscodeReason
	if dp == nil {
		for i := range o.Profile.DirectPlayProfiles {
			p := &o.Profile.DirectPlayProfiles[i]
			if p.Type == model.DlnaAudio && isAudioDirectStreamSupported(p, item, audio) {
				dp = p
				break
			}
		}
		if dp == nil {
			return nil, "", getTranscodeReasonsFromDirectPlayProfile(item, nil, audio, o.Profile.DirectPlayProfiles)
		}
		reasons |= model.ContainerNotSupported
	}
	maxBr := maxBitrateValue(o.GetMaxBitrate(true))
	if item.SupportsDirectPlay && reasons == 0 {
		if !isBitrateLimitExceeded(item, maxBr) {
			if o.EnableDirectPlay {
				return dp, model.PlayDirectPlay, 0
			}
		} else {
			reasons |= model.ContainerBitrateExceedsLimit
		}
	}
	if item.SupportsDirectStream {
		if !isBitrateLimitExceeded(item, maxBr) {
			if reasons == model.ContainerNotSupported {
				return dp, model.PlayDirectStream, reasons
			}
		} else {
			reasons |= model.ContainerBitrateExceedsLimit
		}
	}
	return dp, "", reasons
}

func getTranscodeReasonsFromDirectPlayProfile(item *model.MediaSourceInfo, video, audio *model.MediaStream, profiles []model.DirectPlayProfile) model.TranscodeReason {
	mt := model.DlnaVideo
	if video == nil {
		mt = model.DlnaAudio
	}
	containerOK, audioOK, videoOK := false, false, false
	for i := range profiles {
		p := &profiles[i]
		if p.Type == mt && SupportsContainer(p, item.Container) {
			containerOK = true
			videoOK = video == nil || SupportsVideoCodec(p, video.Codec)
			audioOK = audio == nil || SupportsAudioCodec(p, audio.Codec)
			if videoOK && audioOK {
				break
			}
		}
	}
	var r model.TranscodeReason
	if !containerOK {
		r |= model.ContainerNotSupported
	}
	if !videoOK {
		r |= model.VideoCodecNotSupported
	}
	if !audioOK {
		r |= model.AudioCodecNotSupported
	}
	return r
}

func getDefaultSubtitleStreamIndex(item *model.MediaSourceInfo, profiles []model.SubtitleProfile) *int {
	highest := -1
	for _, s := range item.MediaStreams {
		if s.Type == model.StreamSubtitle && s.Score != nil && *s.Score > highest {
			highest = *s.Score
		}
	}
	var top []*model.MediaStream
	for _, s := range item.MediaStreams {
		if s.Type == model.StreamSubtitle && s.Score != nil && *s.Score == highest {
			top = append(top, s)
		}
	}
	if len(top) > 1 {
		for _, s := range top {
			for _, p := range profiles {
				if p.Method == model.SubtitleExternal && strings.EqualFold(p.Format, s.Codec) {
					return intp(s.Index)
				}
			}
		}
	}
	return item.DefaultSubtitleStreamIndex
}

func setStreamInfoOptionsFromTranscodingProfile(item *model.MediaSourceInfo, pi *StreamInfo, tp *model.TranscodingProfile) {
	item.SetTranscodingContainer(tp.Container)
	item.TranscodingSubProtocol = tp.Protocol
	if pi.PlayMethod == model.PlayTranscode {
		pi.Container = tp.Container
		pi.SubProtocol = tp.Protocol
	}
	pi.TranscodeSeekInfo = tp.TranscodeSeekInfo
	if n, ok := parseInt(tp.MaxAudioChannels); ok {
		pi.TranscodingMaxAudioChannels = intp(n)
	}
	pi.EstimateContentLength = tp.EstimateContentLength
	pi.CopyTimestamps = tp.CopyTimestamps
	pi.EnableSubtitlesInManifest = tp.EnableSubtitlesInManifest
	pi.EnableMpegtsM2TsMode = tp.EnableMpegtsM2TsMode
	pi.BreakOnNonKeyFrames = tp.BreakOnNonKeyFrames
	pi.EnableAudioVbrEncoding = tp.EnableAudioVbrEncoding
	if tp.MinSegments > 0 {
		pi.MinSegments = intp(tp.MinSegments)
	}
	if tp.SegmentLength > 0 {
		pi.SegmentLength = intp(tp.SegmentLength)
	}
}

func setStreamInfoOptionsFromDirectPlayProfile(o *MediaOptions, item *model.MediaSourceInfo, pi *StreamInfo, dp *model.DirectPlayProfile) {
	c := NormalizeMediaSourceFormatIntoSingleContainer(item.Container, o.Profile, model.DlnaVideo, dp)
	item.SetTranscodingContainer(c)
	item.TranscodingSubProtocol = model.StreamProtocolHTTP
	pi.Container = c
	pi.SubProtocol = model.StreamProtocolHTTP
	vc := ""
	if vs := item.VideoStream(); vs != nil {
		vc = vs.Codec
	}
	pi.VideoCodecs = []string{vc}
	ac := ""
	if dp != nil {
		ac = dp.AudioCodec
	}
	pi.AudioCodecs = Split(ac)
}

func (b *StreamBuilder) buildVideoItem(item *model.MediaSourceInfo, o *MediaOptions) *StreamInfo {
	pi := newStreamInfo()
	pi.ItemID, pi.MediaType, pi.MediaSource, pi.RunTimeTicks, pi.Context, pi.DeviceProfile =
		o.ItemID, model.DlnaVideo, item, item.RunTimeTicks, o.Context, o.Profile
	if o.SubtitleStreamIndex != nil {
		pi.SubtitleStreamIndex = o.SubtitleStreamIndex
	} else {
		pi.SubtitleStreamIndex = getDefaultSubtitleStreamIndex(item, o.Profile.SubtitleProfiles)
	}
	pi.AlwaysBurnInSubtitleWhenTranscoding = o.AlwaysBurnInSubtitleWhenTranscoding

	var subtitleStream *model.MediaStream
	if pi.SubtitleStreamIndex != nil {
		subtitleStream = item.GetMediaStream(model.StreamSubtitle, *pi.SubtitleStreamIndex)
	}
	idx := o.AudioStreamIndex
	if idx == nil {
		idx = item.DefaultAudioStreamIndex
	}
	audioStream := item.GetDefaultAudioStream(idx)
	if audioStream != nil {
		pi.AudioStreamIndex = intp(audioStream.Index)
	}

	var candidates []*model.MediaStream
	if audioStream != nil {
		candidates = []*model.MediaStream{audioStream}
	}
	src := item.DefaultAudioIndexSource
	audioStreams := func(f func(*model.MediaStream) bool) []*model.MediaStream {
		out := []*model.MediaStream{}
		for _, s := range item.MediaStreams {
			if s.Type == model.StreamAudio && f(s) {
				out = append(out, s)
			}
		}
		return out
	}
	if src&model.AudioIndexUser == 0 && (o.AudioStreamIndex == nil || *o.AudioStreamIndex < 0) {
		if src == model.AudioIndexNone && audioStream != nil {
			candidates = audioStreams(func(*model.MediaStream) bool { return true })
			if audioStream.IsDefault {
				candidates = audioStreams(func(s *model.MediaStream) bool { return s.IsDefault })
			}
		}
		if src&model.AudioIndexLanguage != 0 {
			lang := ""
			if audioStream != nil {
				lang = audioStream.Language
			}
			candidates = audioStreams(func(s *model.MediaStream) bool { return s.Language == lang })
			if src&model.AudioIndexDefault != 0 {
				var def []*model.MediaStream
				for _, s := range candidates {
					if s.IsDefault {
						def = append(def, s)
					}
				}
				if len(def) > 0 {
					candidates = def
				} else {
					candidates = audioStreams(func(s *model.MediaStream) bool { return s.IsDefault })
				}
			}
		} else if src&model.AudioIndexDefault != 0 {
			candidates = audioStreams(func(s *model.MediaStream) bool { return s.IsDefault })
		}
	}

	videoStream := item.VideoStream()
	exceeded := isBitrateLimitExceeded(item, maxBitrateValue(o.GetMaxBitrate(false)))
	eligibleDP := o.EnableDirectPlay && (o.ForceDirectPlay || !exceeded)
	eligibleDS := o.EnableDirectStream && (o.ForceDirectStream || !exceeded)
	var reasons model.TranscodeReason
	if item.VideoType != nil && (*item.VideoType == model.VideoTypeDvd || *item.VideoType == model.VideoTypeBluRay) {
		eligibleDP = false
	}
	if exceeded {
		reasons = model.ContainerBitrateExceedsLimit
	}

	var dpProfile *model.DirectPlayProfile
	if eligibleDP || eligibleDS {
		r := b.getVideoDirectPlayProfile(o, item, videoStream, audioStream, candidates, subtitleStream, eligibleDP, eligibleDS)
		reasons |= r.reasons
		if r.method != "" {
			dpProfile = r.profile
			pi.PlayMethod = r.method
			pi.Container = NormalizeMediaSourceFormatIntoSingleContainer(item.Container, o.Profile, model.DlnaVideo, dpProfile)
			pi.VideoCodecs = []string{}
			if videoStream != nil {
				pi.VideoCodecs = []string{videoStream.Codec}
			}
			if r.method == model.PlayDirectPlay {
				pi.SubProtocol = model.StreamProtocolHTTP
				ai := r.audioIndex
				if ai == nil && audioStream != nil {
					ai = intp(audioStream.Index)
				}
				if ai != nil {
					pi.AudioStreamIndex = ai
					pi.AudioCodecs = []string{}
					if as := item.GetMediaStream(model.StreamAudio, *ai); as != nil {
						pi.AudioCodecs = []string{as.Codec}
					}
				}
			} else if r.method == model.PlayDirectStream {
				pi.AudioStreamIndex = nil
				if audioStream != nil {
					pi.AudioStreamIndex = intp(audioStream.Index)
					ac := ""
					if dpProfile != nil {
						ac = dpProfile.AudioCodec
					}
					pi.AudioCodecs = Split(ac)
				}
				setStreamInfoOptionsFromDirectPlayProfile(o, item, pi, dpProfile)
				var c, vc, ac string
				if dpProfile != nil {
					c, vc, ac = dpProfile.Container, dpProfile.VideoCodec, dpProfile.AudioCodec
				}
				b.buildStreamVideoItem(pi, o, item, videoStream, audioStream, candidates, c, vc, ac)
			}
			if subtitleStream != nil {
				c := ""
				if dpProfile != nil {
					c = dpProfile.Container
				}
				sp := GetSubtitleProfile(item, subtitleStream, o.Profile.SubtitleProfiles, r.method, b.Transcoder, c, nil)
				pi.SubtitleDeliveryMethod = sp.Method
				pi.SubtitleFormat = sp.Format
			}
		}
	}
	pi.TranscodeReasons = reasons

	if pi.PlayMethod != model.PlayDirectStream && pi.PlayMethod != model.PlayDirectPlay {
		tp, method := b.getVideoTranscodeProfile(item, o, videoStream, audioStream, pi)
		if tp != nil && method != "" {
			setStreamInfoOptionsFromTranscodingProfile(item, pi, tp)
			b.buildStreamVideoItem(pi, o, item, videoStream, audioStream, candidates, tp.Container, tp.VideoCodec, tp.AudioCodec)
			pi.PlayMethod = model.PlayTranscode
			if subtitleStream != nil {
				proto := tp.Protocol
				sp := GetSubtitleProfile(item, subtitleStream, o.Profile.SubtitleProfiles, model.PlayTranscode, b.Transcoder, tp.Container, &proto)
				pi.SubtitleDeliveryMethod = sp.Method
				pi.SubtitleFormat = sp.Format
				pi.SubtitleCodecs = []string{sp.Format}
			}
			if pi.TranscodeReasons&(VideoReasons|model.ContainerBitrateExceedsLimit) != 0 {
				b.applyTranscodingConditions(pi, condPtrs(tp.Conditions), "", true, true)
			}
		}
	}
	item.Container = NormalizeMediaSourceFormatIntoSingleContainer(item.Container, o.Profile, model.DlnaVideo, dpProfile)
	return pi
}

func (b *StreamBuilder) getVideoTranscodeProfile(item *model.MediaSourceInfo, o *MediaOptions, video, audio *model.MediaStream, pi *StreamInfo) (*model.TranscodingProfile, model.PlayMethod) {
	ms := pi.MediaSource
	if !(item.SupportsTranscoding || item.SupportsDirectStream) {
		return nil, ""
	}
	type analyzed struct {
		p           *model.TranscodingProfile
		method      model.PlayMethod
		rankV, rank int
		order       int
	}
	var list []analyzed
	for i := range o.Profile.TranscodingProfiles {
		tp := &o.Profile.TranscodingProfiles[i]
		if tp.Type != pi.MediaType || tp.Context != o.Context {
			continue
		}
		if item.UseMostCompatibleTranscodingProfile && !strings.EqualFold(tp.Container, "ts") {
			continue
		}
		rv, ra := 3, 3
		if video != nil && o.AllowVideoStreamCopy && ContainsContainer(tp.VideoCodec, video.Codec) {
			if b.getCompatibilityVideoCodec(o, ms, tp.Container, video) == 0 {
				rv = 1
			} else {
				rv = 2
			}
		}
		if audio != nil && o.AllowAudioStreamCopy {
			for _, tac := range Split(tp.AudioCodec) {
				fail := b.getCompatibilityAudioCodec(o, ms, tp.Container, audio, tac, true, false)
				r := 3
				if fail == 0 {
					if strings.EqualFold(tac, audio.Codec) {
						r = 1
					} else {
						r = 2
					}
				}
				if r < ra {
					ra = r
				}
				if ra == 1 {
					break
				}
			}
		}
		m := model.PlayTranscode
		if rv == 1 {
			m = model.PlayDirectStream
		}
		list = append(list, analyzed{tp, m, rv, ra, len(list)})
	}
	if len(list) == 0 {
		return nil, ""
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].rankV != list[j].rankV {
			return list[i].rankV < list[j].rankV
		}
		return list[i].rank < list[j].rank
	})
	return list[0].p, list[0].method
}

func videoInput(ms *model.MediaSourceInfo, v *model.MediaStream) *VideoConditionInput {
	in := &VideoConditionInput{NumStreams: len(ms.MediaStreams),
		NumAudioStreams: ms.GetStreamCount(model.StreamAudio), NumVideoStreams: ms.GetStreamCount(model.StreamVideo)}
	if v == nil {
		ts := model.TimestampNone
		in.Timestamp = &ts
		f := 0.0
		in.Framerate = &f
		return in
	}
	in.Width, in.Height, in.BitDepth, in.Bitrate = v.Width, v.Height, v.BitDepth, v.BitRate
	in.Level, in.Profile = v.Level, v.Profile
	rt := v.VideoRangeType()
	in.RangeType = &rt
	f := 0.0
	if r := v.ReferenceFrameRate(); r != nil {
		f = float64(*r)
	}
	in.Framerate = &f
	in.IsAnamorphic = v.IsAnamorphic
	il := v.IsInterlaced
	in.IsInterlaced = &il
	in.CodecTag, in.IsAvc = v.CodecTag, v.IsAVC
	in.Timestamp = ms.Timestamp
	in.PacketLength, in.RefFrames = v.PacketLength, v.RefFrames
	return in
}

func (b *StreamBuilder) buildStreamVideoItem(pi *StreamInfo, o *MediaOptions, item *model.MediaSourceInfo, video, audio *model.MediaStream, candidates []*model.MediaStream, container, videoCodec, audioCodec string) {
	videoCodecs := Split(videoCodec)
	if len(videoCodecs) == 0 && video != nil {
		videoCodecs = append(videoCodecs, video.Codec)
	}
	if pi.SubProtocol == model.StreamProtocolHLS {
		var f []string
		for _, c := range videoCodecs {
			if contains(supportedHlsVideoCodecs, c) {
				f = append(f, c)
			}
		}
		videoCodecs = f
	}
	if videoCodecs == nil {
		videoCodecs = []string{}
	}
	pi.VideoCodecs = videoCodecs

	pi.MaxFramerate = nil
	qualifier := ""
	if video != nil {
		pi.MaxFramerate = video.ReferenceFrameRate()
		qualifier = video.Codec
		if video.Level != nil {
			pi.SetOption(qualifier, "level", strconv.FormatFloat(*video.Level, 'g', -1, 64))
		}
		if video.BitDepth != nil {
			pi.SetOption(qualifier, "videobitdepth", strconv.Itoa(*video.BitDepth))
		}
		if video.Profile != "" {
			pi.SetOption(qualifier, "profile", strings.ToLower(video.Profile))
		}
	}

	audioCodecs := Split(audioCodec)
	if len(audioCodecs) == 0 && audio != nil {
		audioCodecs = append(audioCodecs, audio.Codec)
	}
	if pi.SubProtocol == model.StreamProtocolHLS {
		allowed := supportedHlsAudioCodecsTs
		if strings.EqualFold(pi.Container, "mp4") {
			allowed = supportedHlsAudioCodecsMp4
		}
		f := []string{}
		for _, c := range audioCodecs {
			if contains(allowed, c) {
				f = append(f, c)
			}
		}
		audioCodecs = f
	}

	var withCodec *model.MediaStream
	for _, s := range candidates {
		if ContainsContainerList(audioCodecs, false, s.Codec) {
			withCodec = s
			break
		}
	}
	maxCh := math.MaxInt32
	if pi.TranscodingMaxAudioChannels != nil {
		maxCh = *pi.TranscodingMaxAudioChannels
	}
	channelsExceed := withCodec != nil && withCodec.Channels != nil && *withCodec.Channels > maxCh
	var directFail model.TranscodeReason
	if withCodec != nil {
		directFail = b.getCompatibilityAudioCodec(o, item, container, withCodec, "", true, false)
	}
	pi.TranscodeReasons |= directFail
	satisfied := withCodec != nil && !channelsExceed && directFail == 0
	satisfied = satisfied && !pi.TranscodeReasons.Has(model.ContainerBitrateExceedsLimit)
	var direct *model.MediaStream
	if satisfied {
		direct = withCodec
	}
	if channelsExceed && pi.TargetAudioStream() != nil {
		pi.TranscodeReasons |= model.AudioChannelsNotSupported
		pi.TargetAudioStream().Channels = pi.TranscodingMaxAudioChannels
	}
	pi.AudioCodecs = audioCodecs
	if direct != nil {
		audio = direct
		pi.AudioStreamIndex = intp(audio.Index)
		pi.AudioCodecs = []string{audio.Codec}
		pi.AudioSampleRate = audio.SampleRate
		ch := ""
		if audio.Channels != nil {
			ch = strconv.Itoa(*audio.Channels)
		}
		pi.SetOption(qualifier, "audiochannels", ch)
		if audio.Profile != "" {
			pi.SetOption(audio.Codec, "profile", strings.ToLower(audio.Profile))
		}
		if audio.Level != nil && *audio.Level != 0 {
			pi.SetOption(audio.Codec, "level", strconv.FormatFloat(*audio.Level, 'g', -1, 64))
		}
	}

	useSub := pi.SubProtocol == model.StreamProtocolHLS
	vin := videoInput(item, video)
	if video == nil {
		ts := model.TimestampNone
		vin.Timestamp = &ts
	}
	var applied []*model.CodecProfile
	for i := range o.Profile.CodecProfiles {
		cp := &o.Profile.CodecProfiles[i]
		if cp.Type != model.CodecVideo || !CodecProfileContainsAnyCodecs(cp, pi.VideoCodecs, container, useSub) {
			continue
		}
		ok := true
		for j := range cp.ApplyConditions {
			if !IsVideoConditionSatisfied(&cp.ApplyConditions[j], vin) {
				ok = false
				break
			}
		}
		if ok {
			applied = append(applied, cp)
		}
	}
	for i := len(applied) - 1; i >= 0; i-- {
		cp := applied[i]
		for _, tvc := range pi.VideoCodecs {
			if CodecProfileContainsAnyCodec(cp, tvc, container, useSub) {
				b.applyTranscodingConditions(pi, condPtrs(cp.Conditions), tvc, true, true)
			}
		}
	}

	if channelsExceed {
		pi.GlobalMaxAudioChannels = pi.TranscodingMaxAudioChannels
	} else {
		pi.GlobalMaxAudioChannels = o.MaxAudioChannels
	}
	ab := getAudioBitrate(maxBitrateValue(o.GetMaxBitrate(true)), pi.TargetAudioCodec(), audio, pi)
	if pi.AudioBitrate == nil || *pi.AudioBitrate > ab {
		pi.AudioBitrate = intp(ab)
	}

	var isSecondary *bool
	var inBitrate, channels, sampleRate, bitDepth *int
	profile := ""
	if audio != nil {
		isSecondary = item.IsSecondaryAudio(audio)
		inBitrate, channels, sampleRate, bitDepth, profile = audio.BitRate, audio.Channels, audio.SampleRate, audio.BitDepth, audio.Profile
	}
	var appliedA []*model.CodecProfile
	for i := range o.Profile.CodecProfiles {
		cp := &o.Profile.CodecProfiles[i]
		if cp.Type != model.CodecVideoAudio || !CodecProfileContainsAnyCodecs(cp, pi.AudioCodecs, container, false) {
			continue
		}
		ok := true
		for j := range cp.ApplyConditions {
			if !IsVideoAudioConditionSatisfied(&cp.ApplyConditions[j], channels, inBitrate, sampleRate, bitDepth, profile, isSecondary) {
				ok = false
				break
			}
		}
		if ok {
			appliedA = append(appliedA, cp)
		}
	}
	for i := len(appliedA) - 1; i >= 0; i-- {
		cp := appliedA[i]
		for _, tac := range pi.AudioCodecs {
			if CodecProfileContainsAnyCodec(cp, tac, container, false) {
				b.applyTranscodingConditions(pi, condPtrs(cp.Conditions), tac, true, true)
				break
			}
		}
	}

	if mb := o.GetMaxBitrate(false); mb != nil {
		avail := *mb
		if pi.AudioBitrate != nil {
			avail -= *pi.AudioBitrate
		}
		cur := avail
		if pi.VideoBitrate != nil {
			cur = *pi.VideoBitrate
		}
		v := avail
		if cur < v {
			v = cur
		}
		if v < 64000 {
			v = 64000
		}
		pi.VideoBitrate = intp(v)
	}
}

func getDefaultAudioBitrate(codec string, channels *int) int {
	ch := 0
	if channels != nil {
		ch = *channels
	}
	switch strings.ToLower(codec) {
	case "aac", "mp3", "ac3", "eac3":
		if ch < 2 {
			return 128000
		}
		if ch >= 6 {
			return 640000
		}
		return 384000
	case "flac", "alac":
		if ch < 2 {
			return 768000
		}
		if ch >= 6 {
			return 3584000
		}
		return 1536000
	}
	return 192000
}

func getAudioBitrate(maxTotal int64, targetCodecs []string, audio *model.MediaStream, pi *StreamInfo) int {
	target := ""
	if len(targetCodecs) > 0 {
		target = targetCodecs[0]
	}
	tch := pi.GetTargetAudioChannels(target)
	def := 0
	limit := math.MaxInt32
	if audio == nil {
		def = 192000
	} else {
		switch {
		case tch != nil && audio.Channels != nil && *audio.Channels > *tch:
			def = getDefaultAudioBitrate(target, tch)
		case tch != nil && audio.Channels != nil && *audio.Channels <= *tch && audio.Codec != "" && len(targetCodecs) > 0 && !containsFold(targetCodecs, audio.Codec):
			def = getDefaultAudioBitrate(target, audio.Channels)
		default:
			if audio.BitRate != nil {
				def = *audio.BitRate
			} else {
				def = getDefaultAudioBitrate(target, tch)
			}
		}
		if audio.Channels != nil && *audio.Channels == 1 && (audio.BitRate == nil || *audio.BitRate < 64000) {
			limit = 64000
		}
	}
	if maxTotal > 0 {
		if m := getMaxAudioBitrateForTotalBitrate(maxTotal); m < def {
			def = m
		}
	}
	if limit < def {
		return limit
	}
	return def
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

func getMaxAudioBitrateForTotalBitrate(total int64) int {
	switch {
	case total <= 640000:
		return 128000
	case total <= 2000000:
		return 384000
	case total <= 3000000:
		return 448000
	case total <= 4000000:
		return 640000
	case total <= 5000000:
		return 768000
	case total <= 10000000:
		return 1536000
	case total <= 15000000:
		return 2304000
	case total <= 20000000:
		return 3584000
	}
	return 7168000
}

type directPlayResult struct {
	profile    *model.DirectPlayProfile
	method     model.PlayMethod
	audioIndex *int
	reasons    model.TranscodeReason
}

func (b *StreamBuilder) getVideoDirectPlayProfile(o *MediaOptions, ms *model.MediaSourceInfo, video, audio *model.MediaStream, candidates []*model.MediaStream, subtitle *model.MediaStream, eligibleDP, eligibleDS bool) directPlayResult {
	if o.ForceDirectPlay {
		var ai *int
		if audio != nil {
			ai = intp(audio.Index)
		}
		return directPlayResult{nil, model.PlayDirectPlay, ai, 0}
	}
	if o.ForceDirectStream {
		var ai *int
		if audio != nil {
			ai = intp(audio.Index)
		}
		return directPlayResult{nil, model.PlayDirectStream, ai, 0}
	}
	container := ms.Container
	containerReasons := b.getCompatibilityContainer(o, ms, container, video)
	var videoReasons model.TranscodeReason
	if video != nil {
		videoReasons = b.getCompatibilityVideoCodec(o, ms, container, video)
	}
	audioMatches := map[*model.MediaStream]model.TranscodeReason{}
	for _, s := range candidates {
		sec := false
		if v := ms.IsSecondaryAudio(s); v != nil {
			sec = *v
		}
		audioMatches[s] = b.getCompatibilityAudioCodecDirect(o, ms, container, s, true, sec)
	}
	var subReasons model.TranscodeReason
	if subtitle != nil {
		sp := GetSubtitleProfile(ms, subtitle, o.Profile.SubtitleProfiles, model.PlayDirectPlay, b.Transcoder, container, nil)
		if sp.Method != model.SubtitleDrop && sp.Method != model.SubtitleExternal && sp.Method != model.SubtitleEmbed {
			subReasons |= model.SubtitleCodecNotSupported
		}
	}
	containerSupported := false
	rankings := []model.TranscodeReason{model.VideoCodecNotSupported, VideoCodecReasons, model.AudioCodecNotSupported, AudioCodecReasons, ContainerReasons}
	type analyzed struct {
		r     directPlayResult
		order int
		rank  int
	}
	var list []analyzed
	order := 0
	for i := range o.Profile.DirectPlayProfiles {
		p := &o.Profile.DirectPlayProfiles[i]
		if p.Type != model.DlnaVideo {
			continue
		}
		var dpReasons, audioReasons model.TranscodeReason
		if !SupportsContainer(p, container) {
			dpReasons |= model.ContainerNotSupported
		} else {
			containerSupported = true
		}
		vc := ""
		if video != nil {
			vc = video.Codec
		}
		if !SupportsVideoCodec(p, vc) {
			dpReasons |= model.VideoCodecNotSupported
		}
		var selected *model.MediaStream
		if len(candidates) != 0 {
			for _, s := range candidates {
				if SupportsAudioCodec(p, s.Codec) {
					selected = s
					break
				}
			}
			if selected == nil {
				dpReasons |= model.AudioCodecNotSupported
			} else {
				audioReasons = audioMatches[selected]
			}
		}
		fail := dpReasons | containerReasons | subReasons
		if fail&model.VideoCodecNotSupported == 0 {
			fail |= videoReasons
		}
		if fail&model.AudioCodecNotSupported == 0 {
			fail |= audioReasons
		}
		dsFail := fail &^ DirectStreamReasons
		var m model.PlayMethod
		if fail == 0 && eligibleDP && ms.SupportsDirectPlay {
			m = model.PlayDirectPlay
		} else if dsFail == 0 && eligibleDS && ms.SupportsDirectStream {
			m = model.PlayDirectStream
		}
		rank := len(rankings) + 1
		for k, flag := range rankings {
			if fail&flag != 0 {
				rank = k + 1
				break
			}
		}
		var ai *int
		if selected != nil {
			ai = intp(selected.Index)
		}
		list = append(list, analyzed{directPlayResult{p, m, ai, fail}, order, rank})
		order++
	}
	sort.SliceStable(list, func(i, j int) bool {
		// OrderByDescending(PlayMethod?): null sorts lowest.
		ri, rj := list[i].r.method.Rank(), list[j].r.method.Rank()
		if ri != rj {
			return ri > rj
		}
		if list[i].rank != list[j].rank {
			return list[i].rank > list[j].rank
		}
		return list[i].order < list[j].order
	})
	for _, a := range list {
		if a.r.method != "" {
			return a.r
		}
	}
	var fail model.TranscodeReason
	for _, a := range list {
		if a.r.method != "" {
			continue
		}
		if !containerSupported || !a.r.reasons.Has(model.ContainerNotSupported) {
			fail = a.r.reasons
			break
		}
	}
	if fail == 0 {
		fail = model.DirectPlayError
	}
	return directPlayResult{reasons: fail}
}

func aggregateFailureConditions(conds []*model.ProfileCondition) model.TranscodeReason {
	var r model.TranscodeReason
	for _, c := range conds {
		r |= getTranscodeReasonForFailedCondition(c)
	}
	return r
}

// GetSubtitleProfile is StreamBuilder.GetSubtitleProfile.
func GetSubtitleProfile(ms *model.MediaSourceInfo, sub *model.MediaStream, profiles []model.SubtitleProfile, playMethod model.PlayMethod, ts TranscoderSupport, outputContainer string, subProtocol *model.MediaStreamProtocol) model.SubtitleProfile {
	isHlsTranscode := playMethod == model.PlayTranscode && subProtocol != nil && *subProtocol == model.StreamProtocolHLS
	if !sub.IsExternal && !isHlsTranscode {
		embedOK := func(p *model.SubtitleProfile) bool {
			return SubtitleSupportsLanguage(p, sub.Language) && p.Method == model.SubtitleEmbed &&
				ContainsContainer(p.Container, outputContainer) &&
				!(playMethod == model.PlayTranscode && !isSubtitleEmbedSupported(outputContainer))
		}
		for i := range profiles {
			p := &profiles[i]
			if embedOK(p) && sub.IsTextSubtitleStream() == model.IsTextFormat(p.Format) && strings.EqualFold(p.Format, sub.Codec) {
				return *p
			}
		}
		for i := range profiles {
			p := &profiles[i]
			if embedOK(p) && sub.IsTextSubtitleStream() && sub.SupportsSubtitleConversionTo(p.Format) {
				return *p
			}
		}
	}
	if p := getExternalSubtitleProfile(ms, sub, profiles, playMethod, ts, false); p != nil {
		return *p
	}
	if p := getExternalSubtitleProfile(ms, sub, profiles, playMethod, ts, true); p != nil {
		return *p
	}
	if sub.IsExternal {
		return externalInsteadOfBurnIn(sub, profiles)
	}
	return model.SubtitleProfile{Method: model.SubtitleEncode, Format: sub.Codec}
}

// externalInsteadOfBurnIn deviates from upstream: the host transcoder
// reads a single input file, so a sidecar subtitle cannot be burned in.
// It is delivered as an External stream instead, as WebVTT (or a text
// format the client lists) for text subtitles and as-is for image ones.
func externalInsteadOfBurnIn(sub *model.MediaStream, profiles []model.SubtitleProfile) model.SubtitleProfile {
	format := sub.Codec
	if sub.IsTextSubtitleStream() {
		format = "vtt"
		for _, p := range profiles {
			if p.Method == model.SubtitleExternal && model.IsTextFormat(p.Format) && (strings.EqualFold(p.Format, sub.Codec) || sub.SupportsSubtitleConversionTo(p.Format)) {
				format = p.Format
				break
			}
		}
	}
	return model.SubtitleProfile{Method: model.SubtitleExternal, Format: format}
}

func isSubtitleEmbedSupported(c string) bool {
	if c != "" {
		if ContainsContainer(c, "ts,mpegts,mp4") {
			return false
		}
		if ContainsContainer(c, "mkv,matroska") {
			return true
		}
	}
	return false
}

func getExternalSubtitleProfile(ms *model.MediaSourceInfo, sub *model.MediaStream, profiles []model.SubtitleProfile, playMethod model.PlayMethod, ts TranscoderSupport, allowConversion bool) *model.SubtitleProfile {
	for i := range profiles {
		p := &profiles[i]
		if p.Method != model.SubtitleExternal && p.Method != model.SubtitleHls {
			continue
		}
		if p.Method == model.SubtitleHls && playMethod != model.PlayTranscode {
			continue
		}
		if !SubtitleSupportsLanguage(p, sub.Language) {
			continue
		}
		if !sub.IsExternal && !ts.CanExtractSubtitles(sub.Codec) {
			continue
		}
		if (p.Method == model.SubtitleExternal && sub.IsTextSubtitleStream() == model.IsTextFormat(p.Format)) ||
			(p.Method == model.SubtitleHls && sub.IsTextSubtitleStream()) {
			if strings.EqualFold(sub.Codec, p.Format) {
				return p
			}
			if !allowConversion || ms.IsInfiniteStream {
				continue
			}
			if sub.IsTextSubtitleStream() && sub.SupportsExternalStream && sub.SupportsSubtitleConversionTo(p.Format) {
				return p
			}
		}
	}
	return nil
}

func isBitrateLimitExceeded(item *model.MediaSourceInfo, maxBitrate int64) bool {
	if item.IsRemote {
		return false
	}
	req := maxBitrate
	if req <= 0 {
		req = math.MaxInt32
	}
	br := int64(40000000)
	if item.Bitrate != nil {
		br = int64(*item.Bitrate)
	}
	return br > req
}

func getProfileConditionsForVideoAudio(profiles []model.CodecProfile, container, codec string, channels, bitrate, sampleRate, bitDepth *int, profile string, isSecondary *bool) []*model.ProfileCondition {
	var out []*model.ProfileCondition
	for i := range profiles {
		cp := &profiles[i]
		if cp.Type != model.CodecVideoAudio || !CodecProfileContainsAnyCodec(cp, codec, container, false) {
			continue
		}
		ok := true
		for j := range cp.ApplyConditions {
			if !IsVideoAudioConditionSatisfied(&cp.ApplyConditions[j], channels, bitrate, sampleRate, bitDepth, profile, isSecondary) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		for j := range cp.Conditions {
			if !IsVideoAudioConditionSatisfied(&cp.Conditions[j], channels, bitrate, sampleRate, bitDepth, profile, isSecondary) {
				out = append(out, &cp.Conditions[j])
			}
		}
	}
	return out
}

func getProfileConditionsForAudio(profiles []model.CodecProfile, container, codec string, channels, bitrate, sampleRate, bitDepth *int, check bool) []*model.ProfileCondition {
	var out []*model.ProfileCondition
	for i := range profiles {
		cp := &profiles[i]
		if cp.Type != model.CodecAudio || !CodecProfileContainsAnyCodec(cp, codec, container, false) {
			continue
		}
		ok := true
		for j := range cp.ApplyConditions {
			if !IsAudioConditionSatisfied(&cp.ApplyConditions[j], channels, bitrate, sampleRate, bitDepth) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		for j := range cp.Conditions {
			if !check || !IsAudioConditionSatisfied(&cp.Conditions[j], channels, bitrate, sampleRate, bitDepth) {
				out = append(out, &cp.Conditions[j])
			}
		}
	}
	return out
}

func minIntOpt(n int, cur *int) int {
	if cur != nil && *cur < n {
		return *cur
	}
	return n
}

func maxIntOpt(n int, cur *int) int {
	if cur != nil && *cur > n {
		return *cur
	}
	return n
}

func (b *StreamBuilder) applyTranscodingConditions(item *StreamInfo, conds []*model.ProfileCondition, qualifier string, enableQualified, enableNonQualified bool) {
	gate := func() bool {
		if qualifier == "" {
			return enableNonQualified
		}
		return enableQualified
	}
	for _, c := range conds {
		v := c.Value
		if v == "" || c.Condition == model.CondGreaterThanEqual {
			continue
		}
		applyInt := func(set func(int), get *int) {
			if n, ok := parseInt(v); ok {
				switch c.Condition {
				case model.CondEquals:
					set(n)
				case model.CondLessThanEqual:
					set(minIntOpt(n, get))
				}
			}
		}
		applyOpt := func(name string, get func(string) *int) {
			if n, ok := parseInt(v); ok {
				switch c.Condition {
				case model.CondEquals:
					item.SetOption(qualifier, name, strconv.Itoa(n))
				case model.CondLessThanEqual:
					item.SetOption(qualifier, name, strconv.Itoa(minIntOpt(n, get(qualifier))))
				}
			}
		}
		listJoin := func(trim bool) []string {
			var out []string
			for _, s := range strings.Split(v, "|") {
				if trim {
					s = strings.TrimSpace(s)
				}
				if s != "" {
					out = append(out, s)
				}
			}
			return out
		}
		switch c.Property {
		case model.PropAudioBitrate:
			if !enableNonQualified {
				continue
			}
			applyInt(func(n int) { item.AudioBitrate = intp(n) }, item.AudioBitrate)
		case model.PropAudioSampleRate:
			if !enableNonQualified {
				continue
			}
			applyInt(func(n int) { item.AudioSampleRate = intp(n) }, item.AudioSampleRate)
		case model.PropAudioChannels:
			if !gate() {
				continue
			}
			applyOpt("audiochannels", item.GetTargetAudioChannels)
		case model.PropIsAvc:
			if !enableNonQualified {
				continue
			}
			if bv, ok := parseBool(v); ok {
				if (bv && c.Condition == model.CondEquals) || (!bv && c.Condition == model.CondNotEquals) {
					item.RequireAvc = true
				}
			}
		case model.PropIsAnamorphic:
			if !enableNonQualified {
				continue
			}
			if bv, ok := parseBool(v); ok {
				if (bv && c.Condition == model.CondEquals) || (!bv && c.Condition == model.CondNotEquals) {
					item.RequireNonAnamorphic = true
				}
			}
		case model.PropIsInterlaced:
			if !gate() {
				continue
			}
			if bv, ok := parseBool(v); ok {
				if (!bv && c.Condition == model.CondEquals) || (bv && c.Condition == model.CondNotEquals) {
					item.SetOption(qualifier, "deinterlace", "true")
				}
			}
		case model.PropRefFrames:
			if !gate() {
				continue
			}
			applyOpt("maxrefframes", item.GetTargetRefFrames)
		case model.PropVideoBitDepth:
			if !gate() {
				continue
			}
			applyOpt("videobitdepth", item.GetTargetVideoBitDepth)
		case model.PropVideoProfile:
			if qualifier == "" {
				continue
			}
			vals := listJoin(false)
			if c.Condition == model.CondEquals {
				item.SetOption(qualifier, "profile", strings.Join(vals, ","))
			} else if c.Condition == model.CondEqualsAny {
				cur := item.GetOption(qualifier, "profile")
				if cur != "" && contains(vals, cur) {
					item.SetOption(qualifier, "profile", cur)
				} else {
					item.SetOption(qualifier, "profile", strings.Join(vals, ","))
				}
			}
		case model.PropVideoRangeType:
			if qualifier == "" {
				continue
			}
			vals := listJoin(true)
			switch c.Condition {
			case model.CondEquals:
				item.SetOption(qualifier, "rangetype", strings.Join(vals, ","))
			case model.CondNotEquals:
				var rest []string
				for _, n := range model.VideoRangeTypeNames {
					if !contains(vals, n) {
						rest = append(rest, n)
					}
				}
				item.SetOption(qualifier, "rangetype", strings.Join(rest, ","))
			case model.CondEqualsAny:
				cur := item.GetOption(qualifier, "rangetype")
				if cur != "" && containsFold(vals, cur) {
					item.SetOption(qualifier, "rangetype", cur)
				} else {
					item.SetOption(qualifier, "rangetype", strings.Join(vals, ","))
				}
			}
		case model.PropVideoCodecTag:
			if qualifier == "" {
				continue
			}
			vals := listJoin(true)
			if c.Condition == model.CondEquals {
				item.SetOption(qualifier, "codectag", strings.Join(vals, ","))
			} else if c.Condition == model.CondEqualsAny {
				cur := item.GetOption(qualifier, "codectag")
				if cur != "" && containsFold(vals, cur) {
					item.SetOption(qualifier, "codectag", cur)
				} else {
					item.SetOption(qualifier, "codectag", strings.Join(vals, ","))
				}
			}
		case model.PropHeight:
			if !enableNonQualified {
				continue
			}
			applyInt(func(n int) { item.MaxHeight = intp(n) }, item.MaxHeight)
		case model.PropVideoBitrate:
			if !enableNonQualified {
				continue
			}
			applyInt(func(n int) { item.VideoBitrate = intp(n) }, item.VideoBitrate)
		case model.PropVideoFramerate:
			if !enableNonQualified {
				continue
			}
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 32); err == nil {
				n := float32(f)
				switch c.Condition {
				case model.CondEquals:
					item.MaxFramerate = &n
				case model.CondLessThanEqual:
					if item.MaxFramerate != nil && *item.MaxFramerate < n {
						n = *item.MaxFramerate
					}
					item.MaxFramerate = &n
				}
			}
		case model.PropVideoLevel:
			if qualifier == "" {
				continue
			}
			if n, ok := parseInt(v); ok {
				switch c.Condition {
				case model.CondEquals:
					item.SetOption(qualifier, "level", strconv.Itoa(n))
				case model.CondLessThanEqual:
					// Math.Min(int, double?) → double, formatted invariant.
					cur := item.GetTargetVideoLevel(qualifier)
					f := float64(n)
					if cur != nil && *cur < f {
						f = *cur
					}
					item.SetOption(qualifier, "level", strconv.FormatFloat(f, 'g', -1, 64))
				}
			}
		case model.PropWidth:
			if !enableNonQualified {
				continue
			}
			applyInt(func(n int) { item.MaxWidth = intp(n) }, item.MaxWidth)
		}
	}
	_ = maxIntOpt
}

func isAudioContainerSupported(p *model.DirectPlayProfile, item *model.MediaSourceInfo) bool {
	if !SupportsContainer(p, item.Container) {
		return false
	}
	return !ContainsContainer("mkv", item.Container) || SupportsContainer(p, "mkv")
}

func isAudioDirectPlaySupported(p *model.DirectPlayProfile, item *model.MediaSourceInfo, audio *model.MediaStream) bool {
	if !isAudioContainerSupported(p, item) {
		return false
	}
	c := ""
	if audio != nil {
		c = audio.Codec
	}
	return SupportsAudioCodec(p, c)
}

func isAudioDirectStreamSupported(p *model.DirectPlayProfile, item *model.MediaSourceInfo, audio *model.MediaStream) bool {
	if isAudioContainerSupported(p, item) {
		return false
	}
	c := ""
	if audio != nil {
		c = audio.Codec
	}
	// string.Equals(null, null) is true; "" stands for null here.
	return strings.EqualFold(p.AudioCodec, c) || strings.EqualFold(p.Container, c)
}

func checkVideoConditions(conds []model.ProfileCondition, ms *model.MediaSourceInfo, v *model.MediaStream) []*model.ProfileCondition {
	in := videoInput(ms, v)
	var out []*model.ProfileCondition
	for i := range conds {
		if !IsVideoConditionSatisfied(&conds[i], in) {
			out = append(out, &conds[i])
		}
	}
	return out
}

func (b *StreamBuilder) getCompatibilityContainer(o *MediaOptions, ms *model.MediaSourceInfo, container string, v *model.MediaStream) model.TranscodeReason {
	var failed []*model.ProfileCondition
	for i := range o.Profile.ContainerProfiles {
		cp := &o.Profile.ContainerProfiles[i]
		if cp.Type == model.DlnaVideo && ContainerProfileContains(cp, container, false) {
			failed = append(failed, checkVideoConditions(cp.Conditions, ms, v)...)
		}
	}
	return aggregateFailureConditions(failed)
}

func (b *StreamBuilder) getCompatibilityVideoCodec(o *MediaOptions, ms *model.MediaSourceInfo, container string, v *model.MediaStream) model.TranscodeReason {
	var failed []*model.ProfileCondition
	for i := range o.Profile.CodecProfiles {
		cp := &o.Profile.CodecProfiles[i]
		if cp.Type == model.CodecVideo && CodecProfileContainsAnyCodec(cp, v.Codec, container, false) &&
			len(checkVideoConditions(cp.ApplyConditions, ms, v)) == 0 {
			failed = append(failed, checkVideoConditions(cp.Conditions, ms, v)...)
		}
	}
	return aggregateFailureConditions(failed)
}

func (b *StreamBuilder) getCompatibilityAudioCodec(o *MediaOptions, ms *model.MediaSourceInfo, container string, a *model.MediaStream, transcodingCodec string, isVideo, isSecondary bool) model.TranscodeReason {
	codec := transcodingCodec
	if codec == "" {
		codec = a.Codec
	}
	var failed []*model.ProfileCondition
	if isVideo {
		sec := isSecondary
		failed = getProfileConditionsForVideoAudio(o.Profile.CodecProfiles, container, codec, a.Channels, a.BitRate, a.SampleRate, a.BitDepth, a.Profile, &sec)
	} else {
		failed = getProfileConditionsForAudio(o.Profile.CodecProfiles, container, codec, a.Channels, a.BitRate, a.SampleRate, a.BitDepth, true)
	}
	return aggregateFailureConditions(failed)
}

func (b *StreamBuilder) getCompatibilityAudioCodecDirect(o *MediaOptions, ms *model.MediaSourceInfo, container string, a *model.MediaStream, isVideo, isSecondary bool) model.TranscodeReason {
	f := b.getCompatibilityAudioCodec(o, ms, container, a, "", isVideo, isSecondary)
	if a.IsExternal {
		f |= model.AudioIsExternal
	}
	return f
}

// NormalizeResolution is ResolutionNormalizer.Normalize.
func NormalizeResolution(inputBitrate *int, outputBitrate, h264EquivalentOutputBitrate int, maxWidth, maxHeight *int, targetFps *float32, isHdr bool) (*int, *int) {
	if inputBitrate != nil && outputBitrate >= *inputBitrate && (maxWidth != nil || maxHeight != nil) {
		return maxWidth, maxHeight
	}
	fps := float32(30)
	if targetFps != nil {
		fps = *targetFps
	}
	var scale float32
	if fps <= 30 {
		scale = 30 / fps
	} else {
		scale = 1 / float32(math.Sqrt(float64(fps/30)))
	}
	ref := float32(h264EquivalentOutputBitrate) * scale
	if isHdr {
		ref *= 0.8
	}
	refInt := int(math.RoundToEven(float64(ref)))
	configs := [][2]int{{416, 365000}, {640, 730000}, {768, 1100000}, {960, 3000000}, {1280, 6000000}, {1920, 13500000}, {2560, 28000000}, {3840, 50000000}}
	for _, c := range configs {
		if refInt <= c[1] {
			orig := maxWidth
			w := c[0]
			if maxWidth != nil && *maxWidth < w {
				w = *maxWidth
			}
			if orig == nil || *orig != w {
				maxHeight = nil
			}
			return &w, maxHeight
		}
	}
	return maxWidth, maxHeight
}

func condPtrs(c []model.ProfileCondition) []*model.ProfileCondition {
	out := make([]*model.ProfileCondition, len(c))
	for i := range c {
		out[i] = &c[i]
	}
	return out
}
