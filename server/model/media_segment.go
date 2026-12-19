// Port of MediaBrowser.Model/MediaSegments/MediaSegmentDto.cs,
// Jellyfin.Database.Implementations/Enums/MediaSegmentType.cs,
// MediaBrowser.Model/Dto/TrickplayInfoDto.cs and MediaBrowser.Model/Lyrics
// (LyricDto, LyricLine, LyricLineCue, LyricMetadata).
//
// Owned by the media agent.
package model

// MediaSegmentTypeNames in numeric order (the DB stores the number).
var MediaSegmentTypeNames = []string{"Unknown", "Commercial", "Preview", "Recap", "Outro", "Intro"}

// MediaSegmentDto is MediaBrowser.Model/MediaSegments/MediaSegmentDto.cs.
type MediaSegmentDto struct {
	Id         string `json:"Id"`
	ItemId     string `json:"ItemId"`
	Type       string `json:"Type"`
	StartTicks int64  `json:"StartTicks"`
	EndTicks   int64  `json:"EndTicks"`
}

// TrickplayInfoDto is MediaBrowser.Model/Dto/TrickplayInfoDto.cs.
type TrickplayInfoDto struct {
	Width          int `json:"Width"`
	Height         int `json:"Height"`
	TileWidth      int `json:"TileWidth"`
	TileHeight     int `json:"TileHeight"`
	ThumbnailCount int `json:"ThumbnailCount"`
	Interval       int `json:"Interval"`
	Bandwidth      int `json:"Bandwidth"`
}

// LyricMetadata is MediaBrowser.Model/Lyrics/LyricMetadata.cs.
type LyricMetadata struct {
	Artist   string `json:"Artist,omitempty"`
	Album    string `json:"Album,omitempty"`
	Title    string `json:"Title,omitempty"`
	Author   string `json:"Author,omitempty"`
	Length   *int64 `json:"Length,omitempty"`
	By       string `json:"By,omitempty"`
	Offset   *int64 `json:"Offset,omitempty"`
	Creator  string `json:"Creator,omitempty"`
	Version  string `json:"Version,omitempty"`
	IsSynced *bool  `json:"IsSynced,omitempty"`
}

// LyricLineCue is MediaBrowser.Model/Lyrics/LyricLineCue.cs.
type LyricLineCue struct {
	Position    int    `json:"Position"`
	EndPosition int    `json:"EndPosition"`
	Start       int64  `json:"Start"`
	End         *int64 `json:"End,omitempty"`
}

// LyricLine is MediaBrowser.Model/Lyrics/LyricLine.cs.
type LyricLine struct {
	Text  string          `json:"Text"`
	Start *int64          `json:"Start,omitempty"`
	Cues  *[]LyricLineCue `json:"Cues,omitempty"` // nil = C# null (txt); empty list is written
}

// LyricDto is MediaBrowser.Model/Lyrics/LyricDto.cs.
type LyricDto struct {
	Metadata LyricMetadata `json:"Metadata"`
	Lyrics   []LyricLine   `json:"Lyrics"`
}
