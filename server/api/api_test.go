package api_test

import (
	"bytes"
	"encoding/json"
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

	_ "github.com/amitbet/jellyfin-server/server/api"
	"github.com/amitbet/jellyfin-server/server/cmd/devserver/devhost"
	"github.com/amitbet/jellyfin-server/server/jf"
)

type client struct {
	t      *testing.T
	base   string
	token  string
	device string
}

func (c *client) do(method, path string, body any) (int, []byte, http.Header) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	dev := c.device
	if dev == "" {
		dev = "dev-1"
	}
	h := `MediaBrowser Client="Jellyfin Web", Device="Firefox", DeviceId="` + dev + `", Version="12.4.0"`
	if c.token != "" {
		h += `, Token="` + c.token + `"`
	}
	req.Header.Set("Authorization", h)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data, resp.Header
}

func (c *client) json(method, path string, body any, want int, out any) {
	c.t.Helper()
	code, data, _ := c.do(method, path, body)
	if code != want {
		c.t.Fatalf("%s %s: status %d, want %d: %s", method, path, code, want, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("%s %s: %v: %s", method, path, err, data)
		}
	}
}

func start(t *testing.T) (*client, *devhost.Server, string) {
	dir := t.TempDir()
	media := filepath.Join(dir, "media")
	_ = os.MkdirAll(filepath.Join(media, "Movies"), 0o755)
	_ = os.WriteFile(filepath.Join(media, "Movies", "a.txt"), []byte("x"), 0o644)
	host, err := devhost.New(filepath.Join(dir, "data"), []string{media})
	if err != nil {
		t.Fatal(err)
	}
	wasmserver.TestHost = host.Call
	wasmserver.Serve(&wasmserver.Server{Handle: jf.Handle, OnStart: jf.OnStart, OnJob: jf.OnJob,
		WebSocket: func(e *wasmserver.WSEvent) (*wasmserver.WSReply, error) { return jf.WebSocket(e) }})
	host.Verbose = os.Getenv("DEVHOST_VERBOSE") != ""
	srv := &devhost.Server{Host: host, WSPaths: jf.WebSocketPaths}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &client{t: t, base: ts.URL}, srv, host.Roots[0]
}

func TestCoreFlow(t *testing.T) {
	c, _, mediaRoot := start(t)

	var pub map[string]any
	c.json("GET", "/System/Info/Public", nil, 200, &pub)
	if pub["StartupWizardCompleted"] != false || pub["Version"] != "12.4.0" || len(pub["Id"].(string)) != 32 {
		t.Fatalf("%v", pub)
	}
	if code, _, h := c.do("GET", "/", nil); code != 302 || h.Get("Location") != "/web/" {
		t.Fatalf("root redirect %d %s", code, h.Get("Location"))
	}

	// Startup wizard.
	var first map[string]any
	c.json("GET", "/Startup/User", nil, 200, &first)
	if first["Name"] != "MyJellyfinUser" {
		t.Fatalf("%v", first)
	}
	c.json("POST", "/Startup/Configuration", map[string]string{"UICulture": "en-US", "MetadataCountryCode": "US", "PreferredMetadataLanguage": "en"}, 204, nil)
	c.json("GET", "/Localization/Cultures", nil, 200, nil)
	c.json("GET", "/Localization/ParentalRatings", nil, 200, nil)
	c.json("POST", "/Startup/User", map[string]string{"Name": "admin", "Password": "pw"}, 204, nil)
	c.json("POST", "/Startup/RemoteAccess", map[string]bool{"EnableRemoteAccess": true}, 204, nil)
	c.json("POST", "/Startup/Complete", nil, 204, nil)
	// Wizard endpoints now need an admin.
	c.json("GET", "/Startup/Configuration", nil, 401, nil)

	var public []map[string]any
	c.json("GET", "/Users/Public", nil, 200, &public)

	// Sign in.
	var bad map[string]any
	code, _, _ := c.do("POST", "/Users/AuthenticateByName", map[string]string{"Username": "admin", "Pw": "nope"})
	if code != 401 {
		t.Fatalf("bad password: %d %v", code, bad)
	}
	var auth struct {
		AccessToken string
		ServerId    string
		User        jf.UserDto
		SessionInfo map[string]any
	}
	c.json("POST", "/Users/AuthenticateByName", map[string]string{"Username": "admin", "Pw": "pw"}, 200, &auth)
	if auth.AccessToken == "" || !auth.User.Policy.IsAdministrator || auth.SessionInfo["DeviceId"] != "dev-1" {
		t.Fatalf("%+v", auth)
	}
	c.token = auth.AccessToken

	var me jf.UserDto
	c.json("GET", "/Users/Me", nil, 200, &me)
	if me.Name != "admin" || !me.HasPassword {
		t.Fatalf("%+v", me)
	}
	// Jellyfin 12 requires the modern query key by default.
	anon := &client{t: t, base: c.base}
	anon.json("GET", "/Users/Me?ApiKey="+auth.AccessToken, nil, 200, nil)
	anon.json("GET", "/Users/Me?api_key="+auth.AccessToken, nil, 401, nil)
	anon.json("GET", "/Users/Me", nil, 401, nil)
	anon.json("GET", "/emby/System/Info/Public", nil, 200, nil)

	var info map[string]any
	c.json("GET", "/System/Info", nil, 200, &info)
	c.json("GET", "/System/Configuration", nil, 200, nil)
	c.json("GET", "/System/Configuration/encoding", nil, 200, nil)
	var netcfg map[string]any
	c.json("GET", "/System/Configuration/network", nil, 200, &netcfg)
	if netcfg["EnableRemoteAccess"] != true {
		t.Fatalf("%v", netcfg)
	}
	c.json("GET", "/System/Configuration/nope", nil, 404, nil)
	c.json("GET", "/Branding/Configuration", nil, 200, nil)
	c.json("GET", "/Plugins", nil, 200, nil)
	c.json("GET", "/ScheduledTasks", nil, 200, nil)
	c.json("GET", "/System/ActivityLog/Entries?limit=5", nil, 200, nil)
	for _, name := range []string{"Zulu", "Alpha"} {
		if err := jf.LogActivity(jf.ActivityEntry{Name: name, Type: "DashboardTest", UserID: auth.User.ID, Severity: "Warning"}); err != nil {
			t.Fatal(err)
		}
	}
	var logs struct {
		Items            []jf.ActivityLogEntry
		TotalRecordCount int
	}
	c.json("GET", "/System/ActivityLog/Entries?type=Dashboard&username=admin&severity=Warning&sortBy=Name&limit=1", nil, 200, &logs)
	if logs.TotalRecordCount != 2 || len(logs.Items) != 1 || logs.Items[0].Name != "Alpha" {
		t.Fatalf("activity page: %+v", logs)
	}
	c.json("GET", "/GetUtcTime", nil, 200, nil)

	// Sessions and capabilities.
	c.json("POST", "/Sessions/Capabilities/Full", map[string]any{"PlayableMediaTypes": []string{"Audio", "Video"}, "SupportsMediaControl": true}, 204, nil)
	var sessions []map[string]any
	c.json("GET", "/Sessions", nil, 200, &sessions)
	if len(sessions) != 1 || sessions[0]["UserName"] != "admin" {
		t.Fatalf("%v", sessions)
	}

	// Display preferences round trip.
	c.json("POST", "/DisplayPreferences/usersettings?client=emby", map[string]any{"CustomPrefs": map[string]string{
		"homesection0": "resume", "skipForwardLength": "15000", "foo": "bar"}, "SortOrder": "Descending"}, 204, nil)
	var dp map[string]any
	c.json("GET", "/DisplayPreferences/usersettings?client=emby", nil, 200, &dp)
	prefs := dp["CustomPrefs"].(map[string]any)
	if prefs["homesection0"] != "resume" || prefs["skipForwardLength"] != "15000" || prefs["foo"] != "bar" || dp["SortOrder"] != "Descending" {
		t.Fatalf("%v", dp)
	}

	// Users.
	var nu jf.UserDto
	c.json("POST", "/Users/New", map[string]string{"Name": "kid", "Password": "k"}, 200, &nu)
	pol := nu.Policy
	pol.EnableMediaPlayback = false
	c.json("POST", "/Users/"+nu.ID+"/Policy", pol, 204, nil)
	var users []jf.UserDto
	c.json("GET", "/Users", nil, 200, &users)
	if len(users) != 2 {
		t.Fatalf("%d users", len(users))
	}
	kid := &client{t: t, base: c.base, device: "dev-kid"}
	var kidAuth struct{ AccessToken string }
	kid.json("POST", "/Users/AuthenticateByName", map[string]string{"Username": "kid", "Pw": "k"}, 200, &kidAuth)
	kid.token = kidAuth.AccessToken
	kid.json("GET", "/System/Configuration/network", nil, 200, nil)
	kid.json("POST", "/System/Configuration", map[string]any{}, 403, nil)
	kid.json("GET", "/Users/"+auth.User.ID, nil, 200, nil)
	kid.json("GET", "/Devices", nil, 403, nil)

	// Environment over the media roots.
	var drives []map[string]string
	c.json("GET", "/Environment/Drives", nil, 200, &drives)
	if len(drives) != 1 || drives[0]["Path"] != mediaRoot {
		t.Fatalf("%v", drives)
	}
	var entries []map[string]string
	c.json("GET", "/Environment/DirectoryContents?includeDirectories=true&path="+mediaRoot, nil, 200, &entries)
	if len(entries) != 1 || entries[0]["Name"] != "Movies" || entries[0]["Type"] != "Directory" {
		t.Fatalf("%v", entries)
	}

	// Devices, API keys, Quick Connect.
	var devs map[string]any
	c.json("GET", "/Devices", nil, 200, &devs)
	c.json("POST", "/Auth/Keys?app=test", nil, 204, nil)
	var keys struct{ Items []map[string]any }
	c.json("GET", "/Auth/Keys", nil, 200, &keys)
	key := keys.Items[0]["AccessToken"].(string)
	anon.json("GET", "/System/Info?ApiKey="+key, nil, 200, nil)

	qc := &client{t: t, base: c.base, device: "dev-tv"}
	var qr struct{ Secret, Code string }
	qc.json("POST", "/QuickConnect/Initiate", nil, 200, &qr)
	c.json("POST", "/QuickConnect/Authorize?code="+qr.Code, nil, 200, nil)
	var qauth struct{ AccessToken string }
	qc.json("POST", "/Users/AuthenticateWithQuickConnect", map[string]string{"Secret": qr.Secret}, 200, &qauth)
	if qauth.AccessToken == "" {
		t.Fatal("quick connect token")
	}

	// WebSocket: ForceKeepAlive on connect, KeepAlive echo, Sessions push.
	u := strings.Replace(c.base, "http", "ws", 1) + "/socket?ApiKey=" + c.token + "&deviceId=dev-1"
	ws, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	read := func() map[string]any {
		_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, data, err := ws.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		return m
	}
	if m := read(); m["MessageType"] != "ForceKeepAlive" || m["Data"] != float64(60) {
		t.Fatalf("%v", m)
	}
	_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"MessageType":"KeepAlive"}`))
	if m := read(); m["MessageType"] != "KeepAlive" {
		t.Fatalf("%v", m)
	}
	_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"MessageType":"SessionsStart","Data":"0,1500"}`))
	if m := read(); m["MessageType"] != "Sessions" {
		t.Fatalf("%v", m)
	}
	// Remote control reaches the socket.
	c.json("POST", "/Sessions/"+auth.SessionInfo["Id"].(string)+"/Message", map[string]string{"Text": "hi"}, 204, nil)
	for i := 0; i < 5; i++ {
		m := read()
		if m["MessageType"] == "GeneralCommand" {
			d := m["Data"].(map[string]any)
			if d["Name"] != "DisplayMessage" {
				t.Fatalf("%v", m)
			}
			break
		}
		if i == 4 {
			t.Fatal("no GeneralCommand")
		}
	}
	if err := jf.Publish(jf.Event{Type: "LibraryChanged", Data: map[string]any{"ItemsAdded": []string{}}, UserIDs: []string{auth.User.ID}}); err != nil {
		t.Fatal(err)
	}

	c.json("DELETE", "/Devices?id=", nil, 400, nil)
	c.json("DELETE", "/Devices?id=dev-kid&id=missing", nil, 400, nil)
	kid.json("GET", "/Users/Me", nil, 200, nil)
	c.json("DELETE", "/Devices?id=dev-kid&id=dev-tv", nil, 204, nil)
	kid.json("GET", "/Users/Me", nil, 401, nil)
	qc.token = qauth.AccessToken
	qc.json("GET", "/Users/Me", nil, 401, nil)
	// Logout revokes the token.
	c.json("POST", "/Sessions/Logout", nil, 204, nil)
	c.json("GET", "/Users/Me", nil, 401, nil)
}
