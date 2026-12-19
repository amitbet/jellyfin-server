// Ports CollectionFolderImageProvider and the wide layout in StripCollageBuilder.
package media

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	libraryArtWidth  = 960
	libraryArtHeight = 540
	libraryArtPrefix = "media-library-art-"
	libraryArtMaxAge = 7 * 24 * time.Hour
)

var lastLibraryArtID string

func init() {
	jf.AddMigration("0502_media_libraryart", `CREATE TABLE IF NOT EXISTS _LibraryArtBlobs (Key TEXT PRIMARY KEY, ItemId TEXT NOT NULL)`)
	jf.AddJob(&jf.Job{Name: "Library artwork", Hidden: true, DeferDuringPlayback: true, Run: updateLibraryArt})
}

// Run off the request path, including on installs whose libraries have
// already been scanned. Subsequent passes pick up artwork added by TMDb.
func updateLibraryArt(nowMs int64) (int64, error) {
	if err := pruneLibraryArt(); err != nil {
		wasmserver.Log("warn", "library artwork cleanup", err.Error())
	}
	now := time.UnixMilli(nowMs).UTC()
	var folder struct{ Id string }
	found, err := jf.QueryOne(&folder, `SELECT v.Id FROM VirtualFolders v
		WHERE v.Id > ? AND COALESCE(v.RefreshStatus, '') <> 'Active'
		AND NOT EXISTS (
			SELECT 1 FROM BaseItemImageInfos i WHERE i.ItemId = v.Id AND i.ImageType = ?
			AND (i.Path NOT GLOB ? OR i.DateModified > ?))
		ORDER BY v.Id LIMIT 1`, lastLibraryArtID, model.ImagePrimary.Number(), blobPathPrefix+libraryArtPrefix+"*", jf.DBTime(now.Add(-libraryArtMaxAge)))
	if err != nil || !found {
		lastLibraryArtID = ""
		return 0, err
	}
	lastLibraryArtID = folder.Id
	return 100, refreshLibraryArt(folder.Id, now)
}

func refreshLibraryArt(id string, now time.Time) error {
	folder, err := library.GetItem(id)
	if err != nil || folder == nil {
		return err
	}
	items, err := libraryArtCandidates(folder)
	if err != nil {
		return err
	}

	deadline := time.Now().Add(2500 * time.Millisecond)
	for _, item := range items {
		for _, kind := range []string{"Backdrop", "Primary", "Thumb"} {
			if time.Now().After(deadline) {
				return nil
			}
			img := item.GetImage(kind, 0)
			if img == nil {
				continue
			}
			source := loadLibraryArt(img)
			if source == nil {
				continue
			}
			var data bytes.Buffer
			if err := jpeg.Encode(&data, renderLibraryArt(source, folder.Name), &jpeg.Options{Quality: 90}); err != nil {
				return err
			}
			return saveLibraryArt(id, now, data.Bytes())
		}
	}
	return nil
}

func libraryArtCandidates(folder *library.Item) ([]*library.Item, error) {
	q := &model.InternalItemsQuery{
		ParentId: folder.ID, Recursive: true, Limit: model.Ptr(8),
		OrderBy:    []model.OrderBy{{SortBy: model.SortRandom}},
		ImageTypes: []string{"Primary", "Backdrop", "Thumb"},
	}
	switch folder.CollectionType() {
	case model.CollectionMovies:
		q.IncludeItemTypes = []string{model.KindMovie}
	case model.CollectionTvShows:
		q.IncludeItemTypes = []string{model.KindSeries}
	case model.CollectionMusic:
		artists := *q
		artists.ParentId = ""
		artists.AncestorIds = []string{folder.ID}
		results, _, err := library.QueryItemValues(&artists, library.AllArtistsValueTypes, model.KindMusicArtist)
		if err != nil {
			return nil, err
		}
		items := make([]*library.Item, 0, len(results))
		for _, result := range results {
			items = append(items, result.Item)
		}
		if len(items) > 0 {
			return items, nil
		}
		q.IncludeItemTypes = []string{model.KindMusicAlbum}
	case model.CollectionMusicVideos:
		q.IncludeItemTypes = []string{model.KindMusicVideo}
	case model.CollectionBooks:
		q.IncludeItemTypes = []string{model.KindBook, model.KindAudioBook}
	case model.CollectionBoxSets:
		q.IncludeItemTypes = []string{model.KindBoxSet}
	case model.CollectionHomeVideos, model.CollectionPhotos:
		q.IncludeItemTypes = []string{model.KindVideo, model.KindPhoto}
	default:
		q.IncludeItemTypes = []string{model.KindVideo, model.KindAudio, model.KindPhoto, model.KindMovie, model.KindSeries}
	}
	items, _, err := library.QueryItems(q)
	return items, err
}

func loadLibraryArt(img *library.ImageInfo) image.Image {
	path := img.Path
	if strings.HasPrefix(path, originalArtwork) {
		variant := "w780"
		if img.Type == "Backdrop" {
			variant = "w1280"
		}
		path = strings.TrimSuffix(originalArtwork, "original/") + variant + "/" + strings.TrimPrefix(path, originalArtwork)
	} else if isRemote(path) {
		// The background worker only requests artwork from the existing
		// TMDb allowlist. Local files and previously saved blobs also work.
		return nil
	}
	src, err := imageSource(path)
	if err != nil {
		return nil
	}
	resized, err := imageResize(src, libraryArtWidth, libraryArtWidth, 90, "png")
	if err != nil || resized == nil {
		return nil
	}
	decoded, _ := png.Decode(bytes.NewReader(resized.Data))
	return decoded
}

func renderLibraryArt(source image.Image, name string) image.Image {
	cover := image.NewRGBA(image.Rect(0, 0, libraryArtWidth, libraryArtHeight))
	bounds := source.Bounds()
	if width := bounds.Dy() * libraryArtWidth / libraryArtHeight; width < bounds.Dx() {
		bounds.Min.X += (bounds.Dx() - width) / 2
		bounds.Max.X = bounds.Min.X + max(width, 1)
	}
	bounds.Max.Y = bounds.Min.Y + min(bounds.Dy(), max(1, bounds.Dx()*libraryArtHeight/libraryArtWidth))
	draw.Draw(cover, cover.Bounds(), image.Black, image.Point{}, draw.Src)
	xdraw.BiLinear.Scale(cover, cover.Bounds(), source, bounds, draw.Over, nil)
	draw.Draw(cover, cover.Bounds(), image.NewUniform(color.RGBA{A: 0x78}), image.Point{}, draw.Over)

	// The guest has no system fonts. Leave names the bundled font cannot
	// render to the client's library label below the card.
	typeface, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return cover
	}
	createFace := func(size float64) (font.Face, error) {
		return opentype.NewFace(typeface, &opentype.FaceOptions{Size: size, DPI: 72})
	}
	face, err := createFace(112)
	if err != nil {
		return cover
	}
	defer func() { _ = face.Close() }()
	for _, r := range name {
		if _, ok := face.GlyphAdvance(r); !ok {
			return cover
		}
	}
	width := font.MeasureString(face, name).Ceil()
	if width > libraryArtWidth*95/100 {
		scaled, err := createFace(112 * 0.9 * libraryArtWidth / float64(width))
		if err != nil {
			return cover
		}
		_ = face.Close()
		face = scaled
		width = font.MeasureString(face, name).Ceil()
	}
	drawer := font.Drawer{
		Dst: cover, Src: image.White, Face: face,
		Dot: fixed.P((libraryArtWidth-width)/2, libraryArtHeight/2+face.Metrics().XHeight.Round()/2),
	}
	drawer.DrawString(name)
	return cover
}

func saveLibraryArt(id string, now time.Time, data []byte) error {
	key := libraryArtPrefix + library.NewID() + ".jpg"
	stored := false
	err := library.InTx(func() error {
		it, err := library.GetItem(id)
		if err != nil || it == nil {
			return err
		}
		// An administrator may have uploaded a cover while this job was
		// rendering. Check again under the same write lock as SaveImages.
		old := it.GetImage("Primary", 0)
		if old != nil && (!strings.HasPrefix(old.Path, blobPathPrefix+libraryArtPrefix) || now.Sub(old.DateModified) < libraryArtMaxAge) {
			return nil
		}
		if err := blobPut(key, data, "image/jpeg"); err != nil {
			return err
		}
		stored = true
		if _, err := jf.Exec(`INSERT INTO _LibraryArtBlobs (Key, ItemId) VALUES (?, ?)`, key, id); err != nil {
			return err
		}
		images := it.Images
		img := library.ImageInfo{Path: blobPathPrefix + key, Type: "Primary", Width: libraryArtWidth, Height: libraryArtHeight, DateModified: now}
		if old != nil {
			*old = img
		} else {
			images = append(images, img)
		}
		return library.SaveImages(id, images)
	})
	if stored {
		if err != nil {
			_ = blobDelete(key)
		} else {
			library.NotifyLibraryChanged(nil, []string{id}, nil)
		}
	}
	return err
}

// Uploads, regeneration and library deletion leave old blob keys unreferenced.
func pruneLibraryArt() error {
	var rows []struct{ Key string }
	if err := jf.QueryRows(&rows, `SELECT a.Key FROM _LibraryArtBlobs a WHERE NOT EXISTS (
		SELECT 1 FROM BaseItemImageInfos i WHERE i.ItemId = a.ItemId AND i.Path = ? || a.Key)
		LIMIT 8`, blobPathPrefix); err != nil {
		return err
	}
	for _, row := range rows {
		if err := blobDelete(row.Key); err != nil {
			return err
		}
		if _, err := jf.Exec(`DELETE FROM _LibraryArtBlobs WHERE Key = ?`, row.Key); err != nil {
			return err
		}
	}
	return nil
}
