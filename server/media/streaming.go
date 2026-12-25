// Port of Jellyfin.Api/Helpers/StreamingHelpers.cs (GetStreamingState,
// ParseParams, ParseStreamOptions, GetOutputFileExtension),
// MediaBrowser.Controller/Streaming/StreamState.cs, the parts of
// MediaBrowser.Controller/MediaEncoding/EncodingJobInfo.cs and
// EncodingHelper.cs that decide the output (AttachMediaSourceInfo,
// TryStreamCopy, CanStreamCopyVideo/Audio, GetVideoBitrateParamValue,
// ScaleBitrate, GetAudioBitrateParam, GetNumAudioChannelsParam,
// InferAudioCodec, InferVideoCodec, Shift*CodecsIfNeeded) and
// MediaBrowser.Model/Net/MimeTypes.cs.
//
// The host runs ffmpeg from typed fields only, so instead of building a
// command line this file maps the decisions onto wasmserver.TranscodeBody.
package media

import (
	"encoding/hex"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/dynapp-agent/wasmserver/native"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/media/dlna"
	"github.com/amitbet/jellyfin-server/server/media/imaging"
	"github.com/amitbet/jellyfin-server/server/model"
)

// streamRequest is StreamingRequestDto + VideoRequestDto (+ Hls*RequestDto).
type streamRequest struct {
	ItemID                      string
	IsVideo                     bool
	Container                   string
	Static                      bool
	Params                      string
	Tag                         string
	PlaySessionID               string
	SegmentContainer            string
	SegmentLength               *int
	MinSegments                 *int
	MediaSourceID               string
	DeviceID                    string
	AudioCodec                  string
	EnableAutoStreamCopy        bool
	AllowVideoStreamCopy        bool
	AllowAudioStreamCopy        bool
	BreakOnNonKeyFrames         bool
	AudioSampleRate             *int
	MaxAudioBitDepth            *int
	AudioBitRate                *int
	AudioChannels               *int
	MaxAudioChannels            *int
	Profile                     string
	Level                       string
	Framerate                   *float32
	MaxFramerate                *float32
	CopyTimestamps              bool
	StartTimeTicks              *int64
	Width, Height               *int
	MaxWidth, MaxHeight         *int
	VideoBitRate                *int
	SubtitleStreamIndex         *int
	SubtitleMethod              model.SubtitleDeliveryMethod
	MaxRefFrames                *int
	MaxVideoBitDepth            *int
	RequireAvc                  bool
	DeInterlace                 bool
	RequireNonAnamorphic        bool
	TranscodingMaxAudioChannels *int
	LiveStreamID                string
	EnableMpegtsM2TsMode        bool
	VideoCodec                  string
	SubtitleCodec               string
	TranscodeReasons            string
	AudioStreamIndex            *int
	VideoStreamIndex            *int
	Context                     model.EncodingContext
	EnableAudioVbrEncoding      bool
	EnableSubtitlesInManifest   bool
	EnableTrickplay             bool
	EnableAdaptiveBitrate       bool
	VideoRangeType              string
	CurrentRuntimeTicks         int64
	ActualSegmentLengthTicks    int64
	StreamOptions               map[string]string
}

// GetOption is BaseEncodingJobOptions.GetOption(qualifier, name).
func (r *streamRequest) GetOption(qualifier, name string) string {
	v := r.StreamOptions[qualifier+"-"+name]
	if v == "" {
		v = r.StreamOptions[name]
	}
	return v
}

var (
	containerRegex = regexp.MustCompile(`^[a-zA-Z0-9\-\._,|]{0,40}$`)
	levelRegex     = regexp.MustCompile(`^-?[0-9]{1,3}(\.[0-9]{1,2})?$`)
	codecRegex     = regexp.MustCompile(`^[a-zA-Z0-9\-\._,|]{0,40}$`)
)

func qf32(c *jf.Ctx, name string) *float32 {
	if v := strings.TrimSpace(c.Query(name)); v != "" {
		if f, err := strconv.ParseFloat(v, 32); err == nil {
			x := float32(f)
			return &x
		}
	}
	return nil
}

func qbool(c *jf.Ctx, name string, def bool) bool {
	if b := c.QueryBool(name); b != nil {
		return *b
	}
	return def
}

// parseStreamRequest binds the query like the controllers do.
func parseStreamRequest(c *jf.Ctx, isVideo bool, container string) (*streamRequest, error) {
	r := &streamRequest{
		ItemID: c.Param("itemId"), IsVideo: isVideo, Container: container,
		Static: qbool(c, "static", false), Params: c.Query("params"), Tag: c.Query("tag"),
		PlaySessionID: c.Query("playSessionId"), SegmentContainer: c.Query("segmentContainer"),
		SegmentLength: queryIntPtr(c, "segmentLength"), MinSegments: queryIntPtr(c, "minSegments"),
		MediaSourceID: c.Query("mediaSourceId"), DeviceID: c.Query("deviceId"), AudioCodec: c.Query("audioCodec"),
		EnableAutoStreamCopy: qbool(c, "enableAutoStreamCopy", true), AllowVideoStreamCopy: qbool(c, "allowVideoStreamCopy", true),
		AllowAudioStreamCopy: qbool(c, "allowAudioStreamCopy", true), BreakOnNonKeyFrames: qbool(c, "breakOnNonKeyFrames", false),
		AudioSampleRate: queryIntPtr(c, "audioSampleRate"), MaxAudioBitDepth: queryIntPtr(c, "maxAudioBitDepth"),
		AudioBitRate: queryIntPtr(c, "audioBitRate"), AudioChannels: queryIntPtr(c, "audioChannels"),
		MaxAudioChannels: queryIntPtr(c, "maxAudioChannels"), Profile: c.Query("profile"), Level: c.Query("level"),
		Framerate: qf32(c, "framerate"), MaxFramerate: qf32(c, "maxFramerate"), CopyTimestamps: qbool(c, "copyTimestamps", false),
		StartTimeTicks: queryInt64Ptr(c, "startTimeTicks"), Width: queryIntPtr(c, "width"), Height: queryIntPtr(c, "height"),
		MaxWidth: queryIntPtr(c, "maxWidth"), MaxHeight: queryIntPtr(c, "maxHeight"), VideoBitRate: queryIntPtr(c, "videoBitRate"),
		SubtitleStreamIndex: queryIntPtr(c, "subtitleStreamIndex"), SubtitleMethod: model.SubtitleEncode,
		MaxRefFrames: queryIntPtr(c, "maxRefFrames"), MaxVideoBitDepth: queryIntPtr(c, "maxVideoBitDepth"),
		RequireAvc: qbool(c, "requireAvc", false), DeInterlace: qbool(c, "deInterlace", false),
		RequireNonAnamorphic: qbool(c, "requireNonAnamorphic", false), TranscodingMaxAudioChannels: queryIntPtr(c, "transcodingMaxAudioChannels"),
		LiveStreamID: c.Query("liveStreamId"), EnableMpegtsM2TsMode: qbool(c, "enableMpegtsM2TsMode", false),
		VideoCodec: c.Query("videoCodec"), SubtitleCodec: c.Query("subtitleCodec"), TranscodeReasons: c.Query("transcodeReasons"),
		AudioStreamIndex: queryIntPtr(c, "audioStreamIndex"), VideoStreamIndex: queryIntPtr(c, "videoStreamIndex"),
		Context: model.ContextStreaming, EnableAudioVbrEncoding: qbool(c, "enableAudioVbrEncoding", true),
		EnableSubtitlesInManifest: qbool(c, "enableSubtitlesInManifest", false), EnableTrickplay: qbool(c, "enableTrickplay", true),
		EnableAdaptiveBitrate: qbool(c, "enableAdaptiveBitrateStreaming", false), VideoRangeType: c.Query("videoRangeType"),
		StreamOptions: map[string]string{},
	}
	if v := c.Query("subtitleMethod"); v != "" {
		if m, ok := model.ParseEnum(v, []string{"Encode", "Embed", "External", "Hls", "Drop"}); ok {
			r.SubtitleMethod = model.SubtitleDeliveryMethod(m)
		}
	}
	if v := c.Query("context"); v != "" {
		if m, ok := model.ParseEnum(v, []string{"Streaming", "Static"}); ok {
			r.Context = model.EncodingContext(m)
		}
	}
	if n := queryInt64Ptr(c, "runtimeTicks"); n != nil {
		r.CurrentRuntimeTicks = *n
	}
	if n := queryInt64Ptr(c, "actualSegmentLengthTicks"); n != nil {
		r.ActualSegmentLengthTicks = *n
	}
	for _, v := range []string{r.Container, r.SegmentContainer, r.AudioCodec, r.VideoCodec, r.SubtitleCodec} {
		if !containerRegex.MatchString(v) {
			return nil, jf.BadRequest("invalid codec or container")
		}
	}
	if r.Level != "" && !levelRegex.MatchString(r.Level) {
		return nil, jf.BadRequest("invalid level")
	}
	// ParseStreamOptions: query keys starting with a lower-case letter.
	for k, v := range c.Req.Query {
		if k != "" && k[0] >= 'a' && k[0] <= 'z' {
			r.StreamOptions[k] = v
		}
	}
	if strings.TrimSpace(r.Params) != "" {
		parseParams(r)
	}
	return r, nil
}

// parseParams is StreamingHelpers.ParseParams (the legacy ";" list).
func parseParams(r *streamRequest) {
	atoi := func(s string) *int {
		if n, err := strconv.Atoi(s); err == nil {
			return &n
		}
		return nil
	}
	for i, v := range strings.Split(r.Params, ";") {
		if strings.TrimSpace(v) == "" {
			continue
		}
		switch i {
		case 1:
			r.DeviceID = v
		case 2:
			r.MediaSourceID = v
		case 3:
			r.Static = strings.EqualFold(v, "true")
		case 4:
			if r.IsVideo && codecRegex.MatchString(v) {
				r.VideoCodec = v
			}
		case 5:
			if codecRegex.MatchString(v) {
				r.AudioCodec = v
			}
		case 6:
			if r.IsVideo {
				r.AudioStreamIndex = atoi(v)
			}
		case 7:
			if r.IsVideo {
				r.SubtitleStreamIndex = atoi(v)
			}
		case 8:
			if r.IsVideo {
				r.VideoBitRate = atoi(v)
			}
		case 9:
			r.AudioBitRate = atoi(v)
		case 10:
			r.MaxAudioChannels = atoi(v)
		case 11:
			if r.IsVideo {
				if f, err := strconv.ParseFloat(v, 32); err == nil {
					x := float32(f)
					r.MaxFramerate = &x
				}
			}
		case 12:
			if r.IsVideo {
				r.MaxWidth = atoi(v)
			}
		case 13:
			if r.IsVideo {
				r.MaxHeight = atoi(v)
			}
		case 14:
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				r.StartTimeTicks = &n
			}
		case 15:
			if r.IsVideo && levelRegex.MatchString(v) {
				r.Level = v
			}
		case 16:
			if r.IsVideo {
				r.MaxRefFrames = atoi(v)
			}
		case 17:
			if r.IsVideo {
				r.MaxVideoBitDepth = atoi(v)
			}
		case 18:
			if r.IsVideo && codecRegex.MatchString(v) {
				r.Profile = v
			}
		case 20:
			r.PlaySessionID = v
		case 22:
			r.LiveStreamID = v
		case 24:
			if r.IsVideo {
				r.CopyTimestamps = strings.EqualFold(v, "true")
			}
		case 25:
			if t, ok := model.ParseEnum(v, []string{"Auto", "Bytes"}); ok {
				_ = t
			}
		case 26:
			if r.IsVideo {
				r.RequireAvc = strings.EqualFold(v, "true")
			}
		case 27:
			if r.IsVideo {
				r.SubtitleStreamIndex = atoi(v)
			}
		case 28:
			if r.IsVideo {
				r.RequireNonAnamorphic = strings.EqualFold(v, "true")
			}
		case 29:
			if r.IsVideo {
				r.DeInterlace = strings.EqualFold(v, "true")
			}
		case 30:
			r.TranscodeReasons = v
		}
	}
}

// streamState is StreamState / EncodingJobInfo.
type streamState struct {
	remuxDurations          []float64
	indexReason             string
	Req                     *streamRequest
	User                    *jf.User
	UserAgent               string
	RequestedURL            string
	MediaSource             *model.MediaSourceInfo
	MediaPath               string
	InputProtocol           model.MediaProtocol
	InputContainer          string
	RunTimeTicks            *int64
	IsInputVideo            bool
	VideoStream             *model.MediaStream
	AudioStream             *model.MediaStream
	SubtitleStream          *model.MediaStream
	SubtitleDeliveryMethod  model.SubtitleDeliveryMethod
	SupportedVideoCodecs    []string
	SupportedAudioCodecs    []string
	SupportedSubtitleCodecs []string
	OutputContainer         string
	OutputAudioCodec        string
	OutputVideoCodec        string
	OutputAudioChannels     *int
	OutputAudioBitrate      *int
	OutputVideoBitrate      *int
	IsHls                   bool
}

func isCopy(codec string) bool { return strings.EqualFold(codec, "copy") }

var losslessAudioCodecs = []string{"alac", "ape", "flac", "mlp", "truehd", "wavpack"}

func containsExact(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// inferAudioCodec is EncodingHelper.InferAudioCodec.
func inferAudioCodec(container string) string {
	if strings.TrimSpace(container) == "" {
		return "aac"
	}
	c := strings.ToLower(container)
	switch c {
	case "ogg", "oga", "ogv", "webm", "webma":
		return "opus"
	case "m4a", "m4b", "mp4", "mov", "mkv", "mka":
		return "aac"
	case "ts", "avi", "flv", "f4v", "swf":
		return "mp3"
	}
	return c
}

// inferVideoCodec is EncodingHelper.InferVideoCodec.
func inferVideoCodec(url string) string {
	switch strings.ToLower(path.Ext(url)) {
	case ".asf":
		return "wmv"
	case ".webm":
		return "vp8"
	case ".ogg", ".ogv":
		return "theora"
	case ".m3u8", ".ts":
		return "h264"
	}
	return "copy"
}

// pickStream is EncodingHelper.GetMediaStream.
func pickStream(all []*model.MediaStream, idx *int, t model.MediaStreamType, firstIfNone bool) *model.MediaStream {
	var streams []*model.MediaStream
	for _, s := range all {
		if s.Type == t {
			streams = append(streams, s)
		}
	}
	// streams are stored ordered by index
	if idx != nil {
		for _, s := range streams {
			if s.Index == *idx {
				return s
			}
		}
	}
	if !firstIfNone || len(streams) == 0 {
		return nil
	}
	if t == model.StreamAudio {
		for _, s := range streams {
			if s.Channels != nil && *s.Channels > 0 {
				return s
			}
		}
	}
	return streams[0]
}

// embeddedAudioStream is the default embedded (non-external) audio
// stream, else the first embedded one with channels, else the first.
func embeddedAudioStream(all []*model.MediaStream) *model.MediaStream {
	var embedded []*model.MediaStream
	for _, s := range all {
		if s.Type == model.StreamAudio && !s.IsExternal {
			embedded = append(embedded, s)
		}
	}
	for _, s := range embedded {
		if s.IsDefault {
			return s
		}
	}
	return pickStream(embedded, nil, model.StreamAudio, true)
}

// ActualOutputVideoCodec is EncodingJobInfo.ActualOutputVideoCodec.
func (s *streamState) ActualOutputVideoCodec() string {
	if s.VideoStream == nil {
		return ""
	}
	if isCopy(s.OutputVideoCodec) {
		return s.VideoStream.Codec
	}
	return s.OutputVideoCodec
}

// ActualOutputAudioCodec is EncodingJobInfo.ActualOutputAudioCodec.
func (s *streamState) ActualOutputAudioCodec() string {
	if s.AudioStream == nil {
		return ""
	}
	if isCopy(s.OutputAudioCodec) {
		return s.AudioStream.Codec
	}
	return s.OutputAudioCodec
}

func splitSep(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '|' })
}

func (s *streamState) requestedProfiles(codec string) []string {
	if s.Req.Profile != "" {
		return splitSep(s.Req.Profile)
	}
	if codec != "" {
		if p := s.Req.GetOption(codec, "profile"); p != "" {
			return splitSep(p)
		}
	}
	return nil
}

func (s *streamState) requestedRangeTypes(codec string) []string {
	if s.Req.VideoRangeType != "" {
		return splitSep(s.Req.VideoRangeType)
	}
	if codec != "" {
		if p := s.Req.GetOption(codec, "rangetype"); p != "" {
			return splitSep(p)
		}
	}
	return nil
}

func (s *streamState) requestedLevel(codec string) string {
	if s.Req.Level != "" {
		return s.Req.Level
	}
	if codec != "" {
		return s.Req.GetOption(codec, "level")
	}
	return ""
}

func optInt(v string) *int {
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
		return &n
	}
	return nil
}

func (s *streamState) requestedMaxRefFrames(codec string) *int {
	if s.Req.MaxRefFrames != nil {
		return s.Req.MaxRefFrames
	}
	if codec != "" {
		return optInt(s.Req.GetOption(codec, "maxrefframes"))
	}
	return nil
}

func (s *streamState) requestedVideoBitDepth(codec string) *int {
	if s.Req.MaxVideoBitDepth != nil {
		return s.Req.MaxVideoBitDepth
	}
	if codec != "" {
		return optInt(s.Req.GetOption(codec, "videobitdepth"))
	}
	return nil
}

func (s *streamState) requestedAudioBitDepth(codec string) *int {
	if s.Req.MaxAudioBitDepth != nil {
		return s.Req.MaxAudioBitDepth
	}
	if codec != "" {
		return optInt(s.Req.GetOption(codec, "audiobitdepth"))
	}
	return nil
}

// requestedAudioChannels is EncodingJobInfo.GetRequestedAudioChannels.
func (s *streamState) requestedAudioChannels(codec string) *int {
	if codec != "" {
		if n := optInt(s.Req.GetOption(codec, "audiochannels")); n != nil {
			return n
		}
	}
	switch {
	case s.Req.MaxAudioChannels != nil:
		return s.Req.MaxAudioChannels
	case s.Req.AudioChannels != nil:
		return s.Req.AudioChannels
	case s.Req.TranscodingMaxAudioChannels != nil:
		return s.Req.TranscodingMaxAudioChannels
	}
	return nil
}

// deInterlace is EncodingJobInfo.DeInterlace.
func (s *streamState) deInterlace(codec string, force bool) bool {
	if s.VideoStream == nil || !s.VideoStream.IsInterlaced {
		return false
	}
	if s.Req.DeInterlace {
		return true
	}
	if codec != "" && strings.EqualFold(s.Req.GetOption(codec, "deinterlace"), "true") {
		return true
	}
	return force
}

// TargetFramerate is EncodingJobInfo.TargetFramerate.
func (s *streamState) TargetFramerate() *float32 {
	if s.Req.Static || isCopy(s.OutputVideoCodec) {
		if s.VideoStream == nil {
			return nil
		}
		return s.VideoStream.ReferenceFrameRate()
	}
	if s.Req.MaxFramerate != nil {
		return s.Req.MaxFramerate
	}
	return s.Req.Framerate
}

// outputSize is EncodingJobInfo.OutputWidth/OutputHeight.
func (s *streamState) outputSize() (*int, *int) {
	r := s.Req
	if s.VideoStream != nil && s.VideoStream.Width != nil && s.VideoStream.Height != nil {
		sz := imaging.Resize(imaging.Size{Width: *s.VideoStream.Width, Height: *s.VideoStream.Height}, deref(r.Width), deref(r.Height), deref(r.MaxWidth), deref(r.MaxHeight))
		return &sz.Width, &sz.Height
	}
	if !r.IsVideo {
		return nil, nil
	}
	w, h := r.MaxWidth, r.MaxHeight
	if w == nil {
		w = r.Width
	}
	if h == nil {
		h = r.Height
	}
	return w, h
}

// segmentLength is StreamState.SegmentLength.
func (s *streamState) segmentLength() int {
	if s.Req.SegmentLength != nil {
		return *s.Req.SegmentLength
	}
	if isCopy(s.OutputVideoCodec) {
		return 6
	}
	return 3
}

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// canEncodeAudio is MediaEncoder.CanEncodeToAudioCodec for the host.
func canEncodeAudio(codec string) bool { return dlna.HostEncoder{}.CanEncodeToAudioCodec(codec) }

func shiftAudioCodecs(codecs []string, audio *model.MediaStream) []string {
	if len(codecs) < 2 {
		return codecs
	}
	ch := 6
	if audio != nil && audio.Channels != nil {
		ch = *audio.Channels
	}
	shift := []string{"ac3", "eac3"}
	if ch >= 6 {
		shift = []string{"dts", "truehd"}
	}
	all := true
	for _, c := range codecs {
		if !containsFold(shift, c) {
			all = false
		}
	}
	if all {
		return codecs
	}
	for containsFold(shift, codecs[0]) {
		codecs = append(codecs[1:], codecs[0])
	}
	return codecs
}

func shiftVideoCodecs(codecs []string) []string {
	if len(codecs) < 2 {
		return codecs
	}
	cfg := encodingOptions()
	var shift []string
	if !cfg.AllowHevcEncoding {
		shift = append(shift, "hevc", "h265")
	}
	if !cfg.AllowAv1Encoding {
		shift = append(shift, "av1")
	}
	all := true
	for _, c := range codecs {
		if !containsFold(shift, c) {
			all = false
		}
	}
	if all {
		return codecs
	}
	for containsFold(shift, codecs[0]) {
		codecs = append(codecs[1:], codecs[0])
	}
	return codecs
}

// encodingOpts is the subset of EncodingOptions the decisions read.
type encodingOpts struct {
	AllowHevcEncoding bool
	AllowAv1Encoding  bool
}

// encodingOptions reads the "encoding" named configuration (defaults as
// EncodingOptions: HEVC and AV1 encoding off).
var encodingOptions = func() encodingOpts {
	var o encodingOpts
	_ = jf.NamedConfig("encoding", &o)
	return o
}

// buildStreamState is StreamingHelpers.GetStreamingState.
func buildStreamState(c *jf.Ctx, r *streamRequest, isHls bool) (*streamState, error) {
	url := c.Path
	if url == "" {
		url = c.Req.Path
	}
	// RequestedUrl = Path.RightPart('.')
	if i := strings.LastIndex(url, "."); i >= 0 {
		url = url[i+1:]
	}
	if r.AudioCodec == "" {
		r.AudioCodec = inferAudioCodec(url)
	}
	st := &streamState{Req: r, RequestedURL: url, UserAgent: c.Header("User-Agent"), IsHls: isHls}
	if r.IsVideo && strings.TrimSpace(r.VideoCodec) != "" {
		st.SupportedVideoCodecs = dlna.Split(r.VideoCodec)
		if len(st.SupportedVideoCodecs) > 0 {
			r.VideoCodec = st.SupportedVideoCodecs[0]
		}
	}
	if strings.TrimSpace(r.AudioCodec) != "" {
		st.SupportedAudioCodecs = dlna.Split(r.AudioCodec)
		r.AudioCodec = firstEncodable(st.SupportedAudioCodecs)
	}
	if strings.TrimSpace(r.SubtitleCodec) != "" {
		st.SupportedSubtitleCodecs = dlna.Split(r.SubtitleCodec)
		if len(st.SupportedSubtitleCodecs) > 0 {
			r.SubtitleCodec = st.SupportedSubtitleCodecs[0]
		}
	}
	it, err := getItem(jf.FormatID(r.ItemID))
	if err != nil {
		return nil, err
	}
	if it == nil {
		return nil, jf.NotFound("Item not found")
	}
	if st.User, err = authorizeStream(c, it, r.PlaySessionID); err != nil {
		return nil, err
	}
	st.IsInputVideo = it.MediaType == "Video"
	var ms *model.MediaSourceInfo
	if strings.TrimSpace(r.LiveStreamID) != "" {
		ms = liveStreamSource(r.LiveStreamID, it.ID)
	}
	if ms == nil {
		// A play session's job only supplies the source of its own item.
		if job := jobFor(r.PlaySessionID); job != nil && job.source != nil && job.itemID == it.ID {
			ms = job.source.Clone()
		}
	}
	if ms == nil {
		sources := playbackSources(it, nil)
		if len(sources) == 0 {
			return nil, jf.NotFound("No media source")
		}
		if r.MediaSourceID == "" {
			ms = sources[0]
		} else {
			for _, s := range sources {
				if s.Id == r.MediaSourceID {
					ms = s
				}
			}
			if ms == nil && jf.FormatID(r.MediaSourceID) == it.ID {
				ms = sources[0]
			}
		}
		if ms == nil {
			return nil, jf.NotFound("Media source not found")
		}
	}
	st.attachMediaSourceInfo(ms, url)

	container := path.Ext(st.RequestedURL)
	if container == "" && (strings.TrimSpace(r.LiveStreamID) != "" || ms.IsInfiniteStream) {
		container = ".ts"
	}
	if r.Container != "" {
		container = r.Container
	}
	if container == "" {
		if r.Static {
			container = dlna.NormalizeMediaSourceFormatIntoSingleContainer(st.InputContainer, nil, model.DlnaAudio, nil)
		} else {
			container = st.outputFileExtension()
		}
	}
	st.OutputAudioCodec = r.AudioCodec
	st.OutputContainer = strings.TrimPrefix(container, ".")
	st.OutputAudioChannels = st.numAudioChannels(st.AudioStream, st.OutputAudioCodec)
	if containsExact(losslessAudioCodecs, st.OutputAudioCodec) {
		br := 0
		if st.AudioStream != nil && st.AudioStream.BitRate != nil {
			br = *st.AudioStream.BitRate
		}
		st.OutputAudioBitrate = &br
	} else {
		br := 0
		if v := audioBitrateParam(r.AudioBitRate, r.AudioCodec, st.AudioStream, st.OutputAudioChannels); v != nil {
			br = *v
		}
		st.OutputAudioBitrate = &br
	}
	if r.IsVideo {
		st.OutputVideoCodec = r.VideoCodec
		vb := videoBitrateParamValue(r, st.VideoStream, st.OutputVideoCodec)
		st.OutputVideoBitrate = &vb
		st.tryStreamCopy()
		if isHls && isCopy(st.OutputVideoCodec) && st.VideoStream != nil {
			// A background index can finish after a fixed-length playlist has
			// been issued. Keep its segments on that playlist's clock.
			if c.Param("playlistId") != "main" {
				st.remuxDurations = st.indexedHLSPlan()
			}
			if len(st.remuxDurations) > 0 {
				return st, nil
			}
			// Without a source index, force keyframes at the advertised boundaries.
			st.OutputVideoCodec = hlsVideoEncoder(st.SupportedVideoCodecs)
			if deref(st.OutputVideoBitrate) == 0 && st.VideoStream.BitRate != nil {
				v := ScaleBitrate(*st.VideoStream.BitRate, st.VideoStream.Codec, st.OutputVideoCodec)
				st.OutputVideoBitrate = &v
			}
		}
		if !isCopy(st.OutputVideoCodec) && st.OutputVideoBitrate != nil {
			noRes := r.Width == nil && r.Height == nil && r.MaxWidth == nil && r.MaxHeight == nil
			if noRes && st.VideoStream != nil && r.VideoBitRate != nil && st.VideoStream.BitRate != nil && *r.VideoBitRate >= *st.VideoStream.BitRate {
				if st.VideoStream.Width != nil || st.VideoStream.Height != nil {
					r.MaxWidth, r.MaxHeight = st.VideoStream.Width, st.VideoStream.Height
				}
			} else {
				var inBr *int
				if st.VideoStream != nil {
					inBr = st.VideoStream.BitRate
				}
				h264 := ScaleBitrate(*st.OutputVideoBitrate, st.ActualOutputVideoCodec(), "h264")
				r.MaxWidth, r.MaxHeight = dlna.NormalizeResolution(inBr, *st.OutputVideoBitrate, h264, r.MaxWidth, r.MaxHeight, st.TargetFramerate(), false)
			}
		}
		if st.AudioStream != nil && !isCopy(st.OutputAudioCodec) && strings.EqualFold(st.AudioStream.Codec, st.OutputAudioCodec) && st.OutputAudioBitrate != nil {
			st.OutputAudioCodec = ""
			for _, c := range st.SupportedAudioCodecs {
				if !containsExact(losslessAudioCodecs, c) && canEncodeAudio(c) {
					st.OutputAudioCodec = c
					break
				}
			}
		}
	}
	return st, nil
}

func firstEncodable(codecs []string) string {
	for _, c := range codecs {
		if canEncodeAudio(c) {
			return c
		}
	}
	if len(codecs) > 0 {
		return codecs[0]
	}
	return ""
}

// attachMediaSourceInfo is EncodingHelper.AttachMediaSourceInfo.
func (st *streamState) attachMediaSourceInfo(ms *model.MediaSourceInfo, requestedURL string) {
	st.MediaPath = ms.Path
	st.InputProtocol = ms.Protocol
	if ms.EncoderPath != "" && ms.EncoderProtocol != nil {
		st.MediaPath, st.InputProtocol = ms.EncoderPath, *ms.EncoderProtocol
	}
	st.InputContainer = ms.Container
	st.RunTimeTicks = ms.RunTimeTicks
	r := st.Req
	if r.IsVideo {
		if r.VideoCodec == "" {
			if requestedURL == "" {
				requestedURL = "test." + r.Container
			}
			r.VideoCodec = inferVideoCodec(requestedURL)
		}
		st.VideoStream = pickStream(ms.MediaStreams, r.VideoStreamIndex, model.StreamVideo, true)
		st.SubtitleStream = pickStream(ms.MediaStreams, r.SubtitleStreamIndex, model.StreamSubtitle, false)
		st.SubtitleDeliveryMethod = r.SubtitleMethod
		st.AudioStream = pickStream(ms.MediaStreams, r.AudioStreamIndex, model.StreamAudio, true)
		if st.AudioStream != nil && st.AudioStream.IsExternal {
			// The host transcoder reads one input file, so an external
			// audio track (a sidecar file) cannot be muxed in. Use the
			// default embedded track rather than produce silent video; the
			// StreamBuilder reports AudioIsExternal as the transcode reason.
			st.AudioStream = embeddedAudioStream(ms.MediaStreams)
		}
		// EnforceResolutionLimit
		if r.MaxWidth == nil {
			r.MaxWidth = r.Width
		}
		if r.MaxHeight == nil {
			r.MaxHeight = r.Height
		}
		r.Width, r.Height = nil, nil
		// NormalizeSubtitleEmbed
		if st.SubtitleStream != nil && st.SubtitleDeliveryMethod == model.SubtitleEmbed && strings.EqualFold(st.SubtitleStream.Codec, "DVBSUB") {
			st.SubtitleDeliveryMethod = model.SubtitleEncode
		}
	} else {
		st.AudioStream = pickStream(ms.MediaStreams, nil, model.StreamAudio, true)
	}
	st.MediaSource = ms
	if len(st.SupportedAudioCodecs) > 0 {
		st.SupportedAudioCodecs = shiftAudioCodecs(append([]string{}, st.SupportedAudioCodecs...), st.AudioStream)
		r.AudioCodec = firstEncodable(st.SupportedAudioCodecs)
	}
	if len(st.SupportedVideoCodecs) > 0 {
		st.SupportedVideoCodecs = shiftVideoCodecs(append([]string{}, st.SupportedVideoCodecs...))
		r.VideoCodec = st.SupportedVideoCodecs[0]
	}
}

// outputFileExtension is StreamingHelpers.GetOutputFileExtension.
func (st *streamState) outputFileExtension() string {
	if ext := path.Ext(st.RequestedURL); ext != "" {
		return ext
	}
	if st.Req.IsVideo {
		switch strings.ToLower(st.Req.VideoCodec) {
		case "h264":
			return ".ts"
		case "hevc", "av1":
			return ".mp4"
		case "theora":
			return ".ogv"
		case "vp8", "vp9", "vpx":
			return ".webm"
		case "wmv":
			return ".asf"
		}
	} else {
		switch strings.ToLower(st.Req.AudioCodec) {
		case "aac":
			return ".aac"
		case "mp3":
			return ".mp3"
		case "vorbis":
			return ".ogg"
		case "wma":
			return ".wma"
		}
	}
	if st.MediaSource != nil && st.MediaSource.Container != "" {
		c, _, _ := strings.Cut(st.MediaSource.Container, ",")
		return "." + strings.TrimSpace(c)
	}
	return ".ts"
}

// numAudioChannels is EncodingHelper.GetNumAudioChannelsParam.
func (st *streamState) numAudioChannels(audio *model.MediaStream, outCodec string) *int {
	if audio == nil {
		return nil
	}
	result := st.requestedAudioChannels(outCodec)
	if audio.Channels != nil && *audio.Channels > 0 {
		in := *audio.Channels
		if result == nil || in < *result {
			result = &in
		}
	}
	if !isCopy(outCodec) {
		limit := 8
		switch strings.ToLower(audioEncoder(outCodec)) {
		case "libmp3lame":
			limit = 2
		case "libfdk_aac", "ac3", "eac3", "dca", "mlp", "truehd":
			limit = 6
		}
		if result == nil || limit < *result {
			result = &limit
		}
		if tm := st.Req.TranscodingMaxAudioChannels; tm != nil && *tm < *result {
			result = tm
		}
		if st.IsHls {
			n := *result
			if (n > 2 && n < 6) || n == 7 {
				switch n {
				case 5:
					n = 6
				case 7:
					n = 8
				default:
					n = 2
				}
				result = &n
			}
		}
	}
	return result
}

// audioEncoder is EncodingHelper.GetAudioEncoder (software encoders).
func audioEncoder(codec string) string {
	switch strings.ToLower(codec) {
	case "aac":
		return "aac"
	case "mp3":
		return "libmp3lame"
	case "vorbis":
		return "libvorbis"
	case "opus":
		return "libopus"
	case "flac":
		return "flac"
	case "dts":
		return "dca"
	case "alac":
		return "alac"
	}
	return strings.ToLower(codec)
}

// audioBitrateParam is EncodingHelper.GetAudioBitrateParam.
func audioBitrateParam(requested *int, codec string, audio *model.MediaStream, outChannels *int) *int {
	if audio == nil {
		return nil
	}
	in := deref(audio.Channels)
	out := deref(outChannels)
	br := math.MaxInt32
	if requested != nil {
		br = *requested
	}
	min := func(a, b int) int {
		if a < b {
			return a
		}
		return b
	}
	var v int
	switch strings.ToLower(codec) {
	case "", "aac", "mp3", "opus", "vorbis", "ac3", "eac3":
		switch {
		case in >= 6 && (out >= 6 || out == 0):
			v = min(640000, br)
		case in > 0 && out > 0:
			v = min(out*128000, br)
		case in > 0:
			v = min(in*128000, br)
		default:
			v = min(384000, br)
		}
	case "dts", "dca":
		switch {
		case in >= 6 && (out >= 6 || out == 0):
			v = min(768000, br)
		case in > 0 && out > 0:
			v = min(out*136000, br)
		case in > 0:
			v = min(in*136000, br)
		default:
			v = min(672000, br)
		}
	default:
		ch := 2
		if outChannels != nil {
			ch = *outChannels
		} else if audio.Channels != nil {
			ch = *audio.Channels
		}
		v = 128000 * ch
	}
	return &v
}

func scaleFactor(codec string) float64 {
	switch strings.ToLower(codec) {
	case "h265", "hevc", "vp9":
		return 0.6
	case "av1":
		return 0.5
	}
	return 1
}

// ScaleBitrate is EncodingHelper.ScaleBitrate.
func ScaleBitrate(bitrate int, inCodec, outCodec string) int {
	f := math.Max(scaleFactor(outCodec)/scaleFactor(inCodec), 1)
	switch {
	case bitrate <= 500000:
		f = math.Max(f, 4)
	case bitrate <= 1000000:
		f = math.Max(f, 3)
	case bitrate <= 2000000:
		f = math.Max(f, 2.5)
	case bitrate <= 3000000:
		f = math.Max(f, 2)
	case bitrate >= 30000000:
		f = 1
	}
	return imaging.ToInt32(f * float64(bitrate))
}

// videoBitrateParamValue is EncodingHelper.GetVideoBitrateParamValue.
func videoBitrateParamValue(r *streamRequest, video *model.MediaStream, outCodec string) int {
	br := r.VideoBitRate
	if video != nil {
		upscaling := r.Height != nil && video.Height != nil && *r.Height > *video.Height && r.Width != nil && video.Width != nil && *r.Width > *video.Width
		if !upscaling && br != nil && video.BitRate != nil {
			src := *video.BitRate
			if src <= 2000000 {
				src = imaging.ToInt32(float64(src) * 2.5)
			} else if src <= 3000000 {
				src *= 2
			}
			v := src
			if *br < v {
				v = *br
			}
			br = &v
		}
		if br != nil {
			v := ScaleBitrate(*br, video.Codec, outCodec)
			if r.VideoBitRate != nil && *r.VideoBitRate < v {
				v = *r.VideoBitRate
			}
			br = &v
		}
	}
	v := deref(br)
	if v > math.MaxInt32/2 {
		v = math.MaxInt32 / 2
	}
	return v
}

// tryStreamCopy is EncodingHelper.TryStreamCopy.
func (st *streamState) tryStreamCopy() {
	if st.VideoStream != nil && st.canStreamCopyVideo(st.VideoStream) {
		st.OutputVideoCodec = "copy"
	} else if st.User != nil && !st.User.HasPermission(jf.PermEnableVideoPlaybackTranscoding) {
		st.OutputVideoCodec = "copy"
	}
	if st.AudioStream != nil && st.canStreamCopyAudio(st.AudioStream, st.SupportedAudioCodecs) {
		st.OutputAudioCodec = "copy"
	} else if st.User != nil && !st.User.HasPermission(jf.PermEnableAudioPlaybackTranscoding) {
		st.OutputAudioCodec = "copy"
	}
}

func h264ProfileScore(codec, profile string) int {
	var list []string
	switch strings.ToLower(codec) {
	case "h264":
		list = []string{"constrained baseline", "baseline", "extended", "main", "high", "progressive high", "constrained high", "high 10"}
	case "hevc", "h265":
		list = []string{"main", "main 10"}
	case "av1":
		list = []string{"main", "high", "professional"}
	default:
		return -1
	}
	for i, p := range list {
		if strings.EqualFold(p, profile) || strings.EqualFold(strings.ReplaceAll(p, " ", ""), profile) {
			return i
		}
	}
	return -1
}

// canStreamCopyVideo is EncodingHelper.CanStreamCopyVideo.
func (st *streamState) canStreamCopyVideo(v *model.MediaStream) bool {
	return st.videoCopyReason(v) == ""
}

func (st *streamState) videoCopyReason(v *model.MediaStream) string {
	r := st.Req
	if !r.AllowVideoStreamCopy {
		return "copy disabled"
	}
	if v.IsInterlaced && st.deInterlace(v.Codec, false) {
		return "deinterlacing required"
	}
	if v.IsAnamorphic != nil && *v.IsAnamorphic && r.RequireNonAnamorphic {
		return "anamorphic video"
	}
	if r.SubtitleStreamIndex != nil && *r.SubtitleStreamIndex >= 0 && st.SubtitleDeliveryMethod == model.SubtitleEncode {
		return "subtitle burn-in"
	}
	if strings.EqualFold(v.Codec, "h264") && v.IsAVC != nil && !*v.IsAVC && r.RequireAvc {
		return "AVC required"
	}
	if v.Codec == "" || (len(st.SupportedVideoCodecs) != 0 && !containsFold(st.SupportedVideoCodecs, v.Codec)) {
		return "client codec list"
	}
	if profiles := st.requestedProfiles(v.Codec); len(profiles) > 0 && v.Profile != "" {
		if !containsFold(profiles, strings.ReplaceAll(v.Profile, " ", "")) {
			cur := h264ProfileScore(v.Codec, v.Profile)
			req := h264ProfileScore(v.Codec, profiles[0])
			if cur == -1 || cur > req {
				return "profile"
			}
		}
	}
	if rts := st.requestedRangeTypes(v.Codec); len(rts) > 0 {
		vrt := v.VideoRangeType()
		if vrt == model.RangeTypeUnknown {
			return "unknown dynamic range"
		}
		has := func(t model.VideoRangeType) bool { return containsFold(rts, string(t)) }
		if len(rts) == 1 && has(model.RangeTypeSDR) && vrt != model.RangeTypeSDR {
			return "SDR required"
		}
		if !has(model.RangeTypeDOVI) && vrt == model.RangeTypeDOVI {
			return "Dolby Vision unsupported"
		}
		if !has(vrt) && !((has(model.RangeTypeHDR10) && vrt == model.RangeTypeDOVIWithHDR10) ||
			(has(model.RangeTypeHLG) && vrt == model.RangeTypeDOVIWithHLG) ||
			(has(model.RangeTypeSDR) && vrt == model.RangeTypeDOVIWithSDR) ||
			(has(model.RangeTypeHDR10) && vrt == model.RangeTypeHDR10Plus)) {
			// The host cannot strip dynamic HDR metadata, so refuse
			// every case upstream would need to remove it.
			return "dynamic range"
		}
	}
	if r.MaxWidth != nil && (v.Width == nil || *v.Width > *r.MaxWidth) {
		return "width"
	}
	if r.MaxHeight != nil && (v.Height == nil || *v.Height > *r.MaxHeight) {
		return "height"
	}
	fr := r.MaxFramerate
	if fr == nil {
		fr = r.Framerate
	}
	if fr != nil {
		if rf := v.ReferenceFrameRate(); rf == nil || *rf > *fr+0.05 {
			return "frame rate"
		}
	}
	if r.VideoBitRate != nil && (v.BitRate == nil || *v.BitRate > *r.VideoBitRate) {
		if strings.TrimSpace(r.LiveStreamID) == "" || v.BitRate != nil {
			return "bitrate"
		}
	}
	if m := st.requestedVideoBitDepth(v.Codec); m != nil && v.BitDepth != nil && *v.BitDepth > *m {
		return "bit depth"
	}
	if m := st.requestedMaxRefFrames(v.Codec); m != nil && v.RefFrames != nil && *v.RefFrames > *m {
		return "reference frames"
	}
	if lvl, err := strconv.ParseFloat(strings.TrimSpace(st.requestedLevel(v.Codec)), 64); err == nil {
		if v.Level != nil && *v.Level > lvl {
			return "level"
		}
	}
	if strings.EqualFold(st.InputContainer, "avi") && strings.EqualFold(v.Codec, "h264") && !(v.IsAVC != nil && *v.IsAVC) {
		return "AVI input"
	}
	return ""
}

// canStreamCopyAudio is EncodingHelper.CanStreamCopyAudio.
func (st *streamState) canStreamCopyAudio(a *model.MediaStream, supported []string) bool {
	return st.audioCopyReason(a, supported) == ""
}

func (st *streamState) audioCopyReason(a *model.MediaStream, supported []string) string {
	r := st.Req
	if !r.AllowAudioStreamCopy {
		return "copy disabled"
	}
	if a.IsExternal {
		// The host transcoder reads a single input file; an external
		// audio track cannot be copied into it.
		return "external track"
	}
	if m := st.requestedAudioBitDepth(a.Codec); m != nil && a.BitDepth != nil && *a.BitDepth > *m {
		return "bit depth"
	}
	if a.Codec == "" || !containsFold(supported, a.Codec) {
		return "client codec list"
	}
	if ch := st.requestedAudioChannels(a.Codec); ch != nil {
		if a.Channels == nil || *a.Channels <= 0 || *a.Channels > *ch {
			return "channel limit"
		}
	}
	if r.AudioSampleRate != nil {
		if a.SampleRate == nil || *a.SampleRate <= 0 || *a.SampleRate > *r.AudioSampleRate {
			return "sample rate"
		}
	}
	if r.AudioBitRate != nil && a.BitRate != nil && *a.BitRate > *r.AudioBitRate {
		return "bitrate"
	}
	if !r.EnableAutoStreamCopy {
		return "automatic copy disabled"
	}
	return ""
}

// ---- host transcode mapping ----

// hostContainer maps a Jellyfin output container onto the host's set
// (mp4 fragmented, mkv, webm, ts, mp3, aac, flac, ogg, opus).
func hostContainer(c string, isVideo bool) string {
	switch strings.ToLower(c) {
	case "mp4", "m4v", "mov", "m4a", "m4b", "fmp4":
		return "mp4"
	case "mkv", "matroska", "mka":
		return "mkv"
	case "webm", "webma":
		return "webm"
	case "ts", "mpegts", "m2ts", "mts":
		return "ts"
	case "mp3":
		return "mp3"
	case "aac":
		return "aac"
	case "flac":
		return "flac"
	case "ogg", "oga", "ogv":
		return "ogg"
	case "opus":
		return "opus"
	}
	if isVideo {
		return "ts"
	}
	return "mp3"
}

// hostVideoCodec maps the output video codec (copy, h264, hevc, vp9, av1).
func hostVideoCodec(c string) string {
	switch strings.ToLower(c) {
	case "copy":
		return "copy"
	case "hevc", "h265":
		return "hevc"
	case "vp9":
		return "vp9"
	case "av1":
		return "av1"
	}
	return "h264"
}

// hostAudioCodec maps the output audio codec (copy, aac, mp3, opus, flac, ac3).
func hostAudioCodec(c string, container string) string {
	switch strings.ToLower(c) {
	case "copy":
		return "copy"
	case "mp3":
		return "mp3"
	case "opus", "vorbis":
		return "opus"
	case "flac", "alac":
		return "flac"
	case "ac3", "eac3":
		return "ac3"
	case "aac":
		return "aac"
	}
	switch hostContainer(container, false) {
	case "mp3":
		return "mp3"
	case "flac":
		return "flac"
	case "ogg", "opus", "webm":
		return "opus"
	}
	return "aac"
}

// transcodeBody turns the state into the host's typed ffmpeg request.
func (st *streamState) transcodeBody(jobID, output string) *wasmserver.TranscodeBody {
	r := st.Req
	b := &wasmserver.TranscodeBody{JobID: jobID, Path: st.MediaPath, Output: output}
	if output == "hls" {
		if len(st.remuxDurations) > 0 {
			b.Output = "hls-remux"
			if !isCopy(st.OutputAudioCodec) {
				b.Output = "hls-audio"
			}
		}
		b.Container = "ts"
		if strings.EqualFold(r.SegmentContainer, "mp4") {
			b.Container = "mp4"
		}
	} else {
		b.Container = hostContainer(st.OutputContainer, r.IsVideo)
	}
	if output != "hls" && r.StartTimeTicks != nil && *r.StartTimeTicks > 0 {
		b.StartSeconds = float64(*r.StartTimeTicks) / 1e7
	}
	if r.IsVideo && st.VideoStream != nil {
		b.VideoCodec = hostVideoCodec(st.OutputVideoCodec)
		if output == "hls" && b.VideoCodec == "copy" && len(st.remuxDurations) == 0 {
			// Without a native index the playlist needs forced keyframes.
			b.VideoCodec = hostVideoCodec(hlsVideoEncoder(st.SupportedVideoCodecs))
		}
		idx := st.VideoStream.Index
		b.VideoStream = &idx
		if !isCopy(st.OutputVideoCodec) {
			if st.OutputVideoBitrate != nil && *st.OutputVideoBitrate > 0 {
				b.VideoBitrate = int64(*st.OutputVideoBitrate)
			}
			b.MaxWidth, b.MaxHeight = deref(r.MaxWidth), deref(r.MaxHeight)
			if f := r.MaxFramerate; f != nil {
				b.MaxFramerate = float64(*f)
			} else if f := r.Framerate; f != nil {
				b.MaxFramerate = float64(*f)
			}
			if st.SubtitleStream != nil && st.SubtitleDeliveryMethod == model.SubtitleEncode && !st.SubtitleStream.IsExternal {
				si := st.SubtitleStream.Index
				b.BurnSubtitle = &si
			}
		}
	}
	if st.AudioStream != nil && !st.AudioStream.IsExternal {
		b.AudioCodec = hostAudioCodec(st.OutputAudioCodec, st.OutputContainer)
		idx := st.AudioStream.Index
		b.AudioStream = &idx
		if !isCopy(st.OutputAudioCodec) {
			if st.OutputAudioBitrate != nil && *st.OutputAudioBitrate > 0 {
				b.AudioBitrate = int64(*st.OutputAudioBitrate)
			}
			b.AudioChannels = deref(st.OutputAudioChannels)
		}
	}
	return b
}

// paramsHash identifies an encoding configuration (jobs with the same play
// session but different parameters, e.g. a bitrate variant, get their own
// host job).
func paramsHash(b *wasmserver.TranscodeBody) string {
	c := *b
	c.JobID, c.SegmentIndex, c.StartSeconds = "", 0, 0
	h := native.SHA1.Sum([]byte(strings.Join([]string{c.Path, c.Output, c.Container, c.VideoCodec, c.AudioCodec,
		strconv.FormatInt(c.VideoBitrate, 10), strconv.FormatInt(c.AudioBitrate, 10), strconv.Itoa(c.AudioChannels),
		strconv.Itoa(c.MaxWidth), strconv.Itoa(c.MaxHeight), strconv.FormatFloat(c.MaxFramerate, 'f', 3, 64),
		ip(c.VideoStream), ip(c.AudioStream), ip(c.BurnSubtitle), strconv.FormatFloat(c.SegmentSeconds, 'f', 3, 64), c.SegmentFormat}, "|")))
	return hex.EncodeToString(h[:4])
}

func ip(p *int) string {
	if p == nil {
		return "-"
	}
	return strconv.Itoa(*p)
}

// ---- mime types (MediaBrowser.Model/Net/MimeTypes.cs) ----

var mimeTypes = map[string]string{
	".3gp": "video/3gpp", ".asf": "video/x-ms-asf", ".avi": "video/x-msvideo", ".flv": "video/x-flv", ".f4v": "video/mp4",
	".m2ts": "video/mp2t", ".mts": "video/mp2t", ".m2t": "video/mp2t", ".ts": "video/mp2t", ".mpegts": "video/mp2t",
	".m4v": "video/x-m4v", ".mkv": "video/x-matroska", ".mk3d": "video/x-matroska", ".mov": "video/quicktime",
	".mp4": "video/mp4", ".mpg": "video/mpeg", ".mpeg": "video/mpeg", ".m2v": "video/mpeg", ".ogv": "video/ogg", ".ogm": "video/ogg",
	".vob": "video/dvd", ".webm": "video/webm", ".wmv": "video/x-ms-wmv", ".wtv": "video/x-ms-wtv", ".divx": "video/divx",
	".iso": "application/octet-stream", ".m3u8": "application/x-mpegURL",
	".aac": "audio/aac", ".ac3": "audio/ac3", ".ape": "audio/x-ape", ".dsf": "audio/dsf", ".flac": "audio/flac", ".m4a": "audio/mp4",
	".m4b": "audio/mp4", ".mp3": "audio/mpeg", ".oga": "audio/ogg", ".ogg": "audio/ogg", ".opus": "audio/ogg", ".wav": "audio/wav",
	".wma": "audio/x-ms-wma", ".webma": "audio/webm", ".wv": "audio/x-wavpack", ".mka": "audio/x-matroska", ".vorbis": "audio/vorbis",
	".srt": "application/x-subrip", ".vtt": "text/vtt", ".ass": "text/x-ssa", ".ssa": "text/x-ssa", ".sub": "text/plain",
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp",
	".bmp": "image/bmp", ".svg": "image/svg+xml", ".tbn": "image/jpeg", ".ico": "image/vnd.microsoft.icon", ".tif": "image/tiff", ".tiff": "image/tiff",
	".txt": "text/plain", ".lrc": "text/plain", ".json": "application/json", ".xml": "application/xml",
	".ttf": "font/ttf", ".otf": "font/otf", ".woff": "font/woff", ".woff2": "font/woff2",
}

// MimeType is MimeTypes.GetMimeType(path) (with the octet-stream fallback).
func MimeType(p string) string {
	ext := strings.ToLower(path.Ext(p))
	if ext == "" && !strings.Contains(p, "/") && !strings.HasPrefix(p, ".") {
		ext = "." + strings.ToLower(p)
	}
	if m, ok := mimeTypes[ext]; ok {
		return m
	}
	return "application/octet-stream"
}

// hlsVideoEncoder picks the first requested codec the host encodes.
func hlsVideoEncoder(supported []string) string {
	for _, c := range supported {
		switch strings.ToLower(c) {
		case "h264", "hevc", "h265", "vp9", "av1":
			return hostVideoCodec(c)
		}
	}
	return "h264"
}
