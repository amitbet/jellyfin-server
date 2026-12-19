// Port of the JSON conventions the item DTOs rely on
// (src/Jellyfin.Extensions/Json/JsonDefaults.cs and its converters).
// Owned by the library agent.

package model

import (
	"encoding/json"
	"strings"
	"time"
)

// GuidN is a C# `Guid?` property. JsonNullableGuidConverter writes
// Guid.Empty as an explicit JSON null, so a *GuidN field behaves as:
// nil → omitted, "" → null, otherwise the 32-char lower-hex id.
type GuidN string

// MarshalJSON writes Guid.Empty as null.
func (g GuidN) MarshalJSON() ([]byte, error) {
	if g == "" || strings.Trim(string(g), "0-") == "" {
		return []byte("null"), nil
	}
	return json.Marshal(string(g))
}

// UnmarshalJSON accepts null, dashed and undashed GUIDs.
func (g *GuidN) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*g = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	*g = GuidN(strings.ToLower(strings.ReplaceAll(s, "-", "")))
	return nil
}

// GID returns a *GuidN for a nullable Guid property that is set (Guid.Empty
// is written as null).
func GID(id string) *GuidN {
	g := GuidN(id)
	return &g
}

// GIDOrNil returns nil (property omitted) for an empty id.
func GIDOrNil(id string) *GuidN {
	if id == "" {
		return nil
	}
	return GID(id)
}

// FormatDate formats a UTC time as Jellyfin does (ISO 8601, 7 fractional
// digits, Z).
func FormatDate(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.0000000Z")
}

// DatePtr returns a formatted *string for a nullable DateTime, nil for nil.
func DatePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := FormatDate(*t)
	return &s
}

// ParseDate parses the ISO 8601 forms Jellyfin clients send.
func ParseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.0000000Z", "2006-01-02T15:04:05", "2006-01-02T15:04:05.9999999", "2006-01-02 15:04:05.9999999", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// Ptr returns a pointer to v (for nullable value-type properties).
func Ptr[T any](v T) *T { return &v }
