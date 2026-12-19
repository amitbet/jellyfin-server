// Port of Jellyfin.Api/Controllers/PlaystateController.cs and the
// playback parts of Emby.Server.Implementations/Session/SessionManager.cs
// (OnPlaybackStart / OnPlaybackProgress / OnPlaybackStopped,
// UpdateNowPlayingItem, UpdatePlaybackSettings, GetItemInfo) plus
// BaseItem.MarkPlayed / Folder.MarkPlayed.
package library

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/api"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// PlaybackStoppedHook passes the device and item for clients that omit
// the play session ID in their stop report.
var PlaybackStoppedHook = func(deviceID, playSessionID, itemID string) {}

// PlaybackStartedHook allows an explicit replay to reuse a session ID.
var PlaybackStartedHook = func(playSessionID string) {}

// PlaybackPingHook is TranscodeManager.PingTranscodingJob (media sets it).
var PlaybackPingHook = func(playSessionID string) {}

func init() {
	route("POST", "/UserPlayedItems/{itemId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return markPlayed(c, true) })
	route("POST", "/Users/{userId}/PlayedItems/{itemId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return markPlayed(c, true) })
	route("DELETE", "/UserPlayedItems/{itemId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return markPlayed(c, false) })
	route("DELETE", "/Users/{userId}/PlayedItems/{itemId}", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return markPlayed(c, false) })
	route("POST", "/Sessions/Playing", jf.Authenticated, reportPlaybackStart)
	route("POST", "/Sessions/Playing/Progress", jf.Authenticated, reportPlaybackProgress)
	route("POST", "/Sessions/Playing/Ping", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		PlaybackPingHook(c.Query("playSessionId"))
		return noContent()
	})
	route("POST", "/Sessions/Playing/Stopped", jf.Authenticated, reportPlaybackStopped)
	for _, prefix := range []string{"", "/Users/{userId}"} {
		route("POST", prefix+"/PlayingItems/{itemId}", jf.Authenticated, legacyPlaybackStart)
		route("POST", prefix+"/PlayingItems/{itemId}/Progress", jf.Authenticated, legacyPlaybackProgress)
		route("DELETE", prefix+"/PlayingItems/{itemId}", jf.Authenticated, legacyPlaybackStopped)
	}

	api.TranslateItemsForPlayback = TranslateItemsForPlayback
	api.NowViewingItem = func(itemID string, u *jf.User) ([]byte, error) {
		it, err := GetItem(itemID)
		if err != nil || it == nil {
			return nil, err
		}
		dto, err := ToDto(it, itemInfoDtoOptions(), u)
		if err != nil {
			return nil, err
		}
		return json.Marshal(dto)
	}
}

// PlaybackProgressInfo is MediaBrowser.Model.Session.PlaybackProgressInfo
// (PlaybackStartInfo / PlaybackStopInfo share the fields used here).
type PlaybackProgressInfo struct {
	CanSeek                bool            `json:"CanSeek"`
	Item                   json.RawMessage `json:"Item"`
	ItemId                 string          `json:"ItemId"`
	SessionId              string          `json:"SessionId"`
	MediaSourceId          string          `json:"MediaSourceId"`
	AudioStreamIndex       *int            `json:"AudioStreamIndex"`
	SubtitleStreamIndex    *int            `json:"SubtitleStreamIndex"`
	IsPaused               bool            `json:"IsPaused"`
	IsMuted                bool            `json:"IsMuted"`
	PositionTicks          *int64          `json:"PositionTicks"`
	PlaybackStartTimeTicks *int64          `json:"PlaybackStartTimeTicks"`
	VolumeLevel            *int            `json:"VolumeLevel"`
	Brightness             *int            `json:"Brightness"`
	AspectRatio            string          `json:"AspectRatio"`
	PlayMethod             string          `json:"PlayMethod"`
	LiveStreamId           string          `json:"LiveStreamId"`
	PlaySessionId          string          `json:"PlaySessionId"`
	RepeatMode             string          `json:"RepeatMode"`
	PlaybackOrder          string          `json:"PlaybackOrder"`
	NowPlayingQueue        json.RawMessage `json:"NowPlayingQueue"`
	PlaylistItemId         string          `json:"PlaylistItemId"`
	Failed                 bool            `json:"Failed"`
	NextMediaType          string          `json:"NextMediaType"`
}

// itemInfoDtoOptions is SessionManager._itemInfoDtoOptions.
func itemInfoDtoOptions() model.DtoOptions {
	opts := model.NewDtoOptions(true)
	removed := map[string]bool{"CanDelete": true, "CanDownload": true, "ChildCount": true, "CustomRating": true, "DateLastMediaAdded": true,
		"DateLastRefreshed": true, "DateLastSaved": true, "DisplayPreferencesId": true, "Etag": true, "ItemCounts": true, "MediaSourceCount": true,
		"MediaStreams": true, "MediaSources": true, "People": true, "PlayAccess": true, "ProductionLocations": true, "RecursiveItemCount": true,
		"RemoteTrailers": true, "SeasonUserData": true, "Settings": true, "SortName": true, "Tags": true, "ExtraIds": true}
	var fields []string
	for _, f := range opts.Fields {
		if !removed[f] {
			fields = append(fields, f)
		}
	}
	opts.Fields = fields
	return opts
}

func sessionUsers(s *jf.Session) []*jf.User {
	var out []*jf.User
	ids := []string{s.UserID}
	for _, a := range s.AdditionalUsers {
		ids = append(ids, a.UserID)
	}
	for _, id := range ids {
		if IsEmptyID(id) {
			continue
		}
		if u, _ := jf.GetUser(id); u != nil {
			out = append(out, u)
		}
	}
	return out
}

// updateNowPlaying is SessionManager.UpdateNowPlayingItem + the play
// state copy.
func updateNowPlaying(s *jf.Session, info *PlaybackProgressInfo, item *Item, checkIn bool) {
	if info.MediaSourceId == "" {
		info.MediaSourceId = info.ItemId
	}
	if info.ItemId != "" && len(info.Item) == 0 && item != nil {
		var current struct{ Id string }
		if len(s.NowPlayingItem) > 0 {
			_ = json.Unmarshal(s.NowPlayingItem, &current)
		}
		if NormalizeID(current.Id) != item.ID {
			var u *jf.User
			if users := sessionUsers(s); len(users) > 0 {
				u = users[0]
			}
			if dto, err := ToDto(item, itemInfoDtoOptions(), u); err == nil {
				info.Item, _ = json.Marshal(dto)
			}
		} else {
			info.Item = s.NowPlayingItem
		}
	}
	s.NowPlayingItem = info.Item
	now := time.Now().UTC()
	s.LastActivityDate = now
	if checkIn {
		s.LastPlaybackCheckIn = now
	}
	if info.IsPaused && s.LastPausedDate == nil {
		s.LastPausedDate = &now
	} else if !info.IsPaused {
		s.LastPausedDate = nil
	}
	ps := &s.PlayState
	ps.MediaSourceID = strPtr(info.MediaSourceId)
	ps.CanSeek = info.CanSeek
	ps.IsPaused = info.IsPaused
	ps.IsMuted = info.IsMuted
	ps.VolumeLevel = info.VolumeLevel
	ps.AudioStreamIndex = info.AudioStreamIndex
	ps.SubtitleStreamIndex = info.SubtitleStreamIndex
	ps.PlayMethod = strPtr(info.PlayMethod)
	ps.LiveStreamID = strPtr(info.LiveStreamId)
	ps.PositionTicks = info.PositionTicks
	if info.RepeatMode != "" {
		ps.RepeatMode = info.RepeatMode
	}
	if info.PlaybackOrder != "" {
		ps.PlaybackOrder = info.PlaybackOrder
	}
	if len(info.NowPlayingQueue) > 0 {
		s.NowPlayingQueue = info.NowPlayingQueue
	}
	s.PlaylistItemID = info.PlaylistItemId
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func bindPlayback(c *jf.Ctx) (*PlaybackProgressInfo, *jf.Session, *Item, error) {
	var info PlaybackProgressInfo
	if err := c.Bind(&info); err != nil {
		return nil, nil, nil, err
	}
	info.ItemId = NormalizeID(info.ItemId)
	if info.PlayMethod == "" {
		info.PlayMethod = "DirectPlay"
	}
	s, err := jf.SessionFor(c)
	if err != nil {
		return nil, nil, nil, err
	}
	var item *Item
	if info.ItemId != "" {
		if item, err = GetItem(info.ItemId); err != nil {
			return nil, nil, nil, err
		}
	}
	return &info, s, item, nil
}

// SessionManager.GetProgressItem keeps the session on the displayed title,
// while resume position and stream selections follow the chosen version.
func progressItem(item *Item, source string) *Item {
	id := NormalizeID(source)
	if item == nil || id == "" || id == item.ID || !IsVideoKind(item.Kind) {
		return item
	}
	other, err := GetItem(id)
	if err != nil || other == nil || other.Kind != item.Kind {
		return item
	}
	root := item.ID
	if item.PrimaryVersionID != "" {
		root = item.PrimaryVersionID
	}
	if other.PrimaryVersionID == root || other.ID == root {
		return other
	}
	for _, link := range item.Data.LinkedAlternateVersions {
		if NormalizeID(link.ItemId) == id {
			return other
		}
	}
	return item
}

func playbackStart(s *jf.Session, info *PlaybackProgressInfo, item *Item) error {
	PlaybackStartedHook(info.PlaySessionId)
	updateNowPlaying(s, info, item, true)
	if info.PlayMethod != "Transcode" && s.DeviceID != "" {
		jf.ClearTranscodingInfo(s.DeviceID)
	}
	if err := jf.SaveSession(s); err != nil {
		return err
	}
	if item == nil {
		return nil
	}
	item = progressItem(item, info.MediaSourceId)
	for _, u := range sessionUsers(s) {
		d, err := GetUserData(u.ID, item)
		if err != nil {
			return err
		}
		d.PlayCount++
		d.LastPlayedDate = timeNowPtr()
		d.Played = item.SupportsPlayedStatus() && !item.SupportsPositionTicksResume()
		if err := SaveUserData(u.ID, item, d, "PlaybackStart"); err != nil {
			return err
		}
	}
	switch model.PlayMethod(info.PlayMethod) {
	case model.PlayDirectPlay, model.PlayDirectStream, model.PlayTranscode:
		wasmserver.Log("info", "Playback started", info.PlayMethod)
	}
	publishPlayback("PlaybackStart", s)
	return nil
}

// publishPlayback refreshes the Sessions subscribers (dashboard).
func publishPlayback(kind string, s *jf.Session) { jf.NotifySessions(true) }

func playbackProgress(s *jf.Session, info *PlaybackProgressInfo, item *Item) error {
	updateNowPlaying(s, info, item, true)
	if info.PlayMethod != "Transcode" && s.DeviceID != "" {
		jf.ClearTranscodingInfo(s.DeviceID)
	}
	if err := jf.SaveSession(s); err != nil {
		return err
	}
	if item == nil {
		return nil
	}
	item = progressItem(item, info.MediaSourceId)
	for _, u := range sessionUsers(s) {
		d, err := GetUserData(u.ID, item)
		if err != nil {
			return err
		}
		if info.PositionTicks != nil {
			UpdatePlayState(item, d, info.PositionTicks)
		}
		updatePlaybackSettings(u, info, d)
		if err := SaveUserData(u.ID, item, d, "PlaybackProgress"); err != nil {
			return err
		}
	}
	return nil
}

// updatePlaybackSettings is SessionManager.UpdatePlaybackSettings.
func updatePlaybackSettings(u *jf.User, info *PlaybackProgressInfo, d *UserItemData) {
	if u.Configuration.RememberAudioSelections {
		d.AudioStreamIndex = info.AudioStreamIndex
	} else {
		d.AudioStreamIndex = nil
	}
	if u.Configuration.RememberSubtitleSelections {
		d.SubtitleStreamIndex = info.SubtitleStreamIndex
	} else {
		d.SubtitleStreamIndex = nil
	}
}

func playbackStopped(s *jf.Session, info *PlaybackProgressInfo, item *Item) error {
	PlaybackStoppedHook(s.DeviceID, strings.TrimSpace(info.PlaySessionId), info.ItemId)
	if info.PositionTicks != nil && *info.PositionTicks < 0 {
		return jf.BadRequest("The PlaybackStopInfo's PositionTicks was negative.")
	}
	if len(info.NowPlayingQueue) > 0 {
		s.NowPlayingQueue = info.NowPlayingQueue
	}
	s.PlaylistItemID = info.PlaylistItemId
	// RemoveNowPlayingItem
	s.NowPlayingItem = nil
	s.PlayState = jf.NewPlayerState()
	if s.DeviceID != "" {
		jf.ClearTranscodingInfo(s.DeviceID)
	}
	if err := jf.SaveSession(s); err != nil {
		return err
	}
	if item != nil && !info.Failed {
		item = progressItem(item, info.MediaSourceId)
		for _, u := range sessionUsers(s) {
			d, err := GetUserData(u.ID, item)
			if err != nil {
				return err
			}
			if info.PositionTicks != nil {
				UpdatePlayState(item, d, info.PositionTicks)
			} else {
				d.PlayCount++
				d.Played = item.SupportsPlayedStatus()
				d.PlaybackPositionTicks = 0
			}
			if err := SaveUserData(u.ID, item, d, "PlaybackFinished"); err != nil {
				return err
			}
		}
	}
	publishPlayback("PlaybackStopped", s)
	return nil
}

func reportPlaybackStart(c *jf.Ctx) (*wasmserver.Response, error) {
	info, s, item, err := bindPlayback(c)
	if err != nil {
		return nil, err
	}
	if err := playbackStart(s, info, item); err != nil {
		return nil, err
	}
	return noContent()
}

func reportPlaybackProgress(c *jf.Ctx) (*wasmserver.Response, error) {
	info, s, item, err := bindPlayback(c)
	if err != nil {
		return nil, err
	}
	if err := playbackProgress(s, info, item); err != nil {
		return nil, err
	}
	return noContent()
}

func reportPlaybackStopped(c *jf.Ctx) (*wasmserver.Response, error) {
	info, s, item, err := bindPlayback(c)
	if err != nil {
		return nil, err
	}
	if err := playbackStopped(s, info, item); err != nil {
		return nil, err
	}
	return noContent()
}

func legacyInfo(c *jf.Ctx) (*PlaybackProgressInfo, *jf.Session, *Item, error) {
	id, err := routeID(c, "itemId")
	if err != nil {
		return nil, nil, nil, err
	}
	info := &PlaybackProgressInfo{
		ItemId: id, MediaSourceId: c.Query("mediaSourceId"), AudioStreamIndex: qInt(c, "audioStreamIndex"),
		SubtitleStreamIndex: qInt(c, "subtitleStreamIndex"), PlayMethod: c.Query("playMethod"), LiveStreamId: c.Query("liveStreamId"),
		PlaySessionId: c.Query("playSessionId"), CanSeek: qBoolDefault(c, "canSeek", false), IsPaused: qBoolDefault(c, "isPaused", false),
		IsMuted: qBoolDefault(c, "isMuted", false), VolumeLevel: qInt(c, "volumeLevel"), RepeatMode: c.Query("repeatMode"),
	}
	if p := c.Query("positionTicks"); p != "" {
		var n int64
		if _, err := fmtSscan(p, &n); err == nil {
			info.PositionTicks = &n
		}
	}
	if info.PlayMethod == "" {
		info.PlayMethod = "DirectPlay"
	}
	s, err := jf.SessionFor(c)
	if err != nil {
		return nil, nil, nil, err
	}
	item, err := GetItem(id)
	return info, s, item, err
}

func legacyPlaybackStart(c *jf.Ctx) (*wasmserver.Response, error) {
	info, s, item, err := legacyInfo(c)
	if err != nil {
		return nil, err
	}
	if err := playbackStart(s, info, item); err != nil {
		return nil, err
	}
	return noContent()
}

func legacyPlaybackProgress(c *jf.Ctx) (*wasmserver.Response, error) {
	info, s, item, err := legacyInfo(c)
	if err != nil {
		return nil, err
	}
	if err := playbackProgress(s, info, item); err != nil {
		return nil, err
	}
	return noContent()
}

func legacyPlaybackStopped(c *jf.Ctx) (*wasmserver.Response, error) {
	info, s, item, err := legacyInfo(c)
	if err != nil {
		return nil, err
	}
	if err := playbackStopped(s, info, item); err != nil {
		return nil, err
	}
	return noContent()
}

func markPlayed(c *jf.Ctx, played bool) (*wasmserver.Response, error) {
	u, it, err := userAndItem(c)
	if err != nil {
		return nil, err
	}
	date := qDate(c, "datePlayed")
	users := []*jf.User{u}
	if s, err := jf.SessionForUser(c, u.ID); err == nil && s != nil {
		for _, a := range s.AdditionalUsers {
			if au, _ := jf.GetUser(a.UserID); au != nil {
				users = append(users, au)
			}
		}
	}
	for _, usr := range users {
		if err := setPlayed(usr, it, played, date); err != nil {
			return nil, err
		}
	}
	d, err := GetUserData(u.ID, it)
	if err != nil {
		return nil, err
	}
	dto, err := UserDataDto(it, d, nil, u, model.NewDtoOptions(true))
	if err != nil {
		return nil, err
	}
	return jf.JSON(dto)
}

// setPlayed is BaseItem/Folder.MarkPlayed and MarkUnplayed.
func setPlayed(u *jf.User, it *Item, played bool, date *time.Time) error {
	if !it.IsFolder {
		if played {
			return MarkPlayed(u.ID, it, date, true)
		}
		return MarkUnplayed(u.ID, it)
	}
	q := NewUserQuery(u)
	q.Recursive = true
	q.IsFolder = model.Ptr(false)
	q.EnableTotalRecordCount = false
	if played && !u.Configuration.DisplayMissingEpisodes {
		q.IsVirtualItem = model.Ptr(false)
	}
	items, _, err := FolderItems(it, q, u)
	if err != nil {
		return err
	}
	now := nowUTC()
	for _, child := range items {
		if played && child.IsVirtualItem && child.PremiereDate != nil && child.PremiereDate.After(now) {
			continue
		}
		if played {
			err = MarkPlayed(u.ID, child, date, true)
		} else {
			err = MarkUnplayed(u.ID, child)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// TranslateItemsForPlayback is SessionManager.TranslateItemForPlayback:
// folders, series, seasons, collections and playlists expand to their
// playable items; PlayNext/PlayNow on an episode adds the following
// episodes when the user enables next-episode autoplay.
func TranslateItemsForPlayback(itemIDs []string, u *jf.User, playCommand string) ([]string, error) {
	var out []string
	for _, id := range itemIDs {
		it, err := GetItem(id)
		if err != nil {
			return nil, err
		}
		if it == nil {
			continue
		}
		switch {
		case it.Kind == model.KindSeries || it.Kind == model.KindSeason:
			var eps []*Item
			if it.Kind == model.KindSeries {
				eps, err = SeriesEpisodes(it, u, false)
			} else {
				series, _ := GetItem(it.SeriesID)
				eps, err = SeasonEpisodes(series, it, u, nil)
			}
			if err != nil {
				return nil, err
			}
			for _, e := range eps {
				if !e.IsVirtualItem {
					out = append(out, e.ID)
				}
			}
		case it.IsFolder:
			q := NewUserQuery(u)
			q.Recursive = true
			q.IsFolder = model.Ptr(false)
			q.IsVirtualItem = model.Ptr(false)
			q.EnableTotalRecordCount = false
			if it.Kind != model.KindPlaylist {
				q.OrderBy = []model.OrderBy{{SortBy: model.SortSortName, Order: model.Ascending}}
			}
			q.MediaTypes = []string{model.MediaAudio, model.MediaVideo}
			items, _, err := FolderItems(it, q, u)
			if err != nil {
				return nil, err
			}
			for _, c := range items {
				out = append(out, c.ID)
			}
		case it.Kind == model.KindEpisode && u != nil && u.Configuration.EnableNextEpisodeAutoPlay && (playCommand == "PlayNow" || playCommand == "PlayNext") && len(itemIDs) == 1:
			series, _ := GetItem(it.SeriesID)
			if series == nil {
				out = append(out, it.ID)
				break
			}
			eps, err := SeriesEpisodes(series, u, false)
			if err != nil {
				return nil, err
			}
			found := false
			for _, e := range eps {
				if e.ID == it.ID {
					found = true
				}
				if found && !e.IsVirtualItem {
					if d, _ := GetUserData(u.ID, e); e.ID == it.ID || d == nil || !d.Played {
						out = append(out, e.ID)
					}
				}
			}
			if !found {
				out = append(out, it.ID)
			}
		default:
			out = append(out, it.ID)
		}
	}
	return out, nil
}

func init() {
	api.CanSyncPlay = func(u *jf.User, ids []string) (bool, error) {
		if len(ids) == 0 {
			return true, nil
		}
		if PlayAccess(u) == "None" {
			return false, nil
		}
		items, err := GetItems(ids)
		if err != nil {
			return false, err
		}
		seen := map[string]bool{}
		vis := NewVisibility(u)
		for _, it := range items {
			if it.IsFolder || !vis.Visible(it) {
				return false, nil
			}
			seen[it.ID] = true
		}
		for _, id := range ids {
			if !seen[id] {
				return false, nil
			}
		}
		return true, nil
	}
}
