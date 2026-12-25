// Port of Jellyfin.Api/Controllers/SubtitleController.cs,
// MediaBrowser.MediaEncoding/Subtitles/SubtitleEncoder.cs (GetSubtitles,
// FilterEvents, GetReadableFile) and the writers (VttWriter, SrtWriter,
// AssWriter, SsaWriter, JsonWriter, TtmlWriter). Parsing of srt, vtt and
// ass/ssa is done in Go; embedded streams and other text formats are
// converted to srt by the host (media.extractSubtitle).
package media

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"golang.org/x/text/encoding/charmap"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	jf.Route("GET", "/Videos/{itemId}/{mediaSourceId}/Subtitles/{index}/{file}", jf.Anonymous, getSubtitleRoute)
	jf.Route("GET", "/Videos/{itemId}/{mediaSourceId}/Subtitles/{index}/{startPositionTicks}/{file}", jf.Anonymous, getSubtitleWithTicks)
	jf.Route("DELETE", "/Videos/{itemId}/Subtitles/{index}", jf.Elevated, deleteSubtitle)
	jf.Route("POST", "/Videos/{itemId}/Subtitles", jf.SubtitleManagement, uploadSubtitle)
	jf.Route("GET", "/Items/{itemId}/RemoteSearch/Subtitles/{language}", jf.SubtitleManagement, searchRemoteSubtitles)
	jf.Route("POST", "/Items/{itemId}/RemoteSearch/Subtitles/{subtitleId}", jf.SubtitleManagement, downloadRemoteSubtitle)
	jf.Route("GET", "/Providers/Subtitles/Subtitles/{subtitleId}", jf.SubtitleManagement, getRemoteSubtitle)
	jf.Route("GET", "/FallbackFont/Fonts", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return jf.JSON([]any{}) })
	jf.Route("GET", "/FallbackFont/Fonts/{name}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return nil, jf.NotFound("Font not found") })
}

// blobPathPrefix marks subtitle streams stored in server blobs (uploads).
const blobPathPrefix = "blob:"

// ---- host / file access (replaceable in tests) ----

var (
	extractSubtitle = func(p string, stream int, format string) ([]byte, error) {
		return wasmserver.Media.ExtractSubtitle(p, stream, format)
	}
	readFile = func(p string) ([]byte, error) {
		if strings.HasPrefix(p, blobPathPrefix) {
			b, err := wasmserver.Blobs.Get(strings.TrimPrefix(p, blobPathPrefix))
			if err != nil || b == nil {
				return nil, jf.NotFound("File not found")
			}
			return b.Data, nil
		}
		return readWholeFile(p, 16<<20)
	}
)

// readWholeFile reads a file under a media root in 1 MiB host reads.
func readWholeFile(p string, max int64) ([]byte, error) {
	var out []byte
	var off int64
	for {
		chunk, size, err := wasmserver.FS.Read(p, off, 1<<20)
		if err != nil {
			return nil, err
		}
		if size > max {
			return nil, jf.BadRequest("file too large")
		}
		out = append(out, chunk...)
		off += int64(len(chunk))
		if len(chunk) == 0 || off >= size {
			return out, nil
		}
	}
}

// ---- track model ----

// TrackEvent is MediaBrowser.Model/MediaInfo/SubtitleTrackEvent.cs.
type TrackEvent struct {
	ID                 string
	Text               string
	StartPositionTicks int64
	EndPositionTicks   int64
}

var tsRe = regexp.MustCompile(`(?:(\d+):)?(\d{1,2}):(\d{1,2})[,.:](\d{1,3})`)

func parseTimestamp(s string) (int64, bool) {
	m := tsRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	sec, _ := strconv.Atoi(m[3])
	frac := m[4]
	ms, _ := strconv.Atoi(frac)
	switch len(frac) {
	case 1:
		ms *= 100
	case 2:
		ms *= 10
	}
	return (int64(h)*3600000 + int64(mi)*60000 + int64(sec)*1000 + int64(ms)) * 10000, true
}

func normalizeNewlines(s string) string {
	s = strings.TrimPrefix(s, "\ufeff")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// ParseSrt parses SubRip (also used for WebVTT cue blocks).
func ParseSrt(text string) []TrackEvent {
	var out []TrackEvent
	blocks := strings.Split(normalizeNewlines(text), "\n\n")
	n := 0
	for _, blk := range blocks {
		lines := strings.Split(strings.Trim(blk, "\n"), "\n")
		for i, l := range lines {
			if !strings.Contains(l, "-->") {
				continue
			}
			parts := strings.SplitN(l, "-->", 2)
			st, ok1 := parseTimestamp(parts[0])
			endField := strings.Fields(strings.TrimSpace(parts[1]))
			if len(endField) == 0 {
				break
			}
			en, ok2 := parseTimestamp(endField[0])
			if !ok1 || !ok2 {
				break
			}
			n++
			out = append(out, TrackEvent{ID: strconv.Itoa(n), Text: strings.Join(lines[i+1:], "\n"), StartPositionTicks: st, EndPositionTicks: en})
			break
		}
	}
	return out
}

// ParseVtt parses WebVTT.
func ParseVtt(text string) []TrackEvent {
	text = normalizeNewlines(text)
	var cues []string
	for _, blk := range strings.Split(text, "\n\n") {
		t := strings.TrimSpace(blk)
		if strings.HasPrefix(t, "WEBVTT") || strings.HasPrefix(t, "NOTE") || strings.HasPrefix(t, "STYLE") || strings.HasPrefix(t, "REGION") || strings.HasPrefix(t, "Region:") {
			if !strings.Contains(t, "-->") {
				continue
			}
		}
		cues = append(cues, blk)
	}
	return ParseSrt(strings.Join(cues, "\n\n"))
}

var assOverride = regexp.MustCompile(`\{[^}]*\}`)

// assText converts ASS dialogue text the way libse does for the common
// tags: \N and \n become new lines, {\i1}/{\b1}/{\u1} become HTML tags and
// other override blocks are dropped.
func assText(t string) string {
	t = strings.ReplaceAll(t, `\N`, "\n")
	t = strings.ReplaceAll(t, `\n`, "\n")
	t = strings.ReplaceAll(t, `\h`, " ")
	t = assOverride.ReplaceAllStringFunc(t, func(tag string) string {
		var out strings.Builder
		for _, part := range strings.Split(strings.Trim(tag, "{}"), `\`) {
			switch part {
			case "i1":
				out.WriteString("<i>")
			case "i0":
				out.WriteString("</i>")
			case "b1":
				out.WriteString("<b>")
			case "b0":
				out.WriteString("</b>")
			case "u1":
				out.WriteString("<u>")
			case "u0":
				out.WriteString("</u>")
			}
		}
		return out.String()
	})
	return t
}

// ParseAss parses ASS/SSA [Events] Dialogue lines.
func ParseAss(text string) []TrackEvent {
	var out []TrackEvent
	format := []string{"layer", "start", "end", "style", "name", "marginl", "marginr", "marginv", "effect", "text"}
	inEvents := false
	n := 0
	for _, l := range strings.Split(normalizeNewlines(text), "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			inEvents = strings.EqualFold(t, "[Events]")
			continue
		}
		if !inEvents {
			continue
		}
		if strings.HasPrefix(strings.ToLower(t), "format:") {
			format = nil
			for _, f := range strings.Split(t[len("format:"):], ",") {
				format = append(format, strings.ToLower(strings.TrimSpace(f)))
			}
			continue
		}
		if !strings.HasPrefix(strings.ToLower(t), "dialogue:") {
			continue
		}
		fields := strings.SplitN(strings.TrimSpace(t[len("dialogue:"):]), ",", len(format))
		var start, end int64
		var body string
		ok := true
		for i, f := range format {
			if i >= len(fields) {
				break
			}
			switch f {
			case "start":
				start, ok = parseTimestamp(fields[i])
			case "end":
				var ok2 bool
				end, ok2 = parseTimestamp(fields[i])
				ok = ok && ok2
			case "text":
				body = fields[i]
			}
		}
		if !ok {
			continue
		}
		n++
		out = append(out, TrackEvent{ID: strconv.Itoa(n), Text: assText(body), StartPositionTicks: start, EndPositionTicks: end})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartPositionTicks < out[j].StartPositionTicks })
	return out
}

// parseSubtitle dispatches on the input format; ok=false means the format
// needs the host to convert it.
func parseSubtitle(data []byte, format string) ([]TrackEvent, bool) {
	text := decodeText(data, "")
	switch strings.ToLower(format) {
	case "srt", "subrip":
		return ParseSrt(text), true
	case "vtt", "webvtt":
		return ParseVtt(text), true
	case "ass", "ssa":
		return ParseAss(text), true
	}
	return nil, false
}

// Prefer Unicode. Only use the track language to choose a legacy code page.
func decodeText(b []byte, language string) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		return string(b[3:])
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}), bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		le := b[0] == 0xFF
		var rs []rune
		for i := 2; i+1 < len(b); i += 2 {
			v := uint16(b[i])<<8 | uint16(b[i+1])
			if le {
				v = uint16(b[i+1])<<8 | uint16(b[i])
			}
			rs = append(rs, rune(v))
		}
		return string(rs)
	}
	if utf8.Valid(b) {
		return string(b)
	}
	fallback := charmap.Windows1252
	base, _, _ := strings.Cut(strings.ReplaceAll(strings.TrimSpace(language), "_", "-"), "-")
	switch strings.ToLower(base) {
	case "he", "heb", "iw", "hebrew":
		fallback = charmap.Windows1255
	}
	if s, err := fallback.NewDecoder().Bytes(b); err == nil {
		return string(s)
	}
	return string(b)
}

// FilterEvents is SubtitleEncoder.FilterEvents.
func FilterEvents(events []TrackEvent, start, end int64, preserve bool) []TrackEvent {
	i := 0
	for i < len(events) && (events[i].StartPositionTicks-start < 0 || events[i].EndPositionTicks-start < 0) {
		i++
	}
	events = append([]TrackEvent{}, events[i:]...)
	if end > 0 {
		j := 0
		for j < len(events) && events[j].StartPositionTicks <= end {
			j++
		}
		events = events[:j]
	}
	if !preserve {
		for k := range events {
			events[k].StartPositionTicks -= start
			events[k].EndPositionTicks -= start
		}
	}
	return events
}

// fmtTime formats ticks as hh:mm:ss<sep>fff (TimeSpan "hh\:mm\:ss\.fff":
// the hours field wraps at 24, like TimeSpan.Hours).
func fmtTime(ticks int64, sep string, fracDigits int) string {
	if ticks < 0 {
		ticks = -ticks
	}
	ms := ticks / 10000
	h := (ms / 3600000) % 24
	m := (ms / 60000) % 60
	s := (ms / 1000) % 60
	f := ms % 1000
	if fracDigits == 2 {
		return fmt.Sprintf("%02d:%02d:%02d%s%02d", h, m, s, sep, (ticks/100000)%100)
	}
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", h, m, s, sep, f)
}

var escapedNewline = regexp.MustCompile(`(?i)\\n`)

// WriteSubtitle is SubtitleEncoder.GetWriter(format).Write; ok=false for an
// unsupported format.
func WriteSubtitle(events []TrackEvent, format string) ([]byte, bool) {
	var b strings.Builder
	switch strings.ToLower(format) {
	case "vtt", "webvtt":
		b.WriteString("WEBVTT\n\nRegion: id:subtitle width:80% lines:3 regionanchor:50%,100% viewportanchor:50%,90%\n\n")
		for _, e := range events {
			st, en := e.StartPositionTicks, e.EndPositionTicks
			if en <= st {
				en = st + 10000
			}
			b.WriteString(fmtTime(st, ".", 3) + " --> " + fmtTime(en, ".", 3) + " region:subtitle line:90%\n")
			b.WriteString(escapedNewline.ReplaceAllString(e.Text, " ") + "\n\n")
		}
	case "srt", "subrip":
		for i, e := range events {
			b.WriteString(strconv.Itoa(i+1) + "\n")
			b.WriteString(fmtTime(e.StartPositionTicks, ",", 3) + " --> " + fmtTime(e.EndPositionTicks, ",", 3) + "\n")
			b.WriteString(escapedNewline.ReplaceAllString(e.Text, " ") + "\n\n")
		}
	case "ass", "ssa":
		if strings.EqualFold(format, "ssa") {
			b.WriteString("[Script Info]\nTitle: Jellyfin transcoded SSA subtitle\nScriptType: v4.00\n\n[V4 Styles]\n")
			b.WriteString("Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, TertiaryColour, BackColour, Bold, Italic, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, AlphaLevel, Encoding\n")
			b.WriteString("Style: Default,Arial,20,16777215,16777215,16777215,0,0,0,1,1,0,2,10,10,10,0,1\n\n")
		} else {
			b.WriteString("[Script Info]\nTitle: Jellyfin transcoded ASS subtitle\nScriptType: v4.00+\n\n[V4+ Styles]\n")
			b.WriteString("Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
			b.WriteString("Style: Default,Arial,20,&H00FFFFFF,&H00FFFFFF,&H19333333,&H910E0807,0,0,0,0,100,100,0,0,0,1,0,2,10,10,10,1\n\n")
		}
		b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Text\n")
		for _, e := range events {
			b.WriteString("Dialogue: 0," + fmtTime(e.StartPositionTicks, ".", 2) + "," + fmtTime(e.EndPositionTicks, ".", 2) + ",Default," + strings.ReplaceAll(e.Text, "\n", `\n`) + "\n")
		}
	case "json":
		type ev struct {
			Id                 string `json:"Id"`
			Text               string `json:"Text"`
			StartPositionTicks int64  `json:"StartPositionTicks"`
			EndPositionTicks   int64  `json:"EndPositionTicks"`
		}
		list := make([]ev, len(events))
		for i, e := range events {
			list[i] = ev{e.ID, e.Text, e.StartPositionTicks, e.EndPositionTicks}
		}
		data, _ := json.Marshal(map[string]any{"TrackEvents": list})
		return data, true
	case "ttml":
		b.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<tt xmlns=\"http://www.w3.org/ns/ttml\" xmlns:tts=\"http://www.w3.org/2006/04/ttaf1#styling\" lang=\"no\">\n<head>\n<styling>\n")
		b.WriteString("<style id=\"italic\" tts:fontStyle=\"italic\" />\n<style id=\"left\" tts:textAlign=\"left\" />\n<style id=\"center\" tts:textAlign=\"center\" />\n<style id=\"right\" tts:textAlign=\"right\" />\n")
		b.WriteString("</styling>\n</head>\n<body>\n<div>\n")
		for _, e := range events {
			fmt.Fprintf(&b, "<p begin=\"%d\" dur=\"%d\">%s</p>\n", e.StartPositionTicks, e.EndPositionTicks-e.StartPositionTicks, escapedNewline.ReplaceAllString(e.Text, "<br/>"))
		}
		b.WriteString("</div>\n</body>\n</tt>\n")
	default:
		return nil, false
	}
	return []byte(b.String()), true
}

// ---- reading a subtitle stream ----

// subtitleSource is SubtitleEncoder.GetReadableFile + GetSubtitleStream:
// the stream's bytes and their format.
func subtitleSource(ms *model.MediaSourceInfo, s *model.MediaStream) ([]byte, string, error) {
	if !s.IsExternal || strings.HasSuffix(strings.ToLower(s.Path), ".mks") {
		p := ms.Path
		idx := s.Index
		if s.IsExternal {
			p, idx = s.Path, 0
		}
		format := "srt"
		if strings.EqualFold(s.Codec, "ass") || strings.EqualFold(s.Codec, "ssa") {
			format = "ass"
		}
		if model.IsPgsFormat(s.Codec) || !s.IsTextSubtitleStream() {
			return nil, "", jf.BadRequest("Graphical subtitles cannot be extracted as text")
		}
		data, err := cachedExtract(p, idx, format)
		return data, format, err
	}
	format := strings.TrimPrefix(strings.ToLower(path.Ext(s.Path)), ".")
	if format == "" {
		format = strings.ToLower(s.Codec)
	}
	if model.IsPgsFormat(format) {
		data, err := readFile(s.Path)
		return data, "pgssub", err
	}
	switch format {
	case "srt", "vtt", "ass", "ssa":
		data, err := readFile(s.Path)
		if err != nil {
			return nil, "", err
		}
		return []byte(decodeText(data, s.Language)), format, nil
	}
	if strings.HasPrefix(s.Path, blobPathPrefix) {
		return nil, "", jf.BadRequest("Unsupported subtitle format: " + format)
	}
	data, err := cachedExtract(s.Path, -1, "srt")
	return data, "srt", err
}

// cachedExtract keeps host-extracted subtitles in blobs (Jellyfin's
// subtitle cache) keyed by path, stream and file mtime.
func cachedExtract(p string, stream int, format string) ([]byte, error) {
	var mtime int64
	if fi, err := wasmserver.FS.Stat(p); err == nil && fi != nil {
		mtime = fi.MtimeMs
	}
	key := blobKey("media/subtitles/" + jf.MD5ID(p+"|"+strconv.Itoa(stream)+"|"+format+"|"+strconv.FormatInt(mtime, 10)) + "." + format)
	if b, err := wasmserver.Blobs.Get(key); err == nil && b != nil {
		return b.Data, nil
	}
	data, err := extractSubtitle(p, stream, format)
	if err != nil {
		return nil, err
	}
	_, _ = wasmserver.Blobs.Put(key, data, MimeType("."+format))
	return data, nil
}

// getSubtitles is ISubtitleEncoder.GetSubtitles.
func getSubtitles(it *library.Item, mediaSourceID string, index int, format string, start, end int64, preserve bool) ([]byte, error) {
	if strings.TrimSpace(mediaSourceID) == "" {
		return nil, jf.BadRequest("mediaSourceId is required")
	}
	var ms *model.MediaSourceInfo
	for _, s := range playbackSources(it, nil) {
		if strings.EqualFold(s.Id, mediaSourceID) {
			ms = s
		}
	}
	if ms == nil {
		return nil, jf.NotFound("Media source not found")
	}
	st := ms.GetMediaStream(model.StreamSubtitle, index)
	if st == nil {
		return nil, jf.NotFound("Subtitle stream not found")
	}
	data, inFormat, err := subtitleSource(ms, st)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(inFormat, format) {
		return data, nil
	}
	events, ok := parseSubtitle(data, inFormat)
	if !ok {
		return nil, jf.BadRequest("Unsupported format: " + inFormat)
	}
	out, ok := WriteSubtitle(FilterEvents(events, start, end, preserve), format)
	if !ok {
		return nil, jf.BadRequest("Unsupported format: " + format)
	}
	return out, nil
}

func getSubtitleRoute(c *jf.Ctx) (*wasmserver.Response, error) {
	f := c.Param("file")
	if strings.EqualFold(f, "subtitles.m3u8") {
		return subtitlePlaylist(c)
	}
	format, ok := subtitleFileFormat(f)
	if !ok {
		return nil, jf.NotFound("Not found")
	}
	start := int64(0)
	if v := queryInt64Ptr(c, "startPositionTicks"); v != nil {
		start = *v
	}
	return getSubtitle(c, format, start)
}

func getSubtitleWithTicks(c *jf.Ctx) (*wasmserver.Response, error) {
	format, ok := subtitleFileFormat(c.Param("file"))
	if !ok {
		return nil, jf.NotFound("Not found")
	}
	start, err := strconv.ParseInt(c.Param("startPositionTicks"), 10, 64)
	if err != nil {
		return nil, jf.BadRequest("invalid startPositionTicks")
	}
	if v := queryInt64Ptr(c, "startPositionTicks"); v != nil {
		start = *v
	}
	return getSubtitle(c, format, start)
}

// subtitleFileFormat accepts "Stream.{format}".
func subtitleFileFormat(f string) (string, bool) {
	if strings.HasPrefix(strings.ToLower(f), "stream.") {
		return f[len("stream."):], true
	}
	return "", false
}

// getSubtitle is SubtitleController.GetSubtitle.
func getSubtitle(c *jf.Ctx, format string, start int64) (*wasmserver.Response, error) {
	itemID := orStr(c.Query("itemId"), c.Param("itemId"))
	mediaSourceID := orStr(c.Query("mediaSourceId"), c.Param("mediaSourceId"))
	index, err := strconv.Atoi(orStr(c.Query("index"), c.Param("index")))
	if err != nil {
		return nil, jf.BadRequest("invalid index")
	}
	format = orStr(c.Query("format"), format)
	if strings.EqualFold(format, "js") {
		format = "json"
	}
	it, err := getItem(jf.FormatID(itemID))
	if err != nil {
		return nil, err
	}
	if it == nil {
		return nil, jf.NotFound("Item not found")
	}
	// Anonymous like upstream, but a request with a user token only gets
	// subtitles of items that user can see.
	if c.Auth != nil && !c.Auth.IsAPIKey {
		u, err := jf.CurrentUser(c)
		if err != nil {
			return nil, err
		}
		if !isVisibleStandalone(it, u) {
			return nil, jf.NotFound("Item not found")
		}
	}
	if format == "" {
		for _, s := range staticSources(it, nil) {
			if s.Id == orStr(mediaSourceID, it.ID) {
				if st := s.GetMediaStream(model.StreamSubtitle, index); st != nil {
					return fileOrBlob(st.Path, MimeType(st.Path)), nil
				}
			}
		}
		return nil, jf.NotFound("Subtitle not found")
	}
	var end int64
	if v := queryInt64Ptr(c, "endPositionTicks"); v != nil {
		end = *v
	}
	data, err := getSubtitles(it, mediaSourceID, index, format, start, end, qbool(c, "copyTimestamps", false))
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(format, "vtt") && qbool(c, "addVttTimeMap", false) {
		data = []byte(strings.Replace(string(data), "WEBVTT", "WEBVTT\nX-TIMESTAMP-MAP=MPEGTS:"+strconv.Itoa(vttTimestampMap(c.Query("segmentContainer")))+",LOCAL:00:00:00.000", -1))
	}
	ct := MimeType("file." + format)
	if strings.EqualFold(format, "json") {
		ct = "application/json"
	}
	return wasmserver.Binary(http.StatusOK, data, ct), nil
}

func fileOrBlob(p, ct string) *wasmserver.Response {
	if strings.HasPrefix(p, blobPathPrefix) {
		return &wasmserver.Response{Status: http.StatusOK, Blob: &wasmserver.BlobBody{Key: strings.TrimPrefix(p, blobPathPrefix), ContentType: ct}}
	}
	return &wasmserver.Response{Status: http.StatusOK, File: &wasmserver.FileBody{Path: p, ContentType: ct}}
}

// subtitlePlaylist is SubtitleController.GetSubtitlePlaylist.
func subtitlePlaylist(c *jf.Ctx) (*wasmserver.Response, error) {
	if c.Auth == nil {
		return nil, jf.Unauthorized("Unauthorized")
	}
	u, _ := jf.CurrentUser(c)
	it, err := loadItemFor(c.Param("itemId"), u)
	if err != nil {
		return nil, err
	}
	segLen, err := strconv.Atoi(c.Query("segmentLength"))
	if err != nil {
		return nil, jf.BadRequest("segmentLength is required")
	}
	var ms *model.MediaSourceInfo
	for _, s := range playbackSources(it, nil) {
		if strings.EqualFold(s.Id, c.Param("mediaSourceId")) {
			ms = s
		}
	}
	if ms == nil {
		return nil, jf.NotFound("Media source not found")
	}
	pl, err := SubtitlePlaylist(deref64(ms.RunTimeTicks), segLen, tokenOf(c), c.Query("segmentContainer"))
	if err != nil {
		return nil, jf.BadRequest(err.Error())
	}
	return m3u8Response(pl), nil
}

// vttTimestampMap is the MPEGTS value of X-TIMESTAMP-MAP: the 90 kHz
// timestamp at which media time 0 sits in the host's HLS segments.
// The agent runs ffmpeg with upstream's HLS arguments (-copyts
// -avoid_negative_ts disabled -max_delay 5000000), so MPEG-TS segments
// start at a 10 s offset and upstream's MPEGTS:900000
// (SubtitleController.GetSubtitle) applies. fMP4 segments start at the
// segment's real time (pts 0 = media time 0), so they map to 0; upstream
// writes 900000 for every container, which would shift cues by 10 s with
// fMP4 segments from the agent.
func vttTimestampMap(segmentContainer string) int {
	if strings.EqualFold(segmentContainer, "mp4") {
		return 0
	}
	return 900000
}

// SubtitlePlaylist builds the HLS subtitle playlist; segmentContainer is
// the video's HLS segment container ("ts" or "mp4").
func SubtitlePlaylist(runtime int64, segmentLength int, token string, segmentContainer ...string) (string, error) {
	if runtime <= 0 {
		return "", fmt.Errorf("HLS Subtitles are not supported for this media.")
	}
	segTicks := int64(segmentLength) * 10_000_000
	if segTicks <= 0 {
		return "", fmt.Errorf("segmentLength was not given, or it was given incorrectly. (It should be bigger than 0)")
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-TARGETDURATION:" + strconv.Itoa(segmentLength) + "\n#EXT-X-VERSION:3\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n")
	for pos := int64(0); pos < runtime; pos += segTicks {
		l := runtime - pos
		if l > segTicks {
			l = segTicks
		}
		b.WriteString("#EXTINF:" + strconv.FormatFloat(float64(l)/1e7, 'f', -1, 64) + ",\n")
		end := pos + segTicks
		if end > runtime {
			end = runtime
		}
		extra := ""
		if len(segmentContainer) > 0 && strings.EqualFold(segmentContainer[0], "mp4") {
			extra = "&SegmentContainer=mp4"
		}
		fmt.Fprintf(&b, "stream.vtt?CopyTimestamps=true&AddVttTimeMap=true&StartPositionTicks=%d&EndPositionTicks=%d&ApiKey=%s%s\n", pos, end, token, extra)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String(), nil
}

// ---- upload / delete (uploads live in blobs; media folders are read-only) ----

type uploadSubtitleDto struct {
	Language          string `json:"Language"`
	Format            string `json:"Format"`
	IsForced          bool   `json:"IsForced"`
	IsHearingImpaired bool   `json:"IsHearingImpaired"`
	Data              string `json:"Data"`
}

var saveStreams = library.SaveMediaStreams

func uploadSubtitle(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := jf.RequireUser(c)
	if err != nil {
		return nil, err
	}
	if !u.IsAdmin() && !u.HasPermission(jf.PermEnableSubtitleManagement) {
		return nil, jf.Forbidden("Forbidden")
	}
	it, err := loadItemFor(c.Param("itemId"), u)
	if err != nil {
		return nil, err
	}
	var dto uploadSubtitleDto
	if err := c.Bind(&dto); err != nil {
		return nil, err
	}
	data, err := base64.StdEncoding.DecodeString(dto.Data)
	if err != nil {
		return nil, jf.BadRequest("Data is not base64")
	}
	format := strings.ToLower(strings.TrimSpace(dto.Format))
	// Text subtitle formats only (upstream stores any extension, which
	// would let an upload be served back as e.g. image/svg+xml).
	switch format {
	case "srt", "vtt", "ass", "ssa", "sub":
	default:
		return nil, jf.BadRequest("Unsupported subtitle format")
	}
	streams, err := getStreams(it.ID)
	if err != nil {
		return nil, err
	}
	next := 0
	for _, s := range streams {
		if s.Index >= next {
			next = s.Index + 1
		}
	}
	name := orStr(dto.Language, "und")
	if dto.IsForced {
		name += ".forced"
	}
	if dto.IsHearingImpaired {
		name += ".sdh"
	}
	key := blobKey("media/uploads/subtitles/" + it.ID + "/" + strconv.Itoa(next) + "." + name + "." + format)
	if _, err := wasmserver.Blobs.Put(key, data, MimeType("."+format)); err != nil {
		return nil, err
	}
	streams = append(streams, model.MediaStream{Type: model.StreamSubtitle, Index: next, Codec: format, Language: dto.Language,
		IsForced: dto.IsForced, IsHearingImpaired: dto.IsHearingImpaired, IsExternal: true, Path: blobPathPrefix + key})
	if err := saveStreams(it.ID, streams); err != nil {
		return nil, err
	}
	return jf.NoContent()
}

// deleteSubtitle is SubtitleController.DeleteSubtitle: only uploaded
// (blob) subtitles can be removed; files in media folders are read-only.
func deleteSubtitle(c *jf.Ctx) (*wasmserver.Response, error) {
	it, err := loadItemForCaller(c, c.Param("itemId"))
	if err != nil {
		return nil, err
	}
	index, err := strconv.Atoi(c.Param("index"))
	if err != nil {
		return nil, jf.BadRequest("invalid index")
	}
	streams, err := getStreams(it.ID)
	if err != nil {
		return nil, err
	}
	for i, s := range streams {
		if s.Type == model.StreamSubtitle && s.Index == index {
			if !s.IsExternal {
				return nil, jf.BadRequest("Embedded subtitles cannot be deleted")
			}
			if !strings.HasPrefix(s.Path, blobPathPrefix) {
				return nil, jf.Forbidden("Subtitle files in media folders are read-only")
			}
			_ = wasmserver.Blobs.Delete(strings.TrimPrefix(s.Path, blobPathPrefix))
			streams = append(streams[:i], streams[i+1:]...)
			if err := saveStreams(it.ID, streams); err != nil {
				return nil, err
			}
			return jf.NoContent()
		}
	}
	return nil, jf.NotFound("Subtitle not found")
}

// ---- remote subtitle providers (none installed) ----

func searchRemoteSubtitles(c *jf.Ctx) (*wasmserver.Response, error) {
	if _, err := loadItemForCaller(c, c.Param("itemId")); err != nil {
		return nil, err
	}
	return jf.JSON([]any{})
}

func downloadRemoteSubtitle(c *jf.Ctx) (*wasmserver.Response, error) {
	return nil, jf.NotFound("No subtitle providers are installed")
}

func getRemoteSubtitle(c *jf.Ctx) (*wasmserver.Response, error) {
	return nil, jf.NotFound("No subtitle providers are installed")
}
