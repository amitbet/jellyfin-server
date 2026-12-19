// Port of Emby.Server.Implementations/Library/UserDataManager.cs
// (GetUserData, SaveUserData, GetUserDataDto, UpdatePlayState) and the
// FillUserDataDtoValues overrides of BaseItem and Folder.
package library

import (
	"time"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// UserItemData is MediaBrowser.Controller.Entities.UserItemData.
type UserItemData struct {
	Key                   string
	Rating                *float64
	PlaybackPositionTicks int64
	PlayCount             int
	IsFavorite            bool
	Likes                 *bool
	LastPlayedDate        *time.Time
	Played                bool
	AudioStreamIndex      *int
	SubtitleStreamIndex   *int
}

// MinLikeValue is UserItemData.MinLikeValue.
const MinLikeValue = 6.5

type userDataRow struct {
	ItemId                string   `json:"ItemId"`
	CustomDataKey         string   `json:"CustomDataKey"`
	Rating                *float64 `json:"Rating"`
	PlaybackPositionTicks int64    `json:"PlaybackPositionTicks"`
	PlayCount             int      `json:"PlayCount"`
	IsFavorite            jf.Bool  `json:"IsFavorite"`
	Likes                 *jf.Bool `json:"Likes"`
	LastPlayedDate        *string  `json:"LastPlayedDate"`
	Played                jf.Bool  `json:"Played"`
	AudioStreamIndex      *int     `json:"AudioStreamIndex"`
	SubtitleStreamIndex   *int     `json:"SubtitleStreamIndex"`
}

func (r userDataRow) toData() *UserItemData {
	return &UserItemData{Key: r.CustomDataKey, Rating: r.Rating, PlaybackPositionTicks: r.PlaybackPositionTicks, PlayCount: r.PlayCount,
		IsFavorite: bool(r.IsFavorite), Likes: boolPtr(r.Likes), LastPlayedDate: parseDBTime(r.LastPlayedDate), Played: bool(r.Played),
		AudioStreamIndex: r.AudioStreamIndex, SubtitleStreamIndex: r.SubtitleStreamIndex}
}

const userDataCols = `ItemId, CustomDataKey, Rating, PlaybackPositionTicks, PlayCount, IsFavorite, Likes, LastPlayedDate, Played, AudioStreamIndex, SubtitleStreamIndex`

// GetUserData is UserDataManager.GetUserData(user, item); a fresh record
// keyed by the item's user-data key when there is none.
func GetUserData(userID string, it *Item) (*UserItemData, error) {
	m, err := GetUserDataBatch(userID, []*Item{it})
	if err != nil {
		return nil, err
	}
	return m[it.ID], nil
}

// GetUserDataBatch loads user data for several items (one query).
func GetUserDataBatch(userID string, items []*Item) (map[string]*UserItemData, error) {
	out := map[string]*UserItemData{}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	for start := 0; start < len(ids); start += 400 {
		end := min(start+400, len(ids))
		ph, args := inList(ids[start:end])
		var rows []userDataRow
		if err := jf.QueryRows(&rows, `SELECT `+userDataCols+` FROM UserData WHERE UserId = ? AND ItemId IN (`+ph+`)`, append([]any{NormalizeID(userID)}, args...)...); err != nil {
			return nil, err
		}
		for _, r := range rows {
			if prev := out[r.ItemId]; prev == nil || r.CustomDataKey == r.ItemId {
				out[r.ItemId] = r.toData()
			}
		}
	}
	for _, it := range items {
		if out[it.ID] == nil {
			out[it.ID] = &UserItemData{Key: it.UserDataKey()}
		}
	}
	return out, nil
}

// SaveUserData is UserDataManager.SaveUserData: upserts the record and
// publishes UserDataChanged. reason is a UserDataSaveReason name.
func SaveUserData(userID string, it *Item, d *UserItemData, reason string) error {
	userID = NormalizeID(userID)
	if d.Key == "" {
		d.Key = it.UserDataKey()
	}
	var likes any
	if d.Likes != nil {
		likes = b2i(*d.Likes)
	}
	_, err := jf.Exec(`INSERT INTO UserData (CustomDataKey, UserId, ItemId, Rating, PlaybackPositionTicks, PlayCount, IsFavorite, LastPlayedDate, Played, AudioStreamIndex, SubtitleStreamIndex, Likes)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(ItemId, UserId, CustomDataKey) DO UPDATE SET Rating = excluded.Rating, PlaybackPositionTicks = excluded.PlaybackPositionTicks,
PlayCount = excluded.PlayCount, IsFavorite = excluded.IsFavorite, LastPlayedDate = excluded.LastPlayedDate, Played = excluded.Played,
AudioStreamIndex = excluded.AudioStreamIndex, SubtitleStreamIndex = excluded.SubtitleStreamIndex, Likes = excluded.Likes, RetentionDate = NULL`,
		d.Key, userID, it.ID, nullF(d.Rating), d.PlaybackPositionTicks, d.PlayCount, b2i(d.IsFavorite), dbTime(d.LastPlayedDate),
		b2i(d.Played), nullInt(d.AudioStreamIndex), nullInt(d.SubtitleStreamIndex), likes)
	if err != nil {
		return err
	}
	// UserDataChangeNotifier sends the plain user data dto.
	Publish("UserDataChanged", UserDataChangeInfo{UserId: userID, UserDataList: []model.UserItemDataDto{userDataDto(it, d)}}, userID)
	return nil
}

// ApplyUserDataUpdate is UserDataManager.SaveUserData(user, item,
// UpdateUserItemDataDto, reason).
func ApplyUserDataUpdate(userID string, it *Item, upd model.UpdateUserItemDataDto, reason string) (*UserItemData, error) {
	d, err := GetUserData(userID, it)
	if err != nil {
		return nil, err
	}
	if upd.PlaybackPositionTicks != nil {
		d.PlaybackPositionTicks = *upd.PlaybackPositionTicks
	}
	if upd.PlayCount != nil {
		d.PlayCount = *upd.PlayCount
	}
	if upd.IsFavorite != nil {
		d.IsFavorite = *upd.IsFavorite
	}
	if upd.Likes != nil {
		d.Likes = upd.Likes
	}
	if upd.Played != nil {
		d.Played = *upd.Played
	}
	if upd.LastPlayedDate != nil {
		if t, ok := model.ParseDate(*upd.LastPlayedDate); ok {
			d.LastPlayedDate = &t
		}
	}
	if upd.Rating != nil {
		d.Rating = upd.Rating
	}
	return d, SaveUserData(userID, it, d, "UpdateUserData")
}

// DeleteUserData removes a user's rows (user deleted).
func DeleteUserData(userID string) error {
	_, err := jf.Exec(`DELETE FROM UserData WHERE UserId = ?`, NormalizeID(userID))
	return err
}

func init() {
	jf.OnUserDeleted(func(id string) { _ = DeleteUserData(id) })
}

// userDataDto is UserDataManager.GetUserItemDataDto plus
// BaseItem.FillUserDataDtoValues (PlayedPercentage from RunTimeTicks).
func userDataDto(it *Item, d *UserItemData) model.UserItemDataDto {
	dto := model.UserItemDataDto{IsFavorite: d.IsFavorite, Likes: d.Likes, PlaybackPositionTicks: d.PlaybackPositionTicks,
		PlayCount: d.PlayCount, Rating: d.Rating, Played: d.Played, LastPlayedDate: model.DatePtr(d.LastPlayedDate), ItemId: it.ID, Key: d.Key}
	if !it.IsFolder && it.RunTimeTicks != nil && *it.RunTimeTicks > 0 {
		if pct := float64(d.PlaybackPositionTicks) / float64(*it.RunTimeTicks); pct > 0 {
			v := 100 * pct
			dto.PlayedPercentage = &v
		}
	}
	return dto
}

// UserDataDto is UserDataManager.GetUserDataDto(item, itemDto, user,
// options): for folders it fills UnplayedItemCount / PlayedPercentage /
// Played from the children (Folder.FillUserDataDtoValues) and, when
// RecursiveItemCount is requested, itemDto.RecursiveItemCount.
func UserDataDto(it *Item, d *UserItemData, itemDto *model.BaseItemDto, u *jf.User, opts model.DtoOptions) (*model.UserItemDataDto, error) {
	dto := userDataDto(it, d)
	// VersionResumeData.ApplyTo: keep the offset on its owning file.
	if u != nil && len(it.Data.LocalAlternateVersions)+len(it.Data.LinkedAlternateVersions) > 0 {
		var row userDataRow
		found, err := jf.QueryOne(&row, `SELECT ud.LastPlayedDate,ud.Played,ud.PlaybackPositionTicks FROM UserData ud
 JOIN BaseItems v ON v.Id=ud.ItemId WHERE v.PrimaryVersionId=? AND ud.UserId=?
 AND (ud.Played=1 OR ud.PlaybackPositionTicks>0) ORDER BY ud.LastPlayedDate DESC LIMIT 1`, it.ID, u.ID)
		if err != nil {
			return nil, err
		}
		if found {
			latest := row.toData()
			if d.LastPlayedDate == nil || latest.LastPlayedDate != nil && latest.LastPlayedDate.After(*d.LastPlayedDate) {
				dto.Played = dto.Played || latest.Played
				dto.LastPlayedDate = model.DatePtr(latest.LastPlayedDate)
				if latest.Played && latest.PlaybackPositionTicks == 0 {
					dto.PlaybackPositionTicks = 0
					dto.PlayedPercentage = nil
				}
			}
		}
	}
	if !it.IsFolder || !supportsUserDataFromChildren(it) {
		return &dto, nil
	}
	if itemDto != nil && opts.ContainsField("RecursiveItemCount") {
		n, err := recursiveChildCount(it, u)
		if err != nil {
			return nil, err
		}
		itemDto.RecursiveItemCount = &n
	}
	if it.SupportsPlayedStatus() {
		q := NewUserQuery(u)
		q.Recursive = true
		q.IsFolder = model.Ptr(false)
		q.IsVirtualItem = model.Ptr(false)
		q.IsPlayed = model.Ptr(false)
		q.Limit = model.Ptr(0)
		q.DtoOptions = model.NewDtoOptions(false)
		_, unplayed, err := FolderItems(it, q, u)
		if err != nil {
			return nil, err
		}
		dto.UnplayedItemCount = &unplayed
		if itemDto != nil && itemDto.RecursiveItemCount != nil && *itemDto.RecursiveItemCount > 0 {
			pct := 100 - float64(unplayed)/float64(*itemDto.RecursiveItemCount)*100
			dto.PlayedPercentage = &pct
			dto.Played = pct >= 100
		} else {
			dto.PlayedPercentage = nil
			dto.Played = unplayed == 0
		}
	}
	return &dto, nil
}

// supportsUserDataFromChildren is Folder.SupportsUserDataFromChildren.
func supportsUserDataFromChildren(it *Item) bool {
	switch it.Kind {
	case model.KindUserView, model.KindCollectionFolder, model.KindUserRootFolder, model.KindAggregateFolder, model.KindPlaylistsFolder:
		return false
	case model.KindFolder:
		// Folder: true unless it is a plain folder in a mixed view
		return true
	}
	return true
}

// recursiveChildCount is Folder.GetRecursiveChildCount.
func recursiveChildCount(it *Item, u *jf.User) (int, error) {
	q := NewUserQuery(u)
	q.Recursive = true
	q.IsFolder = model.Ptr(false)
	q.IsVirtualItem = model.Ptr(false)
	q.Limit = model.Ptr(0)
	q.DtoOptions = model.NewDtoOptions(false)
	_, n, err := FolderItems(it, q, u)
	return n, err
}

// UpdatePlayState is UserDataManager.UpdatePlayState; returns whether the
// item counts as played to completion.
func UpdatePlayState(it *Item, d *UserItemData, reportedPositionTicks *int64) bool {
	cfg := serverConfig()
	minResume, maxResume, minDur, minAB, maxAB := 5, 90, 300, 5, 5
	if cfg != nil {
		minResume, maxResume, minDur, minAB, maxAB = cfg.MinResumePct, cfg.MaxResumePct, cfg.MinResumeDurationSeconds, cfg.MinAudiobookResume, cfg.MaxAudiobookResume
	}
	played := false
	runtime := it.GetRunTimeTicksForPlayState()
	position := runtime
	if reportedPositionTicks != nil {
		position = *reportedPositionTicks
	}
	hasRuntime := runtime > 0
	switch {
	case position > 0 && hasRuntime && it.Kind != model.KindAudioBook && it.Kind != model.KindBook:
		pct := float64(position) / float64(runtime) * 100
		if pct < float64(minResume) {
			position = 0
		} else if pct > float64(maxResume) || position >= runtime-TicksPerSecond {
			position = 0
			d.Played, played = true, true
		} else if float64(runtime)/TicksPerSecond < float64(minDur) {
			position = 0
			d.Played, played = true, true
		}
	case position > 0 && hasRuntime && it.Kind == model.KindAudioBook:
		posMin := float64(position) / TicksPerSecond / 60
		remainMin := float64(runtime-position) / TicksPerSecond / 60
		if posMin < float64(minAB) {
			position = 0
		} else if remainMin < float64(maxAB) || position >= runtime {
			position = 0
			d.Played, played = true, true
		}
	case !hasRuntime:
		d.Played, played = true, true
		position = 0
	}
	if !it.SupportsPlayedStatus() {
		position = 0
		d.Played = false
	}
	if !it.SupportsPositionTicksResume() {
		position = 0
	}
	d.PlaybackPositionTicks = position
	return played
}

// MarkPlayed is BaseItem.MarkPlayed.
func MarkPlayed(userID string, it *Item, date *time.Time, resetPosition bool) error {
	d, err := GetUserData(userID, it)
	if err != nil {
		return err
	}
	if date != nil {
		d.LastPlayedDate = date
	} else {
		d.LastPlayedDate = timeNowPtr()
	}
	d.PlayCount++
	d.Played = true
	if resetPosition {
		d.PlaybackPositionTicks = 0
	}
	return SaveUserData(userID, it, d, "TogglePlayed")
}

// MarkUnplayed is BaseItem.MarkUnplayed.
func MarkUnplayed(userID string, it *Item) error {
	d, err := GetUserData(userID, it)
	if err != nil {
		return err
	}
	d.PlaybackPositionTicks = 0
	d.PlayCount = 0
	d.Played = false
	d.LastPlayedDate = nil
	return SaveUserData(userID, it, d, "TogglePlayed")
}
