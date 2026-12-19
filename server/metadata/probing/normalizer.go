// Package probing turns ffprobe JSON (wasmserver.Media.Probe) into
// Jellyfin's MediaInfo: media streams, chapters, container, bitrate, size,
// runtime and the tag metadata (title, album, artists, track/disc, people,
// genres, studios).
//
// Port of MediaBrowser.MediaEncoding/Probing/ProbeResultNormalizer.cs,
// FFProbeHelpers.cs, InternalMediaInfoResult.cs, MediaStreamInfo.cs,
// MediaStreamInfoSideData.cs, MediaFormatInfo.cs, MediaChapter.cs,
// MediaFrameInfo.cs, CodecType.cs and MediaSourceInfo.InferTotalBitrate.
package probing

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/amitbet/jellyfin-server/server/model"
)

// ---- ffprobe JSON (InternalMediaInfoResult) ----

// flexInt accepts a JSON number or numeric string (JsonNumberHandling.AllowReadingFromString).
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		return nil
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		*f = flexInt(v)
		return nil
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		*f = flexInt(v)
	}
	return nil
}

// flexBool accepts true/false or "true"/"false"/"1"/"0" (JsonBoolStringConverter).
type flexBool bool

func (f *flexBool) UnmarshalJSON(b []byte) error {
	s := strings.ToLower(strings.Trim(string(b), `"`))
	*f = s == "true" || s == "1"
	return nil
}

// flexString accepts a string or a number.
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	if string(b) == "null" {
		return nil
	}
	*f = flexString(string(b))
	return nil
}

// Tags is a case-insensitive tag dictionary (keys stored lower-cased).
type Tags map[string]string

func (t *Tags) UnmarshalJSON(b []byte) error {
	var raw map[string]flexString
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil
	}
	*t = Tags{}
	for k, v := range raw {
		lk := strings.ToLower(k)
		if _, exists := (*t)[lk]; !exists {
			(*t)[lk] = string(v)
		}
	}
	return nil
}

// Get returns the tag and whether it exists.
func (t Tags) Get(key string) (string, bool) {
	if t == nil {
		return "", false
	}
	v, ok := t[strings.ToLower(key)]
	return v, ok
}

func (t Tags) value(key string) string { v, _ := t.Get(key); return v }

func (t Tags) firstNotWhite(keys ...string) string {
	for _, k := range keys {
		if v, ok := t.Get(k); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// SideData is MediaStreamInfoSideData / MediaFrameSideDataInfo.
type SideData struct {
	SideDataType              string   `json:"side_data_type"`
	DvVersionMajor            *flexInt `json:"dv_version_major"`
	DvVersionMinor            *flexInt `json:"dv_version_minor"`
	DvProfile                 *flexInt `json:"dv_profile"`
	DvLevel                   *flexInt `json:"dv_level"`
	RpuPresentFlag            *flexInt `json:"rpu_present_flag"`
	ElPresentFlag             *flexInt `json:"el_present_flag"`
	BlPresentFlag             *flexInt `json:"bl_present_flag"`
	DvBlSignalCompatibilityID *flexInt `json:"dv_bl_signal_compatibility_id"`
	Rotation                  *flexInt `json:"rotation"`
}

// StreamInfo is MediaStreamInfo.
type StreamInfo struct {
	Index              int                `json:"index"`
	Profile            string             `json:"profile"`
	CodecName          string             `json:"codec_name"`
	CodecLongName      string             `json:"codec_long_name"`
	CodecType          string             `json:"codec_type"`
	SampleRate         flexString         `json:"sample_rate"`
	Channels           flexInt            `json:"channels"`
	ChannelLayout      string             `json:"channel_layout"`
	AverageFrameRate   string             `json:"avg_frame_rate"`
	Duration           flexString         `json:"duration"`
	BitRate            flexString         `json:"bit_rate"`
	Width              flexInt            `json:"width"`
	Refs               flexInt            `json:"refs"`
	Height             flexInt            `json:"height"`
	DisplayAspectRatio string             `json:"display_aspect_ratio"`
	Tags               Tags               `json:"tags"`
	BitsPerSample      flexInt            `json:"bits_per_sample"`
	BitsPerRawSample   flexInt            `json:"bits_per_raw_sample"`
	RFrameRate         string             `json:"r_frame_rate"`
	SampleAspectRatio  string             `json:"sample_aspect_ratio"`
	PixelFormat        string             `json:"pix_fmt"`
	Level              flexInt            `json:"level"`
	TimeBase           string             `json:"time_base"`
	CodecTimeBase      string             `json:"codec_time_base"`
	CodecTagString     string             `json:"codec_tag_string"`
	IsAvc              flexBool           `json:"is_avc"`
	NalLengthSize      flexString         `json:"nal_length_size"`
	FieldOrder         string             `json:"field_order"`
	Disposition        map[string]flexInt `json:"disposition"`
	ColorRange         string             `json:"color_range"`
	ColorSpace         string             `json:"color_space"`
	ColorTransfer      string             `json:"color_transfer"`
	ColorPrimaries     string             `json:"color_primaries"`
	SideDataList       []SideData         `json:"side_data_list"`
}

// FormatInfo is MediaFormatInfo.
type FormatInfo struct {
	FileName   string     `json:"filename"`
	FormatName string     `json:"format_name"`
	StartTime  flexString `json:"start_time"`
	Duration   flexString `json:"duration"`
	Size       flexString `json:"size"`
	BitRate    flexString `json:"bit_rate"`
	Tags       Tags       `json:"tags"`
}

// Chapter is MediaChapter.
type Chapter struct {
	ID        int64      `json:"id"`
	TimeBase  string     `json:"time_base"`
	Start     int64      `json:"start"`
	StartTime flexString `json:"start_time"`
	EndTime   flexString `json:"end_time"`
	Tags      Tags       `json:"tags"`
}

// FrameInfo is MediaFrameInfo (only what the normalizer reads).
type FrameInfo struct {
	StreamIndex  int        `json:"stream_index"`
	SideDataList []SideData `json:"side_data_list"`
}

// Result is InternalMediaInfoResult.
type Result struct {
	Streams  []StreamInfo `json:"streams"`
	Format   *FormatInfo  `json:"format"`
	Chapters []Chapter    `json:"chapters"`
	Frames   []FrameInfo  `json:"frames"`
}

// Parse decodes ffprobe JSON.
func Parse(data []byte) (*Result, error) {
	var r Result
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// ---- MediaInfo ----

// Person is a BaseItemPerson from tags.
type Person struct {
	Name string
	Role string
	Type string // PersonKind name
}

// Attachment is MediaAttachment.
type Attachment struct {
	Codec    string
	CodecTag string
	Comment  string
	Index    int
	FileName string
	MimeType string
}

// MediaInfo is MediaBrowser.Model.MediaInfo.MediaInfo (with the
// MediaSourceInfo fields the scanner stores).
type MediaInfo struct {
	Path             string
	Container        string
	Size             *int64
	Bitrate          *int
	RunTimeTicks     *int64
	VideoType        string
	MediaStreams     []model.MediaStream
	MediaAttachments []Attachment
	Chapters         []model.ChapterInfo
	Video3DFormat    string
	Timestamp        string

	Name                      string
	ForcedSortName            string
	Overview                  string
	Album                     string
	ShowName                  string
	Artists                   []string
	AlbumArtists              []string
	Studios                   []string
	Genres                    []string
	People                    []Person
	IndexNumber               *int
	ParentIndexNumber         *int
	ProductionYear            *int
	PremiereDate              *time.Time
	OfficialRating            string
	OfficialRatingDescription string
	ProviderIDs               map[string]string
}

// VideoStream returns the first video stream (MediaSourceInfo.VideoStream).
func (m *MediaInfo) VideoStream() *model.MediaStream {
	for i := range m.MediaStreams {
		if m.MediaStreams[i].Type == model.StreamVideo {
			return &m.MediaStreams[i]
		}
	}
	return nil
}

// Localize returns localized strings for stream labels (LocalizedDefault…).
// The default returns the English names from Jellyfin's en-US.json.
var Localize = func(key string) string {
	switch key {
	case "Default":
		return "Default"
	case "External":
		return "External"
	case "Undefined":
		return "Undefined"
	case "Forced":
		return "Forced"
	case "HearingImpaired":
		return "Hearing Impaired"
	}
	return key
}

var (
	basicDelimiters = []rune{'/', ';'}
	nameDelimiters  = []rune{'/', ';', '|', '\\'}
	genreDelimiters = []rune{'/', ';', ','}
	webmVideoCodecs = []string{"av1", "vp8", "vp9"}
	webmAudioCodecs = []string{"opus", "vorbis"}
	splitWhitelist  = []string{"AC/DC", "A/T/O/S", "As/Hi Soundworks", "Au/Ra", "Bremer/McCoy", "b/bqスタヂオ", "DOV/S", "DJ'TEKINA//SOMETHING", "IX/ON", "J-CORE SLi//CER", "M(a/u)SH", "Kaoru/Brilliance", "signum/ii", "Richiter(LORB/DUGEM DI BARAT)", "이달의 소녀 1/3", "R!N / Gemie", "LOONA 1/3", "LOONA / yyxy", "LOONA / ODD EYE CIRCLE", "K/DA", "22/7", "諭吉佳作/men", "//dARTH nULL", "Phantom/Ghost", "She/Her/Hers", "5/8erl in Ehr'n", "Smith/Kotzen", "We;Na", "LSR/CITY"}
	performerRegex  = regexp.MustCompile(`^(?P<name>.*) \((?P<instrument>.*)\)`)
)

func tryInt(s string) (int, bool) {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 32)
	return int(v), err == nil
}

func intp(v int) *int { return &v }

// GetMediaInfo is ProbeResultNormalizer.GetMediaInfo. videoType "" means null.
func GetMediaInfo(data *Result, videoType string, isAudio bool, path string) *MediaInfo {
	info := &MediaInfo{Path: path, VideoType: videoType}
	if data.Format != nil && data.Format.Size != "" {
		if v, err := strconv.ParseInt(string(data.Format.Size), 10, 64); err == nil {
			info.Size = &v
		}
	}
	for i := range data.Streams {
		if s := getMediaStream(isAudio, &data.Streams[i], data.Format, data.Frames); s != nil {
			if s.Type == model.StreamSubtitle && strings.TrimSpace(s.Codec) == "" {
				continue
			}
			info.MediaStreams = append(info.MediaStreams, *s)
		}
	}
	for i := range data.Streams {
		if a := getAttachment(&data.Streams[i]); a != nil {
			info.MediaAttachments = append(info.MediaAttachments, *a)
		}
	}
	if data.Format != nil {
		info.Container = normalizeFormat(data.Format.FormatName, info.MediaStreams)
		if v, ok := tryInt(string(data.Format.BitRate)); ok {
			info.Bitrate = &v
		}
	}

	tags := Tags{}
	tagType := "video"
	if isAudio {
		tagType = "audio"
	}
	for _, s := range data.Streams {
		if strings.EqualFold(s.CodecType, tagType) {
			for k, v := range s.Tags {
				tags[k] = v
			}
			break
		}
	}
	if data.Format != nil {
		for k, v := range data.Format.Tags {
			tags[k] = v
		}
	}

	fetchGenres(info, tags)
	info.Name = tags.firstNotWhite("title", "title-eng")
	info.ForcedSortName = tags.firstNotWhite("sort_name", "title-sort", "titlesort")
	info.Overview = tags.firstNotWhite("synopsis", "description", "desc")
	info.IndexNumber = numericTag(tags, "episode_sort")
	info.ParentIndexNumber = numericTag(tags, "season_number")
	info.ShowName = tags.value("show_name")
	info.ProductionYear = numericTag(tags, "date")
	for _, k := range []string{"originaldate", "retaildate", "retail date", "retail_date", "date_released", "date", "creation_time"} {
		if d := dateTag(tags, k); d != nil {
			info.PremiereDate = d
			break
		}
	}
	info.Album = tags.value("album")
	if a, ok := tags.Get("artists"); ok && strings.TrimSpace(a) != "" {
		info.Artists = splitDistinctArtists(a, basicDelimiters, false)
	} else if a := tags.firstNotWhite("artist"); a != "" {
		info.Artists = splitDistinctArtists(a, nameDelimiters, true)
	} else {
		info.Artists = []string{}
	}
	if info.ProductionYear == nil && info.PremiereDate != nil {
		info.ProductionYear = intp(info.PremiereDate.Year())
	}

	if data.Chapters != nil {
		info.Chapters = make([]model.ChapterInfo, 0, len(data.Chapters))
		for _, c := range data.Chapters {
			info.Chapters = append(info.Chapters, chapterInfo(c))
		}
	} else {
		info.Chapters = []model.ChapterInfo{}
	}
	if isAudio {
		setAudioRuntimeTicks(data, info)
		setAudioInfoFromTags(info, tags)
		return info
	}

	fetchStudios(info, tags, "copyright")
	if ext := tags.firstNotWhite("iTunEXTC"); ext != "" {
		parts := splitNonEmpty(ext, '|')
		if len(parts) > 1 {
			info.OfficialRating = parts[1]
			if len(parts) > 3 {
				info.OfficialRatingDescription = parts[3]
			}
		}
	}
	if x := tags.firstNotWhite("iTunMOVI"); x != "" {
		fetchFromItunesInfo(x, info)
	}
	if data.Format != nil && data.Format.Duration != "" {
		if secs, err := strconv.ParseFloat(string(data.Format.Duration), 64); err == nil {
			t := secondsToTicks(secs)
			info.RunTimeTicks = &t
		}
	}
	fetchWtvInfo(info, data)
	if sm, ok := tags.Get("stereo_mode"); ok && strings.EqualFold(sm, "left_right") {
		info.Video3DFormat = "FullSideBySide"
	}
	for i := range info.MediaStreams {
		s := &info.MediaStreams[i]
		if s.Type == model.StreamAudio && s.BitRate == nil {
			s.BitRate = estimatedAudioBitrate(s.Codec, s.Channels)
		}
	}
	videoBitrate := 0
	for _, s := range info.MediaStreams {
		if s.Type == model.StreamVideo && s.BitRate != nil {
			videoBitrate += *s.BitRate
		}
	}
	total := 0
	if info.Bitrate != nil {
		total = *info.Bitrate
	}
	if videoBitrate == total {
		info.InferTotalBitrate(true)
	}
	return info
}

// InferTotalBitrate is MediaSourceInfo.InferTotalBitrate.
func (m *MediaInfo) InferTotalBitrate(force bool) {
	if !force && m.Bitrate != nil {
		return
	}
	sum := 0
	for _, s := range m.MediaStreams {
		if !s.IsExternal && s.BitRate != nil {
			sum += *s.BitRate
		}
	}
	if sum > 0 {
		m.Bitrate = &sum
	}
}

// secondsToTicks is TimeSpan.FromSeconds(x).Ticks (.NET rounds to ms precision
// for FromSeconds(double) in older runtimes; .NET 7+ keeps full precision).
func secondsToTicks(s float64) int64 { return int64(s * 1e7) }

func numericTag(tags Tags, key string) *int {
	if v, ok := tags.Get(key); ok {
		if i, ok := tryInt(v); ok {
			return &i
		}
	}
	return nil
}

var dateLayouts = []string{
	time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05Z0700", "2006-01-02 15:04:05Z07:00",
	"2006-01-02 15:04:05", "2006-01-02T15:04Z07:00", "2006-01-02T15:04", "2006-01-02", "2006/01/02", "2006-01", "01/02/2006", "1/2/2006", "2006",
}

// ParseDate approximates DateTime.TryParse(Invariant, AssumeUniversal|AdjustToUniversal)
// plus TryParseExact("yyyy").
func ParseDate(val string) *time.Time {
	val = strings.TrimSpace(val)
	if val == "" {
		return nil
	}
	for _, l := range dateLayouts {
		if t, err := time.Parse(l, val); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}

func dateTag(tags Tags, key string) *time.Time {
	if v, ok := tags.Get(key); ok {
		return ParseDate(v)
	}
	return nil
}

func splitNonEmpty(s string, sep rune) []string {
	var out []string
	for _, p := range strings.Split(s, string(sep)) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// splitAny is string.Split(delims, RemoveEmptyEntries | TrimEntries).
func splitAny(s string, delims []rune) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		for _, d := range delims {
			if r == d {
				return true
			}
		}
		return false
	})
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func containsAnyRune(s string, rs []rune) bool {
	for _, r := range rs {
		if strings.ContainsRune(s, r) {
			return true
		}
	}
	return false
}

func split(val string, allowComma bool) []string {
	if !allowComma || containsAnyRune(val, nameDelimiters) {
		return splitAny(val, nameDelimiters)
	}
	return splitAny(val, []rune{','})
}

func distinctFold(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range in {
		k := strings.ToLower(s)
		if !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

func replaceFold(s, old, repl string) string {
	if old == "" {
		return s
	}
	ls, lo := strings.ToLower(s), strings.ToLower(old)
	if len(ls) != len(s) || len(lo) != len(old) {
		return strings.ReplaceAll(s, old, repl)
	}
	var b strings.Builder
	i := 0
	for {
		j := strings.Index(ls[i:], lo)
		if j < 0 {
			b.WriteString(s[i:])
			return b.String()
		}
		b.WriteString(s[i : i+j])
		b.WriteString(repl)
		i += j + len(old)
	}
}

func splitDistinctArtists(val string, delims []rune, splitFeaturing bool) []string {
	if splitFeaturing {
		val = replaceFold(val, " featuring ", " | ")
		val = replaceFold(val, " feat. ", " | ")
	}
	var found []string
	for _, w := range splitWhitelist {
		orig := val
		val = replaceFold(val, w, "|")
		if !strings.EqualFold(orig, val) {
			found = append(found, w)
		}
	}
	found = append(found, splitAny(val, delims)...)
	return distinctFold(found)
}

func fetchStudios(info *MediaInfo, tags Tags, tag string) {
	val := tags.value(tag)
	if val == "" {
		return
	}
	var list []string
	for _, s := range split(val, true) {
		if strings.TrimSpace(s) == "" || containsFold(info.Artists, s) || containsFold(info.AlbumArtists, s) {
			continue
		}
		list = append(list, s)
	}
	info.Studios = distinctFold(list)
}

func fetchGenres(info *MediaInfo, tags Tags) {
	val := tags.value("genre")
	if val == "" {
		return
	}
	genres := append([]string(nil), info.Genres...)
	for _, g := range split(val, true) {
		if g != "" {
			genres = append(genres, g)
		}
	}
	info.Genres = distinctFold(genres)
}

func trackOrDisc(tags Tags, tag string) *int {
	v := tags.value(tag)
	if i := strings.IndexByte(v, '/'); i >= 0 {
		v = v[:i]
	}
	if n, ok := tryInt(v); ok {
		return &n
	}
	return nil
}

func titleCase(s string) string {
	words := strings.Split(s, " ")
	for i, w := range words {
		if w == "" {
			continue
		}
		allUpper := true
		for _, r := range w {
			if unicode.IsLetter(r) && !unicode.IsUpper(r) {
				allUpper = false
			}
		}
		if allUpper {
			continue
		}
		r := []rune(strings.ToLower(w))
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

func multipleMusicBrainzID(v string) string {
	if strings.TrimSpace(v) == "" {
		return ""
	}
	for _, p := range strings.Split(v, "/") {
		if p = strings.TrimSpace(p); p != "" {
			return p
		}
	}
	return ""
}

func (m *MediaInfo) setProviderID(name, value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	if m.ProviderIDs == nil {
		m.ProviderIDs = map[string]string{}
	}
	m.ProviderIDs[name] = value
}

func setAudioInfoFromTags(audio *MediaInfo, tags Tags) {
	people := []Person{}
	add := func(tag, kind string) {
		if v, ok := tags.Get(tag); ok && strings.TrimSpace(v) != "" {
			for _, p := range split(v, false) {
				people = append(people, Person{Name: p, Type: kind})
			}
		}
	}
	add("composer", "Composer")
	add("conductor", "Conductor")
	add("lyricist", "Lyricist")
	if v, ok := tags.Get("performer"); ok && strings.TrimSpace(v) != "" {
		for _, p := range split(v, false) {
			if m := performerRegex.FindStringSubmatch(p); m != nil {
				people = append(people, Person{Name: m[1], Type: "Actor", Role: titleCase(m[2])})
			}
		}
	}
	add("writer", "Writer")
	add("arranger", "Arranger")
	add("engineer", "Engineer")
	add("mixer", "Mixer")
	add("remixer", "Remixer")
	audio.People = people

	if aa := tags.firstNotWhite("albumartist", "album artist", "album_artist"); aa != "" {
		audio.AlbumArtists = splitDistinctArtists(aa, nameDelimiters, true)
	} else {
		audio.AlbumArtists = []string{}
	}
	if len(audio.AlbumArtists) == 0 {
		audio.AlbumArtists = audio.Artists
	}
	audio.IndexNumber = trackOrDisc(tags, "track")
	audio.ParentIndexNumber = trackOrDisc(tags, "disc")
	fetchStudios(audio, tags, "organization")
	fetchStudios(audio, tags, "ensemble")
	fetchStudios(audio, tags, "publisher")
	fetchStudios(audio, tags, "label")
	mb := func(a, b string) string {
		if v := multipleMusicBrainzID(tags.value(a)); v != "" {
			return v
		}
		return multipleMusicBrainzID(tags.value(b))
	}
	audio.setProviderID("MusicBrainzAlbumArtist", mb("MusicBrainz Album Artist Id", "MUSICBRAINZ_ALBUMARTISTID"))
	audio.setProviderID("MusicBrainzArtist", mb("MusicBrainz Artist Id", "MUSICBRAINZ_ARTISTID"))
	audio.setProviderID("MusicBrainzAlbum", mb("MusicBrainz Album Id", "MUSICBRAINZ_ALBUMID"))
	audio.setProviderID("MusicBrainzReleaseGroup", mb("MusicBrainz Release Group Id", "MUSICBRAINZ_RELEASEGROUPID"))
	audio.setProviderID("MusicBrainzTrack", mb("MusicBrainz Release Track Id", "MUSICBRAINZ_RELEASETRACKID"))
}

func setAudioRuntimeTicks(r *Result, info *MediaInfo) {
	for _, s := range r.Streams {
		if !strings.EqualFold(s.CodecType, "audio") {
			continue
		}
		d := string(s.Duration)
		if d == "" && r.Format != nil {
			d = string(r.Format.Duration)
		}
		if d != "" {
			if secs, err := strconv.ParseFloat(d, 64); err == nil {
				t := secondsToTicks(secs)
				info.RunTimeTicks = &t
			}
		}
		return
	}
}

func normalizeFormat(format string, streams []model.MediaStream) string {
	if strings.TrimSpace(format) == "" {
		return ""
	}
	parts := strings.Split(format, ",")
	var out []string
	for _, p := range parts {
		switch {
		case strings.EqualFold(p, "mpegvideo"):
			p = "mpeg"
		case strings.EqualFold(p, "mpegts"):
			p = "ts"
		case strings.EqualFold(p, "matroska"):
			p = "mkv"
		case strings.EqualFold(p, "webm"):
			for _, s := range streams {
				if (s.Type != model.StreamVideo && s.Type != model.StreamAudio) ||
					(s.Type == model.StreamVideo && !containsFold(webmVideoCodecs, s.Codec)) ||
					(s.Type == model.StreamAudio && !containsFold(webmAudioCodecs, s.Codec)) {
					p = ""
					break
				}
			}
		}
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}

func estimatedAudioBitrate(codec string, channels *int) *int {
	if channels == nil {
		return nil
	}
	c := *channels
	pick := func(low, high int) *int {
		switch {
		case c <= 2:
			return intp(low)
		case c >= 5:
			return intp(high)
		}
		return nil
	}
	switch strings.ToLower(codec) {
	case "aac", "mp3":
		return pick(192000, 320000)
	case "ac3", "eac3":
		return pick(192000, 640000)
	case "flac", "alac":
		return pick(960000, 2880000)
	}
	return nil
}

func normalizeSubtitleCodec(codec string) string {
	switch strings.ToLower(codec) {
	case "dvb_subtitle":
		return "DVBSUB"
	case "dvb_teletext":
		return "DVBTXT"
	case "dvd_subtitle":
		return "DVDSUB"
	case "hdmv_pgs_subtitle":
		return "PGSSUB"
	}
	return codec
}

func getAttachment(s *StreamInfo) *Attachment {
	if !strings.EqualFold(s.CodecType, "attachment") && s.Disposition["attached_pic"] != 1 {
		return nil
	}
	a := &Attachment{Codec: s.CodecName, Index: s.Index}
	if strings.TrimSpace(s.CodecTagString) != "" {
		a.CodecTag = s.CodecTagString
	}
	if s.Tags != nil {
		a.FileName = s.Tags.value("filename")
		a.MimeType = s.Tags.value("mimetype")
		a.Comment = s.Tags.value("comment")
	}
	return a
}

func fi(p *flexInt) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}

func getMediaStream(isAudio bool, si *StreamInfo, format *FormatInfo, frames []FrameInfo) *model.MediaStream {
	level := float64(si.Level)
	isAvc := bool(si.IsAvc)
	st := &model.MediaStream{
		Codec: si.CodecName, Profile: si.Profile, Level: &level, Index: si.Index, PixelFormat: si.PixelFormat,
		NalLengthSize: string(si.NalLengthSize), TimeBase: si.TimeBase, CodecTimeBase: si.CodecTimeBase, IsAVC: &isAvc,
	}
	if strings.TrimSpace(si.CodecTagString) != "" && !strings.Contains(si.CodecTagString, "[0]") {
		st.CodecTag = si.CodecTagString
	}
	if si.Tags != nil {
		st.Language = si.Tags.value("language")
		st.Comment = si.Tags.value("comment")
		st.Title = si.Tags.value("title")
	}
	codecType := strings.ToLower(si.CodecType)
	switch codecType {
	case "audio":
		st.Type = model.StreamAudio
		st.LocalizedDefault = Localize("Default")
		st.LocalizedExternal = Localize("External")
		st.Channels = intp(int(si.Channels))
		if v, ok := tryInt(string(si.SampleRate)); ok {
			st.SampleRate = &v
		}
		if si.ChannelLayout != "" {
			cl := si.ChannelLayout
			if i := strings.IndexByte(cl, '('); i >= 0 {
				cl = cl[:i]
			}
			st.ChannelLayout = cl
		}
		if si.BitsPerSample > 0 {
			st.BitDepth = intp(int(si.BitsPerSample))
		} else if si.BitsPerRawSample > 0 {
			st.BitDepth = intp(int(si.BitsPerRawSample))
		}
		if st.Title == "" {
			if h := si.Tags.value("handler_name"); h != "" && !strings.EqualFold(h, "SoundHandler") {
				st.Title = h
			}
		}
	case "subtitle":
		st.Type = model.StreamSubtitle
		st.Codec = normalizeSubtitleCodec(st.Codec)
		st.LocalizedUndefined = Localize("Undefined")
		st.LocalizedDefault = Localize("Default")
		st.LocalizedForced = Localize("Forced")
		st.LocalizedExternal = Localize("External")
		st.LocalizedHearingImpaired = Localize("HearingImpaired")
		st.Width = intp(int(si.Width))
		st.Height = intp(int(si.Height))
		if st.Title == "" {
			if h := si.Tags.value("handler_name"); h != "" && !strings.EqualFold(h, "SubtitleHandler") {
				st.Title = h
			}
		}
	case "video":
		st.AverageFrameRate = GetFrameRate(si.AverageFrameRate)
		st.RealFrameRate = GetFrameRate(si.RFrameRate)
		st.IsInterlaced = strings.TrimSpace(si.FieldOrder) != "" && !strings.EqualFold(si.FieldOrder, "progressive")
		c := strings.ToLower(st.Codec)
		switch {
		case isAudio || c == "bmp" || c == "gif" || c == "png" || c == "webp":
			st.Type = model.StreamEmbeddedImage
		case c == "mjpeg":
			if strings.TrimSpace(st.CodecTag) != "" {
				st.Type = model.StreamVideo
			} else {
				st.Type = model.StreamEmbeddedImage
			}
		default:
			st.Type = model.StreamVideo
		}
		st.Width = intp(int(si.Width))
		st.Height = intp(int(si.Height))
		st.AspectRatio = aspectRatio(si.DisplayAspectRatio, int(si.Width), int(si.Height))
		if si.BitsPerSample > 0 {
			st.BitDepth = intp(int(si.BitsPerSample))
		} else if si.BitsPerRawSample > 0 {
			st.BitDepth = intp(int(si.BitsPerRawSample))
		}
		if st.BitDepth == nil && si.PixelFormat != "" {
			switch strings.ToLower(si.PixelFormat) {
			case "yuv420p", "yuv444p":
				st.BitDepth = intp(8)
			case "yuv420p10le", "yuv444p10le":
				st.BitDepth = intp(10)
			case "yuv420p12le", "yuv444p12le":
				st.BitDepth = intp(12)
			}
		}
		f := false
		t := true
		switch {
		case si.SampleAspectRatio == "" && si.DisplayAspectRatio == "":
			st.IsAnamorphic = &f
		case si.SampleAspectRatio == "1:1":
			st.IsAnamorphic = &f
		case si.SampleAspectRatio != "0:1":
			st.IsAnamorphic = &t
		case si.DisplayAspectRatio == "0:1":
			st.IsAnamorphic = &f
		case si.DisplayAspectRatio != aspectRatio("", int(si.Width), int(si.Height)):
			st.IsAnamorphic = &t
		default:
			st.IsAnamorphic = &f
		}
		if si.Refs > 0 {
			st.RefFrames = intp(int(si.Refs))
		}
		st.ColorRange, st.ColorSpace, st.ColorTransfer, st.ColorPrimaries = si.ColorRange, si.ColorSpace, si.ColorTransfer, si.ColorPrimaries
		for _, d := range si.SideDataList {
			switch {
			case strings.EqualFold(d.SideDataType, "DOVI configuration record"):
				st.DvVersionMajor, st.DvVersionMinor, st.DvProfile, st.DvLevel = fi(d.DvVersionMajor), fi(d.DvVersionMinor), fi(d.DvProfile), fi(d.DvLevel)
				st.RpuPresentFlag, st.ElPresentFlag, st.BlPresentFlag = fi(d.RpuPresentFlag), fi(d.ElPresentFlag), fi(d.BlPresentFlag)
				st.DvBlSignalCompatibilityId = fi(d.DvBlSignalCompatibilityID)
			case strings.EqualFold(d.SideDataType, "Display Matrix"):
				st.Rotation = fi(d.Rotation)
			case strings.EqualFold(d.SideDataType, "Frame Cropping"):
				st.IsAnamorphic = &f
			}
		}
		for _, fr := range frames {
			if fr.StreamIndex != st.Index {
				continue
			}
			for _, d := range fr.SideDataList {
				if strings.EqualFold(d.SideDataType, "HDR Dynamic Metadata SMPTE2094-40 (HDR10+)") {
					st.Hdr10PlusPresentFlag = &t
				}
			}
			break
		}
	case "data":
		st.Type = model.StreamData
	default:
		return nil
	}

	bitrate := 0
	if v, ok := tryInt(string(si.BitRate)); ok {
		bitrate = v
	}
	if bitrate == 0 && format != nil && (st.Type == model.StreamVideo || (isAudio && st.Type == model.StreamAudio)) {
		if v, ok := tryInt(string(format.BitRate)); ok {
			bitrate = v
		}
	}
	if bitrate > 0 {
		st.BitRate = intp(bitrate)
	}
	if st.BitRate == nil && (codecType == "audio" || codecType == "video") {
		if bps := bpsFromTags(si); bps > 0 {
			st.BitRate = intp(bps)
		} else {
			dur := runtimeSecondsFromTags(si)
			nb := numberOfBytesFromTags(si)
			if dur != nil && *dur >= 1 && nb != nil {
				if b := int(math.Round(float64(*nb) * 8 / *dur)); b > 0 {
					st.BitRate = intp(b)
				}
			}
		}
	}
	if si.Disposition != nil {
		st.IsDefault = si.Disposition["default"] == 1
		st.IsForced = si.Disposition["forced"] == 1
		st.IsHearingImpaired = si.Disposition["hearing_impaired"] == 1
	}
	if strings.EqualFold(st.Title, "cc") || st.Type == model.StreamEmbeddedImage {
		st.Title = ""
	}
	return st
}

func bpsFromTags(si *StreamInfo) int {
	if si.Tags == nil {
		return 0
	}
	v, ok := si.Tags.Get("BPS-eng")
	if !ok {
		v = si.Tags.value("BPS")
	}
	n, _ := tryInt(v)
	return n
}

func runtimeSecondsFromTags(si *StreamInfo) *float64 {
	if si.Tags == nil {
		return nil
	}
	v, ok := si.Tags.Get("DURATION-eng")
	if !ok {
		v = si.Tags.value("DURATION")
	}
	return parseTimeSpan(v)
}

// parseTimeSpan parses TimeSpan "hh:mm:ss[.fffffff...]".
func parseTimeSpan(v string) *float64 {
	parts := strings.Split(strings.TrimSpace(v), ":")
	if len(parts) != 3 {
		return nil
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	sec := parts[2]
	if i := strings.IndexByte(sec, '.'); i >= 0 && len(sec)-i-1 > 7 {
		sec = sec[:i+8] // .NET accepts at most 7 fraction digits
	}
	s, err3 := strconv.ParseFloat(sec, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return nil
	}
	total := float64(h*3600+m*60) + s
	return &total
}

func numberOfBytesFromTags(si *StreamInfo) *int64 {
	if si.Tags == nil {
		return nil
	}
	v, ok := si.Tags.Get("NUMBER_OF_BYTES-eng")
	if !ok {
		v = si.Tags.value("NUMBER_OF_BYTES")
	}
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

func aspectRatio(original string, w, h int) string {
	parts := strings.Split(original, ":")
	width, height := 0, 0
	ok := false
	if len(parts) == 2 {
		a, e1 := strconv.Atoi(parts[0])
		b, e2 := strconv.Atoi(parts[1])
		ok = e1 == nil && e2 == nil && a > 0 && b > 0
		width, height = a, b
	}
	if !ok {
		width, height = w, h
	}
	if width > 0 && height > 0 {
		r := float64(width) / float64(height)
		close := func(d2, v float64) bool { return math.Abs(r-d2) <= v }
		switch {
		case close(1.777777778, .03):
			return "16:9"
		case close(1.3333333333, .05):
			return "4:3"
		case close(1.41, .005):
			return "1.41:1"
		case close(1.5, .005):
			return "1.5:1"
		case close(1.6, .005):
			return "1.6:1"
		case close(1.66666666667, .005):
			return "5:3"
		case close(1.85, .02):
			return "1.85:1"
		case close(2.35, .025):
			return "2.35:1"
		case close(2.4, .025):
			return "2.40:1"
		}
	}
	return original
}

// GetFrameRate parses "num/den" (ProbeResultNormalizer.GetFrameRate).
func GetFrameRate(v string) *float32 {
	i := strings.IndexByte(v, '/')
	if v == "" || i < 0 {
		return nil
	}
	a, e1 := strconv.ParseInt(v[:i], 10, 64)
	b, e2 := strconv.ParseInt(v[i+1:], 10, 64)
	if e1 != nil || e2 != nil || b == 0 {
		return nil
	}
	r := float32(a) / float32(b)
	return &r
}

func chapterInfo(c Chapter) model.ChapterInfo {
	ci := model.ChapterInfo{}
	if n, ok := c.Tags.Get("title"); ok {
		ci.Name = n
	}
	if s, err := strconv.ParseFloat(string(c.StartTime), 64); err == nil {
		ms := math.Round(s * 1000)
		ci.StartPositionTicks = int64(ms) * 10000
	}
	return ci
}

func fetchWtvInfo(video *MediaInfo, data *Result) {
	if data.Format == nil || data.Format.Tags == nil {
		return
	}
	tags := data.Format.Tags
	if g, ok := tags.Get("WM/Genre"); ok && strings.TrimSpace(g) != "" {
		if list := splitAny(g, genreDelimiters); len(list) > 0 {
			video.Genres = list
		}
	}
	if r, ok := tags.Get("WM/ParentalRating"); ok && strings.TrimSpace(r) != "" {
		video.OfficialRating = r
	}
	if p, ok := tags.Get("WM/MediaCredits"); ok && p != "" {
		video.People = nil
		for _, n := range splitAny(p, basicDelimiters) {
			video.People = append(video.People, Person{Name: n, Type: "Actor"})
		}
	}
	year, hasYear := tags.Get("WM/OriginalReleaseTime")
	if hasYear {
		if y, ok := tryInt(year); ok {
			video.ProductionYear = &y
		}
	}
	if _, ok := tags.Get("WM/MediaOriginalBroadcastDateTime"); ok && hasYear {
		// Upstream parses the release-time value here (a known quirk); keep it.
		if d := ParseDate(year); d != nil {
			video.PremiereDate = d
		}
	}
	description := tags.value("WM/SubTitleDescription")
	subTitle := tags.value("WM/SubTitle")
	if strings.TrimSpace(subTitle) == "" && strings.TrimSpace(description) != "" {
		head := description
		if r := []rune(head); len(r) > 100 {
			head = string(r[:100])
		}
		if strings.Contains(head, ":") {
			subtitle := strings.Split(description, ":")[0]
			func() {
				defer func() {
					if recover() != nil {
						if strings.Contains(subtitle, ".") {
							p := strings.Split(subtitle, ".")
							description = strings.TrimSpace(strings.Join(p[1:], "."))
						} else {
							description = strings.TrimSpace(subtitle)
						}
					}
				}()
				switch {
				case strings.Contains(subtitle, "/"):
					parts := strings.Split(subtitle, " ")
					nums := strings.Split(strings.ReplaceAll(parts[0], ".", ""), "/")
					n, err := strconv.Atoi(nums[0])
					if err != nil {
						panic(err)
					}
					video.IndexNumber = &n
					description = strings.TrimSpace(strings.Join(parts[1:], " "))
				case strings.Contains(subtitle, "."):
					p := strings.Split(subtitle, ".")
					description = strings.TrimSpace(strings.Join(p[1:], "."))
				default:
					description = strings.TrimSpace(subtitle)
				}
			}()
		}
	}
	if strings.TrimSpace(description) != "" {
		video.Overview = description
	}
}

// ---- iTunMOVI plist ----

type plistNode struct {
	XMLName xml.Name
	Content string      `xml:",chardata"`
	Nodes   []plistNode `xml:",any"`
}

func fetchFromItunesInfo(x string, info *MediaInfo) {
	if i := strings.Index(strings.ToLower(x), "<plist"); i >= 0 {
		x = x[i:]
	}
	var root plistNode
	dec := xml.NewDecoder(bytes.NewReader([]byte(x)))
	dec.Strict = false
	if err := dec.Decode(&root); err != nil {
		return
	}
	var dict *plistNode
	if root.XMLName.Local == "dict" {
		dict = &root
	} else {
		for i := range root.Nodes {
			if root.Nodes[i].XMLName.Local == "dict" {
				dict = &root.Nodes[i]
				break
			}
		}
	}
	if dict == nil {
		return
	}
	key := ""
	var pairs []string
	flush := func() {
		if strings.TrimSpace(key) != "" {
			processPairs(key, pairs, info)
		}
	}
	for _, n := range dict.Nodes {
		switch n.XMLName.Local {
		case "key":
			flush()
			key = n.Content
			pairs = nil
		case "string":
			if strings.TrimSpace(n.Content) != "" {
				pairs = append(pairs, n.Content)
			}
		case "array":
			if strings.TrimSpace(key) == "" {
				continue
			}
			for _, d := range n.Nodes {
				if d.XMLName.Local != "dict" {
					continue
				}
				name, value := "", ""
				for _, kv := range d.Nodes {
					switch kv.XMLName.Local {
					case "key":
						name = strings.TrimSpace(kv.Content)
					case "string":
						value = strings.TrimSpace(kv.Content)
					}
				}
				if name != "" && value != "" {
					pairs = append(pairs, value)
				}
			}
		}
	}
	// The upstream reader only processes a key when the next key starts,
	// so the last key in the dict is never processed.
}

func processPairs(key string, pairs []string, info *MediaInfo) {
	var vals []string
	for _, p := range pairs {
		if strings.TrimSpace(p) != "" {
			vals = append(vals, strings.TrimSpace(p))
		}
	}
	vals = distinctFold(vals)
	var people []Person
	switch strings.ToLower(key) {
	case "studio":
		info.Studios = vals
	case "screenwriters":
		for _, v := range vals {
			people = append(people, Person{Name: v, Type: "Writer"})
		}
	case "producers":
		for _, v := range vals {
			people = append(people, Person{Name: v, Type: "Producer"})
		}
	case "directors":
		for _, v := range vals {
			people = append(people, Person{Name: v, Type: "Director"})
		}
	}
	info.People = people
}
