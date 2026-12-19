// Port of Jellyfin.Api/Controllers/LyricsController.cs with
// MediaBrowser.Providers/Lyric/LyricManager.cs, LrcLyricParser.cs and
// TxtLyricParser.cs; Jellyfin.Api/Controllers/MediaSegmentsController.cs
// with Jellyfin.Server.Implementations/MediaSegments/MediaSegmentManager.cs;
// Jellyfin.Api/Controllers/TrickplayController.cs and
// VideoAttachmentsController.cs.
package media

import (
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	jf.Route("GET", "/Audio/{itemId}/Lyrics", jf.Authenticated, getLyrics)
	jf.Route("POST", "/Audio/{itemId}/Lyrics", jf.LyricManagement, uploadLyrics)
	jf.Route("DELETE", "/Audio/{itemId}/Lyrics", jf.LyricManagement, deleteLyrics)
	jf.Route("GET", "/Audio/{itemId}/RemoteSearch/Lyrics", jf.LyricManagement, func(c *jf.Ctx) (*wasmserver.Response, error) {
		if err := requireLyricManagement(c); err != nil {
			return nil, err
		}
		return jf.JSON([]any{})
	})
	jf.Route("POST", "/Audio/{itemId}/RemoteSearch/Lyrics/{lyricId}", jf.LyricManagement, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("No lyric providers are installed")
	})
	jf.Route("GET", "/Providers/Lyrics/{lyricId}", jf.LyricManagement, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("No lyric providers are installed")
	})
	jf.Route("GET", "/MediaSegments/{itemId}", jf.Authenticated, getMediaSegments)
	jf.Route("GET", "/Videos/{itemId}/Trickplay/{width}/tiles.m3u8", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("No trickplay data")
	})
	jf.Route("GET", "/Videos/{itemId}/Trickplay/{width}/{index}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.NotFound("No trickplay data")
	})
	jf.Route("GET", "/Videos/{videoId}/{mediaSourceId}/Attachments/{index}", jf.Anonymous, getAttachment)
}

// ---- lyrics ----

var lrcTime = regexp.MustCompile(`\[(\d+):(\d{1,2})(?:[.:](\d{1,3}))?\]`)
var lrcWordTime = regexp.MustCompile(`<(\d+):(\d{1,2})(?:[.:](\d{1,3}))?>`)
var lrcMeta = regexp.MustCompile(`^\[[a-zA-Z#]+:.*\]$`)

func lrcMs(m []string) int64 {
	mi, _ := strconv.ParseInt(m[1], 10, 64)
	s, _ := strconv.ParseInt(m[2], 10, 64)
	f := int64(0)
	if m[3] != "" {
		f, _ = strconv.ParseInt(m[3], 10, 64)
		switch len(m[3]) {
		case 1:
			f *= 100
		case 2:
			f *= 10
		}
	}
	return mi*60000 + s*1000 + f
}

type lrcLine struct {
	start int64
	text  string
	tags  []struct {
		pos int
		ms  int64
	}
	order int
}

// ParseLrc is LrcLyricParser.ParseLyrics (nil when there is no timed line).
func ParseLrc(content string) *model.LyricDto {
	var lines []lrcLine
	n := 0
	for _, raw := range strings.Split(normalizeNewlines(content), "\n") {
		l := strings.TrimSpace(raw)
		if l == "" || (lrcMeta.MatchString(l) && !lrcTime.MatchString(l)) {
			continue
		}
		var starts []int64
		for {
			loc := lrcTime.FindStringSubmatchIndex(l)
			if loc == nil || loc[0] != 0 {
				break
			}
			starts = append(starts, lrcMs([]string{l[loc[0]:loc[1]], l[loc[2]:loc[3]], l[loc[4]:loc[5]], sub(l, loc[6], loc[7])}))
			l = l[loc[1]:]
		}
		if len(starts) == 0 {
			continue
		}
		// Enhanced LRC word tags become cues on the stripped text.
		var text strings.Builder
		var tags []struct {
			pos int
			ms  int64
		}
		rest := l
		for {
			loc := lrcWordTime.FindStringSubmatchIndex(rest)
			if loc == nil {
				text.WriteString(rest)
				break
			}
			text.WriteString(rest[:loc[0]])
			tags = append(tags, struct {
				pos int
				ms  int64
			}{len([]rune(text.String())), lrcMs([]string{"", rest[loc[2]:loc[3]], rest[loc[4]:loc[5]], sub(rest, loc[6], loc[7])})})
			rest = rest[loc[1]:]
		}
		for _, s := range starts {
			lines = append(lines, lrcLine{start: s, text: text.String(), tags: tags, order: n})
			n++
		}
	}
	if len(lines) == 0 {
		return nil
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].start < lines[j].start })
	dto := &model.LyricDto{Lyrics: []model.LyricLine{}}
	for i, l := range lines {
		cues := []model.LyricLineCue{}
		runes := []rune(l.text)
		for k, t := range l.tags {
			endPos := len(runes)
			var end *int64
			if k+1 < len(l.tags) {
				endPos = l.tags[k+1].pos
				e := l.tags[k+1].ms * 10000
				end = &e
			} else if i+1 < len(lines) {
				e := lines[i+1].start * 10000
				end = &e
			}
			if t.pos > endPos || strings.TrimSpace(string(runes[t.pos:endPos])) == "" {
				continue
			}
			cues = append(cues, model.LyricLineCue{Position: t.pos, EndPosition: endPos, Start: t.ms * 10000, End: end})
		}
		start := l.start * 10000
		dto.Lyrics = append(dto.Lyrics, model.LyricLine{Text: l.text, Start: &start, Cues: &cues})
	}
	return dto
}

func sub(s string, a, b int) string {
	if a < 0 {
		return ""
	}
	return s[a:b]
}

// ParseTxtLyrics is TxtLyricParser.ParseLyrics.
func ParseTxtLyrics(content string) *model.LyricDto {
	dto := &model.LyricDto{Lyrics: []model.LyricLine{}}
	for _, l := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n"), "\n") {
		dto.Lyrics = append(dto.Lyrics, model.LyricLine{Text: strings.TrimSpace(l)})
	}
	return dto
}

// parseLyricFile runs the parsers by priority (Lrc, then Txt).
func parseLyricFile(name, content string) *model.LyricDto {
	ext := strings.ToLower(path.Ext(name))
	if ext == ".lrc" || ext == ".elrc" {
		if d := ParseLrc(content); d != nil {
			return d
		}
	}
	if ext == ".lrc" || ext == ".elrc" || ext == ".txt" {
		return ParseTxtLyrics(content)
	}
	return nil
}

// lyricPaths lists the item's lyric streams, falling back to sidecar
// files next to the audio file (what the scanner registers as Lyric streams).
func lyricPaths(it *library.Item) []string {
	var out []string
	if streams, err := getStreams(it.ID); err == nil {
		for _, s := range streams {
			if s.Type == model.StreamLyric && s.Path != "" {
				out = append(out, s.Path)
			}
		}
	}
	if len(out) > 0 || it.Path == "" {
		return out
	}
	base := strings.TrimSuffix(it.Path, path.Ext(it.Path))
	for _, ext := range []string{".lrc", ".elrc", ".txt"} {
		if fi, err := statFile(base + ext); err == nil && fi != nil && !fi.IsDir {
			out = append(out, base+ext)
		}
	}
	return out
}

func getLyrics(c *jf.Ctx) (*wasmserver.Response, error) {
	u, _ := jf.CurrentUser(c)
	it, err := loadItemFor(c.Param("itemId"), u)
	if err != nil {
		return nil, err
	}
	if it.Kind != model.KindAudio {
		return nil, jf.NotFound("Item is not audio")
	}
	for _, p := range lyricPaths(it) {
		data, err := readFile(p)
		if err != nil {
			continue
		}
		name := p
		if strings.HasPrefix(p, blobPathPrefix) {
			name = strings.TrimPrefix(p, blobPathPrefix)
		}
		if d := parseLyricFile(path.Base(name), decodeText(data, "")); d != nil {
			return jf.JSON(d)
		}
	}
	return nil, jf.NotFound("No lyrics found")
}

func requireLyricManagement(c *jf.Ctx) error {
	u, err := jf.RequireUser(c)
	if err != nil {
		return err
	}
	if !u.IsAdmin() && !u.HasPermission(jf.PermEnableLyricManagement) {
		return jf.Forbidden("Forbidden")
	}
	return nil
}

// uploadLyrics is LyricsController.UploadLyrics: saved in a blob
// (media folders are read-only) and registered as a Lyric stream.
func uploadLyrics(c *jf.Ctx) (*wasmserver.Response, error) {
	if err := requireLyricManagement(c); err != nil {
		return nil, err
	}
	it, err := loadItemForCaller(c, c.Param("itemId"))
	if err != nil {
		return nil, err
	}
	if it.Kind != model.KindAudio {
		return nil, jf.BadRequest("Item is not audio")
	}
	fileName := c.Query("fileName")
	if fileName == "" {
		return nil, jf.BadRequest("fileName is required")
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(fileName)), ".")
	if ext == "" {
		return nil, jf.BadRequest("Unable to determine lyric format from file name")
	}
	raw, _ := c.Req.Bytes()
	if len(raw) == 0 {
		return nil, jf.BadRequest("No lyrics uploaded")
	}
	dto := parseLyricFile("lyric."+ext, string(raw))
	if dto == nil {
		return nil, jf.BadRequest("Unable to parse lyrics")
	}
	base := strings.TrimSuffix(path.Base(it.Path), path.Ext(it.Path))
	key := blobKey("media/uploads/lyrics/" + it.ID + "/" + base + "." + ext)
	if err := blobPut(key, raw, "text/plain"); err != nil {
		return nil, err
	}
	streams, err := getStreams(it.ID)
	if err != nil {
		return nil, err
	}
	next := 0
	kept := streams[:0]
	for _, s := range streams {
		if s.Type == model.StreamLyric && strings.HasPrefix(s.Path, blobPathPrefix) {
			continue
		}
		kept = append(kept, s)
		if s.Index >= next {
			next = s.Index + 1
		}
	}
	kept = append(kept, model.MediaStream{Type: model.StreamLyric, Index: next, Codec: ext, IsExternal: true, Path: blobPathPrefix + key})
	if err := saveStreams(it.ID, kept); err != nil {
		return nil, err
	}
	return jf.JSON(dto)
}

// deleteLyrics is LyricsController.DeleteLyrics (uploaded lyrics only).
func deleteLyrics(c *jf.Ctx) (*wasmserver.Response, error) {
	if err := requireLyricManagement(c); err != nil {
		return nil, err
	}
	it, err := loadItemForCaller(c, c.Param("itemId"))
	if err != nil {
		return nil, err
	}
	streams, err := getStreams(it.ID)
	if err != nil {
		return nil, err
	}
	kept := streams[:0]
	removed := false
	for _, s := range streams {
		if s.Type == model.StreamLyric && strings.HasPrefix(s.Path, blobPathPrefix) {
			_ = wasmserver.Blobs.Delete(strings.TrimPrefix(s.Path, blobPathPrefix))
			removed = true
			continue
		}
		kept = append(kept, s)
	}
	if removed {
		if err := saveStreams(it.ID, kept); err != nil {
			return nil, err
		}
	}
	return jf.NoContent()
}

// ---- media segments ----

var loadSegments = func(itemID string) ([]model.MediaSegmentDto, error) {
	var rows []struct {
		Id         string `json:"Id"`
		ItemId     string `json:"ItemId"`
		Type       int    `json:"Type"`
		StartTicks int64  `json:"StartTicks"`
		EndTicks   int64  `json:"EndTicks"`
	}
	if err := jf.QueryRows(&rows, `SELECT Id, ItemId, Type, StartTicks, EndTicks FROM MediaSegments WHERE ItemId = ? ORDER BY StartTicks`, itemID); err != nil {
		return nil, err
	}
	out := make([]model.MediaSegmentDto, 0, len(rows))
	for _, r := range rows {
		t := "Unknown"
		if r.Type >= 0 && r.Type < len(model.MediaSegmentTypeNames) {
			t = model.MediaSegmentTypeNames[r.Type]
		}
		out = append(out, model.MediaSegmentDto{Id: jf.FormatID(r.Id), ItemId: jf.FormatID(r.ItemId), Type: t, StartTicks: r.StartTicks, EndTicks: r.EndTicks})
	}
	return out, nil
}

// getMediaSegments is MediaSegmentsController.GetItemSegments.
func getMediaSegments(c *jf.Ctx) (*wasmserver.Response, error) {
	u, _ := jf.CurrentUser(c)
	it, err := loadItemFor(c.Param("itemId"), u)
	if err != nil {
		return nil, err
	}
	types := c.QueryAll("includeSegmentTypes")
	var segs []model.MediaSegmentDto
	if isVideoItem(it) || it.MediaType == "Audio" {
		all, err := loadSegments(it.ID)
		if err != nil {
			return nil, err
		}
		for _, s := range all {
			if len(types) == 0 || containsFold(types, s.Type) {
				segs = append(segs, s)
			}
		}
	}
	if segs == nil {
		segs = []model.MediaSegmentDto{}
	}
	return jf.JSON(map[string]any{"Items": segs, "TotalRecordCount": len(segs), "StartIndex": 0})
}

// ---- attachments ----

// getAttachment is VideoAttachmentsController.GetAttachment. The host has
// no attachment extraction op, so attachments are not available.
func getAttachment(c *jf.Ctx) (*wasmserver.Response, error) {
	return nil, jf.NotFound("Attachment extraction is not available")
}
