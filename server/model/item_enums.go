// Port of the item enums: Jellyfin.Data/Enums/BaseItemKind.cs,
// ItemSortBy.cs, CollectionType.cs, MediaType.cs, PersonKind.cs and
// MediaBrowser.Model ItemFields, ImageType, ItemFilter, LocationType,
// VideoType, SeriesStatus, MetadataField, ExtraType, SortOrder.
// Enums travel as strings (JsonStringEnumConverter). Owned by the library agent.

package model

import "strings"

// BaseItemKind values.
const (
	KindAggregateFolder       = "AggregateFolder"
	KindAudio                 = "Audio"
	KindAudioBook             = "AudioBook"
	KindBasePluginFolder      = "BasePluginFolder"
	KindBook                  = "Book"
	KindBoxSet                = "BoxSet"
	KindChannel               = "Channel"
	KindChannelFolderItem     = "ChannelFolderItem"
	KindCollectionFolder      = "CollectionFolder"
	KindEpisode               = "Episode"
	KindFolder                = "Folder"
	KindGenre                 = "Genre"
	KindManualPlaylistsFolder = "ManualPlaylistsFolder"
	KindMovie                 = "Movie"
	KindLiveTvChannel         = "LiveTvChannel"
	KindLiveTvProgram         = "LiveTvProgram"
	KindMusicAlbum            = "MusicAlbum"
	KindMusicArtist           = "MusicArtist"
	KindMusicGenre            = "MusicGenre"
	KindMusicVideo            = "MusicVideo"
	KindPerson                = "Person"
	KindPhoto                 = "Photo"
	KindPhotoAlbum            = "PhotoAlbum"
	KindPlaylist              = "Playlist"
	KindPlaylistsFolder       = "PlaylistsFolder"
	KindProgram               = "Program"
	KindRecording             = "Recording"
	KindSeason                = "Season"
	KindSeries                = "Series"
	KindStudio                = "Studio"
	KindTrailer               = "Trailer"
	KindTvChannel             = "TvChannel"
	KindTvProgram             = "TvProgram"
	KindUserRootFolder        = "UserRootFolder"
	KindUserView              = "UserView"
	KindVideo                 = "Video"
	KindYear                  = "Year"
)

// BaseItemKinds lists every BaseItemKind in declaration order.
var BaseItemKinds = []string{KindAggregateFolder, KindAudio, KindAudioBook, KindBasePluginFolder, KindBook, KindBoxSet, KindChannel, KindChannelFolderItem, KindCollectionFolder, KindEpisode, KindFolder, KindGenre, KindManualPlaylistsFolder, KindMovie, KindLiveTvChannel, KindLiveTvProgram, KindMusicAlbum, KindMusicArtist, KindMusicGenre, KindMusicVideo, KindPerson, KindPhoto, KindPhotoAlbum, KindPlaylist, KindPlaylistsFolder, KindProgram, KindRecording, KindSeason, KindSeries, KindStudio, KindTrailer, KindTvChannel, KindTvProgram, KindUserRootFolder, KindUserView, KindVideo, KindYear}

// ItemSortBy values.
const (
	SortDefault              = "Default"
	SortAiredEpisodeOrder    = "AiredEpisodeOrder"
	SortAlbum                = "Album"
	SortAlbumArtist          = "AlbumArtist"
	SortArtist               = "Artist"
	SortDateCreated          = "DateCreated"
	SortOfficialRating       = "OfficialRating"
	SortDatePlayed           = "DatePlayed"
	SortPremiereDate         = "PremiereDate"
	SortStartDate            = "StartDate"
	SortSortName             = "SortName"
	SortName                 = "Name"
	SortRandom               = "Random"
	SortRuntime              = "Runtime"
	SortCommunityRating      = "CommunityRating"
	SortProductionYear       = "ProductionYear"
	SortPlayCount            = "PlayCount"
	SortCriticRating         = "CriticRating"
	SortIsFolder             = "IsFolder"
	SortIsUnplayed           = "IsUnplayed"
	SortIsPlayed             = "IsPlayed"
	SortSeriesSortName       = "SeriesSortName"
	SortVideoBitRate         = "VideoBitRate"
	SortAirTime              = "AirTime"
	SortStudio               = "Studio"
	SortIsFavoriteOrLiked    = "IsFavoriteOrLiked"
	SortDateLastContentAdded = "DateLastContentAdded"
	SortSeriesDatePlayed     = "SeriesDatePlayed"
	SortParentIndexNumber    = "ParentIndexNumber"
	SortIndexNumber          = "IndexNumber"
)

// ItemSortByValues lists every ItemSortBy.
var ItemSortByValues = []string{SortDefault, SortAiredEpisodeOrder, SortAlbum, SortAlbumArtist, SortArtist, SortDateCreated, SortOfficialRating, SortDatePlayed, SortPremiereDate, SortStartDate, SortSortName, SortName, SortRandom, SortRuntime, SortCommunityRating, SortProductionYear, SortPlayCount, SortCriticRating, SortIsFolder, SortIsUnplayed, SortIsPlayed, SortSeriesSortName, SortVideoBitRate, SortAirTime, SortStudio, SortIsFavoriteOrLiked, SortDateLastContentAdded, SortSeriesDatePlayed, SortParentIndexNumber, SortIndexNumber}

// SortOrder values.
const (
	Ascending  = "Ascending"
	Descending = "Descending"
)

// CollectionType values (lower-case, as serialized).
const (
	CollectionUnknown     = "unknown"
	CollectionMovies      = "movies"
	CollectionTvShows     = "tvshows"
	CollectionMusic       = "music"
	CollectionMusicVideos = "musicvideos"
	CollectionTrailers    = "trailers"
	CollectionHomeVideos  = "homevideos"
	CollectionBoxSets     = "boxsets"
	CollectionBooks       = "books"
	CollectionPhotos      = "photos"
	CollectionLiveTv      = "livetv"
	CollectionPlaylists   = "playlists"
	CollectionFolders     = "folders"
)

// MediaType values.
const (
	MediaUnknown = "Unknown"
	MediaVideo   = "Video"
	MediaAudio   = "Audio"
	MediaPhoto   = "Photo"
	MediaBook    = "Book"
)

// ItemFields values.
var ItemFieldValues = []string{"AirTime", "CanDelete", "CanDownload", "ChannelInfo", "Chapters", "Trickplay", "ChildCount", "CumulativeRunTimeTicks", "CustomRating", "DateCreated", "DateLastMediaAdded", "DisplayPreferencesId", "Etag", "ExternalUrls", "Genres", "ItemCounts", "MediaSourceCount", "MediaSources", "OriginalTitle", "Overview", "ParentId", "Path", "People", "PlayAccess", "ProductionLocations", "ProviderIds", "PrimaryImageAspectRatio", "RecursiveItemCount", "Settings", "SeriesStudio", "SortName", "SpecialEpisodeNumbers", "Studios", "Taglines", "Tags", "RemoteTrailers", "MediaStreams", "SeasonUserData", "DateLastRefreshed", "DateLastSaved", "RefreshState", "ChannelImage", "EnableMediaSourceDisplay", "Width", "Height", "ExtraIds", "LocalTrailerCount", "IsHD", "SpecialFeatureCount"}

// ItemFilter values.
const (
	FilterIsFolder          = "IsFolder"
	FilterIsNotFolder       = "IsNotFolder"
	FilterIsUnplayed        = "IsUnplayed"
	FilterIsPlayed          = "IsPlayed"
	FilterIsFavorite        = "IsFavorite"
	FilterIsResumable       = "IsResumable"
	FilterLikes             = "Likes"
	FilterDislikes          = "Dislikes"
	FilterIsFavoriteOrLikes = "IsFavoriteOrLikes"
)

// LocationType values.
const (
	LocationFileSystem = "FileSystem"
	LocationRemote     = "Remote"
	LocationVirtual    = "Virtual"
	LocationOffline    = "Offline"
)

// VideoType values.
var VideoTypes = []string{"VideoFile", "Iso", "Dvd", "BluRay"}

// SeriesStatus values.
var SeriesStatuses = []string{"Continuing", "Ended", "Unreleased"}

// MetadataField values (index = stored integer).
var MetadataFields = []string{"Cast", "Genres", "ProductionLocations", "Studios", "Tags", "Name", "Overview", "Runtime", "OfficialRating"}

// ExtraType values (index = stored integer, BaseItemExtraType).
var ExtraTypes = []string{"Unknown", "Clip", "Trailer", "BehindTheScenes", "DeletedScene", "Interview", "Scene", "Sample", "ThemeSong", "ThemeVideo", "Featurette", "Short"}

// PersonKind values.
var PersonKinds = []string{"Unknown", "Actor", "Director", "Composer", "Writer", "GuestStar", "Producer", "Conductor", "Lyricist", "Arranger", "Engineer", "Mixer", "Remixer", "Creator", "Artist", "AlbumArtist", "Author", "Illustrator", "Narrator", "Penciller", "Inker", "Colorist", "Letterer", "CoverArtist", "Editor", "Translator"}

// TrailerType values (index+1 = stored integer).
var TrailerTypes = []string{"ComingSoonToTheaters", "ComingSoonToDvd", "ComingSoonToStreaming", "Archive", "LocalTrailer"}

// ProgramAudio values (index = stored integer).
var ProgramAudios = []string{"Mono", "Stereo", "Dolby", "DolbyDigital", "Thx", "Atmos"}

// EnumIndex returns the index of name in values (case-insensitive), or -1.
func EnumIndex(values []string, name string) int {
	for i, v := range values {
		if strings.EqualFold(v, name) {
			return i
		}
	}
	return -1
}

// EnumName canonicalizes name against values (case-insensitive); "" if unknown.
func EnumName(values []string, name string) string {
	if i := EnumIndex(values, name); i >= 0 {
		return values[i]
	}
	return ""
}
