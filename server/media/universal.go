// Port of Jellyfin.Api/Controllers/UniversalAudioController.cs.
package media

import (
	"strconv"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/media/dlna"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	jf.Route("GET", "/Audio/{itemId}/universal", jf.Authenticated, universalAudio)
}

// universalDeviceProfile is UniversalAudioController.GetDeviceProfile.
func universalDeviceProfile(containers []string, transcodingContainer, audioCodec string, protocol model.MediaStreamProtocol,
	breakOnNonKeyFrames bool, transcodingAudioChannels, maxSampleRate, maxBitDepth, maxChannels *int) *model.DeviceProfile {
	p := model.NewDeviceProfile()
	for _, c := range containers {
		parts := dlna.Split(strings.ReplaceAll(c, "|", ","))
		if len(parts) == 0 {
			continue
		}
		dp := model.DirectPlayProfile{Type: model.DlnaAudio, Container: parts[0]}
		if len(parts) > 1 {
			dp.AudioCodec = strings.Join(parts[1:], ",")
		}
		p.DirectPlayProfiles = append(p.DirectPlayProfiles, dp)
	}
	tp := model.TranscodingProfile{Type: model.DlnaAudio, Context: model.ContextStreaming, Container: orStr(transcodingContainer, "mp3"),
		AudioCodec: orStr(audioCodec, "mp3"), Protocol: protocol, BreakOnNonKeyFrames: breakOnNonKeyFrames,
		TranscodeSeekInfo: model.SeekAuto, EnableAudioVbrEncoding: true, Conditions: []model.ProfileCondition{}}
	if transcodingAudioChannels != nil {
		tp.MaxAudioChannels = strconv.Itoa(*transcodingAudioChannels)
	}
	p.TranscodingProfiles = []model.TranscodingProfile{tp}
	var conds []model.ProfileCondition
	add := func(prop model.ProfileConditionValue, v *int) {
		if v != nil {
			conds = append(conds, model.ProfileCondition{Condition: model.CondLessThanEqual, Property: prop, Value: strconv.Itoa(*v)})
		}
	}
	add(model.PropAudioSampleRate, maxSampleRate)
	add(model.PropAudioBitDepth, maxBitDepth)
	add(model.PropAudioChannels, maxChannels)
	if len(conds) > 0 {
		p.CodecProfiles = []model.CodecProfile{{Type: model.CodecAudio, Container: strings.Join(containers, ","), Conditions: conds, ApplyConditions: []model.ProfileCondition{}}}
	}
	return p
}

func universalAudio(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := jf.UserFor(c, c.Query("userId"))
	if err != nil {
		return nil, err
	}
	it, err := loadItemFor(c.Param("itemId"), u)
	if err != nil {
		return nil, err
	}
	containers := c.QueryAll("container")
	transcodingContainer := c.Query("transcodingContainer")
	audioCodec := c.Query("audioCodec")
	if !containerRegex.MatchString(transcodingContainer) || !containerRegex.MatchString(audioCodec) {
		return nil, jf.BadRequest("invalid codec or container")
	}
	var protocol *model.MediaStreamProtocol
	if v := c.Query("transcodingProtocol"); v != "" {
		if m, ok := model.ParseEnum(v, []string{"http", "hls"}); ok {
			p := model.MediaStreamProtocol(m)
			protocol = &p
		}
	}
	maxCh := queryIntPtr(c, "maxAudioChannels")
	maxStreaming := queryIntPtr(c, "maxStreamingBitrate")
	audioBitRate := queryIntPtr(c, "audioBitRate")
	start := queryInt64Ptr(c, "startTimeTicks")
	maxSR := queryIntPtr(c, "maxAudioSampleRate")
	maxBD := queryIntPtr(c, "maxAudioBitDepth")
	breakNK := qbool(c, "breakOnNonKeyFrames", false)
	mediaSourceID := c.Query("mediaSourceId")
	deviceID := c.Query("deviceId")

	proto := model.StreamProtocolHTTP
	if protocol != nil {
		proto = *protocol
	}
	profile := universalDeviceProfile(containers, transcodingContainer, audioCodec, proto, breakNK, queryIntPtr(c, "transcodingAudioChannels"), maxSR, maxBD, maxCh)
	info := getPlaybackInfoInternal(it, u, mediaSourceID, "")
	if len(info.MediaSources) == 0 {
		return nil, jf.NotFound("No media source")
	}
	var startTicks int64
	if start != nil {
		startTicks = *start
	}
	mb := maxStreaming
	if mb == nil {
		mb = profile.MaxStreamingBitrate
	}
	for _, s := range info.MediaSources {
		s.TranscodingContainer = transcodingContainer
		s.TranscodingContainerSet = transcodingContainer != ""
		if protocol != nil {
			s.TranscodingSubProtocol = *protocol
		}
		setDeviceSpecificData(c, it, s, profile, u, mb, startTicks, mediaSourceID, nil, nil, maxCh, info.PlaySessionId, true, true, true, true, true, false)
	}
	sortPlaybackSources(info, maxStreaming)
	for _, s := range info.MediaSources {
		s.Container = dlna.NormalizeMediaSourceFormatIntoSingleContainer(s.Container, profile, model.DlnaVideo, nil)
	}
	ms := info.MediaSources[0]
	if ms.SupportsDirectPlay && ms.Protocol == model.ProtocolHttp && qbool(c, "enableRedirection", true) && ms.IsRemote && qbool(c, "enableRemoteMedia", false) {
		return jf.Redirect(ms.Path), nil
	}
	isStatic := ms.SupportsDirectStream
	reasons := ""
	if ms.TranscodeReasons != 0 {
		reasons = strings.Join(ms.TranscodeReasons.Names(), ", ")
	}
	r := &streamRequest{ItemID: it.ID, PlaySessionID: info.PlaySessionId, MediaSourceID: mediaSourceID, DeviceID: deviceID,
		EnableAutoStreamCopy: true, AllowAudioStreamCopy: true, AllowVideoStreamCopy: true, BreakOnNonKeyFrames: breakNK,
		AudioSampleRate: maxSR, MaxAudioChannels: maxCh, MaxAudioBitDepth: maxBD, StartTimeTicks: start,
		TranscodeReasons: reasons, Context: model.ContextStatic, EnableAudioVbrEncoding: qbool(c, "enableAudioVbrEncoding", true),
		StreamOptions: map[string]string{}}
	if !isStatic && ms.TranscodingSubProtocol == model.StreamProtocolHLS {
		seg := "ts"
		if strings.EqualFold(transcodingContainer, "mp4") {
			seg = "mp4"
		}
		if strings.EqualFold(ms.TranscodingContainer, "ts") || strings.EqualFold(ms.TranscodingContainer, "mp4") {
			seg = ms.TranscodingContainer
		}
		r.Container, r.Static, r.SegmentContainer = ".m3u8", isStatic, seg
		r.AudioCodec = audioCodec
		if ms.TranscodeReasons == model.ContainerNotSupported {
			r.AudioCodec = "copy"
		}
		r.AudioBitRate = firstInt(audioBitRate, maxStreaming)
		r.SubtitleMethod = model.SubtitleHls
		st, err := buildStreamState(c, r, true)
		if err != nil {
			return nil, err
		}
		resp := m3u8Response(buildMasterPlaylist(c, st))
		resp.Headers["Expires"] = "0"
		return resp, nil
	}
	r.Static = isStatic
	if !isStatic {
		r.Container = "." + ms.TranscodingContainer
		r.AudioBitRate = firstInt(audioBitRate, maxStreaming)
	}
	r.AudioCodec = audioCodec
	r.AudioChannels = maxCh
	r.CopyTimestamps = true
	r.SubtitleMethod = model.SubtitleEmbed
	st, err := buildStreamState(c, r, false)
	if err != nil {
		return nil, err
	}
	if r.Static {
		if st.InputProtocol == model.ProtocolHttp {
			return jf.Redirect(st.MediaPath), nil
		}
		ct := mimeOrEmpty("." + st.OutputContainer)
		if ct == "" {
			ct = MimeType(st.MediaPath)
		}
		return &wasmserver.Response{Status: 200, File: &wasmserver.FileBody{Path: st.MediaPath, ContentType: ct}}, nil
	}
	return progressiveTranscode(c, st)
}
