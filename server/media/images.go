// Port of Jellyfin.Api/Controllers/ImageController.cs, the processing path
// of src/Jellyfin.Drawing/ImageProcessor.cs (ProcessImage, GetOutputFormat,
// HasDefaultOptions, GetCacheFilePath) and
// MediaBrowser.Controller/Drawing/ImageHelper.cs (GetNewImageSize), plus
// Jellyfin.Api/Controllers/RemoteImageController.cs and
// ImageByNameController.cs (empty: no providers or image packs).
//
// Sources are files under the media roots (Image.Resize with source.path),
// server blobs ("blob:<key>" paths for uploads), or remote URLs (fetched
// with wasmserver.Net into a blob cache). Resized outputs are cached in
// blobs keyed by a hash of the parameters and returned as Response.Blob.
package media

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/media/imaging"
	"github.com/amitbet/jellyfin-server/server/metadata/tmdb"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	get := func(p string, h jf.HandlerFunc) { jf.Route("GET", p, jf.Anonymous, h) }
	jf.Route("GET", "/Items/{itemId}/Images", jf.Authenticated, getItemImageInfos)
	get("/Items/{itemId}/Images/{imageType}", getItemImage)
	get("/Items/{itemId}/Images/{imageType}/{imageIndex}", getItemImage)
	get("/Items/{itemId}/Images/{imageType}/{imageIndex}/{tag}/{format}/{maxWidth}/{maxHeight}/{percentPlayed}/{unplayedCount}", getItemImage)
	jf.Route("DELETE", "/Items/{itemId}/Images/{imageType}", jf.Elevated, deleteItemImage)
	jf.Route("DELETE", "/Items/{itemId}/Images/{imageType}/{imageIndex}", jf.Elevated, deleteItemImage)
	jf.Route("POST", "/Items/{itemId}/Images/{imageType}", jf.Elevated, setItemImage)
	jf.Route("POST", "/Items/{itemId}/Images/{imageType}/{imageIndex}", jf.Elevated, setItemImage)
	jf.Route("POST", "/Items/{itemId}/Images/{imageType}/{imageIndex}/Index", jf.Elevated, updateItemImageIndex)
	for route, kind := range map[string]string{"Artists": model.KindMusicArtist, "Genres": model.KindGenre, "MusicGenres": model.KindMusicGenre, "Persons": model.KindPerson, "Studios": model.KindStudio} {
		k := kind
		h := func(c *jf.Ctx) (*wasmserver.Response, error) { return getByNameImage(c, k) }
		get("/"+route+"/{name}/Images/{imageType}", h)
		get("/"+route+"/{name}/Images/{imageType}/{imageIndex}", h)
	}
	get("/UserImage", getUserImage)
	get("/Users/{userId}/Images/{imageType}", getUserImage)
	get("/Users/{userId}/Images/{imageType}/{imageIndex}", getUserImage)
	jf.Route("POST", "/UserImage", jf.Authenticated, postUserImage)
	jf.Route("POST", "/Users/{userId}/Images/{imageType}", jf.Authenticated, postUserImage)
	jf.Route("POST", "/Users/{userId}/Images/{imageType}/{imageIndex}", jf.Authenticated, postUserImage)
	jf.Route("DELETE", "/UserImage", jf.Authenticated, deleteUserImage)
	jf.Route("DELETE", "/Users/{userId}/Images/{imageType}", jf.Authenticated, deleteUserImage)
	jf.Route("DELETE", "/Users/{userId}/Images/{imageType}/{imageIndex}", jf.Authenticated, deleteUserImage)
	get("/Branding/Splashscreen", getSplashscreen)
	jf.Route("POST", "/Branding/Splashscreen", jf.Elevated, uploadSplashscreen)
	jf.Route("DELETE", "/Branding/Splashscreen", jf.Elevated, deleteSplashscreen)
	// RemoteImageController (no image providers installed).
	jf.Route("GET", "/Items/{itemId}/RemoteImages", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON(model.RemoteImageResult{Images: []model.RemoteImageInfo{}, Providers: []string{}})
	})
	jf.Route("GET", "/Items/{itemId}/RemoteImages/Providers", jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return jf.JSON([]model.ImageProviderInfo{})
	})
	jf.Route("POST", "/Items/{itemId}/RemoteImages/Download", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		return nil, jf.BadRequest("No image providers are installed")
	})
	// ImageByNameController (no image packs).
	for _, p := range []string{"/Images/General", "/Images/Ratings", "/Images/MediaInfo"} {
		jf.Route("GET", p, jf.Authenticated, func(c *jf.Ctx) (*wasmserver.Response, error) { return jf.JSON([]any{}) })
	}
	for _, p := range []string{"/Images/General/{name}/{type}", "/Images/Ratings/{theme}/{name}", "/Images/MediaInfo/{theme}/{name}"} {
		jf.Route("GET", p, jf.Anonymous, func(c *jf.Ctx) (*wasmserver.Response, error) { return nil, jf.NotFound("Image not found") })
	}
}

// ---- image sources ----

var (
	imageResize = func(src wasmserver.ImageSource, maxW, maxH, quality int, format string) (*wasmserver.ImageResult, error) {
		return wasmserver.Image.Resize(src, maxW, maxH, quality, format)
	}
	imageInfo  = func(src wasmserver.ImageSource) (int, int, string, error) { return wasmserver.Image.Info(src) }
	blobExists = func(key string) bool {
		b, _, err := wasmserver.Blobs.Read(key, 0, 1)
		return err == nil && len(b) > 0
	}
	blobPut = func(key string, data []byte, mime string) error {
		_, err := wasmserver.Blobs.Put(key, data, mime)
		return err
	}
	netGet = func(url string) ([]byte, string, error) {
		timeout := 20000
		if isArtworkPreview(url) {
			timeout = 3000
		}
		resp, err := wasmserver.Net.Request(wasmserver.NetRequest{URL: url, Method: "GET", TimeoutMs: timeout})
		if err != nil {
			return nil, "", err
		}
		if resp.Status < 200 || resp.Status > 299 {
			return nil, "", jf.NotFound("remote image " + strconv.Itoa(resp.Status))
		}
		data, err := resp.Bytes()
		ct := ""
		for k, v := range resp.Headers {
			if strings.EqualFold(k, "content-type") {
				ct = v
			}
		}
		return data, ct, err
	}
)

func isRemote(p string) bool {
	l := strings.ToLower(p)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

const originalArtwork = tmdb.ImageBaseURL + "original/"

func isArtworkPreview(path string) bool {
	return strings.HasPrefix(path, tmdb.ImageBaseURL) && !strings.HasPrefix(path, originalArtwork)
}

func remoteImageKey(path string) string {
	return blobKey("media/imgcache/remote/" + jf.MD5ID(path))
}

// imageSource resolves an image path to a host image source; remote URLs
// are downloaded once into the blob cache (LibraryManager.ConvertImageToLocal).
func imageSource(p string) (wasmserver.ImageSource, error) {
	switch {
	case strings.HasPrefix(p, blobPathPrefix):
		return wasmserver.ImageSource{Blob: strings.TrimPrefix(p, blobPathPrefix)}, nil
	case isRemote(p):
		key := remoteImageKey(p)
		preview := isArtworkPreview(p)
		cached := blobExists
		if preview {
			cached = imageCacheHit
		}
		if !cached(key) {
			data, ct, err := netGet(p)
			if err != nil {
				return wasmserver.ImageSource{}, err
			}
			if ct == "" {
				ct = MimeType(p)
			}
			if err := blobPut(key, data, ct); err != nil {
				return wasmserver.ImageSource{}, err
			}
			if preview {
				imageCacheAdd(key, len(data))
			}
		}
		return wasmserver.ImageSource{Blob: key}, nil
	}
	return wasmserver.ImageSource{Path: p}, nil
}

// ---- processing (ImageProcessor.ProcessImage) ----

// imageOptions is ImageProcessingOptions.
type imageOptions struct {
	Width, Height, MaxWidth, MaxHeight, FillWidth, FillHeight *int
	Quality                                                   int
	PercentPlayed                                             float64
	UnplayedCount                                             *int
	Blur                                                      *int
	BackgroundColor, ForegroundLayer                          string
	Formats                                                   []model.ImageFormat
}

func formatExt(f model.ImageFormat) string {
	switch f {
	case model.FormatJpg:
		return ".jpg"
	case model.FormatPng:
		return ".png"
	case model.FormatWebp:
		return ".webp"
	case model.FormatGif:
		return ".gif"
	case model.FormatBmp:
		return ".bmp"
	case model.FormatSvg:
		return ".svg"
	}
	return ""
}

func (o *imageOptions) formatSupported(p string) bool {
	ext := strings.ToLower(pathExt(p))
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	for _, f := range o.Formats {
		if ext == formatExt(f) {
			return true
		}
	}
	return false
}

func pathExt(p string) string {
	i := strings.LastIndex(p, ".")
	if i < 0 || strings.ContainsAny(p[i:], "/\\") {
		return ""
	}
	return p[i:]
}

func (o *imageOptions) defaultWithoutSize(p string) bool {
	return o.Quality >= 90 && o.formatSupported(p) && o.PercentPlayed == 0 && o.UnplayedCount == nil && o.Blur == nil &&
		o.BackgroundColor == "" && o.ForegroundLayer == ""
}

// HasDefaultOptions is ImageProcessingOptions.HasDefaultOptions(path, size).
func (o *imageOptions) HasDefaultOptions(p string, size *imaging.Size) bool {
	if size == nil {
		return o.defaultWithoutSize(p) && o.Width == nil && o.Height == nil && o.MaxWidth == nil && o.MaxHeight == nil && o.FillWidth == nil && o.FillHeight == nil
	}
	if !o.defaultWithoutSize(p) {
		return false
	}
	if o.Width != nil && size.Width != *o.Width {
		return false
	}
	if o.Height != nil && size.Height != *o.Height {
		return false
	}
	if o.MaxWidth != nil && size.Width > *o.MaxWidth {
		return false
	}
	if o.MaxHeight != nil && size.Height > *o.MaxHeight {
		return false
	}
	if (o.FillWidth != nil && size.Width > *o.FillWidth) || (o.FillHeight != nil && size.Height > *o.FillHeight) {
		return false
	}
	return true
}

// NewImageSize is ImageHelper.GetNewImageSize.
func NewImageSize(o *imageOptions, orig imaging.Size) imaging.Size {
	w, h := deref(o.Width), deref(o.Height)
	if orig.Width > 0 && orig.Height > 0 {
		w = min(w, orig.Width)
		h = min(h, orig.Height)
	}
	s := imaging.Resize(orig, w, h, deref(o.MaxWidth), deref(o.MaxHeight))
	return imaging.ResizeFill(s, deref(o.FillWidth), deref(o.FillHeight))
}

// outputFormat is ImageProcessor.GetOutputFormat with the host's encoders
// (jpeg, png, webp).
func outputFormat(client []model.ImageFormat, transparent bool) model.ImageFormat {
	has := func(f model.ImageFormat) bool {
		for _, c := range client {
			if c == f {
				return true
			}
		}
		return false
	}
	if has(model.FormatWebp) {
		return model.FormatWebp
	}
	if transparent && has(model.FormatPng) {
		return model.FormatPng
	}
	for _, f := range client {
		if f == model.FormatJpg || f == model.FormatPng || f == model.FormatWebp {
			return f
		}
	}
	return model.FormatJpg
}

func hostFormat(f model.ImageFormat) string {
	switch f {
	case model.FormatPng:
		return "png"
	case model.FormatWebp:
		return "webp"
	}
	return "jpeg"
}

// processedImage is the result of ProcessImage.
type processedImage struct {
	resp     *wasmserver.Response // File or Blob body
	mime     string
	modified time.Time
}

func originalResponse(p, mime string) *wasmserver.Response {
	if strings.HasPrefix(p, blobPathPrefix) {
		return &wasmserver.Response{Status: http.StatusOK, Blob: &wasmserver.BlobBody{Key: strings.TrimPrefix(p, blobPathPrefix), ContentType: mime}}
	}
	return &wasmserver.Response{Status: http.StatusOK, File: &wasmserver.FileBody{Path: p, ContentType: mime}}
}

// imageCacheKey is ImageProcessor.GetCacheFilePath's hash input, reduced
// to what determines the output (source, its date, the bucketed output
// size, quality and format) so request parameters that produce the same
// image share one cache entry.
func imageCacheKey(p string, o *imageOptions, size imaging.Size, modified time.Time, f model.ImageFormat) string {
	parts := []string{p, "quality=" + strconv.Itoa(o.Quality),
		"modified=" + strconv.FormatInt(jf.ToTicks(modified), 10), "format=" + string(f), "size=" + strconv.Itoa(size.Width) + "x" + strconv.Itoa(size.Height)}
	return blobKey("media/imgcache/" + jf.MD5ID(strings.Join(parts, "|")) + formatExt(f))
}

// processImage is ImageProcessor.ProcessImage.
func processImage(p string, width, height int, modified time.Time, o *imageOptions) (*processedImage, error) {
	// Remote blob keys have no file extension. Keep the source name for
	// format negotiation so compatible images can pass through unchanged.
	sourceName := p
	mime := MimeType(p)
	if isRemote(p) {
		src, err := imageSource(p)
		if err != nil {
			return nil, err
		}
		p = blobPathPrefix + src.Blob
	}
	if strings.EqualFold(mime, "image/gif") || strings.EqualFold(mime, "image/svg+xml") {
		return &processedImage{originalResponse(p, mime), mime, modified}, nil
	}
	var orig *imaging.Size
	if width > 0 && height > 0 {
		orig = &imaging.Size{Width: width, Height: height}
	}
	if o.HasDefaultOptions(sourceName, orig) {
		return &processedImage{originalResponse(p, mime), mime, modified}, nil
	}
	src, err := imageSource(p)
	if err != nil {
		return nil, err
	}
	if orig == nil {
		w, h, _, err := imageInfo(src)
		if err != nil {
			return &processedImage{originalResponse(p, mime), mime, modified}, nil
		}
		orig = &imaging.Size{Width: w, Height: h}
		if o.HasDefaultOptions(sourceName, orig) {
			return &processedImage{originalResponse(p, mime), mime, modified}, nil
		}
	}
	transparent := false
	switch strings.ToLower(pathExt(sourceName)) {
	case ".png", ".webp", ".gif", ".svg":
		transparent = true
	}
	f := outputFormat(o.Formats, transparent)
	o.Quality = clampQuality(o.Quality)
	size := bucketSize(NewImageSize(o, *orig), *orig)
	key := imageCacheKey(p, o, size, modified, f)
	outMime := MimeType("x" + formatExt(f))
	if !imageCacheHit(key) {
		res, err := imageResize(src, size.Width, size.Height, o.Quality, hostFormat(f))
		if err != nil {
			// "If it fails for whatever reason, return the original image"
			return &processedImage{originalResponse(p, mime), mime, modified}, nil
		}
		if res.Mime != "" {
			outMime = res.Mime
		}
		if err := blobPut(key, res.Data, outMime); err != nil {
			return nil, err
		}
		imageCacheAdd(key, len(res.Data))
	} else if f == model.FormatWebp {
		outMime = "" // the host may have fallen back to jpeg; let the blob's type stand
	}
	return &processedImage{&wasmserver.Response{Status: http.StatusOK, Blob: &wasmserver.BlobBody{Key: key, ContentType: outMime}}, outMime, modified}, nil
}

// ---- request parsing (GetImageInternal) ----

// clientFormats is ImageController.GetClientSupportedFormats.
func clientFormats(c *jf.Ctx, format string) []model.ImageFormat {
	if format != "" {
		if f, ok := model.ParseEnum(format, model.ImageFormatNames); ok {
			return []model.ImageFormat{model.ImageFormat(f)}
		}
	}
	var accept []string
	for _, a := range strings.Split(c.Header("Accept"), ",") {
		a = strings.TrimSpace(a)
		if i := strings.Index(a, ";"); i >= 0 {
			a = a[:i]
		}
		accept = append(accept, a)
	}
	acceptParam := c.Query("Accept")
	supports := func(mime, name string, all bool) bool {
		for _, a := range accept {
			if a == mime || (all && a == "*/*") {
				return true
			}
		}
		return strings.EqualFold(acceptParam, name)
	}
	webp := supports("image/webp", "webp", false)
	if !webp {
		ua := strings.ToLower(c.Header("User-Agent"))
		webp = strings.Contains(ua, "crosswalk") && strings.Contains(ua, "android")
	}
	var out []model.ImageFormat
	if webp {
		out = append(out, model.FormatWebp)
	}
	out = append(out, model.FormatJpg, model.FormatPng)
	if supports("image/gif", "gif", true) {
		out = append(out, model.FormatGif)
	}
	return out
}

func qfloat(c *jf.Ctx, name string) *float64 {
	if v := strings.TrimSpace(c.Query(name)); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return &f
		}
	}
	return nil
}

func routeOrQueryInt(c *jf.Ctx, name string) *int {
	if v := c.Param(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return &n
		}
	}
	return queryIntPtr(c, name)
}

// imageRequest gathers GetImageInternal's parameters.
func imageRequest(c *jf.Ctx) (*imageOptions, string, *int) {
	o := &imageOptions{
		Width: queryIntPtr(c, "width"), Height: queryIntPtr(c, "height"),
		MaxWidth: routeOrQueryInt(c, "maxWidth"), MaxHeight: routeOrQueryInt(c, "maxHeight"),
		FillWidth: queryIntPtr(c, "fillWidth"), FillHeight: queryIntPtr(c, "fillHeight"),
		Quality: 100, Blur: queryIntPtr(c, "blur"),
		BackgroundColor: c.Query("backgroundColor"), ForegroundLayer: c.Query("foregroundLayer"),
	}
	if q := queryIntPtr(c, "quality"); q != nil {
		o.Quality = *q
	}
	var percent *float64
	if v := c.Param("percentPlayed"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			percent = &f
		}
	} else {
		percent = qfloat(c, "percentPlayed")
	}
	unplayed := routeOrQueryInt(c, "unplayedCount")
	if percent != nil && (*percent <= 0 || *percent >= 100) {
		percent = nil
	}
	if percent != nil {
		unplayed = nil
		o.PercentPlayed = *percent
	}
	if unplayed != nil && *unplayed <= 0 {
		unplayed = nil
	}
	o.UnplayedCount = unplayed
	tag := orStr(c.Param("tag"), c.Query("tag"))
	o.Formats = clientFormats(c, orStr(c.Param("format"), c.Query("format")))
	return o, tag, routeOrQueryInt(c, "imageIndex")
}

// imageResult is ImageController.GetImageResult (headers, 304 handling).
func imageResult(c *jf.Ctx, pi *processedImage, tag string, dlna bool) *wasmserver.Response {
	resp := pi.resp
	h := map[string]string{}
	if dlna {
		h["transferMode.dlna.org"] = "Interactive"
		h["realTimeInfo.dlna.org"] = "DLNA.ORG_TLAG=*"
	}
	mime := pi.mime
	if mime == "" {
		mime = "image/jpeg"
	}
	h["Content-Type"] = mime
	h["Vary"] = "Accept"
	h["Content-Disposition"] = "attachment"
	var cache time.Duration
	if tag != "" {
		cache = 365 * 24 * time.Hour
	}
	if strings.Contains(c.Header("Cache-Control"), "no-cache") {
		h["Cache-Control"] = "no-cache, no-store, must-revalidate"
		h["Pragma"] = "no-cache, no-store, must-revalidate"
	} else {
		if cache > 0 {
			h["Cache-Control"] = "public, max-age=" + strconv.Itoa(int(cache.Seconds()))
		} else {
			h["Cache-Control"] = "public"
		}
		h["Last-Modified"] = pi.modified.UTC().Format("Mon, 02 Jan 2006 15:04:05") + " GMT"
		if ims, err := http.ParseTime(c.Header("If-Modified-Since")); err == nil && cache > 0 {
			if !pi.modified.After(ims) && ims.Add(cache).Before(time.Now()) {
				return &wasmserver.Response{Status: http.StatusNotModified, Headers: h}
			}
		}
	}
	if resp.Headers == nil {
		resp.Headers = map[string]string{}
	}
	for k, v := range h {
		if k == "Content-Type" && v == "" {
			continue
		}
		resp.Headers[k] = v
	}
	if c.Req.Method == "HEAD" {
		return &wasmserver.Response{Status: http.StatusOK, Headers: resp.Headers}
	}
	return resp
}

// itemImage is BaseItem.GetImageInfo(type, index).
func itemImage(it *library.Item, t string, index int) *library.ImageInfo {
	n := 0
	for i := range it.Images {
		if strings.EqualFold(it.Images[i].Type, t) {
			if n == index {
				return &it.Images[i]
			}
			n++
		}
	}
	return nil
}

func serveItemImage(c *jf.Ctx, it *library.Item) (*wasmserver.Response, error) {
	t, ok := model.ParseImageType(c.Param("imageType"))
	if !ok {
		return nil, jf.BadRequest("invalid image type")
	}
	o, tag, idx := imageRequest(c)
	index := 0
	if idx != nil {
		index = *idx
	}
	img := itemImage(it, string(t), index)
	if img == nil {
		return nil, jf.NotFound(it.Name + " does not have an image of type " + string(t))
	}
	path, w, h := artworkSource(it.Kind, img, o)
	pi, err := processImage(path, w, h, img.DateModified, o)
	if err != nil && path != img.Path {
		// A failed preview can still fall back to the full-size artwork.
		pi, err = processImage(img.Path, img.Width, img.Height, img.DateModified, o)
	}
	if err != nil {
		return nil, err
	}
	return imageResult(c, pi, tag, true), nil
}

// Use the same source for background resizing and foreground requests.
func artworkSource(kind string, img *library.ImageInfo, o *imageOptions) (string, int, int) {
	if strings.HasPrefix(img.Path, originalArtwork) {
		if variant := artworkVariant(kind, img, o); variant != "" && !blobExists(remoteImageKey(img.Path)) {
			// The original dimensions don't describe the CDN rendition.
			return tmdb.ImageBaseURL + variant + "/" + strings.TrimPrefix(img.Path, originalArtwork), 0, 0
		}
	}
	return img.Path, img.Width, img.Height
}

// TMDb offers different sizes for each artwork type. Use a typical aspect
// ratio for unsized metadata, but never substitute a preview for a full view.
func artworkVariant(kind string, img *library.ImageInfo, o *imageOptions) string {
	bounds := imaging.Size{Width: img.Width, Height: img.Height}
	if bounds.Width <= 0 || bounds.Height <= 0 {
		bounds = imaging.Size{Width: 1000, Height: 1500}
		if img.Type == "Backdrop" {
			bounds = imaging.Size{Width: 3840, Height: 2160}
		}
	}
	size := NewImageSize(o, bounds)
	if size.Width <= 0 || size.Height <= 0 || size.Width >= bounds.Width || size.Height >= bounds.Height {
		return ""
	}
	switch {
	case img.Type == "Primary" && kind == model.KindMovie:
		if size.Width <= 500 {
			return "w500"
		}
		if size.Width <= 780 {
			return "w780"
		}
	case img.Type == "Primary" && kind == model.KindPerson:
		if size.Width <= 185 {
			return "w185"
		}
		if size.Height <= 632 {
			return "h632"
		}
	case img.Type == "Backdrop" && size.Width <= 1280:
		return "w1280"
	}
	return ""
}

var getImageItem = library.GetImageItem

func getItemImage(c *jf.Ctx) (*wasmserver.Response, error) {
	id := jf.FormatID(c.Param("itemId"))
	if id == "" {
		return nil, jf.NotFound("Item not found")
	}
	it, err := getImageItem(id)
	if err != nil {
		return nil, err
	}
	if it == nil {
		return nil, jf.NotFound("Item not found")
	}
	return serveItemImage(c, it)
}

func getByNameImage(c *jf.Ctx, kind string) (*wasmserver.Response, error) {
	it, err := getItem(library.ByNameID(kind, c.Param("name")))
	if err != nil {
		return nil, err
	}
	if it == nil {
		return nil, jf.NotFound("Item not found")
	}
	return serveItemImage(c, it)
}

// getItemImageInfos is ImageController.GetItemImageInfos.
func getItemImageInfos(c *jf.Ctx) (*wasmserver.Response, error) {
	u, _ := jf.CurrentUser(c)
	it, err := loadItemFor(c.Param("itemId"), u)
	if err != nil {
		return nil, err
	}
	list := []model.ImageInfo{}
	info := func(img library.ImageInfo, idx *int) model.ImageInfo {
		t, _ := model.ParseImageType(img.Type)
		out := model.ImageInfo{ImageType: t, ImageIndex: idx, Path: img.Path, ImageTag: library.ImageTag(it, img)}
		if !isRemote(img.Path) {
			out.BlurHash = img.BlurHash
			if img.Width > 0 && img.Height > 0 {
				out.Width, out.Height = model.IntPtr(img.Width), model.IntPtr(img.Height)
			}
			if fi, err := statFile(img.Path); err == nil && fi != nil {
				out.Size = fi.Size
			}
		}
		return out
	}
	var multi []string
	for _, img := range it.Images {
		if !library.AllowsMultipleImages(img.Type) {
			list = append(list, info(img, nil))
		} else if !containsExact(multi, img.Type) {
			multi = append(multi, img.Type)
		}
	}
	for _, t := range multi {
		i := 0
		for _, img := range it.Images {
			if img.Type == t {
				list = append(list, info(img, model.IntPtr(i)))
				i++
			}
		}
	}
	return jf.JSON(list)
}

var statFile = func(p string) (*wasmserver.FileInfo, error) {
	if strings.HasPrefix(p, blobPathPrefix) {
		return nil, nil
	}
	return wasmserver.FS.Stat(p)
}

// ---- uploads (stored in blobs; media folders are read-only) ----

var (
	saveItemImages = library.SaveImages
	setUserImage   = jf.SetUserProfileImage
	clearUserImage = jf.ClearUserProfileImage
)

func imageExtFromContentType(ct string) (string, bool) {
	ct = strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0]))
	switch ct {
	case "image/jpeg", "image/jpg":
		return ".jpg", true
	case "image/png", "image/x-png":
		return ".png", true
	case "image/webp":
		return ".webp", true
	case "image/gif":
		return ".gif", true
	case "image/bmp":
		return ".bmp", true
	}
	// Not upstream: SVG (scriptable) and formats the host cannot decode
	// (TIFF, ...) are refused.
	return "", false
}

// sniffRaster returns the extension of a raster image the host can decode
// from its magic bytes, "" for anything else.
func sniffRaster(data []byte) string {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return ".jpg"
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return ".png"
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return ".gif"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return ".webp"
	case len(data) >= 2 && string(data[:2]) == "BM":
		return ".bmp"
	}
	return ""
}

// uploadedImage decodes the base64 request body (GetFromBase64Stream) into
// a blob and returns its "blob:" path. The body must be a JPEG, PNG, GIF,
// WebP or BMP image; its type comes from the bytes, not the header.
func uploadedImage(c *jf.Ctx, keyPrefix string) (string, error) {
	if _, ok := imageExtFromContentType(c.Header("Content-Type")); !ok {
		return "", jf.BadRequest("Incorrect ContentType.")
	}
	raw, err := c.Req.Bytes()
	if err != nil || len(raw) == 0 {
		return "", jf.BadRequest("missing body")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return "", jf.BadRequest("The body is not base64")
	}
	ext := sniffRaster(data)
	if ext == "" {
		return "", jf.BadRequest("Unsupported image format.")
	}
	key := blobKey(keyPrefix + "-" + strconv.FormatInt(time.Now().UnixNano(), 36) + ext)
	if err := blobPut(key, data, MimeType(ext)); err != nil {
		return "", err
	}
	return blobPathPrefix + key, nil
}

func setItemImage(c *jf.Ctx) (*wasmserver.Response, error) {
	it, err := loadItemForCaller(c, c.Param("itemId"))
	if err != nil {
		return nil, err
	}
	t, ok := model.ParseImageType(c.Param("imageType"))
	if !ok {
		return nil, jf.BadRequest("invalid image type")
	}
	p, err := uploadedImage(c, "media/uploads/images/"+it.ID+"/"+string(t))
	if err != nil {
		return nil, err
	}
	img := library.ImageInfo{Path: p, Type: string(t), DateModified: time.Now().UTC()}
	if src, err := imageSource(p); err == nil {
		if w, h, _, err := imageInfo(src); err == nil {
			img.Width, img.Height = w, h
		}
	}
	images := append([]library.ImageInfo{}, it.Images...)
	if library.AllowsMultipleImages(string(t)) {
		idx := routeOrQueryInt(c, "imageIndex")
		if old := itemImageIndex(images, string(t), idx); old >= 0 && idx != nil {
			images[old] = img
		} else {
			images = append(images, img)
		}
	} else {
		replaced := false
		for i := range images {
			if images[i].Type == string(t) {
				images[i] = img
				replaced = true
			}
		}
		if !replaced {
			images = append(images, img)
		}
	}
	if err := saveItemImages(it.ID, images); err != nil {
		return nil, err
	}
	return jf.NoContent()
}

// itemImageIndex returns the slice position of the index-th image of a type.
func itemImageIndex(images []library.ImageInfo, t string, idx *int) int {
	want := 0
	if idx != nil {
		want = *idx
	}
	n := 0
	for i := range images {
		if images[i].Type == t {
			if n == want {
				return i
			}
			n++
		}
	}
	return -1
}

func deleteItemImage(c *jf.Ctx) (*wasmserver.Response, error) {
	it, err := loadItemForCaller(c, c.Param("itemId"))
	if err != nil {
		return nil, err
	}
	t, ok := model.ParseImageType(c.Param("imageType"))
	if !ok {
		return nil, jf.BadRequest("invalid image type")
	}
	pos := itemImageIndex(it.Images, string(t), routeOrQueryInt(c, "imageIndex"))
	if pos < 0 {
		return nil, jf.NotFound("Image not found")
	}
	img := it.Images[pos]
	if strings.HasPrefix(img.Path, blobPathPrefix) {
		_ = wasmserver.Blobs.Delete(strings.TrimPrefix(img.Path, blobPathPrefix))
	}
	images := append(append([]library.ImageInfo{}, it.Images[:pos]...), it.Images[pos+1:]...)
	if err := saveItemImages(it.ID, images); err != nil {
		return nil, err
	}
	return jf.NoContent()
}

func updateItemImageIndex(c *jf.Ctx) (*wasmserver.Response, error) {
	it, err := loadItemForCaller(c, c.Param("itemId"))
	if err != nil {
		return nil, err
	}
	t, ok := model.ParseImageType(c.Param("imageType"))
	if !ok {
		return nil, jf.BadRequest("invalid image type")
	}
	newIndex := queryIntPtr(c, "newIndex")
	if newIndex == nil {
		return nil, jf.BadRequest("newIndex is required")
	}
	from := itemImageIndex(it.Images, string(t), routeOrQueryInt(c, "imageIndex"))
	to := itemImageIndex(it.Images, string(t), newIndex)
	if from < 0 || to < 0 {
		return nil, jf.BadRequest("invalid image index")
	}
	images := append([]library.ImageInfo{}, it.Images...)
	images[from], images[to] = images[to], images[from]
	if err := saveItemImages(it.ID, images); err != nil {
		return nil, err
	}
	return jf.NoContent()
}

// ---- user images ----

func targetUser(c *jf.Ctx) (*jf.User, error) {
	id := orStr(c.Param("userId"), c.Query("userId"))
	u, err := jf.UserFor(c, id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, jf.NotFound("User not found")
	}
	return u, nil
}

func getUserImage(c *jf.Ctx) (*wasmserver.Response, error) {
	id := jf.FormatID(orStr(c.Param("userId"), c.Query("userId")))
	if id == "" && c.Auth != nil {
		id = c.Auth.UserID
	}
	if id == "" {
		return nil, jf.BadRequest("userId is required")
	}
	u, err := getUser(id)
	if err != nil {
		return nil, err
	}
	if u == nil || u.ProfileImage == nil {
		return nil, jf.NotFound("User has no image")
	}
	o, tag, _ := imageRequest(c)
	pi, err := processImage(u.ProfileImage.Path, 0, 0, u.ProfileImage.LastModified, o)
	if err != nil {
		return nil, err
	}
	return imageResult(c, pi, tag, true), nil
}

func postUserImage(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := targetUser(c)
	if err != nil {
		return nil, err
	}
	if c.Auth != nil && c.Auth.UserID != u.ID && !c.Auth.IsAdmin {
		return nil, jf.Forbidden("User is not allowed to update the image.")
	}
	p, err := uploadedImage(c, "media/uploads/users/"+u.ID+"/profile")
	if err != nil {
		return nil, err
	}
	if u.ProfileImage != nil && strings.HasPrefix(u.ProfileImage.Path, blobPathPrefix) {
		_ = wasmserver.Blobs.Delete(strings.TrimPrefix(u.ProfileImage.Path, blobPathPrefix))
	}
	if err := setUserImage(u.ID, p, time.Now().UTC()); err != nil {
		return nil, err
	}
	return jf.NoContent()
}

func deleteUserImage(c *jf.Ctx) (*wasmserver.Response, error) {
	u, err := targetUser(c)
	if err != nil {
		return nil, err
	}
	if c.Auth != nil && c.Auth.UserID != u.ID && !c.Auth.IsAdmin {
		return nil, jf.Forbidden("User is not allowed to delete the image.")
	}
	if u.ProfileImage == nil {
		return jf.NoContent()
	}
	if strings.HasPrefix(u.ProfileImage.Path, blobPathPrefix) {
		_ = wasmserver.Blobs.Delete(strings.TrimPrefix(u.ProfileImage.Path, blobPathPrefix))
	}
	if err := clearUserImage(u.ID); err != nil {
		return nil, err
	}
	return jf.NoContent()
}

// ---- branding splashscreen ----

func brandingConfig() map[string]any {
	m := map[string]any{}
	_ = jf.NamedConfig("branding", &m)
	return m
}

func getSplashscreen(c *jf.Ctx) (*wasmserver.Response, error) {
	cfg := brandingConfig()
	enabled, _ := cfg["SplashscreenEnabled"].(bool)
	if !enabled && (c.Auth == nil || !c.Auth.IsAdmin) {
		return nil, jf.NotFound("Splashscreen disabled")
	}
	loc, _ := cfg["SplashscreenLocation"].(string)
	if !isBrandingBlob(loc) {
		return nil, jf.NotFound("No splashscreen")
	}
	o := &imageOptions{Quality: 90, Formats: clientFormats(c, c.Query("format"))}
	pi, err := processImage(loc, 0, 0, time.Time{}, o)
	if err != nil {
		return nil, err
	}
	return imageResult(c, pi, c.Query("tag"), false), nil
}

// brandingBlobPrefix is the blob path prefix of uploaded splash screens
// (blobKey("media/branding/...")). Only such blobs are served or deleted
// as the splash screen, whatever the stored configuration says.
const brandingBlobPrefix = blobPathPrefix + "media-branding-"

func isBrandingBlob(loc string) bool {
	return strings.HasPrefix(loc, brandingBlobPrefix) && blobKey(strings.TrimPrefix(loc, blobPathPrefix)) == strings.TrimPrefix(loc, blobPathPrefix)
}

func uploadSplashscreen(c *jf.Ctx) (*wasmserver.Response, error) {
	p, err := uploadedImage(c, "media/branding/splashscreen-upload")
	if err != nil {
		return nil, err
	}
	cfg := brandingConfig()
	if old, _ := cfg["SplashscreenLocation"].(string); isBrandingBlob(old) {
		_ = wasmserver.Blobs.Delete(strings.TrimPrefix(old, blobPathPrefix))
	}
	cfg["SplashscreenLocation"] = p
	if err := jf.SaveNamedConfig("branding", cfg); err != nil {
		return nil, err
	}
	return jf.NoContent()
}

func deleteSplashscreen(c *jf.Ctx) (*wasmserver.Response, error) {
	cfg := brandingConfig()
	if old, _ := cfg["SplashscreenLocation"].(string); isBrandingBlob(old) {
		_ = wasmserver.Blobs.Delete(strings.TrimPrefix(old, blobPathPrefix))
	}
	cfg["SplashscreenLocation"] = nil
	if err := jf.SaveNamedConfig("branding", cfg); err != nil {
		return nil, err
	}
	return jf.NoContent()
}

// blobKey maps a logical cache/upload name ("media/imgcache/<hash>.jpg")
// to a valid host blob key: [A-Za-z0-9._-]{1,128} (hostapi blobKeyPattern).
// Separators become "-", other characters "_"; longer names are hashed,
// keeping the extension so MIME types still resolve from the key.
func blobKey(name string) string {
	b := []byte(name)
	for i, c := range b {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
		case c == '/':
			b[i] = '-'
		default:
			b[i] = '_'
		}
	}
	key := string(b)
	if len(key) > 128 {
		ext := pathExt(key)
		if len(ext) > 16 {
			ext = ""
		}
		key = "media-" + jf.MD5ID(name) + ext
	}
	if key == "." || key == ".." {
		key = "_"
	}
	return key
}
