// Port of MediaBrowser.Model/Dlna: DeviceProfile.cs, DirectPlayProfile.cs,
// TranscodingProfile.cs, ContainerProfile.cs, CodecProfile.cs,
// ProfileCondition.cs, SubtitleProfile.cs, ResponseProfile (gone in 10.11),
// and their enums (DlnaProfileType, CodecType, ProfileConditionType,
// ProfileConditionValue, EncodingContext, TranscodeSeekInfo).
//
// Owned by the media agent. The decision logic (StreamBuilder,
// ConditionProcessor, ContainerHelper) lives in media/dlna.
package model

import (
	"encoding/json"
	"strings"
)

// DlnaProfileType is MediaBrowser.Model/Dlna/DlnaProfileType.cs.
type DlnaProfileType string

const (
	DlnaAudio    DlnaProfileType = "Audio"
	DlnaVideo    DlnaProfileType = "Video"
	DlnaPhoto    DlnaProfileType = "Photo"
	DlnaSubtitle DlnaProfileType = "Subtitle"
	DlnaLyric    DlnaProfileType = "Lyric"
)

func (e *DlnaProfileType) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"Audio", "Video", "Photo", "Subtitle", "Lyric"}, nil)
	*e = DlnaProfileType(s)
	return err
}

// CodecType is MediaBrowser.Model/Dlna/CodecType.cs.
type CodecType string

const (
	CodecVideo      CodecType = "Video"
	CodecVideoAudio CodecType = "VideoAudio"
	CodecAudio      CodecType = "Audio"
)

func (e *CodecType) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"Video", "VideoAudio", "Audio"}, nil)
	*e = CodecType(s)
	return err
}

// ProfileConditionType is MediaBrowser.Model/Dlna/ProfileConditionType.cs.
type ProfileConditionType string

const (
	CondEquals           ProfileConditionType = "Equals"
	CondNotEquals        ProfileConditionType = "NotEquals"
	CondLessThanEqual    ProfileConditionType = "LessThanEqual"
	CondGreaterThanEqual ProfileConditionType = "GreaterThanEqual"
	CondEqualsAny        ProfileConditionType = "EqualsAny"
)

func (e *ProfileConditionType) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"Equals", "NotEquals", "LessThanEqual", "GreaterThanEqual", "EqualsAny"}, nil)
	*e = ProfileConditionType(s)
	return err
}

// ProfileConditionValue is MediaBrowser.Model/Dlna/ProfileConditionValue.cs.
type ProfileConditionValue string

const (
	PropAudioChannels    ProfileConditionValue = "AudioChannels"
	PropAudioBitrate     ProfileConditionValue = "AudioBitrate"
	PropAudioProfile     ProfileConditionValue = "AudioProfile"
	PropWidth            ProfileConditionValue = "Width"
	PropHeight           ProfileConditionValue = "Height"
	PropHas64BitOffsets  ProfileConditionValue = "Has64BitOffsets"
	PropPacketLength     ProfileConditionValue = "PacketLength"
	PropVideoBitDepth    ProfileConditionValue = "VideoBitDepth"
	PropVideoBitrate     ProfileConditionValue = "VideoBitrate"
	PropVideoFramerate   ProfileConditionValue = "VideoFramerate"
	PropVideoLevel       ProfileConditionValue = "VideoLevel"
	PropVideoProfile     ProfileConditionValue = "VideoProfile"
	PropVideoTimestamp   ProfileConditionValue = "VideoTimestamp"
	PropIsAnamorphic     ProfileConditionValue = "IsAnamorphic"
	PropRefFrames        ProfileConditionValue = "RefFrames"
	PropNumAudioStreams  ProfileConditionValue = "NumAudioStreams"
	PropNumVideoStreams  ProfileConditionValue = "NumVideoStreams"
	PropIsSecondaryAudio ProfileConditionValue = "IsSecondaryAudio"
	PropVideoCodecTag    ProfileConditionValue = "VideoCodecTag"
	PropIsAvc            ProfileConditionValue = "IsAvc"
	PropIsInterlaced     ProfileConditionValue = "IsInterlaced"
	PropAudioSampleRate  ProfileConditionValue = "AudioSampleRate"
	PropAudioBitDepth    ProfileConditionValue = "AudioBitDepth"
	PropVideoRangeType   ProfileConditionValue = "VideoRangeType"
	PropNumStreams       ProfileConditionValue = "NumStreams"
)

var profileConditionValueNames = []string{"AudioChannels", "AudioBitrate", "AudioProfile", "Width", "Height", "Has64BitOffsets", "PacketLength", "VideoBitDepth", "VideoBitrate", "VideoFramerate", "VideoLevel", "VideoProfile", "VideoTimestamp", "IsAnamorphic", "RefFrames", "NumAudioStreams", "NumVideoStreams", "IsSecondaryAudio", "VideoCodecTag", "IsAvc", "IsInterlaced", "AudioSampleRate", "AudioBitDepth", "VideoRangeType", "NumStreams"}
var profileConditionValueNumbers = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25}

func (e *ProfileConditionValue) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, profileConditionValueNames, profileConditionValueNumbers)
	*e = ProfileConditionValue(s)
	return err
}

// EncodingContext is MediaBrowser.Model/Dlna/EncodingContext.cs.
type EncodingContext string

const (
	ContextStreaming EncodingContext = "Streaming"
	ContextStatic    EncodingContext = "Static"
)

func (e *EncodingContext) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"Streaming", "Static"}, nil)
	*e = EncodingContext(s)
	return err
}

// TranscodeSeekInfo is MediaBrowser.Model/Dlna/TranscodeSeekInfo.cs.
type TranscodeSeekInfo string

const (
	SeekAuto  TranscodeSeekInfo = "Auto"
	SeekBytes TranscodeSeekInfo = "Bytes"
)

func (e *TranscodeSeekInfo) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, []string{"Auto", "Bytes"}, nil)
	*e = TranscodeSeekInfo(s)
	return err
}

// ProfileCondition is MediaBrowser.Model/Dlna/ProfileCondition.cs.
type ProfileCondition struct {
	Condition  ProfileConditionType  `json:"Condition"`
	Property   ProfileConditionValue `json:"Property"`
	Value      string                `json:"Value,omitempty"`
	IsRequired bool                  `json:"IsRequired"`
}

// UnmarshalJSON defaults IsRequired to true (the C# constructor).
func (p *ProfileCondition) UnmarshalJSON(b []byte) error {
	type alias ProfileCondition
	a := alias{IsRequired: true, Condition: CondEquals, Property: PropAudioChannels}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*p = ProfileCondition(a)
	return nil
}

// DirectPlayProfile is MediaBrowser.Model/Dlna/DirectPlayProfile.cs.
type DirectPlayProfile struct {
	Container  string          `json:"Container"`
	AudioCodec string          `json:"AudioCodec,omitempty"`
	VideoCodec string          `json:"VideoCodec,omitempty"`
	Type       DlnaProfileType `json:"Type"`
}

// TranscodingProfile is MediaBrowser.Model/Dlna/TranscodingProfile.cs.
type TranscodingProfile struct {
	Container                 string              `json:"Container"`
	Type                      DlnaProfileType     `json:"Type"`
	VideoCodec                string              `json:"VideoCodec"`
	AudioCodec                string              `json:"AudioCodec"`
	Protocol                  MediaStreamProtocol `json:"Protocol"`
	EstimateContentLength     bool                `json:"EstimateContentLength"`
	EnableMpegtsM2TsMode      bool                `json:"EnableMpegtsM2TsMode"`
	TranscodeSeekInfo         TranscodeSeekInfo   `json:"TranscodeSeekInfo"`
	CopyTimestamps            bool                `json:"CopyTimestamps"`
	Context                   EncodingContext     `json:"Context"`
	EnableSubtitlesInManifest bool                `json:"EnableSubtitlesInManifest"`
	MaxAudioChannels          string              `json:"MaxAudioChannels,omitempty"`
	MinSegments               int                 `json:"MinSegments"`
	SegmentLength             int                 `json:"SegmentLength"`
	BreakOnNonKeyFrames       bool                `json:"BreakOnNonKeyFrames"`
	Conditions                []ProfileCondition  `json:"Conditions"`
	EnableAudioVbrEncoding    bool                `json:"EnableAudioVbrEncoding"`
}

// UnmarshalJSON applies the C# defaults.
func (p *TranscodingProfile) UnmarshalJSON(b []byte) error {
	type alias TranscodingProfile
	a := alias{Protocol: StreamProtocolHTTP, TranscodeSeekInfo: SeekAuto, Context: ContextStreaming, EnableAudioVbrEncoding: true, Type: DlnaAudio}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	if a.Protocol == "" {
		a.Protocol = StreamProtocolHTTP
	}
	if a.Context == "" {
		a.Context = ContextStreaming
	}
	if a.TranscodeSeekInfo == "" {
		a.TranscodeSeekInfo = SeekAuto
	}
	*p = TranscodingProfile(a)
	return nil
}

// ContainerProfile is MediaBrowser.Model/Dlna/ContainerProfile.cs.
type ContainerProfile struct {
	Type         DlnaProfileType    `json:"Type"`
	Conditions   []ProfileCondition `json:"Conditions"`
	Container    string             `json:"Container,omitempty"`
	SubContainer string             `json:"SubContainer,omitempty"`
}

// CodecProfile is MediaBrowser.Model/Dlna/CodecProfile.cs.
type CodecProfile struct {
	Type            CodecType          `json:"Type"`
	Conditions      []ProfileCondition `json:"Conditions"`
	ApplyConditions []ProfileCondition `json:"ApplyConditions"`
	Codec           string             `json:"Codec,omitempty"`
	Container       string             `json:"Container,omitempty"`
	SubContainer    string             `json:"SubContainer,omitempty"`
}

// SubtitleProfile is MediaBrowser.Model/Dlna/SubtitleProfile.cs.
type SubtitleProfile struct {
	Format    string                 `json:"Format,omitempty"`
	Method    SubtitleDeliveryMethod `json:"Method"`
	DidlMode  string                 `json:"DidlMode,omitempty"`
	Language  string                 `json:"Language,omitempty"`
	Container string                 `json:"Container,omitempty"`
}

// UnmarshalJSON defaults Method to Encode (enum value 0).
func (p *SubtitleProfile) UnmarshalJSON(b []byte) error {
	type alias SubtitleProfile
	a := alias{Method: SubtitleEncode}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*p = SubtitleProfile(a)
	return nil
}

// DeviceProfile is MediaBrowser.Model/Dlna/DeviceProfile.cs.
type DeviceProfile struct {
	Name                             string               `json:"Name,omitempty"`
	Id                               string               `json:"Id,omitempty"`
	MaxStreamingBitrate              *int                 `json:"MaxStreamingBitrate,omitempty"`
	MaxStaticBitrate                 *int                 `json:"MaxStaticBitrate,omitempty"`
	MusicStreamingTranscodingBitrate *int                 `json:"MusicStreamingTranscodingBitrate,omitempty"`
	MaxStaticMusicBitrate            *int                 `json:"MaxStaticMusicBitrate,omitempty"`
	DirectPlayProfiles               []DirectPlayProfile  `json:"DirectPlayProfiles"`
	TranscodingProfiles              []TranscodingProfile `json:"TranscodingProfiles"`
	ContainerProfiles                []ContainerProfile   `json:"ContainerProfiles"`
	CodecProfiles                    []CodecProfile       `json:"CodecProfiles"`
	SubtitleProfiles                 []SubtitleProfile    `json:"SubtitleProfiles"`
}

// NewDeviceProfile returns the C# defaults.
func NewDeviceProfile() *DeviceProfile {
	return &DeviceProfile{
		MaxStreamingBitrate:              IntPtr(8000000),
		MaxStaticBitrate:                 IntPtr(8000000),
		MusicStreamingTranscodingBitrate: IntPtr(128000),
		MaxStaticMusicBitrate:            IntPtr(8000000),
		DirectPlayProfiles:               []DirectPlayProfile{},
		TranscodingProfiles:              []TranscodingProfile{},
		ContainerProfiles:                []ContainerProfile{},
		CodecProfiles:                    []CodecProfile{},
		SubtitleProfiles:                 []SubtitleProfile{},
	}
}

// UnmarshalJSON applies the C# defaults; an explicit null keeps null.
func (p *DeviceProfile) UnmarshalJSON(b []byte) error {
	b = relaxNumbers(b, numericProfileKeys...)
	type alias DeviceProfile
	a := alias(*NewDeviceProfile())
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	// System.Text.Json sets a property to null when the JSON says null.
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) == nil {
		for k, v := range raw {
			if string(v) != "null" {
				continue
			}
			switch strings.ToLower(k) {
			case "maxstreamingbitrate":
				a.MaxStreamingBitrate = nil
			case "maxstaticbitrate":
				a.MaxStaticBitrate = nil
			case "musicstreamingtranscodingbitrate":
				a.MusicStreamingTranscodingBitrate = nil
			case "maxstaticmusicbitrate":
				a.MaxStaticMusicBitrate = nil
			}
		}
	}
	*p = DeviceProfile(a)
	return nil
}

// PlaybackInfoDto is Jellyfin.Api/Models/MediaInfoDtos/PlaybackInfoDto.cs.
type PlaybackInfoDto struct {
	UserId                              string         `json:"UserId,omitempty"`
	MaxStreamingBitrate                 *int           `json:"MaxStreamingBitrate,omitempty"`
	StartTimeTicks                      *int64         `json:"StartTimeTicks,omitempty"`
	AudioStreamIndex                    *int           `json:"AudioStreamIndex,omitempty"`
	SubtitleStreamIndex                 *int           `json:"SubtitleStreamIndex,omitempty"`
	MaxAudioChannels                    *int           `json:"MaxAudioChannels,omitempty"`
	MediaSourceId                       string         `json:"MediaSourceId,omitempty"`
	LiveStreamId                        string         `json:"LiveStreamId,omitempty"`
	DeviceProfile                       *DeviceProfile `json:"DeviceProfile,omitempty"`
	EnableDirectPlay                    *bool          `json:"EnableDirectPlay,omitempty"`
	EnableDirectStream                  *bool          `json:"EnableDirectStream,omitempty"`
	EnableTranscoding                   *bool          `json:"EnableTranscoding,omitempty"`
	AllowVideoStreamCopy                *bool          `json:"AllowVideoStreamCopy,omitempty"`
	AllowAudioStreamCopy                *bool          `json:"AllowAudioStreamCopy,omitempty"`
	AutoOpenLiveStream                  *bool          `json:"AutoOpenLiveStream,omitempty"`
	AlwaysBurnInSubtitleWhenTranscoding *bool          `json:"AlwaysBurnInSubtitleWhenTranscoding,omitempty"`
}

// OpenLiveStreamDto is Jellyfin.Api/Models/MediaInfoDtos/OpenLiveStreamDto.cs.
type OpenLiveStreamDto struct {
	OpenToken                           string          `json:"OpenToken,omitempty"`
	UserId                              string          `json:"UserId,omitempty"`
	PlaySessionId                       string          `json:"PlaySessionId,omitempty"`
	MaxStreamingBitrate                 *int            `json:"MaxStreamingBitrate,omitempty"`
	StartTimeTicks                      *int64          `json:"StartTimeTicks,omitempty"`
	AudioStreamIndex                    *int            `json:"AudioStreamIndex,omitempty"`
	SubtitleStreamIndex                 *int            `json:"SubtitleStreamIndex,omitempty"`
	MaxAudioChannels                    *int            `json:"MaxAudioChannels,omitempty"`
	ItemId                              string          `json:"ItemId,omitempty"`
	EnableDirectPlay                    *bool           `json:"EnableDirectPlay,omitempty"`
	EnableDirectStream                  *bool           `json:"EnableDirectStream,omitempty"`
	AlwaysBurnInSubtitleWhenTranscoding *bool           `json:"AlwaysBurnInSubtitleWhenTranscoding,omitempty"`
	DeviceProfile                       *DeviceProfile  `json:"DeviceProfile,omitempty"`
	DirectPlayProtocols                 []MediaProtocol `json:"DirectPlayProtocols"`
}

// UnmarshalJSON defaults Type to Audio (enum value 0).
func (p *DirectPlayProfile) UnmarshalJSON(b []byte) error {
	type alias DirectPlayProfile
	a := alias{Type: DlnaAudio}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*p = DirectPlayProfile(a)
	return nil
}

// UnmarshalJSON defaults Type to Audio (enum value 0).
func (p *ContainerProfile) UnmarshalJSON(b []byte) error {
	type alias ContainerProfile
	a := alias{Type: DlnaAudio}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*p = ContainerProfile(a)
	return nil
}

// UnmarshalJSON defaults Type to Video (enum value 0).
func (p *CodecProfile) UnmarshalJSON(b []byte) error {
	type alias CodecProfile
	a := alias{Type: CodecVideo}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*p = CodecProfile(a)
	return nil
}
