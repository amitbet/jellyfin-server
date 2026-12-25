// IDs and times in Jellyfin's wire formats.
//
// Cross-package API (stable):
//
//	jf.EmptyID                      "00000000000000000000000000000000"
//	jf.NewID() string               random GUID, 32 lower-case hex ("N")
//	jf.ParseID(s) (string, bool)    accepts N, D ("8-4-4-4-12"), B/P ({..}/(..)), any case → N
//	jf.FormatID(s) string           ParseID or "" when invalid
//	jf.IsEmptyID(s) bool            "" or all zeros
//	jf.DashedID(s) string           "D" format (Guid.ToString())
//	jf.GuidFromBytes(b) string      new Guid(byte[]).ToString("N") (.NET mixed-endian order)
//	jf.MD5ID(s) string              Jellyfin's string.GetMD5() (MD5 of UTF-16LE) as N
//
//	jf.Time                         time.Time marshalled as 2024-01-02T03:04:05.0000000Z
//	jf.NewTime(t) / jf.Now()        constructors; *jf.Time for nullable DateTime?
//	jf.FormatTime(t) string         the same 7-digit ISO string
//	jf.ParseTime(s) (time.Time, error)  ISO 8601 / EF SQLite text / RFC 3339
//	jf.DBTime(t) string             EF Core SQLite text "2006-01-02 15:04:05.0000000"
//	jf.ToTicks(t) / jf.FromTicks(n) .NET DateTime ticks (100 ns since 0001-01-01)
//	jf.DurationTicks(d) / jf.TicksDuration(n)
package jf

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/amitbet/dynapp-agent/wasmserver/native"
)

// EmptyID is Guid.Empty in "N" format.
const EmptyID = "00000000000000000000000000000000"

// NewID returns a random (v4) GUID in "N" format.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[:])
}

// ParseID normalizes a GUID string to "N" format.
func ParseID(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '{' && s[len(s)-1] == '}') || (s[0] == '(' && s[len(s)-1] == ')')) {
		s = s[1 : len(s)-1]
	}
	if len(s) == 36 {
		if s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
			return "", false
		}
		s = s[:8] + s[9:13] + s[14:18] + s[19:23] + s[24:]
	}
	if len(s) != 32 {
		return "", false
	}
	out := make([]byte, 32)
	for i := 0; i < 32; i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
			out[i] = c
		case c >= 'A' && c <= 'F':
			out[i] = c + ('a' - 'A')
		default:
			return "", false
		}
	}
	return string(out), true
}

// FormatID returns the "N" form of s, or "" when s is not a GUID.
func FormatID(s string) string {
	id, _ := ParseID(s)
	return id
}

// IsEmptyID reports whether s is empty or Guid.Empty.
func IsEmptyID(s string) bool {
	id, ok := ParseID(s)
	return !ok || id == EmptyID
}

// DashedID returns the "D" form (8-4-4-4-12), or "" when invalid.
func DashedID(s string) string {
	id, ok := ParseID(s)
	if !ok {
		return ""
	}
	return id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
}

// GuidFromBytes is new Guid(byte[16]).ToString("N"): the first three
// fields are little-endian, as in .NET.
func GuidFromBytes(b [16]byte) string {
	o := [16]byte{b[3], b[2], b[1], b[0], b[5], b[4], b[7], b[6], b[8], b[9], b[10], b[11], b[12], b[13], b[14], b[15]}
	return hex.EncodeToString(o[:])
}

// GuidBytes is Guid.ToByteArray() for an "N"/"D" id (inverse of GuidFromBytes).
func GuidBytes(s string) ([16]byte, bool) {
	var out [16]byte
	id, ok := ParseID(s)
	if !ok {
		return out, false
	}
	var b [16]byte
	_, _ = hex.Decode(b[:], []byte(id))
	out = [16]byte{b[3], b[2], b[1], b[0], b[5], b[4], b[7], b[6], b[8], b[9], b[10], b[11], b[12], b[13], b[14], b[15]}
	return out, true
}

// MD5ID ports Jellyfin.Extensions' string.GetMD5():
// new Guid(MD5.HashData(Encoding.Unicode.GetBytes(str))).
func MD5ID(s string) string {
	u := utf16.Encode([]rune(s))
	buf := make([]byte, 2*len(u))
	for i, c := range u {
		buf[2*i] = byte(c)
		buf[2*i+1] = byte(c >> 8)
	}
	return GuidFromBytes(native.SumMD5(buf))
}

// ---- time ----

const isoLayout = "2006-01-02T15:04:05.0000000Z"
const dbLayout = "2006-01-02 15:04:05.0000000"

// Time is a DateTime serialized like System.Text.Json does for UTC values.
type Time struct{ time.Time }

// NewTime wraps t (converted to UTC).
func NewTime(t time.Time) Time { return Time{t.UTC()} }

// NewTimePtr returns nil for the zero time, else a *Time (for DateTime?).
func NewTimePtr(t time.Time) *Time {
	if t.IsZero() {
		return nil
	}
	v := NewTime(t)
	return &v
}

// Now is the current UTC time.
func Now() Time { return Time{time.Now().UTC()} }

// FormatTime formats t as 2024-01-02T03:04:05.0000000Z.
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return "0001-01-01T00:00:00.0000000Z"
	}
	return t.UTC().Format(isoLayout)
}

// MarshalJSON implements json.Marshaler.
func (t Time) MarshalJSON() ([]byte, error) {
	return []byte(`"` + FormatTime(t.Time) + `"`), nil
}

// UnmarshalJSON accepts any ISO 8601 form (with or without zone/fraction).
func (t *Time) UnmarshalJSON(b []byte) error {
	s := string(b)
	if s == "null" {
		t.Time = time.Time{}
		return nil
	}
	if len(s) < 2 || s[0] != '"' {
		return errors.New("jf.Time: expected a string")
	}
	v, err := ParseTime(s[1 : len(s)-1])
	if err != nil {
		return err
	}
	t.Time = v
	return nil
}

// String returns the wire format.
func (t Time) String() string { return FormatTime(t.Time) }

var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.9999999",
	"2006-01-02 15:04:05.9999999Z07:00",
	"2006-01-02 15:04:05.9999999",
	"2006-01-02T15:04Z07:00",
	"2006-01-02T15:04",
	"2006-01-02",
}

// ParseTime parses ISO 8601 and EF Core SQLite text; values without a
// zone are UTC.
func ParseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, l := range timeLayouts {
		if v, err := time.Parse(l, s); err == nil {
			return v.UTC(), nil
		}
	}
	return time.Time{}, errors.New("invalid date: " + s)
}

// DBTime formats t the way EF Core stores DateTime in SQLite.
func DBTime(t time.Time) string { return t.UTC().Format(dbLayout) }

// ticksAtUnixEpoch is DateTime(1970,1,1).Ticks.
const ticksAtUnixEpoch int64 = 621355968000000000

// ToTicks converts t to .NET ticks.
func ToTicks(t time.Time) int64 {
	return ticksAtUnixEpoch + t.UTC().Unix()*10_000_000 + int64(t.UTC().Nanosecond()/100)
}

// FromTicks converts .NET ticks to a UTC time.
func FromTicks(ticks int64) time.Time {
	d := ticks - ticksAtUnixEpoch
	return time.Unix(d/10_000_000, (d%10_000_000)*100).UTC()
}

// DurationTicks converts a duration to ticks; TicksDuration the reverse.
func DurationTicks(d time.Duration) int64 { return int64(d / 100) }
func TicksDuration(t int64) time.Duration { return time.Duration(t) * 100 }
