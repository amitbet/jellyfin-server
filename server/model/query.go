// Port of MediaBrowser.Controller/Entities/InternalItemsQuery.cs and
// MediaBrowser.Controller/Dto/DtoOptions.cs. Owned by the library agent.
//
// Ids are 32-char lower-hex strings. Enum values are their C# names
// (model.Kind*, model.Sort*, ...). Nullable C# values are pointers.

package model

import (
	"github.com/amitbet/jellyfin-server/server/jf"
	"slices"
	"strings"
	"time"
)

// OrderBy is one (ItemSortBy, SortOrder) pair.
type OrderBy struct {
	SortBy string // ItemSortBy
	Order  string // Ascending | Descending
}

// RatingScore is MediaBrowser.Model.Entities.ParentalRatingScore.
type RatingScore = jf.RatingScore

// InternalItemsQuery is the library query object.
type InternalItemsQuery struct {
	IncludeVersions bool
	Recursive       bool
	StartIndex      *int
	Limit           *int
	// UserID scopes user data filters/sorts and parental control. The
	// library package fills the user's policy from it (library.UserInfo).
	UserID string

	IsFolder           *bool
	IsFavorite         *bool
	IsFavoriteOrLiked  *bool
	IsLiked            *bool
	IsPlayed           *bool
	IsResumable        *bool
	IncludeItemsByName *bool

	MediaTypes           []string
	IncludeItemTypes     []string
	ExcludeItemTypes     []string
	ExcludeTags          []string
	ExcludeInheritedTags []string
	IncludeInheritedTags []string
	Genres               []string

	IsSpecialSeason     *bool
	IsMissing           *bool
	IsUnaired           *bool
	CollapseBoxSetItems *bool

	NameStartsWithOrGreater string
	NameStartsWith          string
	NameLessThan            string
	NameContains            string
	MinSortName             string
	PresentationUniqueKey   string
	Path                    string
	Name                    string
	UseRawName              *bool
	Person                  string
	PersonIds               []string
	ItemIds                 []string
	// AllowedTopParentIds limits an ItemIds query to items in these
	// libraries (physical folder ids) or with no library (box sets,
	// playlists, people...); set for users by AddUserToQuery. Not upstream.
	AllowedTopParentIds []string
	ExcludeItemIds      []string
	AdjacentTo          string
	PersonTypes         []string

	Is3D              *bool
	IsHD              *bool
	IsLocked          *bool
	IsPlaceHolder     *bool
	HasImdbId         *bool
	HasOverview       *bool
	HasTmdbId         *bool
	HasOfficialRating *bool
	HasTvdbId         *bool
	HasThemeSong      *bool
	HasThemeVideo     *bool
	HasSubtitles      *bool
	HasSpecialFeature *bool
	HasTrailer        *bool
	HasParentalRating *bool

	AudioLanguages    []string
	SubtitleLanguages []string
	StudioIds         []string
	GenreIds          []string
	ImageTypes        []string
	VideoTypes        []string
	BlockUnratedItems []string
	Years             []int
	Tags              []string
	OfficialRatings   []string

	MinPremiereDate *time.Time
	MaxPremiereDate *time.Time
	MinStartDate    *time.Time
	MaxStartDate    *time.Time
	MinEndDate      *time.Time
	MaxEndDate      *time.Time
	IsAiring        *bool
	IsMovie         *bool
	IsSports        *bool
	IsKids          *bool
	IsNews          *bool
	IsSeries        *bool

	MinIndexNumber                         *int
	MinParentAndIndexNumber                *[2]int // (ParentIndexNumber, IndexNumber)
	AiredDuringSeason                      *int
	MinCriticRating                        *float64
	MinCommunityRating                     *float64
	ChannelIds                             []string
	ParentIndexNumber                      *int
	ParentIndexNumberNotEquals             *int
	IndexNumber                            *int
	MinParentalRating                      *RatingScore
	MaxParentalRating                      *RatingScore
	HasDeadParentId                        *bool
	IsVirtualItem                          *bool
	ParentId                               string
	ParentType                             string
	AncestorIds                            []string
	TopParentIds                           []string
	TrailerTypes                           []string
	SeriesStatuses                         []string
	ExternalSeriesId                       string
	ExternalId                             string
	AlbumIds                               []string
	ArtistIds                              []string
	ExcludeArtistIds                       []string
	AncestorWithPresentationUniqueKey      string
	SeriesPresentationUniqueKey            string
	GroupByPresentationUniqueKey           bool
	GroupBySeriesPresentationUniqueKey     bool
	EnableTotalRecordCount                 bool
	ForceDirect                            bool
	ExcludeProviderIds                     map[string]string
	EnableGroupByMetadataKey               bool
	HasChapterImages                       *bool
	OrderBy                                []OrderBy
	MinDateCreated                         *time.Time
	MinDateLastSaved                       *time.Time
	MinDateLastSavedForUser                *time.Time
	DtoOptions                             DtoOptions
	HasNoAudioTrackWithLanguage            string
	HasNoInternalSubtitleTrackWithLanguage string
	HasNoExternalSubtitleTrackWithLanguage string
	HasNoSubtitleTrackWithLanguage         string
	IsDeadArtist                           *bool
	IsDeadStudio                           *bool
	IsDeadGenre                            *bool
	IsDeadPerson                           *bool
	DisplayAlbumFolders                    *bool
	HasAnyProviderId                       map[string]string
	AlbumArtistIds                         []string
	BoxSetLibraryFolders                   []string
	ContributingArtistIds                  []string
	HasAired                               *bool
	HasOwnerId                             *bool
	Is4K                                   *bool
	MaxHeight                              *int
	MaxWidth                               *int
	MinHeight                              *int
	MinWidth                               *int
	SearchTerm                             string
	SkipDeserialization                    bool
}

// NewQuery returns an InternalItemsQuery with the C# constructor defaults.
func NewQuery() *InternalItemsQuery {
	return &InternalItemsQuery{
		EnableTotalRecordCount:       true,
		GroupByPresentationUniqueKey: true,
		DtoOptions:                   NewDtoOptions(true),
	}
}

// HasInclude reports whether kind is in IncludeItemTypes.
func (q *InternalItemsQuery) HasInclude(kind string) bool {
	return slices.Contains(q.IncludeItemTypes, kind)
}

// HasExclude reports whether kind is in ExcludeItemTypes.
func (q *InternalItemsQuery) HasExclude(kind string) bool {
	return slices.Contains(q.ExcludeItemTypes, kind)
}

// HasSort reports whether sortBy is one of the orderings.
func (q *InternalItemsQuery) HasSort(sortBy string) bool {
	for _, o := range q.OrderBy {
		if o.SortBy == sortBy {
			return true
		}
	}
	return false
}

// DtoOptions is MediaBrowser.Controller.Dto.DtoOptions.
type DtoOptions struct {
	Fields         []string
	ImageTypes     []string
	ImageTypeLimit int
	EnableImages   bool
	EnableUserData bool
}

// NewDtoOptions returns DtoOptions(allFields).
func NewDtoOptions(allFields bool) DtoOptions {
	o := DtoOptions{ImageTypeLimit: int(^uint32(0) >> 1), EnableImages: true, EnableUserData: true, ImageTypes: ImageTypeNames}
	if allFields {
		for _, f := range ItemFieldValues {
			if f != "SeasonUserData" && f != "RefreshState" {
				o.Fields = append(o.Fields, f)
			}
		}
	} else {
		o.Fields = []string{}
	}
	return o
}

// ContainsField is DtoOptions.ContainsField.
func (o DtoOptions) ContainsField(field string) bool {
	for _, f := range o.Fields {
		if strings.EqualFold(f, field) {
			return true
		}
	}
	return false
}

// GetImageLimit is DtoOptions.GetImageLimit.
func (o DtoOptions) GetImageLimit(imageType string) int {
	if o.EnableImages && slices.Contains(o.ImageTypes, imageType) {
		return o.ImageTypeLimit
	}
	return 0
}
