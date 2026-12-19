// Port of the EF Core item entities in
// src/Jellyfin.Database/Jellyfin.Database.Implementations/Entities and their
// SQLite mapping (src/Jellyfin.Database/Jellyfin.Database.Providers.Sqlite,
// Migrations/JellyfinDbModelSnapshot.cs): same table names, column names,
// keys and indexes.
//
// Differences from the EF database, on purpose:
//   - Guid columns hold 32-char lower-case hex ("N" format, as the API
//     writes them) instead of EF's upper-case dashed TEXT, so ids pass
//     between SQL and JSON without conversion. The placeholder item is
//     00000000000000000000000000000001.
//   - DateTime columns hold "yyyy-MM-dd HH:mm:ss.fffffff" UTC (EF's format
//     with all seven fraction digits, so text order equals time order).
//   - BaseItems.ParentId has no self foreign key (EF added one in
//     20250913211637): the scanner may save a child before its folder in a
//     separate batch. DeleteItem removes descendants explicitly.
//   - UserData.UserId has no foreign key to Users: the users table belongs
//     to the core package. Deleting a user removes its rows via
//     DeleteUserData.
//   - VirtualFolders replaces Jellyfin's on-disk root/default/<Name>
//     folders (*.mblink files and options.xml with LibraryOptions).
package library

import "github.com/amitbet/jellyfin-server/server/jf"

// PlaceholderID is BaseItemRepository.PlaceholderId: detached user data
// hangs off this item until the media comes back.
const PlaceholderID = "00000000000000000000000000000001"

func init() {
	jf.AddMigration("0100_library_schema", schemaSQL...)
	jf.AddDataMigration("1204_rating_levels", migrateRatingLevels)
	jf.AddMigration("1202_library_reads",
		`CREATE INDEX IF NOT EXISTS IX_UserData_Resume ON UserData(UserId,LastPlayedDate DESC,ItemId) WHERE PlaybackPositionTicks>0`,
		`CREATE INDEX IF NOT EXISTS IX_UserData_Recent ON UserData(UserId,Played,LastPlayedDate DESC,ItemId)`,
		`CREATE INDEX IF NOT EXISTS IX_BaseItems_Children ON BaseItems(ParentId,SortName,Id)`,
		`CREATE INDEX IF NOT EXISTS IX_BaseItems_Versions ON BaseItems(PrimaryVersionId) WHERE PrimaryVersionId IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS IX_MediaStreams_Language ON MediaStreamInfos(StreamType,Language,ItemId)`)
}

var schemaSQL = []string{
	`CREATE TABLE IF NOT EXISTS BaseItems (
	Id TEXT NOT NULL PRIMARY KEY,
	Type TEXT NOT NULL,
	Data TEXT,
	Path TEXT,
	StartDate TEXT,
	EndDate TEXT,
	ChannelId TEXT,
	IsMovie INTEGER NOT NULL DEFAULT 0,
	CommunityRating REAL,
	CustomRating TEXT,
	IndexNumber INTEGER,
	IsLocked INTEGER NOT NULL DEFAULT 0,
	Name TEXT,
	OfficialRating TEXT,
	MediaType TEXT,
	Overview TEXT,
	ParentIndexNumber INTEGER,
	PremiereDate TEXT,
	ProductionYear INTEGER,
	Genres TEXT,
	SortName TEXT,
	ForcedSortName TEXT,
	RunTimeTicks INTEGER,
	DateCreated TEXT,
	DateModified TEXT,
	IsSeries INTEGER NOT NULL DEFAULT 0,
	EpisodeTitle TEXT,
	IsRepeat INTEGER NOT NULL DEFAULT 0,
	PreferredMetadataLanguage TEXT,
	PreferredMetadataCountryCode TEXT,
	DateLastRefreshed TEXT,
	DateLastSaved TEXT,
	IsInMixedFolder INTEGER NOT NULL DEFAULT 0,
	Studios TEXT,
	ExternalServiceId TEXT,
	Tags TEXT,
	IsFolder INTEGER NOT NULL DEFAULT 0,
	InheritedParentalRatingValue INTEGER,
	InheritedParentalRatingSubValue INTEGER,
	UnratedType TEXT,
	CriticRating REAL,
	CleanName TEXT,
	PresentationUniqueKey TEXT,
	OriginalTitle TEXT,
	PrimaryVersionId TEXT,
	DateLastMediaAdded TEXT,
	Album TEXT,
	LUFS REAL,
	NormalizationGain REAL,
	IsVirtualItem INTEGER NOT NULL DEFAULT 0,
	SeriesName TEXT,
	SeasonName TEXT,
	ExternalSeriesId TEXT,
	Tagline TEXT,
	ProductionLocations TEXT,
	ExtraIds TEXT,
	TotalBitrate INTEGER,
	ExtraType INTEGER,
	Artists TEXT,
	AlbumArtists TEXT,
	ExternalId TEXT,
	SeriesPresentationUniqueKey TEXT,
	ShowId TEXT,
	OwnerId TEXT,
	Width INTEGER,
	Height INTEGER,
	Size INTEGER,
	Audio INTEGER,
	ParentId TEXT,
	TopParentId TEXT,
	SeasonId TEXT,
	SeriesId TEXT
)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_ParentId ON BaseItems (ParentId)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_Path ON BaseItems (Path)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_PresentationUniqueKey ON BaseItems (PresentationUniqueKey)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_TopParentId_Id ON BaseItems (TopParentId, Id)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_Type_TopParentId_Id ON BaseItems (Type, TopParentId, Id)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_Type_TopParentId_PresentationUniqueKey ON BaseItems (Type, TopParentId, PresentationUniqueKey)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_Type_TopParentId_StartDate ON BaseItems (Type, TopParentId, StartDate)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_Id_Type_IsFolder_IsVirtualItem ON BaseItems (Id, Type, IsFolder, IsVirtualItem)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_MediaType_TopParentId_IsVirtualItem_PresentationUniqueKey ON BaseItems (MediaType, TopParentId, IsVirtualItem, PresentationUniqueKey)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_Type_SeriesPresentationUniqueKey_IsFolder_IsVirtualItem ON BaseItems (Type, SeriesPresentationUniqueKey, IsFolder, IsVirtualItem)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_Type_SeriesPresentationUniqueKey_PresentationUniqueKey_SortName ON BaseItems (Type, SeriesPresentationUniqueKey, PresentationUniqueKey, SortName)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_IsFolder_TopParentId_IsVirtualItem_PresentationUniqueKey_DateCreated ON BaseItems (IsFolder, TopParentId, IsVirtualItem, PresentationUniqueKey, DateCreated)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItems_Type_TopParentId_IsVirtualItem_PresentationUniqueKey_DateCreated ON BaseItems (Type, TopParentId, IsVirtualItem, PresentationUniqueKey, DateCreated)`,
	`INSERT OR IGNORE INTO BaseItems (Id, Type, Name, IsFolder, IsInMixedFolder, IsLocked, IsMovie, IsRepeat, IsSeries, IsVirtualItem)
	VALUES ('` + PlaceholderID + `', 'PLACEHOLDER', 'This is a placeholder item for UserData that has been detacted from its original item', 0, 0, 0, 0, 0, 0, 0)`,

	`CREATE TABLE IF NOT EXISTS AncestorIds (
	ItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE,
	ParentItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE,
	PRIMARY KEY (ItemId, ParentItemId)
)`,
	`CREATE INDEX IF NOT EXISTS IX_AncestorIds_ParentItemId ON AncestorIds (ParentItemId)`,

	`CREATE TABLE IF NOT EXISTS AttachmentStreamInfos (
	ItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE,
	"Index" INTEGER NOT NULL,
	Codec TEXT,
	CodecTag TEXT,
	Comment TEXT,
	Filename TEXT,
	MimeType TEXT,
	PRIMARY KEY (ItemId, "Index")
)`,

	`CREATE TABLE IF NOT EXISTS BaseItemImageInfos (
	Id TEXT NOT NULL PRIMARY KEY,
	Path TEXT NOT NULL,
	DateModified TEXT,
	ImageType INTEGER NOT NULL,
	Width INTEGER NOT NULL,
	Height INTEGER NOT NULL,
	Blurhash BLOB,
	ItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE
)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItemImageInfos_ItemId ON BaseItemImageInfos (ItemId)`,

	`CREATE TABLE IF NOT EXISTS BaseItemMetadataFields (
	Id INTEGER NOT NULL,
	ItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE,
	PRIMARY KEY (Id, ItemId)
)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItemMetadataFields_ItemId ON BaseItemMetadataFields (ItemId)`,

	`CREATE TABLE IF NOT EXISTS BaseItemProviders (
	ItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE,
	ProviderId TEXT NOT NULL,
	ProviderValue TEXT NOT NULL,
	PRIMARY KEY (ItemId, ProviderId)
)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItemProviders_ProviderId_ProviderValue_ItemId ON BaseItemProviders (ProviderId, ProviderValue, ItemId)`,

	`CREATE TABLE IF NOT EXISTS BaseItemTrailerTypes (
	Id INTEGER NOT NULL,
	ItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE,
	PRIMARY KEY (Id, ItemId)
)`,
	`CREATE INDEX IF NOT EXISTS IX_BaseItemTrailerTypes_ItemId ON BaseItemTrailerTypes (ItemId)`,

	`CREATE TABLE IF NOT EXISTS Chapters (
	ItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE,
	ChapterIndex INTEGER NOT NULL,
	StartPositionTicks INTEGER NOT NULL,
	Name TEXT,
	ImagePath TEXT,
	ImageDateModified TEXT,
	PRIMARY KEY (ItemId, ChapterIndex)
)`,

	`CREATE TABLE IF NOT EXISTS ItemValues (
	ItemValueId TEXT NOT NULL PRIMARY KEY,
	Type INTEGER NOT NULL,
	Value TEXT NOT NULL,
	CleanValue TEXT NOT NULL
)`,
	`CREATE INDEX IF NOT EXISTS IX_ItemValues_Type_CleanValue ON ItemValues (Type, CleanValue)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS IX_ItemValues_Type_Value ON ItemValues (Type, Value)`,

	`CREATE TABLE IF NOT EXISTS ItemValuesMap (
	ItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE,
	ItemValueId TEXT NOT NULL REFERENCES ItemValues(ItemValueId) ON DELETE CASCADE,
	PRIMARY KEY (ItemValueId, ItemId)
)`,
	`CREATE INDEX IF NOT EXISTS IX_ItemValuesMap_ItemId ON ItemValuesMap (ItemId)`,

	`CREATE TABLE IF NOT EXISTS KeyframeData (
	ItemId TEXT NOT NULL PRIMARY KEY REFERENCES BaseItems(Id) ON DELETE CASCADE,
	TotalDuration INTEGER NOT NULL,
	KeyframeTicks TEXT
)`,

	`CREATE TABLE IF NOT EXISTS MediaSegments (
	Id TEXT NOT NULL PRIMARY KEY,
	ItemId TEXT NOT NULL,
	Type INTEGER NOT NULL,
	EndTicks INTEGER NOT NULL,
	StartTicks INTEGER NOT NULL,
	SegmentProviderId TEXT NOT NULL
)`,

	`CREATE TABLE IF NOT EXISTS MediaStreamInfos (
	ItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE,
	StreamIndex INTEGER NOT NULL,
	StreamType INTEGER NOT NULL,
	Codec TEXT,
	Language TEXT,
	ChannelLayout TEXT,
	Profile TEXT,
	AspectRatio TEXT,
	Path TEXT,
	IsInterlaced INTEGER,
	BitRate INTEGER,
	Channels INTEGER,
	SampleRate INTEGER,
	IsDefault INTEGER NOT NULL,
	IsForced INTEGER NOT NULL,
	IsExternal INTEGER NOT NULL,
	Height INTEGER,
	Width INTEGER,
	AverageFrameRate REAL,
	RealFrameRate REAL,
	Level REAL,
	PixelFormat TEXT,
	BitDepth INTEGER,
	IsAnamorphic INTEGER,
	RefFrames INTEGER,
	CodecTag TEXT,
	Comment TEXT,
	NalLengthSize TEXT,
	IsAvc INTEGER,
	Title TEXT,
	TimeBase TEXT,
	CodecTimeBase TEXT,
	ColorPrimaries TEXT,
	ColorSpace TEXT,
	ColorTransfer TEXT,
	DvVersionMajor INTEGER,
	DvVersionMinor INTEGER,
	DvProfile INTEGER,
	DvLevel INTEGER,
	RpuPresentFlag INTEGER,
	ElPresentFlag INTEGER,
	BlPresentFlag INTEGER,
	DvBlSignalCompatibilityId INTEGER,
	IsHearingImpaired INTEGER,
	Rotation INTEGER,
	KeyFrames TEXT,
	Hdr10PlusPresentFlag INTEGER,
	PRIMARY KEY (ItemId, StreamIndex)
)`,
	`CREATE INDEX IF NOT EXISTS IX_MediaStreamInfos_StreamIndex ON MediaStreamInfos (StreamIndex)`,
	`CREATE INDEX IF NOT EXISTS IX_MediaStreamInfos_StreamType ON MediaStreamInfos (StreamType)`,
	`CREATE INDEX IF NOT EXISTS IX_MediaStreamInfos_StreamIndex_StreamType ON MediaStreamInfos (StreamIndex, StreamType)`,
	`CREATE INDEX IF NOT EXISTS IX_MediaStreamInfos_StreamIndex_StreamType_Language ON MediaStreamInfos (StreamIndex, StreamType, Language)`,

	`CREATE TABLE IF NOT EXISTS Peoples (
	Id TEXT NOT NULL PRIMARY KEY,
	Name TEXT NOT NULL,
	PersonType TEXT
)`,
	`CREATE INDEX IF NOT EXISTS IX_Peoples_Name ON Peoples (Name)`,

	`CREATE TABLE IF NOT EXISTS PeopleBaseItemMap (
	ItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE,
	PeopleId TEXT NOT NULL REFERENCES Peoples(Id) ON DELETE CASCADE,
	Role TEXT NOT NULL DEFAULT '',
	SortOrder INTEGER,
	ListOrder INTEGER,
	PRIMARY KEY (ItemId, PeopleId, Role)
)`,
	`CREATE INDEX IF NOT EXISTS IX_PeopleBaseItemMap_PeopleId ON PeopleBaseItemMap (PeopleId)`,
	`CREATE INDEX IF NOT EXISTS IX_PeopleBaseItemMap_ItemId_ListOrder ON PeopleBaseItemMap (ItemId, ListOrder)`,
	`CREATE INDEX IF NOT EXISTS IX_PeopleBaseItemMap_ItemId_SortOrder ON PeopleBaseItemMap (ItemId, SortOrder)`,

	`CREATE TABLE IF NOT EXISTS TrickplayInfos (
	ItemId TEXT NOT NULL,
	Width INTEGER NOT NULL,
	Height INTEGER NOT NULL,
	TileWidth INTEGER NOT NULL,
	TileHeight INTEGER NOT NULL,
	ThumbnailCount INTEGER NOT NULL,
	Interval INTEGER NOT NULL,
	Bandwidth INTEGER NOT NULL,
	PRIMARY KEY (ItemId, Width)
)`,

	`CREATE TABLE IF NOT EXISTS UserData (
	CustomDataKey TEXT NOT NULL,
	UserId TEXT NOT NULL,
	ItemId TEXT NOT NULL REFERENCES BaseItems(Id) ON DELETE CASCADE,
	Rating REAL,
	PlaybackPositionTicks INTEGER NOT NULL DEFAULT 0,
	PlayCount INTEGER NOT NULL DEFAULT 0,
	IsFavorite INTEGER NOT NULL DEFAULT 0,
	LastPlayedDate TEXT,
	Played INTEGER NOT NULL DEFAULT 0,
	AudioStreamIndex INTEGER,
	SubtitleStreamIndex INTEGER,
	Likes INTEGER,
	RetentionDate TEXT,
	PRIMARY KEY (ItemId, UserId, CustomDataKey)
)`,
	`CREATE INDEX IF NOT EXISTS IX_UserData_UserId ON UserData (UserId)`,
	`CREATE INDEX IF NOT EXISTS IX_UserData_ItemId_UserId_IsFavorite ON UserData (ItemId, UserId, IsFavorite)`,
	`CREATE INDEX IF NOT EXISTS IX_UserData_ItemId_UserId_LastPlayedDate ON UserData (ItemId, UserId, LastPlayedDate)`,
	`CREATE INDEX IF NOT EXISTS IX_UserData_ItemId_UserId_PlaybackPositionTicks ON UserData (ItemId, UserId, PlaybackPositionTicks)`,
	`CREATE INDEX IF NOT EXISTS IX_UserData_ItemId_UserId_Played ON UserData (ItemId, UserId, Played)`,

	// Library folders. Jellyfin keeps these on disk under
	// root/default/<Name>/ (*.mblink per path, options.xml = LibraryOptions).
	// Id is the CollectionFolder item id.
	`CREATE TABLE IF NOT EXISTS VirtualFolders (
	Id TEXT NOT NULL PRIMARY KEY,
	Name TEXT NOT NULL UNIQUE COLLATE NOCASE,
	CollectionType TEXT,
	Locations TEXT NOT NULL DEFAULT '[]',
	LibraryOptions TEXT NOT NULL DEFAULT '{}',
	DateCreated TEXT NOT NULL,
	RefreshStatus TEXT,
	RefreshProgress REAL
)`,
}

// MigrateRatingLevels recalculates each distinct rating once. Preserve inherited
// values on items without their own rating, and honor custom overrides.
func migrateRatingLevels() error {
	const rating = "coalesce(nullif(CustomRating,''),OfficialRating)"
	return InTx(func() error {
		if _, err := jf.Exec("CREATE TEMP TABLE RatingLevels (Rating TEXT PRIMARY KEY, Score INTEGER, SubScore INTEGER)"); err != nil {
			return err
		}
		if _, err := jf.Exec("INSERT OR IGNORE INTO RatingLevels(Rating) SELECT " + rating + " FROM BaseItems WHERE " + rating + "<>''"); err != nil {
			return err
		}
		country := jf.ServerConfig().MetadataCountryCode
		last := ""
		for {
			var rows []struct{ Rating string }
			if err := jf.QueryRows(&rows, "SELECT Rating FROM RatingLevels WHERE Rating>? ORDER BY Rating LIMIT 256", last); err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			for _, row := range rows {
				last = row.Rating
				if score := jf.GetRatingScore(last, country); score != nil {
					if _, err := jf.Exec("UPDATE RatingLevels SET Score=?,SubScore=? WHERE Rating=?", score.Score, nullInt(score.SubScore), last); err != nil {
						return err
					}
				}
			}
		}
		if _, err := jf.Exec("UPDATE BaseItems SET (InheritedParentalRatingValue,InheritedParentalRatingSubValue)=(SELECT Score,SubScore FROM RatingLevels WHERE Rating=" + rating + ") WHERE " + rating + "<>''"); err != nil {
			return err
		}
		_, err := jf.Exec("DROP TABLE RatingLevels")
		return err
	})
}
