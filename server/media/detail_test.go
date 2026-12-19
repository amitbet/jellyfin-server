package media

import (
	"errors"
	"testing"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/metadata/tmdb"
	"github.com/amitbet/jellyfin-server/server/model"
)

func TestDetailArtwork(t *testing.T) {
	for _, tc := range []struct{ kind, typ, query, variant string }{
		{model.KindPerson, "Primary", "fillWidth=180&fillHeight=270", "w185"},
		{model.KindPerson, "Primary", "maxWidth=360", "h632"},
		{model.KindPerson, "Primary", "maxWidth=650", "original"},
		{model.KindMovie, "Primary", "fillWidth=640&fillHeight=960", "w780"},
		{model.KindMovie, "Backdrop", "maxWidth=1200", "w1280"},
		{model.KindMovie, "Backdrop", "maxWidth=1920", "original"},
		{model.KindMovie, "Primary", "", "original"},
	} {
		t.Run(tc.kind+tc.typ+tc.query, func(t *testing.T) {
			h := newFakeHost(t)
			it := &library.Item{Kind: tc.kind, Images: []library.ImageInfo{{Type: tc.typ, Path: originalArtwork + "detail.jpg"}}}
			previous := netGet
			defer func() { netGet = previous }()
			downloads := 0
			netGet = func(url string) ([]byte, string, error) {
				downloads++
				if url != tmdb.ImageBaseURL+tc.variant+"/detail.jpg" {
					t.Fatal(url)
				}
				return previous(url)
			}
			c := ctx("GET", "/?"+tc.query, map[string]string{"imageType": tc.typ})
			for i := 0; i < 2; i++ {
				mustOK(t)(serveItemImage(c, it))
			}
			if downloads != 1 || len(h.resizes) > 1 {
				t.Fatalf("%d downloads, %d resizes", downloads, len(h.resizes))
			}
			if tc.query == "" && len(h.resizes) != 0 {
				t.Fatal("re-encoded original JPEG")
			}
		})
	}
}

func TestDetailPreviewFallback(t *testing.T) {
	newFakeHost(t)
	path := originalArtwork + "face.jpg"
	it := &library.Item{Kind: model.KindPerson, Images: []library.ImageInfo{{Type: "Primary", Path: path}}}
	previous := netGet
	defer func() { netGet = previous }()
	var urls []string
	netGet = func(url string) ([]byte, string, error) {
		urls = append(urls, url)
		if url != path {
			return nil, "", errors.New("preview unavailable")
		}
		return previous(url)
	}
	c := ctx("GET", "/?maxWidth=180", map[string]string{"imageType": "Primary"})
	for i := 0; i < 2; i++ {
		mustOK(t)(serveItemImage(c, it))
	}
	if len(urls) != 2 || urls[0] != tmdb.ImageBaseURL+"w185/face.jpg" || urls[1] != path {
		t.Fatal(urls)
	}
}

func TestDetailExactSizePreview(t *testing.T) {
	h := newFakeHost(t)
	prev := imageInfo
	defer func() { imageInfo = prev }()
	imageInfo = func(wasmserver.ImageSource) (int, int, string, error) { return 500, 750, "image/jpeg", nil }
	it := &library.Item{Kind: model.KindMovie, Images: []library.ImageInfo{{Type: "Primary", Path: originalArtwork + "poster.jpg"}}}
	c := ctx("GET", "/?fillWidth=500&fillHeight=750&quality=96", map[string]string{"imageType": "Primary"})
	r := mustOK(t)(serveItemImage(c, it))
	if len(h.resizes) != 0 || r.Blob == nil || r.Blob.Key != remoteImageKey(tmdb.ImageBaseURL+"w500/poster.jpg") {
		t.Fatal("expected unmodified preview")
	}
}
