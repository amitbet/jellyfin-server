// Port of the id and text helpers the library uses:
// MediaBrowser.Common/Extensions/BaseExtensions.cs (GetMD5),
// Emby.Server.Implementations/Library/LibraryManager.cs (GetNewItemId),
// src/Jellyfin.Extensions/StringExtensions.cs (RemoveDiacritics) and
// BaseItemRepository.GetCleanValue.
//
// Local helpers: the core package will publish jf.ID / jf.Time; until then
// the library keeps these small, dependency-free versions.
package library

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"golang.org/x/text/unicode/norm"

	"github.com/amitbet/dynapp-agent/wasmserver/native"
)

// NormalizeID accepts "N" (32 hex) and "D" (dashed, braces) GUID forms and
// returns 32-char lower-case hex, or "" when s is not a GUID.
func NormalizeID(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "{}")
	s = strings.ReplaceAll(s, "-", "")
	if len(s) != 32 {
		return ""
	}
	s = strings.ToLower(s)
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return ""
		}
	}
	return s
}

// IsEmptyID reports Guid.Empty or "".
func IsEmptyID(id string) bool { return id == "" || strings.Trim(id, "0-") == "" }

// DashedID formats a 32-hex id as Guid.ToString() ("D").
func DashedID(id string) string {
	id = NormalizeID(id)
	if id == "" {
		return ""
	}
	return id[0:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:32]
}

// NewID returns a random (v4) GUID.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return hex.EncodeToString(b[:])
}

// MD5Guid is string.GetMD5(): MD5 over UTF-16LE, read as a .NET Guid.
// new Guid(byte[]) reads the first three groups little-endian, so the "N"
// string swaps those bytes.
func MD5Guid(s string) string {
	u := utf16.Encode([]rune(s))
	buf := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(buf[2*i:], c)
	}
	h := native.SumMD5(buf)
	b := []byte{h[3], h[2], h[1], h[0], h[5], h[4], h[7], h[6], h[8], h[9], h[10], h[11], h[12], h[13], h[14], h[15]}
	return hex.EncodeToString(b)
}

// NewItemID is LibraryManager.GetNewItemId(key, type) with
// EnableCaseSensitiveItemIds=false: MD5 of the .NET type name + lower-case
// key. kind is a BaseItemKind.
func NewItemID(key, kind string) string {
	return MD5Guid(TypeName(kind) + strings.ToLower(key))
}

// ---- dates ----

const dbTimeLayout = "2006-01-02 15:04:05.0000000"

// dbTime formats a time for a DateTime column.
func dbTime(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return t.UTC().Format(dbTimeLayout)
}

// parseDBTime reads a DateTime column.
func parseDBTime(s *string) *time.Time {
	if s == nil || *s == "" {
		return nil
	}
	for _, layout := range []string{dbTimeLayout, "2006-01-02 15:04:05.9999999", "2006-01-02 15:04:05", time.RFC3339Nano, "2006-01-02T15:04:05.9999999", "2006-01-02"} {
		if t, err := time.Parse(layout, *s); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}

// nowUTC is time.Now in UTC; tests may replace it.
var nowUTC = func() time.Time { return time.Now().UTC() }

// TicksPerSecond is TimeSpan.TicksPerSecond.
const TicksPerSecond = 10_000_000

// ---- text ----

// RemoveDiacritics ports StringExtensions.RemoveDiacritics: decompose to
// FormD, drop non-spacing marks, recompose.
func RemoveDiacritics(s string) string {
	if s == "" {
		return s
	}
	d := norm.NFD.String(s)
	var b strings.Builder
	for _, r := range d {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return norm.NFC.String(b.String())
}

// CleanValue is BaseItemRepository.GetCleanValue.
func CleanValue(s string) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	return strings.ToLower(RemoveDiacritics(s))
}
