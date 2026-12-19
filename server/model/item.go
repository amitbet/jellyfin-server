// Port of MediaBrowser.Model/Dto/BaseItemDto.cs and the item-related DTOs
// (UserItemDataDto, BaseItemPerson, NameGuidPair, ChapterInfo, QueryResult,
// ItemCounts, SearchHint, QueryFilters, ThemeMediaResult,
// RecommendationDto, VirtualFolderInfo, LibraryOptions, ...).
// Owned by the library agent.
//
// JSON: nullable C# properties are pointers or `omitzero` slices/maps, so
// nil is omitted (WhenWritingNull) while an empty-but-set array is written
// as []. Non-nullable value types (Id, Type, MediaType, counts) are always
// written. Dates are pre-formatted strings (FormatDate); nullable Guids are
// *GuidN (Guid.Empty → null).
package model

import "github.com/amitbet/jellyfin-server/server/jf"

// BaseItemDto is MediaBrowser.Model.Dto.BaseItemDto.
type BaseItemDto struct {
	Name                         string                       `json:"Name,omitzero"`
	OriginalLanguage             string                       `json:"OriginalLanguage,omitzero"`
	OriginalTitle                string                       `json:"OriginalTitle,omitzero"`
	ServerId                     string                       `json:"ServerId,omitzero"`
	Id                           string                       `json:"Id"`
	Etag                         string                       `json:"Etag,omitzero"`
	SourceType                   string                       `json:"SourceType,omitzero"`
	PlaylistItemId               string                       `json:"PlaylistItemId,omitzero"`
	DateCreated                  *string                      `json:"DateCreated,omitzero"`
	DateLastMediaAdded           *string                      `json:"DateLastMediaAdded,omitzero"`
	ExtraType                    *string                      `json:"ExtraType,omitzero"`
	AirsBeforeSeasonNumber       *int                         `json:"AirsBeforeSeasonNumber,omitzero"`
	AirsAfterSeasonNumber        *int                         `json:"AirsAfterSeasonNumber,omitzero"`
	AirsBeforeEpisodeNumber      *int                         `json:"AirsBeforeEpisodeNumber,omitzero"`
	CanDelete                    *bool                        `json:"CanDelete,omitzero"`
	CanDownload                  *bool                        `json:"CanDownload,omitzero"`
	HasLyrics                    *bool                        `json:"HasLyrics,omitzero"`
	HasSubtitles                 *bool                        `json:"HasSubtitles,omitzero"`
	PreferredMetadataLanguage    *string                      `json:"PreferredMetadataLanguage,omitzero"`
	PreferredMetadataCountryCode *string                      `json:"PreferredMetadataCountryCode,omitzero"`
	Container                    string                       `json:"Container,omitzero"`
	SortName                     string                       `json:"SortName,omitzero"`
	ForcedSortName               string                       `json:"ForcedSortName,omitzero"`
	Video3DFormat                *string                      `json:"Video3DFormat,omitzero"`
	PremiereDate                 *string                      `json:"PremiereDate,omitzero"`
	ExternalUrls                 []ExternalUrl                `json:"ExternalUrls,omitzero"`
	MediaSources                 any                          `json:"MediaSources,omitzero"`
	CriticRating                 *float64                     `json:"CriticRating,omitzero"`
	ProductionLocations          []string                     `json:"ProductionLocations,omitzero"`
	Path                         string                       `json:"Path,omitzero"`
	EnableMediaSourceDisplay     *bool                        `json:"EnableMediaSourceDisplay,omitzero"`
	OfficialRating               string                       `json:"OfficialRating,omitzero"`
	CustomRating                 string                       `json:"CustomRating,omitzero"`
	ChannelId                    *GuidN                       `json:"ChannelId,omitzero"`
	ChannelName                  string                       `json:"ChannelName,omitzero"`
	Overview                     string                       `json:"Overview,omitzero"`
	Taglines                     []string                     `json:"Taglines,omitzero"`
	Genres                       []string                     `json:"Genres,omitzero"`
	CommunityRating              *float64                     `json:"CommunityRating,omitzero"`
	CumulativeRunTimeTicks       *int64                       `json:"CumulativeRunTimeTicks,omitzero"`
	RunTimeTicks                 *int64                       `json:"RunTimeTicks,omitzero"`
	PlayAccess                   *string                      `json:"PlayAccess,omitzero"`
	AspectRatio                  string                       `json:"AspectRatio,omitzero"`
	ProductionYear               *int                         `json:"ProductionYear,omitzero"`
	IsPlaceHolder                *bool                        `json:"IsPlaceHolder,omitzero"`
	Number                       string                       `json:"Number,omitzero"`
	ChannelNumber                string                       `json:"ChannelNumber,omitzero"`
	IndexNumber                  *int                         `json:"IndexNumber,omitzero"`
	IndexNumberEnd               *int                         `json:"IndexNumberEnd,omitzero"`
	ParentIndexNumber            *int                         `json:"ParentIndexNumber,omitzero"`
	RemoteTrailers               []MediaUrl                   `json:"RemoteTrailers,omitzero"`
	ProviderIds                  map[string]string            `json:"ProviderIds,omitzero"`
	IsHD                         *bool                        `json:"IsHD,omitzero"`
	IsFolder                     *bool                        `json:"IsFolder,omitzero"`
	ParentId                     *GuidN                       `json:"ParentId,omitzero"`
	Type                         string                       `json:"Type"`
	People                       []BaseItemPerson             `json:"People,omitzero"`
	Studios                      []NameGuidPair               `json:"Studios,omitzero"`
	GenreItems                   []NameGuidPair               `json:"GenreItems,omitzero"`
	ParentLogoItemId             *GuidN                       `json:"ParentLogoItemId,omitzero"`
	ParentBackdropItemId         *GuidN                       `json:"ParentBackdropItemId,omitzero"`
	ParentBackdropImageTags      []string                     `json:"ParentBackdropImageTags,omitzero"`
	LocalTrailerCount            *int                         `json:"LocalTrailerCount,omitzero"`
	UserData                     *UserItemDataDto             `json:"UserData,omitzero"`
	RecursiveItemCount           *int                         `json:"RecursiveItemCount,omitzero"`
	ChildCount                   *int                         `json:"ChildCount,omitzero"`
	SeriesName                   string                       `json:"SeriesName,omitzero"`
	SeriesId                     *GuidN                       `json:"SeriesId,omitzero"`
	SeasonId                     *GuidN                       `json:"SeasonId,omitzero"`
	SpecialFeatureCount          *int                         `json:"SpecialFeatureCount,omitzero"`
	DisplayPreferencesId         string                       `json:"DisplayPreferencesId,omitzero"`
	Status                       string                       `json:"Status,omitzero"`
	AirTime                      string                       `json:"AirTime,omitzero"`
	AirDays                      []string                     `json:"AirDays,omitzero"`
	Tags                         []string                     `json:"Tags,omitzero"`
	PrimaryImageAspectRatio      *float64                     `json:"PrimaryImageAspectRatio,omitzero"`
	Artists                      []string                     `json:"Artists,omitzero"`
	ArtistItems                  []NameGuidPair               `json:"ArtistItems,omitzero"`
	Album                        string                       `json:"Album,omitzero"`
	CollectionType               *string                      `json:"CollectionType,omitzero"`
	DisplayOrder                 string                       `json:"DisplayOrder,omitzero"`
	AlbumId                      *GuidN                       `json:"AlbumId,omitzero"`
	AlbumPrimaryImageTag         string                       `json:"AlbumPrimaryImageTag,omitzero"`
	SeriesPrimaryImageTag        string                       `json:"SeriesPrimaryImageTag,omitzero"`
	AlbumArtist                  string                       `json:"AlbumArtist,omitzero"`
	AlbumArtists                 []NameGuidPair               `json:"AlbumArtists,omitzero"`
	SeasonName                   string                       `json:"SeasonName,omitzero"`
	MediaStreams                 any                          `json:"MediaStreams,omitzero"`
	VideoType                    *string                      `json:"VideoType,omitzero"`
	PartCount                    *int                         `json:"PartCount,omitzero"`
	MediaSourceCount             *int                         `json:"MediaSourceCount,omitzero"`
	ImageTags                    map[string]string            `json:"ImageTags,omitzero"`
	BackdropImageTags            []string                     `json:"BackdropImageTags,omitzero"`
	ScreenshotImageTags          []string                     `json:"ScreenshotImageTags,omitzero"`
	ParentLogoImageTag           string                       `json:"ParentLogoImageTag,omitzero"`
	ParentArtItemId              *GuidN                       `json:"ParentArtItemId,omitzero"`
	ParentArtImageTag            string                       `json:"ParentArtImageTag,omitzero"`
	SeriesThumbImageTag          string                       `json:"SeriesThumbImageTag,omitzero"`
	ImageBlurHashes              map[string]map[string]string `json:"ImageBlurHashes,omitzero"`
	SeriesStudio                 string                       `json:"SeriesStudio,omitzero"`
	ParentThumbItemId            *GuidN                       `json:"ParentThumbItemId,omitzero"`
	ParentThumbImageTag          string                       `json:"ParentThumbImageTag,omitzero"`
	ParentPrimaryImageItemId     *GuidN                       `json:"ParentPrimaryImageItemId,omitzero"`
	ParentPrimaryImageTag        string                       `json:"ParentPrimaryImageTag,omitzero"`
	Chapters                     []ChapterInfo                `json:"Chapters,omitzero"`
	Trickplay                    map[string]map[string]any    `json:"Trickplay,omitzero"`
	LocationType                 *string                      `json:"LocationType,omitzero"`
	IsoType                      *string                      `json:"IsoType,omitzero"`
	MediaType                    string                       `json:"MediaType"`
	EndDate                      *string                      `json:"EndDate,omitzero"`
	LockedFields                 []string                     `json:"LockedFields,omitzero"`
	TrailerCount                 *int                         `json:"TrailerCount,omitzero"`
	MovieCount                   *int                         `json:"MovieCount,omitzero"`
	SeriesCount                  *int                         `json:"SeriesCount,omitzero"`
	ProgramCount                 *int                         `json:"ProgramCount,omitzero"`
	EpisodeCount                 *int                         `json:"EpisodeCount,omitzero"`
	SongCount                    *int                         `json:"SongCount,omitzero"`
	AlbumCount                   *int                         `json:"AlbumCount,omitzero"`
	ArtistCount                  *int                         `json:"ArtistCount,omitzero"`
	MusicVideoCount              *int                         `json:"MusicVideoCount,omitzero"`
	LockData                     *bool                        `json:"LockData,omitzero"`
	Width                        *int                         `json:"Width,omitzero"`
	Height                       *int                         `json:"Height,omitzero"`
	CameraMake                   string                       `json:"CameraMake,omitzero"`
	CameraModel                  string                       `json:"CameraModel,omitzero"`
	Software                     string                       `json:"Software,omitzero"`
	ExposureTime                 *float64                     `json:"ExposureTime,omitzero"`
	FocalLength                  *float64                     `json:"FocalLength,omitzero"`
	ImageOrientation             *string                      `json:"ImageOrientation,omitzero"`
	Aperture                     *float64                     `json:"Aperture,omitzero"`
	ShutterSpeed                 *float64                     `json:"ShutterSpeed,omitzero"`
	Latitude                     *float64                     `json:"Latitude,omitzero"`
	Longitude                    *float64                     `json:"Longitude,omitzero"`
	Altitude                     *float64                     `json:"Altitude,omitzero"`
	IsoSpeedRating               *int                         `json:"IsoSpeedRating,omitzero"`
	SeriesTimerId                string                       `json:"SeriesTimerId,omitzero"`
	ProgramId                    string                       `json:"ProgramId,omitzero"`
	ChannelPrimaryImageTag       string                       `json:"ChannelPrimaryImageTag,omitzero"`
	StartDate                    *string                      `json:"StartDate,omitzero"`
	CompletionPercentage         *float64                     `json:"CompletionPercentage,omitzero"`
	IsRepeat                     *bool                        `json:"IsRepeat,omitzero"`
	EpisodeTitle                 string                       `json:"EpisodeTitle,omitzero"`
	ChannelType                  *string                      `json:"ChannelType,omitzero"`
	Audio                        *string                      `json:"Audio,omitzero"`
	IsMovie                      *bool                        `json:"IsMovie,omitzero"`
	IsSports                     *bool                        `json:"IsSports,omitzero"`
	IsSeries                     *bool                        `json:"IsSeries,omitzero"`
	IsLive                       *bool                        `json:"IsLive,omitzero"`
	IsNews                       *bool                        `json:"IsNews,omitzero"`
	IsKids                       *bool                        `json:"IsKids,omitzero"`
	IsPremiere                   *bool                        `json:"IsPremiere,omitzero"`
	TimerId                      string                       `json:"TimerId,omitzero"`
	NormalizationGain            *float64                     `json:"NormalizationGain,omitzero"`
	CurrentProgram               *BaseItemDto                 `json:"CurrentProgram,omitzero"`
}

// UserItemDataDto is MediaBrowser.Model.Dto.UserItemDataDto.
type UserItemDataDto struct {
	Rating                *float64 `json:"Rating,omitzero"`
	PlayedPercentage      *float64 `json:"PlayedPercentage,omitzero"`
	UnplayedItemCount     *int     `json:"UnplayedItemCount,omitzero"`
	PlaybackPositionTicks int64    `json:"PlaybackPositionTicks"`
	PlayCount             int      `json:"PlayCount"`
	IsFavorite            bool     `json:"IsFavorite"`
	Likes                 *bool    `json:"Likes,omitzero"`
	LastPlayedDate        *string  `json:"LastPlayedDate,omitzero"`
	Played                bool     `json:"Played"`
	Key                   string   `json:"Key"`
	ItemId                string   `json:"ItemId"`
}

// UpdateUserItemDataDto is the body of POST /UserItems/{itemId}/UserData.
type UpdateUserItemDataDto struct {
	Rating                *float64 `json:"Rating"`
	PlayedPercentage      *float64 `json:"PlayedPercentage"`
	UnplayedItemCount     *int     `json:"UnplayedItemCount"`
	PlaybackPositionTicks *int64   `json:"PlaybackPositionTicks"`
	PlayCount             *int     `json:"PlayCount"`
	IsFavorite            *bool    `json:"IsFavorite"`
	Likes                 *bool    `json:"Likes"`
	LastPlayedDate        *string  `json:"LastPlayedDate"`
	Played                *bool    `json:"Played"`
	Key                   *string  `json:"Key"`
	ItemId                *string  `json:"ItemId"`
}

// BaseItemPerson is MediaBrowser.Model.Dto.BaseItemPerson.
type BaseItemPerson struct {
	Name            string                       `json:"Name,omitzero"`
	Id              string                       `json:"Id"`
	Role            string                       `json:"Role,omitzero"`
	Type            string                       `json:"Type"`
	PrimaryImageTag string                       `json:"PrimaryImageTag,omitzero"`
	ImageBlurHashes map[string]map[string]string `json:"ImageBlurHashes,omitzero"`
}

// NameGuidPair is MediaBrowser.Model.Dto.NameGuidPair.
type NameGuidPair struct {
	Name string `json:"Name,omitzero"`
	Id   string `json:"Id"`
}

// NameIdPair is MediaBrowser.Model.Dto.NameIdPair.
type NameIdPair struct {
	Name string `json:"Name,omitzero"`
	Id   string `json:"Id,omitzero"`
}

// ExternalUrl is MediaBrowser.Model.Entities.ExternalUrl.
type ExternalUrl struct {
	Name string `json:"Name,omitzero"`
	Url  string `json:"Url,omitzero"`
}

// MediaUrl is MediaBrowser.Model.Entities.MediaUrl.
type MediaUrl struct {
	Url  string `json:"Url,omitzero"`
	Name string `json:"Name,omitzero"`
}

// QueryResult is MediaBrowser.Model.Querying.QueryResult<T> (items,
// devices, activity log entries, ...).
type QueryResult[T any] struct {
	Items            []T `json:"Items"`
	TotalRecordCount int `json:"TotalRecordCount"`
	StartIndex       int `json:"StartIndex"`
}

// ThemeMediaResult is MediaBrowser.Model.Querying.ThemeMediaResult.
type ThemeMediaResult struct {
	Items            []BaseItemDto `json:"Items"`
	TotalRecordCount int           `json:"TotalRecordCount"`
	StartIndex       int           `json:"StartIndex"`
	OwnerId          string        `json:"OwnerId"`
}

// AllThemeMediaResult is MediaBrowser.Model.Querying.AllThemeMediaResult.
type AllThemeMediaResult struct {
	ThemeVideosResult     ThemeMediaResult `json:"ThemeVideosResult"`
	ThemeSongsResult      ThemeMediaResult `json:"ThemeSongsResult"`
	SoundtrackSongsResult ThemeMediaResult `json:"SoundtrackSongsResult"`
}

// ItemCounts is MediaBrowser.Model.Dto.ItemCounts.
type ItemCounts struct {
	MovieCount      int `json:"MovieCount"`
	SeriesCount     int `json:"SeriesCount"`
	EpisodeCount    int `json:"EpisodeCount"`
	ArtistCount     int `json:"ArtistCount"`
	ProgramCount    int `json:"ProgramCount"`
	TrailerCount    int `json:"TrailerCount"`
	SongCount       int `json:"SongCount"`
	AlbumCount      int `json:"AlbumCount"`
	MusicVideoCount int `json:"MusicVideoCount"`
	BoxSetCount     int `json:"BoxSetCount"`
	BookCount       int `json:"BookCount"`
	ItemCount       int `json:"ItemCount"`
}

// TotalItemCount mirrors ItemCounts.TotalItemCount().
func (c ItemCounts) TotalItemCount() int {
	return c.MovieCount + c.SeriesCount + c.EpisodeCount + c.ArtistCount + c.ProgramCount + c.TrailerCount + c.SongCount + c.AlbumCount + c.MusicVideoCount + c.BoxSetCount + c.BookCount
}

// SearchHint is MediaBrowser.Model.Search.SearchHint.
type SearchHint struct {
	ItemId                  string   `json:"ItemId"`
	Id                      string   `json:"Id"`
	Name                    string   `json:"Name,omitzero"`
	MatchedTerm             string   `json:"MatchedTerm,omitzero"`
	IndexNumber             *int     `json:"IndexNumber,omitzero"`
	ProductionYear          *int     `json:"ProductionYear,omitzero"`
	ParentIndexNumber       *int     `json:"ParentIndexNumber,omitzero"`
	PrimaryImageTag         string   `json:"PrimaryImageTag,omitzero"`
	ThumbImageTag           string   `json:"ThumbImageTag,omitzero"`
	ThumbImageItemId        string   `json:"ThumbImageItemId,omitzero"`
	BackdropImageTag        string   `json:"BackdropImageTag,omitzero"`
	BackdropImageItemId     string   `json:"BackdropImageItemId,omitzero"`
	Type                    string   `json:"Type"`
	IsFolder                *bool    `json:"IsFolder,omitzero"`
	RunTimeTicks            *int64   `json:"RunTimeTicks,omitzero"`
	MediaType               string   `json:"MediaType"`
	StartDate               *string  `json:"StartDate,omitzero"`
	EndDate                 *string  `json:"EndDate,omitzero"`
	Series                  string   `json:"Series,omitzero"`
	Status                  string   `json:"Status,omitzero"`
	Album                   string   `json:"Album,omitzero"`
	AlbumId                 *GuidN   `json:"AlbumId,omitzero"`
	AlbumArtist             string   `json:"AlbumArtist,omitzero"`
	Artists                 []string `json:"Artists"`
	SongCount               *int     `json:"SongCount,omitzero"`
	EpisodeCount            *int     `json:"EpisodeCount,omitzero"`
	ChannelId               *GuidN   `json:"ChannelId,omitzero"`
	ChannelName             string   `json:"ChannelName,omitzero"`
	PrimaryImageAspectRatio *float64 `json:"PrimaryImageAspectRatio,omitzero"`
}

// SearchHintResult is MediaBrowser.Model.Search.SearchHintResult.
type SearchHintResult struct {
	SearchHints      []SearchHint `json:"SearchHints"`
	TotalRecordCount int          `json:"TotalRecordCount"`
}

// QueryFiltersLegacy is MediaBrowser.Model.Querying.QueryFiltersLegacy.
type QueryFiltersLegacy struct {
	Genres          []string `json:"Genres"`
	Tags            []string `json:"Tags"`
	OfficialRatings []string `json:"OfficialRatings"`
	Years           []int    `json:"Years"`
}

// QueryFilters is MediaBrowser.Model.Querying.QueryFilters.
type QueryFilters struct {
	AudioLanguages    []NameValuePair `json:"AudioLanguages"`
	SubtitleLanguages []NameValuePair `json:"SubtitleLanguages"`
	Genres            []NameGuidPair  `json:"Genres"`
	Tags              []string        `json:"Tags"`
}

// RecommendationDto is MediaBrowser.Model.Dto.RecommendationDto.
type RecommendationDto struct {
	Items              []BaseItemDto `json:"Items"`
	RecommendationType string        `json:"RecommendationType"`
	BaselineItemName   string        `json:"BaselineItemName,omitzero"`
	CategoryId         string        `json:"CategoryId"`
}

// VirtualFolderInfo is MediaBrowser.Model.Entities.VirtualFolderInfo.
type VirtualFolderInfo struct {
	Name               string          `json:"Name,omitzero"`
	Locations          []string        `json:"Locations"`
	CollectionType     *string         `json:"CollectionType,omitzero"`
	LibraryOptions     *LibraryOptions `json:"LibraryOptions,omitzero"`
	ItemId             string          `json:"ItemId,omitzero"`
	PrimaryImageItemId string          `json:"PrimaryImageItemId,omitzero"`
	RefreshProgress    *float64        `json:"RefreshProgress,omitzero"`
	RefreshStatus      string          `json:"RefreshStatus,omitzero"`
}

// MediaPathInfo is MediaBrowser.Model.Configuration.MediaPathInfo.
type MediaPathInfo struct {
	Path string `json:"Path"`
}

// ImageOption is MediaBrowser.Model.Configuration.ImageOption.
type ImageOption struct {
	Type     string `json:"Type"`
	Limit    int    `json:"Limit"`
	MinWidth int    `json:"MinWidth"`
}

// TypeOptions is MediaBrowser.Model.Configuration.TypeOptions.
type TypeOptions struct {
	SimilarItemProviders     []string      `json:"SimilarItemProviders"`
	SimilarItemProviderOrder []string      `json:"SimilarItemProviderOrder"`
	Type                     string        `json:"Type,omitzero"`
	MetadataFetchers         []string      `json:"MetadataFetchers"`
	MetadataFetcherOrder     []string      `json:"MetadataFetcherOrder"`
	ImageFetchers            []string      `json:"ImageFetchers"`
	ImageFetcherOrder        []string      `json:"ImageFetcherOrder"`
	ImageOptions             []ImageOption `json:"ImageOptions"`
}

// LibraryOptions is MediaBrowser.Model.Configuration.LibraryOptions.
type LibraryOptions struct {
	Enabled                                 bool            `json:"Enabled"`
	EnablePhotos                            bool            `json:"EnablePhotos"`
	EnableRealtimeMonitor                   bool            `json:"EnableRealtimeMonitor"`
	EnableLUFSScan                          bool            `json:"EnableLUFSScan"`
	EnableChapterImageExtraction            bool            `json:"EnableChapterImageExtraction"`
	ExtractChapterImagesDuringLibraryScan   bool            `json:"ExtractChapterImagesDuringLibraryScan"`
	EnableTrickplayImageExtraction          bool            `json:"EnableTrickplayImageExtraction"`
	ExtractTrickplayImagesDuringLibraryScan bool            `json:"ExtractTrickplayImagesDuringLibraryScan"`
	PathInfos                               []MediaPathInfo `json:"PathInfos"`
	SaveLocalMetadata                       bool            `json:"SaveLocalMetadata"`
	EnableInternetProviders                 bool            `json:"EnableInternetProviders"`
	EnableAutomaticSeriesGrouping           bool            `json:"EnableAutomaticSeriesGrouping"`
	EnableEmbeddedTitles                    bool            `json:"EnableEmbeddedTitles"`
	EnableEmbeddedExtrasTitles              bool            `json:"EnableEmbeddedExtrasTitles"`
	EnableEmbeddedEpisodeInfos              bool            `json:"EnableEmbeddedEpisodeInfos"`
	AutomaticRefreshIntervalDays            int             `json:"AutomaticRefreshIntervalDays"`
	PreferredMetadataLanguage               string          `json:"PreferredMetadataLanguage,omitzero"`
	MetadataCountryCode                     string          `json:"MetadataCountryCode,omitzero"`
	SeasonZeroDisplayName                   string          `json:"SeasonZeroDisplayName"`
	MetadataSavers                          []string        `json:"MetadataSavers,omitzero"`
	DisabledLocalMetadataReaders            []string        `json:"DisabledLocalMetadataReaders"`
	LocalMetadataReaderOrder                []string        `json:"LocalMetadataReaderOrder,omitzero"`
	DisabledSubtitleFetchers                []string        `json:"DisabledSubtitleFetchers"`
	SubtitleFetcherOrder                    []string        `json:"SubtitleFetcherOrder"`
	DisabledMediaSegmentProviders           []string        `json:"DisabledMediaSegmentProviders"`
	MediaSegmentProviderOrder               []string        `json:"MediaSegmentProviderOrder"`
	SkipSubtitlesIfEmbeddedSubtitlesPresent bool            `json:"SkipSubtitlesIfEmbeddedSubtitlesPresent"`
	SkipSubtitlesIfAudioTrackMatches        bool            `json:"SkipSubtitlesIfAudioTrackMatches"`
	SubtitleDownloadLanguages               []string        `json:"SubtitleDownloadLanguages,omitzero"`
	RequirePerfectSubtitleMatch             bool            `json:"RequirePerfectSubtitleMatch"`
	SaveSubtitlesWithMedia                  bool            `json:"SaveSubtitlesWithMedia"`
	SaveLyricsWithMedia                     bool            `json:"SaveLyricsWithMedia"`
	SaveTrickplayWithMedia                  bool            `json:"SaveTrickplayWithMedia"`
	DisabledLyricFetchers                   []string        `json:"DisabledLyricFetchers"`
	LyricFetcherOrder                       []string        `json:"LyricFetcherOrder"`
	PreferNonstandardArtistsTag             bool            `json:"PreferNonstandardArtistsTag"`
	UseCustomTagDelimiters                  bool            `json:"UseCustomTagDelimiters"`
	CustomTagDelimiters                     []string        `json:"CustomTagDelimiters"`
	DelimiterWhitelist                      []string        `json:"DelimiterWhitelist"`
	AutomaticallyAddToCollection            bool            `json:"AutomaticallyAddToCollection"`
	AllowEmbeddedSubtitles                  string          `json:"AllowEmbeddedSubtitles"`
	TypeOptions                             []TypeOptions   `json:"TypeOptions"`
}

// NewLibraryOptions returns LibraryOptions with the C# constructor defaults.
func NewLibraryOptions() *LibraryOptions {
	return &LibraryOptions{
		Enabled:                          true,
		EnablePhotos:                     true,
		PathInfos:                        []MediaPathInfo{},
		EnableAutomaticSeriesGrouping:    true,
		SeasonZeroDisplayName:            "Specials",
		DisabledLocalMetadataReaders:     []string{},
		DisabledSubtitleFetchers:         []string{},
		SubtitleFetcherOrder:             []string{},
		DisabledMediaSegmentProviders:    []string{},
		MediaSegmentProviderOrder:        []string{},
		SkipSubtitlesIfAudioTrackMatches: true,
		RequirePerfectSubtitleMatch:      true,
		SaveSubtitlesWithMedia:           true,
		DisabledLyricFetchers:            []string{},
		LyricFetcherOrder:                []string{},
		CustomTagDelimiters:              []string{"/", "|", ";", "\\"},
		DelimiterWhitelist:               []string{},
		AllowEmbeddedSubtitles:           "AllowAll",
		TypeOptions:                      []TypeOptions{},
	}
}

// AddVirtualFolderDto is Jellyfin.Api.Models.LibraryStructureDto.AddVirtualFolderDto.
type AddVirtualFolderDto struct {
	LibraryOptions *LibraryOptions `json:"LibraryOptions"`
}

// MediaPathDto is Jellyfin.Api.Models.LibraryStructureDto.MediaPathDto.
type MediaPathDto struct {
	Name     string         `json:"Name"`
	Path     string         `json:"Path"`
	PathInfo *MediaPathInfo `json:"PathInfo"`
}

// UpdateMediaPathRequestDto is Jellyfin.Api.Models.LibraryStructureDto.UpdateMediaPathRequestDto.
type UpdateMediaPathRequestDto struct {
	Name     string        `json:"Name"`
	PathInfo MediaPathInfo `json:"PathInfo"`
}

// UpdateLibraryOptionsDto is Jellyfin.Api.Models.LibraryStructureDto.UpdateLibraryOptionsDto.
type UpdateLibraryOptionsDto struct {
	Id             string          `json:"Id"`
	LibraryOptions *LibraryOptions `json:"LibraryOptions"`
}

// LibraryOptionInfoDto is Jellyfin.Api.Models.LibraryDtos.LibraryOptionInfoDto.
type LibraryOptionInfoDto struct {
	Name           string `json:"Name,omitzero"`
	DefaultEnabled bool   `json:"DefaultEnabled"`
}

// LibraryTypeOptionsDto is Jellyfin.Api.Models.LibraryDtos.LibraryTypeOptionsDto.
type LibraryTypeOptionsDto struct {
	SimilarItemProviders []LibraryOptionInfoDto `json:"SimilarItemProviders"`
	Type                 string                 `json:"Type,omitzero"`
	MetadataFetchers     []LibraryOptionInfoDto `json:"MetadataFetchers"`
	ImageFetchers        []LibraryOptionInfoDto `json:"ImageFetchers"`
	SupportedImageTypes  []string               `json:"SupportedImageTypes"`
	DefaultImageOptions  []ImageOption          `json:"DefaultImageOptions"`
}

// LibraryOptionsResultDto is Jellyfin.Api.Models.LibraryDtos.LibraryOptionsResultDto.
type LibraryOptionsResultDto struct {
	MetadataSavers        []LibraryOptionInfoDto  `json:"MetadataSavers"`
	MetadataReaders       []LibraryOptionInfoDto  `json:"MetadataReaders"`
	SubtitleFetchers      []LibraryOptionInfoDto  `json:"SubtitleFetchers"`
	LyricFetchers         []LibraryOptionInfoDto  `json:"LyricFetchers"`
	MediaSegmentProviders []LibraryOptionInfoDto  `json:"MediaSegmentProviders"`
	TypeOptions           []LibraryTypeOptionsDto `json:"TypeOptions"`
}

// MediaUpdateInfoDto is Jellyfin.Api.Models.LibraryDtos.MediaUpdateInfoDto.
type MediaUpdateInfoDto struct {
	Updates []MediaUpdateInfoPathDto `json:"Updates"`
}

// MediaUpdateInfoPathDto is Jellyfin.Api.Models.LibraryDtos.MediaUpdateInfoPathDto.
type MediaUpdateInfoPathDto struct {
	Path       string `json:"Path"`
	UpdateType string `json:"UpdateType"`
}

// PlaylistUserPermissions is MediaBrowser.Model.Entities.PlaylistUserPermissions.
type PlaylistUserPermissions struct {
	UserId  string `json:"UserId"`
	CanEdit bool   `json:"CanEdit"`
}

// PlaylistDto is Jellyfin.Api.Models.PlaylistDtos.PlaylistDto.
type PlaylistDto struct {
	OpenAccess bool                      `json:"OpenAccess"`
	Shares     []PlaylistUserPermissions `json:"Shares"`
	ItemIds    []string                  `json:"ItemIds"`
}

// PlaylistCreationResult is MediaBrowser.Model.Playlists.PlaylistCreationResult.
type PlaylistCreationResult struct {
	Id string `json:"Id"`
}

// CollectionCreationResult is MediaBrowser.Model.Collections.CollectionCreationResult.
type CollectionCreationResult struct {
	Id string `json:"Id"`
}

// MetadataEditorInfo is MediaBrowser.Model.Dto.MetadataEditorInfo.
type MetadataEditorInfo struct {
	ParentalRatingOptions []ParentalRating `json:"ParentalRatingOptions"`
	Countries             any              `json:"Countries"`
	Cultures              any              `json:"Cultures"`
	ExternalIdInfos       []ExternalIdInfo `json:"ExternalIdInfos"`
	ContentType           *string          `json:"ContentType,omitzero"`
	ContentTypeOptions    []NameValuePair  `json:"ContentTypeOptions"`
}

// ParentalRating is MediaBrowser.Model.Entities.ParentalRating (defined
// with the localization data in jf).
type ParentalRating = jf.ParentalRating

// ExternalIdInfo is MediaBrowser.Model.Providers.ExternalIdInfo.
type ExternalIdInfo struct {
	Name            string  `json:"Name"`
	Key             string  `json:"Key"`
	Type            *string `json:"Type,omitzero"`
	UrlFormatString string  `json:"UrlFormatString,omitzero"`
}

// NameValuePair is MediaBrowser.Model.Dto.NameValuePair (jf owns it for
// ServerConfiguration.ContentTypes).
type NameValuePair = jf.NameValuePair
