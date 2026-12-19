// Port of tests/Jellyfin.Model.Tests/Dlna/ContainerHelperTests.cs and the
// Test_Blank_Url_Method case of StreamInfoTests.cs.
package dlna

import (
	"testing"

	"github.com/amitbet/jellyfin-server/server/model"
)

func TestContainsContainer(t *testing.T) {
	empty := &model.ContainerProfile{}
	for _, c := range []string{"", "mp4"} {
		if !ContainerProfileContains(empty, c, false) {
			t.Errorf("empty profile should contain %q", c)
		}
	}
	for _, c := range [][2]string{{"mp3,mpeg", "mp3"}, {"mp3,mpeg,avi", "mp3,avi"}, {"-mp3,mpeg", "avi"}, {"-mp3,mpeg,avi", "mp4,jpg"}} {
		if !ContainsContainer(c[0], c[1]) || !ContainsContainerSpan(c[0], c[1]) {
			t.Errorf("%q should contain %q", c[0], c[1])
		}
	}
	for _, c := range [][2]string{{"mp3,mpeg", "avi"}, {"mp3,mpeg,avi", "mp4,jpg"}, {"mp3,mpeg", ""}, {"-mp3,mpeg", "mp3"}, {"-mp3,mpeg,avi", "mpeg,avi"}, {",mp3,", ",avi,"}, {"-,mp3,", ",mp3,"}} {
		if ContainsContainer(c[0], c[1]) {
			t.Errorf("%q should not contain %q", c[0], c[1])
		}
		if c[1] != "" && ContainsContainerSpan(c[0], c[1]) {
			t.Errorf("span: %q should not contain %q", c[0], c[1])
		}
	}
	type lc struct {
		list []string
		neg  bool
		in   string
		want bool
	}
	for _, c := range []lc{
		{[]string{"mp3", "mpeg"}, false, "mpeg", true}, {[]string{"mp3", "mpeg", "avi"}, false, "avi", true},
		{[]string{"mp3", "", "avi"}, false, "mp3", true}, {[]string{"mp3", "mpeg"}, true, "avi", true},
		{[]string{"mp3", "mpeg", "avi"}, true, "mkv", true}, {[]string{"mp3", "", "avi"}, true, "", true},
		{[]string{"mp3", "mpeg"}, false, "avi", false}, {[]string{"mp3", "mpeg", "avi"}, false, "mkv", false},
		{[]string{"mp3", "", "avi"}, false, "", false}, {[]string{"mp3", "mpeg"}, true, "mpeg", false},
		{[]string{"mp3", "mpeg", "avi"}, true, "mp3", false}, {[]string{"mp3", "", "avi"}, true, "avi", false},
	} {
		if got := ContainsContainerList(c.list, c.neg, c.in); got != c.want {
			t.Errorf("%v neg=%v %q = %v", c.list, c.neg, c.in, got)
		}
	}
}

func TestBlankURL(t *testing.T) {
	for _, mt := range []model.DlnaProfileType{model.DlnaAudio, model.DlnaVideo, model.DlnaPhoto} {
		s := newStreamInfo()
		s.MediaType = mt
		s.DeviceProfile = model.NewDeviceProfile()
		got := s.ToURL("/test/", "123", "")
		path := "/videos/"
		if mt == model.DlnaAudio {
			path = "/audio/"
		}
		want := "/test" + path + "00000000-0000-0000-0000-000000000000/stream?&ApiKey=123&RequireAvc=false&EnableAudioVbrEncoding=false"
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", mt, got, want)
		}
	}
}
