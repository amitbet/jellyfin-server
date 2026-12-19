// Port of the [Fact] and [MemberData] tests in tests/Jellyfin.Naming.Tests:
// Video/StackTests.cs, VideoListResolverTests.cs, MultiVersionTests.cs,
// Format3DTests.cs, StubTests.cs, VideoResolverTests.cs,
// AudioBook/*.cs and Common/NamingOptionsTest.cs.
package naming

import (
	"testing"
)

type stackWant struct {
	name  string
	count int
}

func TestUpstreamStacks(t *testing.T) {
	o := NewNamingOptions()
	files := func(name string, in []string, want ...stackWant) {
		t.Run(name, func(t *testing.T) {
			got := ResolveFileStacks(in, o)
			checkStacks(t, got, want)
		})
	}
	dirs := func(name string, in []string, want ...stackWant) {
		t.Run(name, func(t *testing.T) {
			checkStacks(t, ResolveDirectoryStacks(in, o), want)
		})
	}
	files("TestSimpleStack", []string{"Bad Boys (2006) part1.mkv", "Bad Boys (2006) part2.mkv", "Bad Boys (2006) part3.mkv", "Bad Boys (2006) part4.mkv", "Bad Boys (2006)-trailer.mkv"}, stackWant{"Bad Boys (2006)", 4})
	files("TestFalsePositives", []string{"Bad Boys (2006).mkv", "Bad Boys (2007).mkv"})
	files("TestFalsePositives2", []string{"Bad Boys 2006.mkv", "Bad Boys 2007.mkv"})
	files("TestFalsePositives3", []string{"300 (2006).mkv", "300 (2007).mkv"})
	files("TestFalsePositives4", []string{"300 2006.mkv", "300 2007.mkv"})
	files("TestFalsePositives5", []string{"Star Trek 1 - The motion picture.mkv", "Star Trek 2- The wrath of khan.mkv"})
	files("TestFalsePositives6", []string{"Red Riding in the Year of Our Lord 1983 (2009).mkv", "Red Riding in the Year of Our Lord 1980 (2009).mkv", "Red Riding in the Year of Our Lord 1974 (2009).mkv"})
	files("TestStackName", []string{"d:/movies/300 2006 part1.mkv", "d:/movies/300 2006 part2.mkv"}, stackWant{"300 2006", 2})
	files("ResolveFiles_GivenPartInMiddleOfName_ReturnsNoStack", []string{
		"Bad Boys (2006).part1.stv.unrated.multi.1080p.bluray.x264-rough.mkv", "Bad Boys (2006).part2.stv.unrated.multi.1080p.bluray.x264-rough.mkv",
		"Bad Boys (2006).part3.stv.unrated.multi.1080p.bluray.x264-rough.mkv", "Bad Boys (2006).part4.stv.unrated.multi.1080p.bluray.x264-rough.mkv", "Bad Boys (2006)-trailer.mkv"})
	files("ResolveFiles_FileNamesWithMissingPartType_ReturnsNoStack", []string{"Bad Boys (2006).mkv", "Bad Boys (2006) 1.mkv", "Bad Boys (2006) 2.mkv", "Bad Boys (2006) 3.mkv", "Bad Boys (2006)-trailer.mkv"})
	files("TestSimpleStackWithNumericName", []string{"300 (2006) part1.mkv", "300 (2006) part2.mkv", "300 (2006) part3.mkv", "300 (2006) part4.mkv", "300 (2006)-trailer.mkv"}, stackWant{"300 (2006)", 4})
	files("TestMixedExpressionsNotAllowed", []string{"Bad Boys (2006) part1.mkv", "Bad Boys (2006) part2.mkv", "Bad Boys (2006) part3.mkv", "Bad Boys (2006) parta.mkv", "Bad Boys (2006)-trailer.mkv"}, stackWant{"Bad Boys (2006)", 3})
	files("TestDualStacks", []string{"Bad Boys (2006) part1.mkv", "Bad Boys (2006) part2.mkv", "Bad Boys (2006) part3.mkv", "Bad Boys (2006) part4.mkv", "Bad Boys (2006)-trailer.mkv", "300 (2006) part1.mkv", "300 (2006) part2.mkv", "300 (2006) part3.mkv", "300 (2006)-trailer.mkv"},
		stackWant{"300 (2006)", 3}, stackWant{"Bad Boys (2006)", 4})
	dirs("TestDirectories", []string{"blah blah - cd 1", "blah blah - cd 2"}, stackWant{"blah blah", 2})
	files("TestMissingParttype", []string{"300a.mkv", "300b.mkv", "300c.mkv", "300-trailer.mkv"})
	files("TestFailSequence", []string{"300 part1.mkv", "300 part2.mkv", "Avatar", "Avengers part1.mkv", "Avengers part2.mkv", "Avengers part3.mkv"}, stackWant{"300", 2}, stackWant{"Avengers", 3})
	files("TestMixedExpressions", []string{"Bad Boys (2006) part1.mkv", "Bad Boys (2006) part2.mkv", "Bad Boys (2006) part3.mkv", "Bad Boys (2006) part4.mkv", "Bad Boys (2006)-trailer.mkv",
		"300 (2006) parta.mkv", "300 (2006) partb.mkv", "300 (2006) partc.mkv", "300 (2006) partd.mkv", "300 (2006)-trailer.mkv", "300a.mkv", "300b.mkv", "300c.mkv", "300-trailer.mkv"},
		stackWant{"300 (2006)", 4}, stackWant{"Bad Boys (2006)", 4})
	files("TestAlphaLimitOfFour", []string{"300 (2006) parta.mkv", "300 (2006) partb.mkv", "300 (2006) partc.mkv", "300 (2006) partd.mkv", "300 (2006) parte.mkv", "300 (2006) partf.mkv", "300 (2006) partg.mkv", "300 (2006)-trailer.mkv"}, stackWant{"300 (2006)", 4})
	t.Run("TestMixed", func(t *testing.T) {
		in := []FileSystemMetadata{
			{FullName: "Bad Boys (2006) part1.mkv"}, {FullName: "Bad Boys (2006) part2.mkv"},
			{FullName: "300 (2006) part2", IsDirectory: true}, {FullName: "300 (2006) part3", IsDirectory: true}, {FullName: "300 (2006) part1", IsDirectory: true},
		}
		checkStacks(t, ResolveStacks(in, o), []stackWant{{"300 (2006)", 3}, {"Bad Boys (2006)", 2}})
	})
	files("TestNamesWithoutParts", []string{"Harry Potter and the Deathly Hallows.mkv", "Harry Potter and the Deathly Hallows 1.mkv", "Harry Potter and the Deathly Hallows 2.mkv", "Harry Potter and the Deathly Hallows 3.mkv", "Harry Potter and the Deathly Hallows 4.mkv"})
	t.Run("TestNumbersAppearingBeforePartNumber", func(t *testing.T) {
		r := ResolveFileStacks([]string{"Neverland (2011)[720p][PG][Voted 6.5][Family-Fantasy]part1.mkv", "Neverland (2011)[720p][PG][Voted 6.5][Family-Fantasy]part2.mkv"}, o)
		if len(r) != 1 || len(r[0].Files) != 2 {
			t.Errorf("got %+v", r)
		}
	})
	t.Run("TestMultiDiscs", func(t *testing.T) {
		r := ResolveDirectoryStacks([]string{"M:/Movies (DVD)/Movies (Musical)/The Sound of Music/The Sound of Music (1965) (Disc 01)", "M:/Movies (DVD)/Movies (Musical)/The Sound of Music/The Sound of Music (1965) (Disc 02)"}, o)
		if len(r) != 1 || len(r[0].Files) != 2 {
			t.Errorf("got %+v", r)
		}
	})
}

func checkStacks(t *testing.T, got []*FileStack, want []stackWant) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d stacks %+v, want %d", len(got), got, len(want))
	}
	for i, w := range want {
		if got[i].Name != w.name || len(got[i].Files) != w.count {
			t.Errorf("stack %d: got %q (%d files), want %q (%d)", i, got[i].Name, len(got[i].Files), w.name, w.count)
		}
	}
}

func resolveList(o *NamingOptions, isDir bool, files ...string) []*VideoInfo {
	var infos []*VideoFileInfo
	for _, f := range files {
		if v := ResolveVideo(f, isDir, o, true, ""); v != nil {
			infos = append(infos, v)
		}
	}
	return ResolveVideoList(infos, o, true, true, "")
}

// extras: one entry per result to check; nil = no extra type, else the type.
func checkExtras(t *testing.T, r []*VideoInfo, from int, want ...*ExtraType) {
	t.Helper()
	for i, w := range want {
		if !eqExtra(r[from+i].ExtraType, w) {
			t.Errorf("result[%d] extra %v, want %v", from+i, r[from+i].ExtraType, w)
		}
	}
}

func TestUpstreamVideoListResolver(t *testing.T) {
	o := NewNamingOptions()
	tr := func() *ExtraType { e := ExtraTrailer; return &e }()
	del := func() *ExtraType { e := ExtraDeletedScene; return &e }()
	smp := func() *ExtraType { e := ExtraSample; return &e }()
	count := func(t *testing.T, r []*VideoInfo, n int) {
		t.Helper()
		if len(r) != n {
			for _, v := range r {
				t.Logf("  %q files=%d extra=%v", v.Name, len(v.Files), v.ExtraType)
			}
			t.Fatalf("got %d results, want %d", len(r), n)
		}
	}
	t.Run("TestStackAndExtras", func(t *testing.T) {
		r := resolveList(o, false, "Harry Potter and the Deathly Hallows-trailer.mkv", "Harry Potter and the Deathly Hallows.trailer.mkv",
			"Harry Potter and the Deathly Hallows part1.mkv", "Harry Potter and the Deathly Hallows part2.mkv", "Harry Potter and the Deathly Hallows part3.mkv", "Harry Potter and the Deathly Hallows part4.mkv",
			"Batman-deleted.mkv", "Batman-sample.mkv", "Batman-trailer.mkv", "Batman part1.mkv", "Batman part2.mkv", "Batman part3.mkv",
			"Avengers.mkv", "Avengers-trailer.mkv", "trailer.mkv", "WillyWonka-trailer.mkv")
		count(t, r, 11)
		var batman, harry *VideoInfo
		for _, v := range r {
			if v.Name == "Batman" && batman == nil {
				batman = v
			}
			if v.Name == "Harry Potter and the Deathly Hallows" && harry == nil {
				harry = v
			}
		}
		if batman == nil || len(batman.Files) != 3 || harry == nil || len(harry.Files) != 4 {
			t.Errorf("batman/harry wrong")
		}
		checkExtras(t, r, 2, nil, tr, tr, del, smp, tr, tr, tr, tr)
	})
	t.Run("TestWithMetadata", func(t *testing.T) { count(t, resolveList(o, false, "300.mkv", "300.nfo"), 1) })
	t.Run("TestWithExtra", func(t *testing.T) {
		r := resolveList(o, false, "300.mkv", "300 - trailer.mkv")
		count(t, r, 2)
		checkExtras(t, r, 0, nil, tr)
	})
	t.Run("TestVariationWithFolderName", func(t *testing.T) {
		r := resolveList(o, false, "X-Men Days of Future Past - 1080p.mkv", "X-Men Days of Future Past-trailer.mp4")
		count(t, r, 2)
		checkExtras(t, r, 0, nil, tr)
	})
	t.Run("TestTrailer2", func(t *testing.T) {
		r := resolveList(o, false, "X-Men Days of Future Past - 1080p.mkv", "X-Men Days of Future Past-trailer.mp4", "X-Men Days of Future Past-trailer2.mp4")
		count(t, r, 3)
		checkExtras(t, r, 0, nil, tr, tr)
	})
	t.Run("Resolve_SameNameAndYear_ReturnsSingleItem", func(t *testing.T) {
		r := resolveList(o, false, "Looper (2012)-trailer.mkv", "Looper 2012-trailer.mkv", "Looper.2012.bluray.720p.x264.mkv")
		count(t, r, 3)
		checkExtras(t, r, 0, nil, tr, tr)
	})
	t.Run("Resolve_TrailerMatchesFolderName_ReturnsSingleItem", func(t *testing.T) {
		r := resolveList(o, false, "/movies/Looper (2012)/Looper (2012)-trailer.mkv", "/movies/Looper (2012)/Looper.bluray.720p.x264.mkv")
		count(t, r, 2)
		checkExtras(t, r, 0, nil, tr)
	})
	t.Run("TestSeparateFiles", func(t *testing.T) {
		count(t, resolveList(o, false, "My video 1.mkv", "My video 2.mkv", "My video 3.mkv", "My video 4.mkv", "My video 5.mkv"), 5)
	})
	t.Run("TestMultiDisc", func(t *testing.T) {
		count(t, resolveList(o, true, "M:/Movies (DVD)/Movies (Musical)/Sound of Music (1965)/Sound of Music Disc 1", "M:/Movies (DVD)/Movies (Musical)/Sound of Music (1965)/Sound of Music Disc 2"), 1)
	})
	t.Run("TestPoundSign", func(t *testing.T) { count(t, resolveList(o, true, "My movie #1.mp4", "My movie #2.mp4"), 2) })
	t.Run("TestStackedWithTrailer", func(t *testing.T) {
		r := resolveList(o, false, "No (2012) part1.mp4", "No (2012) part2.mp4", "No (2012) part1-trailer.mp4", "No (2012)-trailer.mp4")
		count(t, r, 3)
		checkExtras(t, r, 0, nil, tr, tr)
	})
	t.Run("TestExtrasByFolderName", func(t *testing.T) {
		r := resolveList(o, false, "/Movies/Top Gun (1984)/movie.mp4", "/Movies/Top Gun (1984)/Top Gun (1984)-trailer.mp4", "/Movies/Top Gun (1984)/Top Gun (1984)-trailer2.mp4", "/Movies/trailer.mp4")
		count(t, r, 4)
		checkExtras(t, r, 0, nil, tr, tr, tr)
	})
	t.Run("TestDoubleTags", func(t *testing.T) {
		d := "/MCFAMILY-PC/Private3$/Heterosexual/Breast In Class 2 Counterfeit Racks (2011)/"
		count(t, resolveList(o, false, d+"Breast In Class 2 Counterfeit Racks (2011) Disc 1 cd1.avi", d+"Breast In Class 2 Counterfeit Racks (2011) Disc 1 cd2.avi", d+"Breast In Class 2 Disc 2 cd1.avi", d+"Breast In Class 2 Disc 2 cd2.avi"), 2)
	})
	t.Run("TestArgumentOutOfRangeException", func(t *testing.T) {
		count(t, resolveList(o, false, "/nas-markrobbo78/Videos/INDEX HTPC/Movies/Watched/3 - ACTION/Argo (2012)/movie.mkv"), 1)
	})
	t.Run("TestColony", func(t *testing.T) { count(t, resolveList(o, false, "The Colony.mkv"), 1) })
	t.Run("TestFourSisters", func(t *testing.T) {
		count(t, resolveList(o, false, "Four Sisters and a Wedding - A.avi", "Four Sisters and a Wedding - B.avi"), 2)
	})
	t.Run("TestFourRooms", func(t *testing.T) { count(t, resolveList(o, false, "Four Rooms - A.avi", "Four Rooms - A.mp4"), 2) })
	t.Run("TestMovieTrailer", func(t *testing.T) {
		r := resolveList(o, false, "/Server/Despicable Me/Despicable Me (2010).mkv", "/Server/Despicable Me/trailer.mkv")
		count(t, r, 2)
		checkExtras(t, r, 0, nil, tr)
	})
	t.Run("Resolve_TrailerInTrailersFolder_ReturnsCorrectExtraType", func(t *testing.T) {
		r := resolveList(o, false, "/Server/Despicable Me/Despicable Me (2010).mkv", "/Server/Despicable Me/trailers/some title.mkv")
		count(t, r, 2)
		checkExtras(t, r, 0, nil, tr)
	})
	t.Run("TestSubfolders", func(t *testing.T) {
		r := resolveList(o, false, "/Movies/Despicable Me/Despicable Me.mkv", "/Movies/Despicable Me/trailers/trailer.mkv")
		count(t, r, 2)
		checkExtras(t, r, 0, nil, tr)
	})
	t.Run("TestDirectoryStack", func(t *testing.T) {
		s := &FileStack{}
		if s.ContainsFile("XX", true) {
			t.Error("should be false")
		}
	})
}

func TestUpstreamMultiVersion(t *testing.T) {
	o := NewNamingOptions()
	type mv struct {
		name  string
		files []string
		count int
		alts  int      // -1 = skip
		first string   // primary path, "" = skip
		order []string // expected alternate paths
		check func(t *testing.T, r []*VideoInfo)
	}
	extrasSplit := func(t *testing.T, r []*VideoInfo) {
		n, x := 0, 0
		for _, v := range r {
			if v.ExtraType == nil {
				n++
			} else {
				x++
			}
		}
		if n != 1 || x != 1 {
			t.Errorf("non-extras %d extras %d", n, x)
		}
	}
	im := "/movies/Iron Man/"
	xa := "/movies/X-Men Apocalypse (2016)/X-Men Apocalypse (2016)"
	tests := []mv{
		{name: "TestMultiEdition1", files: []string{"/movies/X-Men Days of Future Past/X-Men Days of Future Past - 1080p.mkv", "/movies/X-Men Days of Future Past/X-Men Days of Future Past-trailer.mp4", "/movies/X-Men Days of Future Past/X-Men Days of Future Past - [hsbs].mkv", "/movies/X-Men Days of Future Past/X-Men Days of Future Past [hsbs].mkv"}, count: -1, alts: -1, check: extrasSplit},
		{name: "TestMultiEdition2", files: []string{"/movies/X-Men Days of Future Past/X-Men Days of Future Past - apple.mkv", "/movies/X-Men Days of Future Past/X-Men Days of Future Past-trailer.mp4", "/movies/X-Men Days of Future Past/X-Men Days of Future Past - banana.mkv", "/movies/X-Men Days of Future Past/X-Men Days of Future Past [banana].mp4"}, count: -1, alts: 2, check: extrasSplit},
		{name: "TestMultiEdition3", files: []string{"/movies/The Phantom of the Opera (1925)/The Phantom of the Opera (1925) - 1925 version.mkv", "/movies/The Phantom of the Opera (1925)/The Phantom of the Opera (1925) - 1929 version.mkv"}, count: 1, alts: 1},
		{name: "TestLetterFolders", files: []string{"/movies/M/Movie 1.mkv", "/movies/M/Movie 2.mkv", "/movies/M/Movie 3.mkv", "/movies/M/Movie 4.mkv", "/movies/M/Movie 5.mkv", "/movies/M/Movie 6.mkv", "/movies/M/Movie 7.mkv"}, count: 7, alts: 0},
		{name: "TestMultiVersionLimit", files: []string{"/movies/Movie/Movie.mkv", "/movies/Movie/Movie-2.mkv", "/movies/Movie/Movie-3.mkv", "/movies/Movie/Movie-4.mkv", "/movies/Movie/Movie-5.mkv", "/movies/Movie/Movie-6.mkv", "/movies/Movie/Movie-7.mkv", "/movies/Movie/Movie-8.mkv"}, count: 1, alts: 7},
		{name: "TestMultiVersionLimit2", files: []string{"/movies/Mo/Movie 1.mkv", "/movies/Mo/Movie 2.mkv", "/movies/Mo/Movie 3.mkv", "/movies/Mo/Movie 4.mkv", "/movies/Mo/Movie 5.mkv", "/movies/Mo/Movie 6.mkv", "/movies/Mo/Movie 7.mkv", "/movies/Mo/Movie 8.mkv", "/movies/Mo/Movie 9.mkv"}, count: 9, alts: 0},
		{name: "TestMultiVersion3", files: []string{"/movies/Movie/Movie 1.mkv", "/movies/Movie/Movie 2.mkv", "/movies/Movie/Movie 3.mkv", "/movies/Movie/Movie 4.mkv", "/movies/Movie/Movie 5.mkv"}, count: 5, alts: 0},
		{name: "TestMultiVersion4", files: []string{im + "Iron Man.mkv", im + "Iron Man (2008).mkv", im + "Iron Man (2009).mkv", im + "Iron Man (2010).mkv", im + "Iron Man (2011).mkv"}, count: 5, alts: 0},
		{name: "TestMultiVersion5", files: []string{im + "Iron Man.mkv", im + "Iron Man-720p.mkv", im + "Iron Man-test.mkv", im + "Iron Man-bluray.mkv", im + "Iron Man-3d.mkv", im + "Iron Man-3d-hsbs.mkv", im + "Iron Man[test].mkv"}, count: 1, alts: 6, first: im + "Iron Man.mkv",
			order: []string{im + "Iron Man-720p.mkv", im + "Iron Man-3d.mkv", im + "Iron Man-3d-hsbs.mkv", im + "Iron Man-bluray.mkv", im + "Iron Man-test.mkv", im + "Iron Man[test].mkv"}},
		{name: "TestMultiVersion6", files: []string{im + "Iron Man.mkv", im + "Iron Man - 720p.mkv", im + "Iron Man - test.mkv", im + "Iron Man - bluray.mkv", im + "Iron Man - 3d.mkv", im + "Iron Man - 3d-hsbs.mkv", im + "Iron Man [test].mkv"}, count: 1, alts: 6, first: im + "Iron Man.mkv",
			order: []string{im + "Iron Man - 720p.mkv", im + "Iron Man - 3d.mkv", im + "Iron Man - 3d-hsbs.mkv", im + "Iron Man - bluray.mkv", im + "Iron Man - test.mkv", im + "Iron Man [test].mkv"}},
		{name: "TestMultiVersion7", files: []string{im + "Iron Man - B (2006).mkv", im + "Iron Man - C (2007).mkv"}, count: 2, alts: -1},
		{name: "TestMultiVersion8", files: []string{im + "Iron Man.mkv", im + "Iron Man_720p.mkv", im + "Iron Man_test.mkv", im + "Iron Man_bluray.mkv", im + "Iron Man_3d.mkv", im + "Iron Man_3d-hsbs.mkv", im + "Iron Man_3d.hsbs.mkv"}, count: 7, alts: 0},
		{name: "TestMultiVersion9", files: []string{im + "Iron Man (2007).mkv", im + "Iron Man (2008).mkv", im + "Iron Man (2009).mkv", im + "Iron Man (2010).mkv", im + "Iron Man (2011).mkv"}, count: 5, alts: 0},
		{name: "TestMultiVersion10", files: []string{"/movies/Blade Runner (1982)/Blade Runner (1982) [Final Cut] [1080p HEVC AAC].mkv", "/movies/Blade Runner (1982)/Blade Runner (1982) [EE by ADM] [480p HEVC AAC,AAC,AAC].mkv"}, count: 1, alts: 1},
		{name: "TestMultiVersion11", files: []string{"/movies/X-Men Apocalypse (2016)/X-Men Apocalypse (2016) [1080p] Blu-ray.x264.DTS.mkv", "/movies/X-Men Apocalypse (2016)/X-Men Apocalypse (2016) [2160p] Blu-ray.x265.AAC.mkv"}, count: 1, alts: 1},
		{name: "TestMultiVersion12", files: []string{xa + " - Theatrical Release.mkv", xa + " - Directors Cut.mkv", xa + " - 1080p.mkv", xa + " - 2160p.mkv", xa + " - 720p.mkv", xa + ".mkv"}, count: 1, alts: 5, first: xa + ".mkv",
			order: []string{xa + " - 2160p.mkv", xa + " - 1080p.mkv", xa + " - 720p.mkv", xa + " - Directors Cut.mkv", xa + " - Theatrical Release.mkv"}},
		{name: "TestMultiVersion13", files: []string{xa + " - Theatrical Release.mkv", xa + " - Directors Cut.mkv", xa + " - 1080p.mkv", xa + " - 2160p.mkv", xa + " - 1080p Directors Cut.mkv", xa + " - 2160p Remux.mkv", xa + " - 1080p Theatrical Release.mkv", xa + " - 720p.mkv", xa + " - 1080p Remux.mkv", xa + " - 720p Directors Cut.mkv", xa + " - 1080p High Bitrate.mkv", xa + ".mkv"}, count: 1, alts: 11, first: xa + ".mkv",
			order: []string{xa + " - 2160p.mkv", xa + " - 2160p Remux.mkv", xa + " - 1080p.mkv", xa + " - 1080p Directors Cut.mkv", xa + " - 1080p High Bitrate.mkv", xa + " - 1080p Remux.mkv", xa + " - 1080p Theatrical Release.mkv", xa + " - 720p.mkv", xa + " - 720p Directors Cut.mkv", xa + " - Directors Cut.mkv", xa + " - Theatrical Release.mkv"}},
		{name: "Resolve_GivenFolderNameWithBracketsAndHyphens_GroupsBasedOnFolderName", files: []string{"/movies/John Wick - Kapitel 3 (2019) [imdbid=tt6146586]/John Wick - Kapitel 3 (2019) [imdbid=tt6146586] - Version 1.mkv", "/movies/John Wick - Kapitel 3 (2019) [imdbid=tt6146586]/John Wick - Kapitel 3 (2019) [imdbid=tt6146586] - Version 2.mkv"}, count: 1, alts: 1},
		{name: "Resolve_GivenUnclosedBrackets_DoesNotGroup", files: []string{"/movies/John Wick - Chapter 3 (2019)/John Wick - Chapter 3 (2019) [Version 1].mkv", "/movies/John Wick - Chapter 3 (2019)/John Wick - Chapter 3 (2019) [Version 2.mkv"}, count: 2, alts: -1},
		{name: "TestEmptyList", files: nil, count: 0, alts: -1},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			r := resolveList(o, false, tc.files...)
			if tc.count >= 0 && len(r) != tc.count {
				t.Fatalf("got %d results, want %d", len(r), tc.count)
			}
			if tc.alts >= 0 && len(r[0].AlternateVersions) != tc.alts {
				t.Fatalf("got %d alternates, want %d", len(r[0].AlternateVersions), tc.alts)
			}
			if tc.first != "" && r[0].Files[0].Path != tc.first {
				t.Errorf("primary %q want %q", r[0].Files[0].Path, tc.first)
			}
			for i, p := range tc.order {
				if r[0].AlternateVersions[i].Path != p {
					t.Errorf("alt %d = %q want %q", i, r[0].AlternateVersions[i].Path, p)
				}
			}
			if tc.check != nil {
				tc.check(t, r)
			}
		})
	}
}

func TestUpstreamFormat3D(t *testing.T) {
	o := NewNamingOptions()
	test := func(in string, is3D bool, f string) {
		ok, got := Format3D(in, o)
		if ok != is3D || got != f {
			t.Errorf("%q: got %v %q want %v %q", in, ok, got, is3D, f)
		}
	}
	for _, c := range []struct {
		in string
		ok bool
		f  string
	}{
		{"Super movie.3d.mp4", false, ""}, {"Super movie.3d.hsbs.mp4", true, "hsbs"}, {"Super movie.3d.sbs.mp4", true, "sbs"},
		{"Super movie.3d.htab.mp4", true, "htab"}, {"Super movie.3d.tab.mp4", true, "tab"}, {"Super movie 3d hsbs.mp4", true, "hsbs"},
		{"Super movie.hsbs.mp4", true, "hsbs"}, {"Super movie.sbs.mp4", true, "sbs"}, {"Super movie.htab.mp4", true, "htab"},
		{"Super movie.tab.mp4", true, "tab"}, {"Super movie.sbs3d.mp4", true, "sbs3d"}, {"Super movie.3d.mvc.mp4", true, "mvc"},
		{"Super movie [3d].mp4", false, ""}, {"Super movie [hsbs].mp4", true, "hsbs"}, {"Super movie [fsbs].mp4", true, "fsbs"},
		{"Super movie [ftab].mp4", true, "ftab"}, {"Super movie [htab].mp4", true, "htab"}, {"Super movie [sbs3d].mp4", true, "sbs3d"},
	} {
		test(c.in, c.ok, c.f)
	}
	r := ResolveVideoFile("C:/Users/media/Desktop/Video Test/Movies/Oblivion/Oblivion.3d.hsbs.mkv", o, "")
	if r == nil || r.Format3D != "hsbs" || r.Name != "Oblivion" {
		t.Errorf("Test3DName: %+v", r)
	}
}

func TestUpstreamStubs(t *testing.T) {
	o := NewNamingOptions()
	for _, c := range []struct {
		p  string
		ok bool
		st string
	}{
		{"video.mkv", false, ""}, {"video.disc", true, ""}, {"video.dvd.disc", true, "dvd"}, {"video.hddvd.disc", true, "hddvd"},
		{"video.bluray.disc", true, "bluray"}, {"video.brrip.disc", true, "bluray"}, {"video.bd25.disc", true, "bluray"},
		{"video.bd50.disc", true, "bluray"}, {"video.vhs.disc", true, "vhs"}, {"video.hdtv.disc", true, "tv"},
		{"video.pdtv.disc", true, "tv"}, {"video.dsr.disc", true, "tv"}, {"", false, ""},
	} {
		st, ok := TryResolveStub(c.p, o)
		if ok != c.ok || st != c.st {
			t.Errorf("%q: got %v %q", c.p, ok, st)
		}
	}
	if r := ResolveVideoFile("C:/Users/media/Desktop/Video Test/Movies/Oblivion/Oblivion.dvd.disc", o, ""); r == nil || r.Name != "Oblivion" {
		t.Errorf("TestStubName: %+v", r)
	}
}

func TestUpstreamVideoResolver(t *testing.T) {
	o := NewNamingOptions()
	y := func(v int) *int { return &v }
	tr := ExtraTrailer
	data := []VideoFileInfo{
		{Path: "/server/Movies/7 Psychos.mkv/7 Psychos.mkv", Container: "mkv", Name: "7 Psychos"},
		{Path: "/server/Movies/3 days to kill (2005)/3 days to kill (2005).mkv", Container: "mkv", Name: "3 days to kill", Year: y(2005)},
		{Path: "/server/Movies/American Psycho/American.Psycho.mkv", Container: "mkv", Name: "American.Psycho"},
		{Path: "/server/Movies/brave (2007)/brave (2006).3d.sbs.mkv", Container: "mkv", Name: "brave", Year: y(2006), Is3D: true, Format3D: "sbs"},
		{Path: "/server/Movies/300 (2007)/300 (2006).3d1.sbas.mkv", Container: "mkv", Name: "300", Year: y(2006)},
		{Path: "/server/Movies/300 (2007)/300 (2006).3d.sbs.mkv", Container: "mkv", Name: "300", Year: y(2006), Is3D: true, Format3D: "sbs"},
		{Path: "/server/Movies/brave (2007)/brave (2006)-trailer.bluray.disc", Container: "disc", Name: "brave", Year: y(2006), IsStub: true, StubType: "bluray"},
		{Path: "/server/Movies/300 (2007)/300 (2006)-trailer.bluray.disc", Container: "disc", Name: "300", Year: y(2006), IsStub: true, StubType: "bluray"},
		{Path: "/server/Movies/Brave (2007)/Brave (2006).bluray.disc", Container: "disc", Name: "Brave", Year: y(2006), IsStub: true, StubType: "bluray"},
		{Path: "/server/Movies/300 (2007)/300 (2006).bluray.disc", Container: "disc", Name: "300", Year: y(2006), IsStub: true, StubType: "bluray"},
		{Path: "/server/Movies/300 (2007)/300 (2006)-trailer.mkv", Container: "mkv", Name: "300", Year: y(2006), ExtraType: &tr},
		{Path: "/server/Movies/Brave (2007)/Brave (2006)-trailer.mkv", Container: "mkv", Name: "Brave", Year: y(2006), ExtraType: &tr},
		{Path: "/server/Movies/300 (2007)/300 (2006).mkv", Container: "mkv", Name: "300", Year: y(2006)},
		{Path: "/server/Movies/Bad Boys (1995)/Bad Boys (1995).mkv", Container: "mkv", Name: "Bad Boys", Year: y(1995)},
		{Path: "/server/Movies/Brave (2007)/Brave (2006).mkv", Container: "mkv", Name: "Brave", Year: y(2006)},
		{Path: "/server/Movies/Rain Man 1988 REMASTERED 1080p BluRay x264 AAC - JEFF/Rain Man 1988 REMASTERED 1080p BluRay x264 AAC - JEFF.mp4", Container: "mp4", Name: "Rain Man", Year: y(1988)},
	}
	for _, want := range data {
		r := ResolveVideoFile(want.Path, o, "")
		if r == nil {
			t.Errorf("%q: nil", want.Path)
			continue
		}
		if r.Path != want.Path || r.Container != want.Container || r.Name != want.Name || !eqInt(r.Year, want.Year) || !eqExtra(r.ExtraType, want.ExtraType) ||
			r.Format3D != want.Format3D || r.Is3D != want.Is3D || r.IsStub != want.IsStub || r.StubType != want.StubType || r.IsDirectory != want.IsDirectory ||
			r.FileNameWithoutExtension() != want.FileNameWithoutExtension() {
			t.Errorf("%q: got %+v (year %s)", want.Path, r, fmtInt(r.Year))
		}
	}
	if ResolveVideoFile("", o, "") != nil {
		t.Error("ResolveFile_EmptyPath")
	}
	dirs := []*VideoFileInfo{ResolveVideoDirectory("/Server/Iron Man", o, true, ""), ResolveVideoDirectory("Batman", o, true, ""), ResolveVideoDirectory("", o, true, "")}
	if dirs[0] == nil || dirs[1] == nil || dirs[2] != nil || dirs[0].Container != "" || dirs[1].Container != "" {
		t.Error("ResolveDirectoryTest")
	}
}

func TestUpstreamNamingOptions(t *testing.T) {
	o := NewNamingOptions()
	if len(o.CleanDateTimeRegexes) == 0 || len(o.CleanStringRegexes) == 0 {
		t.Error("TestNamingOptionsCompile")
	}
	e := newEpisodeExpression("", false)
	if e.IsOptimistic || e.Regex() == nil {
		t.Error("TestNamingOptionsEpisodeExpressions")
	}
}

func TestUpstreamAudioBookFileInfo(t *testing.T) {
	a, b := &AudioBookFileInfo{}, &AudioBookFileInfo{}
	if a.CompareTo(a) != 0 || a.CompareTo(nil) != 1 || a.CompareTo(b) != 0 {
		t.Error("CompareTo")
	}
}

func TestUpstreamAudioBookResolver(t *testing.T) {
	o := NewNamingOptions()
	y := func(v int) *int { return &v }
	for _, want := range []AudioBookFileInfo{
		{Path: "/server/AudioBooks/Larry Potter/Larry Potter.mp3", Container: "mp3"},
		{Path: "/server/AudioBooks/Berry Potter/Chapter 1 .ogg", Container: "ogg", ChapterNumber: y(1)},
		{Path: "/server/AudioBooks/Nerry Potter/Part 3 - Chapter 2.mp3", Container: "mp3", ChapterNumber: y(2), PartNumber: y(3)},
	} {
		r := ResolveAudioBookFile(want.Path, o)
		if r == nil || r.Path != want.Path || r.Container != want.Container || !eqInt(r.ChapterNumber, want.ChapterNumber) || !eqInt(r.PartNumber, want.PartNumber) {
			t.Errorf("%q: got %+v", want.Path, r)
		}
	}
	if ResolveAudioBookFile("/server/AudioBooks/Larry Potter/Larry Potter.mp9", o) != nil || ResolveAudioBookFile("", o) != nil {
		t.Error("invalid")
	}
}

func abResolve(o *NamingOptions, files ...string) []*AudioBookInfo {
	var in []FileSystemMetadata
	for _, f := range files {
		in = append(in, FileSystemMetadata{FullName: f})
	}
	return ResolveAudioBookList(in, o)
}

func TestUpstreamAudioBookListResolver(t *testing.T) {
	o := NewNamingOptions()
	t.Run("TestStackAndExtras", func(t *testing.T) {
		r := abResolve(o, "Harry Potter and the Deathly Hallows/Part 1.mp3", "Harry Potter and the Deathly Hallows/Part 2.mp3", "Harry Potter and the Deathly Hallows/Extra.mp3",
			"Batman/Chapter 1.mp3", "Batman/Chapter 2.mp3", "Batman/Chapter 3.mp3", "Badman/audiobook.mp3", "Badman/extra.mp3",
			"Superman (2020)/Part 1.mp3", "Superman (2020)/extra.mp3", "Ready Player One (2020)/audiobook.mp3", "Ready Player One (2020)/extra.mp3", ".mp3")
		if len(r) != 5 {
			t.Fatalf("got %d", len(r))
		}
		want := []struct {
			name          string
			files, extras int
		}{{"Harry Potter and the Deathly Hallows", 2, 1}, {"Batman", 3, 0}, {"Badman", 1, 1}, {"Superman", 1, 1}, {"Ready Player One", 1, 1}}
		for i, w := range want {
			if r[i].Name != w.name || len(r[i].Files) != w.files || len(r[i].Extras) != w.extras {
				t.Errorf("%d: got %q files=%d extras=%d", i, r[i].Name, len(r[i].Files), len(r[i].Extras))
			}
		}
	})
	t.Run("TestAlternativeVersions", func(t *testing.T) {
		r := abResolve(o, "Harry Potter and the Deathly Hallows/Chapter 1.ogg", "Harry Potter and the Deathly Hallows/Chapter 1.mp3", "Deadpool.mp3", "Deadpool [HQ].mp3",
			"Superman/audiobook.mp3", "Superman/Superman.mp3", "Superman/Superman [HQ].mp3", "Superman/extra.mp3", "Batman/ Chapter 1 .mp3", "Batman/Chapter 1[loss-less].mp3")
		if len(r) != 5 {
			t.Fatalf("got %d", len(r))
		}
		if len(r[0].AlternateVersions) != 1 || len(r[1].AlternateVersions) != 0 || len(r[2].AlternateVersions) != 0 || len(r[3].AlternateVersions) != 2 || len(r[4].AlternateVersions) != 1 {
			t.Errorf("alternate counts wrong")
		}
		paths := map[string]bool{}
		for _, a := range r[3].AlternateVersions {
			paths[a.Path] = true
		}
		if !paths["Superman/audiobook.mp3"] || !paths["Superman/Superman [HQ].mp3"] {
			t.Errorf("superman alternates %v", paths)
		}
	})
	t.Run("TestNameYearExtraction", func(t *testing.T) {
		y := func(v int) *int { return &v }
		data := []struct {
			name, path string
			year       *int
		}{
			{"Harry Potter and the Deathly Hallows", "Harry Potter and the Deathly Hallows (2007)/Chapter 1.ogg", y(2007)},
			{"Batman", "Batman (2020).ogg", y(2020)},
			{"Batman", "Batman( 2021 ).mp3", y(2021)},
			{"Batman(*2021*)", "Batman(*2021*).mp3", nil},
			{"Batman", "Batman.mp3", nil},
			{"+ Batman .", " + Batman . .mp3", nil},
			{" ", " .mp3", nil},
		}
		var paths []string
		for _, d := range data {
			paths = append(paths, d.path)
		}
		r := abResolve(o, paths...)
		if len(r) != len(data) {
			t.Fatalf("got %d", len(r))
		}
		for i, d := range data {
			if r[i].Name != d.name || !eqInt(r[i].Year, d.year) {
				t.Errorf("%q: got %q %s", d.path, r[i].Name, fmtInt(r[i].Year))
			}
		}
	})
	t.Run("TestWithMetadata", func(t *testing.T) {
		if n := len(abResolve(o, "Harry Potter and the Deathly Hallows/Chapter 1.ogg", "Harry Potter and the Deathly Hallows/Harry Potter and the Deathly Hallows.nfo")); n != 1 {
			t.Errorf("got %d", n)
		}
	})
	t.Run("TestWithExtra", func(t *testing.T) {
		if n := len(abResolve(o, "Harry Potter and the Deathly Hallows/Chapter 1.mp3", "Harry Potter and the Deathly Hallows/Harry Potter and the Deathly Hallows trailer.mp3")); n != 1 {
			t.Errorf("got %d", n)
		}
	})
	t.Run("TestWithoutFolder", func(t *testing.T) {
		if n := len(abResolve(o, "Harry Potter and the Deathly Hallows trailer.mp3")); n != 1 {
			t.Errorf("got %d", n)
		}
	})
	t.Run("TestEmpty", func(t *testing.T) {
		if n := len(abResolve(o)); n != 0 {
			t.Errorf("got %d", n)
		}
	})
}
