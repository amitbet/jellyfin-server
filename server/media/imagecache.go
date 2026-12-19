// Bounded image cache. Not upstream (Jellyfin's ImageProcessor writes an
// unbounded cache directory): resized images live in the server's blob
// quota, so the cache keys only on the output that is actually produced
// (sizes clamped to the source and rounded to buckets, quality bucketed)
// and is capped with least-recently-used eviction tracked in SQLite.
package media

import (
	"math"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/media/imaging"
	"github.com/amitbet/jellyfin-server/server/model"
)

// ImageCacheMaxBytes caps the resized-image cache (a var for tests).
var ImageCacheMaxBytes int64 = 512 << 20

// imageCacheTouchEvery limits LastUsed updates on cache hits.
const imageCacheTouchEvery = time.Hour

func init() {
	jf.AddJob(&jf.Job{Name: "Movie poster cache", Hidden: true, DeferDuringPlayback: true, Run: warmMoviePosters})
	jf.AddMigration("0501_media_imagecache", `CREATE TABLE IF NOT EXISTS _ImageCache (Key TEXT PRIMARY KEY, Size INTEGER NOT NULL, LastUsed INTEGER NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS IX_ImageCache_LastUsed ON _ImageCache (LastUsed)`)
}

var blobDelete = func(key string) error { return wasmserver.Blobs.Delete(key) }

// clampQuality maps a requested quality to 4..100 in steps of 4.
func clampQuality(q int) int {
	if q < 4 {
		q = 4
	}
	if q > 100 {
		q = 100
	}
	return (q + 2) / 4 * 4
}

// bucketDim rounds a dimension up to one of 16 steps per power of two
// (32, 34, 36, ... 64, 68, 72, ...).
func bucketDim(v int) int {
	if v <= 32 {
		return max(v, 1)
	}
	step := 1 << (int(math.Floor(math.Log2(float64(v)))) - 4)
	return (v + step - 1) / step * step
}

// bucketSize rounds the output size up to a bucket, keeping the aspect
// ratio and never exceeding the source.
func bucketSize(s, orig imaging.Size) imaging.Size {
	if s.Width <= 0 || s.Height <= 0 {
		return s
	}
	if orig.Width > 0 && orig.Height > 0 && (s.Width >= orig.Width || s.Height >= orig.Height) {
		return orig
	}
	w := bucketDim(s.Width)
	// The height follows the source's aspect ratio (Jellyfin's resize
	// keeps it), so requests in one width bucket share a size.
	aw, ah := s.Width, s.Height
	if orig.Width > 0 && orig.Height > 0 {
		aw, ah = orig.Width, orig.Height
	}
	h := int(math.Round(float64(w) * float64(ah) / float64(aw)))
	if orig.Width > 0 && orig.Height > 0 && (w >= orig.Width || h >= orig.Height) {
		return orig
	}
	return imaging.Size{Width: w, Height: max(h, 1)}
}

// imageCacheHit reports a cached blob and refreshes its LRU position.
func imageCacheHit(key string) bool {
	if !blobExists(key) {
		_, _ = jf.Exec(`DELETE FROM _ImageCache WHERE Key = ?`, key)
		return false
	}
	now := time.Now().UnixMilli()
	_, _ = jf.Exec(`UPDATE _ImageCache SET LastUsed = ? WHERE Key = ? AND LastUsed < ?`, now, key, now-imageCacheTouchEvery.Milliseconds())
	return true
}

// imageCacheAdd records a stored blob and evicts the least recently used
// entries above the cap.
func imageCacheAdd(key string, size int) {
	now := time.Now().UnixMilli()
	if _, err := jf.Exec(`INSERT OR REPLACE INTO _ImageCache(Key, Size, LastUsed) VALUES(?,?,?)`, key, size, now); err != nil {
		return
	}
	var total struct {
		N int64 `json:"n"`
	}
	if _, err := jf.QueryOne(&total, `SELECT COALESCE(SUM(Size), 0) AS n FROM _ImageCache`); err != nil || total.N <= ImageCacheMaxBytes {
		return
	}
	excess := total.N - ImageCacheMaxBytes
	for excess > 0 {
		var rows []struct {
			Key  string `json:"Key"`
			Size int64  `json:"Size"`
		}
		if err := jf.QueryRows(&rows, `SELECT Key, Size FROM _ImageCache WHERE Key <> ? ORDER BY LastUsed, Key LIMIT 64`, key); err != nil || len(rows) == 0 {
			return
		}
		for _, r := range rows {
			if excess <= 0 {
				break
			}
			_ = blobDelete(r.Key)
			_, _ = jf.Exec(`DELETE FROM _ImageCache WHERE Key = ?`, r.Key)
			excess -= r.Size
		}
	}
}

// Walk existing and newly inserted poster rows once per jobs runtime.
// A failed prefetch leaves the normal on-demand fetch available.
var lastPosterRow int64

func warmMoviePosters(_ int64) (int64, error) {
	var rows []struct {
		Seq    int64
		ItemId string
	}
	err := jf.QueryRows(&rows, `SELECT i.rowid AS Seq, i.ItemId FROM BaseItemImageInfos i
		JOIN BaseItems b ON b.Id = i.ItemId
		WHERE i.rowid > ? AND i.ImageType = ? AND b.Type = ?
		ORDER BY i.rowid LIMIT 1`, lastPosterRow, model.ImagePrimary.Number(), library.TypeName(model.KindMovie))
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	lastPosterRow = rows[0].Seq
	it, err := library.GetImageItem(rows[0].ItemId)
	if err != nil || it == nil {
		return 100, err
	}
	img := itemImage(it, "Primary", 0)
	if img == nil || (isRemote(img.Path) && !strings.HasPrefix(img.Path, originalArtwork)) {
		return 100, nil
	}
	// Prepare Jellyfin Web's Movies grid on the isolated jobs worker. Keep
	// one resize per tick so playback can suspend work between posters.
	w, h := 400, 600
	o := &imageOptions{FillWidth: &w, FillHeight: &h, Quality: 96, Formats: []model.ImageFormat{model.FormatWebp, model.FormatJpg, model.FormatPng}}
	path, width, height := artworkSource(it.Kind, img, o)
	if _, err := processImage(path, width, height, img.DateModified, o); err != nil && isRemote(path) {
		return 5000, nil
	}
	return 100, nil
}
