package jf

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
)

// Ctx is one API request.
type Ctx struct {
	Req    *wasmserver.Request
	Host   *wasmserver.Context
	Params map[string]string // route params, keys lower-case
	// Auth is the parsed caller (nil for anonymous routes without a token).
	Auth *AuthInfo
	// Path is the request path after BaseUrl and /emby prefixes are removed.
	Path string

	user    *User
	session *Session
}

// RemoteIP is the client address without the port. Requests on the
// DynApp-authenticated loopback port carry no address; they come from
// this machine and report 127.0.0.1.
func (c *Ctx) RemoteIP() string {
	if c.Req.RemoteAddr == "" && c.IsOwnerLoopback() {
		return "127.0.0.1"
	}
	return hostOnly(c.Req.RemoteAddr)
}

// IsOwnerLoopback reports a request that arrived on the agent's
// serverkit-authenticated loopback port (not the public listener): the
// agent verified a DynApp server token for it, so it comes from the
// machine owner's apps.
func (c *Ctx) IsOwnerLoopback() bool {
	return c.Host != nil && !c.Host.Public
}

// IsLocal is NetworkManager.IsInLocalNetwork for the caller: the owner
// loopback port, or a LAN / loopback peer on the public listener.
func (c *Ctx) IsLocal() bool {
	return c.IsOwnerLoopback() || IsLocalAddress(c.Req.RemoteAddr)
}

// AuthInfo is the authenticated caller (Jellyfin AuthorizationInfo).
// The core agent fills it in authenticate().
type AuthInfo struct {
	UserID   string // 32-char lower hex, "" for API keys
	IsAdmin  bool
	IsAPIKey bool
	Token    string
	Client   string
	Device   string
	DeviceID string
	Version  string
	UserName string
}

// Param returns a route parameter (case-insensitive name).
func (c *Ctx) Param(name string) string { return c.Params[strings.ToLower(name)] }

// Query returns the first value of a query parameter, matched
// case-insensitively as ASP.NET model binding does.
func (c *Ctx) Query(name string) string {
	if v, ok := c.Req.Query[name]; ok {
		return v
	}
	for k, v := range c.Req.Query {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// QueryValues preserves opaque values such as device IDs containing commas.
func (c *Ctx) QueryValues(name string) []string {
	var raw []string
	for k, vs := range c.Req.QueryAll {
		if strings.EqualFold(k, name) {
			raw = append(raw, vs...)
		}
	}
	if len(raw) == 0 {
		if v := c.Query(name); v != "" {
			raw = []string{v}
		}
	}
	return raw
}

// QueryAll returns every value of a repeated parameter, also splitting
// comma-separated values (Jellyfin's CommaDelimitedCollectionModelBinder).
func (c *Ctx) QueryAll(name string) []string {
	var out []string
	for _, v := range c.QueryValues(name) {
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

// QueryInt returns an int query value, or def when absent/invalid.
func (c *Ctx) QueryInt(name string, def int) int {
	if n, err := strconv.Atoi(c.Query(name)); err == nil {
		return n
	}
	return def
}

// QueryBool returns *bool (nil when absent), like a nullable bool binding.
func (c *Ctx) QueryBool(name string) *bool {
	switch strings.ToLower(c.Query(name)) {
	case "true", "1":
		t := true
		return &t
	case "false", "0":
		f := false
		return &f
	}
	return nil
}

// Header returns a request header (names are lower-case on the wire).
func (c *Ctx) Header(name string) string { return c.Req.Headers[strings.ToLower(name)] }

// Bind decodes a JSON body; Go's decoder matches field names
// case-insensitively, like System.Text.Json with Jellyfin's options.
func (c *Ctx) Bind(v any) error {
	data, err := c.Req.Bytes()
	if err != nil {
		return BadRequest("invalid body")
	}
	if len(data) == 0 {
		return BadRequest("missing body")
	}
	if err := UnmarshalBody(data, v); err != nil {
		return BadRequest("invalid JSON: " + err.Error())
	}
	return nil
}

// HTTPError is returned by handlers to produce a Jellyfin-style error.
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string { return e.Message }

func BadRequest(msg string) error   { return &HTTPError{http.StatusBadRequest, msg} }
func NotFound(msg string) error     { return &HTTPError{http.StatusNotFound, msg} }
func Forbidden(msg string) error    { return &HTTPError{http.StatusForbidden, msg} }
func Unauthorized(msg string) error { return &HTTPError{http.StatusUnauthorized, msg} }

// JSON writes v with Jellyfin's conventions (see json.go).
func JSON(v any) (*wasmserver.Response, error) { return JSONStatus(http.StatusOK, v) }

// JSONStatus writes v with a status code.
func JSONStatus(status int, v any) (*wasmserver.Response, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	body := string(data)
	return &wasmserver.Response{Status: status, Body: &body,
		Headers: map[string]string{"Content-Type": "application/json; charset=utf-8"}}, nil
}

// NoContent is 204.
func NoContent() (*wasmserver.Response, error) {
	return &wasmserver.Response{Status: http.StatusNoContent}, nil
}

// Authenticate resolves the caller from headers/query (auth.go). It
// returns (nil, nil) when no credentials were sent and an error for an
// invalid or disabled token.
var Authenticate = func(c *Ctx) (*AuthInfo, error) { return nil, nil }

// IsSetupComplete reports whether the startup wizard finished.
var IsSetupComplete = func() bool { return ServerConfig().IsStartupWizardCompleted }

// Handle is the wasmserver handler: BaseUrl and legacy /emby prefixes,
// CORS (Jellyfin's CorsPolicyProvider), authentication, the route's
// authorization policy, and Jellyfin's ExceptionMiddleware status mapping.
func Handle(req *wasmserver.Request, host *wasmserver.Context) (*wasmserver.Response, error) {
	started := time.Now()
	if host != nil && host.Isolated {
		// Workers skip startup and do not see the main runtime's config
		// invalidations. Refresh policy before applying any access checks.
		invalidateConfig()
		if _, err := NamedConfigJSON("network"); err != nil {
			return &wasmserver.Response{Status: http.StatusServiceUnavailable}, nil
		}
		loadBaseURL()
	}
	method := strings.ToUpper(req.Method)
	// IPBasedAccessValidationMiddleware: remote peers need
	// EnableRemoteAccess and must pass RemoteIPFilter (503 otherwise).
	if host != nil && host.Public && !ShouldAllowServerAccess(req.RemoteAddr) {
		wasmserver.Log("warn", "blocking request to", url.QueryEscape(req.Path), "by", hostOnly(req.RemoteAddr), "due to IP filtering rule")
		return withCommonHeaders(req, &wasmserver.Response{Status: http.StatusServiceUnavailable}, started, false), nil
	}
	if method == "OPTIONS" && req.Headers["access-control-request-method"] != "" {
		return withCommonHeaders(req, &wasmserver.Response{Status: http.StatusNoContent}, started, true), nil
	}
	resp := handle(req, host, method)
	return withCommonHeaders(req, resp, started, false), nil
}

func handle(req *wasmserver.Request, host *wasmserver.Context, method string) *wasmserver.Response {
	path, redirect := normalizePath(req.Path)
	if redirect != "" {
		return Redirect(redirect)
	}
	r, params, allowed := match(method, path)
	if r == nil {
		if resp := Fallback(req, path); resp != nil {
			return resp
		}
		if len(allowed) > 0 {
			return &wasmserver.Response{Status: http.StatusMethodNotAllowed,
				Headers: map[string]string{"Allow": strings.Join(allowed, ", ")}}
		}
		return &wasmserver.Response{Status: http.StatusNotFound}
	}
	c := &Ctx{Req: req, Host: host, Params: params, Path: path}
	auth, authErr := Authenticate(c)
	if authErr == nil {
		c.Auth = auth
	} else if r.policy != Anonymous {
		return errorResponse(authErr)
	}
	if err := authorize(r.policy, c); err != nil {
		return errorResponse(err)
	}
	resp, err := safeCall(r.handler, c)
	if err != nil {
		return errorResponse(err)
	}
	if resp == nil {
		resp = &wasmserver.Response{Status: http.StatusNoContent}
	}
	return resp
}

func safeCall(h HandlerFunc, c *Ctx) (resp *wasmserver.Response, err error) {
	defer func() {
		if p := recover(); p != nil {
			wasmserver.Log("error", "panic in", c.Req.Method, c.Req.Path, ":", p, string(debug.Stack()))
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return h(c)
}

// Fallback answers unmatched paths (redirects, web UI misses); set by core.
var Fallback = func(req *wasmserver.Request, path string) *wasmserver.Response { return nil }

// BaseURL is the configured base URL ("" or "/jellyfin").
var BaseURL = ""

// normalizePath strips BaseUrl (redirecting requests outside it, like
// BaseUrlRedirectionMiddleware) and the legacy /emby and /mediabrowser
// prefixes (LegacyEmbyRouteRewriteMiddleware).
func normalizePath(p string) (string, string) {
	if p == "" {
		p = "/"
	}
	if BaseURL != "" {
		lower := strings.ToLower(p)
		base := strings.ToLower(BaseURL)
		if lower == base || lower == base+"/" || !strings.HasPrefix(lower, base+"/") {
			return "", BaseURL + "/web/"
		}
		p = p[len(BaseURL):]
	}
	lower := strings.ToLower(p)
	for _, prefix := range []string{"/emby", "/mediabrowser"} {
		if lower == prefix || strings.HasPrefix(lower, prefix+"/") {
			p = p[len(prefix):]
			if p == "" {
				p = "/"
			}
			break
		}
	}
	return p, ""
}

// Redirect is a 302 to location.
func Redirect(location string) *wasmserver.Response {
	return &wasmserver.Response{Status: http.StatusFound, Headers: map[string]string{"Location": location}}
}

func withCommonHeaders(req *wasmserver.Request, resp *wasmserver.Response, started time.Time, preflight bool) *wasmserver.Response {
	if resp.Headers == nil {
		resp.Headers = map[string]string{}
	}
	if origin := req.Headers["origin"]; origin != "" {
		hosts := ServerConfig().CorsHosts
		if len(hosts) == 0 || (len(hosts) == 1 && hosts[0] == "*") {
			resp.Headers["Access-Control-Allow-Origin"] = "*"
		} else {
			for _, h := range hosts {
				if strings.EqualFold(strings.TrimSuffix(h, "/"), origin) {
					resp.Headers["Access-Control-Allow-Origin"] = origin
					resp.Headers["Access-Control-Allow-Credentials"] = "true"
					resp.Headers["Vary"] = "Origin"
				}
			}
		}
		if preflight {
			resp.Headers["Access-Control-Allow-Methods"] = req.Headers["access-control-request-method"]
			if h := req.Headers["access-control-request-headers"]; h != "" {
				resp.Headers["Access-Control-Allow-Headers"] = h
			}
		}
	}
	// Uploaded images and subtitles are served from blobs; nosniff and a
	// sandbox CSP keep a crafted body from running as a page on this
	// origin. The web UI comes from the asset archive and keeps its own
	// headers.
	resp.Headers["X-Content-Type-Options"] = "nosniff"
	if resp.Asset == nil {
		if _, ok := resp.Headers["Content-Security-Policy"]; !ok {
			resp.Headers["Content-Security-Policy"] = "sandbox"
		}
	}
	resp.Headers["X-Response-Time-ms"] = strconv.FormatInt(time.Since(started).Milliseconds(), 10)
	return resp
}

func authorize(policy Policy, c *Ctx) error {
	if policy == Anonymous {
		return nil
	}
	if policy == AnonymousLanAccess {
		if c.Auth != nil || c.IsLocal() {
			return nil
		}
		return Unauthorized("Unauthorized")
	}
	switch policy {
	case FirstTimeSetupOrElevated, FirstTimeSetupOrDefault, FirstTimeSetupOrIgnoreParentalControl:
		// Before the wizard finishes, the wizard's anonymous calls are
		// only accepted from the owner loopback port or the LAN (the
		// documented install flow opens /web/ from another device on the
		// LAN); a remote peer needs an administrator token.
		if !IsSetupComplete() && c.IsLocal() {
			return nil
		}
	case LocalAccessOrRequiresElevation:
		if c.IsLocal() {
			return nil
		}
	case LocalAccessOnly:
		if c.IsLocal() {
			return nil
		}
		return Forbidden("Forbidden")
	}
	if c.Auth == nil {
		return Unauthorized("Unauthorized")
	}
	return CheckPolicy(c, policy)
}

// CheckPolicy applies an authorization policy to an authenticated caller
// (DefaultAuthorizationHandler plus the policy's own handler).
var CheckPolicy = func(c *Ctx, policy Policy) error {
	if (policy == Elevated || policy == FirstTimeSetupOrElevated || policy == LocalAccessOrRequiresElevation) && !c.Auth.IsAdmin {
		return Forbidden("Forbidden")
	}
	return nil
}

// errorResponse is ExceptionMiddleware: handler errors (HTTPError) keep
// their message; host errors and other failures are logged and answered
// with generic text so paths, SQL or host details do not leak.
func errorResponse(err error) *wasmserver.Response {
	status := http.StatusInternalServerError
	msg := err.Error()
	var he *HTTPError
	var we *wasmserver.Error
	switch {
	case errors.As(err, &he):
		status = he.Status
		if status >= 500 {
			wasmserver.Log("error", "request failed:", msg)
			msg = http.StatusText(status)
		}
	case errors.As(err, &we) && we.Code == "PermissionDenied":
		wasmserver.Log("warn", "request failed:", msg)
		status, msg = http.StatusForbidden, "Forbidden"
	case errors.As(err, &we) && we.Code == "NotFound":
		wasmserver.Log("warn", "request failed:", msg)
		status, msg = http.StatusNotFound, "Not Found"
	default:
		wasmserver.Log("error", "request failed:", msg)
		msg = "Error processing request."
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		if msg == "Unauthorized" || msg == "Forbidden" {
			return &wasmserver.Response{Status: status}
		}
	}
	return &wasmserver.Response{Status: status, Body: &msg,
		Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"}}
}
