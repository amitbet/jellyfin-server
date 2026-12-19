package api

import (
	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
)

func noContent(*jf.Ctx) (*wasmserver.Response, error) { return jf.NoContent() }

func noErr(err error) (*wasmserver.Response, error) {
	if err != nil {
		return nil, err
	}
	return jf.NoContent()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func text(status int, s string) *wasmserver.Response {
	return &wasmserver.Response{Status: status, Body: &s, Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"}}
}
