package jf

import "testing"

func TestUnmarshalBodyNumericStrings(t *testing.T) {
	type inner struct{ Bitrate *int64 }
	type Embedded struct{ Level float64 }
	var v struct {
		Embedded
		AudioStreamIndex    *int    `json:"AudioStreamIndex"`
		SubtitleStreamIndex int     `json:"SubtitleStreamIndex"`
		Name                string  `json:"Name"`
		Profiles            []inner `json:"Profiles"`
		Ratio               float32
	}
	body := `{"audioStreamIndex":"1","SubtitleStreamIndex":"-1","Name":"7","Profiles":[{"Bitrate":"120000000"}],"Ratio":"1.5","Level":"4.1"}`
	if err := UnmarshalBody([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	if v.AudioStreamIndex == nil || *v.AudioStreamIndex != 1 || v.SubtitleStreamIndex != -1 || v.Name != "7" ||
		*v.Profiles[0].Bitrate != 120000000 || v.Ratio != 1.5 || v.Level != 4.1 {
		t.Fatalf("%+v", v)
	}
	if err := UnmarshalBody([]byte(`{"SubtitleStreamIndex":"x"}`), &v); err == nil {
		t.Fatal("non-numeric string accepted")
	}
}
