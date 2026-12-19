package scan

import (
	"path"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/library"
)

type indexFile struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
}

// Short-lived hints only. Retry partial batches and periodically allow
// the host to check for evictions or failed background work.
type recentIndex struct {
	size, modified int64
	sent           time.Time
}

var recentIndexes = make(map[string]recentIndex)

// Pass directory metadata in batches after committing the folder diff. This
// also backfills existing libraries without re-probing unchanged titles.
func queueKeyframes(items []*library.Item) {
	now := time.Now()
	var batch []indexFile
	flush := func() {
		if len(batch) == 0 {
			return
		}
		var queued int
		// An older host may not implement this optional optimization.
		if err := wasmserver.Call("media.indexKeyframes", map[string]any{"files": batch}, &queued); err == nil && queued > 0 {
			if queued == len(batch) {
				if len(recentIndexes)+len(batch) > 32768 {
					clear(recentIndexes)
				}
				for _, f := range batch {
					recentIndexes[f.Path] = recentIndex{f.Size, f.Modified, now}
				}
			}
			wasmserver.Log("info", "scan: queued background keyframe indexes", queued)
		}
		batch = batch[:0]
	}
	for _, it := range items {
		if it.IsFolder || !isVideoKind(it.Kind) || it.Data.IsPlaceHolder || library.IsVirtualDataPath(it.Path) {
			continue
		}
		switch strings.ToLower(path.Ext(it.Path)) {
		case ".mkv", ".mp4", ".m4v", ".mov", ".avi":
		default:
			continue
		}
		f := indexFile{Path: it.Path}
		if it.Size != nil {
			f.Size = *it.Size
		}
		if it.DateModified != nil {
			f.Modified = it.DateModified.UnixMilli()
		}
		if r, ok := recentIndexes[f.Path]; ok && f.Modified != 0 && r.modified == f.Modified && r.size == f.Size && now.Sub(r.sent) < time.Hour {
			continue
		}
		batch = append(batch, f)
		if len(batch) == 128 {
			flush()
		}
	}
	flush()
}
