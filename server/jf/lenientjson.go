// Port of the request side of src/Jellyfin.Extensions/Json/JsonDefaults.cs:
// System.Text.Json with NumberHandling = AllowReadingFromString, so
// numbers may arrive as JSON strings ("AudioStreamIndex":"1", which
// jellyfin-web sends in PlaybackInfo). Property names are already
// case-insensitive in encoding/json.
package jf

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
)

var unmarshalerType = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()

// UnmarshalBody decodes a request body like ASP.NET Core does: numeric
// strings are accepted for number fields.
func UnmarshalBody(data []byte, v any) error {
	err := json.Unmarshal(data, v)
	if err == nil {
		return nil
	}
	var te *json.UnmarshalTypeError
	if !asTypeError(err, &te) || te.Value != "string" {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw any
	if dec.Decode(&raw) != nil {
		return err
	}
	fixed, merr := json.Marshal(coerceNumbers(raw, reflect.TypeOf(v)))
	if merr != nil {
		return err
	}
	return json.Unmarshal(fixed, v)
}

func asTypeError(err error, out **json.UnmarshalTypeError) bool {
	te, ok := err.(*json.UnmarshalTypeError)
	if ok {
		*out = te
	}
	return ok
}

// coerceNumbers rewrites numeric strings where t expects a number.
func coerceNumbers(val any, t reflect.Type) any {
	for t != nil && t.Kind() == reflect.Pointer {
		if t.Implements(unmarshalerType) {
			return val
		}
		t = t.Elem()
	}
	if t == nil || reflect.PointerTo(t).Implements(unmarshalerType) {
		return val
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		if s, ok := val.(string); ok {
			s = strings.TrimSpace(s)
			if _, err := strconv.ParseFloat(s, 64); err == nil {
				return json.Number(s)
			}
		}
	case reflect.Slice, reflect.Array:
		if list, ok := val.([]any); ok {
			for i := range list {
				list[i] = coerceNumbers(list[i], t.Elem())
			}
		}
	case reflect.Map:
		if m, ok := val.(map[string]any); ok {
			for k := range m {
				m[k] = coerceNumbers(m[k], t.Elem())
			}
		}
	case reflect.Struct:
		if m, ok := val.(map[string]any); ok {
			for k := range m {
				if ft, ok := fieldType(t, k); ok {
					m[k] = coerceNumbers(m[k], ft)
				}
			}
		}
	}
	return val
}

// fieldType finds the field encoding/json would fill for key (JSON name or
// Go name, case-insensitively, including embedded structs).
func fieldType(t reflect.Type, key string) (reflect.Type, bool) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name := f.Name
		if tag := f.Tag.Get("json"); tag != "" {
			if tag == "-" {
				continue
			}
			if n, _, _ := strings.Cut(tag, ","); n != "" {
				name = n
			}
		}
		if f.Anonymous && f.Tag.Get("json") == "" {
			et := f.Type
			if et.Kind() == reflect.Pointer {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct {
				if ft, ok := fieldType(et, key); ok {
					return ft, true
				}
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if strings.EqualFold(name, key) {
			return f.Type, true
		}
	}
	return nil, false
}
