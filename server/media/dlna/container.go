// Package dlna ports MediaBrowser.Model/Dlna: the playback decision engine
// (StreamBuilder), ConditionProcessor, ContainerHelper and StreamInfo.
//
// Port of MediaBrowser.Model/Extensions/ContainerHelper.cs and the
// Supports*/Contains* helpers of DirectPlayProfile.cs, ContainerProfile.cs,
// CodecProfile.cs and SubtitleProfile.cs.
package dlna

import (
	"strings"

	"github.com/amitbet/jellyfin-server/server/model"
)

// ContainsContainer is ContainerHelper.ContainsContainer(string?, string?).
// A leading '-' on profileContainers makes it a negative list; an empty
// profile list supports everything.
func ContainsContainer(profileContainers, inputContainer string) bool {
	neg := false
	if strings.HasPrefix(profileContainers, "-") {
		neg = true
		profileContainers = profileContainers[1:]
	}
	return ContainsContainerNeg(profileContainers, neg, inputContainer)
}

// ContainsContainerNeg is ContainsContainer(string?, bool, string?).
func ContainsContainerNeg(profileContainers string, isNegativeList bool, inputContainer string) bool {
	if inputContainer == "" {
		// The C# string overload returns isNegativeList for a null/empty
		// input, but an empty profile list (checked first by the span
		// overload) still wins when called through the span path. The
		// string path checks input first.
		if profileContainers == "" {
			return isNegativeList
		}
		return isNegativeList
	}
	if profileContainers == "" {
		return true
	}
	profiles := strings.Split(profileContainers, ",")
	for _, c := range strings.Split(inputContainer, ",") {
		if c == "" {
			continue
		}
		for _, p := range profiles {
			if p != "" && strings.EqualFold(c, p) {
				return !isNegativeList
			}
		}
	}
	return isNegativeList
}

// containsContainerSpan is the ReadOnlySpan overload: the empty profile
// check comes before the empty input check.
func containsContainerSpan(profileContainers string, isNegativeList bool, inputContainer string) bool {
	if profileContainers == "" {
		return true
	}
	if inputContainer == "" {
		return isNegativeList
	}
	return ContainsContainerNeg(profileContainers, isNegativeList, inputContainer)
}

// ContainsContainerSpan is ContainsContainer(string?, ReadOnlySpan<char>).
func ContainsContainerSpan(profileContainers, inputContainer string) bool {
	neg := false
	if strings.HasPrefix(profileContainers, "-") {
		neg = true
		profileContainers = profileContainers[1:]
	}
	return containsContainerSpan(profileContainers, neg, inputContainer)
}

// ContainsContainerList is ContainsContainer(IReadOnlyList<string>?, bool, string).
func ContainsContainerList(profileContainers []string, isNegativeList bool, inputContainer string) bool {
	if profileContainers == nil {
		return true
	}
	for _, c := range Split(inputContainer) {
		for _, p := range profileContainers {
			if strings.EqualFold(p, c) {
				return !isNegativeList
			}
		}
	}
	return isNegativeList
}

// Split is ContainerHelper.Split (removes empty entries).
func Split(input string) []string {
	out := []string{}
	for _, s := range strings.Split(input, ",") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// SupportsContainer is DirectPlayProfile.SupportsContainer.
func SupportsContainer(p *model.DirectPlayProfile, container string) bool {
	return ContainsContainer(p.Container, container)
}

// SupportsVideoCodec is DirectPlayProfile.SupportsVideoCodec.
func SupportsVideoCodec(p *model.DirectPlayProfile, codec string) bool {
	return p.Type == model.DlnaVideo && ContainsContainer(p.VideoCodec, codec)
}

// SupportsAudioCodec is DirectPlayProfile.SupportsAudioCodec.
func SupportsAudioCodec(p *model.DirectPlayProfile, codec string) bool {
	return (p.Type == model.DlnaAudio || p.Type == model.DlnaVideo) && ContainsContainer(p.AudioCodec, codec)
}

// ContainerProfileContains is ContainerProfile.ContainsContainer (span overload).
func ContainerProfileContains(p *model.ContainerProfile, container string, useSubContainer bool) bool {
	c := p.Container
	if useSubContainer && strings.EqualFold(p.Container, "hls") {
		c = p.SubContainer
	}
	return ContainsContainerSpan(c, container)
}

func codecProfileContainer(p *model.CodecProfile, useSubContainer bool) string {
	if useSubContainer && strings.EqualFold(p.Container, "hls") {
		return p.SubContainer
	}
	return p.Container
}

// CodecProfileContainsAnyCodecs is CodecProfile.ContainsAnyCodec(IReadOnlyList<string>, ...).
func CodecProfileContainsAnyCodecs(p *model.CodecProfile, codecs []string, container string, useSubContainer bool) bool {
	if !ContainsContainer(codecProfileContainer(p, useSubContainer), container) {
		return false
	}
	for _, c := range codecs {
		if ContainsContainerNeg(p.Codec, false, c) {
			return true
		}
	}
	return false
}

// CodecProfileContainsAnyCodec is CodecProfile.ContainsAnyCodec(string?, ...)
// (which goes through the span overload).
func CodecProfileContainsAnyCodec(p *model.CodecProfile, codec, container string, useSubContainer bool) bool {
	return ContainsContainer(codecProfileContainer(p, useSubContainer), container) && containsContainerSpan(p.Codec, false, codec)
}

// SubtitleSupportsLanguage is SubtitleProfile.SupportsLanguage.
func SubtitleSupportsLanguage(p *model.SubtitleProfile, lang string) bool {
	if p.Language == "" {
		return true
	}
	if lang == "" {
		lang = "und"
	}
	return ContainsContainer(p.Language, lang)
}
