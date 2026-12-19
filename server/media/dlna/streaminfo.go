// Port of MediaBrowser.Model/Dlna/StreamInfo.cs and SubtitleStreamInfo.cs.
package dlna

import (
	"strconv"
	"strings"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/media/imaging"
	"github.com/amitbet/jellyfin-server/server/model"
)

// options is Dictionary<string,string>(OrdinalIgnoreCase) with insertion
// order (what Dictionary enumeration yields without removals).
type options struct {
	keys []string
	vals map[string]string // lower-case key → value
}

func (o *options) set(k, v string) {
	if o.vals == nil {
		o.vals = map[string]string{}
	}
	lk := strings.ToLower(k)
	if _, ok := o.vals[lk]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[lk] = v
}

func (o *options) get(k string) (string, bool) {
	v, ok := o.vals[strings.ToLower(k)]
	return v, ok
}

// StreamInfo is MediaBrowser.Model/Dlna/StreamInfo.cs.
type StreamInfo struct {
	ItemID                              string
	PlayMethod                          model.PlayMethod // C# default Transcode
	Context                             model.EncodingContext
	MediaType                           model.DlnaProfileType
	Container                           string
	SubProtocol                         model.MediaStreamProtocol
	StartPositionTicks                  int64
	SegmentLength                       *int
	MinSegments                         *int
	BreakOnNonKeyFrames                 bool
	RequireAvc                          bool
	RequireNonAnamorphic                bool
	CopyTimestamps                      bool
	EnableMpegtsM2TsMode                bool
	EnableSubtitlesInManifest           bool
	AudioCodecs                         []string
	VideoCodecs                         []string
	AudioStreamIndex                    *int
	SubtitleStreamIndex                 *int
	TranscodingMaxAudioChannels         *int
	GlobalMaxAudioChannels              *int
	AudioBitrate                        *int
	AudioSampleRate                     *int
	VideoBitrate                        *int
	MaxWidth                            *int
	MaxHeight                           *int
	MaxFramerate                        *float32
	DeviceProfile                       *model.DeviceProfile
	DeviceProfileID                     string
	DeviceID                            string
	RunTimeTicks                        *int64
	TranscodeSeekInfo                   model.TranscodeSeekInfo
	EstimateContentLength               bool
	MediaSource                         *model.MediaSourceInfo
	SubtitleCodecs                      []string
	SubtitleDeliveryMethod              model.SubtitleDeliveryMethod
	SubtitleFormat                      string
	PlaySessionID                       string
	TranscodeReasons                    model.TranscodeReason
	EnableAudioVbrEncoding              bool
	AlwaysBurnInSubtitleWhenTranscoding bool

	streamOptions options
}

func newStreamInfo() *StreamInfo {
	return &StreamInfo{PlayMethod: model.PlayTranscode, AudioCodecs: []string{}, VideoCodecs: []string{}, SubtitleCodecs: []string{},
		SubProtocol: model.StreamProtocolHTTP, TranscodeSeekInfo: model.SeekAuto, SubtitleDeliveryMethod: model.SubtitleEncode}
}

// MediaSourceID is MediaSource?.Id.
func (s *StreamInfo) MediaSourceID() string {
	if s.MediaSource == nil {
		return ""
	}
	return s.MediaSource.Id
}

// IsDirectStream: not a DVD/BluRay folder and DirectStream or DirectPlay.
func (s *StreamInfo) IsDirectStream() bool {
	if s.MediaSource != nil && s.MediaSource.VideoType != nil &&
		(*s.MediaSource.VideoType == model.VideoTypeDvd || *s.MediaSource.VideoType == model.VideoTypeBluRay) {
		return false
	}
	return s.PlayMethod == model.PlayDirectStream || s.PlayMethod == model.PlayDirectPlay
}

// TargetAudioStream is MediaSource?.GetDefaultAudioStream(AudioStreamIndex).
func (s *StreamInfo) TargetAudioStream() *model.MediaStream {
	if s.MediaSource == nil {
		return nil
	}
	return s.MediaSource.GetDefaultAudioStream(s.AudioStreamIndex)
}

// TargetVideoStream is MediaSource?.VideoStream.
func (s *StreamInfo) TargetVideoStream() *model.MediaStream {
	if s.MediaSource == nil {
		return nil
	}
	return s.MediaSource.VideoStream()
}

// SetOption sets "qualifier-name" (or name) in StreamOptions.
func (s *StreamInfo) SetOption(qualifier, name, value string) {
	if qualifier == "" {
		s.streamOptions.set(name, value)
	} else {
		s.streamOptions.set(qualifier+"-"+name, value)
	}
}

// GetOption reads "qualifier-name", falling back to name.
func (s *StreamInfo) GetOption(qualifier, name string) string {
	v, _ := s.streamOptions.get(qualifier + "-" + name)
	if v == "" {
		v, _ = s.streamOptions.get(name)
	}
	return v
}

// StreamOptions returns the options in insertion order.
func (s *StreamInfo) StreamOptions() [][2]string {
	out := make([][2]string, 0, len(s.streamOptions.keys))
	for _, k := range s.streamOptions.keys {
		v, _ := s.streamOptions.get(k)
		out = append(out, [2]string{k, v})
	}
	return out
}

func (s *StreamInfo) firstOrEmpty(l []string) string {
	if len(l) == 0 {
		return ""
	}
	return l[0]
}

// TargetAudioCodec is StreamInfo.TargetAudioCodec.
func (s *StreamInfo) TargetAudioCodec() []string {
	in := ""
	if st := s.TargetAudioStream(); st != nil {
		in = st.Codec
	}
	if s.IsDirectStream() {
		if in == "" {
			return []string{}
		}
		return []string{in}
	}
	for _, c := range s.AudioCodecs {
		if strings.EqualFold(c, in) {
			if c == "" {
				return []string{}
			}
			return []string{c}
		}
	}
	return s.AudioCodecs
}

// TargetVideoCodec is StreamInfo.TargetVideoCodec.
func (s *StreamInfo) TargetVideoCodec() []string {
	in := ""
	if st := s.TargetVideoStream(); st != nil {
		in = st.Codec
	}
	if s.IsDirectStream() {
		if in == "" {
			return []string{}
		}
		return []string{in}
	}
	for _, c := range s.VideoCodecs {
		if strings.EqualFold(c, in) {
			if c == "" {
				return []string{}
			}
			return []string{c}
		}
	}
	return s.VideoCodecs
}

// TargetVideoBitDepth is StreamInfo.TargetVideoBitDepth.
func (s *StreamInfo) TargetVideoBitDepth() *int {
	vs := s.TargetVideoStream()
	if s.IsDirectStream() || s.firstOrEmpty(s.TargetVideoCodec()) == "" {
		if vs == nil {
			return nil
		}
		return vs.BitDepth
	}
	return s.GetTargetVideoBitDepth(s.firstOrEmpty(s.TargetVideoCodec()))
}

// TargetVideoLevel is StreamInfo.TargetVideoLevel.
func (s *StreamInfo) TargetVideoLevel() *float64 {
	vs := s.TargetVideoStream()
	if s.IsDirectStream() || s.firstOrEmpty(s.TargetVideoCodec()) == "" {
		if vs == nil {
			return nil
		}
		return vs.Level
	}
	return s.GetTargetVideoLevel(s.firstOrEmpty(s.TargetVideoCodec()))
}

// TargetVideoProfile is StreamInfo.TargetVideoProfile.
func (s *StreamInfo) TargetVideoProfile() string {
	vs := s.TargetVideoStream()
	if s.IsDirectStream() || s.firstOrEmpty(s.TargetVideoCodec()) == "" {
		if vs == nil {
			return ""
		}
		return vs.Profile
	}
	return s.GetOption(s.firstOrEmpty(s.TargetVideoCodec()), "profile")
}

// TargetVideoRangeType is StreamInfo.TargetVideoRangeType.
func (s *StreamInfo) TargetVideoRangeType() model.VideoRangeType {
	vs := s.TargetVideoStream()
	if !s.IsDirectStream() {
		if c := s.firstOrEmpty(s.TargetVideoCodec()); c != "" {
			if v, ok := model.ParseEnum(s.GetOption(c, "rangetype"), model.VideoRangeTypeNames); ok {
				return model.VideoRangeType(v)
			}
		}
	}
	if vs == nil {
		return model.RangeTypeUnknown
	}
	return vs.VideoRangeType()
}

// TargetAudioChannels is StreamInfo.TargetAudioChannels (the C# reads the
// maxrefframes option here; kept as upstream).
func (s *StreamInfo) TargetAudioChannels() *int {
	as := s.TargetAudioStream()
	if s.IsDirectStream() || s.firstOrEmpty(s.TargetAudioCodec()) == "" {
		if as == nil {
			return nil
		}
		return as.Channels
	}
	return s.GetTargetRefFrames(s.firstOrEmpty(s.TargetAudioCodec()))
}

// TargetAudioBitrate is StreamInfo.TargetAudioBitrate.
func (s *StreamInfo) TargetAudioBitrate() *int {
	if s.AudioBitrate != nil && !s.IsDirectStream() {
		return s.AudioBitrate
	}
	if as := s.TargetAudioStream(); as != nil {
		return as.BitRate
	}
	return nil
}

// TargetVideoBitrate is StreamInfo.TargetVideoBitrate.
func (s *StreamInfo) TargetVideoBitrate() *int {
	if s.VideoBitrate != nil && !s.IsDirectStream() {
		return s.VideoBitrate
	}
	if vs := s.TargetVideoStream(); vs != nil {
		return vs.BitRate
	}
	return nil
}

// TargetFramerate is StreamInfo.TargetFramerate.
func (s *StreamInfo) TargetFramerate() *float32 {
	if s.MaxFramerate != nil && !s.IsDirectStream() {
		return s.MaxFramerate
	}
	if vs := s.TargetVideoStream(); vs != nil {
		return vs.ReferenceFrameRate()
	}
	return nil
}

// TargetWidth is StreamInfo.TargetWidth.
func (s *StreamInfo) TargetWidth() *int {
	vs := s.TargetVideoStream()
	if vs != nil && vs.Width != nil && vs.Height != nil {
		sz := imaging.Resize(imaging.Size{Width: *vs.Width, Height: *vs.Height}, 0, 0, deref(s.MaxWidth), deref(s.MaxHeight))
		return &sz.Width
	}
	return s.MaxWidth
}

// TargetHeight is StreamInfo.TargetHeight.
func (s *StreamInfo) TargetHeight() *int {
	vs := s.TargetVideoStream()
	if vs != nil && vs.Width != nil && vs.Height != nil {
		sz := imaging.Resize(imaging.Size{Width: *vs.Width, Height: *vs.Height}, 0, 0, deref(s.MaxWidth), deref(s.MaxHeight))
		return &sz.Height
	}
	return s.MaxHeight
}

// TargetAudioSampleRate is StreamInfo.TargetAudioSampleRate.
func (s *StreamInfo) TargetAudioSampleRate() *int {
	if s.AudioSampleRate != nil && !s.IsDirectStream() {
		return s.AudioSampleRate
	}
	if as := s.TargetAudioStream(); as != nil {
		return as.SampleRate
	}
	return nil
}

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// GetTargetVideoBitDepth reads the videobitdepth option.
func (s *StreamInfo) GetTargetVideoBitDepth(codec string) *int {
	if n, ok := parseInt(s.GetOption(codec, "videobitdepth")); ok {
		return &n
	}
	return nil
}

// GetTargetAudioBitDepth reads the audiobitdepth option.
func (s *StreamInfo) GetTargetAudioBitDepth(codec string) *int {
	if n, ok := parseInt(s.GetOption(codec, "audiobitdepth")); ok {
		return &n
	}
	return nil
}

// GetTargetVideoLevel reads the level option.
func (s *StreamInfo) GetTargetVideoLevel(codec string) *float64 {
	v := strings.TrimSpace(s.GetOption(codec, "level"))
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return &f
	}
	return nil
}

// GetTargetRefFrames reads the maxrefframes option.
func (s *StreamInfo) GetTargetRefFrames(codec string) *int {
	if n, ok := parseInt(s.GetOption(codec, "maxrefframes")); ok {
		return &n
	}
	return nil
}

// GetTargetAudioChannels is StreamInfo.GetTargetAudioChannels.
func (s *StreamInfo) GetTargetAudioChannels(codec string) *int {
	def := s.GlobalMaxAudioChannels
	if def == nil {
		def = s.TranscodingMaxAudioChannels
	}
	v := s.GetOption(codec, "audiochannels")
	if v == "" {
		return def
	}
	if n, ok := parseInt(v); ok {
		if def != nil && *def < n {
			n = *def
		}
		return &n
	}
	return def
}

func formatFloat32(f float32) string { return strconv.FormatFloat(float64(f), 'g', -1, 32) }

func boolString(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// ToURL is StreamInfo.ToUrl.
func (s *StreamInfo) ToURL(baseURL, accessToken, query string) string {
	var sb strings.Builder
	if baseURL != "" {
		sb.WriteString(strings.TrimRight(baseURL, "/"))
	}
	if s.MediaType == model.DlnaAudio {
		sb.WriteString("/audio/")
	} else {
		sb.WriteString("/videos/")
	}
	itemID := jf.DashedID(s.ItemID)
	if itemID == "" {
		itemID = "00000000-0000-0000-0000-000000000000"
	}
	sb.WriteString(itemID)
	if s.SubProtocol == model.StreamProtocolHLS {
		sb.WriteString("/master.m3u8?")
	} else {
		sb.WriteString("/stream")
		if s.Container != "" {
			sb.WriteString("." + s.Container)
		}
		sb.WriteString("?")
	}
	add := func(k, v string) { sb.WriteString("&" + k + "=" + v) }
	if s.DeviceProfileID != "" {
		add("DeviceProfileId", s.DeviceProfileID)
	}
	if s.DeviceID != "" {
		add("DeviceId", s.DeviceID)
	}
	if s.MediaSourceID() != "" {
		add("MediaSourceId", s.MediaSourceID())
	}
	direct := s.IsDirectStream()
	if direct {
		add("Static", "true")
	}
	if len(s.VideoCodecs) != 0 {
		add("VideoCodec", strings.Join(s.VideoCodecs, ","))
	}
	if len(s.AudioCodecs) != 0 {
		add("AudioCodec", strings.Join(s.AudioCodecs, ","))
	}
	if s.AudioStreamIndex != nil {
		add("AudioStreamIndex", strconv.Itoa(*s.AudioStreamIndex))
	}
	if s.SubtitleStreamIndex != nil && (s.AlwaysBurnInSubtitleWhenTranscoding || s.SubtitleDeliveryMethod != model.SubtitleExternal) && *s.SubtitleStreamIndex != -1 {
		add("SubtitleStreamIndex", strconv.Itoa(*s.SubtitleStreamIndex))
	}
	if s.VideoBitrate != nil {
		add("VideoBitrate", strconv.Itoa(*s.VideoBitrate))
	}
	if s.AudioBitrate != nil {
		add("AudioBitrate", strconv.Itoa(*s.AudioBitrate))
	}
	if s.AudioSampleRate != nil {
		add("AudioSampleRate", strconv.Itoa(*s.AudioSampleRate))
	}
	if s.MaxFramerate != nil {
		add("MaxFramerate", formatFloat32(*s.MaxFramerate))
	}
	if s.MaxWidth != nil {
		add("MaxWidth", strconv.Itoa(*s.MaxWidth))
	}
	if s.MaxHeight != nil {
		add("MaxHeight", strconv.Itoa(*s.MaxHeight))
	}
	if s.SubProtocol == model.StreamProtocolHLS {
		if s.Container != "" {
			add("SegmentContainer", s.Container)
		}
		if s.SegmentLength != nil {
			add("SegmentLength", strconv.Itoa(*s.SegmentLength))
		}
		if s.MinSegments != nil {
			add("MinSegments", strconv.Itoa(*s.MinSegments))
		}
		add("BreakOnNonKeyFrames", boolString(s.BreakOnNonKeyFrames))
	} else if s.StartPositionTicks != 0 {
		add("StartTimeTicks", strconv.FormatInt(s.StartPositionTicks, 10))
	}
	if s.PlaySessionID != "" {
		add("PlaySessionId", s.PlaySessionID)
	}
	if accessToken != "" {
		add("ApiKey", accessToken)
	}
	if s.MediaSource != nil && s.MediaSource.LiveStreamId != "" {
		add("LiveStreamId", s.MediaSource.LiveStreamId)
	}
	if !direct {
		if s.RequireNonAnamorphic {
			add("RequireNonAnamorphic", boolString(s.RequireNonAnamorphic))
		}
		if s.TranscodingMaxAudioChannels != nil {
			add("TranscodingMaxAudioChannels", strconv.Itoa(*s.TranscodingMaxAudioChannels))
		}
		if s.EnableSubtitlesInManifest {
			add("EnableSubtitlesInManifest", boolString(s.EnableSubtitlesInManifest))
		}
		if s.EnableMpegtsM2TsMode {
			add("EnableMpegtsM2TsMode", boolString(s.EnableMpegtsM2TsMode))
		}
		if s.EstimateContentLength {
			add("EstimateContentLength", boolString(s.EstimateContentLength))
		}
		if s.TranscodeSeekInfo != "" && s.TranscodeSeekInfo != model.SeekAuto {
			add("TranscodeSeekInfo", string(s.TranscodeSeekInfo))
		}
		if s.CopyTimestamps {
			add("CopyTimestamps", boolString(s.CopyTimestamps))
		}
		add("RequireAvc", strings.ToLower(boolString(s.RequireAvc)))
		add("EnableAudioVbrEncoding", strings.ToLower(boolString(s.EnableAudioVbrEncoding)))
	}
	if s.MediaSource != nil && s.MediaSource.ETag != "" {
		add("Tag", s.MediaSource.ETag)
	}
	if s.SubtitleStreamIndex != nil && s.SubtitleDeliveryMethod != model.SubtitleExternal {
		add("SubtitleMethod", string(s.SubtitleDeliveryMethod))
	}
	if s.SubtitleStreamIndex != nil && s.SubtitleDeliveryMethod == model.SubtitleEmbed && len(s.SubtitleCodecs) != 0 {
		add("SubtitleCodec", strings.Join(s.SubtitleCodecs, ","))
	}
	for _, kv := range s.StreamOptions() {
		sb.WriteString("&" + kv[0] + "=" + strings.ReplaceAll(kv[1], " ", ""))
	}
	if reasons := s.TranscodeReasons.Names(); !direct && len(reasons) > 0 {
		add("TranscodeReasons", strings.Join(reasons, ","))
	}
	sb.WriteString(query)
	return sb.String()
}

// SubtitleStreamInfo is MediaBrowser.Model/Dlna/SubtitleStreamInfo.cs.
type SubtitleStreamInfo struct {
	URL            string
	Language       string
	Name           string
	IsForced       bool
	Format         string
	DisplayTitle   string
	Index          int
	DeliveryMethod model.SubtitleDeliveryMethod
	IsExternalURL  bool
}

// GetSubtitleProfiles is StreamInfo.GetSubtitleProfiles.
func (s *StreamInfo) GetSubtitleProfiles(ts TranscoderSupport, includeSelectedTrackOnly, enableAllProfiles bool, baseURL, accessToken string) []SubtitleStreamInfo {
	if s.MediaSource == nil {
		return nil
	}
	var list []SubtitleStreamInfo
	start := int64(0)
	if s.SubProtocol != model.StreamProtocolHLS && s.PlayMethod == model.PlayTranscode && !s.CopyTimestamps {
		start = s.StartPositionTicks
	}
	if s.SubtitleStreamIndex != nil {
		for _, st := range s.MediaSource.MediaStreams {
			if st.Type == model.StreamSubtitle && st.Index == *s.SubtitleStreamIndex {
				list = s.addSubtitleProfiles(list, st, ts, enableAllProfiles, baseURL, accessToken, start)
			}
		}
	}
	if !includeSelectedTrackOnly {
		for _, st := range s.MediaSource.MediaStreams {
			if st.Type == model.StreamSubtitle && (s.SubtitleStreamIndex == nil || st.Index != *s.SubtitleStreamIndex) {
				list = s.addSubtitleProfiles(list, st, ts, enableAllProfiles, baseURL, accessToken, start)
			}
		}
	}
	return list
}

func (s *StreamInfo) addSubtitleProfiles(list []SubtitleStreamInfo, st *model.MediaStream, ts TranscoderSupport, all bool, baseURL, token string, start int64) []SubtitleStreamInfo {
	if all {
		for _, p := range s.DeviceProfile.SubtitleProfiles {
			if info := s.getSubtitleStreamInfo(st, baseURL, token, start, []model.SubtitleProfile{p}, ts); info != nil {
				list = append(list, *info)
			}
		}
		return list
	}
	if info := s.getSubtitleStreamInfo(st, baseURL, token, start, s.DeviceProfile.SubtitleProfiles, ts); info != nil {
		list = append(list, *info)
	}
	return list
}

func (s *StreamInfo) getSubtitleStreamInfo(st *model.MediaStream, baseURL, token string, start int64, profiles []model.SubtitleProfile, ts TranscoderSupport) *SubtitleStreamInfo {
	if s.MediaSource == nil {
		return nil
	}
	proto := s.SubProtocol
	sp := GetSubtitleProfile(s.MediaSource, st, profiles, s.PlayMethod, ts, s.Container, &proto)
	info := &SubtitleStreamInfo{
		IsForced: st.IsForced, Language: st.Language, Name: or(st.Language, "Unknown"),
		Format: sp.Format, Index: st.Index, DeliveryMethod: sp.Method, DisplayTitle: st.DisplayTitle(),
	}
	if info.DeliveryMethod == model.SubtitleExternal {
		if s.MediaSource.Protocol == model.ProtocolFile || !strings.EqualFold(st.Codec, sp.Format) || !st.IsExternal {
			info.URL = baseURL + "/Videos/" + jf.DashedID(s.ItemID) + "/" + s.MediaSourceID() + "/Subtitles/" +
				strconv.Itoa(st.Index) + "/" + strconv.FormatInt(start, 10) + "/Stream." + sp.Format
			if token != "" {
				info.URL += "?ApiKey=" + token
			}
			info.IsExternalURL = false
		} else {
			info.URL = st.Path
			info.IsExternalURL = true
		}
	}
	return info
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
