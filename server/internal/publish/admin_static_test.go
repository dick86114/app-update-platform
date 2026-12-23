package publish

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dick86114/app-update-platform/server/internal/config"
)

func writeAdminDist(t *testing.T) (dir, indexHTML, jsBody string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "admin-dist")
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	indexHTML = `<!DOCTYPE html><html lang="zh-CN"><head><title>MyToken Admin</title></head><body><div id="root"></div></body></html>`
	jsBody = "console.log('admin app');"
	cssBody := "body{margin:0}"
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(indexHTML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "index-abc123.js"), []byte(jsBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "index-def456.css"), []byte(cssBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "favicon.svg"), []byte(`<svg></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, indexHTML, jsBody
}

func TestAdminStaticServingAndSPAFallback(t *testing.T) {
	dir, indexHTML, jsBody := writeAdminDist(t)
	env := adminEnv(t, func(c *config.Config) {
		c.ServeStatic = false
		c.AdminStaticDir = dir
	})

	// /admin redirects to /admin/ (no redirect following).
	res := doReq(t, http.MethodGet, env.server.URL+"/admin", nil, nil, nil, false)
	if res.status != http.StatusFound {
		t.Errorf("GET /admin status = %d, want 302", res.status)
	}
	if loc := res.header.Get("Location"); loc != "/admin/" {
		t.Errorf("GET /admin Location = %q, want /admin/", loc)
	}

	// index.html is served no-cache with an HTML content type.
	res = env.apiReq(t, http.MethodGet, "/admin/", nil, "", nil, nil)
	if res.status != 200 || string(res.body) != indexHTML {
		t.Fatalf("GET /admin/ status=%d body=%s", res.status, res.body)
	}
	if ct := res.header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("index Content-Type = %q", ct)
	}
	if cc := res.header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("index Cache-Control = %q, want no-cache", cc)
	}
	if x := res.header.Get("X-Content-Type-Options"); x != "nosniff" {
		t.Errorf("index X-Content-Type-Options = %q", x)
	}

	// HEAD works without a body.
	res = env.apiReq(t, http.MethodHead, "/admin/", nil, "", nil, nil)
	if res.status != 200 || len(res.body) != 0 {
		t.Errorf("HEAD /admin/ status=%d len=%d", res.status, len(res.body))
	}

	// Hashed assets under assets/ are immutable with explicit content types.
	res = env.apiReq(t, http.MethodGet, "/admin/assets/index-abc123.js", nil, "", nil, nil)
	if res.status != 200 || string(res.body) != jsBody {
		t.Fatalf("GET js status=%d body=%s", res.status, res.body)
	}
	if ct := res.header.Get("Content-Type"); ct != "text/javascript; charset=utf-8" {
		t.Errorf("js Content-Type = %q", ct)
	}
	if cc := res.header.Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Errorf("js Cache-Control = %q", cc)
	}
	res = env.apiReq(t, http.MethodGet, "/admin/assets/index-def456.css", nil, "", nil, nil)
	if res.status != 200 || res.header.Get("Content-Type") != "text/css; charset=utf-8" || res.header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("css response status=%d ct=%q cc=%q", res.status, res.header.Get("Content-Type"), res.header.Get("Cache-Control"))
	}
	// Root-level files are revalidated (no-cache), with svg content type.
	res = env.apiReq(t, http.MethodGet, "/admin/favicon.svg", nil, "", nil, nil)
	if res.status != 200 || res.header.Get("Content-Type") != "image/svg+xml" || res.header.Get("Cache-Control") != "no-cache" {
		t.Errorf("favicon response status=%d ct=%q cc=%q", res.status, res.header.Get("Content-Type"), res.header.Get("Cache-Control"))
	}

	// SPA fallback for non-asset paths.
	for _, p := range []string{"/admin/settings", "/admin/products/mytoken/releases"} {
		res = env.apiReq(t, http.MethodGet, p, nil, "", nil, nil)
		if res.status != 200 || string(res.body) != indexHTML {
			t.Errorf("GET %s status=%d body=%s", p, res.status, res.body)
		}
		if cc := res.header.Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("GET %s Cache-Control = %q", p, cc)
		}
	}

	// Missing assets and directory paths return 404 JSON, never the SPA shell.
	for _, p := range []string{"/admin/assets/missing.js", "/admin/missing.png", "/admin/assets/", "/admin/settings/", "/admin/assets"} {
		res = env.apiReq(t, http.MethodGet, p, nil, "", nil, nil)
		if res.status != http.StatusNotFound {
			t.Errorf("GET %s status=%d, want 404", p, res.status)
		}
		if strings.Contains(string(res.body), "<div id=\"root\">") {
			t.Errorf("GET %s returned the SPA shell", p)
		}
	}

	// Traversal attempts cannot escape the admin static directory.
	secret := filepath.Join(filepath.Dir(dir), "secret.txt")
	if err := os.WriteFile(secret, []byte("TOP-SECRET-CONTENT"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"/admin/../secret.txt",
		"/admin/%2e%2e/secret.txt",
		"/admin/assets/..%2f..%2fsecret.txt",
		"/admin/..%2fsecret.txt",
	} {
		req, err := http.NewRequest(http.MethodGet, env.server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.URL.Opaque = p
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("raw GET %s: %v", p, err)
		}
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 404 && resp.StatusCode != 400 {
			t.Errorf("raw GET %s status=%d, want 404/400", p, resp.StatusCode)
		}
		if strings.Contains(buf.String(), "TOP-SECRET-CONTENT") {
			t.Errorf("raw GET %s leaked a file outside the admin directory", p)
		}
	}

	// Non-GET/HEAD methods are rejected.
	res = env.apiReq(t, http.MethodPost, "/admin/", strings.NewReader("x"), "text/plain", nil, nil)
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
	if allow := res.header.Get("Allow"); allow != "GET, HEAD" {
		t.Errorf("admin Allow = %q", allow)
	}

	// /admin works with ServeStatic=false while read paths still 404 in prod mode.
	res = env.apiReq(t, http.MethodGet, "/p/mytoken/", nil, "", nil, nil)
	expectError(t, res.status, res.body, http.StatusNotFound, "not_found")
	res = env.apiReq(t, http.MethodGet, "/manifests/mytoken/mac/stable/latest.json", nil, "", nil, nil)
	expectError(t, res.status, res.body, http.StatusNotFound, "not_found")
}

func TestAdminStaticUnavailablePages(t *testing.T) {
	// Static directory missing entirely.
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	env := adminEnv(t, func(c *config.Config) { c.AdminStaticDir = missingDir })
	for _, p := range []string{"/admin", "/admin/", "/admin/assets/index-abc123.js", "/admin/settings"} {
		res := env.apiReq(t, http.MethodGet, p, nil, "", nil, nil)
		if res.status != http.StatusServiceUnavailable {
			t.Errorf("GET %s status=%d, want 503", p, res.status)
		}
		if ct := res.header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Errorf("GET %s Content-Type = %q", p, ct)
		}
		body := string(res.body)
		if !strings.Contains(body, "管理后台尚未安装") {
			t.Errorf("GET %s missing friendly install hint", p)
		}
		if strings.Contains(body, missingDir) || strings.Contains(body, "does-not-exist") {
			t.Errorf("GET %s leaked the static directory path", p)
		}
		if res.body != nil && strings.Contains(string(res.body), "index.html") {
			t.Errorf("GET %s leaked an internal filename", p)
		}
	}
	// HEAD on the hint page has no body.
	res := env.apiReq(t, http.MethodHead, "/admin/", nil, "", nil, nil)
	if res.status != http.StatusServiceUnavailable || len(res.body) != 0 {
		t.Errorf("HEAD /admin/ status=%d len=%d", res.status, len(res.body))
	}

	// Directory exists but has no index.html.
	noIndex := filepath.Join(t.TempDir(), "admin-no-index")
	if err := os.MkdirAll(filepath.Join(noIndex, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(noIndex, "assets", "app.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	env2 := adminEnv(t, func(c *config.Config) { c.AdminStaticDir = noIndex })
	res = env2.apiReq(t, http.MethodGet, "/admin/", nil, "", nil, nil)
	if res.status != http.StatusServiceUnavailable || !strings.Contains(string(res.body), "管理后台尚未安装") {
		t.Errorf("no-index status=%d body=%s", res.status, res.body)
	}
}

func TestAdminToLandingIntegration(t *testing.T) {
	env := adminEnv(t, nil) // ServeStatic=true for end-to-end read checks
	cookie := env.mustLogin(t)
	pubPath := "/api/v1/admin/products/mytoken/publish"

	// 1) Publish an older version, then the latest version through the admin API.
	oldData := []byte("integration old 6.5.7 payload")
	res := env.adminMultipart(t, pubPath, cookie, adminMultipartOpts{
		fields:   adminPublishFields(map[string]string{"version": "6.5.7", "notes": "OLD-NOTES-657"}),
		fileName: "MyToken-6.5.7-arm64.dmg", fileData: oldData,
	})
	if res.status != 201 {
		t.Fatalf("publish 6.5.7 status=%d body=%s", res.status, res.body)
	}
	newData := []byte("integration new 6.5.8 payload")
	res = env.adminMultipart(t, pubPath, cookie, adminMultipartOpts{
		fields: adminPublishFields(map[string]string{
			"version":        "6.5.8",
			"notes":          "NEW-NOTES-658\n第二行说明",
			"displayName":    "macOS · 标准安装包",
			"releasePageURL": "https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
		}),
		fileName: "MyToken-6.5.8-arm64.dmg", fileData: newData,
	})
	if res.status != 201 {
		t.Fatalf("publish 6.5.8 status=%d body=%s", res.status, res.body)
	}
	html := env.landingHTML("mytoken")
	for _, want := range []string{
		"MyToken", "正式版 v6.5.8", "NEW-NOTES-658", "第二行说明",
		"MyToken-6.5.8-arm64.dmg", "下载 macOS · 标准安装包",
		"https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
		"历史版本（stable）", "v6.5.7", "查看发布说明",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("initial landing missing %q", want)
		}
	}
	if strings.Contains(html, "OLD-NOTES-657") {
		t.Error("initial landing should show the latest notes, not history notes")
	}

	// 2) Edit the product profile -> landing regenerated with new identity.
	res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/profile", map[string]string{
		"name":        "MyToken Studio",
		"tagline":     "把多个大模型服务的用量、余额和重置时间，收进 macOS 菜单栏。",
		"websiteURL":  "https://github.com/dick86114/MyToken",
		"releasesURL": "https://github.com/dick86114/MyToken/releases",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PUT profile status=%d body=%s", res.status, res.body)
	}
	html = env.landingHTML("mytoken")
	for _, want := range []string{
		"MyToken Studio",
		"把多个大模型服务的用量、余额和重置时间，收进 macOS 菜单栏。",
		`href="https://github.com/dick86114/MyToken"`,
		`href="https://github.com/dick86114/MyToken/releases"`,
		"访问官网", "查看发布页",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing after profile update missing %q", want)
		}
	}

	// 3) Upload an icon -> landing uses the uploaded image.
	pngData := testPNG(t, 96, 96)
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/icon", cookie, adminMultipartOpts{fileName: "icon.png", fileData: pngData})
	if res.status != 200 {
		t.Fatalf("icon upload status=%d body=%s", res.status, res.body)
	}
	var ir profileResponse
	if err := json.Unmarshal(res.body, &ir); err != nil {
		t.Fatal(err)
	}
	iconURL := ir.Profile.IconURL
	html = env.landingHTML("mytoken")
	if !strings.Contains(html, `<img src="`+iconURL+`"`) || strings.Contains(html, `class="monogram"`) {
		t.Errorf("landing after icon upload should show %q and no monogram", iconURL)
	}
	status, header, body := env.get(iconURL)
	if status != 200 || header.Get("Content-Type") != "image/png" || !bytes.Equal(body, pngData) {
		t.Errorf("GET icon status=%d ct=%q len=%d", status, header.Get("Content-Type"), len(body))
	}

	// 4) Patch notes, filename and displayName -> landing reflects all edits,
	// both old and new download URLs stay reachable.
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.8", map[string]any{
		"notes": "UPDATED-NOTES-658",
		"assets": []map[string]any{
			{"arch": "arm64", "filename": "MyToken-6.5.8-arm64-new.dmg", "displayName": "macOS · 自定义版"},
		},
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PATCH release status=%d body=%s", res.status, res.body)
	}
	html = env.landingHTML("mytoken")
	for _, want := range []string{
		"UPDATED-NOTES-658", "MyToken-6.5.8-arm64-new.dmg", "下载 macOS · 自定义版",
		"MyToken Studio", iconURL,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing after release patch missing %q", want)
		}
	}
	if strings.Contains(html, "NEW-NOTES-658") || strings.Contains(html, "MyToken-6.5.8-arm64.dmg") {
		t.Error("landing still shows pre-patch notes/filename")
	}
	if status, _, body := env.get("/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg"); status != 200 || !bytes.Equal(body, newData) {
		t.Errorf("old download URL status=%d", status)
	}
	if status, _, body := env.get("/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64-new.dmg"); status != 200 || !bytes.Equal(body, newData) {
		t.Errorf("new download URL status=%d", status)
	}

	// 5) Roll back -> latest points at 6.5.7 and landing regenerates (profile
	// and icon are preserved).
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/rollback", map[string]string{
		"platform": "mac", "channel": "stable", "version": "6.5.7",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("rollback status=%d body=%s", res.status, res.body)
	}
	html = env.landingHTML("mytoken")
	for _, want := range []string{"正式版 v6.5.7", "OLD-NOTES-657", "v6.5.8", "MyToken Studio", iconURL, "历史版本（stable）"} {
		if !strings.Contains(html, want) {
			t.Errorf("landing after rollback missing %q", want)
		}
	}
	if strings.Contains(html, "UPDATED-NOTES-658") {
		t.Error("rolled-back landing still shows the newer version's notes as current")
	}

	// 6) Delete the icon -> monogram fallback while keeping profile content.
	res = env.apiReq(t, http.MethodDelete, "/api/v1/admin/products/mytoken/icon", nil, "", []*http.Cookie{cookie}, nil)
	if res.status != 200 {
		t.Fatalf("DELETE icon status=%d body=%s", res.status, res.body)
	}
	html = env.landingHTML("mytoken")
	if strings.Contains(html, iconURL) || !strings.Contains(html, `class="monogram"`) {
		t.Error("landing did not fall back to monogram after deleting the icon")
	}
	for _, want := range []string{"MyToken Studio", "把多个大模型服务的用量、余额和重置时间，收进 macOS 菜单栏。", "正式版 v6.5.7"} {
		if !strings.Contains(html, want) {
			t.Errorf("landing after icon delete missing %q", want)
		}
	}

	env.assertTmpEmpty()
}
