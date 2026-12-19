// Port of the [Theory] tests in tests/Jellyfin.Naming.Tests. The rows come
// from upstream_cases_test.go (generated from the upstream InlineData).
package naming

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func cases(t *testing.T, key string) [][]any {
	t.Helper()
	rows, ok := upstreamCases[key]
	if !ok || len(rows) == 0 {
		t.Fatalf("no upstream cases for %s", key)
	}
	return rows
}

func argStr(v any) string {
	if v == nil {
		return ""
	}
	return v.(string)
}

func argInt(v any) *int {
	if v == nil {
		return nil
	}
	n := v.(int)
	return &n
}

func argBool(v any) *bool {
	if v == nil {
		return nil
	}
	b := v.(bool)
	return &b
}

func arg(row []any, i int) any {
	if i < len(row) {
		return row[i]
	}
	return nil
}

func eqInt(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func fmtInt(a *int) string {
	if a == nil {
		return "null"
	}
	return fmt.Sprint(*a)
}

func extraType(v any) *ExtraType {
	if v == nil {
		return nil
	}
	e, ok := ParseExtraType(v.(string))
	if !ok {
		panic("bad extra type " + v.(string))
	}
	return &e
}

func eqExtra(a, b *ExtraType) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

var passed = map[string]int{}

func run(t *testing.T, key string, fn func(t *testing.T, row []any)) {
	for i, row := range cases(t, key) {
		row := row
		t.Run(fmt.Sprintf("%d_%v", i, row[0]), func(t *testing.T) {
			fn(t, row)
		})
	}
}

func TestUpstreamEpisodeNumber(t *testing.T) {
	o := NewNamingOptions()
	run(t, "TV/EpisodeNumberTests.GetEpisodeNumberFromFileTest", func(t *testing.T, row []any) {
		r := ParseEpisodePath(o, argStr(row[0]), false, nil, nil, nil, true)
		if !eqInt(r.EpisodeNumber, argInt(row[1])) {
			t.Errorf("%q: episode %s, want %s", row[0], fmtInt(r.EpisodeNumber), fmtInt(argInt(row[1])))
		}
	})
}

func TestUpstreamAbsoluteEpisodeNumber(t *testing.T) {
	o := NewNamingOptions()
	tr := true
	run(t, "TV/AbsoluteEpisodeNumberTests.GetEpisodeNumberFromFileTest", func(t *testing.T, row []any) {
		r := ResolveEpisode(o, argStr(row[0]), false, nil, nil, &tr, true)
		var got *int
		if r != nil {
			got = r.EpisodeNumber
		}
		if !eqInt(got, argInt(row[1])) {
			t.Errorf("%q: episode %s, want %s", row[0], fmtInt(got), fmtInt(argInt(row[1])))
		}
	})
}

func TestUpstreamDailyEpisode(t *testing.T) {
	o := NewNamingOptions()
	run(t, "TV/DailyEpisodeTests.Test", func(t *testing.T, row []any) {
		r := ResolveEpisode(o, argStr(row[0]), false, nil, nil, nil, true)
		if r == nil {
			t.Fatalf("nil result")
		}
		if r.SeasonNumber != nil || r.EpisodeNumber != nil {
			t.Errorf("season/episode should be null: %s %s", fmtInt(r.SeasonNumber), fmtInt(r.EpisodeNumber))
		}
		if !eqInt(r.Year, argInt(row[2])) || !eqInt(r.Month, argInt(row[3])) || !eqInt(r.Day, argInt(row[4])) {
			t.Errorf("date %s-%s-%s", fmtInt(r.Year), fmtInt(r.Month), fmtInt(r.Day))
		}
		if !strings.EqualFold(r.SeriesName, argStr(row[1])) {
			t.Errorf("series %q, want %q", r.SeriesName, row[1])
		}
	})
}

func TestUpstreamEpisodeNumberWithoutSeason(t *testing.T) {
	o := NewNamingOptions()
	run(t, "TV/EpisodeNumberWithoutSeasonTests.GetEpisodeNumberFromFileTest", func(t *testing.T, row []any) {
		r := ResolveEpisode(o, argStr(row[1]), false, nil, nil, nil, true)
		var got *int
		if r != nil {
			got = r.EpisodeNumber
		}
		if !eqInt(got, argInt(row[0])) {
			t.Errorf("%q: episode %s, want %v", row[1], fmtInt(got), row[0])
		}
	})
}

func TestUpstreamSimpleEpisode(t *testing.T) {
	o := NewNamingOptions()
	run(t, "TV/SimpleEpisodeTests.TestSimple", func(t *testing.T, row []any) {
		path := argStr(row[0])
		r := ResolveEpisode(o, path, false, nil, nil, nil, true)
		if r == nil {
			t.Fatalf("nil")
		}
		if !eqInt(r.SeasonNumber, argInt(row[2])) || !eqInt(r.EpisodeNumber, argInt(row[3])) {
			t.Errorf("season %s ep %s, want %v %v", fmtInt(r.SeasonNumber), fmtInt(r.EpisodeNumber), row[2], row[3])
		}
		if !strings.EqualFold(r.SeriesName, argStr(row[1])) {
			t.Errorf("series %q want %q", r.SeriesName, row[1])
		}
		if r.Path != path || r.Container != Extension(path)[1:] || r.Format3D != "" || r.Is3D || r.IsStub || r.StubType != "" || r.IsByDate {
			t.Errorf("bad flags %+v", r)
		}
		if !eqInt(r.EndingEpisodeNumber, argInt(arg(row, 4))) {
			t.Errorf("ending %s want %v", fmtInt(r.EndingEpisodeNumber), arg(row, 4))
		}
	})
}

func TestUpstreamSeasonNumber(t *testing.T) {
	o := NewNamingOptions()
	run(t, "TV/SeasonNumberTests.GetSeasonNumberFromEpisodeFileTest", func(t *testing.T, row []any) {
		r := ResolveEpisode(o, argStr(row[0]), false, nil, nil, nil, true)
		var got *int
		if r != nil {
			got = r.SeasonNumber
		}
		if !eqInt(got, argInt(row[1])) {
			t.Errorf("%q: season %s, want %v", row[0], fmtInt(got), row[1])
		}
	})
}

func TestUpstreamMultiEpisode(t *testing.T) {
	o := NewNamingOptions()
	run(t, "TV/MultiEpisodeTests.TestGetEndingEpisodeNumberFromFile", func(t *testing.T, row []any) {
		r := ParseEpisodePath(o, argStr(row[0]), false, nil, nil, nil, true)
		if !eqInt(r.EndingEpisodeNumber, argInt(row[1])) {
			t.Errorf("%q: ending %s, want %v", row[0], fmtInt(r.EndingEpisodeNumber), row[1])
		}
	})
}

func TestUpstreamEpisodePathParser(t *testing.T) {
	o := NewNamingOptions()
	run(t, "TV/EpisodePathParserTest.ParseEpisodesCorrectly", func(t *testing.T, row []any) {
		r := ParseEpisodePath(o, argStr(row[0]), row[1].(bool), nil, nil, nil, true)
		if !r.Success || r.SeriesName != argStr(row[2]) || !eqInt(r.SeasonNumber, argInt(row[3])) || !eqInt(r.EpisodeNumber, argInt(row[4])) {
			t.Errorf("%q: got success=%v name=%q s=%s e=%s want %v", row[0], r.Success, r.SeriesName, fmtInt(r.SeasonNumber), fmtInt(r.EpisodeNumber), row[2:])
		}
	})
	run(t, "TV/EpisodePathParserTest.EpisodePathParserTest_DifferentExpressionsParameters", func(t *testing.T, row []any) {
		r := ParseEpisodePath(o, argStr(row[0]), false, argBool(row[1]), argBool(row[2]), nil, true)
		if !r.Success {
			t.Errorf("%q: not success", row[0])
		}
	})
}

func TestUpstreamEpisodePathParserFacts(t *testing.T) {
	o := NewNamingOptions()
	if ParseEpisodePath(o, "Series Special (1920x1080).mkv", false, nil, nil, nil, true).Success {
		t.Error("FalsePositivePixelRate")
	}
	if ResolveEpisode(o, "test.mp3", false, nil, nil, nil, true) != nil {
		t.Error("WrongExtension")
	}
	if r := ResolveEpisode(o, "dvd.disc", false, nil, nil, nil, true); r == nil || !r.IsStub {
		t.Error("WrongExtensionStub")
	}
	o2 := NewNamingOptions()
	o2.EpisodeExpressions = []*EpisodeExpression{newEpisodeExpression(`(([0-9]{4})-([0-9]{2})-([0-9]{2}) [0-9]{2}:[0-9]{2}:[0-9]{2})`, true)}
	o2.Compile()
	if !ParseEpisodePath(o2, "ABC_2019_10_21 11:00:00", false, nil, nil, nil, true).Success {
		t.Error("EmptyDateParsers")
	}
}

func TestUpstreamSeasonPathParser(t *testing.T) {
	run(t, "TV/SeasonPathParserTests.GetSeasonNumberFromPathTest", func(t *testing.T, row []any) {
		r := ParseSeasonPath(argStr(row[0]), argStr(row[1]), true, true)
		if (r.SeasonNumber != nil) != r.Success || !eqInt(r.SeasonNumber, argInt(row[2])) || r.IsSeasonFolder != row[3].(bool) {
			t.Errorf("%q: got %s folder=%v success=%v, want %v %v", row[0], fmtInt(r.SeasonNumber), r.IsSeasonFolder, r.Success, row[2], row[3])
		}
	})
}

func TestUpstreamSeriesPathParser(t *testing.T) {
	o := NewNamingOptions()
	run(t, "TV/SeriesPathParserTest.SeriesPathParserParseTest", func(t *testing.T, row []any) {
		r := ParseSeriesPath(o, argStr(row[0]))
		if r.SeriesName != argStr(row[1]) || !r.Success {
			t.Errorf("%q: got %q %v", row[0], r.SeriesName, r.Success)
		}
	})
}

func TestUpstreamSeriesResolver(t *testing.T) {
	o := NewNamingOptions()
	run(t, "TV/SeriesResolverTests.SeriesResolverResolveTest", func(t *testing.T, row []any) {
		r := ResolveSeries(o, argStr(row[0]))
		if r.Name != argStr(row[1]) {
			t.Errorf("%q: got %q want %q", row[0], r.Name, row[1])
		}
	})
}

func TestUpstreamTvParserHelpers(t *testing.T) {
	run(t, "TV/TvParserHelpersTest.SeriesStatusParserTest_Valid", func(t *testing.T, row []any) {
		s, ok := TryParseSeriesStatus(argStr(row[0]))
		if !ok || string(s) != argStr(row[1]) {
			t.Errorf("%q: got %q %v", row[0], s, ok)
		}
	})
	run(t, "TV/TvParserHelpersTest.SeriesStatusParserTest_InValid", func(t *testing.T, row []any) {
		if s, ok := TryParseSeriesStatus(argStr(row[0])); ok || s != "" {
			t.Errorf("%q: got %q %v", row[0], s, ok)
		}
	})
}

func TestUpstreamCleanDateTime(t *testing.T) {
	o := NewNamingOptions()
	run(t, "Video/CleanDateTimeTests.CleanDateTimeTest", func(t *testing.T, row []any) {
		r := CleanDateTime(FileName(argStr(row[0])), o)
		if !strings.EqualFold(r.Name, argStr(row[1])) || !eqInt(r.Year, argInt(row[2])) {
			t.Errorf("%q: got %q %s, want %q %v", row[0], r.Name, fmtInt(r.Year), row[1], row[2])
		}
	})
}

func TestUpstreamCleanString(t *testing.T) {
	o := NewNamingOptions()
	run(t, "Video/CleanStringTests.CleanStringTest_NeedsCleaning_Success", func(t *testing.T, row []any) {
		n, ok := TryCleanString(argStr(row[0]), o)
		if !ok || n != argStr(row[1]) {
			t.Errorf("%q: got %q %v want %q", row[0], n, ok, row[1])
		}
	})
	run(t, "Video/CleanStringTests.CleanStringTest_DoesntNeedCleaning_False", func(t *testing.T, row []any) {
		n, ok := TryCleanString(argStr(row[0]), o)
		if ok || n != "" {
			t.Errorf("%q: got %q %v", row[0], n, ok)
		}
	})
}

func TestUpstreamMultiDiscAlbum(t *testing.T) {
	o := NewNamingOptions()
	run(t, "Music/MultiDiscAlbumTests.AlbumParser_MultidiscPath_Identifies", func(t *testing.T, row []any) {
		if got := IsMultiPartAlbum(argStr(row[0]), o); got != row[1].(bool) {
			t.Errorf("%q: got %v", row[0], got)
		}
	})
}

func testExtra(t *testing.T, o *NamingOptions, input, root string, want *ExtraType) {
	t.Helper()
	got, _ := GetExtraInfo(input, o, root)
	if !eqExtra(got, want) {
		t.Errorf("%q (root %q): got %v want %v", input, root, got, want)
	}
}

func TestUpstreamExtras(t *testing.T) {
	o := NewNamingOptions()
	e := func(x ExtraType) *ExtraType { return &x }
	test := func(in string, want *ExtraType) { testExtra(t, o, in, "", want) }
	// TestKodiExtras
	test("trailer.mp4", e(ExtraTrailer))
	test("300-trailer.mp4", e(ExtraTrailer))
	test("300.trailer.mp4", e(ExtraTrailer))
	test("300_trailer.mp4", e(ExtraTrailer))
	test("300 - trailer.mp4", e(ExtraTrailer))
	test("theme.mp3", e(ExtraThemeSong))
	// TestExpandedExtras
	test("trailer.mp4", e(ExtraTrailer))
	test("trailer.mp3", nil)
	test("300-trailer.mp4", e(ExtraTrailer))
	test("stuff trailerthings.mkv", nil)
	test("theme.mp3", e(ExtraThemeSong))
	test("theme.mkv", nil)
	test("300-scene.mp4", e(ExtraScene))
	test("300-scene2.mp4", e(ExtraScene))
	test("300-clip.mp4", e(ExtraClip))
	test("300-deleted.mp4", e(ExtraDeletedScene))
	test("300-deletedscene.mp4", e(ExtraDeletedScene))
	test("300-interview.mp4", e(ExtraInterview))
	test("300-behindthescenes.mp4", e(ExtraBehindTheScenes))
	test("300-featurette.mp4", e(ExtraFeaturette))
	test("300-short.mp4", e(ExtraShort))
	test("300-extra.mp4", e(ExtraUnknown))
	test("300-other.mp4", e(ExtraUnknown))
	// TestSample
	test("sample.mp4", e(ExtraSample))
	test("300-sample.mp4", e(ExtraSample))
	test("300.sample.mp4", e(ExtraSample))
	test("300_sample.mp4", e(ExtraSample))
	test("300 - sample.mp4", e(ExtraSample))
	// TestSuffixPartOfTitle
	test("I Live In A Trailer.mp4", nil)
	test("The DNA Sample.mp4", nil)

	run(t, "Video/ExtraTests.TestDirectoriesAudioExtras", func(t *testing.T, row []any) {
		typ, dir := extraType(row[0]), argStr(row[1])
		testExtra(t, o, dir+"/300.mp3", "", typ)
		testExtra(t, o, "300/"+dir+"/something.mp3", "", typ)
		testExtra(t, o, "/data/something/Movies/300/"+dir+"/whoknows.mp3", "", typ)
	})
	run(t, "Video/ExtraTests.TestDirectoriesVideoExtras", func(t *testing.T, row []any) {
		typ, dir := extraType(row[0]), argStr(row[1])
		testExtra(t, o, dir+"/300.mp4", "", typ)
		testExtra(t, o, "300/"+dir+"/something.mkv", "", typ)
		testExtra(t, o, "/data/something/Movies/300/"+dir+"/whoknows.mp4", "", typ)
	})
	run(t, "Video/ExtraTests.TestNonExtraDirectories", func(t *testing.T, row []any) {
		dir := argStr(row[0])
		testExtra(t, o, dir+"/300.mp4", "", nil)
		testExtra(t, o, "300/"+dir+"/something.mkv", "", nil)
		testExtra(t, o, "/data/something/Movies/300/"+dir+"/whoknows.mp4", "", nil)
		testExtra(t, o, "/data/something/Movies/"+dir+"/"+dir+".mp4", "", nil)
	})
	run(t, "Video/ExtraTests.TestTopLevelDirectoriesWithAudioExtraNames", func(t *testing.T, row []any) {
		typ, dir := extraType(row[0]), argStr(row[1])
		root := "/data/something/" + dir
		testExtra(t, o, root+"/300.mp3", root, nil)
		testExtra(t, o, root+"/300/"+dir+"/something.mp3", root, typ)
	})
	run(t, "Video/ExtraTests.TestTopLevelDirectoriesWithVideoExtraNames", func(t *testing.T, row []any) {
		typ, dir := extraType(row[0]), argStr(row[1])
		root := "/data/something/" + dir
		testExtra(t, o, root+"/300.mp4", root, nil)
		testExtra(t, o, root+"/300/"+dir+"/something.mkv", root, typ)
	})

	// TestExtraInfo_InvalidRuleType
	o2 := NewNamingOptions()
	o2.VideoExtraRules = []ExtraRule{{ExtraUnknown, RuleRegex, `([eE]x(tra)?\.\w+)`, MediaTypeVideo}}
	if _, rule := GetExtraInfo("extra.mp4", o2, ""); rule == nil || rule.Token != o2.VideoExtraRules[0].Token {
		t.Errorf("InvalidRuleType: rule %v", rule)
	}
}

func mockFindLanguage(s string) *CultureDto {
	is := func(p string) bool { return regexp.MustCompile("(?i)" + p).MatchString(s) }
	switch {
	case is("hi.*"):
		return &CultureDto{"Hindi", "Hindi", "hi", []string{"hin"}}
	case is("fr.*"):
		return &CultureDto{"French", "French", "fr", []string{"fre", "fra"}}
	case is("en.*"):
		return &CultureDto{"English", "English", "en", []string{"eng"}}
	}
	return nil
}

func TestUpstreamExternalPathParser(t *testing.T) {
	o := NewNamingOptions()
	audio := &ExternalPathParser{Options: o, Type: DlnaAudio, FindLanguage: mockFindLanguage}
	sub := &ExternalPathParser{Options: o, Type: DlnaSubtitle, FindLanguage: mockFindLanguage}
	run(t, "ExternalFiles/ExternalPathParserTests.ParseFile_AudioExtensionsNotMatched_ReturnsNull", func(t *testing.T, row []any) {
		if audio.ParseFile(argStr(row[0]), "") != nil {
			t.Error("not null")
		}
	})
	run(t, "ExternalFiles/ExternalPathParserTests.ParseFile_AudioExtensionsMatched_ReturnsPath", func(t *testing.T, row []any) {
		if r := audio.ParseFile(argStr(row[0]), ""); r == nil || r.Path != argStr(row[0]) {
			t.Error("bad")
		}
	})
	run(t, "ExternalFiles/ExternalPathParserTests.ParseFile_SubtitleExtensionsNotMatched_ReturnsNull", func(t *testing.T, row []any) {
		if sub.ParseFile(argStr(row[0]), "") != nil {
			t.Error("not null")
		}
	})
	run(t, "ExternalFiles/ExternalPathParserTests.ParseFile_SubtitleExtensionsMatched_ReturnsPath", func(t *testing.T, row []any) {
		if r := sub.ParseFile(argStr(row[0]), ""); r == nil || r.Path != argStr(row[0]) {
			t.Error("bad")
		}
	})
	run(t, "ExternalFiles/ExternalPathParserTests.ParseFile_ExtraTokens_ParseToValues", func(t *testing.T, row []any) {
		tokens := argStr(row[0])
		r := sub.ParseFile("My.Video"+tokens+".srt", tokens)
		b := func(i int) bool {
			if v := arg(row, i); v != nil {
				return v.(bool)
			}
			return false
		}
		if r == nil || r.Title != argStr(row[1]) || r.Language != argStr(row[2]) || r.IsDefault != b(3) || r.IsForced != b(4) || r.IsHearingImpaired != b(5) {
			t.Errorf("%q: got %+v want %v", tokens, r, row)
		}
	})
}
