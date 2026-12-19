package scan_test

import (
	"path/filepath"
	"testing"

	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/library/scan"
	"github.com/amitbet/jellyfin-server/server/model"
)

// VideoImageProvider: a video without local art gets a frame 10% into its
// runtime (fakeProbe: 5400 s → 540 s); a poster.jpg wins; disabling
// "Screen Grabber" in the library's TypeOptions turns it off.
func TestScreenGrabber(t *testing.T) {
	e := setup(t)
	type grab struct {
		path   string
		at     float64
		stream int
	}
	var grabs []grab
	scan.GrabVideoFrame = func(itemID, path string, at float64, stream int, kind string) string {
		grabs = append(grabs, grab{path, at, stream})
		return "blob:" + library.DynamicImageKey(itemID, kind)
	}
	movies := e.addLibrary("Movies", model.CollectionMovies, "Movies")
	write(t, filepath.Join(movies, "Bare (2020)", "Bare (2020).mkv"), "")
	write(t, filepath.Join(movies, "Art (2021)", "Art (2021).mkv"), "")
	write(t, filepath.Join(movies, "Art (2021)", "poster.jpg"), "img")
	e.runScan()

	if len(grabs) != 1 || filepath.Base(grabs[0].path) != "Bare (2020).mkv" || grabs[0].at != 540 || grabs[0].stream != -1 {
		t.Fatalf("grabs %+v", grabs)
	}
	bare := e.find(model.KindMovie, "Bare")
	if bare == nil {
		bare = e.find(model.KindMovie, "Bare (2020)")
	}
	img := bare.GetImage("Primary", 0)
	if img == nil || !img.IsDynamicImage() {
		t.Fatalf("bare images %+v", bare.Images)
	}

	// Disabled through TypeOptions (what jellyfin-web saves).
	tv := filepath.Join(e.media, "TV")
	opts := model.NewLibraryOptions()
	opts.EnableInternetProviders = false
	opts.PathInfos = []model.MediaPathInfo{{Path: tv}}
	opts.TypeOptions = []model.TypeOptions{{Type: "Episode", ImageFetchers: []string{"Embedded Image Extractor"}}}
	write(t, filepath.Join(tv, "Show", "Season 01", "Show S01E01.mkv"), "")
	if err := library.AddVirtualFolder("Shows", model.CollectionTvShows, opts, false); err != nil {
		t.Fatal(err)
	}
	grabs = nil
	e.runScan()
	if e.count(model.KindEpisode) != 1 {
		t.Fatal("episode not scanned")
	}
	if len(grabs) != 0 {
		t.Fatalf("screen grabber ran although disabled: %+v", grabs)
	}
}
