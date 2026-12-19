// Port of MediaBrowser.Model/Dlna/ConditionProcessor.cs.
package dlna

import (
	"strconv"
	"strings"

	"github.com/amitbet/jellyfin-server/server/model"
)

// VideoConditionInput holds the values IsVideoConditionSatisfied checks.
type VideoConditionInput struct {
	Width, Height, BitDepth, Bitrate *int
	Profile                          string
	RangeType                        *model.VideoRangeType
	Level                            *float64
	Framerate                        *float64
	PacketLength                     *int
	Timestamp                        *model.TransportStreamTimestamp
	IsAnamorphic, IsInterlaced       *bool
	RefFrames                        *int
	NumStreams                       int
	NumVideoStreams, NumAudioStreams *int
	CodecTag                         string
	IsAvc                            *bool
}

// IsVideoConditionSatisfied is ConditionProcessor.IsVideoConditionSatisfied.
func IsVideoConditionSatisfied(c *model.ProfileCondition, v *VideoConditionInput) bool {
	switch c.Property {
	case model.PropIsInterlaced:
		return condBool(c, v.IsInterlaced)
	case model.PropIsAnamorphic:
		return condBool(c, v.IsAnamorphic)
	case model.PropIsAvc:
		return condBool(c, v.IsAvc)
	case model.PropVideoFramerate:
		return condDouble(c, v.Framerate)
	case model.PropVideoLevel:
		return condDouble(c, v.Level)
	case model.PropVideoProfile:
		return condString(c, v.Profile)
	case model.PropVideoRangeType:
		return condRangeType(c, v.RangeType)
	case model.PropVideoCodecTag:
		return condString(c, v.CodecTag)
	case model.PropPacketLength:
		return condInt(c, v.PacketLength)
	case model.PropVideoBitDepth:
		return condInt(c, v.BitDepth)
	case model.PropVideoBitrate:
		return condInt(c, v.Bitrate)
	case model.PropHeight:
		return condInt(c, v.Height)
	case model.PropWidth:
		return condInt(c, v.Width)
	case model.PropRefFrames:
		return condInt(c, v.RefFrames)
	case model.PropNumStreams:
		n := v.NumStreams
		return condInt(c, &n)
	case model.PropNumAudioStreams:
		return condInt(c, v.NumAudioStreams)
	case model.PropNumVideoStreams:
		return condInt(c, v.NumVideoStreams)
	case model.PropVideoTimestamp:
		return condTimestamp(c, v.Timestamp)
	}
	return true
}

// IsImageConditionSatisfied is ConditionProcessor.IsImageConditionSatisfied.
func IsImageConditionSatisfied(c *model.ProfileCondition, width, height *int) bool {
	switch c.Property {
	case model.PropHeight:
		return condInt(c, height)
	case model.PropWidth:
		return condInt(c, width)
	}
	// C# throws ArgumentException; treat as unsatisfied-neutral.
	return true
}

// IsAudioConditionSatisfied is ConditionProcessor.IsAudioConditionSatisfied.
// C# throws for an unexpected property; that would fail the whole
// PlaybackInfo request, so such conditions are ignored (satisfied) here.
func IsAudioConditionSatisfied(c *model.ProfileCondition, channels, bitrate, sampleRate, bitDepth *int) bool {
	switch c.Property {
	case model.PropAudioBitrate:
		return condInt(c, bitrate)
	case model.PropAudioChannels:
		return condInt(c, channels)
	case model.PropAudioSampleRate:
		return condInt(c, sampleRate)
	case model.PropAudioBitDepth:
		return condInt(c, bitDepth)
	}
	return true
}

// IsVideoAudioConditionSatisfied is ConditionProcessor.IsVideoAudioConditionSatisfied.
func IsVideoAudioConditionSatisfied(c *model.ProfileCondition, channels, bitrate, sampleRate, bitDepth *int, profile string, isSecondary *bool) bool {
	switch c.Property {
	case model.PropAudioProfile:
		return condString(c, profile)
	case model.PropAudioBitrate:
		return condInt(c, bitrate)
	case model.PropAudioChannels:
		return condInt(c, channels)
	case model.PropIsSecondaryAudio:
		return condBool(c, isSecondary)
	case model.PropAudioSampleRate:
		return condInt(c, sampleRate)
	case model.PropAudioBitDepth:
		return condInt(c, bitDepth)
	}
	return true
}

// parseInt is int.TryParse(NumberStyles.Integer, InvariantCulture).
func parseInt(s string) (int, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 32)
	return int(n), err == nil
}

// parseDouble is double.TryParse(Float|AllowThousands, InvariantCulture).
func parseDouble(s string) (float64, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

func parseBool(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

func condInt(c *model.ProfileCondition, cur *int) bool {
	if cur == nil {
		return !c.IsRequired
	}
	if c.Condition == model.CondEqualsAny {
		for _, s := range strings.Split(c.Value, "|") {
			if v, ok := parseInt(s); ok && v == *cur {
				return true
			}
		}
		return false
	}
	if v, ok := parseInt(c.Value); ok {
		switch c.Condition {
		case model.CondEquals:
			return *cur == v
		case model.CondGreaterThanEqual:
			return *cur >= v
		case model.CondLessThanEqual:
			return *cur <= v
		case model.CondNotEquals:
			return *cur != v
		}
	}
	return false
}

func condString(c *model.ProfileCondition, cur string) bool {
	if cur == "" {
		return !c.IsRequired
	}
	switch c.Condition {
	case model.CondEqualsAny:
		for _, s := range strings.Split(c.Value, "|") {
			if strings.EqualFold(s, cur) {
				return true
			}
		}
		return false
	case model.CondEquals:
		return strings.EqualFold(cur, c.Value)
	case model.CondNotEquals:
		return !strings.EqualFold(cur, c.Value)
	}
	return false
}

func condBool(c *model.ProfileCondition, cur *bool) bool {
	if cur == nil {
		return !c.IsRequired
	}
	if v, ok := parseBool(c.Value); ok {
		switch c.Condition {
		case model.CondEquals:
			return *cur == v
		case model.CondNotEquals:
			return *cur != v
		}
	}
	return false
}

func condDouble(c *model.ProfileCondition, cur *float64) bool {
	if cur == nil {
		return !c.IsRequired
	}
	if c.Condition == model.CondEqualsAny {
		for _, s := range strings.Split(c.Value, "|") {
			if v, ok := parseDouble(s); ok && v == *cur {
				return true
			}
		}
		return false
	}
	if v, ok := parseDouble(c.Value); ok {
		switch c.Condition {
		case model.CondEquals:
			return *cur == v
		case model.CondGreaterThanEqual:
			return *cur >= v
		case model.CondLessThanEqual:
			return *cur <= v
		case model.CondNotEquals:
			return *cur != v
		}
	}
	return false
}

func condTimestamp(c *model.ProfileCondition, cur *model.TransportStreamTimestamp) bool {
	if cur == nil {
		return !c.IsRequired
	}
	exp, ok := model.ParseEnum(c.Value, model.TransportStreamTimestampNames)
	if !ok {
		return false
	}
	switch c.Condition {
	case model.CondEquals:
		return string(*cur) == exp
	case model.CondNotEquals:
		return string(*cur) != exp
	}
	return false
}

func condRangeType(c *model.ProfileCondition, cur *model.VideoRangeType) bool {
	if cur == nil || *cur == model.RangeTypeUnknown {
		return !c.IsRequired
	}
	if *cur == model.RangeTypeHDR10Plus {
		h := model.RangeTypeHDR10
		if condRangeType(c, &h) {
			return true
		}
	}
	if c.Condition == model.CondEqualsAny {
		for _, s := range strings.Split(c.Value, "|") {
			if v, ok := model.ParseEnum(s, model.VideoRangeTypeNames); ok && v == string(*cur) {
				return true
			}
		}
		return false
	}
	if v, ok := model.ParseEnum(c.Value, model.VideoRangeTypeNames); ok {
		switch c.Condition {
		case model.CondEquals:
			return string(*cur) == v
		case model.CondNotEquals:
			return string(*cur) != v
		}
	}
	return false
}
