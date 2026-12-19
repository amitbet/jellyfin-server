// Package jf is the shared core of the Jellyfin port: routing, auth,
// JSON conventions, database access, server configuration and events.
// Owned by the core agent; other packages use only its exported API.
package jf

import (
	"net/url"
	"sort"
	"strings"

	"github.com/amitbet/dynapp-agent/wasmserver"
)

// Policy is who may call a route (Jellyfin.Api/Constants/Policies.cs).
type Policy int

const (
	Anonymous     Policy = iota // no token needed
	Authenticated               // any signed-in user (DefaultAuthorization)
	Elevated                    // administrator (RequiresElevation)
	FirstTimeSetupOrElevated
	FirstTimeSetupOrDefault
	LocalAccessOrRequiresElevation
	// Added by core; see Jellyfin's MediaBrowser.Common/Api/Policies.cs.
	LocalAccessOnly
	IgnoreParentalControl // authenticated, parental schedule not enforced
	FirstTimeSetupOrIgnoreParentalControl
	Download             // EnableContentDownloading
	CollectionManagement // EnableCollectionManagement
	SubtitleManagement   // EnableSubtitleManagement
	LyricManagement      // EnableLyricManagement
	LiveTvAccess         // EnableLiveTvAccess
	LiveTvManagement     // EnableLiveTvManagement
	SyncPlayHasAccess
	SyncPlayCreateGroup
	SyncPlayJoinGroup
	SyncPlayIsInGroup
	AnonymousLanAccess // anonymous from the LAN, otherwise authenticated
)

// HandlerFunc answers one request.
type HandlerFunc func(c *Ctx) (*wasmserver.Response, error)

type route struct {
	method   string
	segments []string // lower-case literal or "{name}" / "{*name}"
	policy   Policy
	handler  HandlerFunc
	pattern  string
}

var routes []*route

// Route registers a handler. Patterns use ASP.NET syntax without
// constraints: "/Users/{userId}/Items/{itemId}". Matching is
// case-insensitive; "{*rest}" matches the remainder. Call from init().
func Route(method, pattern string, policy Policy, handler HandlerFunc) {
	parts := splitPath(pattern)
	for i, p := range parts {
		if !strings.HasPrefix(p, "{") {
			parts[i] = strings.ToLower(p)
		}
	}
	routes = append(routes, &route{method: strings.ToUpper(method), segments: parts, policy: policy, handler: handler, pattern: pattern})
	sorted = false
}

var sorted bool

// literal segments win over parameters, like ASP.NET route precedence.
func sortRoutes() {
	sort.SliceStable(routes, func(i, j int) bool {
		a, b := routes[i].segments, routes[j].segments
		for k := 0; k < len(a) && k < len(b); k++ {
			ra, rb := rank(a[k]), rank(b[k])
			if ra != rb {
				return ra < rb
			}
		}
		return len(a) > len(b)
	})
	sorted = true
}

func rank(seg string) int {
	switch {
	case strings.HasPrefix(seg, "{*"):
		return 2
	case strings.HasPrefix(seg, "{"):
		return 1
	}
	return 0
}

func splitPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// match finds the route for method+path. allowed lists methods that match
// the path when the method does not (for 405).
func match(method, path string) (*route, map[string]string, []string) {
	if !sorted {
		sortRoutes()
	}
	segs := splitPath(path)
	for i, s := range segs {
		if u, err := url.PathUnescape(s); err == nil {
			segs[i] = u
		}
	}
	var allowed []string
	for _, r := range routes {
		params, ok := r.match(segs)
		if !ok {
			continue
		}
		if r.method == method || (method == "HEAD" && r.method == "GET") {
			return r, params, nil
		}
		allowed = append(allowed, r.method)
	}
	return nil, nil, allowed
}

func (r *route) match(segs []string) (map[string]string, bool) {
	params := map[string]string{}
	for i, p := range r.segments {
		if strings.HasPrefix(p, "{*") {
			params[strings.ToLower(strings.Trim(p, "{*}"))] = strings.Join(segs[i:], "/")
			return params, true
		}
		if i >= len(segs) {
			return nil, false
		}
		if strings.HasPrefix(p, "{") {
			params[strings.ToLower(strings.Trim(p, "{}"))] = segs[i]
			continue
		}
		if p != strings.ToLower(segs[i]) {
			return nil, false
		}
	}
	if len(segs) != len(r.segments) {
		return nil, false
	}
	return params, true
}
