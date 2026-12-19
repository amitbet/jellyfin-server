package media

import (
	"bytes"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/cmd/devserver/devhost"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/metadata/tmdb"
	"github.com/amitbet/jellyfin-server/server/model"
)

func TestLibraryArtwork(t *testing.T) {
	host, err := devhost.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	oldHost, oldCursor, oldGet := wasmserver.TestHost, lastLibraryArtID, netGet
	t.Cleanup(func() {
		wasmserver.TestHost, lastLibraryArtID, netGet = oldHost, oldCursor, oldGet
		host.DB.Close()
	})
	wasmserver.TestHost = host.Call
	lastLibraryArtID = ""
	if err := jf.OnStart(&wasmserver.HookContext{}); err != nil {
		t.Fatal(err)
	}
	addLibrary := func(name, path string) string {
		t.Helper()
		opts := model.NewLibraryOptions()
		opts.PathInfos = []model.MediaPathInfo{{Path: path}}
		if err := library.AddVirtualFolder(name, model.CollectionMovies, opts, false); err != nil {
			t.Fatal(err)
		}
		return library.CollectionFolderID(name)
	}
	moviesID := addLibrary("Movies", "/media/movies")
	emptyID := addLibrary("Empty", "/media/empty")
	top := library.PhysicalFolderID("/media/movies")
	movie := &library.Item{
		ID: movieID, Kind: model.KindMovie, Name: "Movie", Path: "/media/movies/Movie.mkv",
		ParentID: top, TopParentID: top,
		Images: []library.ImageInfo{
			{Path: originalArtwork + "poster.jpg", Type: "Primary"},
			{Path: originalArtwork + "backdrop.jpg", Type: "Backdrop"},
		},
	}
	if err := library.SaveItem(movie); err != nil {
		t.Fatal(err)
	}
	downloads := 0
	netGet = func(url string) ([]byte, string, error) {
		downloads++
		if url != tmdb.ImageBaseURL+"w1280/backdrop.jpg" {
			t.Fatalf("unexpected artwork download %s", url)
		}
		return solidPNG(960, 540, color.RGBA{R: 200, A: 255}), "image/png", nil
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	runPass := func(when time.Time) {
		t.Helper()
		for i := 0; i < 3; i++ {
			after, err := updateLibraryArt(when.UnixMilli())
			if err != nil {
				t.Fatal(err)
			}
			if after == 0 {
				return
			}
		}
		t.Fatal("artwork job did not finish a pass")
	}
	getFolder := func(id string) *library.Item {
		t.Helper()
		folder, err := library.GetItem(id)
		if err != nil || folder == nil {
			t.Fatalf("library %s: %v", id, err)
		}
		return folder
	}

	runPass(now)
	folder := getFolder(moviesID)
	img := folder.GetImage("Primary", 0)
	if img == nil || img.Width != 960 || img.Height != 540 || downloads != 1 {
		t.Fatalf("generated image = %+v, downloads = %d", img, downloads)
	}
	if getFolder(emptyID).HasImage("Primary") {
		t.Fatal("empty library borrowed artwork from another library")
	}
	dto, err := library.ToDto(folder, model.NewDtoOptions(true), nil)
	if err != nil || dto.ImageTags["Primary"] == "" {
		t.Fatalf("expected a Primary tag in the library DTO, got %+v (%v)", dto, err)
	}
	response := mustOK(t)(getItemImage(ctx("GET", "/", map[string]string{"itemId": moviesID, "imageType": "Primary"})))
	if response.Blob == nil {
		t.Fatalf("expected a blob response, got %+v", response)
	}
	key := response.Blob.Key
	blob, err := wasmserver.Blobs.Get(key)
	if err != nil || blob == nil {
		t.Fatalf("can't read generated artwork: %v", err)
	}
	cover, err := jpeg.Decode(bytes.NewReader(blob.Data))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, _, _ := cover.At(1, 1).RGBA(); r>>8 < 95 || r>>8 > 115 || g>>8 > 5 {
		t.Fatalf("expected a darkened red backdrop, got %v", cover.At(1, 1))
	}
	title := false
	for y := 200; y < 340 && !title; y++ {
		for x := 150; x < 810; x++ {
			r, g, b, _ := cover.At(x, y).RGBA()
			if r>>8 > 240 && g>>8 > 240 && b>>8 > 240 {
				title = true
				break
			}
		}
	}
	if !title {
		t.Fatal("library title missing")
	}

	runPass(now.Add(time.Hour))
	if getFolder(moviesID).GetImage("Primary", 0).Path != img.Path {
		t.Fatal("fresh artwork was regenerated")
	}
	runPass(now.Add(8 * 24 * time.Hour))
	folder = getFolder(moviesID)
	rotated := folder.GetImage("Primary", 0)
	if rotated == nil || rotated.Path == img.Path || library.ImageTag(folder, *rotated) == dto.ImageTags["Primary"] {
		t.Fatalf("stale artwork was not rotated: %+v", rotated)
	}
	if blobExists(key) {
		t.Fatal("previous generated artwork was not cleaned up")
	}

	custom := library.ImageInfo{Path: "blob:custom-cover", Type: "Primary", DateModified: now}
	if err := library.SaveImages(moviesID, []library.ImageInfo{custom}); err != nil {
		t.Fatal(err)
	}
	// Simulate a generated result finishing after the upload.
	if err := saveLibraryArt(moviesID, now.Add(16*24*time.Hour), blob.Data); err != nil {
		t.Fatal(err)
	}
	runPass(now.Add(16 * 24 * time.Hour))
	if img := getFolder(moviesID).GetImage("Primary", 0); img == nil || img.Path != custom.Path {
		t.Fatalf("custom artwork was overwritten: %+v", img)
	}
}
