package localimages

import (
	"strings"
	"testing"
)

func fakeFS(paths ...string) Lister {
	return func(dir string) []File {
		var out []File
		seen := map[string]bool{}
		for _, p := range paths {
			if !strings.HasPrefix(p, dir+"/") {
				continue
			}
			rest := p[len(dir)+1:]
			if i := strings.IndexByte(rest, '/'); i >= 0 {
				d := dir + "/" + rest[:i]
				if !seen[d] {
					seen[d] = true
					out = append(out, File{Path: d, IsDirectory: true})
				}
				continue
			}
			out = append(out, File{Path: p, Size: 10})
		}
		return out
	}
}

func types(images []Image) map[string][]string {
	m := map[string][]string{}
	for _, i := range images {
		m[i.Type] = append(m[i.Type], i.File.Path)
	}
	return m
}

func TestMovieFolderImages(t *testing.T) {
	d := "/m/Movie (2010)"
	fs := fakeFS(d+"/Movie (2010).mkv", d+"/poster.jpg", d+"/folder.png", d+"/fanart.jpg", d+"/fanart-1.jpg", d+"/logo.png",
		d+"/banner.jpg", d+"/landscape.jpg", d+"/disc.png", d+"/clearart.png", d+"/extrafanart/a.jpg", d+"/extrafanart/b.jpg")
	got := types(Merge(GetImages(Item{Kind: "Movie", Path: d + "/Movie (2010).mkv"}, fs, "")))
	// folder.png sorts first by extension index (.png) but "poster" is preferred by name order.
	if got["Primary"][0] != d+"/poster.jpg" {
		t.Errorf("primary %v", got["Primary"])
	}
	if len(got["Backdrop"]) != 4 {
		t.Errorf("backdrops %v", got["Backdrop"])
	}
	for _, k := range []string{"Logo", "Banner", "Thumb", "Disc", "Art"} {
		if len(got[k]) != 1 {
			t.Errorf("%s: %v", k, got[k])
		}
	}
}

func TestMixedFolderUsesPrefix(t *testing.T) {
	d := "/m"
	fs := fakeFS(d+"/A.mkv", d+"/A-poster.jpg", d+"/poster.jpg", d+"/B.mkv")
	got := types(GetImages(Item{Kind: "Movie", Path: d + "/A.mkv", IsInMixedFolder: true}, fs, ""))
	if len(got["Primary"]) != 1 || got["Primary"][0] != d+"/A-poster.jpg" {
		t.Errorf("primary %v", got["Primary"])
	}
}

func TestSeasonImagesFromSeries(t *testing.T) {
	s := "/tv/Show"
	fs := fakeFS(s+"/season01-poster.jpg", s+"/season-specials-poster.jpg", s+"/Season 1/e.mkv")
	one := 1
	got := types(GetImages(Item{Kind: "Season", Path: s + "/Season 1", IsFolder: true, IndexNumber: &one, Name: "Season 1"}, fs, s))
	if len(got["Primary"]) != 1 || got["Primary"][0] != s+"/season01-poster.jpg" {
		t.Errorf("season primary %v", got["Primary"])
	}
	zero := 0
	got = types(GetImages(Item{Kind: "Season", Path: s + "/Specials", IsFolder: true, IndexNumber: &zero, Name: "Specials"}, fs, s))
	if len(got["Primary"]) != 1 || got["Primary"][0] != s+"/season-specials-poster.jpg" {
		t.Errorf("specials primary %v", got["Primary"])
	}
}

func TestEpisodeThumb(t *testing.T) {
	d := "/tv/Show/Season 1"
	fs := fakeFS(d+"/S01E01.mkv", d+"/S01E01-thumb.jpg", d+"/metadata/S01E01.jpg", d+"/S01E02.mkv")
	got := types(GetImages(Item{Kind: "Episode", Path: d + "/S01E01.mkv"}, fs, ""))
	if len(got["Primary"]) != 2 {
		t.Errorf("episode %v", got)
	}
}
