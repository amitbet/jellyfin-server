// Port of MediaBrowser.Providers/MediaInfo/EmbeddedImageProvider.cs
// ("Embedded Image Extractor", order 99) and VideoImageProvider.cs
// ("Screen Grabber", order 100), with the enablement check of
// MediaBrowser.Controller/BaseItemManager/BaseItemManager.cs
// IsImageFetcherEnabled and ProviderManager.CanRefreshImages.
//
// Upstream runs these dynamic image providers after the remote ones, so a
// TMDb poster wins over a grabbed frame. Here remote metadata runs later in
// its own job, so the grab is stored under a recognisable blob key
// (IsDynamicImage) and metadata/remote replaces it with a remote Primary.
// Matroska attachments (cover.jpg as an attachment, not a stream) need
// ffmpeg -dump_attachment, which the host media API does not offer; only
// embedded image streams (attached_pic) are extracted.
package scan

import (
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
)

const (
	embeddedImageFetcher = "Embedded Image Extractor"
	screenGrabberFetcher = "Screen Grabber"
)

// EmbeddedImageProvider._primaryImageFileNames.
var primaryImageNames = []string{"poster", "folder", "cover", "default", "movie", "show"}

// GrabVideoFrame extracts a JPEG at atSeconds (stream < 0) or an embedded
// image stream, stores it in a blob and returns the image path ("" when
// none). Tests replace it.
var GrabVideoFrame = func(itemID, path string, atSeconds float64, stream int, kind string) string {
	data, err := wasmserver.Media.ExtractImage(path, atSeconds, stream, 0)
	if err != nil || len(data) == 0 {
		if err != nil {
			wasmserver.Log("info", "scan: image extraction", path, err.Error())
		}
		return ""
	}
	key := library.DynamicImageKey(itemID, kind)
	if _, err := wasmserver.Blobs.Put(key, data, "image/jpeg"); err != nil {
		return ""
	}
	return "blob:" + key
}

// imageFetcherEnabled is BaseItemManager.IsImageFetcherEnabled: the
// library's TypeOptions for the item type when present, otherwise the
// server's MetadataOptions.DisabledImageFetchers.
func imageFetcherEnabled(it *library.Item, lopts *model.LibraryOptions, name string) bool {
	if lopts != nil {
		for _, t := range lopts.TypeOptions {
			if strings.EqualFold(t.Type, it.Kind) {
				for _, f := range t.ImageFetchers {
					if strings.EqualFold(f, name) {
						return true
					}
				}
				return false
			}
		}
	}
	if cfg := jf.ServerConfig(); cfg != nil {
		for _, mo := range cfg.MetadataOptions {
			if strings.EqualFold(mo.ItemType, it.Kind) {
				for _, f := range mo.DisabledImageFetchers {
					if strings.EqualFold(f, name) {
						return false
					}
				}
				return true
			}
		}
	}
	return true
}

// applyDynamicImages fills a missing Primary image of a video from an
// embedded picture or a frame grab.
func applyDynamicImages(it *library.Item, res *refreshResult, lopts *model.LibraryOptions, opts RefreshOptions) {
	if !isVideoKind(it.Kind) || it.HasImage("Primary") || !res.probed {
		return
	}
	// Supports(): file protocol, not a shortcut, not a placeholder.
	if it.Path == "" || library.IsVirtualDataPath(it.Path) || it.Data.IsPlaceHolder || it.Data.Extra["IsShortcut"] == "true" || it.Data.VideoType == "Dvd" {
		return
	}
	if it.IsLocked && opts.MetadataRefreshMode != "FullRefresh" {
		return
	}
	if imageFetcherEnabled(it, lopts, embeddedImageFetcher) {
		var images []model.MediaStream
		for _, s := range res.streams {
			if s.Type == model.StreamEmbeddedImage {
				images = append(images, s)
			}
		}
		if len(images) > 0 {
			pick := images[0]
			for _, s := range images {
				if containsAnyFold(s.Comment, primaryImageNames) {
					pick = s
					break
				}
			}
			if p := GrabVideoFrame(it.ID, it.Path, 0, pick.Index, "embedded"); p != "" {
				setImage(it, library.ImageInfo{Path: p, Type: "Primary", DateModified: nowFn()})
				return
			}
		}
	}
	if imageFetcherEnabled(it, lopts, screenGrabberFetcher) {
		hasVideo := false
		for _, s := range res.streams {
			if s.Type == model.StreamVideo {
				hasVideo = true
				break
			}
		}
		if !hasVideo {
			return
		}
		// VideoImageProvider: 10% into the video when the duration is
		// known, otherwise 10 seconds.
		at := 10.0
		if it.RunTimeTicks != nil && *it.RunTimeTicks > 0 {
			at = float64(*it.RunTimeTicks/10) / 1e7
		}
		if p := GrabVideoFrame(it.ID, it.Path, at, -1, "grab"); p != "" {
			setImage(it, library.ImageInfo{Path: p, Type: "Primary", DateModified: nowFn()})
		}
	}
}

func containsAnyFold(s string, names []string) bool {
	s = strings.ToLower(s)
	for _, n := range names {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}
