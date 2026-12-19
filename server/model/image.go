// Port of MediaBrowser.Model/Entities/ImageType.cs, MediaBrowser.Model/Dto/ImageInfo.cs,
// MediaBrowser.Model/Drawing/ImageFormat.cs and the image-provider DTOs
// (RemoteImageResult/RemoteImageInfo, ImageProviderInfo).
//
// Owned by the media agent. Cross-package API (stable):
//
//	model.ImageType ("Primary", "Backdrop", ...), model.ImageTypeNames
//	(numeric order, the DB stores the number), model.ImageTypeFromNumber,
//	model.ImageInfo (GET /Items/{id}/Images).
package model

// ImageType is MediaBrowser.Model/Entities/ImageType.cs.
type ImageType string

const (
	ImagePrimary    ImageType = "Primary"
	ImageArt        ImageType = "Art"
	ImageBackdrop   ImageType = "Backdrop"
	ImageBanner     ImageType = "Banner"
	ImageLogo       ImageType = "Logo"
	ImageThumb      ImageType = "Thumb"
	ImageDisc       ImageType = "Disc"
	ImageBox        ImageType = "Box"
	ImageScreenshot ImageType = "Screenshot"
	ImageMenu       ImageType = "Menu"
	ImageChapter    ImageType = "Chapter"
	ImageBoxRear    ImageType = "BoxRear"
	ImageProfile    ImageType = "Profile"
)

// ImageTypeNames in numeric order.
var ImageTypeNames = []string{"Primary", "Art", "Backdrop", "Banner", "Logo", "Thumb", "Disc", "Box", "Screenshot", "Menu", "Chapter", "BoxRear", "Profile"}

func (e *ImageType) UnmarshalJSON(b []byte) error {
	s, err := decodeEnum(b, ImageTypeNames, nil)
	*e = ImageType(s)
	return err
}

// Number is the stored enum value (BaseItemImageInfos.ImageType).
func (e ImageType) Number() int { return enumIndex(string(e), ImageTypeNames) }

// ParseImageType matches a route value case-insensitively.
func ParseImageType(s string) (ImageType, bool) {
	n, ok := ParseEnum(s, ImageTypeNames)
	return ImageType(n), ok
}

// ImageTypeFromNumber converts the stored number.
func ImageTypeFromNumber(n int) ImageType {
	if n >= 0 && n < len(ImageTypeNames) {
		return ImageType(ImageTypeNames[n])
	}
	return ImagePrimary
}

// ImageFormat is MediaBrowser.Model/Drawing/ImageFormat.cs.
type ImageFormat string

const (
	FormatBmp  ImageFormat = "Bmp"
	FormatGif  ImageFormat = "Gif"
	FormatJpg  ImageFormat = "Jpg"
	FormatPng  ImageFormat = "Png"
	FormatWebp ImageFormat = "Webp"
	FormatSvg  ImageFormat = "Svg"
)

// ImageFormatNames in declaration order.
var ImageFormatNames = []string{"Bmp", "Gif", "Jpg", "Png", "Webp", "Svg"}

// ImageInfo is MediaBrowser.Model/Dto/ImageInfo.cs.
type ImageInfo struct {
	ImageType  ImageType `json:"ImageType"`
	ImageIndex *int      `json:"ImageIndex,omitempty"`
	ImageTag   string    `json:"ImageTag,omitempty"`
	Path       string    `json:"Path,omitempty"`
	BlurHash   string    `json:"BlurHash,omitempty"`
	Height     *int      `json:"Height,omitempty"`
	Width      *int      `json:"Width,omitempty"`
	Size       int64     `json:"Size"`
}

// RemoteImageInfo is MediaBrowser.Model/Providers/RemoteImageInfo.cs.
type RemoteImageInfo struct {
	ProviderName    string    `json:"ProviderName,omitempty"`
	Url             string    `json:"Url,omitempty"`
	ThumbnailUrl    string    `json:"ThumbnailUrl,omitempty"`
	Height          *int      `json:"Height,omitempty"`
	Width           *int      `json:"Width,omitempty"`
	CommunityRating *float64  `json:"CommunityRating,omitempty"`
	VoteCount       *int      `json:"VoteCount,omitempty"`
	Language        string    `json:"Language,omitempty"`
	Type            ImageType `json:"Type"`
	RatingType      string    `json:"RatingType"`
}

// RemoteImageResult is MediaBrowser.Model/Providers/RemoteImageResult.cs.
type RemoteImageResult struct {
	Images           []RemoteImageInfo `json:"Images"`
	TotalRecordCount int               `json:"TotalRecordCount"`
	Providers        []string          `json:"Providers"`
}

// ImageProviderInfo is MediaBrowser.Model/Providers/ImageProviderInfo.cs.
type ImageProviderInfo struct {
	Name            string      `json:"Name"`
	SupportedImages []ImageType `json:"SupportedImages"`
}
