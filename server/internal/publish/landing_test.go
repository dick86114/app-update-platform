package publish

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func postRollbackTest(t *testing.T, env *testEnv, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/rollback", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+testTokenMyToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := readAll(resp)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, b
}

func assertLandingExcludes(t *testing.T, html string, forbidden ...string) {
	t.Helper()
	for _, f := range forbidden {
		if strings.Contains(html, f) {
			t.Errorf("landing HTML unexpectedly contains %q", f)
		}
	}
}

func assertLandingIncludes(t *testing.T, html string, required ...string) {
	t.Helper()
	for _, r := range required {
		if !strings.Contains(html, r) {
			t.Errorf("landing HTML missing %q", r)
		}
	}
}

// TestLandingShowsOnlyStableChannel verifies that the public landing page only
// shows the stable channel: beta/preview publishes remain readable through the
// manifest API but never appear on the page, beta-only products render the
// empty state, and landing regeneration triggered by non-stable publishes or
// rollbacks leaves the stable view untouched.
func TestLandingShowsOnlyStableChannel(t *testing.T) {
	env := newTestEnv(t, nil)
	fixed := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return fixed }

	// --- 1) Beta-only: empty state, nothing from beta leaks. ---
	betaData := []byte("beta 2.0.0-beta.1 payload")
	betaM := macManifest("2.0.0-beta.1", assetFor("arm64", "MyToken-2.0.0-beta.1-arm64.dmg", betaData))
	betaM.Channel = "beta"
	betaM.Notes = "BETA-SECRET-NOTES <b>beta</b>"
	if status, _, body := publishFiles(t, env, testTokenMyToken, betaM, betaData); status != 201 {
		t.Fatalf("beta publish status = %d body=%s", status, body)
	}
	// Beta manifest API is unchanged: latest and version manifests are served.
	if got := env.latest("mytoken", "mac", "beta"); got.Version != "2.0.0-beta.1" || got.Channel != "beta" {
		t.Errorf("beta latest = %+v", got)
	}
	if got := env.versionManifest("mytoken", "mac", "beta", "2.0.0-beta.1"); got.Version != "2.0.0-beta.1" {
		t.Errorf("beta version manifest = %+v", got)
	}
	status, _, body := env.get("/manifests/mytoken/mac/beta/latest.json")
	if status != 200 || !strings.Contains(string(body), "2.0.0-beta.1") {
		t.Errorf("GET beta latest status = %d body=%s", status, body)
	}

	html := env.landingHTML("mytoken")
	assertLandingIncludes(t, html, "MyToken", "官方安装包下载", "暂无正式版本", `class="card empty"`)
	assertLandingExcludes(t, html,
		"2.0.0-beta.1", "BETA-SECRET-NOTES", "MyToken-2.0.0-beta.1-arm64.dmg",
		"/files/mytoken/mac/2.0.0-beta.1/", "下载 macOS", "SHA-256 校验值",
		"历史版本", "data:image/png;base64,", "beta", "正式版 v",
	)

	// --- 2) Stable publish appears; beta publish afterwards does not change the page. ---
	stableData := []byte("stable 1.0.0 payload")
	stableM := macManifest("1.0.0", assetFor("arm64", "MyToken-1.0.0-arm64.dmg", stableData))
	stableM.Notes = "STABLE-NOTES-100"
	stableM.ReleasePageURL = "https://github.com/dick86114/MyToken/releases/tag/v1.0.0"
	if status, _, body := publishFiles(t, env, testTokenMyToken, stableM, stableData); status != 201 {
		t.Fatalf("stable publish status = %d body=%s", status, body)
	}
	html = env.landingHTML("mytoken")
	assertLandingIncludes(t, html,
		"MyToken", "v1.0.0", "正式版", "STABLE-NOTES-100",
		"下载 macOS · Apple Silicon (arm64)", "MyToken-1.0.0-arm64.dmg",
		"查看发布说明", "https://github.com/dick86114/MyToken/releases/tag/v1.0.0",
	)
	assertLandingExcludes(t, html, "2.0.0-beta.1", "BETA-SECRET-NOTES", "beta", "暂无正式版本", "data:image/png;base64,")
	stableSnapshot := html

	// A newer beta publish updates beta manifests but must not touch the
	// rendered stable landing page.
	beta2Data := []byte("beta 2.0.0-beta.2 payload")
	beta2M := macManifest("2.0.0-beta.2", assetFor("arm64", "MyToken-2.0.0-beta.2-arm64.dmg", beta2Data))
	beta2M.Channel = "beta"
	beta2M.Notes = "BETA2-SECRET-NOTES"
	if status, _, body := publishFiles(t, env, testTokenMyToken, beta2M, beta2Data); status != 201 {
		t.Fatalf("beta2 publish status = %d body=%s", status, body)
	}
	if got := env.latest("mytoken", "mac", "beta"); got.Version != "2.0.0-beta.2" {
		t.Errorf("beta latest after beta2 publish = %q", got.Version)
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "1.0.0" {
		t.Errorf("stable latest changed by beta publish: %q", got.Version)
	}
	if got := env.landingHTML("mytoken"); got != stableSnapshot {
		t.Error("beta publish changed the stable landing page")
	}

	// Historical stable version: appears in history but not as current.
	stableOldData := []byte("stable 0.9.0 payload")
	stableOldM := macManifest("0.9.0", assetFor("arm64", "MyToken-0.9.0-arm64.dmg", stableOldData))
	stableOldM.Notes = "STABLE-NOTES-090"
	stableOldM.Historical = true
	if status, _, body := publishFiles(t, env, testTokenMyToken, stableOldM, stableOldData); status != 201 {
		t.Fatalf("stable historical publish status = %d body=%s", status, body)
	}
	// Historical beta version must not leak into stable history.
	betaOldData := []byte("beta 0.8.0-beta.1 payload")
	betaOldM := macManifest("0.8.0-beta.1", assetFor("arm64", "MyToken-0.8.0-beta.1-arm64.dmg", betaOldData))
	betaOldM.Channel = "beta"
	betaOldM.Notes = "BETA-OLD-NOTES"
	betaOldM.Historical = true
	if status, _, body := publishFiles(t, env, testTokenMyToken, betaOldM, betaOldData); status != 201 {
		t.Fatalf("beta historical publish status = %d body=%s", status, body)
	}
	html = env.landingHTML("mytoken")
	assertLandingIncludes(t, html,
		"正式版 v1.0.0", "v0.9.0", "STABLE-NOTES-100",
		"MyToken-0.9.0-arm64.dmg", "历史版本（stable）",
		"/manifests/mytoken/mac/stable/versions/0.9.0.json",
	)
	assertLandingExcludes(t, html,
		"2.0.0-beta.2", "BETA2-SECRET-NOTES", "0.8.0-beta.1", "BETA-OLD-NOTES",
		"MyToken-0.8.0-beta.1-arm64.dmg", "beta",
	)

	// --- 3) Beta rollback regenerates the landing page but keeps stable view. ---
	status, body = postRollbackTest(t, env, `{"product":"mytoken","platform":"mac","channel":"beta","version":"2.0.0-beta.1"}`)
	if status != 200 {
		t.Fatalf("beta rollback status = %d body=%s", status, body)
	}
	if got := env.latest("mytoken", "mac", "beta"); got.Version != "2.0.0-beta.1" {
		t.Errorf("beta latest after rollback = %q", got.Version)
	}
	if got := env.landingHTML("mytoken"); got != html {
		t.Error("beta rollback changed the stable landing page")
	}

	// --- 4) Cross-platform: android beta-only is omitted while mac stable shows. ---
	androidBetaData := []byte("android beta payload")
	androidBeta := androidManifest("2.0.0-beta.1", 200001, "MyToken-2.0.0-beta.1-android.apk", androidBetaData)
	androidBeta.Channel = "beta"
	androidBeta.Notes = "ANDROID-BETA-NOTES"
	if status, _, body := publishFiles(t, env, testTokenMyToken, androidBeta, androidBetaData); status != 201 {
		t.Fatalf("android beta publish status = %d body=%s", status, body)
	}
	html = env.landingHTML("mytoken")
	assertLandingIncludes(t, html, "macOS", "正式版 v1.0.0")
	assertLandingExcludes(t, html,
		"Android", "ANDROID-BETA-NOTES", "MyToken-2.0.0-beta.1-android.apk",
		"下载 Android APK", "手机扫码下载 APK", "data:image/png;base64,",
	)

	// Android stable publish adds the Android card + QR alongside mac.
	androidStableData := []byte("android stable payload")
	androidStable := androidManifest("1.0.0", 10000, "MyToken-1.0.0-android.apk", androidStableData)
	androidStable.Notes = "ANDROID-STABLE-NOTES"
	if status, _, body := publishFiles(t, env, testTokenMyToken, androidStable, androidStableData); status != 201 {
		t.Fatalf("android stable publish status = %d body=%s", status, body)
	}
	html = env.landingHTML("mytoken")
	assertLandingIncludes(t, html,
		"Android", "ANDROID-STABLE-NOTES", "下载 Android APK",
		"MyToken-1.0.0-android.apk", "手机扫码下载 APK", "data:image/png;base64,",
		"MyToken · macOS / Android",
	)
	assertLandingExcludes(t, html, "ANDROID-BETA-NOTES", "2.0.0-beta.1", "beta")

	// --- 5) Stable rollback updates the public page; history keeps the newer version. ---
	status, body = postRollbackTest(t, env, `{"product":"mytoken","platform":"mac","channel":"stable","version":"0.9.0"}`)
	if status != 200 {
		t.Fatalf("stable rollback status = %d body=%s", status, body)
	}
	html = env.landingHTML("mytoken")
	assertLandingIncludes(t, html,
		"正式版 v0.9.0", "v1.0.0", "STABLE-NOTES-090", "历史版本（stable）",
	)
	if strings.Index(html, "v0.9.0") > strings.Index(html, "历史版本（stable）") {
		// First occurrence of v0.9.0 must be the current hero/version before history.
		t.Error("rolled-back stable version is not presented as current")
	}
	assertLandingExcludes(t, html, "beta", "2.0.0-beta.1", "2.0.0-beta.2")

	env.assertTmpEmpty()
	env.assertNoTokenInLogs(testTokenMyToken, testTokenOther)
}

// TestLandingEmptyStateForStableHiddenBehindOtherPlatforms ensures a product
// with only non-stable releases on all platforms still gets a fully valid
// empty landing page, and that beta manifests remain intact and servable.
func TestLandingEmptyStateForStableHiddenBehindOtherPlatforms(t *testing.T) {
	env := newTestEnv(t, nil)
	env.svc.now = func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) }

	androidBetaData := []byte("android preview payload")
	androidPreview := androidManifest("1.0.0-preview.1", 100, "MyToken-1.0.0-preview.1-android.apk", androidBetaData)
	androidPreview.Channel = "preview"
	androidPreview.Notes = "PREVIEW-NOTES"
	if status, _, body := publishFiles(t, env, testTokenMyToken, androidPreview, androidBetaData); status != 201 {
		t.Fatalf("android preview publish status = %d body=%s", status, body)
	}
	// Preview latest is still served normally.
	status, _, body := env.get("/manifests/mytoken/android/preview/latest.json")
	if status != 200 || !strings.Contains(string(body), "1.0.0-preview.1") {
		t.Errorf("GET preview latest status = %d body=%s", status, body)
	}

	html := env.landingHTML("mytoken")
	assertLandingIncludes(t, html, "MyToken", "官方安装包下载", "暂无正式版本", "页面生成于 2026-12-23 12:00 UTC")
	assertLandingExcludes(t, html,
		"1.0.0-preview.1", "PREVIEW-NOTES", "MyToken-1.0.0-preview.1-android.apk",
		"Android", "preview", "data:image/png;base64,", "下载 Android APK",
		"SHA-256 校验值", "历史版本",
	)

	// Serving the landing page over HTTP returns the same empty page.
	status, _, body = env.get("/p/mytoken/")
	if status != 200 || !strings.Contains(string(body), "暂无正式版本") {
		t.Errorf("GET landing status = %d", status)
	}
	if strings.Contains(string(body), "1.0.0-preview.1") {
		t.Error("served landing leaks preview release")
	}
}
