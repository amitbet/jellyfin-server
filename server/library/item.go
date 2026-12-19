// Port of the BaseItem model: Jellyfin.Database.Implementations/Entities/
// BaseItemEntity.cs (columns) plus the typed properties the resolvers and
// providers set on MediaBrowser.Controller/Entities/* (BaseItem, Folder,
// Video, Audio, Episode, Season, Series, MusicAlbum, BoxSet, Playlist,
// CollectionFolder, UserView, ...). Typed properties that have no column
// are serialized into BaseItems.Data as PascalCase JSON (ItemData), the way
// BaseItemRepository serializes the whole object, so the repository's
// Data LIKE filters (SeriesStatus, VideoType, IsPlaceHolder, Video3DFormat,
// OwnerUserId) keep working.
package library

import (
	"slices"
	"strings"
	"time"

	"github.com/amitbet/jellyfin-server/server/model"
)

// Item is one library item (BaseItem). Ids are 32-char lower-hex. Kind is
// the BaseItemKind name ("Movie", "Episode", ...).
type Item struct {
	ID          string
	Kind        string
	ParentID    string
	TopParentID string // computed by SaveItems
	Path        string

	Name           string
	OriginalTitle  string
	SortName       string // computed from Name/ForcedSortName by SaveItems when empty
	ForcedSortName string
	CleanName      string // computed
	Overview       string
	Tagline        string
	OfficialRating string
	CustomRating   string

	PremiereDate       *time.Time
	EndDate            *time.Time
	StartDate          *time.Time
	DateCreated        *time.Time
	DateModified       *time.Time
	DateLastSaved      *time.Time
	DateLastRefreshed  *time.Time
	DateLastMediaAdded *time.Time

	ProductionYear    *int
	IndexNumber       *int
	ParentIndexNumber *int
	CommunityRating   *float64
	CriticRating      *float64
	RunTimeTicks      *int64
	Size              *int64
	TotalBitrate      *int
	Width             *int
	Height            *int

	IsFolder        bool
	IsVirtualItem   bool
	IsLocked        bool
	IsInMixedFolder bool
	IsMovie         bool
	IsSeries        bool
	IsRepeat        bool

	MediaType string // model.Media*; defaulted from Kind

	PresentationUniqueKey       string
	SeriesPresentationUniqueKey string
	SeriesID                    string
	SeasonID                    string
	SeriesName                  string
	SeasonName                  string

	Album        string
	Artists      []string
	AlbumArtists []string

	Genres              []string
	Studios             []string
	Tags                []string
	ProductionLocations []string

	ExtraType        string   // model.ExtraTypes name, "" = none
	ExtraIDs         []string // ids of extras owned by this item
	OwnerID          string   // owner of an extra
	PrimaryVersionID string

	ChannelID         string
	ExternalID        string
	ExternalSeriesID  string
	ExternalServiceID string
	ShowID            string
	EpisodeTitle      string

	PreferredMetadataLanguage    string
	PreferredMetadataCountryCode string

	InheritedParentalRatingValue    *int
	InheritedParentalRatingSubValue *int
	UnratedType                     string

	LUFS              *float64
	NormalizationGain *float64
	Audio             string // ProgramAudio name

	ProviderIDs  map[string]string
	Images       []ImageInfo
	LockedFields []string // MetadataField names
	TrailerTypes []string // TrailerType names

	Data ItemData

	// People, when non-nil, replaces the item's people in SaveItems
	// (PeopleRepository.UpdatePeople). nil leaves them untouched.
	People []PersonInfo
}

// ImageInfo is MediaBrowser.Controller.Entities.ItemImageInfo
// (BaseItemImageInfos row).
type ImageInfo struct {
	Path         string
	Type         string // ImageType name
	DateModified time.Time
	Width        int
	Height       int
	BlurHash     string
}

// DynamicImageKey is the blob key of an image a dynamic image provider
// (embedded picture "embedded" or screen grab "grab") produced for an item.
func DynamicImageKey(itemID, source string) string {
	return "img-" + itemID + "-primary-" + source + ".jpg"
}

// IsDynamicImage reports whether the image came from a dynamic image
// provider (DynamicImageKey). Remote providers rank before them upstream,
// so a remote image replaces it.
func (i ImageInfo) IsDynamicImage() bool {
	return strings.HasPrefix(i.Path, "blob:img-") && (strings.HasSuffix(i.Path, "-primary-embedded.jpg") || strings.HasSuffix(i.Path, "-primary-grab.jpg"))
}

// IsLocalFile reports whether the image is a file (not a remote URL).
func (i ImageInfo) IsLocalFile() bool {
	p := strings.ToLower(i.Path)
	return !strings.HasPrefix(p, "http://") && !strings.HasPrefix(p, "https://")
}

// PersonInfo is MediaBrowser.Controller.Entities.PersonInfo.
type PersonInfo struct {
	ID        string // Peoples.Id
	ItemID    string // the Person item (by-name) id, when known
	Name      string
	Role      string
	Type      string // PersonKind name
	SortOrder *int
	ListOrder *int
}

// LinkedChild is MediaBrowser.Controller.Entities.LinkedChild (BoxSet and
// Playlist members). PlaylistItemId identifies the entry in a playlist.
type LinkedChild struct {
	Path           string `json:"Path,omitempty"`
	ItemId         string `json:"ItemId,omitempty"`
	Type           string `json:"Type,omitempty"` // Manual | Shortcut
	LibraryItemId  string `json:"LibraryItemId,omitempty"`
	PlaylistItemId string `json:"PlaylistItemId,omitempty"`
}

// PlaylistShare is MediaBrowser.Model.Entities.PlaylistUserPermissions.
type PlaylistShare struct {
	UserId  string `json:"UserId"`
	CanEdit bool   `json:"CanEdit"`
}

// ItemData holds the typed properties that BaseItemEntity has no column
// for; stored as JSON in BaseItems.Data.
type ItemData struct {
	OriginalLanguage string `json:"OriginalLanguage,omitempty"`
	// Video
	VideoType               string        `json:"VideoType,omitempty"`
	Video3DFormat           string        `json:"Video3DFormat,omitempty"`
	IsoType                 string        `json:"IsoType,omitempty"`
	IsPlaceHolder           bool          `json:"IsPlaceHolder,omitempty"`
	HasSubtitles            bool          `json:"HasSubtitles,omitempty"`
	AdditionalParts         []string      `json:"AdditionalParts,omitempty"`
	LocalAlternateVersions  []string      `json:"LocalAlternateVersions,omitempty"`
	LinkedAlternateVersions []LinkedChild `json:"LinkedAlternateVersions,omitempty"`
	Container               string        `json:"Container,omitempty"`
	AspectRatio             string        `json:"AspectRatio,omitempty"`
	// Episode
	IndexNumberEnd          *int `json:"IndexNumberEnd,omitempty"`
	AirsBeforeSeasonNumber  *int `json:"AirsBeforeSeasonNumber,omitempty"`
	AirsAfterSeasonNumber   *int `json:"AirsAfterSeasonNumber,omitempty"`
	AirsBeforeEpisodeNumber *int `json:"AirsBeforeEpisodeNumber,omitempty"`
	// Series
	Status       string   `json:"Status,omitempty"`
	AirTime      string   `json:"AirTime,omitempty"`
	AirDays      []string `json:"AirDays,omitempty"`
	DisplayOrder string   `json:"DisplayOrder,omitempty"`
	// Trailers and extras
	RemoteTrailers  []model.MediaUrl `json:"RemoteTrailers,omitempty"`
	LocalTrailerIds []string         `json:"LocalTrailerIds,omitempty"`
	// Folders
	CollectionType    string   `json:"CollectionType,omitempty"`
	PhysicalLocations []string `json:"PhysicalLocationsList,omitempty"`
	PhysicalFolderIds []string `json:"PhysicalFolderIds,omitempty"`
	// Playlist
	OwnerUserId       string          `json:"OwnerUserId,omitempty"`
	Shares            []PlaylistShare `json:"Shares,omitempty"`
	OpenAccess        bool            `json:"OpenAccess,omitempty"`
	PlaylistMediaType string          `json:"PlaylistMediaType,omitempty"`
	// UserView
	ViewType        string `json:"ViewType,omitempty"`
	DisplayParentId string `json:"DisplayParentId,omitempty"`
	UserId          string `json:"UserId,omitempty"`
	// Photo
	CameraMake     string   `json:"CameraMake,omitempty"`
	CameraModel    string   `json:"CameraModel,omitempty"`
	Software       string   `json:"Software,omitempty"`
	ExposureTime   *float64 `json:"ExposureTime,omitempty"`
	FocalLength    *float64 `json:"FocalLength,omitempty"`
	Orientation    string   `json:"Orientation,omitempty"`
	Aperture       *float64 `json:"Aperture,omitempty"`
	ShutterSpeed   *float64 `json:"ShutterSpeed,omitempty"`
	Latitude       *float64 `json:"Latitude,omitempty"`
	Longitude      *float64 `json:"Longitude,omitempty"`
	Altitude       *float64 `json:"Altitude,omitempty"`
	IsoSpeedRating *int     `json:"IsoSpeedRating,omitempty"`
	// Book
	SeriesName string `json:"SeriesName,omitempty"`
	// Person
	PlaceOfBirth []string `json:"ProductionLocations,omitempty"`
	// Refresh bookkeeping for the scanner (free-form).
	Extra map[string]string `json:"Extra,omitempty"`
}

// ---- type metadata ----

var typeNames = map[string]string{
	model.KindAggregateFolder:  "MediaBrowser.Controller.Entities.AggregateFolder",
	model.KindAudio:            "MediaBrowser.Controller.Entities.Audio.Audio",
	model.KindAudioBook:        "MediaBrowser.Controller.Entities.AudioBook",
	model.KindBasePluginFolder: "MediaBrowser.Controller.Entities.BasePluginFolder",
	model.KindBook:             "MediaBrowser.Controller.Entities.Book",
	model.KindBoxSet:           "MediaBrowser.Controller.Entities.Movies.BoxSet",
	model.KindChannel:          "MediaBrowser.Controller.Channels.Channel",
	model.KindCollectionFolder: "MediaBrowser.Controller.Entities.CollectionFolder",
	model.KindEpisode:          "MediaBrowser.Controller.Entities.TV.Episode",
	model.KindFolder:           "MediaBrowser.Controller.Entities.Folder",
	model.KindGenre:            "MediaBrowser.Controller.Entities.Genre",
	model.KindMovie:            "MediaBrowser.Controller.Entities.Movies.Movie",
	model.KindLiveTvChannel:    "MediaBrowser.Controller.LiveTv.LiveTvChannel",
	model.KindLiveTvProgram:    "MediaBrowser.Controller.LiveTv.LiveTvProgram",
	model.KindMusicAlbum:       "MediaBrowser.Controller.Entities.Audio.MusicAlbum",
	model.KindMusicArtist:      "MediaBrowser.Controller.Entities.Audio.MusicArtist",
	model.KindMusicGenre:       "MediaBrowser.Controller.Entities.Audio.MusicGenre",
	model.KindMusicVideo:       "MediaBrowser.Controller.Entities.MusicVideo",
	model.KindPerson:           "MediaBrowser.Controller.Entities.Person",
	model.KindPhoto:            "MediaBrowser.Controller.Entities.Photo",
	model.KindPhotoAlbum:       "MediaBrowser.Controller.Entities.PhotoAlbum",
	model.KindPlaylist:         "MediaBrowser.Controller.Playlists.Playlist",
	model.KindPlaylistsFolder:  "Emby.Server.Implementations.Playlists.PlaylistsFolder",
	model.KindSeason:           "MediaBrowser.Controller.Entities.TV.Season",
	model.KindSeries:           "MediaBrowser.Controller.Entities.TV.Series",
	model.KindStudio:           "MediaBrowser.Controller.Entities.Studio",
	model.KindTrailer:          "MediaBrowser.Controller.Entities.Trailer",
	model.KindTvChannel:        "MediaBrowser.Controller.LiveTv.LiveTvChannel",
	model.KindTvProgram:        "MediaBrowser.Controller.LiveTv.LiveTvProgram",
	model.KindUserRootFolder:   "MediaBrowser.Controller.Entities.UserRootFolder",
	model.KindUserView:         "MediaBrowser.Controller.Entities.UserView",
	model.KindVideo:            "MediaBrowser.Controller.Entities.Video",
	model.KindYear:             "MediaBrowser.Controller.Entities.Year",
}

var kindByTypeName = func() map[string]string {
	m := map[string]string{}
	for k, v := range typeNames {
		if k == model.KindTvChannel || k == model.KindTvProgram {
			continue
		}
		m[v] = k
	}
	return m
}()

// TypeName is the .NET type name stored in BaseItems.Type for a kind.
func TypeName(kind string) string {
	if n, ok := typeNames[kind]; ok {
		return n
	}
	return kind
}

// KindOf maps a BaseItems.Type value back to a BaseItemKind.
func KindOf(typeName string) string {
	if k, ok := kindByTypeName[typeName]; ok {
		return k
	}
	return typeName
}

// CanonicalKind returns the BaseItemKind spelled as declared, or "".
func CanonicalKind(s string) string { return model.EnumName(model.BaseItemKinds, s) }

var folderKinds = []string{model.KindAggregateFolder, model.KindBasePluginFolder, model.KindBoxSet, model.KindChannel, model.KindCollectionFolder, model.KindFolder, model.KindManualPlaylistsFolder, model.KindMusicAlbum, model.KindMusicArtist, model.KindPhotoAlbum, model.KindPlaylist, model.KindPlaylistsFolder, model.KindSeason, model.KindSeries, model.KindUserRootFolder, model.KindUserView, model.KindGenre, model.KindMusicGenre, model.KindStudio, model.KindYear, model.KindPerson}

// IsFolderKind reports whether items of kind are Folders.
func IsFolderKind(kind string) bool {
	switch kind {
	case model.KindGenre, model.KindStudio, model.KindYear, model.KindPerson:
		// IItemByName types are BaseItems displayed as folders but
		// IsFolder is false for Person; Genre/Studio/Year derive BaseItem.
		return false
	case model.KindMusicGenre:
		return false
	}
	return slices.Contains(folderKinds, kind)
}

// IsVideoKind reports whether kind derives from Video.
func IsVideoKind(kind string) bool {
	switch kind {
	case model.KindMovie, model.KindEpisode, model.KindVideo, model.KindMusicVideo, model.KindTrailer:
		return true
	}
	return false
}

// HasMediaSources reports IHasMediaSources (Video, Audio, Book-less).
func HasMediaSources(kind string) bool {
	return IsVideoKind(kind) || kind == model.KindAudio || kind == model.KindAudioBook || kind == model.KindLiveTvChannel
}

// IsItemByName reports IItemByName (Genre, MusicGenre, Studio, Person,
// MusicArtist, Year).
func IsItemByName(kind string) bool {
	switch kind {
	case model.KindGenre, model.KindMusicGenre, model.KindStudio, model.KindPerson, model.KindMusicArtist, model.KindYear:
		return true
	}
	return false
}

// DefaultMediaType is BaseItem.MediaType per type.
func DefaultMediaType(kind string) string {
	switch {
	case IsVideoKind(kind):
		return model.MediaVideo
	case kind == model.KindAudio, kind == model.KindAudioBook:
		return model.MediaAudio
	case kind == model.KindPhoto:
		return model.MediaPhoto
	case kind == model.KindBook:
		return model.MediaBook
	case kind == model.KindPlaylist:
		return ""
	}
	return model.MediaUnknown
}

// SupportsPlayedStatus is BaseItem.SupportsPlayedStatus.
func (it *Item) SupportsPlayedStatus() bool {
	switch it.Kind {
	case model.KindUserRootFolder, model.KindUserView, model.KindCollectionFolder, model.KindAggregateFolder, model.KindPhotoAlbum, model.KindMusicArtist:
		return false
	case model.KindBook, model.KindAudioBook, model.KindAudio:
		return true
	}
	if it.IsFolder || IsVideoKind(it.Kind) {
		return true
	}
	return false
}

// SupportsPositionTicksResume is BaseItem.SupportsPositionTicksResume.
func (it *Item) SupportsPositionTicksResume() bool {
	switch it.Kind {
	case model.KindAudioBook, model.KindBook:
		return true
	}
	if IsVideoKind(it.Kind) {
		return true // Video: true unless IsFolder
	}
	if it.Kind == model.KindAudio {
		// Audio.SupportsPositionTicksResume: true when longer than an
		// hour (audiobooks/podcasts in music libraries).
		return it.RunTimeTicks != nil && *it.RunTimeTicks >= int64(3600)*TicksPerSecond
	}
	return false
}

// SupportsInheritedParentImages is BaseItem.SupportsInheritedParentImages.
func (it *Item) SupportsInheritedParentImages() bool {
	switch it.Kind {
	case model.KindUserRootFolder, model.KindUserView, model.KindCollectionFolder, model.KindPhotoAlbum, model.KindMusicArtist, model.KindBasePluginFolder:
		return false
	}
	return it.IsFolder || IsVideoKind(it.Kind) || it.Kind == model.KindEpisode || it.Kind == model.KindAudio
}

// SupportsAncestors is BaseItem.SupportsAncestors.
func (it *Item) SupportsAncestors() bool {
	switch it.Kind {
	case model.KindYear, model.KindPerson, model.KindGenre, model.KindStudio, model.KindMusicGenre:
		return false
	}
	return true
}

// AllowsMultipleImages is BaseItem.AllowsMultipleImages.
func AllowsMultipleImages(imageType string) bool {
	return imageType == "Backdrop" || imageType == "Chapter"
}

// LocationType is BaseItem.LocationType.
func (it *Item) LocationType() string {
	if it.IsVirtualItem {
		return model.LocationVirtual
	}
	if it.Path == "" {
		if it.IsFolder {
			return model.LocationFileSystem
		}
		return model.LocationVirtual
	}
	p := strings.ToLower(it.Path)
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") || strings.HasPrefix(p, "rtsp://") || strings.HasPrefix(p, "rtmp://") {
		return model.LocationRemote
	}
	return model.LocationFileSystem
}

// CollectionType returns the CollectionType of a CollectionFolder or
// UserView ("" when none).
func (it *Item) CollectionType() string {
	switch it.Kind {
	case model.KindCollectionFolder:
		return it.Data.CollectionType
	case model.KindUserView:
		return it.Data.ViewType
	case model.KindPlaylistsFolder:
		return model.CollectionPlaylists
	}
	return ""
}

// GetImage returns the index-th image of a type, or nil.
func (it *Item) GetImage(imageType string, index int) *ImageInfo {
	n := 0
	for i := range it.Images {
		if strings.EqualFold(it.Images[i].Type, imageType) {
			if n == index {
				return &it.Images[i]
			}
			n++
		}
	}
	return nil
}

// ImagesOf returns all images of a type.
func (it *Item) ImagesOf(imageType string) []ImageInfo {
	var out []ImageInfo
	for _, img := range it.Images {
		if strings.EqualFold(img.Type, imageType) {
			out = append(out, img)
		}
	}
	return out
}

// HasImage reports whether the item has an image of the type.
func (it *Item) HasImage(imageType string) bool { return it.GetImage(imageType, 0) != nil }

// RemoveImage is BaseItem.RemoveImage.
func (it *Item) RemoveImage(img ImageInfo) {
	out := it.Images[:0]
	for _, i := range it.Images {
		if i.Path == img.Path && i.Type == img.Type {
			continue
		}
		out = append(out, i)
	}
	it.Images = out
}

// UserDataKey is the first entry of BaseItem.GetUserDataKeys(): the item
// id in "D" format.
func (it *Item) UserDataKey() string { return DashedID(it.ID) }

// DisplayParentID is BaseItem.DisplayParentId.
func (it *Item) DisplayParentID() string {
	if it.Kind == model.KindUserView && it.Data.DisplayParentId != "" {
		return it.Data.DisplayParentId
	}
	return it.ParentID
}

// GetRunTimeTicksForPlayState is BaseItem.GetRunTimeTicksForPlayState.
func (it *Item) GetRunTimeTicksForPlayState() int64 {
	if it.RunTimeTicks == nil {
		return 0
	}
	return *it.RunTimeTicks
}

// IsHD mirrors Video.IsHD (Height >= 720).
func (it *Item) IsHD() bool { return it.Height != nil && *it.Height >= 720 }

// ContainingFolderPath is BaseItem.ContainingFolderPath.
func (it *Item) ContainingFolderPath() string {
	if it.IsFolder {
		return it.Path
	}
	if i := strings.LastIndexAny(it.Path, "/\\"); i >= 0 {
		return it.Path[:i]
	}
	return it.Path
}

// GetPresentationUniqueKey is BaseItem.CreatePresentationUniqueKey: the
// item id unless the type overrides it (Series/Season/Episode use the
// provider-based key the scanner sets).
func (it *Item) GetPresentationUniqueKey() string {
	if it.PresentationUniqueKey != "" {
		return it.PresentationUniqueKey
	}
	return it.ID
}

// ParentalRating is the rating used for parental control (CustomRating
// overrides OfficialRating).
func (it *Item) ParentalRating() string {
	if it.CustomRating != "" {
		return it.CustomRating
	}
	return it.OfficialRating
}
