// Port of Jellyfin.Api/Controllers/MediaInfoController.cs and
// Jellyfin.Api/Helpers/MediaInfoHelper.cs.
package media

import (
	"crypto/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/media/dlna"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	jf.Route("GET", "/Items/{itemId}/PlaybackInfo", jf.Authenticated, getPlaybackInfo)
	jf.Route("POST", "/Items/{itemId}/PlaybackInfo", jf.Authenticated, postPlaybackInfo)
	jf.Route("POST", "/LiveStreams/Open", jf.Authenticated, openLiveStream)
	jf.Route("POST", "/LiveStreams/Close", jf.Authenticated, closeLiveStream)
	jf.Route("GET", "/Playback/BitrateTest", jf.Authenticated, bitrateTest)
}

// transcoder answers ITranscoderSupport for PlaybackInfo (replaceable in tests).
var transcoder dlna.TranscoderSupport = dlna.HostEncoder{}

// loadItemFor loads an item the user may see (LibraryManager.GetItemById(id,
// user) with IsVisibleStandalone). A nil user skips the check (API keys).
func loadItemFor(id string, u *jf.User) (*library.Item, error) {
	fid := jf.FormatID(id)
	if fid == "" {
		return nil, jf.NotFound("Item not found")
	}
	it, err := getItem(fid)
	if err != nil {
		return nil, err
	}
	if it == nil || !isVisibleStandalone(it, u) {
		return nil, jf.NotFound("Item not found")
	}
	return it, nil
}

// isVisibleStandalone is replaceable in unit tests that stub the store.
var isVisibleStandalone = library.IsVisibleStandalone

// loadItemForCaller is loadItemFor for the request's own user (the routes
// whose upstream handlers resolve the user from the token).
func loadItemForCaller(c *jf.Ctx, id string) (*library.Item, error) {
	u, err := jf.CurrentUser(c)
	if err != nil {
		return nil, err
	}
	return loadItemFor(id, u)
}

func uidOf(u *jf.User) string {
	if u == nil {
		return ""
	}
	return u.ID
}

func queryIntPtr(c *jf.Ctx, name string) *int {
	if v := c.Query(name); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return &n
		}
	}
	return nil
}

func queryInt64Ptr(c *jf.Ctx, name string) *int64 {
	if v := c.Query(name); v != "" {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return &n
		}
	}
	return nil
}

func newPlaySessionID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	const hex = "0123456789abcdef"
	out := make([]byte, 32)
	for i, v := range b {
		out[2*i], out[2*i+1] = hex[v>>4], hex[v&15]
	}
	return string(out)
}

// getPlaybackInfoInternal is MediaInfoHelper.GetPlaybackInfo.
func getPlaybackInfoInternal(it *library.Item, u *jf.User, mediaSourceID, liveStreamID string) *model.PlaybackInfoResponse {
	res := &model.PlaybackInfoResponse{MediaSources: []*model.MediaSourceInfo{}}
	var sources []*model.MediaSourceInfo
	if strings.TrimSpace(liveStreamID) == "" {
		for _, s := range playbackSources(it, u) {
			if strings.TrimSpace(mediaSourceID) == "" || strings.EqualFold(s.Id, mediaSourceID) {
				sources = append(sources, s)
			}
		}
	} else if s := liveStreamSource(liveStreamID, it.ID); s != nil {
		sources = []*model.MediaSourceInfo{s}
	}
	if len(sources) == 0 {
		code := model.ErrorNoCompatibleStream
		res.ErrorCode = &code
		return res
	}
	for _, s := range sources {
		res.MediaSources = append(res.MediaSources, s.Clone())
	}
	res.PlaySessionId = newPlaySessionID()
	recordPlaySession(res.PlaySessionId, it.ID, uidOf(u))
	return res
}

func getPlaybackInfo(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := jf.UserFor(c, c.Query("userId"))
	if err != nil {
		return nil, err
	}
	it, err := loadItemFor(c.Param("itemId"), u)
	if err != nil {
		return nil, err
	}
	return jf.JSON(getPlaybackInfoInternal(it, u, "", ""))
}

// profileFromCapabilities is DeviceManager.GetCapabilities(deviceId).DeviceProfile.
func profileFromCapabilities(deviceID string) *model.DeviceProfile {
	if deviceID == "" {
		return nil
	}
	sessions, err := jf.ListSessions()
	if err != nil {
		return nil
	}
	for _, s := range sessions {
		if s.DeviceID == deviceID && s.Capabilities != nil && len(s.Capabilities.DeviceProfile) > 0 && string(s.Capabilities.DeviceProfile) != "null" {
			var p model.DeviceProfile
			if jf.UnmarshalBody(s.Capabilities.DeviceProfile, &p) == nil {
				return &p
			}
		}
	}
	return nil
}

func deviceIDOf(c *jf.Ctx) string {
	if c.Auth != nil {
		return c.Auth.DeviceID
	}
	return ""
}

func tokenOf(c *jf.Ctx) string {
	if c.Auth != nil {
		return c.Auth.Token
	}
	return ""
}

func firstInt(a, b *int) *int {
	if a != nil {
		return a
	}
	return b
}

func firstBool(a, b *bool, def bool) bool {
	if a != nil {
		return *a
	}
	if b != nil {
		return *b
	}
	return def
}

func postPlaybackInfo(c *jf.Ctx) (*wasmserver.Response, error) {
	var dto model.PlaybackInfoDto
	if data, _ := c.Req.Bytes(); len(strings.TrimSpace(string(data))) > 0 {
		if err := jf.UnmarshalBody(data, &dto); err != nil {
			return nil, jf.BadRequest("invalid JSON: " + err.Error())
		}
	}
	profile := dto.DeviceProfile
	if profile == nil {
		profile = profileFromCapabilities(deviceIDOf(c))
	}
	userID := c.Query("userId")
	if userID == "" {
		userID = dto.UserId
	}
	u, err := jf.UserFor(c, userID)
	if err != nil {
		return nil, err
	}
	maxStreaming := firstInt(queryIntPtr(c, "maxStreamingBitrate"), dto.MaxStreamingBitrate)
	startTicks := queryInt64Ptr(c, "startTimeTicks")
	if startTicks == nil {
		startTicks = dto.StartTimeTicks
	}
	audioIdx := firstInt(queryIntPtr(c, "audioStreamIndex"), dto.AudioStreamIndex)
	subIdx := firstInt(queryIntPtr(c, "subtitleStreamIndex"), dto.SubtitleStreamIndex)
	maxCh := firstInt(queryIntPtr(c, "maxAudioChannels"), dto.MaxAudioChannels)
	mediaSourceID := c.Query("mediaSourceId")
	if mediaSourceID == "" {
		mediaSourceID = dto.MediaSourceId
	}
	liveStreamID := c.Query("liveStreamId")
	if liveStreamID == "" {
		liveStreamID = dto.LiveStreamId
	}
	enableDirectPlay := firstBool(c.QueryBool("enableDirectPlay"), dto.EnableDirectPlay, true)
	enableDirectStream := firstBool(c.QueryBool("enableDirectStream"), dto.EnableDirectStream, true)
	enableTranscoding := firstBool(c.QueryBool("enableTranscoding"), dto.EnableTranscoding, true)
	allowVideoCopy := firstBool(c.QueryBool("allowVideoStreamCopy"), dto.AllowVideoStreamCopy, true)
	allowAudioCopy := firstBool(c.QueryBool("allowAudioStreamCopy"), dto.AllowAudioStreamCopy, true)
	burnIn := dto.AlwaysBurnInSubtitleWhenTranscoding != nil && *dto.AlwaysBurnInSubtitleWhenTranscoding

	it, err := loadItemFor(c.Param("itemId"), u)
	if err != nil {
		return nil, err
	}
	info := getPlaybackInfoInternal(it, u, mediaSourceID, liveStreamID)
	if info.ErrorCode != nil {
		return jf.JSON(info)
	}
	if profile != nil {
		var start int64
		if startTicks != nil {
			start = *startTicks
		}
		mb := maxStreaming
		if mb == nil {
			mb = profile.MaxStreamingBitrate
		}
		// Track indexes are scoped to one source. With a single source there
		// is no ambiguity when a client supplies indexes without its ID.
		if mediaSourceID == "" && len(info.MediaSources) == 1 && (audioIdx != nil || subIdx != nil) {
			mediaSourceID = info.MediaSources[0].Id
		}
		for _, ms := range info.MediaSources {
			setDeviceSpecificData(c, it, ms, profile, u, mb, start, mediaSourceID, audioIdx, subIdx, maxCh,
				info.PlaySessionId, enableDirectPlay, enableDirectStream, enableTranscoding, allowVideoCopy, allowAudioCopy, burnIn)
		}
		sortPlaybackSources(info, maxStreaming)
	}
	return jf.JSON(info)
}

// deviceSpecificOptions bundles SetDeviceSpecificData's arguments.
func setDeviceSpecificData(c *jf.Ctx, it *library.Item, ms *model.MediaSourceInfo, profile *model.DeviceProfile, u *jf.User,
	maxBitrate *int, startTicks int64, mediaSourceID string, audioIdx, subIdx, maxCh *int, playSessionID string,
	enableDirectPlay, enableDirectStream, enableTranscoding, allowVideoCopy, allowAudioCopy, burnIn bool) {
	if it.Kind == model.KindLiveTvChannel {
		ms.SupportsDirectPlay = enableDirectPlay
		return
	}
	sb := dlna.NewStreamBuilder(transcoder)
	o := dlna.NewMediaOptions()
	o.MediaSources = []*model.MediaSourceInfo{ms}
	o.Context = model.ContextStreaming
	o.DeviceID = deviceIDOf(c)
	o.ItemID = it.ID
	o.Profile = profile
	o.MaxAudioChannels = maxCh
	o.AllowAudioStreamCopy = allowAudioCopy
	o.AllowVideoStreamCopy = allowVideoCopy
	o.AlwaysBurnInSubtitleWhenTranscoding = burnIn
	if strings.EqualFold(mediaSourceID, ms.Id) {
		o.MediaSourceID = mediaSourceID
		o.AudioStreamIndex = audioIdx
		o.SubtitleStreamIndex = subIdx
	}
	if !enableDirectPlay {
		ms.SupportsDirectPlay = false
	}
	if !enableDirectStream || !allowVideoCopy {
		ms.SupportsDirectStream = false
	}
	if !enableTranscoding {
		ms.SupportsTranscoding = false
	}
	o.MaxBitrate = remoteCappedBitrate(c, maxBitrate, u)
	// direct-stream http streaming is currently broken (upstream)
	o.EnableDirectStream = false

	isAudio := it.MediaType == "Audio"
	var si *dlna.StreamInfo
	if isAudio {
		si = sb.GetOptimalAudioStream(o)
	} else {
		si = sb.GetOptimalVideoStream(o)
	}
	has := func(p string) bool { return u == nil || u.HasPermission(p) }
	if si != nil {
		si.PlaySessionID = playSessionID
		si.StartPositionTicks = startTicks
		ms.SupportsDirectPlay = si.PlayMethod == model.PlayDirectPlay
		ms.SupportsDirectStream = si.PlayMethod == model.PlayDirectPlay
		hasProfile := false
		for _, tp := range profile.TranscodingProfiles {
			if tp.Type == si.MediaType && tp.Context == o.Context {
				hasProfile = true
			}
		}
		ms.SupportsTranscoding = si.PlayMethod == model.PlayDirectStream || ms.TranscodingContainerSet || hasProfile
		if isAudio {
			if !has(jf.PermEnableAudioPlaybackTranscoding) {
				ms.SupportsTranscoding = false
			}
		} else if isVideoItem(it) {
			if !has(jf.PermEnableAudioPlaybackTranscoding) && !has(jf.PermEnableVideoPlaybackTranscoding) && !has(jf.PermEnablePlaybackRemuxing) {
				ms.SupportsTranscoding = false
			}
		}
		token := tokenOf(c)
		if ms.IsRemote && u != nil && u.HasPermission(jf.PermForceRemoteSourceTranscoding) {
			ms.SupportsDirectPlay = false
			ms.SupportsDirectStream = false
			ms.TranscodingUrl = si.ToURL("", token, "&allowVideoStreamCopy=false&allowAudioStreamCopy=false")
			ms.SetTranscodingContainer(si.Container)
			ms.TranscodingSubProtocol = si.SubProtocol
			if si.AlwaysBurnInSubtitleWhenTranscoding {
				ms.TranscodingUrl += "&alwaysBurnInSubtitleWhenTranscoding=true"
			}
		} else if !ms.SupportsDirectPlay && (ms.SupportsTranscoding || ms.SupportsDirectStream) {
			si.PlayMethod = model.PlayTranscode
			ms.TranscodingUrl = si.ToURL("", token, "")
			if !allowVideoCopy {
				ms.TranscodingUrl += "&allowVideoStreamCopy=false"
			}
			if !allowAudioCopy {
				ms.TranscodingUrl += "&allowAudioStreamCopy=false"
			}
			if si.AlwaysBurnInSubtitleWhenTranscoding {
				ms.TranscodingUrl += "&alwaysBurnInSubtitleWhenTranscoding=true"
			}
		}
		setDeviceSpecificSubtitleInfo(si, ms, token)
		ms.DefaultAudioStreamIndex = si.AudioStreamIndex
	}
	for _, a := range ms.MediaAttachments {
		a.DeliveryUrl = "/Videos/" + jf.DashedID(it.ID) + "/" + ms.Id + "/Attachments/" + strconv.Itoa(a.Index)
	}
}

func setDeviceSpecificSubtitleInfo(si *dlna.StreamInfo, ms *model.MediaSourceInfo, token string) {
	profiles := si.GetSubtitleProfiles(transcoder, false, false, "-", token)
	ms.DefaultSubtitleStreamIndex = si.SubtitleStreamIndex
	ms.TranscodeReasons = si.TranscodeReasons
	for _, p := range profiles {
		for _, st := range ms.MediaStreams {
			if st.Type == model.StreamSubtitle && st.Index == p.Index {
				dm := p.DeliveryMethod
				st.DeliveryMethod = &dm
				if dm == model.SubtitleExternal {
					st.DeliveryUrl = strings.TrimLeft(p.URL, "-")
					st.IsExternalUrl = model.BoolPtr(p.IsExternalURL)
				}
			}
		}
	}
}

// remoteCappedBitrate is MediaInfoHelper.GetMaxBitrate.
func remoteCappedBitrate(c *jf.Ctx, client *int, u *jf.User) *int {
	limit := 0
	if u != nil {
		limit = u.Policy.RemoteClientBitrateLimit
	}
	if limit <= 0 {
		limit = jf.ServerConfig().RemoteClientBitrateLimit
	}
	if limit > 0 && !jf.IsLocalAddress(c.Req.RemoteAddr) {
		v := limit
		if client != nil && *client < v {
			v = *client
		}
		return &v
	}
	return client
}

// sortPlaybackSources is MediaInfoHelper.SortMediaSources.
func sortPlaybackSources(info *model.PlaybackInfoResponse, maxBitrate *int) {
	type k struct {
		m    *model.MediaSourceInfo
		keys [4]int
		i    int
	}
	ks := make([]k, len(info.MediaSources))
	for i, m := range info.MediaSources {
		var key [4]int
		if !(m.SupportsDirectPlay && m.Protocol == model.ProtocolFile) {
			key[0] = 1
		}
		if !(m.SupportsDirectPlay || m.SupportsDirectStream) {
			key[1] = 1
		}
		if m.Protocol != model.ProtocolFile {
			key[2] = 1
		}
		key[3] = 1
		if maxBitrate != nil && m.Bitrate != nil {
			if *m.Bitrate <= *maxBitrate {
				key[3] = 0
			} else {
				key[3] = 2
			}
		}
		ks[i] = k{m, key, i}
	}
	sort.SliceStable(ks, func(a, b int) bool {
		for n := 0; n < 4; n++ {
			if ks[a].keys[n] != ks[b].keys[n] {
				return ks[a].keys[n] < ks[b].keys[n]
			}
		}
		return ks[a].i < ks[b].i
	})
	for i := range ks {
		info.MediaSources[i] = ks[i].m
	}
}

// ---- live streams (static sources only) ----

// liveStreams maps an opened live stream id to its source (in memory: only
// static file sources exist, so "opening" is bookkeeping). It is bounded:
// at most maxLiveStreams entries, each forgotten liveStreamTTL after its
// last use, the oldest dropped first.
var liveStreams = map[string]*liveStream{}

type liveStream struct {
	source   *model.MediaSourceInfo
	itemID   string
	lastUsed time.Time
}

const (
	maxLiveStreams = 64
	liveStreamTTL  = 6 * time.Hour
)

// liveStreamSource returns an open live stream's source when it was
// opened for itemID.
func liveStreamSource(id, itemID string) *model.MediaSourceInfo {
	if s, ok := liveStreams[id]; ok && s.itemID == itemID {
		if time.Since(s.lastUsed) > liveStreamTTL {
			delete(liveStreams, id)
			return nil
		}
		s.lastUsed = time.Now()
		return s.source.Clone()
	}
	return nil
}

func addLiveStream(id, itemID string, src *model.MediaSourceInfo) {
	now := time.Now()
	for k, s := range liveStreams {
		if now.Sub(s.lastUsed) > liveStreamTTL {
			delete(liveStreams, k)
		}
	}
	for len(liveStreams) >= maxLiveStreams {
		oldest := ""
		for k, s := range liveStreams {
			if oldest == "" || s.lastUsed.Before(liveStreams[oldest].lastUsed) {
				oldest = k
			}
		}
		delete(liveStreams, oldest)
	}
	liveStreams[id] = &liveStream{source: src, itemID: itemID, lastUsed: now}
}

func openLiveStream(c *jf.Ctx) (*wasmserver.Response, error) {
	var dto model.OpenLiveStreamDto
	if data, _ := c.Req.Bytes(); len(strings.TrimSpace(string(data))) > 0 {
		if err := jf.UnmarshalBody(data, &dto); err != nil {
			return nil, jf.BadRequest("invalid JSON: " + err.Error())
		}
	}
	userID := c.Query("userId")
	if userID == "" {
		userID = dto.UserId
	}
	u, err := jf.UserFor(c, userID)
	if err != nil {
		return nil, err
	}
	itemID := c.Query("itemId")
	if itemID == "" {
		itemID = dto.ItemId
	}
	openToken := c.Query("openToken")
	if openToken == "" {
		openToken = dto.OpenToken
	}
	it, err := loadItemFor(itemID, u)
	if err != nil {
		return nil, err
	}
	var src *model.MediaSourceInfo
	for _, s := range playbackSources(it, u) {
		if openToken == "" || s.OpenToken == openToken || s.Id == openToken {
			src = s
			break
		}
	}
	if src == nil {
		return nil, jf.NotFound("Media source not found")
	}
	src.LiveStreamId = newPlaySessionID()
	addLiveStream(src.LiveStreamId, it.ID, src.Clone())
	profile := dto.DeviceProfile
	if profile == nil {
		profile = profileFromCapabilities(deviceIDOf(c))
	}
	playSessionID := c.Query("playSessionId")
	if playSessionID == "" {
		playSessionID = dto.PlaySessionId
	}
	if profile != nil {
		var start int64
		if s := queryInt64Ptr(c, "startTimeTicks"); s != nil {
			start = *s
		} else if dto.StartTimeTicks != nil {
			start = *dto.StartTimeTicks
		}
		burn := firstBool(c.QueryBool("alwaysBurnInSubtitleWhenTranscoding"), dto.AlwaysBurnInSubtitleWhenTranscoding, false)
		setDeviceSpecificData(c, it, src, profile, u, firstInt(queryIntPtr(c, "maxStreamingBitrate"), dto.MaxStreamingBitrate), start, src.Id,
			firstInt(queryIntPtr(c, "audioStreamIndex"), dto.AudioStreamIndex), firstInt(queryIntPtr(c, "subtitleStreamIndex"), dto.SubtitleStreamIndex),
			firstInt(queryIntPtr(c, "maxAudioChannels"), dto.MaxAudioChannels), playSessionID,
			firstBool(c.QueryBool("enableDirectPlay"), dto.EnableDirectPlay, true), firstBool(c.QueryBool("enableDirectStream"), dto.EnableDirectStream, true),
			true, true, true, burn)
		src.Container = dlna.NormalizeMediaSourceFormatIntoSingleContainer(src.Container, profile, model.DlnaVideo, nil)
	} else if src.TranscodingUrl != "" {
		src.TranscodingUrl += "&LiveStreamId=" + src.LiveStreamId
	}
	return jf.JSON(model.LiveStreamResponse{MediaSource: src})
}

func closeLiveStream(c *jf.Ctx) (*wasmserver.Response, error) {
	id := c.Query("liveStreamId")
	if id == "" {
		return nil, jf.BadRequest("liveStreamId is required")
	}
	delete(liveStreams, id)
	return jf.NoContent()
}

// ---- bitrate test ----

// bitrateTestMax is the largest payload sent inline (the response body
// travels base64 through the sandbox); larger requests are served from a
// cached deterministic blob streamed by the host.
const bitrateTestMax = 10 * 1024 * 1024

func bitrateTest(c *jf.Ctx) (*wasmserver.Response, error) {
	size := 102400
	if v := c.Query("size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100_000_000 {
			return nil, jf.BadRequest("The requested size must be greater than or equal to 1 and less than or equal to 100000000")
		}
		size = n
	}
	if size <= bitrateTestMax {
		buf := make([]byte, size)
		_, _ = rand.Read(buf)
		return wasmserver.Binary(http.StatusOK, buf, "application/octet-stream"), nil
	}
	key, err := bitrateBlob(size)
	if err != nil {
		return nil, err
	}
	return &wasmserver.Response{Status: http.StatusOK, Blob: &wasmserver.BlobBody{Key: key, ContentType: "application/octet-stream"}}, nil
}

// bitrateBlob returns the one random bitrate-test blob (built once).
// Blobs.Put passes the whole value through the sandbox, so it is 16 MiB:
// requests above the inline limit receive those 16 MiB (documented limit;
// jellyfin-web asks for at most 3 MB). Earlier versions kept one blob per
// requested size, which let a client fill the blob quota.
func bitrateBlob(size int) (string, error) {
	const maxBlob = 16 * 1024 * 1024
	key := blobKey("media/bitratetest/random-16MiB")
	if b, n, err := wasmserver.Blobs.Read(key, 0, 1); err == nil && len(b) > 0 && n == maxBlob {
		return key, nil
	}
	buf := make([]byte, maxBlob)
	_, _ = rand.Read(buf)
	if _, err := wasmserver.Blobs.Put(key, buf, "application/octet-stream"); err != nil {
		return "", err
	}
	return key, nil
}
