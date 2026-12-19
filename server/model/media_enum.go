// Enum helpers shared by the media DTOs (owned by the media agent).
//
// Jellyfin serializes enums as strings (JsonStringEnumConverter) but its
// binder also accepts the numeric value; both are accepted here,
// case-insensitively, as System.Text.Json does with Jellyfin's options.
package model

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// decodeEnum decodes a JSON string or number into one of names (the C#
// declaration order gives the numeric values unless values is set).
func decodeEnum(data []byte, names []string, values []int) (string, error) {
	s := strings.TrimSpace(string(data))
	if s == "null" {
		return "", nil
	}
	if len(s) > 0 && s[0] == '"' {
		var v string
		if err := json.Unmarshal(data, &v); err != nil {
			return "", err
		}
		v = strings.TrimSpace(v)
		if v == "" {
			return "", nil // empty → the default value (callers apply it)
		}
		for _, n := range names {
			if strings.EqualFold(n, v) {
				return n, nil
			}
		}
		if n, err := strconv.Atoi(v); err == nil {
			return enumByNumber(n, names, values)
		}
		return "", fmt.Errorf("unknown enum value %q", v)
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return "", fmt.Errorf("invalid enum value %s", s)
	}
	return enumByNumber(n, names, values)
}

func enumByNumber(n int, names []string, values []int) (string, error) {
	if values == nil {
		if n >= 0 && n < len(names) {
			return names[n], nil
		}
	} else {
		for i, v := range values {
			if v == n {
				return names[i], nil
			}
		}
	}
	return "", fmt.Errorf("unknown enum number %d", n)
}

// enumIndex returns the numeric value of name (for ordering).
func enumIndex(name string, names []string) int {
	for i, n := range names {
		if strings.EqualFold(n, name) {
			return i
		}
	}
	return -1
}

// ParseEnum matches s case-insensitively against names (Enum.TryParse).
func ParseEnum(s string, names []string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, n := range names {
		if strings.EqualFold(n, s) {
			return n, true
		}
	}
	return "", false
}

// relaxNumbers rewrites "123"-style string values of the given (case
// insensitive) keys into JSON numbers, like System.Text.Json's
// JsonNumberHandling.AllowReadingFromString in Jellyfin's options.
func relaxNumbers(data []byte, keys ...string) []byte {
	if !strings.Contains(string(data), `"`) {
		return data
	}
	var v any
	if json.Unmarshal(data, &v) != nil {
		return data
	}
	set := map[string]bool{}
	for _, k := range keys {
		set[strings.ToLower(k)] = true
	}
	changed := false
	var walk func(x any)
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			for k, val := range t {
				if s, ok := val.(string); ok && set[strings.ToLower(k)] {
					if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
						t[k] = f
						changed = true
					}
					continue
				}
				walk(val)
			}
		case []any:
			for _, e := range t {
				walk(e)
			}
		}
	}
	walk(v)
	if !changed {
		return data
	}
	out, err := json.Marshal(v)
	if err != nil {
		return data
	}
	return out
}

var numericProfileKeys = []string{"MinSegments", "SegmentLength", "MaxStreamingBitrate", "MaxStaticBitrate", "MusicStreamingTranscodingBitrate", "MaxStaticMusicBitrate"}
