package jf

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/cmd/devserver/devhost"
)

// startDB gives the package tests a real SQLite store with migrations.
func startDB(t *testing.T) {
	t.Helper()
	host, err := devhost.New(filepath.Join(t.TempDir(), "data"), nil)
	if err != nil {
		t.Fatal(err)
	}
	wasmserver.TestHost = host.Call
	t.Cleanup(func() { wasmserver.TestHost = nil })
	if err := OnStart(&wasmserver.HookContext{}); err != nil {
		t.Fatal(err)
	}
}

// Finding 7: failures are throttled per user name and per address before
// any hashing, unknown names included, and the delay grows exponentially
// and expires.
func TestLoginBackoff(t *testing.T) {
	startDB(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	loginNow = func() time.Time { return now }
	t.Cleanup(func() { loginNow = time.Now })
	u, err := CreateUser("alice")
	if err != nil {
		t.Fatal(err)
	}
	SetPassword(u, "right")
	if err := SaveUser(u); err != nil {
		t.Fatal(err)
	}
	cfg := ServerConfig()
	cfg.IsStartupWizardCompleted = true
	_ = SaveServerConfig(cfg)

	for i := 0; i < loginFreeFailures; i++ {
		if got, err := AuthenticateUser("alice", "wrong", "10.0.0.5", true); got != nil || err != nil {
			t.Fatalf("attempt %d: %v %v", i, got, err)
		}
	}
	// Blocked now, even with the right password (no hashing happens).
	if _, err := AuthenticateUser("alice", "right", "10.0.0.6", true); err == nil || !strings.Contains(err.Error(), "Too many") {
		t.Fatalf("not throttled: %v", err)
	}
	if d := loginBlocked("alice", "10.0.0.6"); d != time.Second {
		t.Fatalf("delay %v", d)
	}
	// Another failure after the wait doubles it.
	now = now.Add(2 * time.Second)
	_, _ = AuthenticateUser("alice", "wrong", "10.0.0.7", true)
	if d := loginBlocked("alice", "10.0.0.8"); d != 2*time.Second {
		t.Fatalf("delay %v", d)
	}
	// The state is in SQLite (survives a runtime restart).
	var row struct {
		Count int `json:"Count"`
	}
	if ok, _ := QueryOne(&row, `SELECT Count FROM _LoginFailures WHERE Key = 'user:alice'`); !ok || row.Count != loginFreeFailures+1 {
		t.Fatalf("row %+v", row)
	}
	// After the wait, the right password works and clears the counters.
	now = now.Add(3 * time.Second)
	if got, err := AuthenticateUser("alice", "right", "10.0.0.9", true); err != nil || got == nil {
		t.Fatalf("login %v %v", got, err)
	}
	if loginBlocked("alice", "10.0.0.9") != 0 {
		t.Fatal("not cleared")
	}
	// Unknown user names get the same throttle (no existence oracle).
	for i := 0; i < loginFreeFailures; i++ {
		_, _ = AuthenticateUser("nobody", "x", "10.1.0.1", true)
	}
	if _, err := AuthenticateUser("nobody", "x", "10.1.0.2", true); err == nil || !strings.Contains(err.Error(), "Too many") {
		t.Fatalf("unknown user not throttled: %v", err)
	}
	// Per-address: one address guessing many names is throttled too.
	for i := 0; i < loginFreeFailures; i++ {
		_, _ = AuthenticateUser("guess"+string(rune('a'+i)), "x", "10.2.0.1", true)
	}
	if _, err := AuthenticateUser("alice", "right", "10.2.0.1", true); err == nil {
		t.Fatal("address not throttled")
	}
	if loginDelay(100) != loginMaxDelay {
		t.Fatal("cap")
	}
}

// Finding 8: lockout never disables the last enabled administrator, but
// still disables other accounts.
func TestLockoutSparesLastAdmin(t *testing.T) {
	startDB(t)
	cfg := ServerConfig()
	cfg.IsStartupWizardCompleted = true
	_ = SaveServerConfig(cfg)
	admin, _ := GetUserByName("MyJellyfinUser")
	SetPassword(admin, "pw")
	admin.Policy.LoginAttemptsBeforeLockout = 2
	_ = SaveUser(admin)
	kid, _ := CreateUser("kid")
	SetPassword(kid, "k")
	kid.Policy.LoginAttemptsBeforeLockout = 2
	_ = SaveUser(kid)
	for i := 0; i < 3; i++ {
		_, _ = AuthenticateUser("MyJellyfinUser", "bad", "10.0.0."+string(rune('1'+i)), true)
		_, _ = AuthenticateUser("kid", "bad", "10.0.1."+string(rune('1'+i)), true)
	}
	a, _ := GetUser(admin.ID)
	k, _ := GetUser(kid.ID)
	if a.IsDisabled() || !k.IsDisabled() {
		t.Fatalf("admin disabled %v, kid disabled %v", a.IsDisabled(), k.IsDisabled())
	}
	// With a second enabled admin, the first one can be locked out.
	b, _ := CreateUser("admin2")
	b.Policy.IsAdministrator = true
	_ = SaveUser(b)
	if isLastEnabledAdmin(a) {
		t.Fatal("two admins")
	}
	// Owner recovery re-enables and resets the password.
	pw := "new"
	if err := RecoverUser(k, &pw); err != nil {
		t.Fatal(err)
	}
	if got, err := AuthenticateUser("kid", "new", "10.9.9.9", true); err != nil || got == nil {
		t.Fatalf("recovered login %v %v", got, err)
	}
}

// Finding 1: a password-less account cannot sign in before the wizard is
// complete.
func TestNoPasswordlessLoginDuringSetup(t *testing.T) {
	startDB(t)
	if got, _ := AuthenticateUser("MyJellyfinUser", "", "192.168.1.9", true); got != nil {
		t.Fatal("signed in during setup")
	}
	cfg := ServerConfig()
	cfg.IsStartupWizardCompleted = true
	_ = SaveServerConfig(cfg)
	if got, err := AuthenticateUser("MyJellyfinUser", "", "192.168.1.9", true); err != nil || got == nil {
		t.Fatalf("password-less after setup (upstream behavior): %v %v", got, err)
	}
}

// Finding 10: a policy without a handler is denied.
func TestCheckPolicyDefaultDeny(t *testing.T) {
	startDB(t)
	u, _ := CreateUser("bob")
	c := &Ctx{Req: &wasmserver.Request{RemoteAddr: "127.0.0.1:1"}, Host: &wasmserver.Context{Public: true}, Auth: &AuthInfo{UserID: u.ID}}
	if err := checkPolicy(c, Authenticated); err != nil {
		t.Fatalf("authenticated: %v", err)
	}
	if err := checkPolicy(c, Policy(999)); err == nil {
		t.Fatal("unknown policy allowed")
	}
	if err := checkPolicy(c, Elevated); err == nil {
		t.Fatal("elevated allowed")
	}
}

// Finding 12: the owner loopback port (no address, not public) is local;
// a public request without an address is not.
func TestCtxIsLocal(t *testing.T) {
	startDB(t)
	owner := &Ctx{Req: &wasmserver.Request{}, Host: &wasmserver.Context{Public: false}}
	public := &Ctx{Req: &wasmserver.Request{}, Host: &wasmserver.Context{Public: true}}
	lan := &Ctx{Req: &wasmserver.Request{RemoteAddr: "192.168.0.4:5"}, Host: &wasmserver.Context{Public: true}}
	if !owner.IsLocal() || public.IsLocal() || !lan.IsLocal() || IsLocalAddress("") {
		t.Fatalf("owner %v public %v lan %v", owner.IsLocal(), public.IsLocal(), lan.IsLocal())
	}
	if owner.RemoteIP() != "127.0.0.1" || public.RemoteIP() != "" {
		t.Fatal("RemoteIP")
	}
}

// Finding 13: a code collision retries instead of replacing another
// device's pending request, and one address may hold only a few requests.
func TestQuickConnectCollisionAndLimit(t *testing.T) {
	startDB(t)
	cfg := ServerConfig()
	cfg.QuickConnectAvailable = true
	_ = SaveServerConfig(cfg)
	codes := []string{"111111", "111111", "222222"}
	old := quickConnectCode
	quickConnectCode = func() string { c := codes[0]; codes = codes[1:]; return c }
	a := &AuthInfo{DeviceID: "d1", Device: "TV", Client: "c", Version: "1"}
	r1, err := QuickConnectInitiate(a, "10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	r2, err := QuickConnectInitiate(&AuthInfo{DeviceID: "d2", Device: "TV2", Client: "c", Version: "1"}, "10.0.0.2")
	if err != nil {
		t.Fatal(err)
	}
	quickConnectCode = old
	if r1.Code != "111111" || r2.Code != "222222" {
		t.Fatalf("%s %s", r1.Code, r2.Code)
	}
	if st, err := QuickConnectStatus(r1.Secret); err != nil || st.DeviceID != "d1" {
		t.Fatalf("first request replaced: %+v %v", st, err)
	}
	for i := 1; i < quickConnectPerIP; i++ {
		if _, err := QuickConnectInitiate(a, "10.0.0.1"); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	var he *HTTPError
	if _, err := QuickConnectInitiate(a, "10.0.0.1"); !errors.As(err, &he) || he.Status != 429 {
		t.Fatalf("limit: %v", err)
	}
	if _, err := QuickConnectInitiate(a, "10.0.0.3"); err != nil {
		t.Fatalf("other address: %v", err)
	}
}

// Finding 15: internal errors do not leak.
func TestErrorResponseGeneric(t *testing.T) {
	r := errorResponse(errors.New("sqlite: no such table _Secret at /Users/x/data.db"))
	if r.Status != 500 || *r.Body != "Error processing request." {
		t.Fatalf("%d %q", r.Status, *r.Body)
	}
	r = errorResponse(&wasmserver.Error{Code: "NotFound", Message: "/Users/x/Movies/a.mkv: no such file"})
	if r.Status != 404 || strings.Contains(*r.Body, "/Users") {
		t.Fatalf("%d %q", r.Status, *r.Body)
	}
	r = errorResponse(&HTTPError{Status: 503, Message: "host: ffmpeg at /opt/x failed"})
	if r.Status != 503 || strings.Contains(*r.Body, "ffmpeg") {
		t.Fatalf("%d %q", r.Status, *r.Body)
	}
	r = errorResponse(BadRequest("Password must not be empty"))
	if r.Status != 400 || *r.Body != "Password must not be empty" {
		t.Fatalf("%d %q", r.Status, *r.Body)
	}
}

// Finding 6: ShouldAllowServerAccess (EnableRemoteAccess and
// RemoteIPFilter allow/block lists).
func TestShouldAllowServerAccess(t *testing.T) {
	startDB(t)
	set := func(v map[string]any) {
		var nc map[string]any
		_ = NamedConfig("network", &nc)
		for k, x := range v {
			nc[k] = x
		}
		if err := SaveNamedConfig("network", nc); err != nil {
			t.Fatal(err)
		}
	}
	if !ShouldAllowServerAccess("8.8.8.8:1") || !ShouldAllowServerAccess("192.168.1.2:1") {
		t.Fatal("defaults")
	}
	set(map[string]any{"EnableRemoteAccess": false})
	if ShouldAllowServerAccess("8.8.8.8:1") || !ShouldAllowServerAccess("192.168.1.2:1") || !ShouldAllowServerAccess("127.0.0.1:1") {
		t.Fatal("remote disabled")
	}
	set(map[string]any{"EnableRemoteAccess": true, "RemoteIPFilter": []string{"1.2.3.0/24", "9.9.9.9"}})
	if !ShouldAllowServerAccess("1.2.3.4:1") || !ShouldAllowServerAccess("9.9.9.9:1") || ShouldAllowServerAccess("8.8.8.8:1") {
		t.Fatal("allow list")
	}
	set(map[string]any{"IsRemoteIPFilterBlacklist": true})
	if ShouldAllowServerAccess("1.2.3.4:1") || !ShouldAllowServerAccess("8.8.8.8:1") || !ShouldAllowServerAccess("192.168.1.2:1") {
		t.Fatal("block list")
	}
}

func TestIsolatedReadNetworkPolicy(t *testing.T) {
	startDB(t)
	req := &wasmserver.Request{Method: "GET", Path: "/Items/1/Images/Primary", RemoteAddr: "203.0.113.4:9000"}
	ctx := &wasmserver.Context{Public: true, Isolated: true}
	if !ShouldAllowServerAccess(req.RemoteAddr) {
		t.Fatal("expected remote access by default")
	}
	// Simulate a save in another runtime without invalidating this cache.
	if err := writeConfigRow("named:network", `{"EnableRemoteAccess":false}`); err != nil {
		t.Fatal(err)
	}
	if r, err := Handle(req, ctx); err != nil || r.Status != 503 {
		t.Fatalf("stale policy: %+v %v", r, err)
	}
	if err := writeConfigRow("named:network", `{"EnableRemoteAccess":true}`); err != nil {
		t.Fatal(err)
	}
	if r, err := Handle(req, ctx); err != nil || r.Status != 404 {
		t.Fatalf("policy not refreshed: %+v %v", r, err)
	}
}

func TestLegacyAuthorizationMigration(t *testing.T) {
	startDB(t)
	if ServerConfig().EnableLegacyAuthorization {
		t.Fatal("legacy auth enabled by default")
	}
	if err := writeConfigRow("system", `{"EnableLegacyAuthorization":true,"ServerName":"existing"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := Exec("DELETE FROM _migrations WHERE name='1200_disable_legacy_authorization'"); err != nil {
		t.Fatal(err)
	}
	restart := func() *ServerConfiguration {
		if err := OnStart(&wasmserver.HookContext{}); err != nil {
			t.Fatal(err)
		}
		return ServerConfig()
	}
	cfg := restart()
	if cfg.EnableLegacyAuthorization || cfg.ServerName != "existing" {
		t.Fatal("migration did not preserve server settings or disable legacy auth")
	}
	cfg.EnableLegacyAuthorization = true
	if err := SaveServerConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if !restart().EnableLegacyAuthorization {
		t.Fatal("migration overrode later administrator choice")
	}
}

func TestRevokeDeviceOnPolicyChange(t *testing.T) {
	startDB(t)
	user, err := CreateUser("limited")
	if err != nil {
		t.Fatal(err)
	}
	device, err := CreateDevice(user.ID, "Web", "12.4.0", "Browser", "blocked")
	if err != nil {
		t.Fatal(err)
	}
	pol := user.Policy
	pol.EnableAllDevices = false
	pol.EnabledDevices = []string{"allowed"}
	if err := UpdateUserPolicy(user, pol); err != nil {
		t.Fatal(err)
	}
	if d, err := DeviceByToken(device.AccessToken); err != nil || d != nil {
		t.Fatalf("device still authorized: %v %v", d != nil, err)
	}
}
