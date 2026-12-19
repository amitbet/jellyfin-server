// Regression tests for the security review findings, run through the dev
// host (the same handlers the Wasm build serves). devhost.Server.Rewrite
// emulates LAN/remote peers (X-Test-Remote) and the DynApp-authenticated
// loopback port (X-Test-Owner).
package app_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/gorilla/websocket"

	"github.com/amitbet/jellyfin-server/server/app"
	"github.com/amitbet/jellyfin-server/server/cmd/devserver/devhost"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/media"
	"github.com/amitbet/jellyfin-server/server/model"
)

type client struct {
	t      *testing.T
	base   string
	token  string
	device string
	remote string // emulated peer address ("" = the test's loopback)
	owner  bool   // DynApp-authenticated loopback port
}

func (c *client) raw(method, path string, body []byte, ct string) (int, []byte, http.Header) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	dev := c.device
	if dev == "" {
		dev = "dev-sec"
	}
	h := `MediaBrowser Client="Jellyfin Web", Device="Firefox", DeviceId="` + dev + `", Version="10.11.11"`
	if c.token != "" {
		h += `, Token="` + c.token + `"`
	}
	req.Header.Set("Authorization", h)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if c.remote != "" {
		req.Header.Set("X-Test-Remote", c.remote)
	}
	if c.owner {
		req.Header.Set("X-Test-Owner", "1")
	}
	resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data, resp.Header
}

func (c *client) do(method, path string, body any) (int, []byte) {
	c.t.Helper()
	var b []byte
	ct := ""
	if body != nil {
		b, _ = json.Marshal(body)
		ct = "application/json"
	}
	code, data, _ := c.raw(method, path, b, ct)
	return code, data
}

func (c *client) json(method, path string, body any, want int, out any) {
	c.t.Helper()
	code, data := c.do(method, path, body)
	if code != want {
		c.t.Fatalf("%s %s: status %d, want %d: %s", method, path, code, want, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("%s %s: %v: %s", method, path, err, data)
		}
	}
}

func (c *client) with(f func(*client)) *client {
	n := *c
	f(&n)
	return &n
}

type env struct {
	t       *testing.T
	base    string
	srv     *devhost.Server
	host    *devhost.Host
	media   string
	admin   *client
	adminID string
	ids     map[string]string
}

func start(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	mediaDir := filepath.Join(dir, "media")
	for _, f := range []string{"Movies/Alien (1979)/Alien.mkv", "Kids/Cars (2006)/Cars.mkv"} {
		p := filepath.Join(mediaDir, f)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("not really a movie"), 0o644)
	}
	host, err := devhost.New(filepath.Join(dir, "data"), []string{mediaDir})
	if err != nil {
		t.Fatal(err)
	}
	wasmserver.TestHost = host.Call
	t.Cleanup(func() { wasmserver.TestHost = nil })
	wasmserver.Serve(app.Server())
	srv := &devhost.Server{Host: host, WSPaths: jf.WebSocketPaths}
	srv.Rewrite = func(r *http.Request, req *wasmserver.Request, ctx map[string]any) {
		if v := r.Header.Get("X-Test-Remote"); v != "" {
			req.RemoteAddr = v + ":40000"
		}
		if r.Header.Get("X-Test-Owner") != "" || r.URL.Query().Get("x-test-owner") != "" {
			ctx["public"] = false
			ctx["user"] = map[string]any{"sub": "owner"}
			req.RemoteAddr = ""
			// The loopback port drops Authorization (serverkit consumed it).
			delete(req.Headers, "authorization")
		}
		delete(req.Headers, "x-test-remote")
		delete(req.Headers, "x-test-owner")
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &env{t: t, base: ts.URL, srv: srv, host: host, media: mediaDir, admin: &client{t: t, base: ts.URL}, ids: map[string]string{}}
}

// setup runs the wizard, signs the admin in and adds two libraries with
// one movie each (Movies, Kids) plus a .strm-style remote movie.
func (e *env) setup() {
	t, c := e.t, e.admin
	c.json("POST", "/Startup/User", map[string]string{"Name": "admin", "Password": "pw"}, 204, nil)
	c.json("POST", "/Startup/Complete", nil, 204, nil)
	var auth struct {
		AccessToken string
		User        struct{ Id string }
	}
	c.json("POST", "/Users/AuthenticateByName", map[string]string{"Username": "admin", "Pw": "pw"}, 200, &auth)
	c.token, e.adminID = auth.AccessToken, auth.User.Id
	for _, lib := range []string{"Movies", "Kids"} {
		c.json("POST", "/Library/VirtualFolders?name="+lib+"&collectionType=movies&paths="+filepath.Join(e.media, lib), map[string]any{"LibraryOptions": map[string]any{}}, 204, nil)
	}
	mod := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	mk := func(key, rel, lib, name, p string) *library.Item {
		path := p
		if path == "" {
			path = filepath.Join(e.media, rel)
		}
		it := &library.Item{ID: library.NewItemID(path, model.KindMovie), Kind: model.KindMovie, Name: name, MediaType: "Video",
			ParentID: library.PhysicalFolderID(filepath.Join(e.media, lib)), Path: path, DateCreated: &mod, DateModified: &mod}
		it.Data.Container = "mkv"
		e.ids[key] = it.ID
		return it
	}
	items := []*library.Item{
		mk("alien", "Movies/Alien (1979)/Alien.mkv", "Movies", "Alien", ""),
		mk("cars", "Kids/Cars (2006)/Cars.mkv", "Kids", "Cars", ""),
		mk("remote", "", "Movies", "Remote", "https://example.invalid/video.mp4"),
	}
	if err := library.SaveItems(items); err != nil {
		t.Fatal(err)
	}
	e.ids["movies"] = library.CollectionFolderID("Movies")
	e.ids["kids"] = library.CollectionFolderID("Kids")
}

// newUser creates a user and signs it in.
func (e *env) newUser(name string, policy func(*jf.UserPolicy)) (*client, string) {
	var nu jf.UserDto
	e.admin.json("POST", "/Users/New", map[string]string{"Name": name, "Password": "pw"}, 200, &nu)
	if policy != nil {
		p := nu.Policy
		policy(&p)
		e.admin.json("POST", "/Users/"+nu.ID+"/Policy", p, 204, nil)
	}
	c := &client{t: e.t, base: e.base, device: "dev-" + name}
	var auth struct{ AccessToken string }
	c.json("POST", "/Users/AuthenticateByName", map[string]string{"Username": name, "Pw": "pw"}, 200, &auth)
	c.token = auth.AccessToken
	return c, nu.ID
}

func (e *env) kid() (*client, string) {
	return e.newUser("kid", func(p *jf.UserPolicy) {
		p.EnableAllFolders = false
		p.EnabledFolders = []string{e.ids["kids"]}
	})
}

// ---- Finding 1 ----

func TestFirstTimeSetupHijack(t *testing.T) {
	e := start(t)
	lan := e.admin.with(func(c *client) { c.remote = "192.168.1.50" })
	internet := e.admin.with(func(c *client) { c.remote = "203.0.113.9" })
	owner := e.admin.with(func(c *client) { c.owner = true })

	// The wizard's anonymous calls work from the LAN and the owner port,
	// not from a remote peer.
	lan.json("GET", "/Startup/User", nil, 200, nil)
	owner.json("GET", "/Startup/Configuration", nil, 200, nil)
	internet.json("GET", "/Startup/User", nil, 401, nil)
	internet.json("POST", "/Startup/User", map[string]string{"Name": "x", "Password": "y"}, 401, nil)

	// No password-less sign-in to the wizard's admin before setup.
	code, _ := lan.do("POST", "/Users/AuthenticateByName", map[string]string{"Username": "MyJellyfinUser", "Pw": ""})
	if code != 401 {
		t.Fatalf("password-less sign-in during setup: %d", code)
	}

	// A token issued before the wizard set credentials (e.g. by an older
	// build) is revoked by POST /Startup/User, and one issued in between
	// by POST /Startup/Complete.
	first, _ := jf.GetUserByName("MyJellyfinUser")
	early, err := jf.CreateDevice(first.ID, "Evil", "1", "Evil", "evil-1")
	if err != nil {
		t.Fatal(err)
	}
	evil := &client{t: t, base: e.base, token: early.AccessToken, device: "evil-1"}
	evil.json("GET", "/Users/Me", nil, 200, nil)
	lan.json("POST", "/Startup/User", map[string]string{"Name": "admin", "Password": "pw"}, 204, nil)
	evil.json("GET", "/Users/Me", nil, 401, nil)

	mid, _ := jf.CreateDevice(first.ID, "Evil", "1", "Evil", "evil-2")
	evil2 := &client{t: t, base: e.base, token: mid.AccessToken, device: "evil-2"}
	evil2.json("GET", "/Users/Me", nil, 200, nil)
	lan.json("POST", "/Startup/Complete", nil, 204, nil)
	evil2.json("GET", "/Users/Me", nil, 401, nil)

	// The normal jellyfin-web flow: sign in after completing the wizard.
	var auth struct{ AccessToken string }
	lan.json("POST", "/Users/AuthenticateByName", map[string]string{"Username": "admin", "Pw": "pw"}, 200, &auth)
	lan.token = auth.AccessToken
	lan.json("GET", "/Users/Me", nil, 200, nil)
	// Wizard routes now need an administrator.
	internet.json("GET", "/Startup/User", nil, 401, nil)
	lan.with(func(c *client) { c.token = "" }).json("GET", "/Startup/User", nil, 401, nil)
}

// ---- Finding 2 ----

func TestRestrictedUserItemAccess(t *testing.T) {
	e := start(t)
	e.setup()
	kid, kidID := e.kid()
	alien, cars := e.ids["alien"], e.ids["cars"]
	kid.json("GET", "/Users/"+kidID+"/Items/"+cars, nil, 200, nil)
	kid.json("GET", "/Users/"+kidID+"/Items/"+alien, nil, 404, nil)
	kid.json("GET", "/Items/"+alien+"?userId="+kidID, nil, 404, nil)
	kid.json("GET", "/Items/"+alien+"/PlaybackInfo?userId="+kidID, nil, 404, nil)
	kid.json("POST", "/Items/"+alien+"/PlaybackInfo?userId="+kidID, map[string]any{}, 404, nil)
	kid.json("GET", "/Items/"+alien+"/Similar", nil, 404, nil)
	kid.json("GET", "/Items/"+alien+"/Collections", nil, 404, nil)
	kid.json("GET", "/Items/Filters2?parentId="+alien+"&includeItemTypes=Movie", nil, 404, nil)
	kid.json("GET", "/Items/"+alien+"/Images", nil, 404, nil)
	kid.json("GET", "/Items/"+e.ids["movies"]+"?userId="+kidID, nil, 404, nil)
	// Ids queries only return items of the user's libraries.
	var res struct {
		Items []struct{ Id string }
	}
	kid.json("GET", "/Items?ids="+alien+","+cars+"&userId="+kidID, nil, 200, &res)
	if len(res.Items) != 1 || res.Items[0].Id != cars {
		t.Fatalf("ids query: %+v", res.Items)
	}
	kid.json("GET", "/Items?ids="+e.ids["movies"]+","+e.ids["kids"]+"&userId="+kidID, nil, 200, &res)
	if len(res.Items) != 1 || res.Items[0].Id != e.ids["kids"] {
		t.Fatalf("library ids query: %+v", res.Items)
	}
	// Listing under a forbidden parent is refused.
	if code, _ := kid.do("GET", "/Items?parentId="+e.ids["movies"]+"&recursive=true&userId="+kidID, nil); code == 200 {
		var r struct{ Items []any }
		_, data := kid.do("GET", "/Items?parentId="+e.ids["movies"]+"&recursive=true&userId="+kidID, nil)
		_ = json.Unmarshal(data, &r)
		if len(r.Items) > 0 {
			t.Fatalf("listed a forbidden library: %s", data)
		}
	}
	// The admin still sees everything.
	e.admin.json("GET", "/Items?ids="+alien+","+cars, nil, 200, &res)
	if len(res.Items) != 2 {
		t.Fatalf("admin ids: %+v", res.Items)
	}
}

// ---- Finding 3 (and 17: .strm redirects) ----

func TestStreamAccessRule(t *testing.T) {
	e := start(t)
	e.setup()
	kid, kidID := e.kid()
	alien, cars := e.ids["alien"], e.ids["cars"]
	anon := &client{t: t, base: e.base}
	stream := func(c *client, id, q string) int {
		code, _, _ := c.raw("GET", "/Videos/"+id+"/stream.mkv?static=true"+q, nil, "")
		return code
	}
	// No token, no play session: refused.
	if code := stream(anon, alien, ""); code != 401 {
		t.Fatalf("anonymous stream: %d", code)
	}
	// Token in the query (ApiKey) works for
	// visible items only.
	if code := stream(anon, cars, "&ApiKey="+kid.token); code != 200 {
		t.Fatalf("kid ApiKey cars: %d", code)
	}
	if code := stream(anon, alien, "&ApiKey="+kid.token); code != 404 {
		t.Fatalf("kid ApiKey alien: %d", code)
	}
	if code := stream(anon, alien, "&ApiKey="+e.admin.token); code != 200 {
		t.Fatalf("admin ApiKey: %d", code)
	}
	if code := stream(kid, alien, ""); code != 404 {
		t.Fatalf("kid header token alien: %d", code)
	}
	// A play session from an authorized PlaybackInfo streams that item
	// without a token, and only that item.
	var info struct{ PlaySessionId string }
	kid.json("POST", "/Items/"+cars+"/PlaybackInfo?userId="+kidID, map[string]any{}, 200, &info)
	if info.PlaySessionId == "" {
		t.Fatal("no play session")
	}
	if code := stream(anon, cars, "&PlaySessionId="+info.PlaySessionId); code != 200 {
		t.Fatalf("play session stream: %d", code)
	}
	if code := stream(anon, alien, "&PlaySessionId="+info.PlaySessionId); code != 401 {
		t.Fatalf("play session reused for another item: %d", code)
	}
	if code := stream(anon, cars, "&PlaySessionId=0123456789abcdef0123456789abcdef"); code != 401 {
		t.Fatalf("made-up play session: %d", code)
	}
	// Invalid token: treated as none.
	if code := stream(anon, cars, "&ApiKey=bogus"); code != 401 {
		t.Fatalf("bogus token: %d", code)
	}
	// Remote (.strm) sources redirect only for an authorized caller.
	if code := stream(anon, e.ids["remote"], ""); code != 401 {
		t.Fatalf("anonymous strm redirect: %d", code)
	}
	code, _, h := anon.raw("GET", "/Videos/"+e.ids["remote"]+"/stream?static=true&ApiKey="+e.admin.token, nil, "")
	if code != 302 || h.Get("Location") != "https://example.invalid/video.mp4" {
		t.Fatalf("strm redirect: %d %s", code, h.Get("Location"))
	}
}

// ---- Finding 4 ----

func pngBytes() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 96))
	for x := 0; x < 64; x++ {
		for y := 0; y < 96; y++ {
			img.Set(x, y, color.RGBA{uint8(x * 4), uint8(y * 2), 90, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestNoScriptableUploads(t *testing.T) {
	e := start(t)
	e.setup()
	alien := e.ids["alien"]
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(document.cookie)</script></svg>`)
	b64 := func(d []byte) []byte { return []byte(base64.StdEncoding.EncodeToString(d)) }
	if code, body, _ := e.admin.raw("POST", "/Items/"+alien+"/Images/Primary", b64(svg), "image/svg+xml"); code != 400 {
		t.Fatalf("svg upload: %d %s", code, body)
	}
	if code, _, _ := e.admin.raw("POST", "/Items/"+alien+"/Images/Primary", b64(svg), "image/png"); code != 400 {
		t.Fatalf("svg disguised as png: %d", code)
	}
	if code, _, _ := e.admin.raw("POST", "/UserImage", b64(svg), "image/svg+xml"); code != 400 {
		t.Fatalf("svg profile picture: %d", code)
	}
	if code, body, _ := e.admin.raw("POST", "/Items/"+alien+"/Images/Primary", b64(pngBytes()), "image/png"); code != 204 {
		t.Fatalf("png upload: %d %s", code, body)
	}
	code, _, h := e.admin.raw("GET", "/Items/"+alien+"/Images/Primary", nil, "")
	if code != 200 || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "sandbox" {
		t.Fatalf("image headers %d %v", code, h)
	}
	// Subtitles: text formats only.
	sub := func(format string, data []byte) int {
		code, _ := e.admin.do("POST", "/Videos/"+alien+"/Subtitles", map[string]any{"Language": "eng", "Format": format, "Data": base64.StdEncoding.EncodeToString(data)})
		return code
	}
	if code := sub("svg", svg); code != 400 {
		t.Fatalf("svg subtitle: %d", code)
	}
	if code := sub("html", svg); code != 400 {
		t.Fatalf("html subtitle: %d", code)
	}
	if code := sub("srt", []byte("1\n00:00:01,000 --> 00:00:02,000\nHi\n")); code != 204 {
		t.Fatalf("srt subtitle: %d", code)
	}
	code, _, h = e.admin.raw("GET", "/Videos/"+alien+"/"+alien+"/Subtitles/0/0/Stream.srt", nil, "")
	if code != 200 || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "sandbox" {
		t.Fatalf("subtitle headers %d %v", code, h)
	}
}

// ---- Finding 5 ----

func countBlobs(t *testing.T, dir, substr string) int {
	n := 0
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() && strings.Contains(filepath.Base(p), substr) && !strings.HasSuffix(p, ".mime") {
			n++
		}
		return nil
	})
	return n
}

func TestBlobQuotaBounds(t *testing.T) {
	e := start(t)
	e.setup()
	alien := e.ids["alien"]
	if code, _, _ := e.admin.raw("POST", "/Items/"+alien+"/Images/Primary", []byte(base64.StdEncoding.EncodeToString(pngBytes())), "image/png"); code != 204 {
		t.Fatal("upload")
	}
	dataDir := e.host.DataDir
	// Sizes above the source are clamped to it; nearby sizes share a
	// bucket; quality is bucketed.
	for _, q := range []string{"maxWidth=64", "maxWidth=500", "maxWidth=5000&maxHeight=9000", "fillWidth=39", "fillWidth=40", "fillWidth=40&quality=95", "fillWidth=40&quality=96"} {
		if code, body, _ := e.admin.raw("GET", "/Items/"+alien+"/Images/Primary?format=jpg&"+q, nil, ""); code != 200 {
			t.Fatalf("%s: %d %s", q, code, body)
		}
	}
	// Expected: the full-size JPEG (maxWidth 64/500/5000 clamp to the
	// 64x96 source), 40 px at quality 100 (fillWidth 39 and 40 share a
	// bucket) and 40 px at quality 96 (95 and 96 share a bucket).
	if n := countBlobs(t, dataDir, "media-imgcache-"); n != 3 {
		t.Fatalf("%d cached images, want 3", n)
	}
	// LRU cap: with a tiny cap, the cache stays at about one entry.
	old := media.ImageCacheMaxBytes
	media.ImageCacheMaxBytes = 1
	t.Cleanup(func() { media.ImageCacheMaxBytes = old })
	for _, w := range []string{"10", "20", "30", "40", "50"} {
		e.admin.raw("GET", "/Items/"+alien+"/Images/Primary?format=jpg&fillWidth="+w, nil, "")
	}
	if n := countBlobs(t, dataDir, "media-imgcache-"); n > 1 {
		t.Fatalf("cache not evicted: %d entries", n)
	}
	// One bitrate-test blob whatever the requested size.
	for _, s := range []string{"11000000", "12000000", "13000000"} {
		if code, _, _ := e.admin.raw("GET", "/Playback/BitrateTest?size="+s, nil, ""); code != 200 {
			t.Fatalf("bitrate %s: %d", s, code)
		}
	}
	if n := countBlobs(t, dataDir, "bitratetest"); n != 1 {
		t.Fatalf("%d bitrate blobs", n)
	}
}

// ---- Finding 6 (and 17: WebSocket open) ----

func setNetwork(t *testing.T, c *client, v map[string]any) {
	var nc map[string]any
	c.json("GET", "/System/Configuration/network", nil, 200, &nc)
	for k, x := range v {
		nc[k] = x
	}
	c.json("POST", "/System/Configuration/network", nc, 204, nil)
}

func dialWS(e *env, token, remote string) int {
	h := http.Header{}
	if remote != "" {
		h.Set("X-Test-Remote", remote)
	}
	u := strings.Replace(e.base, "http", "ws", 1) + "/socket?ApiKey=" + token + "&deviceId=dev-ws"
	ws, resp, err := websocket.DefaultDialer.Dial(u, h)
	if err == nil {
		ws.Close()
		return 101
	}
	if resp != nil {
		return resp.StatusCode
	}
	return 0
}

func TestRemoteAccessEnforced(t *testing.T) {
	e := start(t)
	e.setup()
	remote := e.admin.with(func(c *client) { c.remote = "203.0.113.5" })
	lan := e.admin.with(func(c *client) { c.remote = "192.168.1.7" })
	remote.json("GET", "/System/Info", nil, 200, nil)
	setNetwork(t, e.admin, map[string]any{"EnableRemoteAccess": false})
	if code, _ := remote.do("GET", "/System/Info/Public", nil); code != 503 {
		t.Fatalf("remote with remote access off: %d", code)
	}
	if code := dialWS(e, e.admin.token, "203.0.113.5"); code != 403 {
		t.Fatalf("remote websocket: %d", code)
	}
	lan.json("GET", "/System/Info", nil, 200, nil)
	if code := dialWS(e, e.admin.token, "192.168.1.7"); code != 101 {
		t.Fatalf("lan websocket: %d", code)
	}
	e.admin.with(func(c *client) { c.owner = true }).json("GET", "/System/Info/Public", nil, 200, nil)
	setNetwork(t, e.admin, map[string]any{"EnableRemoteAccess": true, "RemoteIPFilter": []string{"203.0.113.0/24"}, "IsRemoteIPFilterBlacklist": false})
	remote.json("GET", "/System/Info/Public", nil, 200, nil)
	if code, _ := remote.with(func(c *client) { c.remote = "198.51.100.1" }).do("GET", "/System/Info/Public", nil); code != 503 {
		t.Fatalf("not allow-listed: %d", code)
	}
	setNetwork(t, e.admin, map[string]any{"IsRemoteIPFilterBlacklist": true})
	if code, _ := remote.do("GET", "/System/Info/Public", nil); code != 503 {
		t.Fatalf("block-listed: %d", code)
	}
	// LocalNetworkSubnets redefines the LAN.
	setNetwork(t, e.admin, map[string]any{"RemoteIPFilter": []string{}, "EnableRemoteAccess": false, "LocalNetworkSubnets": []string{"10.0.0.0/8"}})
	if code, _ := lan.do("GET", "/System/Info/Public", nil); code != 503 {
		t.Fatalf("192.168 outside LocalNetworkSubnets: %d", code)
	}
	lan.with(func(c *client) { c.remote = "10.1.2.3" }).json("GET", "/System/Info/Public", nil, 200, nil)
}

func TestWebSocketParentalSchedule(t *testing.T) {
	e := start(t)
	e.setup()
	kid, _ := e.newUser("kid", nil)
	if code := dialWS(e, kid.token, ""); code != 101 {
		t.Fatalf("kid websocket: %d", code)
	}
	// A schedule that excludes the current hour (no day matches "never").
	var u jf.UserDto
	e.admin.json("GET", "/Users/Me", nil, 200, nil)
	_, data := e.admin.do("GET", "/Users?isDisabled=false", nil)
	var users []jf.UserDto
	_ = json.Unmarshal(data, &users)
	for _, x := range users {
		if x.Name == "kid" {
			u = x
		}
	}
	p := u.Policy
	now := time.Now()
	day := now.Add(48 * time.Hour).Weekday().String()
	p.AccessSchedules = []jf.AccessSchedule{{DayOfWeek: day, StartHour: 0, EndHour: 1}}
	e.admin.json("POST", "/Users/"+u.ID+"/Policy", p, 204, nil)
	if code := dialWS(e, kid.token, ""); code != 403 {
		t.Fatalf("websocket outside schedule: %d", code)
	}
}

// ---- Finding 8 ----

func TestRecoverAdminOwnerOnly(t *testing.T) {
	e := start(t)
	e.setup()
	owner := &client{t: t, base: e.base, owner: true}
	public := &client{t: t, base: e.base}
	if code, _ := public.do("POST", "/DynApp/RecoverAdmin", map[string]string{"Name": "admin", "Password": "x"}); code != 404 {
		t.Fatalf("public recovery: %d", code)
	}
	// An authenticated public admin cannot use it either.
	if code, _ := e.admin.do("POST", "/DynApp/RecoverAdmin", map[string]string{"Name": "admin", "Password": "x"}); code != 404 {
		t.Fatalf("admin token recovery: %d", code)
	}
	// Lock the admin out by disabling it directly, then recover.
	a, _ := jf.GetUserByName("admin")
	a.Policy.IsDisabled = true
	_ = jf.SaveUser(a)
	var out []jf.UserDto
	owner.json("POST", "/DynApp/RecoverAdmin", map[string]string{"Name": "admin", "Password": "fresh"}, 200, &out)
	if len(out) != 1 || out[0].Policy.IsDisabled {
		t.Fatalf("%+v", out)
	}
	public.json("POST", "/Users/AuthenticateByName", map[string]string{"Username": "admin", "Pw": "fresh"}, 200, nil)
	// Without a name: re-enable every administrator.
	a, _ = jf.GetUserByName("admin")
	a.Policy.IsDisabled = true
	_ = jf.SaveUser(a)
	owner.json("POST", "/DynApp/RecoverAdmin", nil, 200, &out)
	if len(out) != 1 || out[0].Name != "admin" || out[0].Policy.IsDisabled {
		t.Fatalf("%+v", out)
	}
}

// ---- Finding 9 ----

func TestPlaylistVisibility(t *testing.T) {
	e := start(t)
	e.setup()
	kid, kidID := e.newUser("kid", nil)
	var pl struct{ Id string }
	e.admin.json("POST", "/Playlists", map[string]any{"Name": "Mine", "Ids": []string{e.ids["alien"]}, "UserId": e.adminID, "MediaType": "Video"}, 200, &pl)
	kid.json("GET", "/Playlists/"+pl.Id+"/Items", nil, 404, nil)
	kid.json("GET", "/Playlists/"+pl.Id+"/Items?userId="+e.adminID, nil, 403, nil)
	kid.json("GET", "/Playlists/"+pl.Id, nil, 404, nil)
	kid.json("GET", "/Playlists/"+pl.Id+"/Users", nil, 404, nil)
	e.admin.json("GET", "/Playlists/"+pl.Id+"/Items", nil, 200, nil)
	// Shared with the kid: visible.
	e.admin.json("POST", "/Playlists/"+pl.Id+"/Users/"+kidID, map[string]bool{"CanEdit": false}, 204, nil)
	kid.json("GET", "/Playlists/"+pl.Id+"/Items", nil, 200, nil)
}

// ---- Finding 11 ----

func TestRoutePolicies(t *testing.T) {
	e := start(t)
	e.setup()
	limited, _ := e.newUser("limited", func(p *jf.UserPolicy) {
		p.EnableContentDownloading = false
		p.EnableSubtitleManagement = false
		p.EnableLyricManagement = false
		p.EnableLiveTvAccess = false
		p.EnableCollectionManagement = false
	})
	alien := e.ids["alien"]
	for _, r := range []struct{ method, path string }{
		{"GET", "/Items/" + alien + "/Download"},
		{"GET", "/Items/" + alien + "/RemoteSearch/Subtitles/eng"},
		{"POST", "/Videos/" + alien + "/Subtitles"},
		{"POST", "/Audio/" + alien + "/Lyrics?fileName=a.lrc"},
		{"GET", "/Audio/" + alien + "/RemoteSearch/Lyrics"},
		{"GET", "/LiveTv/Channels"},
		{"GET", "/LiveTv/Programs/Recommended"},
		{"POST", "/Collections?name=x"},
	} {
		if code, body := limited.do(r.method, r.path, map[string]any{}); code != 403 {
			t.Errorf("%s %s: %d %s", r.method, r.path, code, body)
		}
	}
	// With the permissions (defaults), the same routes pass the policy.
	full, _ := e.newUser("full", func(p *jf.UserPolicy) { p.EnableSubtitleManagement = true })
	if code, _ := full.do("GET", "/Items/"+alien+"/RemoteSearch/Subtitles/eng", nil); code != 200 {
		t.Fatalf("subtitle search: %d", code)
	}
	if code, _ := full.do("GET", "/LiveTv/Channels", nil); code != 200 {
		t.Fatalf("live tv: %d", code)
	}
}

// ---- Finding 16 ----

func TestSplashscreenLocation(t *testing.T) {
	e := start(t)
	e.setup()
	// A client cannot point the splash screen at another blob.
	e.admin.json("POST", "/System/Configuration/branding", map[string]any{"SplashscreenEnabled": true, "SplashscreenLocation": "blob:media-uploads-users-x-profile.png"}, 204, nil)
	var b map[string]any
	_ = jf.NamedConfig("branding", &b)
	if b["SplashscreenLocation"] != nil {
		t.Fatalf("stored %v", b["SplashscreenLocation"])
	}
	// Even if the stored value is forged, only branding blobs are served.
	b["SplashscreenLocation"] = "blob:media-uploads-users-x-profile.png"
	_ = jf.SaveNamedConfig("branding", b)
	if code, _, _ := e.admin.raw("GET", "/Branding/Splashscreen", nil, ""); code != 404 {
		t.Fatalf("forged splash: %d", code)
	}
	if code, _, _ := e.admin.raw("POST", "/Branding/Splashscreen", []byte(base64.StdEncoding.EncodeToString(pngBytes())), "image/png"); code != 204 {
		t.Fatalf("upload: %d", code)
	}
	if code, _, _ := e.admin.raw("GET", "/Branding/Splashscreen", nil, ""); code != 200 {
		t.Fatalf("splash: %d", code)
	}
}

// ---- Finding 12 ----

func TestEndpointLocality(t *testing.T) {
	e := start(t)
	e.setup()
	var ep map[string]bool
	(&client{t: t, base: e.base, owner: true}).json("GET", "/System/Endpoint?ApiKey="+e.admin.token, nil, 200, &ep)
	if !ep["IsLocal"] || !ep["IsInNetwork"] {
		t.Fatalf("owner %v", ep)
	}
	e.admin.with(func(c *client) { c.remote = "203.0.113.1" }).json("GET", "/System/Endpoint", nil, 200, &ep)
	if ep["IsLocal"] || ep["IsInNetwork"] {
		t.Fatalf("remote %v", ep)
	}
}
