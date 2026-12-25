// Port of Emby.Server.Implementations/Library/MediaSourceManager.cs
// (GetStaticMediaSources, GetPlaybackMediaSources, SetDefaultAudioAndSubtitle
// StreamIndices, SupportsDirectStream, GetPathProtocol),
// Emby.Server.Implementations/Library/MediaStreamSelector.cs and
// MediaBrowser.Controller/Entities/BaseItem.cs (GetMediaSources,
// GetVersionInfo, GetMediaSourceName) + Video.GetAllItemsForMediaSources.
//
// Cross-package API (stable):
//
//	media.SourcesFor(it *library.Item, user *jf.User) []*model.MediaSourceInfo
//	    MediaSourceManager.GetStaticMediaSources(item, true, user): what
//	    BaseItemDto.MediaSources carries (nil user = no per-user defaults).
//	media.OnPlaybackStopped(playSessionID string)   (jobs.go)
//	media.BlurHash(it *library.Item, img library.ImageInfo) string (blurhash.go)
package media

import (
	"path"
	"sort"
	"strings"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	library.MediaSourcesFor = func(it *library.Item, userID string, batch *library.MediaBatch) any {
		var u *jf.User
		if userID != "" {
			u, _ = getUser(userID)
		}
		if s := sourcesFor(it, u, batch); s != nil {
			return s
		}
		return nil
	}
}

// Store accessors, replaceable in tests.
var (
	getItem        = library.GetItem
	findByPath     = library.FindByPath
	getStreams     = library.GetMediaStreams
	getAttachments = library.GetAttachments
	getChapters    = library.GetChapters
	getUser        = jf.GetUser
	// userStreamSelection returns the remembered audio/subtitle indexes
	// (UserData.AudioStreamIndex / SubtitleStreamIndex).
	userStreamSelection = func(userID string, it *library.Item) (audio, subtitle *int) {
		d, err := library.GetUserData(userID, it)
		if err != nil || d == nil {
			return nil, nil
		}
		return d.AudioStreamIndex, d.SubtitleStreamIndex
	}
	hasSegments = func(itemID string) bool {
		var row struct {
			N int `json:"n"`
		}
		ok, err := jf.QueryOne(&row, `SELECT COUNT(1) AS n FROM MediaSegments WHERE ItemId = ?`, itemID)
		return err == nil && ok && row.N > 0
	}
)

// localized stream labels (LocalizationManager strings used by the stream repository).
var localize = func(key string) string {
	switch key {
	case "HearingImpaired":
		return "Hearing Impaired"
	}
	return key
}

// GetPathProtocol is MediaSourceManager.GetPathProtocol.
func GetPathProtocol(p string) model.MediaProtocol {
	l := strings.ToLower(p)
	switch {
	case p == "":
		return model.ProtocolFile
	case strings.HasPrefix(l, "rtsp"):
		return model.ProtocolRtsp
	case strings.HasPrefix(l, "rtmp"):
		return model.ProtocolRtmp
	case strings.HasPrefix(l, "http"):
		return model.ProtocolHttp
	case strings.HasPrefix(l, "rtp"):
		return model.ProtocolRtp
	case strings.HasPrefix(l, "ftp"):
		return model.ProtocolFtp
	case strings.HasPrefix(l, "udp"):
		return model.ProtocolUdp
	}
	return model.ProtocolFile
}

func supportsDirectStream(p string, protocol model.MediaProtocol) bool {
	switch protocol {
	case model.ProtocolFile:
		return true
	case model.ProtocolHttp:
		return p != "" && !strings.Contains(strings.ToLower(p), ".m3u")
	}
	return false
}

// itemStreams loads an item's streams with the repository's post-processing
// (B→T language codes, localized labels, SupportsExternalStream).
func itemStreams(itemID string, batch *library.MediaBatch) []*model.MediaStream {
	streams, ok := batch.Streams(itemID)
	if !ok {
		var err error
		if streams, err = getStreams(itemID); err != nil {
			return []*model.MediaStream{}
		}
	}
	out := make([]*model.MediaStream, 0, len(streams))
	for i := range streams {
		s := streams[i]
		s.Language = model.NormalizeLanguage(s.Language)
		if s.Type == model.StreamAudio || s.Type == model.StreamSubtitle {
			s.LocalizedDefault = localize("Default")
			s.LocalizedExternal = localize("External")
			if s.Type == model.StreamSubtitle {
				s.LocalizedUndefined = localize("Undefined")
				s.LocalizedForced = localize("Forced")
				s.LocalizedHearingImpaired = localize("HearingImpaired")
			}
		}
		s.SupportsExternalStream = s.IsExternal || s.IsTextSubtitleStream() || s.IsPgsSubtitleStream()
		out = append(out, &s)
	}
	return out
}

func isVideoItem(it *library.Item) bool {
	return library.IsVideoKind(it.Kind) || it.MediaType == "Video"
}

func optEnum[T ~string](s string) *T {
	if s == "" {
		return nil
	}
	v := T(s)
	return &v
}

// mediaSourceName is BaseItem.GetMediaSourceName.
func mediaSourceName(owner, it *library.Item) string {
	var terms []string
	if GetPathProtocol(it.Path) == model.ProtocolFile && it.Path != "" {
		base := path.Base(it.Path)
		display := strings.TrimSuffix(base, path.Ext(base))
		if len(owner.Data.LocalAlternateVersions) > 0 {
			folder := path.Base(path.Dir(owner.Path))
			if len(display) > len(folder) && strings.HasPrefix(strings.ToLower(display), strings.ToLower(folder)) {
				name := strings.TrimLeft(display[len(folder):], " -")
				if strings.TrimSpace(name) != "" {
					terms = append(terms, name)
				}
			}
		}
		if len(terms) == 0 {
			terms = append(terms, display)
		}
	}
	if len(terms) == 0 {
		terms = append(terms, it.Name)
	}
	if isVideoItem(it) {
		if it.Data.Video3DFormat != "" {
			terms = append(terms, "3D")
		}
		switch it.Data.VideoType {
		case "BluRay":
			terms = append(terms, "Bluray")
		case "Dvd":
			terms = append(terms, "DVD")
		case "Iso":
			switch it.Data.IsoType {
			case "BluRay":
				terms = append(terms, "Bluray")
			case "Dvd":
				terms = append(terms, "DVD")
			default:
				terms = append(terms, "ISO")
			}
		}
	}
	return strings.Join(terms, "/")
}

// versionInfo is BaseItem.GetVersionInfo.
func versionInfo(owner, it *library.Item, t model.MediaSourceType, batch *library.MediaBatch) *model.MediaSourceInfo {
	protocol := GetPathProtocol(it.Path)
	info := model.NewMediaSourceInfo()
	info.Id = it.ID
	info.Protocol = protocol
	info.MediaStreams = itemStreams(it.ID, batch)
	atts, ok := batch.Attachments(it.ID)
	if !ok {
		atts, _ = getAttachments(it.ID)
	}
	for i := range atts {
		a := atts[i]
		info.MediaAttachments = append(info.MediaAttachments, &a)
	}
	info.Name = mediaSourceName(owner, it)
	info.Path = it.Path
	info.RunTimeTicks = it.RunTimeTicks
	info.Container = it.Data.Container
	info.Size = it.Size
	info.Type = t
	if (isVideoItem(it) || it.MediaType == "Audio") && protocol == model.ProtocolFile {
		if info.HasSegments, ok = batch.HasSegments(it.ID); !ok {
			info.HasSegments = hasSegments(it.ID)
		}
	}
	if info.Path == "" {
		info.Type = model.SourceTypePlaceholder
	}
	if info.Protocol == model.ProtocolFile {
		var ticks int64
		if it.DateModified != nil {
			ticks = jf.ToTicks(*it.DateModified)
		}
		info.ETag = jf.MD5ID(itoa(ticks))
	}
	video := isVideoItem(it)
	if video {
		info.IsoType = optEnum[model.IsoType](it.Data.IsoType)
		vt := it.Data.VideoType
		if vt == "" {
			vt = "VideoFile"
		}
		info.VideoType = optEnum[model.VideoType](vt)
		info.Video3DFormat = optEnum[model.Video3DFormat](it.Data.Video3DFormat)
	}
	if info.Container == "" && protocol == model.ProtocolFile {
		info.Container = strings.TrimPrefix(path.Ext(it.Path), ".")
	}
	if info.SupportsDirectStream && info.Path != "" {
		info.SupportsDirectStream = supportsDirectStream(info.Path, info.Protocol)
	}
	if video && info.VideoType != nil && *info.VideoType != model.VideoTypeVideoFile {
		info.SupportsDirectStream = false
	}
	if it.Kind == model.KindLiveTvChannel {
		info.IsInfiniteStream = true
		info.IsRemote = true
		info.SupportsDirectPlay = true
		info.SupportsDirectStream = false
		info.SupportsTranscoding = false
	}
	info.Bitrate = it.TotalBitrate
	info.InferTotalBitrate(false)
	return info
}

// mediaSourceItems is Video.GetAllItemsForMediaSources (plain items: self).
func mediaSourceItems(it *library.Item) []struct {
	it *library.Item
	t  model.MediaSourceType
} {
	type entry = struct {
		it *library.Item
		t  model.MediaSourceType
	}
	list := []entry{{it, model.SourceTypeDefault}}
	if !isVideoItem(it) {
		return list
	}
	seen := map[string]bool{it.ID: true}
	addLinked := func(v *library.Item) {
		for _, l := range v.Data.LinkedAlternateVersions {
			id := jf.FormatID(l.ItemId)
			if id == "" && l.Path != "" {
				if x, _ := findByPath(l.Path, nil); x != nil {
					id = x.ID
				}
			}
			if id == "" || seen[id] {
				continue
			}
			if x, _ := getItem(id); x != nil {
				seen[id] = true
				list = append(list, entry{x, model.SourceTypeGrouping})
			}
		}
	}
	addLinked(it)
	if pv := jf.FormatID(it.PrimaryVersionID); pv != "" && !seen[pv] {
		if p, _ := getItem(pv); p != nil && isVideoItem(p) {
			seen[pv] = true
			list = append(list, entry{p, model.SourceTypeGrouping})
			addLinked(p)
		}
	}
	var locals []entry
	for _, e := range list {
		for _, lp := range e.it.Data.LocalAlternateVersions {
			f := false
			x, _ := findByPath(lp, &f)
			if x != nil && !seen[x.ID] {
				seen[x.ID] = true
				locals = append(locals, entry{x, model.SourceTypeDefault})
			}
		}
	}
	return append(list, locals...)
}

// staticSources is BaseItem.GetMediaSources(enablePathSubstitution).
func staticSources(it *library.Item, batch *library.MediaBatch) []*model.MediaSourceInfo {
	var out []*model.MediaSourceInfo
	for _, e := range mediaSourceItems(it) {
		out = append(out, versionInfo(it, e.it, e.t, batch))
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		av := !(a.VideoType != nil && *a.VideoType == model.VideoTypeVideoFile)
		bv := !(b.VideoType != nil && *b.VideoType == model.VideoTypeVideoFile)
		if av != bv {
			return !av
		}
		a3, b3 := a.Video3DFormat != nil, b.Video3DFormat != nil
		if a3 != b3 {
			return !a3
		}
		return widthOf(a) > widthOf(b)
	})
	return out
}

func widthOf(m *model.MediaSourceInfo) int {
	if v := m.VideoStream(); v != nil && v.Width != nil {
		return *v.Width
	}
	return 0
}

// SourcesFor is MediaSourceManager.GetStaticMediaSources(item, true, user).
func SourcesFor(it *library.Item, user *jf.User) []*model.MediaSourceInfo {
	return sourcesFor(it, user, nil)
}

// sourcesFor is SourcesFor with rows already read for a page of items.
func sourcesFor(it *library.Item, user *jf.User, batch *library.MediaBatch) []*model.MediaSourceInfo {
	if it == nil || !library.HasMediaSources(it.Kind) {
		return nil
	}
	sources := staticSources(it, batch)
	if user != nil {
		allowed := sources[:0]
		for _, s := range sources {
			version := it
			if s.Id != it.ID && jf.FormatID(s.Id) != "" {
				other, err := getItem(s.Id)
				if err != nil || other == nil || !library.IsVisibleStandalone(other, user) {
					continue
				}
				version = other
			}
			allowed = append(allowed, s)
			if it.Kind == model.KindLiveTvChannel {
				continue
			}
			setDefaultAudioAndSubtitleStreamIndices(version, s, user, batch)
			switch it.MediaType {
			case "Audio":
				s.SupportsTranscoding = user.HasPermission(jf.PermEnableAudioPlaybackTranscoding)
			case "Video":
				s.SupportsTranscoding = user.HasPermission(jf.PermEnableVideoPlaybackTranscoding)
				s.SupportsDirectStream = user.HasPermission(jf.PermEnablePlaybackRemuxing)
			}
		}
		sources = allowed
	}
	return sources
}

// playbackSources is GetPlaybackMediaSources (no dynamic providers here):
// static sources sorted, placeholders removed.
func playbackSources(it *library.Item, user *jf.User) []*model.MediaSourceInfo {
	sources := SourcesFor(it, user)
	sort.SliceStable(sources, func(i, j int) bool {
		a, b := sources[i], sources[j]
		av := a.VideoType != nil && *a.VideoType == model.VideoTypeVideoFile
		bv := b.VideoType != nil && *b.VideoType == model.VideoTypeVideoFile
		if av != bv {
			return av
		}
		a3, b3 := a.Video3DFormat != nil, b.Video3DFormat != nil
		if a3 != b3 {
			return !a3
		}
		return widthOf(a) > widthOf(b)
	})
	out := sources[:0]
	for _, s := range sources {
		if s.Type != model.SourceTypePlaceholder {
			out = append(out, s)
		}
	}
	return out
}

func strOr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// normalizeLanguages is MediaSourceManager.NormalizeLanguage.
func normalizeLanguages(lang string) []string {
	if lang == "" {
		return nil
	}
	if strings.Contains(lang, "-") {
		return []string{lang}
	}
	if names := model.LanguageThreeLetterNames(lang); names != nil {
		return names
	}
	return []string{lang}
}

func setDefaultAudioAndSubtitleStreamIndices(it *library.Item, s *model.MediaSourceInfo, u *jf.User, batch *library.MediaBatch) {
	switch it.MediaType {
	case "Video", "":
		var ua, us *int
		if d, ok := batch.UserData(u.ID, it); ok {
			ua, us = d.AudioStreamIndex, d.SubtitleStreamIndex
		} else {
			ua, us = userStreamSelection(u.ID, it)
		}
		allow := true // EnableRememberingTrackSelections
		setDefaultAudioStreamIndex(s, ua, u, allow)
		setDefaultSubtitleStreamIndex(s, us, u, allow)
	case "Audio":
		for _, st := range s.MediaStreams {
			if st.Type == model.StreamAudio {
				s.DefaultAudioStreamIndex = model.IntPtr(st.Index)
				break
			}
		}
	}
}

func setDefaultAudioStreamIndex(s *model.MediaSourceInfo, remembered *int, u *jf.User, allow bool) {
	if remembered != nil && u.Configuration.RememberAudioSelections && allow {
		for _, st := range s.MediaStreams {
			if st.Type == model.StreamAudio && st.Index == *remembered {
				s.DefaultAudioStreamIndex = model.IntPtr(*remembered)
				s.DefaultAudioIndexSource = model.AudioIndexUser
				return
			}
		}
	}
	pref := normalizeLanguages(strOr(u.Configuration.AudioLanguagePreference))
	s.DefaultAudioStreamIndex = DefaultAudioStreamIndex(s.MediaStreams, pref, u.Configuration.PlayDefaultAudioTrack)
	if u.Configuration.PlayDefaultAudioTrack {
		s.DefaultAudioIndexSource |= model.AudioIndexDefault
	}
	if len(pref) > 0 {
		s.DefaultAudioIndexSource |= model.AudioIndexLanguage
	}
}

func setDefaultSubtitleStreamIndex(s *model.MediaSourceInfo, remembered *int, u *jf.User, allow bool) {
	mode := u.Configuration.SubtitleMode
	if remembered != nil && u.Configuration.RememberSubtitleSelections && mode != "None" && mode != "OnlyForced" && allow {
		idx := *remembered
		ok := idx == -1
		for _, st := range s.MediaStreams {
			if st.Type == model.StreamSubtitle && st.Index == idx {
				ok = true
			}
		}
		if ok {
			s.DefaultSubtitleStreamIndex = model.IntPtr(idx)
			return
		}
	}
	pref := normalizeLanguages(strOr(u.Configuration.SubtitleLanguagePreference))
	audioLang := ""
	if s.DefaultAudioStreamIndex != nil {
		for _, st := range s.MediaStreams {
			if st.Type == model.StreamAudio && st.Index == *s.DefaultAudioStreamIndex {
				audioLang = st.Language
				break
			}
		}
	}
	s.DefaultSubtitleStreamIndex = DefaultSubtitleStreamIndex(s.MediaStreams, pref, mode, audioLang)
	SetSubtitleStreamScores(s.MediaStreams, pref, mode, audioLang)
}

// ---- MediaStreamSelector ----

func streamScore(s *model.MediaStream, prefs []string) int {
	idx := -1
	for i, p := range prefs {
		if strings.EqualFold(p, s.Language) {
			idx = i
			break
		}
	}
	score := 1
	if idx != -1 {
		score = 101 - idx
	}
	b := func(v bool) int {
		if v {
			return 2
		}
		return 1
	}
	score = score*10 + b(s.IsForced)
	score = score*10 + b(s.IsDefault)
	score = score*10 + b(s.SupportsExternalStream)
	score = score*10 + b(s.IsTextSubtitleStream())
	score = score*10 + b(s.IsExternal)
	return score
}

func sortedStreams(streams []*model.MediaStream, t model.MediaStreamType, prefs []string) []*model.MediaStream {
	var out []*model.MediaStream
	for _, s := range streams {
		if s.Type == t {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return streamScore(out[i], prefs) > streamScore(out[j], prefs) })
	return out
}

// DefaultAudioStreamIndex is MediaStreamSelector.GetDefaultAudioStreamIndex.
func DefaultAudioStreamIndex(streams []*model.MediaStream, prefs []string, preferDefault bool) *int {
	sorted := sortedStreams(streams, model.StreamAudio, prefs)
	if preferDefault {
		for _, s := range sorted {
			if s.IsDefault {
				return model.IntPtr(s.Index)
			}
		}
	}
	if len(sorted) > 0 {
		return model.IntPtr(sorted[0].Index)
	}
	return nil
}

func matchesPreferred(lang string, prefs []string) bool {
	if len(prefs) == 0 {
		return true
	}
	for _, p := range prefs {
		if strings.EqualFold(p, lang) {
			return true
		}
	}
	return false
}

func isLanguageUndefined(l string) bool {
	switch strings.ToLower(l) {
	case "", "und", "unknown", "undetermined", "mul", "zxx":
		return true
	}
	return false
}

func onlyForced(sorted []*model.MediaStream, prefs []string) []*model.MediaStream {
	var out []*model.MediaStream
	for _, s := range sorted {
		if s.IsForced && (matchesPreferred(s.Language, prefs) || isLanguageUndefined(s.Language)) {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := matchesPreferred(out[i].Language, prefs), matchesPreferred(out[j].Language, prefs)
		if a != b {
			return a
		}
		return isLanguageUndefined(out[i].Language) && !isLanguageUndefined(out[j].Language)
	})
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

// DefaultSubtitleStreamIndex is MediaStreamSelector.GetDefaultSubtitleStreamIndex.
func DefaultSubtitleStreamIndex(streams []*model.MediaStream, prefs []string, mode, audioLang string) *int {
	if mode == "None" {
		return nil
	}
	var subs []*model.MediaStream
	for _, s := range streams {
		if s.Type == model.StreamSubtitle {
			subs = append(subs, s)
		}
	}
	key := func(s *model.MediaStream) [6]bool {
		return [6]bool{s.IsExternal, s.IsDefault, !s.IsForced && matchesPreferred(s.Language, prefs),
			s.IsForced && matchesPreferred(s.Language, prefs), s.IsForced && isLanguageUndefined(s.Language), s.IsForced}
	}
	sort.SliceStable(subs, func(i, j int) bool {
		a, b := key(subs[i]), key(subs[j])
		for k := range a {
			if a[k] != b[k] {
				return a[k]
			}
		}
		return false
	})
	var pick *model.MediaStream
	first := func(list []*model.MediaStream, f func(*model.MediaStream) bool) *model.MediaStream {
		for _, s := range list {
			if f(s) {
				return s
			}
		}
		return nil
	}
	switch mode {
	case "Default", "":
		pick = first(subs, func(s *model.MediaStream) bool { return s.IsExternal || s.IsDefault || s.IsForced })
	case "Smart":
		if !containsFold(prefs, audioLang) {
			pick = first(subs, func(s *model.MediaStream) bool { return matchesPreferred(s.Language, prefs) })
		} else if f := onlyForced(subs, prefs); len(f) > 0 {
			pick = f[0]
		}
	case "Always":
		pick = first(subs, func(s *model.MediaStream) bool { return !s.IsForced && matchesPreferred(s.Language, prefs) })
		if pick == nil {
			if f := onlyForced(subs, prefs); len(f) > 0 {
				pick = f[0]
			}
		}
	case "OnlyForced":
		if f := onlyForced(subs, prefs); len(f) > 0 {
			pick = f[0]
		}
	}
	if pick == nil {
		return nil
	}
	return model.IntPtr(pick.Index)
}

// SetSubtitleStreamScores is MediaStreamSelector.SetSubtitleStreamScores.
func SetSubtitleStreamScores(streams []*model.MediaStream, prefs []string, mode, audioLang string) {
	if mode == "None" {
		return
	}
	sorted := sortedStreams(streams, model.StreamSubtitle, prefs)
	var filtered []*model.MediaStream
	switch mode {
	case "Default", "":
		for _, s := range sorted {
			if s.IsExternal || s.IsDefault || s.IsForced {
				filtered = append(filtered, s)
			}
		}
	case "Smart":
		if !containsFold(prefs, audioLang) {
			for _, s := range sorted {
				if matchesPreferred(s.Language, prefs) {
					filtered = append(filtered, s)
				}
			}
		} else {
			filtered = onlyForced(sorted, prefs)
		}
	case "Always":
		for _, s := range sorted {
			if !s.IsForced && matchesPreferred(s.Language, prefs) {
				filtered = append(filtered, s)
			}
		}
	case "OnlyForced":
		filtered = onlyForced(sorted, prefs)
	}
	for _, s := range filtered {
		s.Score = model.IntPtr(streamScore(s, prefs))
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [24]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
