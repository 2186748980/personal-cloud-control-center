package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testStore(t *testing.T) (*Store, Config) {
	t.Helper()
	cfg := Config{
		Addr: "127.0.0.1:18090", DataDir: t.TempDir(),
		AdminUsername: "admin", AdminPassword: "test-password-placeholder",
		CollectorMode: "mock",
	}
	store, err := OpenStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, cfg
}

func TestTOTP(t *testing.T) {
	// RFC 6238 SHA-1 vector: secret "12345678901234567890", T=59 -> 287082.
	if !VerifyTOTP("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", "287082", time.Unix(59, 0)) {
		t.Fatal("RFC 6238 TOTP vector did not verify")
	}
	if VerifyTOTP("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", "000000", time.Unix(59, 0)) {
		t.Fatal("wrong TOTP code verified")
	}
	// +-1 step window: code for counter 1 also valid at T=89 (counter 2).
	if !VerifyTOTP("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", "287082", time.Unix(89, 0)) {
		t.Fatal("TOTP +-1 window did not verify")
	}
}

func TestConfirmTokenOnceAndReplay(t *testing.T) {
	store, _ := testStore(t)
	claims := ConfirmClaims{
		ActorID: "admin", OperationID: "op-test-1",
		Action: "docker.restart", TargetID: "vaultwarden",
		ParamsSHA256: "placeholder-digest", Audience: "pccc-agent",
	}
	token, err := store.IssueConfirmToken(claims)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.ConsumeConfirmToken(token, "docker.restart", "vaultwarden")
	if err != nil {
		t.Fatalf("first consume: %v", err)
	}
	if got.JTI == "" || got.Action != "docker.restart" {
		t.Fatalf("unexpected claims %+v", got)
	}
	if _, err := store.ConsumeConfirmToken(token, "docker.restart", "vaultwarden"); err == nil {
		t.Fatal("replayed confirmation token was accepted")
	}
	// Binding mismatch must not consume.
	claims.OperationID = "op-test-2"
	token2, err := store.IssueConfirmToken(claims)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConsumeConfirmToken(token2, "docker.stop", "vaultwarden"); err == nil {
		t.Fatal("confirmation token accepted a different action")
	}
	if _, err := store.ConsumeConfirmToken(token2, "docker.restart", "vaultwarden"); err != nil {
		t.Fatalf("consume after binding mismatch should still work: %v", err)
	}
	// Tampered signature rejected.
	if _, err := store.ConsumeConfirmToken(token2+"x", "docker.restart", "vaultwarden"); err == nil {
		t.Fatal("tampered confirmation token was accepted")
	}
}

func TestProjectionStripsSecrets(t *testing.T) {
	projected := ProjectDockerInspect(map[string]any{
		"Id":   "0123456789abcdef0123456789abcdef",
		"Name": "/vaultwarden",
		"State": map[string]any{
			"Status": "running",
			"Health": map[string]any{"Status": "healthy", "Log": []any{"secret-log"}},
		},
		"Config": map[string]any{
			"Image":  "vaultwarden/server:latest",
			"Env":    []any{"SECRET=do-not-leak"},
			"Cmd":    []any{"private-command"},
			"Labels": map[string]any{"private": "label-value", "com.docker.compose.project": "core"},
		},
		"Mounts": []any{map[string]any{"Type": "volume", "Source": "/private/source", "Destination": "/data", "RW": true}},
	})
	raw, err := json.Marshal(projected)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"do-not-leak", "private-command", "label-value", "/private/source", "secret-log"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("projection leaked %q: %s", secret, raw)
		}
	}
	for _, want := range []string{"vaultwarden", "healthy", "core", "/data"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("projection missing %q: %s", want, raw)
		}
	}
}

func TestAuditChain(t *testing.T) {
	store, _ := testStore(t)
	for i := 0; i < 3; i++ {
		if err := store.Audit("admin", "test.action", "target", "success", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	valid, count, head, err := store.VerifyAuditChain()
	if err != nil || !valid || count != 3 || head == "" {
		t.Fatalf("audit chain invalid: valid=%v count=%d head=%q err=%v", valid, count, head, err)
	}
	// Tampering with a historical row must break verification.
	if _, err := store.db.Exec(`UPDATE audit_log SET outcome='failure' WHERE seq=2`); err != nil {
		t.Fatal(err)
	}
	valid, _, _, err = store.VerifyAuditChain()
	if err != nil {
		t.Fatal(err)
	}
	if valid {
		t.Fatal("tampered audit chain still verifies")
	}
}

func doReq(handler http.Handler, method, path, body string, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestLoginSession(t *testing.T) {
	store, cfg := testStore(t)
	handler := NewServer(cfg, store, NewCollector(cfg)).Handler()
	xhr := map[string]string{"X-Requested-With": "XMLHttpRequest"}

	// Bootstrap status is public.
	if rec := doReq(handler, "GET", "/api/v1/bootstrap/status", "", nil, nil); rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), `"initialized":true`) {
		t.Fatalf("bootstrap: %d %s", rec.Code, rec.Body)
	}
	// Unauthenticated API access rejected.
	if rec := doReq(handler, "GET", "/api/v1/overview", "", nil, nil); rec.Code != 401 {
		t.Fatalf("unauth overview: %d", rec.Code)
	}
	// Cross-site write rejected by CSRF even before auth.
	rec := doReq(handler, "POST", "/api/v1/auth/login",
		`{"username":"admin","password":"test-password-placeholder"}`, nil,
		map[string]string{"Origin": "https://attacker.invalid"})
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "CSRF_REJECTED") {
		t.Fatalf("csrf: %d %s", rec.Code, rec.Body)
	}
	// Wrong password.
	rec = doReq(handler, "POST", "/api/v1/auth/login",
		`{"username":"admin","password":"wrong-placeholder"}`, nil, xhr)
	if rec.Code != 401 {
		t.Fatalf("wrong password: %d %s", rec.Code, rec.Body)
	}
	// Correct login sets HttpOnly SameSite=Lax cookie.
	rec = doReq(handler, "POST", "/api/v1/auth/login",
		`{"username":"admin","password":"test-password-placeholder"}`, nil, xhr)
	if rec.Code != 200 {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "pccc_session" {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie wrong: %+v", cookie)
	}
	// Authenticated reads.
	if rec := doReq(handler, "GET", "/api/v1/auth/me", "", cookie, nil); rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), `"username":"admin"`) {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
	rec = doReq(handler, "GET", "/api/v1/overview", "", cookie, nil)
	if rec.Code != 200 {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body)
	}
	var overview map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"health", "metrics", "anomalies", "level_grind", "apps", "tasks", "observed_at", "source", "freshness"} {
		if _, ok := overview[key]; !ok {
			t.Fatalf("overview missing %q: %s", key, rec.Body)
		}
	}
	if anomalies, _ := overview["anomalies"].([]any); len(anomalies) != 0 {
		t.Fatalf("mock anomalies must default empty, got %v", anomalies)
	}
	// Known iptables risk only in findings, never in overview.
	if strings.Contains(rec.Body.String(), "iptables") {
		t.Fatal("known risk leaked into overview")
	}
	rec = doReq(handler, "GET", "/api/v1/security/findings", "", cookie, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "iptables") {
		t.Fatalf("findings: %d %s", rec.Code, rec.Body)
	}
	// Write actions disabled in P0.
	for _, path := range []string{
		"/api/v1/docker/containers/vaultwarden/actions",
		"/api/v1/system/units/caddy/actions",
		"/api/v1/tasks/level-daily/runs",
		"/api/v1/confirmations",
	} {
		rec = doReq(handler, "POST", path, `{"action":"restart"}`, cookie, xhr)
		if rec.Code != 403 || !strings.Contains(rec.Body.String(), "CAPABILITY_DISABLED") {
			t.Fatalf("disabled action %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	// Dashboard preferences revision flow.
	rec = doReq(handler, "GET", "/api/v1/preferences/dashboard", "", cookie, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"revision":0`) {
		t.Fatalf("dashboard get: %d %s", rec.Code, rec.Body)
	}
	rec = doReq(handler, "PUT", "/api/v1/preferences/dashboard",
		`{"schema_version":1,"revision":0,"modules":["metrics","apps"]}`, cookie, xhr)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"revision":1`) {
		t.Fatalf("dashboard put: %d %s", rec.Code, rec.Body)
	}
	rec = doReq(handler, "PUT", "/api/v1/preferences/dashboard",
		`{"schema_version":1,"revision":0,"modules":["metrics"]}`, cookie, xhr)
	if rec.Code != 409 {
		t.Fatalf("dashboard stale revision: %d %s", rec.Code, rec.Body)
	}
	// Oversized body rejected with 413.
	big := `{"schema_version":1,"revision":1,"modules":["` + strings.Repeat("x", 70<<10) + `"]}`
	rec = doReq(handler, "PUT", "/api/v1/preferences/dashboard", big, cookie, xhr)
	if rec.Code != 413 {
		t.Fatalf("oversized body: %d %s", rec.Code, rec.Body)
	}
	// Logout revokes the session.
	if rec := doReq(handler, "POST", "/api/v1/auth/logout", `{}`, cookie, xhr); rec.Code != 200 {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body)
	}
	if rec := doReq(handler, "GET", "/api/v1/auth/me", "", cookie, nil); rec.Code != 401 {
		t.Fatalf("me after logout: %d", rec.Code)
	}
}

func TestLoginRequiresTOTPWhenConfigured(t *testing.T) {
	cfg := Config{
		Addr: "127.0.0.1:18090", DataDir: t.TempDir(),
		AdminUsername: "admin", AdminPassword: "test-password-placeholder",
		TOTPSecret: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", CollectorMode: "mock",
	}
	store, err := OpenStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	handler := NewServer(cfg, store, NewCollector(cfg)).Handler()
	xhr := map[string]string{"X-Requested-With": "XMLHttpRequest"}
	// Password step alone must not create a session when TOTP is set:
	// it returns totp_required plus a pending cookie (frontend two-step).
	rec := doReq(handler, "POST", "/api/v1/auth/login",
		`{"username":"admin","password":"test-password-placeholder"}`, nil, xhr)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"totp_required":true`) {
		t.Fatalf("login password step: %d %s", rec.Code, rec.Body)
	}
	var pending *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "pccc_session" && c.Value != "" {
			t.Fatal("session issued before TOTP verification")
		}
		if c.Name == "pccc_pending_totp" {
			pending = c
		}
	}
	if pending == nil || !pending.HttpOnly {
		t.Fatalf("pending totp cookie missing: %+v", pending)
	}
	// Wrong code rejected, challenge stays usable.
	rec = doReq(handler, "POST", "/api/v1/auth/totp/verify", `{"code":"000000"}`, pending, xhr)
	if rec.Code != 401 {
		t.Fatalf("totp verify wrong code: %d %s", rec.Code, rec.Body)
	}
	// Current TOTP code succeeds via the verify endpoint.
	secret := []byte("12345678901234567890")
	code := totpCode(secret, uint64(time.Now().Unix()/30))
	rec = doReq(handler, "POST", "/api/v1/auth/totp/verify", `{"code":"`+code+`"}`, pending, xhr)
	if rec.Code != 200 {
		t.Fatalf("totp verify: %d %s", rec.Code, rec.Body)
	}
	var session *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "pccc_session" && c.Value != "" {
			session = c
		}
	}
	if session == nil {
		t.Fatal("no session cookie after totp verify")
	}
	if rec := doReq(handler, "GET", "/api/v1/auth/me", "", session, nil); rec.Code != 200 {
		t.Fatalf("me after totp login: %d %s", rec.Code, rec.Body)
	}
	// Pending challenge is single-use.
	rec = doReq(handler, "POST", "/api/v1/auth/totp/verify", `{"code":"`+code+`"}`, pending, xhr)
	if rec.Code != 401 {
		t.Fatalf("pending totp replay: %d %s", rec.Code, rec.Body)
	}
	// Inline totp in the login request still works for API clients.
	rec = doReq(handler, "POST", "/api/v1/auth/login",
		`{"username":"admin","password":"test-password-placeholder","totp":"`+code+`"}`, nil, xhr)
	if rec.Code != 200 {
		t.Fatalf("login with inline totp: %d %s", rec.Code, rec.Body)
	}
}

func TestBootstrapSetup(t *testing.T) {
	cfg := Config{
		Addr: "127.0.0.1:18090", DataDir: t.TempDir(),
		AdminUsername: "admin", CollectorMode: "mock",
		SetupToken: "test-setup-token-placeholder",
	}
	store, err := OpenStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	handler := NewServer(cfg, store, NewCollector(cfg)).Handler()
	xhr := map[string]string{"X-Requested-With": "XMLHttpRequest"}

	// Wrong token rejected, no user created.
	rec := doReq(handler, "POST", "/api/v1/bootstrap/setup",
		`{"username":"admin","password":"setup-password-placeholder","token":"wrong"}`, nil, xhr)
	if rec.Code != 401 {
		t.Fatalf("wrong setup token: %d %s", rec.Code, rec.Body)
	}
	// Correct token creates admin and logs in.
	rec = doReq(handler, "POST", "/api/v1/bootstrap/setup",
		`{"username":"admin","password":"setup-password-placeholder","token":"test-setup-token-placeholder"}`, nil, xhr)
	if rec.Code != 200 {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "pccc_session" {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly {
		t.Fatalf("setup session cookie wrong: %+v", cookie)
	}
	if rec := doReq(handler, "GET", "/api/v1/auth/me", "", cookie, nil); rec.Code != 200 {
		t.Fatalf("me after setup: %d %s", rec.Code, rec.Body)
	}
	// Second setup refused once initialized.
	rec = doReq(handler, "POST", "/api/v1/bootstrap/setup",
		`{"username":"admin","password":"other-password-placeholder","token":"test-setup-token-placeholder"}`, nil, xhr)
	if rec.Code != 409 {
		t.Fatalf("second setup: %d %s", rec.Code, rec.Body)
	}
	// Login with the setup password works.
	rec = doReq(handler, "POST", "/api/v1/auth/login",
		`{"username":"admin","password":"setup-password-placeholder"}`, nil, xhr)
	if rec.Code != 200 {
		t.Fatalf("login after setup: %d %s", rec.Code, rec.Body)
	}
}
