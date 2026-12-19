// Low-level item persistence: the BaseItemEntity row mapping of
// Jellyfin.Server.Implementations/Item/BaseItemRepository.cs (Map(entity)
// and Map(dto)) plus transaction and IN-list helpers.
package library

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// txDepth lets store functions nest inside a caller's transaction (the
// scanner wraps SaveItems and its cursor update in one transaction).
var txDepth int

// InTx runs fn in a transaction. Nested calls (and calls made while the
// caller already holds a transaction opened with jf.Tx) join it.
func InTx(fn func() error) error {
	if txDepth > 0 {
		txDepth++
		defer func() { txDepth-- }()
		return fn()
	}
	if _, err := jf.Exec(`BEGIN IMMEDIATE`); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "within a transaction") {
			// the caller owns the transaction
			txDepth++
			defer func() { txDepth-- }()
			return fn()
		}
		return err
	}
	txDepth++
	err := fn()
	txDepth--
	if err != nil {
		_, _ = jf.Exec(`ROLLBACK`)
		return err
	}
	_, err = jf.Exec(`COMMIT`)
	return err
}

// inList returns "?,?,?" and the args for an IN (...) clause.
func inList[T any](values []T) (string, []any) {
	if len(values) == 0 {
		return "NULL", nil
	}
	args := make([]any, len(values))
	for i, v := range values {
		args[i] = v
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(values)), ","), args
}

func b2i(b bool) int { return jf.B(b) }

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullI64(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullF(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func joinPipe(values []string) any {
	if values == nil {
		return nil
	}
	return strings.Join(values, "|")
}

func splitPipe(p *string, removeEmpty bool) []string {
	if p == nil || (removeEmpty && strings.TrimSpace(*p) == "") {
		return []string{}
	}
	if *p == "" {
		return []string{}
	}
	parts := strings.Split(*p, "|")
	if removeEmpty {
		out := parts[:0]
		for _, s := range parts {
			if s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return parts
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func i64ToInt(p *int64) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}

// itemCols is the BaseItems column list every item SELECT uses.
const itemCols = `Id, Type, Data, Path, StartDate, EndDate, ChannelId, IsMovie, CommunityRating, CustomRating, IndexNumber, IsLocked, Name, OfficialRating, MediaType, Overview, ParentIndexNumber, PremiereDate, ProductionYear, Genres, SortName, ForcedSortName, RunTimeTicks, DateCreated, DateModified, IsSeries, EpisodeTitle, IsRepeat, PreferredMetadataLanguage, PreferredMetadataCountryCode, DateLastRefreshed, DateLastSaved, IsInMixedFolder, Studios, ExternalServiceId, Tags, IsFolder, InheritedParentalRatingValue, InheritedParentalRatingSubValue, UnratedType, CriticRating, CleanName, PresentationUniqueKey, OriginalTitle, PrimaryVersionId, DateLastMediaAdded, Album, LUFS, NormalizationGain, IsVirtualItem, SeriesName, SeasonName, ExternalSeriesId, Tagline, ProductionLocations, ExtraIds, TotalBitrate, ExtraType, Artists, AlbumArtists, ExternalId, SeriesPresentationUniqueKey, ShowId, OwnerId, Width, Height, Size, Audio, ParentId, TopParentId, SeasonId, SeriesId`

type itemRow struct {
	Id                              string   `json:"Id"`
	Type                            string   `json:"Type"`
	Data                            *string  `json:"Data"`
	Path                            *string  `json:"Path"`
	StartDate                       *string  `json:"StartDate"`
	EndDate                         *string  `json:"EndDate"`
	ChannelId                       *string  `json:"ChannelId"`
	IsMovie                         jf.Bool  `json:"IsMovie"`
	CommunityRating                 *float64 `json:"CommunityRating"`
	CustomRating                    *string  `json:"CustomRating"`
	IndexNumber                     *int64   `json:"IndexNumber"`
	IsLocked                        jf.Bool  `json:"IsLocked"`
	Name                            *string  `json:"Name"`
	OfficialRating                  *string  `json:"OfficialRating"`
	MediaType                       *string  `json:"MediaType"`
	Overview                        *string  `json:"Overview"`
	ParentIndexNumber               *int64   `json:"ParentIndexNumber"`
	PremiereDate                    *string  `json:"PremiereDate"`
	ProductionYear                  *int64   `json:"ProductionYear"`
	Genres                          *string  `json:"Genres"`
	SortName                        *string  `json:"SortName"`
	ForcedSortName                  *string  `json:"ForcedSortName"`
	RunTimeTicks                    *int64   `json:"RunTimeTicks"`
	DateCreated                     *string  `json:"DateCreated"`
	DateModified                    *string  `json:"DateModified"`
	IsSeries                        jf.Bool  `json:"IsSeries"`
	EpisodeTitle                    *string  `json:"EpisodeTitle"`
	IsRepeat                        jf.Bool  `json:"IsRepeat"`
	PreferredMetadataLanguage       *string  `json:"PreferredMetadataLanguage"`
	PreferredMetadataCountryCode    *string  `json:"PreferredMetadataCountryCode"`
	DateLastRefreshed               *string  `json:"DateLastRefreshed"`
	DateLastSaved                   *string  `json:"DateLastSaved"`
	IsInMixedFolder                 jf.Bool  `json:"IsInMixedFolder"`
	Studios                         *string  `json:"Studios"`
	ExternalServiceId               *string  `json:"ExternalServiceId"`
	Tags                            *string  `json:"Tags"`
	IsFolder                        jf.Bool  `json:"IsFolder"`
	InheritedParentalRatingValue    *int64   `json:"InheritedParentalRatingValue"`
	InheritedParentalRatingSubValue *int64   `json:"InheritedParentalRatingSubValue"`
	UnratedType                     *string  `json:"UnratedType"`
	CriticRating                    *float64 `json:"CriticRating"`
	CleanName                       *string  `json:"CleanName"`
	PresentationUniqueKey           *string  `json:"PresentationUniqueKey"`
	OriginalTitle                   *string  `json:"OriginalTitle"`
	PrimaryVersionId                *string  `json:"PrimaryVersionId"`
	DateLastMediaAdded              *string  `json:"DateLastMediaAdded"`
	Album                           *string  `json:"Album"`
	LUFS                            *float64 `json:"LUFS"`
	NormalizationGain               *float64 `json:"NormalizationGain"`
	IsVirtualItem                   jf.Bool  `json:"IsVirtualItem"`
	SeriesName                      *string  `json:"SeriesName"`
	SeasonName                      *string  `json:"SeasonName"`
	ExternalSeriesId                *string  `json:"ExternalSeriesId"`
	Tagline                         *string  `json:"Tagline"`
	ProductionLocations             *string  `json:"ProductionLocations"`
	ExtraIds                        *string  `json:"ExtraIds"`
	TotalBitrate                    *int64   `json:"TotalBitrate"`
	ExtraType                       *int64   `json:"ExtraType"`
	Artists                         *string  `json:"Artists"`
	AlbumArtists                    *string  `json:"AlbumArtists"`
	ExternalId                      *string  `json:"ExternalId"`
	SeriesPresentationUniqueKey     *string  `json:"SeriesPresentationUniqueKey"`
	ShowId                          *string  `json:"ShowId"`
	OwnerId                         *string  `json:"OwnerId"`
	Width                           *int64   `json:"Width"`
	Height                          *int64   `json:"Height"`
	Size                            *int64   `json:"Size"`
	Audio                           *int64   `json:"Audio"`
	ParentId                        *string  `json:"ParentId"`
	TopParentId                     *string  `json:"TopParentId"`
	SeasonId                        *string  `json:"SeasonId"`
	SeriesId                        *string  `json:"SeriesId"`
}

func (r *itemRow) toItem() *Item {
	it := &Item{
		ID: r.Id, Kind: KindOf(r.Type), Path: str(r.Path),
		StartDate: parseDBTime(r.StartDate), EndDate: parseDBTime(r.EndDate),
		ChannelID: str(r.ChannelId), IsMovie: bool(r.IsMovie), CommunityRating: r.CommunityRating,
		CustomRating: str(r.CustomRating), IndexNumber: i64ToInt(r.IndexNumber), IsLocked: bool(r.IsLocked),
		Name: str(r.Name), OfficialRating: str(r.OfficialRating), MediaType: str(r.MediaType), Overview: str(r.Overview),
		ParentIndexNumber: i64ToInt(r.ParentIndexNumber), PremiereDate: parseDBTime(r.PremiereDate),
		ProductionYear: i64ToInt(r.ProductionYear), Genres: splitPipe(r.Genres, true), SortName: str(r.SortName),
		ForcedSortName: str(r.ForcedSortName), RunTimeTicks: r.RunTimeTicks, DateCreated: parseDBTime(r.DateCreated),
		DateModified: parseDBTime(r.DateModified), IsSeries: bool(r.IsSeries), EpisodeTitle: str(r.EpisodeTitle),
		IsRepeat: bool(r.IsRepeat), PreferredMetadataLanguage: str(r.PreferredMetadataLanguage),
		PreferredMetadataCountryCode: str(r.PreferredMetadataCountryCode), DateLastRefreshed: parseDBTime(r.DateLastRefreshed),
		DateLastSaved: parseDBTime(r.DateLastSaved), IsInMixedFolder: bool(r.IsInMixedFolder), Studios: splitPipe(r.Studios, false),
		ExternalServiceID: str(r.ExternalServiceId), Tags: splitPipe(r.Tags, true), IsFolder: bool(r.IsFolder),
		InheritedParentalRatingValue: i64ToInt(r.InheritedParentalRatingValue), InheritedParentalRatingSubValue: i64ToInt(r.InheritedParentalRatingSubValue),
		UnratedType: str(r.UnratedType), CriticRating: r.CriticRating, CleanName: str(r.CleanName),
		PresentationUniqueKey: str(r.PresentationUniqueKey), OriginalTitle: str(r.OriginalTitle), PrimaryVersionID: str(r.PrimaryVersionId),
		DateLastMediaAdded: parseDBTime(r.DateLastMediaAdded), Album: str(r.Album), LUFS: r.LUFS, NormalizationGain: r.NormalizationGain,
		IsVirtualItem: bool(r.IsVirtualItem), SeriesName: str(r.SeriesName), SeasonName: str(r.SeasonName),
		ExternalSeriesID: str(r.ExternalSeriesId), Tagline: str(r.Tagline), ProductionLocations: splitPipe(r.ProductionLocations, true),
		ExtraIDs: splitPipe(r.ExtraIds, true), TotalBitrate: i64ToInt(r.TotalBitrate), Artists: splitPipe(r.Artists, true),
		AlbumArtists: splitPipe(r.AlbumArtists, true), ExternalID: str(r.ExternalId), SeriesPresentationUniqueKey: str(r.SeriesPresentationUniqueKey),
		ShowID: str(r.ShowId), Width: i64ToInt(r.Width), Height: i64ToInt(r.Height), Size: r.Size,
		ParentID: str(r.ParentId), TopParentID: str(r.TopParentId), SeasonID: str(r.SeasonId), SeriesID: str(r.SeriesId),
	}
	if r.OwnerId != nil && !IsEmptyID(*r.OwnerId) {
		it.OwnerID = NormalizeID(*r.OwnerId)
	}
	if IsEmptyID(it.ChannelID) {
		it.ChannelID = ""
	}
	if r.ExtraType != nil && int(*r.ExtraType) < len(model.ExtraTypes) {
		it.ExtraType = model.ExtraTypes[*r.ExtraType]
	}
	if r.Audio != nil && int(*r.Audio) < len(model.ProgramAudios) {
		it.Audio = model.ProgramAudios[*r.Audio]
	}
	if r.Data != nil && *r.Data != "" {
		_ = json.Unmarshal([]byte(*r.Data), &it.Data)
	}
	return it
}

// prepareForSave fills the computed columns (BaseItemRepository.Map(dto)
// and the BaseItem getters it reads).
func (it *Item) prepareForSave() {
	if it.MediaType == "" {
		it.MediaType = DefaultMediaType(it.Kind)
	}
	it.CleanName = CleanValue(it.Name)
	if it.PresentationUniqueKey == "" {
		it.PresentationUniqueKey = it.ID
	}
	if it.ForcedSortName != "" {
		it.SortName = strings.ToLower(ModifySortChunks(it.ForcedSortName))
	} else {
		it.SortName = itemSortName(it)
	}
	if it.UnratedType == "" {
		it.UnratedType = unratedType(it)
	}
	now := nowUTC()
	if it.DateCreated == nil {
		it.DateCreated = &now
	}
	if it.DateModified == nil {
		it.DateModified = &now
	}
	it.DateLastSaved = &now
	if score := RatingScoreFor(it.ParentalRating()); score != nil {
		it.InheritedParentalRatingValue = &score.Score
		it.InheritedParentalRatingSubValue = score.SubScore
	} else if it.ParentalRating() == "" && it.InheritedParentalRatingValue != nil && !it.IsFolder {
		it.InheritedParentalRatingValue, it.InheritedParentalRatingSubValue = nil, nil
	}
}

// unratedType is BaseItem.GetBlockUnratedType().ToString().
func unratedType(it *Item) string {
	switch it.Kind {
	case model.KindMovie, model.KindBoxSet:
		return "Movie"
	case model.KindTrailer:
		return "Trailer"
	case model.KindSeries, model.KindSeason, model.KindEpisode:
		return "Series"
	case model.KindAudio, model.KindMusicAlbum, model.KindMusicVideo, model.KindMusicArtist:
		return "Music"
	case model.KindBook, model.KindAudioBook:
		return "Book"
	case model.KindLiveTvChannel, model.KindLiveTvProgram:
		return "LiveTvChannel"
	}
	if it.ChannelID != "" {
		return "ChannelContent"
	}
	return "Other"
}

func (it *Item) columnArgs() []any {
	var data any
	if b, err := json.Marshal(it.Data); err == nil && string(b) != "{}" {
		data = string(b)
	}
	var extraType any
	if i := model.EnumIndex(model.ExtraTypes, it.ExtraType); i >= 0 && it.ExtraType != "" {
		extraType = i
	}
	var audio any
	if i := model.EnumIndex(model.ProgramAudios, it.Audio); i >= 0 && it.Audio != "" {
		audio = i
	}
	return []any{
		it.ID, TypeName(it.Kind), data, nullStr(it.Path), dbTime(it.StartDate), dbTime(it.EndDate), nullStr(it.ChannelID), b2i(it.IsMovie),
		nullF(it.CommunityRating), nullStr(it.CustomRating), nullInt(it.IndexNumber), b2i(it.IsLocked), nullStr(it.Name),
		nullStr(it.OfficialRating), nullStr(it.MediaType), nullStr(it.Overview), nullInt(it.ParentIndexNumber), dbTime(it.PremiereDate),
		nullInt(it.ProductionYear), strings.Join(it.Genres, "|"), nullStr(it.SortName), nullStr(it.ForcedSortName), nullI64(it.RunTimeTicks),
		dbTime(it.DateCreated), dbTime(it.DateModified), b2i(it.IsSeries), nullStr(it.EpisodeTitle), b2i(it.IsRepeat),
		nullStr(it.PreferredMetadataLanguage), nullStr(it.PreferredMetadataCountryCode), dbTime(it.DateLastRefreshed), dbTime(it.DateLastSaved),
		b2i(it.IsInMixedFolder), joinPipe(it.Studios), nullStr(it.ExternalServiceID), joinPipe(it.Tags), b2i(it.IsFolder),
		nullInt(it.InheritedParentalRatingValue), nullInt(it.InheritedParentalRatingSubValue), nullStr(it.UnratedType), nullF(it.CriticRating),
		nullStr(it.CleanName), nullStr(it.PresentationUniqueKey), nullStr(it.OriginalTitle), nullStr(it.PrimaryVersionID),
		dbTime(it.DateLastMediaAdded), nullStr(it.Album), nullF(it.LUFS), nullF(it.NormalizationGain), b2i(it.IsVirtualItem),
		nullStr(it.SeriesName), nullStr(it.SeasonName), nullStr(it.ExternalSeriesID), nullStr(it.Tagline),
		joinPipe(nonEmpty(it.ProductionLocations)), joinPipeOrNil(it.ExtraIDs), nullInt(it.TotalBitrate), extraType,
		joinPipe(it.Artists), joinPipe(it.AlbumArtists), nullStr(it.ExternalID), nullStr(it.SeriesPresentationUniqueKey),
		nullStr(it.ShowID), nullStr(it.OwnerID), nullInt(it.Width), nullInt(it.Height), nullI64(it.Size), audio,
		nullStr(it.ParentID), nullStr(it.TopParentID), nullStr(it.SeasonID), nullStr(it.SeriesID),
	}
}

func joinPipeOrNil(values []string) any {
	if len(values) == 0 {
		return nil
	}
	return strings.Join(values, "|")
}

func nonEmpty(values []string) []string {
	if values == nil {
		return nil
	}
	out := []string{}
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

// ---- sort names (BaseItem.CreateSortName / ModifySortChunks) ----

// CreateSortName is BaseItem.CreateSortName with the server's
// SortRemoveWords / SortRemoveCharacters / SortReplaceCharacters.
func CreateSortName(name string) string {
	if name == "" {
		return ""
	}
	sortable := strings.ToLower(strings.TrimSpace(name))
	removeWords, removeChars, replaceChars := []string{"the", "a", "an"}, []string{",", "&", "-", "{", "}", "'"}, []string{".", "+", "%"}
	if cfg := serverConfig(); cfg != nil {
		removeWords, removeChars, replaceChars = cfg.SortRemoveWords, cfg.SortRemoveCharacters, cfg.SortReplaceCharacters
	}
	for _, search := range removeWords {
		if strings.HasPrefix(sortable, search+" ") {
			sortable = sortable[len(search)+1:]
		}
		sortable = strings.ReplaceAll(sortable, " "+search+" ", " ")
		if strings.HasSuffix(sortable, " "+search) {
			sortable = sortable[:len(sortable)-(len(search)+1)]
		}
	}
	for _, c := range removeChars {
		sortable = strings.ReplaceAll(sortable, c, "")
	}
	for _, c := range replaceChars {
		sortable = strings.ReplaceAll(sortable, c, " ")
	}
	return ModifySortChunks(sortable)
}

// itemSortName applies the CreateSortName overrides of Episode, Season
// and Audio.
func itemSortName(it *Item) string {
	switch it.Kind {
	case model.KindEpisode, model.KindAudio:
		s := ""
		if it.ParentIndexNumber != nil {
			if it.Kind == model.KindEpisode {
				s += fmt.Sprintf("%03d - ", *it.ParentIndexNumber)
			} else {
				s += fmt.Sprintf("%04d - ", *it.ParentIndexNumber)
			}
		}
		if it.IndexNumber != nil {
			s += fmt.Sprintf("%04d - ", *it.IndexNumber)
		}
		return s + it.Name
	case model.KindSeason:
		if it.IndexNumber != nil {
			return fmt.Sprintf("%04d", *it.IndexNumber)
		}
		return it.Name
	}
	return CreateSortName(it.Name)
}

// ModifySortChunks zero-pads digit runs to 10 characters and removes
// diacritics (BaseItem.ModifySortChunks).
func ModifySortChunks(name string) string {
	if name == "" {
		return ""
	}
	var b strings.Builder
	runes := []rune(name)
	isDigit := func(r rune) bool { return r >= '0' && r <= '9' }
	start := 0
	digitChunk := isDigit(runes[0])
	appendChunk := func(chunk []rune, digits bool) {
		if digits && len(chunk) < 10 {
			b.WriteString(strings.Repeat("0", 10-len(chunk)))
		}
		b.WriteString(string(chunk))
	}
	for i, r := range runes {
		if d := isDigit(r); d != digitChunk {
			appendChunk(runes[start:i], digitChunk)
			start, digitChunk = i, d
		}
	}
	appendChunk(runes[start:], digitChunk)
	return RemoveDiacritics(b.String())
}

// ---- parental ratings ----

// RatingScoreFor is LocalizationManager.GetRatingScore (jf.GetRatingScore
// with the server's metadata country).
var RatingScoreFor = func(rating string) *model.RatingScore {
	country := ""
	if cfg := serverConfig(); cfg != nil {
		country = cfg.MetadataCountryCode
	}
	r := jf.GetRatingScore(rating, country)
	if r == nil {
		return nil
	}
	return &model.RatingScore{Score: r.Score, SubScore: r.SubScore}
}

// ---- config ----

func serverConfig() *jf.ServerConfiguration {
	defer func() { _ = recover() }()
	return jf.ServerConfig()
}

func timeNowPtr() *time.Time { t := nowUTC(); return &t }
