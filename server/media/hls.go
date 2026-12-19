// Port of Jellyfin.Api/Controllers/DynamicHlsController.cs (master, main,
// live playlists and hls1 segments), Jellyfin.Api/Helpers/DynamicHlsHelper.cs
// (GetMasterHlsPlaylist and the CODECS/RESOLUTION/FRAME-RATE/VIDEO-RANGE
// fields), Jellyfin.Api/Helpers/HlsCodecStringHelpers.cs and
// src/Jellyfin.MediaEncoding.Hls/Playlist/DynamicHlsPlaylistGenerator.cs.
//
// The host serves indexed source fragments or fixed-length encoder output.
// The initialization segment of fMP4 is index -1.
package media

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	for _, kind := range []string{"Videos", "Audio"} {
		isVideo := kind == "Videos"
		jf.Route("GET", "/"+kind+"/{itemId}/master.m3u8", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return masterPlaylist(c, isVideo) })
		jf.Route("GET", "/"+kind+"/{itemId}/main.m3u8", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return variantPlaylist(c, isVideo) })
		jf.Route("GET", "/"+kind+"/{itemId}/hls1/{playlistId}/{segment}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return hlsSegment(c, isVideo) })
	}
	jf.Route("GET", "/Videos/{itemId}/live.m3u8", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return variantPlaylist(c, true) })
}

const m3u8Mime = "application/x-mpegURL"

func m3u8Response(body string) *wasmserver.Response {
	return &wasmserver.Response{Status: http.StatusOK, Body: &body, Headers: map[string]string{"Content-Type": m3u8Mime}}
}

// orderedQuery keeps the request's query as an ordered list (the host
// delivers it as a map, so keys are sorted for a stable order).
type orderedQuery struct {
	keys []string
	vals map[string]string
}

func queryOf(c *jf.Ctx) *orderedQuery {
	q := &orderedQuery{vals: map[string]string{}}
	for k, v := range c.Req.Query {
		q.keys = append(q.keys, k)
		q.vals[k] = v
	}
	sort.Slice(q.keys, func(i, j int) bool { return strings.ToLower(q.keys[i]) < strings.ToLower(q.keys[j]) })
	return q
}

func (q *orderedQuery) clone() *orderedQuery {
	c := &orderedQuery{keys: append([]string{}, q.keys...), vals: map[string]string{}}
	for k, v := range q.vals {
		c.vals[k] = v
	}
	return c
}

func (q *orderedQuery) get(name string) string {
	for _, k := range q.keys {
		if strings.EqualFold(k, name) {
			return q.vals[k]
		}
	}
	return ""
}

// set replaces a key (case-insensitively, like ASP.NET's query dictionary
// from QueryHelpers.ParseQuery, which is case-insensitive).
func (q *orderedQuery) set(name, value string) {
	for _, k := range q.keys {
		if strings.EqualFold(k, name) {
			q.vals[k] = value
			return
		}
	}
	q.keys = append(q.keys, name)
	q.vals[name] = value
}

// String is QueryString.ToString(): "?a=b&c=d" or "".
func (q *orderedQuery) String() string {
	if len(q.keys) == 0 {
		return ""
	}
	var parts []string
	for _, k := range q.keys {
		parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(q.vals[k]))
	}
	return "?" + strings.Join(parts, "&")
}

// appendParam adds k=v to a "?a=b" query string (or starts one).
func appendParam(qs, k, v string) string {
	if qs == "" {
		return "?" + k + "=" + v
	}
	return qs + "&" + k + "=" + v
}

// masterPlaylist is DynamicHlsHelper.GetMasterHlsPlaylist.
func masterPlaylist(c *jf.Ctx, isVideo bool) (*wasmserver.Response, error) {
	if c.Query("mediaSourceId") == "" {
		return nil, jf.BadRequest("mediaSourceId is required")
	}
	r, err := parseStreamRequest(c, isVideo, "")
	if err != nil {
		return nil, err
	}
	st, err := buildStreamState(c, r, true)
	if err != nil {
		return nil, err
	}
	if c.Req.Method == "HEAD" {
		return &wasmserver.Response{Status: http.StatusOK, Headers: map[string]string{"Content-Type": m3u8Mime, "Expires": "0"}}, nil
	}
	resp := m3u8Response(buildMasterPlaylist(c, st))
	resp.Headers["Expires"] = "0"
	return resp, nil
}

func buildMasterPlaylist(c *jf.Ctx, st *streamState) string {
	totalBitrate := deref(st.OutputAudioBitrate) + deref(st.OutputVideoBitrate)
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	q := queryOf(c)
	if len(st.remuxDurations) == 0 && !strings.EqualFold(st.OutputAudioCodec, q.get("AudioCodec")) {
		q.set("AudioCodec", st.OutputAudioCodec)
	}
	qs := q.String()
	if strings.TrimSpace(st.Req.SegmentContainer) != "" && !strings.Contains(strings.ToLower(qs), "segmentcontainer") {
		qs = appendParam(qs, "SegmentContainer", st.Req.SegmentContainer)
	}
	if strings.TrimSpace(st.Req.TranscodeReasons) != "" && !strings.Contains(strings.ToLower(qs), "transcodereasons=") {
		qs = appendParam(qs, "TranscodeReasons", st.Req.TranscodeReasons)
	}
	if st.VideoStream != nil && st.Req.IsVideo && st.VideoStream.Rotation != nil && *st.VideoStream.Rotation != 0 &&
		isCopy(st.OutputVideoCodec) && strings.TrimSpace(st.Req.SegmentContainer) != "" && !strings.EqualFold(st.Req.SegmentContainer, "mp4") {
		qs = appendParam(qs, "AllowVideoStreamCopy", "false")
	}
	baseURL := "main.m3u8"
	playlistURL := baseURL + qs
	playlistQuery, _ := url.ParseQuery(strings.TrimPrefix(qs, "?"))

	var subs []*model.MediaStream
	for _, s := range st.MediaSource.MediaStreams {
		if s.IsTextSubtitleStream() {
			subs = append(subs, s)
		}
	}
	group := ""
	if len(subs) > 0 && (st.SubtitleDeliveryMethod == model.SubtitleHls || st.Req.EnableSubtitlesInManifest) {
		group = "subs"
	}
	if st.SubtitleStream != nil && st.SubtitleDeliveryMethod == model.SubtitleEncode {
		group = ""
	}
	if group != "" {
		addSubtitles(st, subs, &b, tokenOf(c))
	}
	basic := appendPlaylist(&b, st, playlistURL, totalBitrate, group)

	withQuery := func(base string, set map[string]string) string {
		vals := url.Values{}
		for k, v := range playlistQuery {
			vals[k] = append([]string{}, v...)
		}
		for k, v := range set {
			for existing := range vals {
				if strings.EqualFold(existing, k) {
					delete(vals, existing)
				}
			}
			vals.Set(k, v)
		}
		return base + "?" + vals.Encode()
	}
	if st.VideoStream != nil && st.Req.IsVideo {
		opts := encodingOptions()
		for _, sdr := range []string{"av1", "hevc"} {
			allowed := (opts.AllowAv1Encoding && sdr == "av1" && strings.EqualFold(st.ActualOutputVideoCodec(), "av1")) ||
				(opts.AllowHevcEncoding && sdr == "hevc" && strings.EqualFold(st.ActualOutputVideoCodec(), "hevc"))
			if allowed && isCopy(st.OutputVideoCodec) && st.VideoStream.VideoRange() == model.VideoRangeHDR {
				st.OutputVideoCodec = sdr
				u := withQuery(baseURL, map[string]string{"VideoCodec": sdr, sdr + "-profile": "main", "AllowVideoStreamCopy": "false"})
				appendPlaylist(&b, st, u, totalBitrate, group)
				st.OutputVideoCodec = "copy"
			}
		}
		if isCopy(st.OutputVideoCodec) && st.VideoStream.VideoRange() == model.VideoRangeHDR {
			st.OutputVideoCodec = "h264"
			u := withQuery(baseURL, map[string]string{"VideoCodec": "h264", "AllowVideoStreamCopy": "false"})
			appendPlaylist(&b, st, u, totalBitrate, group)
			st.OutputVideoCodec = "copy"
		}
		if isCopy(st.OutputVideoCodec) && st.VideoStream.Level != nil && *st.VideoStream.Level > 150 &&
			st.VideoStream.VideoRange() == model.VideoRangeSDR && strings.EqualFold(st.ActualOutputVideoCodec(), "hevc") {
			oldField := codecsField(st)
			orig := st.VideoStream.Level
			l := 150.0
			st.VideoStream.Level = &l
			newField := codecsField(st)
			st.VideoStream.Level = orig
			b.WriteString(strings.ReplaceAll(basic, oldField, newField))
		}
	}
	if enableAdaptiveBitrate(c, st) {
		requested := deref(st.Req.VideoBitRate)
		variation := bitrateVariation(totalBitrate)
		u := withQuery(baseURL, map[string]string{"VideoBitrate": strconv.Itoa(requested - variation)})
		appendPlaylist(&b, st, u, totalBitrate-variation, group)
		variation *= 2
		u = withQuery(baseURL, map[string]string{"VideoBitrate": strconv.Itoa(requested - variation)})
		appendPlaylist(&b, st, u, totalBitrate-variation, group)
	}
	if st.Req.IsVideo && st.Req.EnableTrickplay && st.MediaSource != nil && c.Auth != nil {
		appendTrickplay(&b, st.MediaSource.Id, c.Auth.Token, st.User)
	}
	return b.String()
}

func enableAdaptiveBitrate(c *jf.Ctx, st *streamState) bool {
	if jf.IsLocalAddress(c.Req.RemoteAddr) || !st.Req.EnableAdaptiveBitrate || st.MediaPath == "" {
		return false
	}
	if isCopy(st.OutputVideoCodec) || isCopy(st.OutputAudioCodec) || !st.Req.IsVideo {
		return false
	}
	return st.Req.VideoBitRate != nil
}

func bitrateVariation(br int) int {
	switch {
	case br >= 10000000:
		return 2000000
	case br >= 5000000:
		return 1500000
	case br >= 3000000:
		return 1000000
	case br >= 2000000:
		return 500000
	case br >= 1000000:
		return 300000
	case br >= 600000:
		return 200000
	case br >= 400000:
		return 100000
	}
	return 50000
}

// appendPlaylist is DynamicHlsHelper.AppendPlaylist; it returns the entry.
func appendPlaylist(b *strings.Builder, st *streamState, u string, bitrate int, group string) string {
	var p strings.Builder
	p.WriteString("#EXT-X-STREAM-INF:BANDWIDTH=" + strconv.Itoa(bitrate) + ",AVERAGE-BANDWIDTH=" + strconv.Itoa(bitrate))
	p.WriteString(videoRangeField(st))
	p.WriteString(codecsField(st))
	p.WriteString(supplementalCodecsField(st))
	if w, h := st.outputSize(); w != nil && h != nil {
		p.WriteString(",RESOLUTION=" + strconv.Itoa(*w) + "x" + strconv.Itoa(*h))
	}
	var fr *float64
	if t := st.TargetFramerate(); t != nil {
		v := math.Round(float64(*t)*1000) / 1000
		fr = &v
	} else if st.VideoStream != nil && st.VideoStream.RealFrameRate != nil {
		v := math.Round(float64(*st.VideoStream.RealFrameRate)*1000) / 1000
		fr = &v
	}
	if fr != nil {
		p.WriteString(",FRAME-RATE=" + strconv.FormatFloat(*fr, 'f', -1, 64))
	}
	if group != "" {
		p.WriteString(`,SUBTITLES="` + group + `"`)
	}
	p.WriteString("\n" + u + "\n")
	b.WriteString(p.String())
	return p.String()
}

func videoRangeField(st *streamState) string {
	v := st.VideoStream
	if v == nil || v.VideoRange() == model.VideoRangeUnknown {
		return ""
	}
	if !isCopy(st.OutputVideoCodec) {
		return ",VIDEO-RANGE=SDR"
	}
	switch v.VideoRange() {
	case model.VideoRangeSDR:
		return ",VIDEO-RANGE=SDR"
	case model.VideoRangeHDR:
		switch v.VideoRangeType() {
		case model.RangeTypeHLG, model.RangeTypeDOVIWithHLG:
			return ",VIDEO-RANGE=HLG"
		}
		return ",VIDEO-RANGE=PQ"
	}
	return ""
}

// codecsField is DynamicHlsHelper.AppendPlaylistCodecsField.
func codecsField(st *streamState) string {
	video := ""
	if lvl := outputVideoCodecLevel(st); st.ActualOutputVideoCodec() != "" && lvl != nil {
		video = playlistVideoCodecs(st, st.ActualOutputVideoCodec(), *lvl)
	}
	audio := ""
	if st.ActualOutputAudioCodec() != "" {
		audio = playlistAudioCodecs(st)
	}
	codecs := video
	if video != "" && audio != "" {
		codecs += ","
	}
	codecs += audio
	if len(codecs) > 1 {
		return `,CODECS="` + codecs + `"`
	}
	return ""
}

func isDovi(v *model.MediaStream) bool {
	switch v.VideoRangeType() {
	case model.RangeTypeDOVI, model.RangeTypeDOVIWithHDR10, model.RangeTypeDOVIWithHLG, model.RangeTypeDOVIWithSDR,
		model.RangeTypeDOVIWithEL, model.RangeTypeDOVIWithHDR10Plus, model.RangeTypeDOVIWithELHDR10Plus, model.RangeTypeDOVIInvalid:
		return true
	}
	return false
}

// supplementalCodecsField is AppendPlaylistSupplementalCodecsField (the
// host never strips dynamic HDR metadata on a stream copy).
func supplementalCodecsField(st *streamState) string {
	v := st.VideoStream
	if !isCopy(st.OutputVideoCodec) || v == nil {
		return ""
	}
	if isDovi(v) {
		rng := ""
		switch v.VideoRangeType() {
		case model.RangeTypeDOVIWithHDR10, model.RangeTypeDOVIWithHDR10Plus:
			rng = "db1p"
		case model.RangeTypeDOVIWithHLG:
			rng = "db4h"
		}
		if v.DvProfile == nil || v.DvLevel == nil || rng == "" {
			return ""
		}
		fourcc := "dvh1"
		if strings.EqualFold(st.ActualOutputVideoCodec(), "av1") {
			fourcc = "dav1"
		}
		return fmt.Sprintf(`,SUPPLEMENTAL-CODECS="%s.%02d.%02d/%s"`, fourcc, *v.DvProfile, *v.DvLevel, rng)
	}
	if v.VideoRangeType() == model.RangeTypeHDR10Plus {
		lvl := outputVideoCodecLevel(st)
		if st.ActualOutputVideoCodec() == "" || lvl == nil {
			return ""
		}
		return `,SUPPLEMENTAL-CODECS="` + playlistVideoCodecs(st, st.ActualOutputVideoCodec(), *lvl) + `/cdm4"`
	}
	return ""
}

// normalizeTranscodingLevel is EncodingHelper.NormalizeTranscodingLevel.
func normalizeTranscodingLevel(st *streamState, level string) string {
	l, err := strconv.ParseFloat(strings.TrimSpace(level), 64)
	if err != nil {
		return ""
	}
	switch strings.ToLower(st.ActualOutputVideoCodec()) {
	case "av1":
		if l < 0 || l >= 15 {
			return "15"
		}
	case "hevc", "h265":
		if l < 0 || l >= 150 {
			return "150"
		}
	case "h264":
		if l < 0 || l >= 51 {
			return "51"
		}
	}
	return level
}

func orStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func outputVideoCodecLevel(st *streamState) *int {
	level := ""
	codec := strings.ToLower(st.ActualOutputVideoCodec())
	if isCopy(st.OutputVideoCodec) && st.VideoStream != nil && st.VideoStream.Level != nil {
		level = strconv.FormatFloat(*st.VideoStream.Level, 'f', -1, 64)
	} else {
		switch codec {
		case "h264":
			level = normalizeTranscodingLevel(st, orStr(st.requestedLevel(codec), "41"))
		case "h265", "hevc":
			level = normalizeTranscodingLevel(st, orStr(orStr(st.requestedLevel("h265"), st.requestedLevel("hevc")), "120"))
		case "av1":
			level = normalizeTranscodingLevel(st, orStr(st.requestedLevel("av1"), "19"))
		}
	}
	if n, err := strconv.Atoi(level); err == nil {
		return &n
	}
	return nil
}

func outputVideoCodecProfile(st *streamState, codec string) string {
	if isCopy(st.OutputVideoCodec) && st.VideoStream != nil && st.VideoStream.Profile != "" {
		return st.VideoStream.Profile
	}
	if codec != "" {
		if p := st.requestedProfiles(codec); len(p) > 0 {
			return p[0]
		}
	}
	return ""
}

func playlistAudioCodecs(st *streamState) string {
	switch strings.ToLower(st.ActualOutputAudioCodec()) {
	case "aac":
		p := ""
		if ps := st.requestedProfiles("aac"); len(ps) > 0 {
			p = ps[0]
		}
		if strings.EqualFold(p, "HE") {
			return "mp4a.40.5"
		}
		return "mp4a.40.2"
	case "mp3":
		return "mp4a.40.34"
	case "ac3":
		return "ac-3"
	case "eac3":
		return "ec-3"
	case "flac":
		return "fLaC"
	case "alac":
		return "alac"
	case "opus":
		return "Opus"
	}
	return ""
}

func playlistVideoCodecs(st *streamState, codec string, level int) string {
	if level == 0 {
		return ""
	}
	switch strings.ToLower(codec) {
	case "h264":
		return H264String(outputVideoCodecProfile(st, "h264"), level)
	case "h265", "hevc":
		return H265String(outputVideoCodecProfile(st, "hevc"), level)
	case "av1":
		bd := 8
		if isCopy(st.OutputVideoCodec) && st.VideoStream != nil && st.VideoStream.BitDepth != nil {
			bd = *st.VideoStream.BitDepth
		}
		return AV1String(outputVideoCodecProfile(st, "av1"), level, false, bd)
	case "vp9":
		v := st.VideoStream
		fr := float32(30)
		if r := v.ReferenceFrameRate(); r != nil {
			fr = *r
		}
		bd := 8
		if v.BitDepth != nil {
			bd = *v.BitDepth
		}
		return VP9String(deref(v.Width), deref(v.Height), v.PixelFormat, fr, bd)
	}
	return ""
}

// H264String is HlsCodecStringHelpers.GetH264String.
func H264String(profile string, level int) string {
	p := ".4240"
	switch strings.ToLower(profile) {
	case "high":
		p = ".6400"
	case "main":
		p = ".4D40"
	case "baseline":
		p = ".42E0"
	}
	return "avc1" + p + fmt.Sprintf("%02X", level)
}

// H265String is HlsCodecStringHelpers.GetH265String.
func H265String(profile string, level int) string {
	p := ".1.4"
	if strings.EqualFold(profile, "main10") || strings.EqualFold(profile, "main 10") {
		p = ".2.4"
	}
	return "hvc1" + p + ".L" + strconv.Itoa(level) + ".B0"
}

// VP9String is HlsCodecStringHelpers.GetVp9String.
func VP9String(width, height int, pixelFormat string, framerate float32, bitDepth int) string {
	profile := "00"
	switch pixelFormat {
	case "yuv422p", "yuv444p":
		profile = "01"
	case "yuv420p10le", "yuv420p12le":
		profile = "02"
	case "yuv422p10le", "yuv422p12le", "yuv444p10le", "yuv444p12le":
		profile = "03"
	}
	luma := width * height
	rate := float64(float32(luma) * framerate)
	level := "00"
	switch {
	case luma <= 0:
		level = "00"
	case luma <= 36864:
		level = "10"
	case luma <= 73728:
		level = "11"
	case luma <= 122880:
		level = "20"
	case luma <= 245760:
		level = "21"
	case luma <= 552960:
		level = "30"
	case luma <= 983040:
		level = "31"
	case luma <= 2228224:
		level = map[bool]string{true: "40", false: "41"}[rate <= 83558400]
	case luma <= 8912896:
		if rate <= 311951360 {
			level = "50"
		} else if rate <= 588251136 {
			level = "51"
		} else {
			level = "52"
		}
	case luma <= 35651584:
		if rate <= 1176502272 {
			level = "60"
		} else if rate <= 4706009088 {
			level = "61"
		} else {
			level = "62"
		}
	}
	if bitDepth != 8 && bitDepth != 10 && bitDepth != 12 {
		bitDepth = 8
	}
	return fmt.Sprintf("vp09.%s.%s.%02d", profile, level, bitDepth)
}

// AV1String is HlsCodecStringHelpers.GetAv1String.
func AV1String(profile string, level int, tier bool, bitDepth int) string {
	p := ".0"
	switch strings.ToLower(profile) {
	case "high":
		p = ".1"
	case "professional":
		p = ".2"
	}
	if level <= 0 || level > 31 {
		level = 19
	}
	if bitDepth != 8 && bitDepth != 10 && bitDepth != 12 {
		bitDepth = 8
	}
	t := "M"
	if tier {
		t = "H"
	}
	return fmt.Sprintf("av01%s.%02d%s.%02d", p, level, t, bitDepth)
}

// addSubtitles is DynamicHlsHelper.AddSubtitles.
func addSubtitles(st *streamState, subs []*model.MediaStream, b *strings.Builder, token string) {
	if st.SubtitleDeliveryMethod == model.SubtitleDrop {
		return
	}
	selected := -1
	if st.SubtitleStream != nil && st.SubtitleDeliveryMethod == model.SubtitleHls {
		selected = st.SubtitleStream.Index
	}
	yn := func(v bool) string {
		if v {
			return "YES"
		}
		return "NO"
	}
	for _, s := range subs {
		u := fmt.Sprintf("%s/Subtitles/%d/subtitles.m3u8?SegmentLength=%d&ApiKey=%s", st.Req.MediaSourceID, s.Index, 30, token)
		if strings.EqualFold(st.Req.SegmentContainer, "mp4") {
			// The cue time map depends on the segment format (vttTimestampMap).
			u += "&SegmentContainer=mp4"
		}
		fmt.Fprintf(b, "#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"subs\",NAME=\"%s\",DEFAULT=%s,FORCED=%s,AUTOSELECT=YES,URI=\"%s\",LANGUAGE=\"%s\"\n",
			s.DisplayTitle(), yn(selected == s.Index), yn(s.IsForced), u, orStr(s.Language, "Unknown"))
	}
}

// hlsSegmentLengthMs is the variant playlist's segment length: segment
// length in ms, stretched for fractional frame rates when transcoding.
func hlsSegmentLengthMs(st *streamState) int {
	fps := 0.0
	if t := st.TargetFramerate(); t != nil {
		fps = float64(*t)
	}
	ms := st.segmentLength() * 1000
	if !isCopy(st.OutputVideoCodec) && math.Abs(fps-math.Floor(fps+0.001)) > 0.001 {
		ms = int(math.Ceil(float64(ms) * (math.Ceil(fps) / fps)))
	}
	return ms
}

// Older agents and unsupported tracks use the fixed-boundary encoder.
func (st *streamState) indexedHLSPlan() []float64 {
	st.indexReason = "incompatible container, tracks or copy settings"
	r := st.Req
	if st.InputProtocol != model.ProtocolFile || !strings.EqualFold(r.SegmentContainer, "mp4") ||
		!r.EnableAutoStreamCopy || !r.AllowVideoStreamCopy || st.AudioStream == nil || st.AudioStream.IsExternal ||
		st.VideoStream.Index < 0 || st.AudioStream.Index < 0 || st.VideoStream.Index == st.AudioStream.Index ||
		(r.VideoStreamIndex != nil && *r.VideoStreamIndex != st.VideoStream.Index) ||
		(r.AudioStreamIndex != nil && *r.AudioStreamIndex != st.AudioStream.Index) ||
		!containsFold([]string{"h264", "hevc", "h265"}, st.VideoStream.Codec) || !st.canStreamCopyVideo(st.VideoStream) ||
		(st.SubtitleStream != nil && st.SubtitleDeliveryMethod == model.SubtitleEncode) {
		return nil
	}
	spec := wasmserver.TranscodeBody{Path: st.MediaPath, JobID: "plan", Container: "mp4", SegmentFormat: "mp4", SegmentSeconds: float64(st.segmentLength()),
		VideoStream: &st.VideoStream.Index, AudioStream: &st.AudioStream.Index, VideoCodec: "copy"}
	switch {
	case isCopy(st.OutputAudioCodec) && strings.EqualFold(st.AudioStream.Codec, "aac") &&
		st.canStreamCopyAudio(st.AudioStream, st.SupportedAudioCodecs):
		if st.User != nil && !st.User.HasPermission(jf.PermEnablePlaybackRemuxing) {
			st.indexReason = "remux permission denied"
			return nil
		}
		spec.Output, spec.AudioCodec = "hls-remux", "copy"
	case strings.EqualFold(st.OutputAudioCodec, "aac"):
		if st.User != nil && !st.User.HasPermission(jf.PermEnableAudioPlaybackTranscoding) {
			st.indexReason = "audio conversion permission denied"
			return nil
		}
		spec.Output, spec.AudioCodec = "hls-audio", "aac"
	default:
		return nil
	}
	var durations []float64
	st.indexReason = spec.Output + " index unavailable (see agent HLS index log)"
	if err := wasmserver.Call("media.remuxPlan", spec, &durations); err != nil {
		return nil
	}
	if len(durations) > 0 {
		st.indexReason = ""
	}
	return durations
}

func (st *streamState) playlistID() string {
	if len(st.remuxDurations) == 0 {
		return "main"
	}
	if isCopy(st.OutputAudioCodec) {
		return "native"
	}
	return "audio"
}

// Log once per playlist, never per segment. Keep paths, tokens and request
// parameters out of the log.
func (st *streamState) logHLSPlan() {
	if st.VideoStream == nil {
		return
	}
	v, a := st.VideoStream, st.AudioStream
	videoReason := st.videoCopyReason(v)
	audioReason := "no audio"
	ai, ch, limit := -1, 0, 0
	if a != nil {
		ai, ch, limit = a.Index, deref(a.Channels), deref(st.requestedAudioChannels(a.Codec))
		audioReason = st.audioCopyReason(a, st.SupportedAudioCodecs)
	}
	wasmserver.Log("info", fmt.Sprintf("HLS route=%s video=%d audio=%d sourceChannels=%d maxChannels=%d videoCopyBlock=%q audioCopyBlock=%q indexBlock=%q", st.playlistID(), v.Index, ai, ch, limit, videoReason, audioReason, st.indexReason))
}

// variantPlaylist is DynamicHlsController.GetVariantPlaylistInternal.
func variantPlaylist(c *jf.Ctx, isVideo bool) (*wasmserver.Response, error) {
	r, err := parseStreamRequest(c, isVideo, "")
	if err != nil {
		return nil, err
	}
	st, err := buildStreamState(c, r, true)
	if err != nil {
		return nil, err
	}
	st.logHLSPlan()
	if len(st.remuxDurations) > 0 {
		return m3u8Response(segmentPlaylist(st.remuxDurations, "mp4", "hls1/"+st.playlistID()+"/", queryOf(c).String())), nil
	}
	pl, err := CreateMainPlaylist(hlsSegmentLengthMs(st), deref64(st.RunTimeTicks), st.Req.SegmentContainer, "hls1/main/", queryOf(c).String())
	if err != nil {
		return nil, jf.BadRequest(err.Error())
	}
	return m3u8Response(pl), nil
}

func deref64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// ComputeEqualLengthSegments is DynamicHlsPlaylistGenerator.ComputeEqualLengthSegments.
func ComputeEqualLengthSegments(segmentLengthMs int, runtimeTicks int64) ([]float64, error) {
	if segmentLengthMs == 0 || runtimeTicks == 0 {
		return nil, fmt.Errorf("Invalid segment length (%d) or runtime ticks (%d)", segmentLengthMs, runtimeTicks)
	}
	segTicks := int64(segmentLengthMs) * 10000
	whole := runtimeTicks / segTicks
	rem := runtimeTicks % segTicks
	n := whole
	if rem != 0 {
		n++
	}
	out := make([]float64, n)
	for i := int64(0); i < whole; i++ {
		out[i] = float64(segTicks) / 1e7
	}
	if rem != 0 {
		out[n-1] = float64(rem) / 1e7
	}
	return out, nil
}

// shortTailSeconds: a last segment shorter than this is folded into the
// one before it.
const shortTailSeconds = 0.5

// mergeShortTail folds a very short final segment into the previous one.
// The runtime usually comes from the container, whose audio often runs a
// few milliseconds past the last video frame; ffmpeg's HLS muxer cuts
// segments only on (forced) video key frames, so it never writes a segment
// for that tail and the encoder ends without it. Upstream lists it anyway
// (10 x 3 s + 0.023 s for a 30.023 s file) and the request for it then
// fails, which jellyfin-web treats as a fatal playback error at the very
// end of the item. Not in upstream.
func mergeShortTail(segs []float64) []float64 {
	if n := len(segs); n >= 2 && segs[n-1] < shortTailSeconds {
		segs[n-2] += segs[n-1]
		segs = segs[:n-1]
	}
	return segs
}

// segmentExtension is EncodingHelper.GetSegmentFileExtension.
func segmentExtension(container string) string {
	if strings.TrimSpace(container) != "" {
		return "." + container
	}
	return ".ts"
}

// CreateMainPlaylist is the fixed-duration path for encoded HLS.
func CreateMainPlaylist(segmentLengthMs int, runtimeTicks int64, segmentContainer, prefix, query string) (string, error) {
	segs, err := ComputeEqualLengthSegments(segmentLengthMs, runtimeTicks)
	if err != nil {
		return "", err
	}
	return segmentPlaylist(mergeShortTail(segs), segmentContainer, prefix, query), nil
}

func segmentPlaylist(segs []float64, segmentContainer, prefix, query string) string {
	ext := segmentExtension(segmentContainer)
	fmp4 := strings.EqualFold(ext, ".mp4")
	// The segment parameters follow the request's query, or start one.
	if query == "" {
		query = "?"
	} else {
		query += "&"
	}
	version := "3"
	if fmp4 {
		version = "7"
	}
	maxLen := 0.0
	for _, duration := range segs {
		maxLen = math.Max(maxLen, duration)
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-VERSION:" + version + "\n")
	b.WriteString("#EXT-X-TARGETDURATION:" + strconv.FormatFloat(math.Ceil(maxLen), 'f', -1, 64) + "\n")
	b.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n")
	if fmp4 {
		b.WriteString(`#EXT-X-MAP:URI="` + prefix + "-1" + ext + query + "runtimeTicks=0&actualSegmentLengthTicks=0\"\n")
	}
	var current int64
	for i, l := range segs {
		ticks := int64(math.RoundToEven(l * 1e7))
		b.WriteString("#EXTINF:" + strconv.FormatFloat(l, 'f', 6, 64) + ", nodesc\n")
		b.WriteString(prefix + strconv.Itoa(i) + ext + query + "runtimeTicks=" + strconv.FormatInt(current, 10) + "&actualSegmentLengthTicks=" + strconv.FormatInt(ticks, 10) + "\n")
		current += ticks
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String()
}

// hlsSegment is DynamicHlsController.GetHlsVideoSegment / GetHlsAudioSegment.
func hlsSegment(c *jf.Ctx, isVideo bool) (*wasmserver.Response, error) {
	seg := c.Param("segment")
	dot := strings.LastIndex(seg, ".")
	if dot <= 0 {
		return nil, jf.NotFound("Segment not found")
	}
	segmentID, err := strconv.Atoi(seg[:dot])
	if err != nil {
		return nil, jf.NotFound("Segment not found")
	}
	container := seg[dot+1:]
	r, err := parseStreamRequest(c, isVideo, container)
	if err != nil {
		return nil, err
	}
	if r.StartTimeTicks != nil && *r.StartTimeTicks > 0 {
		return nil, jf.BadRequest("StartTimeTicks is not allowed.")
	}
	st, err := buildStreamState(c, r, true)
	if err != nil {
		return nil, err
	}
	if st.InputProtocol != model.ProtocolFile {
		return nil, jf.BadRequest("Only local files can be transcoded")
	}
	// Never serve an encoded segment against a native playlist or vice versa.
	if id := c.Param("playlistId"); (id == "native" || id == "audio" || len(st.remuxDurations) > 0) && id != st.playlistID() {
		return nil, jf.NotFound("Playback plan changed")
	}
	if len(st.remuxDurations) > 0 && (segmentID < -1 || segmentID >= len(st.remuxDurations) || !strings.EqualFold(container, "mp4")) {
		return nil, jf.NotFound("Segment not found")
	}
	body := st.transcodeBody("", "hls")
	body.SegmentSeconds = float64(hlsSegmentLengthMs(st)) / 1000
	body.SegmentIndex = segmentID
	body.SegmentFormat = "ts"
	if strings.EqualFold(segmentExtension(r.SegmentContainer), ".mp4") {
		body.SegmentFormat = "mp4"
		body.Container = "mp4"
	}
	if recentlyStopped(r.PlaySessionID) {
		return nil, jf.NotFound("Playback stopped")
	}
	if body.Output == "hls-remux" {
		// The host streams the requested fragment directly. There is no encoder
		// job to register or stop when the client disconnects.
		body.JobID = "remux"
		return &wasmserver.Response{Status: http.StatusOK, Transcode: body, Headers: map[string]string{"Content-Type": "video/mp4"}}, nil
	}
	session := r.PlaySessionID
	if session == "" {
		session = jf.MD5ID(st.MediaPath + "-" + st.UserAgent + "-" + r.DeviceID)
	}
	body.JobID = session + "_" + paramsHash(body)
	deviceID := r.DeviceID
	if deviceID == "" {
		deviceID = deviceIDOf(c)
	}
	if jobs[body.JobID] == nil {
		// The retry uses a different job key. Release only the superseded
		// downmix for this device and play session before starting H.264.
		if body.Output == "hls" && body.VideoCodec == "h264" && r.PlaySessionID != "" && deviceID != "" && qbool(c, "FirefoxSeekRetry", false) {
			killJobs(func(j *transcodeJob) bool {
				return j.audioOnly && j.playSessionID == r.PlaySessionID && j.deviceID == deviceID && j.itemID == jf.FormatID(r.ItemID)
			})
		}
		reportTranscoding(deviceID, st, body)
	}
	registerJob(&transcodeJob{id: body.JobID, playSessionID: r.PlaySessionID, deviceID: deviceID, itemID: jf.FormatID(r.ItemID), kind: "Hls", audioOnly: body.Output == "hls-audio", source: st.MediaSource})
	ct := MimeType(segmentExtension(r.SegmentContainer))
	if !isVideo && body.SegmentFormat == "ts" {
		ct = "video/mp2t"
	}
	return &wasmserver.Response{Status: http.StatusOK, Transcode: body, Headers: map[string]string{"Content-Type": ct}}, nil
}
