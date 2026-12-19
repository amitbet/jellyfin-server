// Database helpers shared by every package.
//
// Cross-package API (stable):
//
//	jf.Exec(sql, args...) (wasmserver.ExecResult, error)
//	jf.QueryRows(dst *[]T, sql, args...) error   typed rows (json tags = column names)
//	jf.QueryOne(dst *T, sql, args...) (bool, error)
//	jf.Bool                                     bool that decodes SQLite 0/1
//	jf.Tx(func() error) error                   BEGIN IMMEDIATE … COMMIT/ROLLBACK
//	jf.IsIsolated() bool                        true inside an isolated onJob worker
package jf

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/amitbet/dynapp-agent/wasmserver"
)

// Exec runs a statement.
func Exec(sql string, args ...any) (wasmserver.ExecResult, error) {
	return wasmserver.DB.Exec(sql, args...)
}

// QueryRows decodes rows into dst, a pointer to a slice of structs.
func QueryRows(dst any, sql string, args ...any) error {
	return wasmserver.DB.QueryInto(dst, sql, args...)
}

// QueryOne decodes the first row into dst (pointer to struct); false when
// there is no row.
func QueryOne(dst any, sql string, args ...any) (bool, error) {
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Pointer {
		return false, fmt.Errorf("QueryOne: dst must be a pointer")
	}
	slice := reflect.New(reflect.SliceOf(rv.Elem().Type()))
	if err := wasmserver.DB.QueryInto(slice.Interface(), sql, args...); err != nil {
		return false, err
	}
	if slice.Elem().Len() == 0 {
		return false, nil
	}
	rv.Elem().Set(slice.Elem().Index(0))
	return true, nil
}

// Bool is a bool column (SQLite stores 0/1).
type Bool bool

// UnmarshalJSON accepts true/false, 0/1, "0"/"1" and null.
func (b *Bool) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "true", "1", `"1"`, `"true"`, "1.0":
		*b = true
	default:
		var f float64
		if json.Unmarshal(data, &f) == nil && f != 0 {
			*b = true
			return nil
		}
		*b = false
	}
	return nil
}

// B converts a bool to the 0/1 SQLite stores.
func B(v bool) int {
	if v {
		return 1
	}
	return 0
}

// Tx runs fn in a transaction (SQLite IMMEDIATE so a concurrent isolated
// worker waits instead of failing on upgrade).
func Tx(fn func() error) error {
	if _, err := Exec(`BEGIN IMMEDIATE`); err != nil {
		return err
	}
	if err := fn(); err != nil {
		_, _ = Exec(`ROLLBACK`)
		return err
	}
	_, err := Exec(`COMMIT`)
	return err
}

var isolated bool

// IsIsolated reports whether this instance is the isolated jobs worker
// (no in-memory state shared with request handlers).
func IsIsolated() bool { return isolated }
