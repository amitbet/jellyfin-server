// BlurHash for item images: the woltapp/blurhash encoder (what
// BlurHashSharp implements for SkiaEncoder.GetImageBlurHash) applied to a
// 32 px PNG made by the host, with the component counts of
// ImageProcessor.GetImageBlurHash (src/Jellyfin.Drawing/ImageProcessor.cs).
//
// Cross-package API (stable):
//
//	media.BlurHash(it *library.Item, img library.ImageInfo) string
//	    the stored hash, or computes, stores and returns it ("" on failure).
package media

import (
	"bytes"
	"image"
	_ "image/jpeg"
	"image/png"
	"math"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
)

const base83 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz#$%*+,-.:;=?@[]^_{|}~"

func encode83(v, length int) string {
	out := make([]byte, length)
	for i := 1; i <= length; i++ {
		d := (v / int(math.Pow(83, float64(length-i)))) % 83
		out[i-1] = base83[d]
	}
	return string(out)
}

func srgbToLinear(v uint8) float64 {
	f := float64(v) / 255
	if f <= 0.04045 {
		return f / 12.92
	}
	return math.Pow((f+0.055)/1.055, 2.4)
}

func linearToSrgb(v float64) int {
	v = math.Max(0, math.Min(1, v))
	if v <= 0.0031308 {
		return int(v*12.92*255 + 0.5)
	}
	return int((1.055*math.Pow(v, 1/2.4)-0.055)*255 + 0.5)
}

func signPow(v, e float64) float64 { return math.Copysign(math.Pow(math.Abs(v), e), v) }

// EncodeBlurHash computes the BlurHash of an image.
func EncodeBlurHash(img image.Image, xComp, yComp int) string {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 || xComp < 1 || xComp > 9 || yComp < 1 || yComp > 9 {
		return ""
	}
	// Linearize once.
	lin := make([][3]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			lin[y*w+x] = [3]float64{srgbToLinear(uint8(r >> 8)), srgbToLinear(uint8(g >> 8)), srgbToLinear(uint8(bl >> 8))}
		}
	}
	factors := make([][3]float64, 0, xComp*yComp)
	for j := 0; j < yComp; j++ {
		for i := 0; i < xComp; i++ {
			norm := 2.0
			if i == 0 && j == 0 {
				norm = 1
			}
			var f [3]float64
			for y := 0; y < h; y++ {
				cy := math.Cos(math.Pi * float64(j) * float64(y) / float64(h))
				for x := 0; x < w; x++ {
					basis := math.Cos(math.Pi*float64(i)*float64(x)/float64(w)) * cy
					p := lin[y*w+x]
					f[0] += basis * p[0]
					f[1] += basis * p[1]
					f[2] += basis * p[2]
				}
			}
			scale := norm / float64(w*h)
			factors = append(factors, [3]float64{f[0] * scale, f[1] * scale, f[2] * scale})
		}
	}
	var sb strings.Builder
	sb.WriteString(encode83((xComp-1)+(yComp-1)*9, 1))
	maxValue := 1.0
	if len(factors) > 1 {
		actual := 0.0
		for _, f := range factors[1:] {
			actual = math.Max(actual, math.Max(math.Abs(f[0]), math.Max(math.Abs(f[1]), math.Abs(f[2]))))
		}
		q := int(math.Max(0, math.Min(82, math.Floor(actual*166-0.5))))
		maxValue = float64(q+1) / 166
		sb.WriteString(encode83(q, 1))
	} else {
		sb.WriteString(encode83(0, 1))
	}
	dc := factors[0]
	sb.WriteString(encode83(linearToSrgb(dc[0])<<16+linearToSrgb(dc[1])<<8+linearToSrgb(dc[2]), 4))
	for _, f := range factors[1:] {
		q := func(v float64) int {
			return int(math.Max(0, math.Min(18, math.Floor(signPow(v/maxValue, 0.5)*9+9.5))))
		}
		sb.WriteString(encode83(q(f[0])*19*19+q(f[1])*19+q(f[2]), 2))
	}
	return sb.String()
}

// blurHashComponents is ImageProcessor.GetImageBlurHash's component choice.
func blurHashComponents(w, h int) (int, int) {
	if w <= 0 || h <= 0 {
		return 4, 3
	}
	x := float32(math.Sqrt(float64(16.0 * float32(w) / float32(h))))
	y := x * float32(h) / float32(w)
	xc, yc := int(x)+1, int(y)+1
	if xc > 9 {
		xc = 9
	}
	if yc > 9 {
		yc = 9
	}
	return xc, yc
}

// computeBlurHash resizes on the host to 32 px and hashes the result.
var computeBlurHash = func(src wasmserver.ImageSource, w, h int) (string, int, int) {
	res, err := wasmserver.Image.Resize(src, 32, 32, 90, "png")
	if err != nil || res == nil {
		return "", 0, 0
	}
	img, _, err := image.Decode(bytes.NewReader(res.Data))
	if err != nil {
		if p, perr := png.Decode(bytes.NewReader(res.Data)); perr == nil {
			img = p
		} else {
			return "", 0, 0
		}
	}
	if w <= 0 || h <= 0 {
		if iw, ih, _, err := wasmserver.Image.Info(src); err == nil {
			w, h = iw, ih
		}
	}
	xc, yc := blurHashComponents(w, h)
	return EncodeBlurHash(img, xc, yc), w, h
}

// BlurHash returns the image's BlurHash, computing and storing it once.
func BlurHash(it *library.Item, img library.ImageInfo) string {
	if img.BlurHash != "" {
		return img.BlurHash
	}
	src, err := imageSource(img.Path)
	if err != nil {
		return ""
	}
	hash, w, h := computeBlurHash(src, img.Width, img.Height)
	if hash != "" && it != nil {
		storeBlurHash(it.ID, img.Path, hash, w, h)
	}
	return hash
}

// storeBlurHash updates the image row (Blurhash, and the size when it
// was unknown) like LibraryManager.UpdateImagesAsync does.
var storeBlurHash = func(itemID, imgPath, hash string, w, h int) {
	_, _ = jf.Exec(`UPDATE BaseItemImageInfos SET Blurhash = ?, Width = CASE WHEN Width > 0 THEN Width ELSE ? END, Height = CASE WHEN Height > 0 THEN Height ELSE ? END WHERE ItemId = ? AND Path = ?`,
		hash, w, h, itemID, imgPath)
}

func init() {
	// Background fill of missing hashes (UpdateImagesAsync runs during
	// scans upstream), a few images per run.
	jf.AddJob(&jf.Job{Name: "media-blurhash", DeferDuringPlayback: true, Run: func(nowMs int64) (int64, error) {
		var rows []struct {
			ItemId string `json:"ItemId"`
			Path   string `json:"Path"`
			Width  int    `json:"Width"`
			Height int    `json:"Height"`
		}
		if err := jf.QueryRows(&rows, `SELECT ItemId, Path, Width, Height FROM BaseItemImageInfos WHERE Blurhash IS NULL AND Path NOT LIKE 'http%' LIMIT 8`); err != nil {
			return 0, nil // the library schema may not exist yet
		}
		for _, r := range rows {
			src, err := imageSource(r.Path)
			hash, w, h := "", r.Width, r.Height
			if err == nil {
				hash, w, h = computeBlurHash(src, r.Width, r.Height)
			}
			// A failed hash is stored as "" so the job does not retry it.
			storeBlurHash(r.ItemId, r.Path, hash, w, h)
		}
		if len(rows) == 8 {
			return 1000, nil
		}
		return 0, nil
	}})
}
