// Port of MediaBrowser.Model/Dto/MediaSourceInfo.cs,
// MediaBrowser.Model/Entities/MediaStream.cs, MediaAttachment.cs,
// ChapterInfo.cs and the enums they use (MediaProtocol, MediaSourceType,
// MediaStreamType, VideoType, IsoType, Video3DFormat,
// TransportStreamTimestamp, MediaStreamProtocol, VideoRange,
// VideoRangeType, AudioSpatialFormat, SubtitleDeliveryMethod,
// TranscodeReason, AudioIndexSource, PlayMethod, PlaybackErrorCode).
//
// Owned by the media agent. Cross-package API (stable):
//
//	model.MediaSourceInfo   NewMediaSourceInfo() gives the C# defaults
//	model.MediaStream       MarshalJSON adds the computed C# properties
//	                        (DisplayTitle, VideoRange, VideoRangeType,
//	                        VideoDoViTitle, AudioSpatialFormat,
//	                        IsTextSubtitleStream, ReferenceFrameRate)
//	model.MediaAttachment, model.ChapterInfo
//	model.PlayMethod, model.TranscodeReason (flags; JSON = array of names)
//	model.NormalizeLanguage(code)   ISO 639-2 B → T ("ger" → "deu")
package model

import (
	"encoding/json"
	"math/bits"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amitbet/jellyfin-server/server/jf"
)

// ---- enums ----

// MediaProtocol (MediaBrowser.Model/MediaInfo/MediaProtocol.cs).
type MediaProtocol string

const (
	ProtocolFile MediaProtocol = "File"
	ProtocolHttp MediaProtocol = "Http"
	ProtocolRtmp MediaProtocol = "Rtmp"
	ProtocolRtsp MediaProtocol = "Rtsp"
	ProtocolUdp  MediaProtocol = "Udp"
	ProtocolRtp  MediaProtocol = "Rtp"
	ProtocolFtp  MediaProtocol = "Ftp"
)

var mediaProtocolNames = []string{"File", "Http", "Rtmp", "Rtsp", "Udp", "Rtp", "Ftp"}

func (e *MediaProtocol) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, mediaProtocolNames, nil)
	*e = MediaProtocol(s)
	return err
}

// MediaSourceType (MediaBrowser.Model/Dto/MediaSourceType.cs).
type MediaSourceType string

const (
	SourceTypeDefault     MediaSourceType = "Default"
	SourceTypeGrouping    MediaSourceType = "Grouping"
	SourceTypePlaceholder MediaSourceType = "Placeholder"
)

func (e *MediaSourceType) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"Default", "Grouping", "Placeholder"}, nil)
	*e = MediaSourceType(s)
	return err
}

// MediaStreamType (MediaBrowser.Model/Entities/MediaStreamType.cs).
type MediaStreamType string

const (
	StreamAudio         MediaStreamType = "Audio"
	StreamVideo         MediaStreamType = "Video"
	StreamSubtitle      MediaStreamType = "Subtitle"
	StreamEmbeddedImage MediaStreamType = "EmbeddedImage"
	StreamData          MediaStreamType = "Data"
	StreamLyric         MediaStreamType = "Lyric"
)

// MediaStreamTypeNames in numeric order (the DB stores the number).
var MediaStreamTypeNames = []string{"Audio", "Video", "Subtitle", "EmbeddedImage", "Data", "Lyric"}

func (e *MediaStreamType) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, MediaStreamTypeNames, nil)
	*e = MediaStreamType(s)
	return err
}

// Number is the C# enum value.
func (e MediaStreamType) Number() int { return enumIndex(string(e), MediaStreamTypeNames) }

// MediaStreamTypeFromNumber converts the stored number.
func MediaStreamTypeFromNumber(n int) MediaStreamType {
	if n >= 0 && n < len(MediaStreamTypeNames) {
		return MediaStreamType(MediaStreamTypeNames[n])
	}
	return ""
}

// VideoType (MediaBrowser.Model/Entities/VideoType.cs).
type VideoType string

const (
	VideoTypeVideoFile VideoType = "VideoFile"
	VideoTypeIso       VideoType = "Iso"
	VideoTypeDvd       VideoType = "Dvd"
	VideoTypeBluRay    VideoType = "BluRay"
)

func (e *VideoType) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"VideoFile", "Iso", "Dvd", "BluRay"}, nil)
	*e = VideoType(s)
	return err
}

// IsoType (MediaBrowser.Model/Entities/IsoType.cs).
type IsoType string

func (e *IsoType) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"Dvd", "BluRay"}, nil)
	*e = IsoType(s)
	return err
}

// Video3DFormat (MediaBrowser.Model/Entities/Video3DFormat.cs).
type Video3DFormat string

func (e *Video3DFormat) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"HalfSideBySide", "FullSideBySide", "FullTopAndBottom", "HalfTopAndBottom", "MVC"}, nil)
	*e = Video3DFormat(s)
	return err
}

// TransportStreamTimestamp (MediaBrowser.Model/MediaInfo/TransportStreamTimestamp.cs).
type TransportStreamTimestamp string

const (
	TimestampNone  TransportStreamTimestamp = "None"
	TimestampZero  TransportStreamTimestamp = "Zero"
	TimestampValid TransportStreamTimestamp = "Valid"
)

// TransportStreamTimestampNames in numeric order.
var TransportStreamTimestampNames = []string{"None", "Zero", "Valid"}

func (e *TransportStreamTimestamp) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, TransportStreamTimestampNames, nil)
	*e = TransportStreamTimestamp(s)
	return err
}

// MediaStreamProtocol (Jellyfin.Data/Enums/MediaStreamProtocol.cs).
type MediaStreamProtocol string

const (
	StreamProtocolHTTP MediaStreamProtocol = "http"
	StreamProtocolHLS  MediaStreamProtocol = "hls"
)

func (e *MediaStreamProtocol) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"http", "hls"}, nil)
	*e = MediaStreamProtocol(s)
	return err
}

// VideoRange (Jellyfin.Data/Enums/VideoRange.cs).
type VideoRange string

const (
	VideoRangeUnknown VideoRange = "Unknown"
	VideoRangeSDR     VideoRange = "SDR"
	VideoRangeHDR     VideoRange = "HDR"
)

func (e *VideoRange) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"Unknown", "SDR", "HDR"}, nil)
	*e = VideoRange(s)
	return err
}

// VideoRangeType (Jellyfin.Data/Enums/VideoRangeType.cs).
type VideoRangeType string

const (
	RangeTypeUnknown             VideoRangeType = "Unknown"
	RangeTypeSDR                 VideoRangeType = "SDR"
	RangeTypeHDR10               VideoRangeType = "HDR10"
	RangeTypeHLG                 VideoRangeType = "HLG"
	RangeTypeDOVI                VideoRangeType = "DOVI"
	RangeTypeDOVIWithHDR10       VideoRangeType = "DOVIWithHDR10"
	RangeTypeDOVIWithHLG         VideoRangeType = "DOVIWithHLG"
	RangeTypeDOVIWithSDR         VideoRangeType = "DOVIWithSDR"
	RangeTypeDOVIWithEL          VideoRangeType = "DOVIWithEL"
	RangeTypeDOVIWithHDR10Plus   VideoRangeType = "DOVIWithHDR10Plus"
	RangeTypeDOVIWithELHDR10Plus VideoRangeType = "DOVIWithELHDR10Plus"
	RangeTypeDOVIInvalid         VideoRangeType = "DOVIInvalid"
	RangeTypeHDR10Plus           VideoRangeType = "HDR10Plus"
)

// VideoRangeTypeNames in declaration order (Enum.GetNames).
var VideoRangeTypeNames = []string{"Unknown", "SDR", "HDR10", "HLG", "DOVI", "DOVIWithHDR10", "DOVIWithHLG", "DOVIWithSDR", "DOVIWithEL", "DOVIWithHDR10Plus", "DOVIWithELHDR10Plus", "DOVIInvalid", "HDR10Plus"}

func (e *VideoRangeType) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, VideoRangeTypeNames, nil)
	*e = VideoRangeType(s)
	return err
}

// AudioSpatialFormat (Jellyfin.Data/Enums/AudioSpatialFormat.cs).
type AudioSpatialFormat string

func (e *AudioSpatialFormat) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"None", "DolbyAtmos", "DTSX"}, nil)
	*e = AudioSpatialFormat(s)
	return err
}

// SubtitleDeliveryMethod (MediaBrowser.Model/Dlna/SubtitleDeliveryMethod.cs).
type SubtitleDeliveryMethod string

const (
	SubtitleEncode   SubtitleDeliveryMethod = "Encode"
	SubtitleEmbed    SubtitleDeliveryMethod = "Embed"
	SubtitleExternal SubtitleDeliveryMethod = "External"
	SubtitleHls      SubtitleDeliveryMethod = "Hls"
	SubtitleDrop     SubtitleDeliveryMethod = "Drop"
)

func (e *SubtitleDeliveryMethod) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"Encode", "Embed", "External", "Hls", "Drop"}, nil)
	*e = SubtitleDeliveryMethod(s)
	return err
}

// PlayMethod (MediaBrowser.Model/Session/PlayMethod.cs). The zero value ""
// means "not set" where C# uses PlayMethod?; the C# default is Transcode.
type PlayMethod string

const (
	PlayTranscode    PlayMethod = "Transcode"
	PlayDirectStream PlayMethod = "DirectStream"
	PlayDirectPlay   PlayMethod = "DirectPlay"
)

// PlayMethodNames in numeric order.
var PlayMethodNames = []string{"Transcode", "DirectStream", "DirectPlay"}

func (e *PlayMethod) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, PlayMethodNames, nil)
	*e = PlayMethod(s)
	return err
}

// Rank is the numeric value (for OrderByDescending(PlayMethod?)): -1 = null.
func (e PlayMethod) Rank() int { return enumIndex(string(e), PlayMethodNames) }

// PlaybackErrorCode (MediaBrowser.Model/Dlna/PlaybackErrorCode.cs).
type PlaybackErrorCode string

const (
	ErrorNotAllowed         PlaybackErrorCode = "NotAllowed"
	ErrorNoCompatibleStream PlaybackErrorCode = "NoCompatibleStream"
	ErrorRateLimitExceeded  PlaybackErrorCode = "RateLimitExceeded"
)

// TranscodeReason is the [Flags] enum MediaBrowser.Model/Session/TranscodeReason.cs.
type TranscodeReason int

const (
	ContainerNotSupported        TranscodeReason = 1 << 0
	VideoCodecNotSupported       TranscodeReason = 1 << 1
	AudioCodecNotSupported       TranscodeReason = 1 << 2
	SubtitleCodecNotSupported    TranscodeReason = 1 << 3
	AudioIsExternal              TranscodeReason = 1 << 4
	SecondaryAudioNotSupported   TranscodeReason = 1 << 5
	VideoProfileNotSupported     TranscodeReason = 1 << 6
	VideoLevelNotSupported       TranscodeReason = 1 << 7
	VideoResolutionNotSupported  TranscodeReason = 1 << 8
	VideoBitDepthNotSupported    TranscodeReason = 1 << 9
	VideoFramerateNotSupported   TranscodeReason = 1 << 10
	RefFramesNotSupported        TranscodeReason = 1 << 11
	AnamorphicVideoNotSupported  TranscodeReason = 1 << 12
	InterlacedVideoNotSupported  TranscodeReason = 1 << 13
	AudioChannelsNotSupported    TranscodeReason = 1 << 14
	AudioProfileNotSupported     TranscodeReason = 1 << 15
	AudioSampleRateNotSupported  TranscodeReason = 1 << 16
	AudioBitDepthNotSupported    TranscodeReason = 1 << 17
	ContainerBitrateExceedsLimit TranscodeReason = 1 << 18
	VideoBitrateNotSupported     TranscodeReason = 1 << 19
	AudioBitrateNotSupported     TranscodeReason = 1 << 20
	UnknownVideoStreamInfo       TranscodeReason = 1 << 21
	UnknownAudioStreamInfo       TranscodeReason = 1 << 22
	DirectPlayError              TranscodeReason = 1 << 23
	VideoRangeTypeNotSupported   TranscodeReason = 1 << 24
	VideoCodecTagNotSupported    TranscodeReason = 1 << 25
	StreamCountExceedsLimit      TranscodeReason = 1 << 26
)

var transcodeReasonNames = map[TranscodeReason]string{
	ContainerNotSupported: "ContainerNotSupported", VideoCodecNotSupported: "VideoCodecNotSupported",
	AudioCodecNotSupported: "AudioCodecNotSupported", SubtitleCodecNotSupported: "SubtitleCodecNotSupported",
	AudioIsExternal: "AudioIsExternal", SecondaryAudioNotSupported: "SecondaryAudioNotSupported",
	VideoProfileNotSupported: "VideoProfileNotSupported", VideoLevelNotSupported: "VideoLevelNotSupported",
	VideoResolutionNotSupported: "VideoResolutionNotSupported", VideoBitDepthNotSupported: "VideoBitDepthNotSupported",
	VideoFramerateNotSupported: "VideoFramerateNotSupported", RefFramesNotSupported: "RefFramesNotSupported",
	AnamorphicVideoNotSupported: "AnamorphicVideoNotSupported", InterlacedVideoNotSupported: "InterlacedVideoNotSupported",
	AudioChannelsNotSupported: "AudioChannelsNotSupported", AudioProfileNotSupported: "AudioProfileNotSupported",
	AudioSampleRateNotSupported: "AudioSampleRateNotSupported", AudioBitDepthNotSupported: "AudioBitDepthNotSupported",
	ContainerBitrateExceedsLimit: "ContainerBitrateExceedsLimit", VideoBitrateNotSupported: "VideoBitrateNotSupported",
	AudioBitrateNotSupported: "AudioBitrateNotSupported", UnknownVideoStreamInfo: "UnknownVideoStreamInfo",
	UnknownAudioStreamInfo: "UnknownAudioStreamInfo", DirectPlayError: "DirectPlayError",
	VideoRangeTypeNotSupported: "VideoRangeTypeNotSupported", VideoCodecTagNotSupported: "VideoCodecTagNotSupported",
	StreamCountExceedsLimit: "StreamCountExceedsLimit",
}

// Names lists the set flags in ascending value order (GetUniqueFlags).
func (r TranscodeReason) Names() []string {
	out := []string{}
	for v := uint32(r); v != 0; v &= v - 1 {
		bit := TranscodeReason(1 << bits.TrailingZeros32(v))
		if n, ok := transcodeReasonNames[bit]; ok {
			out = append(out, n)
		}
	}
	return out
}

// Has reports whether every flag in f is set (Enum.HasFlag).
func (r TranscodeReason) Has(f TranscodeReason) bool { return r&f == f }

// String joins the names with ", " like Enum.ToString for flags.
func (r TranscodeReason) String() string { return strings.Join(r.Names(), ", ") }

// MarshalJSON writes the flags as an array (JsonFlagEnumConverter).
func (r TranscodeReason) MarshalJSON() ([]byte, error) { return json.Marshal(r.Names()) }

// UnmarshalJSON accepts an array of names, a comma list or a number.
func (r *TranscodeReason) UnmarshalJSON(b []byte) error {
	var names []string
	if err := json.Unmarshal(b, &names); err != nil {
		var s string
		if err := json.Unmarshal(b, &s); err == nil {
			names = strings.Split(s, ",")
		} else if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			*r = TranscodeReason(n)
			return nil
		}
	}
	*r = ParseTranscodeReasons(names)
	return nil
}

// ParseTranscodeReasons parses flag names (the TranscodeReasons query).
func ParseTranscodeReasons(names []string) TranscodeReason {
	var out TranscodeReason
	for _, n := range names {
		n = strings.TrimSpace(n)
		for k, v := range transcodeReasonNames {
			if strings.EqualFold(v, n) {
				out |= k
			}
		}
	}
	return out
}

// AudioIndexSource is MediaBrowser.Model/MediaInfo/AudioIndexSource.cs ([Flags], JsonIgnore'd).
type AudioIndexSource int

const (
	AudioIndexNone     AudioIndexSource = 0
	AudioIndexDefault  AudioIndexSource = 1 << 0
	AudioIndexLanguage AudioIndexSource = 1 << 1
	AudioIndexUser     AudioIndexSource = 1 << 2
)

// ---- MediaStream ----

// MediaStream is MediaBrowser.Model/Entities/MediaStream.cs.
type MediaStream struct {
	Codec                     string                  `json:"Codec,omitempty"`
	CodecTag                  string                  `json:"CodecTag,omitempty"`
	Language                  string                  `json:"Language,omitempty"`
	ColorRange                string                  `json:"ColorRange,omitempty"`
	ColorSpace                string                  `json:"ColorSpace,omitempty"`
	ColorTransfer             string                  `json:"ColorTransfer,omitempty"`
	ColorPrimaries            string                  `json:"ColorPrimaries,omitempty"`
	DvVersionMajor            *int                    `json:"DvVersionMajor,omitempty"`
	DvVersionMinor            *int                    `json:"DvVersionMinor,omitempty"`
	DvProfile                 *int                    `json:"DvProfile,omitempty"`
	DvLevel                   *int                    `json:"DvLevel,omitempty"`
	RpuPresentFlag            *int                    `json:"RpuPresentFlag,omitempty"`
	ElPresentFlag             *int                    `json:"ElPresentFlag,omitempty"`
	BlPresentFlag             *int                    `json:"BlPresentFlag,omitempty"`
	DvBlSignalCompatibilityId *int                    `json:"DvBlSignalCompatibilityId,omitempty"`
	Rotation                  *int                    `json:"Rotation,omitempty"`
	Comment                   string                  `json:"Comment,omitempty"`
	TimeBase                  string                  `json:"TimeBase,omitempty"`
	CodecTimeBase             string                  `json:"CodecTimeBase,omitempty"`
	Title                     string                  `json:"Title,omitempty"`
	Hdr10PlusPresentFlag      *bool                   `json:"Hdr10PlusPresentFlag,omitempty"`
	LocalizedUndefined        string                  `json:"LocalizedUndefined,omitempty"`
	LocalizedDefault          string                  `json:"LocalizedDefault,omitempty"`
	LocalizedForced           string                  `json:"LocalizedForced,omitempty"`
	LocalizedExternal         string                  `json:"LocalizedExternal,omitempty"`
	LocalizedHearingImpaired  string                  `json:"LocalizedHearingImpaired,omitempty"`
	NalLengthSize             string                  `json:"NalLengthSize,omitempty"`
	IsInterlaced              bool                    `json:"IsInterlaced"`
	IsAVC                     *bool                   `json:"IsAVC,omitempty"`
	ChannelLayout             string                  `json:"ChannelLayout,omitempty"`
	BitRate                   *int                    `json:"BitRate,omitempty"`
	BitDepth                  *int                    `json:"BitDepth,omitempty"`
	RefFrames                 *int                    `json:"RefFrames,omitempty"`
	PacketLength              *int                    `json:"PacketLength,omitempty"`
	Channels                  *int                    `json:"Channels,omitempty"`
	SampleRate                *int                    `json:"SampleRate,omitempty"`
	IsDefault                 bool                    `json:"IsDefault"`
	IsForced                  bool                    `json:"IsForced"`
	IsHearingImpaired         bool                    `json:"IsHearingImpaired"`
	Height                    *int                    `json:"Height,omitempty"`
	Width                     *int                    `json:"Width,omitempty"`
	AverageFrameRate          *float32                `json:"AverageFrameRate,omitempty"`
	RealFrameRate             *float32                `json:"RealFrameRate,omitempty"`
	Profile                   string                  `json:"Profile,omitempty"`
	Type                      MediaStreamType         `json:"Type"`
	AspectRatio               string                  `json:"AspectRatio,omitempty"`
	Index                     int                     `json:"Index"`
	Score                     *int                    `json:"Score,omitempty"`
	IsExternal                bool                    `json:"IsExternal"`
	DeliveryMethod            *SubtitleDeliveryMethod `json:"DeliveryMethod,omitempty"`
	DeliveryUrl               string                  `json:"DeliveryUrl,omitempty"`
	IsExternalUrl             *bool                   `json:"IsExternalUrl,omitempty"`
	SupportsExternalStream    bool                    `json:"SupportsExternalStream"`
	Path                      string                  `json:"Path,omitempty"`
	PixelFormat               string                  `json:"PixelFormat,omitempty"`
	Level                     *float64                `json:"Level,omitempty"`
	IsAnamorphic              *bool                   `json:"IsAnamorphic,omitempty"`
}

type mediaStreamAlias MediaStream

// MarshalJSON adds the computed properties System.Text.Json writes.
func (s MediaStream) MarshalJSON() ([]byte, error) {
	if s.Type == "" {
		s.Type = StreamAudio
	}
	vr, vrt := s.GetVideoColorRange()
	out := struct {
		mediaStreamAlias
		VideoRange           VideoRange         `json:"VideoRange"`
		VideoRangeType       VideoRangeType     `json:"VideoRangeType"`
		VideoDoViTitle       string             `json:"VideoDoViTitle,omitempty"`
		AudioSpatialFormat   AudioSpatialFormat `json:"AudioSpatialFormat"`
		DisplayTitle         string             `json:"DisplayTitle,omitempty"`
		ReferenceFrameRate   *float32           `json:"ReferenceFrameRate,omitempty"`
		IsTextSubtitleStream bool               `json:"IsTextSubtitleStream"`
	}{
		mediaStreamAlias:     mediaStreamAlias(s),
		VideoRange:           vr,
		VideoRangeType:       vrt,
		VideoDoViTitle:       s.VideoDoViTitle(),
		AudioSpatialFormat:   s.AudioSpatialFormat(),
		DisplayTitle:         s.DisplayTitle(),
		ReferenceFrameRate:   s.ReferenceFrameRate(),
		IsTextSubtitleStream: s.IsTextSubtitleStream(),
	}
	return json.Marshal(out)
}

// UnmarshalJSON ignores the computed properties.
func (s *MediaStream) UnmarshalJSON(b []byte) error {
	var a mediaStreamAlias
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*s = MediaStream(a)
	if s.Type == "" {
		s.Type = StreamAudio // C# default (0)
	}
	return nil
}

var specialLanguageCodes = []string{"mis", "mul", "und", "zxx"}

// ReferenceFrameRate: AverageFrameRate unless it reads >= 1000 fps.
func (s *MediaStream) ReferenceFrameRate() *float32 {
	if s.AverageFrameRate != nil && *s.AverageFrameRate < 1000 {
		return s.AverageFrameRate
	}
	return s.RealFrameRate
}

// VideoDoViTitle is the Dolby Vision profile description, or "".
func (s *MediaStream) VideoDoViTitle() string {
	rpu := s.RpuPresentFlag != nil && *s.RpuPresentFlag == 1
	bl := s.BlPresentFlag != nil && *s.BlPresentFlag == 1
	if !rpu || !bl || s.DvProfile == nil {
		return ""
	}
	p := *s.DvProfile
	if p != 4 && p != 5 && p != 7 && p != 8 && p != 9 && p != 10 {
		return ""
	}
	title := "Dolby Vision Profile " + strconv.Itoa(p)
	compat := -1
	if s.DvBlSignalCompatibilityId != nil {
		compat = *s.DvBlSignalCompatibilityId
		if compat > 0 {
			title += "." + strconv.Itoa(compat)
		}
	}
	switch compat {
	case 1, 6:
		return title + " (HDR10)"
	case 2:
		return title + " (SDR)"
	case 4:
		return title + " (HLG)"
	}
	return title
}

// AudioSpatialFormat detects Atmos / DTS:X from the profile.
func (s *MediaStream) AudioSpatialFormat() AudioSpatialFormat {
	if s.Type != StreamAudio || s.Profile == "" {
		return "None"
	}
	p := strings.ToLower(s.Profile)
	switch {
	case strings.Contains(p, "dolby atmos"):
		return "DolbyAtmos"
	case strings.Contains(p, "dts:x"):
		return "DTSX"
	}
	return "None"
}

// IsTextSubtitleStream reports a text-based subtitle stream.
func (s *MediaStream) IsTextSubtitleStream() bool {
	if s.Type != StreamSubtitle {
		return false
	}
	if s.Codec == "" && !s.IsExternal {
		return false
	}
	return IsTextFormat(s.Codec)
}

// IsPgsSubtitleStream reports a PGS subtitle stream.
func (s *MediaStream) IsPgsSubtitleStream() bool {
	if s.Type != StreamSubtitle {
		return false
	}
	if s.Codec == "" && !s.IsExternal {
		return false
	}
	return IsPgsFormat(s.Codec)
}

// IsExtractableSubtitleStream is text or PGS.
func (s *MediaStream) IsExtractableSubtitleStream() bool {
	return s.IsTextSubtitleStream() || s.IsPgsSubtitleStream()
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// IsTextFormat is MediaStream.IsTextFormat.
func IsTextFormat(format string) bool {
	return containsFold(format, "microdvd") ||
		(!containsFold(format, "pgs") && !containsFold(format, "dvdsub") && !containsFold(format, "dvbsub") &&
			!strings.EqualFold(format, "sup") && !strings.EqualFold(format, "sub"))
}

// IsPgsFormat is MediaStream.IsPgsFormat.
func IsPgsFormat(format string) bool {
	return containsFold(format, "pgs") || strings.EqualFold(format, "sup")
}

// SupportsSubtitleConversionTo is MediaStream.SupportsSubtitleConversionTo.
func (s *MediaStream) SupportsSubtitleConversionTo(toCodec string) bool {
	if !s.IsTextSubtitleStream() {
		return false
	}
	for _, c := range []string{"ass", "ssa"} {
		if strings.EqualFold(s.Codec, c) || strings.EqualFold(toCodec, c) {
			return false
		}
	}
	return true
}

// GetVideoColorRange is MediaStream.GetVideoColorRange.
func (s *MediaStream) GetVideoColorRange() (VideoRange, VideoRangeType) {
	if s.Type != StreamVideo {
		return VideoRangeUnknown, RangeTypeUnknown
	}
	iv := func(p *int) int {
		if p == nil {
			return -1
		}
		return *p
	}
	dvProfile := iv(s.DvProfile)
	rpu := iv(s.RpuPresentFlag) == 1
	bl := iv(s.BlPresentFlag) == 1
	compat := iv(s.DvBlSignalCompatibilityId)
	isDoViProfile := dvProfile == 5 || dvProfile == 7 || dvProfile == 8 || dvProfile == 10
	isDoViFlag := rpu && bl && (compat == 0 || compat == 1 || compat == 4 || compat == 2 || compat == 6)
	tag := strings.ToLower(s.CodecTag)
	if (isDoViProfile && isDoViFlag) || tag == "dovi" || tag == "dvh1" || tag == "dvhe" || tag == "dav1" {
		r, t := VideoRangeSDR, RangeTypeSDR
		switch dvProfile {
		case 5:
			r, t = VideoRangeHDR, RangeTypeDOVI
		case 8:
			switch compat {
			case 1:
				r, t = VideoRangeHDR, RangeTypeDOVIWithHDR10
			case 4:
				r, t = VideoRangeHDR, RangeTypeDOVIWithHLG
			case 2:
				r, t = VideoRangeSDR, RangeTypeDOVIWithSDR
			default:
				r, t = VideoRangeHDR, RangeTypeDOVIInvalid
			}
		case 7:
			r, t = VideoRangeHDR, RangeTypeDOVIWithEL
		case 10:
			switch compat {
			case 0:
				r, t = VideoRangeHDR, RangeTypeDOVI
			case 1:
				r, t = VideoRangeHDR, RangeTypeDOVIWithHDR10
			case 2:
				r, t = VideoRangeSDR, RangeTypeDOVIWithSDR
			case 4:
				r, t = VideoRangeHDR, RangeTypeDOVIWithHLG
			default:
				r, t = VideoRangeHDR, RangeTypeDOVIInvalid
			}
		}
		if s.Hdr10PlusPresentFlag != nil && *s.Hdr10PlusPresentFlag {
			switch t {
			case RangeTypeDOVIWithHDR10:
				return VideoRangeHDR, RangeTypeDOVIWithHDR10Plus
			case RangeTypeDOVIWithEL:
				return VideoRangeHDR, RangeTypeDOVIWithELHDR10Plus
			}
		}
		return r, t
	}
	switch strings.ToLower(s.ColorTransfer) {
	case "smpte2084":
		if s.Hdr10PlusPresentFlag != nil && *s.Hdr10PlusPresentFlag {
			return VideoRangeHDR, RangeTypeHDR10Plus
		}
		return VideoRangeHDR, RangeTypeHDR10
	case "arib-std-b67":
		return VideoRangeHDR, RangeTypeHLG
	}
	return VideoRangeSDR, RangeTypeSDR
}

// VideoRange is the computed range.
func (s *MediaStream) VideoRange() VideoRange { r, _ := s.GetVideoColorRange(); return r }

// VideoRangeType is the computed range type.
func (s *MediaStream) VideoRangeType() VideoRangeType { _, t := s.GetVideoColorRange(); return t }

// ResolutionText is MediaStream.GetResolutionText.
func (s *MediaStream) ResolutionText() string {
	if s.Width == nil || s.Height == nil {
		return ""
	}
	w, h := *s.Width, *s.Height
	pi := func(p, i string) string {
		if s.IsInterlaced {
			return i
		}
		return p
	}
	switch {
	case w <= 256 && h <= 144:
		return pi("144p", "144i")
	case w <= 426 && h <= 240:
		return pi("240p", "240i")
	case w <= 640 && h <= 360:
		return pi("360p", "360i")
	case w <= 682 && h <= 384:
		return pi("384p", "384i")
	case w <= 720 && h <= 404:
		return pi("404p", "404i")
	case w <= 854 && h <= 480:
		return pi("480p", "480i")
	case w <= 960 && h <= 544:
		return pi("540p", "540i")
	case w <= 1024 && h <= 576:
		return pi("576p", "576i")
	case w <= 1280 && h <= 962:
		return pi("720p", "720i")
	case w <= 2560 && h <= 1440:
		return pi("1080p", "1080i")
	case w <= 4096 && h <= 3072:
		return "4K"
	case w <= 8192 && h <= 6144:
		return "8K"
	}
	return ""
}

func firstToUpper(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || !unicode.IsLower(r) {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// languageDisplayName mimics CultureInfo neutral-culture lookup: three
// letter ISO 639-2/T codes, or "xx-Yyyy" names (with the two-letter
// fallback).
func languageDisplayName(lang string) string {
	if strings.Contains(lang, "-") {
		for _, l := range isoLanguages {
			if strings.EqualFold(l.two, lang) {
				return l.name
			}
		}
		base, _, _ := strings.Cut(lang, "-")
		for _, l := range isoLanguages {
			if strings.EqualFold(l.two, base) {
				return l.name
			}
		}
		return ""
	}
	for _, l := range isoLanguages {
		if l.two != "" && !strings.Contains(l.two, "-") && strings.EqualFold(l.t, lang) {
			return l.name
		}
	}
	return ""
}

// NormalizeLanguage maps an ISO 639-2/B code to its /T code
// (LocalizationManager.TryGetISO6392TFromB); other values are unchanged.
func NormalizeLanguage(lang string) string {
	if lang == "" {
		return lang
	}
	for _, l := range isoLanguages {
		if l.b != "" && strings.EqualFold(l.b, lang) {
			return l.t
		}
	}
	return lang
}

// LanguageThreeLetterNames returns the ISO 639-2 codes (T, then B) for a
// language given as a 2- or 3-letter code or English name, or nil.
func LanguageThreeLetterNames(lang string) []string {
	for _, l := range isoLanguages {
		if strings.EqualFold(l.t, lang) || strings.EqualFold(l.b, lang) || (l.two != "" && strings.EqualFold(l.two, lang)) || strings.EqualFold(l.name, lang) {
			if l.b != "" {
				return []string{l.t, l.b}
			}
			return []string{l.t}
		}
	}
	return nil
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// AudioCodecFriendlyName is MediaBrowser.Model/MediaInfo/AudioCodec.GetFriendlyName.
func AudioCodecFriendlyName(codec string) string {
	switch strings.ToLower(codec) {
	case "":
		return codec
	case "ac3":
		return "Dolby Digital"
	case "eac3":
		return "Dolby Digital+"
	case "dca":
		return "DTS"
	}
	return strings.ToUpper(codec)
}

func joinWithTitle(title string, attrs []string, sep string) string {
	if title == "" {
		return strings.Join(attrs, sep)
	}
	var b strings.Builder
	b.WriteString(title)
	for _, tag := range attrs {
		if !containsFold(title, tag) {
			b.WriteString(" - ")
			b.WriteString(tag)
		}
	}
	return b.String()
}

// DisplayTitle is the computed MediaStream.DisplayTitle.
func (s *MediaStream) DisplayTitle() string {
	switch s.Type {
	case StreamAudio:
		var attrs []string
		if s.Language != "" && !containsString(specialLanguageCodes, s.Language) {
			attrs = append(attrs, firstToUpper(or(languageDisplayName(s.Language), s.Language)))
		}
		if s.Profile != "" && !strings.EqualFold(s.Profile, "lc") {
			attrs = append(attrs, s.Profile)
		} else if s.Codec != "" {
			attrs = append(attrs, AudioCodecFriendlyName(s.Codec))
		}
		if s.ChannelLayout != "" {
			attrs = append(attrs, firstToUpper(s.ChannelLayout))
		} else if s.Channels != nil {
			attrs = append(attrs, strconv.Itoa(*s.Channels)+" ch")
		}
		if s.IsDefault {
			attrs = append(attrs, or(s.LocalizedDefault, "Default"))
		}
		if s.IsExternal {
			attrs = append(attrs, or(s.LocalizedExternal, "External"))
		}
		return joinWithTitle(s.Title, attrs, " - ")
	case StreamVideo:
		var attrs []string
		if r := s.ResolutionText(); r != "" {
			attrs = append(attrs, r)
		}
		if s.Codec != "" {
			attrs = append(attrs, strings.ToUpper(s.Codec))
		}
		if dv := s.VideoDoViTitle(); dv != "" {
			attrs = append(attrs, dv)
		} else if vr := s.VideoRange(); vr != VideoRangeUnknown {
			attrs = append(attrs, string(vr))
		}
		return joinWithTitle(s.Title, attrs, " ")
	case StreamSubtitle:
		var attrs []string
		if s.Language != "" {
			attrs = append(attrs, firstToUpper(or(languageDisplayName(s.Language), s.Language)))
		} else {
			attrs = append(attrs, or(s.LocalizedUndefined, "Und"))
		}
		if s.IsHearingImpaired {
			attrs = append(attrs, or(s.LocalizedHearingImpaired, "Hearing Impaired"))
		}
		if s.IsDefault {
			attrs = append(attrs, or(s.LocalizedDefault, "Default"))
		}
		if s.IsForced {
			attrs = append(attrs, or(s.LocalizedForced, "Forced"))
		}
		if s.Codec != "" {
			attrs = append(attrs, strings.ToUpper(s.Codec))
		}
		if s.IsExternal {
			attrs = append(attrs, or(s.LocalizedExternal, "External"))
		}
		return joinWithTitle(s.Title, attrs, " - ")
	}
	return ""
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

// ---- MediaAttachment / ChapterInfo ----

// MediaAttachment is MediaBrowser.Model/Entities/MediaAttachment.cs.
type MediaAttachment struct {
	Codec       string `json:"Codec,omitempty"`
	CodecTag    string `json:"CodecTag,omitempty"`
	Comment     string `json:"Comment,omitempty"`
	Index       int    `json:"Index"`
	FileName    string `json:"FileName,omitempty"`
	MimeType    string `json:"MimeType,omitempty"`
	DeliveryUrl string `json:"DeliveryUrl,omitempty"`
}

// ChapterInfo is MediaBrowser.Model/Entities/ChapterInfo.cs.
type ChapterInfo struct {
	StartPositionTicks int64   `json:"StartPositionTicks"`
	Name               string  `json:"Name,omitempty"`
	ImagePath          string  `json:"ImagePath,omitempty"`
	ImageDateModified  jf.Time `json:"ImageDateModified"`
	ImageTag           string  `json:"ImageTag,omitempty"`
}

// ---- MediaSourceInfo ----

// MediaSourceInfo is MediaBrowser.Model/Dto/MediaSourceInfo.cs. Create it
// with NewMediaSourceInfo (the C# constructor defaults).
type MediaSourceInfo struct {
	Protocol                            MediaProtocol             `json:"Protocol"`
	Id                                  string                    `json:"Id,omitempty"`
	Path                                string                    `json:"Path,omitempty"`
	EncoderPath                         string                    `json:"EncoderPath,omitempty"`
	EncoderProtocol                     *MediaProtocol            `json:"EncoderProtocol,omitempty"`
	Type                                MediaSourceType           `json:"Type"`
	Container                           string                    `json:"Container,omitempty"`
	Size                                *int64                    `json:"Size,omitempty"`
	Name                                string                    `json:"Name,omitempty"`
	IsRemote                            bool                      `json:"IsRemote"`
	ETag                                string                    `json:"ETag,omitempty"`
	RunTimeTicks                        *int64                    `json:"RunTimeTicks,omitempty"`
	ReadAtNativeFramerate               bool                      `json:"ReadAtNativeFramerate"`
	IgnoreDts                           bool                      `json:"IgnoreDts"`
	IgnoreIndex                         bool                      `json:"IgnoreIndex"`
	GenPtsInput                         bool                      `json:"GenPtsInput"`
	SupportsTranscoding                 bool                      `json:"SupportsTranscoding"`
	SupportsDirectStream                bool                      `json:"SupportsDirectStream"`
	SupportsDirectPlay                  bool                      `json:"SupportsDirectPlay"`
	IsInfiniteStream                    bool                      `json:"IsInfiniteStream"`
	UseMostCompatibleTranscodingProfile bool                      `json:"UseMostCompatibleTranscodingProfile"`
	RequiresOpening                     bool                      `json:"RequiresOpening"`
	OpenToken                           string                    `json:"OpenToken,omitempty"`
	RequiresClosing                     bool                      `json:"RequiresClosing"`
	LiveStreamId                        string                    `json:"LiveStreamId,omitempty"`
	BufferMs                            *int                      `json:"BufferMs,omitempty"`
	RequiresLooping                     bool                      `json:"RequiresLooping"`
	SupportsProbing                     bool                      `json:"SupportsProbing"`
	VideoType                           *VideoType                `json:"VideoType,omitempty"`
	IsoType                             *IsoType                  `json:"IsoType,omitempty"`
	Video3DFormat                       *Video3DFormat            `json:"Video3DFormat,omitempty"`
	MediaStreams                        []*MediaStream            `json:"MediaStreams"`
	MediaAttachments                    []*MediaAttachment        `json:"MediaAttachments"`
	Formats                             []string                  `json:"Formats"`
	Bitrate                             *int                      `json:"Bitrate,omitempty"`
	FallbackMaxStreamingBitrate         *int                      `json:"FallbackMaxStreamingBitrate,omitempty"`
	Timestamp                           *TransportStreamTimestamp `json:"Timestamp,omitempty"`
	RequiredHttpHeaders                 map[string]string         `json:"RequiredHttpHeaders"`
	TranscodingUrl                      string                    `json:"TranscodingUrl,omitempty"`
	TranscodingSubProtocol              MediaStreamProtocol       `json:"TranscodingSubProtocol"`
	TranscodingContainer                string                    `json:"TranscodingContainer,omitempty"`
	AnalyzeDurationMs                   *int                      `json:"AnalyzeDurationMs,omitempty"`
	DefaultAudioStreamIndex             *int                      `json:"DefaultAudioStreamIndex,omitempty"`
	DefaultSubtitleStreamIndex          *int                      `json:"DefaultSubtitleStreamIndex,omitempty"`
	HasSegments                         bool                      `json:"HasSegments"`

	// [JsonIgnore] server-side state.
	TranscodeReasons        TranscodeReason  `json:"-"`
	DefaultAudioIndexSource AudioIndexSource `json:"-"`
	// TranscodingContainerSet distinguishes C# null from "" for
	// TranscodingContainer (MediaInfoHelper checks `is not null`).
	TranscodingContainerSet bool `json:"-"`
}

// NewMediaSourceInfo returns a MediaSourceInfo with the C# defaults.
func NewMediaSourceInfo() *MediaSourceInfo {
	return &MediaSourceInfo{
		Protocol:               ProtocolFile,
		Type:                   SourceTypeDefault,
		Formats:                []string{},
		MediaStreams:           []*MediaStream{},
		MediaAttachments:       []*MediaAttachment{},
		RequiredHttpHeaders:    map[string]string{},
		SupportsTranscoding:    true,
		SupportsDirectStream:   true,
		SupportsDirectPlay:     true,
		SupportsProbing:        true,
		TranscodingSubProtocol: StreamProtocolHTTP,
	}
}

type mediaSourceAlias MediaSourceInfo

// UnmarshalJSON applies the constructor defaults first.
func (m *MediaSourceInfo) UnmarshalJSON(b []byte) error {
	a := mediaSourceAlias(*NewMediaSourceInfo())
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*m = MediaSourceInfo(a)
	if m.MediaStreams == nil {
		m.MediaStreams = []*MediaStream{}
	}
	if m.MediaAttachments == nil {
		m.MediaAttachments = []*MediaAttachment{}
	}
	if m.Formats == nil {
		m.Formats = []string{}
	}
	if m.RequiredHttpHeaders == nil {
		m.RequiredHttpHeaders = map[string]string{}
	}
	m.TranscodingContainerSet = m.TranscodingContainer != ""
	return nil
}

// MarshalJSON keeps nil slices as [] (the C# properties are initialized).
func (m MediaSourceInfo) MarshalJSON() ([]byte, error) {
	if m.MediaStreams == nil {
		m.MediaStreams = []*MediaStream{}
	}
	if m.MediaAttachments == nil {
		m.MediaAttachments = []*MediaAttachment{}
	}
	if m.Formats == nil {
		m.Formats = []string{}
	}
	if m.RequiredHttpHeaders == nil {
		m.RequiredHttpHeaders = map[string]string{}
	}
	if m.Protocol == "" {
		m.Protocol = ProtocolFile
	}
	if m.Type == "" {
		m.Type = SourceTypeDefault
	}
	if m.TranscodingSubProtocol == "" {
		m.TranscodingSubProtocol = StreamProtocolHTTP
	}
	return json.Marshal(mediaSourceAlias(m))
}

// Clone deep-copies the source (JSON round trip, as MediaInfoHelper does),
// carrying the JsonIgnore'd fields over.
func (m *MediaSourceInfo) Clone() *MediaSourceInfo {
	data, err := json.Marshal(m)
	if err != nil {
		return m
	}
	var c MediaSourceInfo
	if json.Unmarshal(data, &c) != nil {
		return m
	}
	c.DefaultAudioIndexSource = m.DefaultAudioIndexSource
	c.TranscodeReasons = m.TranscodeReasons
	c.TranscodingContainerSet = m.TranscodingContainerSet
	return &c
}

// SetTranscodingContainer sets the container and marks it non-null.
func (m *MediaSourceInfo) SetTranscodingContainer(c string) {
	m.TranscodingContainer = c
	m.TranscodingContainerSet = true
}

// VideoStream returns the first video stream, or nil.
func (m *MediaSourceInfo) VideoStream() *MediaStream {
	for _, s := range m.MediaStreams {
		if s.Type == StreamVideo {
			return s
		}
	}
	return nil
}

// InferTotalBitrate sums non-external stream bitrates.
func (m *MediaSourceInfo) InferTotalBitrate(force bool) {
	if m.MediaStreams == nil || (!force && m.Bitrate != nil) {
		return
	}
	total := 0
	for _, s := range m.MediaStreams {
		if !s.IsExternal && s.BitRate != nil {
			total += *s.BitRate
		}
	}
	if total > 0 {
		m.Bitrate = &total
	}
}

// GetDefaultAudioStream is MediaSourceInfo.GetDefaultAudioStream.
func (m *MediaSourceInfo) GetDefaultAudioStream(defaultIndex *int) *MediaStream {
	if defaultIndex != nil && *defaultIndex != -1 {
		for _, s := range m.MediaStreams {
			if s.Type == StreamAudio && s.Index == *defaultIndex {
				return s
			}
		}
	}
	for _, s := range m.MediaStreams {
		if s.Type == StreamAudio && s.IsDefault {
			return s
		}
	}
	for _, s := range m.MediaStreams {
		if s.Type == StreamAudio {
			return s
		}
	}
	return nil
}

// GetMediaStream finds a stream by type and index.
func (m *MediaSourceInfo) GetMediaStream(t MediaStreamType, index int) *MediaStream {
	for _, s := range m.MediaStreams {
		if s.Type == t && s.Index == index {
			return s
		}
	}
	return nil
}

// GetStreamCount counts streams of a type (nil when there are no streams).
func (m *MediaSourceInfo) GetStreamCount(t MediaStreamType) *int {
	if len(m.MediaStreams) == 0 {
		return nil
	}
	n := 0
	for _, s := range m.MediaStreams {
		if s.Type == t {
			n++
		}
	}
	return &n
}

// IsSecondaryAudio is MediaSourceInfo.IsSecondaryAudio.
func (m *MediaSourceInfo) IsSecondaryAudio(stream *MediaStream) *bool {
	f := false
	if stream.IsExternal {
		return &f
	}
	for _, s := range m.MediaStreams {
		if s.Type == StreamAudio && !s.IsExternal {
			v := s.Index != stream.Index
			return &v
		}
	}
	return nil
}

// ---- PlaybackInfo / LiveStreams DTOs (MediaBrowser.Model/MediaInfo) ----

// PlaybackInfoResponse is MediaBrowser.Model/MediaInfo/PlaybackInfoResponse.cs.
type PlaybackInfoResponse struct {
	MediaSources  []*MediaSourceInfo `json:"MediaSources"`
	PlaySessionId string             `json:"PlaySessionId,omitempty"`
	ErrorCode     *PlaybackErrorCode `json:"ErrorCode,omitempty"`
}

// LiveStreamResponse is MediaBrowser.Model/MediaInfo/LiveStreamResponse.cs.
type LiveStreamResponse struct {
	MediaSource *MediaSourceInfo `json:"MediaSource"`
}

// ---- small pointer helpers for callers ----

// IntPtr returns &v.
func IntPtr(v int) *int { return &v }

// Int64Ptr returns &v.
func Int64Ptr(v int64) *int64 { return &v }

// BoolPtr returns &v.
func BoolPtr(v bool) *bool { return &v }
