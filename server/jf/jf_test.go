package jf

import (
	"testing"
	"time"
)

func TestParseID(t *testing.T) {
	for in, want := range map[string]string{
		"8D2B2F2C-61F0-4B0A-9A4E-1D2C3B4A5F60":   "8d2b2f2c61f04b0a9a4e1d2c3b4a5f60",
		"{8d2b2f2c-61f0-4b0a-9a4e-1d2c3b4a5f60}": "8d2b2f2c61f04b0a9a4e1d2c3b4a5f60",
		"8d2b2f2c61f04b0a9a4e1d2c3b4a5f60":       "8d2b2f2c61f04b0a9a4e1d2c3b4a5f60",
		"nope":                                   "",
	} {
		if got := FormatID(in); got != want {
			t.Errorf("FormatID(%q) = %q, want %q", in, got, want)
		}
	}
	if DashedID("8d2b2f2c61f04b0a9a4e1d2c3b4a5f60") != "8d2b2f2c-61f0-4b0a-9a4e-1d2c3b4a5f60" {
		t.Fatal("DashedID")
	}
	id := NewID()
	if FormatID(id) != id || len(id) != 32 {
		t.Fatal("NewID", id)
	}
}

func TestMD5ID(t *testing.T) {
	// "test".GetMD5() in .NET: MD5 of UTF-16LE "test" = 0x09 0x7a ... in Guid byte order.
	b, _ := GuidBytes(MD5ID("test"))
	if GuidFromBytes(b) != MD5ID("test") {
		t.Fatal("round trip")
	}
	// Known value from Jellyfin: "Library".GetMD5() is stable; just check format.
	if len(MD5ID("Library")) != 32 {
		t.Fatal("len")
	}
}

func TestTime(t *testing.T) {
	tm := time.Date(2024, 1, 2, 3, 4, 5, 123456700, time.UTC)
	b, _ := NewTime(tm).MarshalJSON()
	if string(b) != `"2024-01-02T03:04:05.1234567Z"` {
		t.Fatal(string(b))
	}
	var back Time
	if err := back.UnmarshalJSON(b); err != nil || !back.Equal(tm) {
		t.Fatal(err, back)
	}
	if FromTicks(ToTicks(tm)) != tm {
		t.Fatal("ticks")
	}
	if ToTicks(time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)) != 621355968000000000 {
		t.Fatal("epoch ticks")
	}
	for _, s := range []string{"2024-01-02T03:04:05Z", "2024-01-02T03:04:05.123", "2024-01-02 03:04:05.1234567", "2024-01-02"} {
		if _, err := ParseTime(s); err != nil {
			t.Error(s, err)
		}
	}
}

func TestAuthorizationParts(t *testing.T) {
	h := `MediaBrowser Client="Jellyfin Web", Device="Firefox", DeviceId="TW96aWxsYQ%3D%3D", Version="10.11.11", Token="abc"`
	p := parseAuthorizationHeader(h, true)
	if p["Client"] != "Jellyfin Web" || p["Device"] != "Firefox" || p["DeviceId"] != "TW96aWxsYQ==" || p["Version"] != "10.11.11" || p["Token"] != "abc" {
		t.Fatalf("%#v", p)
	}
	if parseAuthorizationHeader(`Bearer abc`, true) != nil {
		t.Fatal("bearer must not parse")
	}
	if parseAuthorizationHeader(`Emby Token="x"`, false) != nil || parseAuthorizationHeader(`Emby Token="x"`, true)["Token"] != "x" {
		t.Fatal("legacy Emby scheme")
	}
	// Values containing commas inside quotes.
	p = ParseAuthorizationParts(`Client="a, b", Token=t`)
	if p["Client"] != "a, b" || p["Token"] != "t" {
		t.Fatalf("%#v", p)
	}
}

func TestPasswordHash(t *testing.T) {
	valid := []string{"$PBKDF2", "$PBKDF2$62FBA410AFCA5B4475F35137AB2E8596B127E4D927BA23F6CC05C067E897042D",
		"$PBKDF2$69F420$62FBA410AFCA5B4475F35137AB2E8596B127E4D927BA23F6CC05C067E897042D",
		"$PBKDF2$iterations=1000$62FBA410AFCA5B4475F35137AB2E8596B127E4D927BA23F6CC05C067E897042D",
		"$PBKDF2$iterations=1000,m=120$69F420$62FBA410AFCA5B4475F35137AB2E8596B127E4D927BA23F6CC05C067E897042D",
		"$PBKDF2$iterations=1000,m=120"}
	for _, s := range valid {
		if _, err := parsePasswordHash(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	invalid := []string{"$", "$$", "PBKDF2$", "$PBKDF2$$62FB", "$PBKDF2$iterations=1000$$62FB", "$PBKDF2$iterations=1000$69F420$",
		"$PBKDF2$=$62FB", "$PBKDF2$=1000$62FB", "$PBKDF2$iterations=$62FB", "$PBKDF2$iterations=1000$62FB$",
		"$PBKDF2$iterations=1000$69F420$62FB$x", "$PBKDF2$iterations=1000$invalidstalt$62FB", "$PBKDF2$iterations=1000$69F420$invalid hash",
		"$PBKDF2$69F420$"}
	for _, s := range invalid {
		if _, err := parsePasswordHash(s); err == nil {
			t.Errorf("%s: expected error", s)
		}
	}
	h := HashPassword("secret")
	if ok, rehash := verifyPassword(h, "secret"); !ok || rehash {
		t.Fatal("verify", ok, rehash)
	}
	if ok, _ := verifyPassword(h, "wrong"); ok {
		t.Fatal("wrong password accepted")
	}
}

func TestNormalizePath(t *testing.T) {
	BaseURL = ""
	if p, r := normalizePath("/emby/Users/Public"); p != "/Users/Public" || r != "" {
		t.Fatal(p, r)
	}
	BaseURL = "/jellyfin"
	defer func() { BaseURL = "" }()
	if p, _ := normalizePath("/jellyfin/System/Info"); p != "/System/Info" {
		t.Fatal(p)
	}
	if _, r := normalizePath("/System/Info"); r != "/jellyfin/web/" {
		t.Fatal(r)
	}
}

func TestRatingScore(t *testing.T) {
	for rating, want := range map[string]int{"-12": 12, "18+": 18, "NO:6 år": 6, "us:pg-13": 13, "NR / unknown / US:R": 17, "M/12": 12, "US:PG / US:R": 10} {
		if s := GetRatingScore(rating, "us"); s == nil || s.Score != want {
			t.Errorf("%q = %+v, want %d", rating, s, want)
		}
	}
	if s := GetRatingScore("PG-13", "us"); s == nil || s.Score != 13 {
		t.Fatalf("%+v", s)
	}
	if GetRatingScore("NR", "") != nil {
		t.Fatal("unrated")
	}
	if s := GetRatingScore("Rated R", "us"); s == nil || s.Score != 17 {
		t.Fatalf("%+v", s)
	}
}

func TestIsLocalAddress(t *testing.T) {
	nc := networkConfig{EnableRemoteAccess: true}
	for addr, want := range map[string]bool{"192.168.1.5:1234": true, "10.0.0.1": true, "[::1]:80": true, "127.0.0.1:5": true,
		"8.8.8.8:53": false, "[::ffff:10.1.2.3]:80": true} {
		ip, ok := parseAddr(addr)
		if got := ok && isInLocalNetwork(ip, nc); got != want {
			t.Errorf("%s: %v", addr, got)
		}
	}
	// Finding 12: an empty address (owner loopback port, or a host that
	// sent none) is not local by itself.
	if _, ok := parseAddr(""); ok {
		t.Fatal("empty address parsed")
	}
	// LocalNetworkSubnets replaces the private ranges; "!" excludes.
	nc.LocalNetworkSubnets = []string{"10.0.0.0/8", "!10.9.0.0/16"}
	for addr, want := range map[string]bool{"10.1.1.1": true, "10.9.1.1": false, "192.168.1.1": false, "127.0.0.1": true} {
		ip, _ := parseAddr(addr)
		if got := isInLocalNetwork(ip, nc); got != want {
			t.Errorf("custom %s: %v", addr, got)
		}
	}
}
