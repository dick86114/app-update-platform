package publish

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/admin"
	"github.com/dick86114/app-update-platform/server/internal/config"
)

const (
	testAdminToken  = "test-admin-token-0123456789abcdef"
	testAdminToken2 = "test-admin-token-fedcba9876543210"
)

func adminEnv(t *testing.T, mutate func(*config.Config)) *testEnv {
	t.Helper()
	return newTestEnv(t, func(c *config.Config) {
		c.AdminTokenSHA256 = admin.HashToken(testAdminToken)
		if c.AdminStaticDir == "" {
			c.AdminStaticDir = filepath.Join(t.TempDir(), "admin-dist")
		}
		if mutate != nil {
			mutate(c)
		}
	})
}

type httpResult struct {
	status  int
	header  http.Header
	body    []byte
	cookies []*http.Cookie
}

func doReq(t *testing.T, method, url string, body io.Reader, headers map[string]string, cookies []*http.Cookie, follow bool) httpResult {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	client := http.DefaultClient
	if !follow {
		client = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}}
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return httpResult{status: resp.StatusCode, header: resp.Header, body: data, cookies: resp.Cookies()}
}

func (e *testEnv) apiReq(t *testing.T, method, path string, body io.Reader, contentType string, cookies []*http.Cookie, headers map[string]string) httpResult {
	t.Helper()
	hs := map[string]string{}
	for k, v := range headers {
		hs[k] = v
	}
	if contentType != "" {
		hs["Content-Type"] = contentType
	}
	return doReq(t, method, e.server.URL+path, body, hs, cookies, true)
}

func (e *testEnv) apiJSON(t *testing.T, method, path string, body any, cookies []*http.Cookie) httpResult {
	t.Helper()
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(data)
	}
	ct := ""
	if body != nil {
		ct = "application/json"
	}
	return e.apiReq(t, method, path, r, ct, cookies, nil)
}

func (e *testEnv) loginAdmin(t *testing.T, token string, headers map[string]string) (httpResult, *http.Cookie) {
	t.Helper()
	data, err := json.Marshal(map[string]string{"token": token})
	if err != nil {
		t.Fatal(err)
	}
	res := e.apiReq(t, http.MethodPost, "/api/v1/admin/login", bytes.NewReader(data), "application/json", nil, headers)
	var cookie *http.Cookie
	for _, c := range res.cookies {
		if c.Name == admin.SessionCookieName {
			cookie = c
		}
	}
	return res, cookie
}

func (e *testEnv) mustLogin(t *testing.T) *http.Cookie {
	t.Helper()
	res, cookie := e.loginAdmin(t, testAdminToken, nil)
	if res.status != http.StatusOK || cookie == nil {
		t.Fatalf("login status=%d body=%s cookie=%v", res.status, res.body, cookie)
	}
	return cookie
}

type adminMultipartOpts struct {
	fields     map[string]string
	fileField  string
	fileName   string
	fileData   []byte
	omitFile   bool
	extraParts []testFilePart
	order      []string // optional field order
}

func (e *testEnv) adminMultipart(t *testing.T, path string, cookie *http.Cookie, opts adminMultipartOpts) httpResult {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	written := map[string]bool{}
	writeFile := func() {
		if opts.omitFile || opts.fileField == "-" {
			return
		}
		field := opts.fileField
		if field == "" {
			field = "file"
		}
		fw, err := mw.CreateFormFile(field, opts.fileName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(opts.fileData); err != nil {
			t.Fatal(err)
		}
	}
	if opts.order != nil {
		for _, k := range opts.order {
			if k == "file" {
				writeFile()
				written["file"] = true
				continue
			}
			v, ok := opts.fields[k]
			if !ok {
				continue
			}
			fw, err := mw.CreateFormField(k)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fw.Write([]byte(v)); err != nil {
				t.Fatal(err)
			}
			written[k] = true
		}
	}
	if !written["file"] {
		writeFile()
	}
	for k, v := range opts.fields {
		if written[k] {
			continue
		}
		fw, err := mw.CreateFormField(k)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range opts.extraParts {
		field := f.field
		if field == "" {
			field = "extra"
		}
		fw, err := mw.CreateFormFile(field, f.filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(f.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return e.apiReq(t, http.MethodPost, path, &buf, mw.FormDataContentType(), []*http.Cookie{cookie}, nil)
}

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: uint8(x % 256), B: uint8(y % 256), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestAdminNotConfigured(t *testing.T) {
	env := newTestEnv(t, nil) // no admin token configured

	// All admin API endpoints return 503 admin_not_configured.
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/admin/login", `{"token":"x"}`},
		{http.MethodPost, "/api/v1/admin/logout", ""},
		{http.MethodGet, "/api/v1/admin/session", ""},
		{http.MethodGet, "/api/v1/admin/products", ""},
		{http.MethodGet, "/api/v1/admin/products/mytoken/releases", ""},
		{http.MethodPut, "/api/v1/admin/products/mytoken/profile", `{"name":"X"}`},
		{http.MethodPost, "/api/v1/admin/products/mytoken/icon", ""},
		{http.MethodDelete, "/api/v1/admin/products/mytoken/icon", ""},
		{http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/1.0.0", `{}`},
		{http.MethodPost, "/api/v1/admin/products/mytoken/rollback", `{}`},
		{http.MethodPost, "/api/v1/admin/products/mytoken/publish", ""},
		{http.MethodPost, "/api/v1/admin/products", `{"product":"newapp"}`},
		{http.MethodPost, "/api/v1/admin/products/mytoken/token/rotate", ""},
		{http.MethodGet, "/api/v1/admin/products/mytoken/retention", ""},
		{http.MethodPut, "/api/v1/admin/products/mytoken/retention", `{}`},
		{http.MethodGet, "/api/v1/admin/products/mytoken/storage", ""},
		{http.MethodPost, "/api/v1/admin/products/mytoken/cleanup", `{}`},
		{http.MethodPost, "/api/v1/admin/products/mytoken/sweep", `{}`},
		{http.MethodDelete, "/api/v1/admin/products/mytoken/releases/mac/1.0.0", ""},
		{http.MethodGet, "/api/v1/admin/unknown", ""},
	} {
		res := env.apiReq(t, tc.method, tc.path, strings.NewReader(tc.body), "application/json", nil, nil)
		expectError(t, res.status, res.body, http.StatusServiceUnavailable, "admin_not_configured")
	}

	// /admin returns a friendly installation hint page (no filesystem paths).
	for _, p := range []string{"/admin", "/admin/", "/admin/assets/app.js"} {
		res := env.apiReq(t, http.MethodGet, p, nil, "", nil, nil)
		if res.status != http.StatusServiceUnavailable {
			t.Errorf("GET %s status = %d, want 503", p, res.status)
		}
		if !strings.HasPrefix(res.header.Get("Content-Type"), "text/html") {
			t.Errorf("GET %s Content-Type = %q", p, res.header.Get("Content-Type"))
		}
		body := string(res.body)
		if !strings.Contains(body, "管理后台尚未启用") {
			t.Errorf("GET %s hint page missing message", p)
		}
		if strings.Contains(body, env.cfg.AdminStaticDir) || strings.Contains(body, env.cfg.DataDir) {
			t.Errorf("GET %s hint page leaked a filesystem path", p)
		}
	}

	// Existing publish/health/static paths are unaffected.
	status, _, body := env.get("/api/v1/health")
	if status != 200 || !strings.Contains(string(body), `"status":"ok"`) {
		t.Errorf("health status=%d body=%s", status, body)
	}
	data := []byte("publish payload")
	m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", data))
	if status, _, body := publishFiles(t, env, testTokenMyToken, m, data); status != 201 {
		t.Fatalf("publish while admin unconfigured status=%d body=%s", status, body)
	}
	if status, _, _ := env.get("/p/mytoken/"); status != 200 {
		t.Errorf("landing status = %d", status)
	}
}

func TestAdminLoginSessionLogout(t *testing.T) {
	env := adminEnv(t, nil) // BaseURL is https => Secure cookie
	fixedNow := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return fixedNow }
	env.handler.sessions = admin.NewSessionStoreWithClock(clock)
	env.handler.limiter = admin.NewLoginLimiterWithClock(clock)

	// Wrong token.
	res, cookie := env.loginAdmin(t, "wrong-token", nil)
	expectError(t, res.status, res.body, http.StatusUnauthorized, "invalid_token")
	if cookie != nil || res.header.Get("Set-Cookie") != "" {
		t.Error("failed login must not set a session cookie")
	}

	// Empty token.
	res, _ = env.loginAdmin(t, "", nil)
	expectError(t, res.status, res.body, http.StatusUnauthorized, "invalid_token")

	// Malformed / wrong content type.
	res = env.apiReq(t, http.MethodPost, "/api/v1/admin/login", strings.NewReader("{bad"), "application/json", nil, nil)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_request")
	res = env.apiReq(t, http.MethodPost, "/api/v1/admin/login", strings.NewReader(`{"token":"x"}`), "text/plain", nil, nil)
	expectError(t, res.status, res.body, http.StatusUnsupportedMediaType, "unsupported_media_type")
	res = env.apiReq(t, http.MethodGet, "/api/v1/admin/login", nil, "", nil, nil)
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
	if allow := res.header.Get("Allow"); allow != "POST" {
		t.Errorf("login Allow = %q", allow)
	}

	// Correct login sets a hardened cookie.
	res, cookie = env.loginAdmin(t, testAdminToken, nil)
	if res.status != http.StatusOK {
		t.Fatalf("login status=%d body=%s", res.status, res.body)
	}
	var okResp map[string]bool
	if err := json.Unmarshal(res.body, &okResp); err != nil || !okResp["ok"] {
		t.Errorf("login body = %s", res.body)
	}
	if cookie == nil {
		t.Fatal("login did not set dist_admin_session cookie")
	}
	if len(cookie.Value) != 64 {
		t.Errorf("session value length = %d, want 64", len(cookie.Value))
	}
	for _, r := range cookie.Value {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			t.Fatalf("session value is not hex: %q", cookie.Value)
		}
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.MaxAge != 43200 || !cookie.Secure {
		t.Errorf("cookie attributes = %+v", cookie)
	}
	rawCookie := res.header.Get("Set-Cookie")
	for _, want := range []string{"HttpOnly", "SameSite=Strict", "Path=/", "Max-Age=43200", "Secure"} {
		if !strings.Contains(rawCookie, want) {
			t.Errorf("Set-Cookie %q missing %q", rawCookie, want)
		}
	}

	// Session endpoint with cookie.
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/session", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("session status=%d body=%s", res.status, res.body)
	}
	var sr sessionResponse
	if err := json.Unmarshal(res.body, &sr); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	if !sr.Authenticated {
		t.Error("authenticated = false")
	}
	wantExp := fixedNow.Add(admin.SessionTTL).UTC().Format(time.RFC3339)
	if sr.ExpiresAt != wantExp {
		t.Errorf("expiresAt = %q, want %q", sr.ExpiresAt, wantExp)
	}

	// Session endpoint without/invalid cookie is 401.
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/session", nil, nil)
	expectError(t, res.status, res.body, http.StatusUnauthorized, "unauthorized")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/session", nil, []*http.Cookie{{Name: admin.SessionCookieName, Value: "bogus"}})
	expectError(t, res.status, res.body, http.StatusUnauthorized, "unauthorized")

	// Protected endpoint requires auth.
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products", nil, nil)
	expectError(t, res.status, res.body, http.StatusUnauthorized, "unauthorized")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("products with session status=%d body=%s", res.status, res.body)
	}

	// Bearer admin token works for scripts and on /session, but product
	// publish tokens do not.
	res = env.apiReq(t, http.MethodGet, "/api/v1/admin/products", nil, "", nil, map[string]string{"Authorization": "Bearer " + testAdminToken})
	if res.status != 200 {
		t.Errorf("products with admin bearer status=%d body=%s", res.status, res.body)
	}
	res = env.apiReq(t, http.MethodGet, "/api/v1/admin/session", nil, "", nil, map[string]string{"Authorization": "Bearer " + testAdminToken})
	if res.status != 200 {
		t.Errorf("session with admin bearer status=%d body=%s", res.status, res.body)
	}
	var bearerSession sessionResponse
	if err := json.Unmarshal(res.body, &bearerSession); err != nil || !bearerSession.Authenticated || bearerSession.ExpiresAt != wantExp {
		t.Errorf("bearer session = %+v err=%v", bearerSession, err)
	}
	res = env.apiReq(t, http.MethodGet, "/api/v1/admin/products", nil, "", nil, map[string]string{"Authorization": "Bearer " + testTokenMyToken})
	expectError(t, res.status, res.body, http.StatusUnauthorized, "unauthorized")
	res = env.apiReq(t, http.MethodGet, "/api/v1/admin/products", nil, "", nil, map[string]string{"Authorization": "Bearer " + testAdminToken2})
	expectError(t, res.status, res.body, http.StatusUnauthorized, "unauthorized")
	// Invalid cookie plus valid bearer still authenticates.
	res = env.apiReq(t, http.MethodGet, "/api/v1/admin/products", nil, "", []*http.Cookie{{Name: admin.SessionCookieName, Value: "expired"}}, map[string]string{"Authorization": "Bearer " + testAdminToken})
	if res.status != 200 {
		t.Errorf("bearer with stale cookie status=%d", res.status)
	}

	// Logout clears the session and expires the cookie.
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/logout", nil, []*http.Cookie{cookie})
	if res.status != http.StatusNoContent || len(res.body) != 0 {
		t.Fatalf("logout status=%d len=%d", res.status, len(res.body))
	}
	logoutCookie := res.header.Get("Set-Cookie")
	if !strings.Contains(logoutCookie, admin.SessionCookieName+"=;") || !strings.Contains(logoutCookie, "Max-Age=0") || !strings.Contains(logoutCookie, "HttpOnly") {
		t.Errorf("logout Set-Cookie = %q", logoutCookie)
	}
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/session", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusUnauthorized, "unauthorized")
	// Logout is idempotent.
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/logout", nil, nil)
	if res.status != http.StatusNoContent {
		t.Errorf("second logout status=%d", res.status)
	}

	// Expired sessions are rejected (12h TTL).
	cookie2 := env.mustLogin(t)
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/session", nil, []*http.Cookie{cookie2})
	if res.status != 200 {
		t.Fatalf("fresh session status=%d", res.status)
	}
	fixedNow = fixedNow.Add(admin.SessionTTL + time.Second)
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/session", nil, []*http.Cookie{cookie2})
	expectError(t, res.status, res.body, http.StatusUnauthorized, "unauthorized")

	// Logs never contain the admin token or session tokens.
	logs := env.logs.String()
	for _, secret := range []string{testAdminToken, cookie.Value, cookie2.Value} {
		if strings.Contains(logs, secret) {
			t.Error("logs contain an admin token or session token")
		}
	}
}

func TestAdminCookieSecureFlagAndForwardedProto(t *testing.T) {
	plain := adminEnv(t, func(c *config.Config) { c.BaseURL = "http://127.0.0.1:8081" })

	// Plain HTTP without proxy header: no Secure attribute.
	res, cookie := plain.loginAdmin(t, testAdminToken, nil)
	if res.status != 200 || cookie == nil {
		t.Fatalf("login status=%d body=%s", res.status, res.body)
	}
	if cookie.Secure {
		t.Error("cookie must not be Secure over plain http")
	}
	if strings.Contains(res.header.Get("Set-Cookie"), "Secure") {
		t.Errorf("Set-Cookie unexpectedly has Secure: %q", res.header.Get("Set-Cookie"))
	}

	// X-Forwarded-Proto: https from OpenResty marks the cookie Secure.
	res, cookie = plain.loginAdmin(t, testAdminToken, map[string]string{"X-Forwarded-Proto": "https"})
	if res.status != 200 || cookie == nil {
		t.Fatalf("login XFP status=%d", res.status)
	}
	if !cookie.Secure || !strings.Contains(res.header.Get("Set-Cookie"), "Secure") {
		t.Error("cookie should be Secure when X-Forwarded-Proto is https")
	}
}

func TestAdminLoginRateLimit(t *testing.T) {
	env := adminEnv(t, nil)
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	env.handler.limiter = admin.NewLoginLimiterWithClock(func() time.Time { return now })
	env.handler.sessions = admin.NewSessionStoreWithClock(func() time.Time { return now })

	ipA := map[string]string{"X-Real-IP": "203.0.113.10"}
	for i := 0; i < admin.MaxLoginFailures; i++ {
		res, _ := env.loginAdmin(t, "wrong", ipA)
		expectError(t, res.status, res.body, http.StatusUnauthorized, "invalid_token")
	}
	// Even the correct token is rejected with 429 while blocked.
	res, _ := env.loginAdmin(t, testAdminToken, ipA)
	expectError(t, res.status, res.body, http.StatusTooManyRequests, "rate_limited")
	if ra := res.header.Get("Retry-After"); ra == "" || ra == "0" {
		t.Errorf("Retry-After = %q", ra)
	}

	// Another IP is unaffected.
	ipB := map[string]string{"X-Real-IP": "203.0.113.11"}
	res, cookie := env.loginAdmin(t, testAdminToken, ipB)
	if res.status != 200 || cookie == nil {
		t.Fatalf("other IP login status=%d body=%s", res.status, res.body)
	}

	// After the 5 minute window the IP is allowed again.
	now = now.Add(admin.LoginWindow + time.Second)
	res, cookie = env.loginAdmin(t, testAdminToken, ipA)
	if res.status != 200 || cookie == nil {
		t.Fatalf("login after window status=%d body=%s", res.status, res.body)
	}

	// A successful login resets the failure counter.
	for i := 0; i < admin.MaxLoginFailures-1; i++ {
		res, _ = env.loginAdmin(t, "wrong", ipA)
		if res.status != 401 {
			t.Fatalf("failure %d status=%d", i, res.status)
		}
	}
	res, _ = env.loginAdmin(t, testAdminToken, ipA)
	if res.status != 200 {
		t.Fatalf("login before limit status=%d body=%s", res.status, res.body)
	}
	// After reset, 9 more failures are still allowed (10th triggers the block).
	for i := 0; i < admin.MaxLoginFailures-1; i++ {
		res, _ = env.loginAdmin(t, "wrong", ipA)
		if res.status != 401 {
			t.Fatalf("post-reset failure %d status=%d body=%s", i, res.status, res.body)
		}
	}
	res, _ = env.loginAdmin(t, "wrong", ipA)
	if res.status != 401 {
		t.Fatalf("10th failure status=%d body=%s", res.status, res.body)
	}
	res, _ = env.loginAdmin(t, testAdminToken, ipA)
	expectError(t, res.status, res.body, http.StatusTooManyRequests, "rate_limited")
}

func TestAdminMethodAndRouteErrors(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	res := env.apiJSON(t, http.MethodPut, "/api/v1/admin/products", map[string]string{}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
	if allow := res.header.Get("Allow"); allow != "GET, POST" {
		t.Errorf("products Allow = %q", allow)
	}
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/logout", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/session", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")

	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/does-not-exist", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "not_found")

	// Invalid and unknown products.
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/MyToken/releases", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_product")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/nope/releases", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "product_not_found")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/unknown", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "not_found")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases/mac/stable", nil, []*http.Cookie{cookie})
	// Four segments under releases/ is the version delete route (DELETE only).
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
	if allow := res.header.Get("Allow"); allow != "DELETE" {
		t.Errorf("release delete Allow = %q", allow)
	}

	// Wrong methods on product sub-routes.
	for _, tc := range []struct {
		method, path, allow string
	}{
		{http.MethodGet, "/api/v1/admin/products/mytoken/profile", "PUT"},
		{http.MethodPut, "/api/v1/admin/products/mytoken/icon", "POST, DELETE"},
		{http.MethodGet, "/api/v1/admin/products/mytoken/rollback", "POST"},
		{http.MethodGet, "/api/v1/admin/products/mytoken/publish", "POST"},
		{http.MethodDelete, "/api/v1/admin/products/mytoken/releases", "GET"},
		{http.MethodPut, "/api/v1/admin/products/mytoken/releases/mac/stable/1.0.0", "GET, PATCH"},
	} {
		res := env.apiJSON(t, tc.method, tc.path, nil, []*http.Cookie{cookie})
		expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
		if allow := res.header.Get("Allow"); allow != tc.allow {
			t.Errorf("%s %s Allow = %q, want %q", tc.method, tc.path, allow, tc.allow)
		}
	}
}

func TestAdminProductsListAndProfile(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	// Default profiles and empty release counts.
	res := env.apiJSON(t, http.MethodGet, "/api/v1/admin/products", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("products status=%d body=%s", res.status, res.body)
	}
	var list productsResponse
	if err := json.Unmarshal(res.body, &list); err != nil {
		t.Fatalf("decode products: %v", err)
	}
	if len(list.Products) != 2 || list.Products[0].Product != "mytoken" || list.Products[1].Product != "other" {
		t.Fatalf("products = %+v", list.Products)
	}
	if list.Products[0].Profile.Name != "MyToken" || list.Products[0].Profile.SchemaVersion != 1 || list.Products[0].ReleaseCount != 0 {
		t.Errorf("mytoken default summary = %+v", list.Products[0])
	}
	if list.Products[1].Profile.Name != "Other App" {
		t.Errorf("other default profile = %+v", list.Products[1].Profile)
	}

	// Invalid profile inputs leave the landing page and disk untouched.
	landingFile := filepath.Join(env.cfg.DataDir, "public", "p", "mytoken", "index.html")
	if _, err := os.Stat(landingFile); !os.IsNotExist(err) {
		t.Fatalf("landing page should not exist before first publish/profile save (err=%v)", err)
	}
	badCases := []struct {
		name string
		body any
		want string
	}{
		{"empty name", map[string]string{"name": "  "}, "invalid_name"},
		{"name too long", map[string]string{"name": strings.Repeat("a", 65)}, "invalid_name"},
		{"name newline", map[string]string{"name": "a\nb"}, "invalid_name"},
		{"tagline too long", map[string]string{"name": "MyToken", "tagline": strings.Repeat("t", 161)}, "invalid_tagline"},
		{"tagline newline", map[string]string{"name": "MyToken", "tagline": "a\nb"}, "invalid_tagline"},
		{"website javascript", map[string]string{"name": "MyToken", "websiteURL": "javascript:alert(1)"}, "invalid_website_url"},
		{"website relative", map[string]string{"name": "MyToken", "websiteURL": "/x"}, "invalid_website_url"},
		{"website userinfo", map[string]string{"name": "MyToken", "websiteURL": "https://u:p@example.com"}, "invalid_website_url"},
		{"releases ftp", map[string]string{"name": "MyToken", "releasesURL": "ftp://example.com"}, "invalid_releases_url"},
		{"releases control", map[string]string{"name": "MyToken", "releasesURL": "https://example.com/\x00"}, "invalid_releases_url"},
	}
	for _, tc := range badCases {
		res := env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/profile", tc.body, []*http.Cookie{cookie})
		expectError(t, res.status, res.body, http.StatusBadRequest, tc.want)
	}
	if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "profiles", "mytoken.json")); !os.IsNotExist(err) {
		t.Errorf("invalid profile inputs should not create a profile file (err=%v)", err)
	}
	if _, err := os.Stat(landingFile); !os.IsNotExist(err) {
		t.Errorf("invalid profile input created/changed the landing page (err=%v)", err)
	}
	res = env.apiReq(t, http.MethodPut, "/api/v1/admin/products/mytoken/profile", strings.NewReader(`{"name":`), "application/json", []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_request")
	res = env.apiReq(t, http.MethodPut, "/api/v1/admin/products/mytoken/profile", strings.NewReader(`{"name":"X"}`), "text/plain", []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusUnsupportedMediaType, "unsupported_media_type")

	// Save a valid profile; landing page is regenerated immediately.
	fixedNow := time.Date(2026, 12, 24, 9, 30, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return fixedNow }
	res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/profile", map[string]string{
		"name":        "  MyToken Pro  ",
		"tagline":     "把多个大模型服务的用量、余额和重置时间，收进 macOS 菜单栏。",
		"websiteURL":  "https://github.com/dick86114/MyToken",
		"releasesURL": "https://github.com/dick86114/MyToken/releases",
		"ignored":     "extra fields are ignored",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PUT profile status=%d body=%s", res.status, res.body)
	}
	var pr profileResponse
	if err := json.Unmarshal(res.body, &pr); err != nil {
		t.Fatalf("decode profile response: %v", err)
	}
	if pr.Profile.Name != "MyToken Pro" || pr.Profile.Tagline == "" || pr.Profile.WebsiteURL != "https://github.com/dick86114/MyToken" || pr.Profile.ReleasesURL != "https://github.com/dick86114/MyToken/releases" {
		t.Errorf("profile response = %+v", pr.Profile)
	}
	if pr.Profile.SchemaVersion != 1 || pr.Profile.Product != "mytoken" || pr.Profile.UpdatedAt != fixedNow.Format(time.RFC3339) {
		t.Errorf("profile metadata = %+v", pr.Profile)
	}
	if pr.LandingURL != "/p/mytoken/" {
		t.Errorf("landingURL = %q", pr.LandingURL)
	}

	// Profile JSON persisted atomically at profiles/<product>.json.
	profData, err := os.ReadFile(filepath.Join(env.cfg.DataDir, "profiles", "mytoken.json"))
	if err != nil {
		t.Fatalf("read profile file: %v", err)
	}
	var stored map[string]any
	if err := json.Unmarshal(profData, &stored); err != nil {
		t.Fatalf("profile file is not JSON: %v", err)
	}
	if stored["name"] != "MyToken Pro" || stored["schemaVersion"].(float64) != 1 || stored["tagline"] == "" {
		t.Errorf("stored profile = %v", stored)
	}
	entries, _ := os.ReadDir(filepath.Join(env.cfg.DataDir, "profiles"))
	if len(entries) != 1 || entries[0].Name() != "mytoken.json" {
		t.Errorf("profiles dir entries = %v", entries)
	}

	// Landing page reflects the new profile.
	html := env.landingHTML("mytoken")
	for _, want := range []string{
		"MyToken Pro",
		"把多个大模型服务的用量、余额和重置时间，收进 macOS 菜单栏。",
		`href="https://github.com/dick86114/MyToken"`,
		`href="https://github.com/dick86114/MyToken/releases"`,
		"访问官网",
		"查看发布页",
		"暂无正式版本",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing missing profile content %q", want)
		}
	}
	// The profile response on the releases list also carries the new name.
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("releases status=%d body=%s", res.status, res.body)
	}
	var rr releasesResponse
	if err := json.Unmarshal(res.body, &rr); err != nil {
		t.Fatal(err)
	}
	if rr.Product != "mytoken" || rr.Profile.Name != "MyToken Pro" || rr.Releases == nil || len(rr.Releases) != 0 {
		t.Errorf("releases response = %+v", rr)
	}
	if strings.Contains(string(res.body), `"releases":null`) {
		t.Error("empty releases must be [] not null")
	}

	// Clearing tagline and URLs works; name is still required.
	res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/profile", map[string]string{
		"name": "MyToken", "tagline": "", "websiteURL": "", "releasesURL": "",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PUT clear profile status=%d body=%s", res.status, res.body)
	}
	html = env.landingHTML("mytoken")
	if strings.Contains(html, "访问官网") || strings.Contains(html, "查看发布页") {
		t.Error("cleared profile URLs still rendered")
	}
	if !strings.Contains(html, "官方安装包下载") {
		t.Error("empty tagline should fall back to default hero copy")
	}
}

func TestAdminIconUploadAndDelete(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	// Publish a stable release so the landing page has full content too.
	data := []byte("icon test payload")
	m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", data))
	if status, _, body := publishFiles(t, env, testTokenMyToken, m, data); status != 201 {
		t.Fatalf("publish status=%d body=%s", status, body)
	}

	// Validation failures.
	res := env.adminMultipart(t, "/api/v1/admin/products/mytoken/icon", cookie, adminMultipartOpts{omitFile: true})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_icon")
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/icon", cookie, adminMultipartOpts{fileName: "empty.png", fileData: nil})
	expectError(t, res.status, res.body, http.StatusBadRequest, "empty_icon")
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/icon", cookie, adminMultipartOpts{fileName: "big.png", fileData: bytes.Repeat([]byte("x"), maxIconBytes+1)})
	expectError(t, res.status, res.body, http.StatusRequestEntityTooLarge, "icon_too_large")
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/icon", cookie, adminMultipartOpts{fileName: "bad.png", fileData: []byte("not an image")})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_image")
	gif := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/icon", cookie, adminMultipartOpts{fileName: "anim.gif", fileData: gif})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_image")
	wide := testPNG(t, 4097, 1)
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/icon", cookie, adminMultipartOpts{fileName: "wide.png", fileData: wide})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_icon")
	res = env.apiReq(t, http.MethodPost, "/api/v1/admin/products/mytoken/icon", strings.NewReader("x"), "application/json", []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusUnsupportedMediaType, "unsupported_media_type")

	// No icon files were written by failed attempts.
	assetsDir := filepath.Join(env.cfg.DataDir, "public", "p", "mytoken", "assets")
	if entries, err := os.ReadDir(assetsDir); err == nil && len(entries) != 0 {
		t.Errorf("failed icon uploads left files: %v", entries)
	}

	// Upload a valid PNG.
	pngData := testPNG(t, 64, 48)
	sum := sha256.Sum256(pngData)
	sha12 := hex.EncodeToString(sum[:])[:12]
	wantIconURL := "/p/mytoken/assets/icon-" + sha12 + ".png"
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/icon", cookie, adminMultipartOpts{
		fileName: "app-icon.png", fileData: pngData,
	})
	if res.status != 200 {
		t.Fatalf("icon upload status=%d body=%s", res.status, res.body)
	}
	var ir profileResponse
	if err := json.Unmarshal(res.body, &ir); err != nil {
		t.Fatalf("decode icon response: %v", err)
	}
	if ir.Profile.IconURL != wantIconURL {
		t.Errorf("iconURL = %q, want %q", ir.Profile.IconURL, wantIconURL)
	}
	if ir.Profile.Name != "MyToken" || ir.Profile.UpdatedAt == "" {
		t.Errorf("profile after icon = %+v", ir.Profile)
	}
	if ir.LandingURL != "/p/mytoken/" {
		t.Errorf("icon landingURL = %q", ir.LandingURL)
	}
	iconPath := filepath.Join(assetsDir, "icon-"+sha12+".png")
	stored, err := os.ReadFile(iconPath)
	if err != nil {
		t.Fatalf("read stored icon: %v", err)
	}
	if !bytes.Equal(stored, pngData) {
		t.Error("stored icon bytes differ from upload")
	}
	info, err := os.Stat(iconPath)
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("icon file mode = %v err=%v", info.Mode().Perm(), err)
	}

	// Landing page now references the uploaded icon.
	html := env.landingHTML("mytoken")
	if !strings.Contains(html, `<img src="`+wantIconURL+`"`) {
		t.Errorf("landing page missing icon image %q", wantIconURL)
	}
	if strings.Contains(html, `class="monogram"`) {
		t.Error("landing page with icon still renders monogram")
	}

	// ServeStatic serves the icon with image content type and immutable cache.
	res = env.apiReq(t, http.MethodGet, wantIconURL, nil, "", nil, nil)
	if res.status != 200 {
		t.Fatalf("GET icon status=%d body=%s", res.status, res.body)
	}
	if ct := res.header.Get("Content-Type"); ct != "image/png" {
		t.Errorf("icon Content-Type = %q, want image/png", ct)
	}
	if cc := res.header.Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Errorf("icon Cache-Control = %q", cc)
	}
	if !bytes.Equal(res.body, pngData) {
		t.Error("served icon bytes differ")
	}
	if xcto := res.header.Get("X-Content-Type-Options"); xcto != "nosniff" {
		t.Errorf("icon X-Content-Type-Options = %q", xcto)
	}

	// Upload a JPEG: extension .jpg, old icon file removed, landing updated.
	jpgData := testJPEG(t, 40, 40)
	jsum := sha256.Sum256(jpgData)
	jsha := hex.EncodeToString(jsum[:])[:12]
	wantJPGURL := "/p/mytoken/assets/icon-" + jsha + ".jpg"
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/icon", cookie, adminMultipartOpts{
		fileName: "photo.jpeg", fileData: jpgData,
	})
	if res.status != 200 {
		t.Fatalf("jpeg upload status=%d body=%s", res.status, res.body)
	}
	var jr profileResponse
	if err := json.Unmarshal(res.body, &jr); err != nil {
		t.Fatal(err)
	}
	if jr.Profile.IconURL != wantJPGURL {
		t.Errorf("jpeg iconURL = %q, want %q", jr.Profile.IconURL, wantJPGURL)
	}
	if _, err := os.Stat(iconPath); !os.IsNotExist(err) {
		t.Errorf("old png icon should have been removed, stat err=%v", err)
	}
	res = env.apiReq(t, http.MethodGet, wantJPGURL, nil, "", nil, nil)
	if res.status != 200 || res.header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("jpeg GET status=%d ct=%q", res.status, res.header.Get("Content-Type"))
	}
	html = env.landingHTML("mytoken")
	if !strings.Contains(html, `<img src="`+wantJPGURL+`"`) || strings.Contains(html, wantIconURL) {
		t.Error("landing page not updated to the new icon")
	}

	// Re-uploading identical content is idempotent and reuses the same path.
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/icon", cookie, adminMultipartOpts{
		fileName: "again.jpg", fileData: jpgData,
	})
	if res.status != 200 {
		t.Fatalf("idempotent icon upload status=%d body=%s", res.status, res.body)
	}
	var again profileResponse
	_ = json.Unmarshal(res.body, &again)
	if again.Profile.IconURL != wantJPGURL {
		t.Errorf("idempotent iconURL = %q", again.Profile.IconURL)
	}

	// DELETE clears iconURL and restores the monogram fallback.
	res = env.apiReq(t, http.MethodDelete, "/api/v1/admin/products/mytoken/icon", nil, "", []*http.Cookie{cookie}, nil)
	if res.status != 200 {
		t.Fatalf("DELETE icon status=%d body=%s", res.status, res.body)
	}
	var dr profileResponse
	if err := json.Unmarshal(res.body, &dr); err != nil {
		t.Fatal(err)
	}
	if dr.Profile.IconURL != "" || dr.LandingURL != "/p/mytoken/" {
		t.Errorf("DELETE icon response = %+v", dr)
	}
	if _, err := os.Stat(filepath.Join(assetsDir, "icon-"+jsha+".jpg")); !os.IsNotExist(err) {
		t.Errorf("icon file should be removed after DELETE, err=%v", err)
	}
	html = env.landingHTML("mytoken")
	if strings.Contains(html, "icon-"+jsha) || !strings.Contains(html, `class="monogram"`) {
		t.Error("landing page did not fall back to monogram after DELETE")
	}
	// DELETE is idempotent.
	res = env.apiReq(t, http.MethodDelete, "/api/v1/admin/products/mytoken/icon", nil, "", []*http.Cookie{cookie}, nil)
	if res.status != 200 {
		t.Errorf("second DELETE icon status=%d", res.status)
	}

	// Icon endpoints for another configured product are independent.
	res = env.adminMultipart(t, "/api/v1/admin/products/other/icon", cookie, adminMultipartOpts{fileName: "o.png", fileData: pngData})
	if res.status != 200 {
		t.Fatalf("other product icon status=%d body=%s", res.status, res.body)
	}
	var or profileResponse
	_ = json.Unmarshal(res.body, &or)
	if !strings.HasPrefix(or.Profile.IconURL, "/p/other/assets/icon-") {
		t.Errorf("other product iconURL = %q", or.Profile.IconURL)
	}
	if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "public", "p", "other", "assets", "icon-"+sha12+".png")); err != nil {
		t.Errorf("other product icon file missing: %v", err)
	}

	env.assertTmpEmpty()
	if logs := env.logs.String(); strings.Contains(logs, testAdminToken) {
		t.Error("logs contain admin token")
	}
}
