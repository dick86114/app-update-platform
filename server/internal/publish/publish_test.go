package publish

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	stdhtml "html"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/config"
	"github.com/dick86114/app-update-platform/server/internal/landing"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

func TestHealth(t *testing.T) {
	env := newTestEnv(t, nil)

	status, header, body := env.get("/api/v1/health")
	if status != 200 {
		t.Fatalf("GET health status = %d, body=%s", status, body)
	}
	if ct := header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("health Content-Type = %q", ct)
	}
	var got map[string]string
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("health body not JSON: %v", err)
	}
	if len(got) != 1 || got["status"] != "ok" {
		t.Errorf("health body = %v, want only status=ok", got)
	}

	// HEAD works too.
	req, _ := http.NewRequest(http.MethodHead, env.server.URL+"/api/v1/health", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("HEAD health status = %d", resp.StatusCode)
	}

	// POST is rejected with 405.
	resp, err = http.Post(env.server.URL+"/api/v1/health", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := readAll(resp)
	if resp.StatusCode != 405 {
		t.Fatalf("POST health status = %d, body=%s", resp.StatusCode, b)
	}
	if allow := resp.Header.Get("Allow"); allow != "GET, HEAD" {
		t.Errorf("Allow = %q", allow)
	}
	expectError(t, resp.StatusCode, b, 405, "method_not_allowed")

	// Unknown API endpoint.
	status, _, body = env.get("/api/v1/nope")
	expectError(t, status, body, 404, "not_found")
}

func readAll(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, err := buf.ReadFrom(resp.Body)
	return buf.Bytes(), err
}

func TestPublishMacHappyPathAndStaticReads(t *testing.T) {
	env := newTestEnv(t, nil)
	t1 := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return t1 }

	dataArm := []byte("mac arm64 dmg payload: 0123456789")
	dataIntel := []byte("mac x86_64 zip payload: abcdefghijklmnopqrstuvwxyz")
	m := macManifest("6.5.8",
		assetFor("arm64", "MyToken-6.5.8-arm64.dmg", dataArm),
		assetFor("x86_64", "MyToken-6.5.8-x86_64.zip", dataIntel),
	)
	m.Notes = "Fixed login & <b>crash</b>\nsecond line"
	m.ReleasePageURL = "https://github.com/dick86114/MyToken/releases/tag/v6.5.8"
	m.Mandatory = true
	m.MinSupportedVersion = strPtr("6.0.0")

	status, _, body := publishFiles(t, env, testTokenMyToken, m, dataArm, dataIntel)
	if status != http.StatusCreated {
		t.Fatalf("publish status = %d, body=%s", status, body)
	}
	resp := decodePublishResponse(t, body)
	if resp.Product != "mytoken" || resp.Platform != "mac" || resp.Channel != "stable" || resp.Version != "6.5.8" {
		t.Errorf("response identity = %+v", resp)
	}
	wantLatestURL := testBaseURL + "/manifests/mytoken/mac/stable/latest.json"
	wantVersionURL := testBaseURL + "/manifests/mytoken/mac/stable/versions/6.5.8.json"
	if resp.ManifestURL != wantLatestURL {
		t.Errorf("manifestURL = %q, want %q", resp.ManifestURL, wantLatestURL)
	}
	if resp.VersionManifestURL != wantVersionURL {
		t.Errorf("versionManifestURL = %q, want %q", resp.VersionManifestURL, wantVersionURL)
	}
	if resp.LandingURL != testBaseURL+"/p/mytoken/" {
		t.Errorf("landingURL = %q", resp.LandingURL)
	}
	if len(resp.Assets) != 2 {
		t.Fatalf("response assets = %d, want 2", len(resp.Assets))
	}
	wantArmURL := testBaseURL + "/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg"
	if resp.Assets[0].URL != wantArmURL || resp.Assets[0].SHA256 != sha256Hex(dataArm) || resp.Assets[0].Size != int64(len(dataArm)) || resp.Assets[0].Arch != "arm64" {
		t.Errorf("asset[0] = %+v", resp.Assets[0])
	}
	if resp.Assets[1].URL != testBaseURL+"/files/mytoken/mac/6.5.8/MyToken-6.5.8-x86_64.zip" || resp.Assets[1].Arch != "x86_64" {
		t.Errorf("asset[1] = %+v", resp.Assets[1])
	}

	// Files on disk.
	if got := env.readFile("files", "mytoken", "mac", "6.5.8", "MyToken-6.5.8-arm64.dmg"); !bytes.Equal(got, dataArm) {
		t.Errorf("arm64 file content mismatch")
	}
	if got := env.readFile("files", "mytoken", "mac", "6.5.8", "MyToken-6.5.8-x86_64.zip"); !bytes.Equal(got, dataIntel) {
		t.Errorf("x86_64 file content mismatch")
	}

	// latest.json and versions/6.5.8.json are identical, valid manifests.
	latestBytes := env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")
	versionBytes := env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")
	if !bytes.Equal(latestBytes, versionBytes) {
		t.Errorf("latest.json and versions/6.5.8.json differ")
	}
	latest := env.latest("mytoken", "mac", "stable")
	if latest.SchemaVersion != 1 || latest.Product != "mytoken" || latest.Platform != "mac" || latest.Channel != "stable" || latest.Version != "6.5.8" {
		t.Errorf("latest identity = %+v", latest)
	}
	if latest.VersionCode != 0 {
		t.Errorf("versionCode = %d, want 0", latest.VersionCode)
	}
	if latest.PublishedAt != t1.Format(time.RFC3339) {
		t.Errorf("publishedAt = %q, want %q", latest.PublishedAt, t1.Format(time.RFC3339))
	}
	if latest.Notes != m.Notes || !latest.Mandatory || latest.MinSupportedVersion == nil || *latest.MinSupportedVersion != "6.0.0" || latest.ReleasePageURL != m.ReleasePageURL {
		t.Errorf("latest metadata = %+v", latest)
	}
	if len(latest.Assets) != 2 || latest.Assets[0].URL != wantArmURL || latest.Assets[0].SHA256 != sha256Hex(dataArm) || latest.Assets[0].Size != int64(len(dataArm)) {
		t.Errorf("latest assets = %+v", latest.Assets)
	}
	if !strings.Contains(string(latestBytes), `"minSupportedVersion": "6.0.0"`) {
		t.Errorf("manifest JSON missing minSupportedVersion:\n%s", latestBytes)
	}

	// Static reads via the dev static handler (mimics OpenResty).
	var header http.Header
	status, header, body = env.get("/manifests/mytoken/mac/stable/latest.json")
	if status != 200 || !bytes.Equal(body, latestBytes) {
		t.Fatalf("GET latest.json status=%d body=%s", status, body)
	}
	if cc := header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("latest Cache-Control = %q, want no-cache", cc)
	}
	if ct := header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("latest Content-Type = %q", ct)
	}
	status, _, body = env.get("/manifests/mytoken/mac/stable/versions/6.5.8.json")
	if status != 200 || !bytes.Equal(body, versionBytes) {
		t.Errorf("GET version manifest status=%d", status)
	}
	status, header, body = env.get("/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg")
	if status != 200 || !bytes.Equal(body, dataArm) {
		t.Fatalf("GET asset status=%d len=%d", status, len(body))
	}
	if cc := header.Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Errorf("asset Cache-Control = %q", cc)
	}
	if sha256Hex(body) != sha256Hex(dataArm) {
		t.Errorf("downloaded sha mismatch")
	}

	// Landing page content.
	status, header, body = env.get("/p/mytoken/")
	if status != 200 {
		t.Fatalf("GET landing status = %d", status)
	}
	if ct := header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("landing Content-Type = %q", ct)
	}
	if cc := header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("landing Cache-Control = %q", cc)
	}
	landingHTML := string(body)
	for _, want := range []string{
		"MyToken", "v6.5.8", "macOS", "Apple Silicon (arm64)", "Intel (x86_64)",
		"MyToken-6.5.8-arm64.dmg", "MyToken-6.5.8-x86_64.zip",
		"Fixed login &amp; &lt;b&gt;crash&lt;/b&gt;",
		"https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
		wantArmURL,
	} {
		if !strings.Contains(landingHTML, want) {
			t.Errorf("landing HTML missing %q", want)
		}
	}
	if strings.Contains(landingHTML, "<b>crash</b>") || strings.Contains(landingHTML, "<script") {
		t.Error("landing HTML contains unescaped notes")
	}
	if strings.Contains(landingHTML, "data:image/png;base64,") {
		t.Error("mac-only landing should not include an Android QR code")
	}
	if env.landingHTML("mytoken") != landingHTML {
		t.Error("landing HTML on disk differs from served content")
	}

	// Permissions: static files must be world-readable for OpenResty.
	for _, rel := range []string{
		filepath.Join("files", "mytoken", "mac", "6.5.8", "MyToken-6.5.8-arm64.dmg"),
		filepath.Join("manifests", "mytoken", "mac", "stable", "latest.json"),
		filepath.Join("public", "p", "mytoken", "index.html"),
	} {
		info, err := os.Stat(filepath.Join(env.cfg.DataDir, rel))
		if err != nil {
			t.Fatalf("stat %s: %v", rel, err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Errorf("%s perm = %o, want 644", rel, info.Mode().Perm())
		}
	}

	env.assertTmpEmpty()
	env.assertNoTokenInLogs(testTokenMyToken, testTokenOther)
	if strings.Contains(string(body), testTokenMyToken) {
		t.Error("response body contains token")
	}
}

func TestPublishAndroidWithQRAndEscaping(t *testing.T) {
	env := newTestEnv(t, nil)
	data := []byte("android apk payload bytes")
	m := androidManifest("6.5.8", 60508, "MyToken-6.5.8-android.apk", data)
	m.Notes = `<script>alert("x")</script> & more`
	m.ReleasePageURL = "https://github.com/dick86114/MyToken/releases/tag/v6.5.8"

	status, _, body := publishFiles(t, env, testTokenMyToken, m, data)
	if status != 201 {
		t.Fatalf("publish status = %d body=%s", status, body)
	}
	resp := decodePublishResponse(t, body)
	apkURL := testBaseURL + "/files/mytoken/android/6.5.8/MyToken-6.5.8-android.apk"
	if resp.Assets[0].URL != apkURL || resp.Assets[0].Arch != "universal" {
		t.Errorf("asset = %+v", resp.Assets[0])
	}
	latest := env.latest("mytoken", "android", "stable")
	if latest.VersionCode != 60508 || latest.Assets[0].Arch != "universal" {
		t.Errorf("android manifest = %+v", latest)
	}

	htmlBody := env.landingHTML("mytoken")
	for _, want := range []string{
		"MyToken", "v6.5.8", "Android", "下载 Android APK", "MyToken-6.5.8-android.apk",
		"手机扫码下载 APK", "&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt; &amp; more",
		"https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
	} {
		if !strings.Contains(htmlBody, want) {
			t.Errorf("landing HTML missing %q", want)
		}
	}
	if strings.Contains(htmlBody, "<script>") {
		t.Error("landing HTML contains unescaped script tag")
	}

	// The QR data URI must encode exactly the APK static URL (deterministic
	// PNG encoding lets us compare against landing.QRDataURI directly).
	uri := extractQRDataURI(t, htmlBody)
	wantURI, err := landing.QRDataURI(apkURL)
	if err != nil {
		t.Fatalf("landing.QRDataURI: %v", err)
	}
	if stdhtml.UnescapeString(uri) != string(wantURI) {
		t.Error("QR data URI does not match encoding of the APK URL")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stdhtml.UnescapeString(uri), "data:image/png;base64,"))
	if err != nil {
		t.Fatalf("decode QR base64: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("QR is not valid PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != landing.QRCodeSize || b.Dy() != landing.QRCodeSize {
		t.Errorf("QR size = %dx%d", b.Dx(), b.Dy())
	}
	env.assertTmpEmpty()
}

func TestPublishDerivedBaseURLAndForwardedProto(t *testing.T) {
	env := newTestEnv(t, func(c *config.Config) { c.BaseURL = "" })
	data := []byte("derived base url payload")
	m := androidManifest("1.0.0", 100, "App-1.0.0.apk", data)

	status, _, body := publishFiles(t, env, testTokenMyToken, m, data)
	if status != 201 {
		t.Fatalf("publish status = %d body=%s", status, body)
	}
	resp := decodePublishResponse(t, body)
	wantManifestURL := env.server.URL + "/manifests/mytoken/android/stable/latest.json"
	wantAssetURL := env.server.URL + "/files/mytoken/android/1.0.0/App-1.0.0.apk"
	wantLandingURL := env.server.URL + "/p/mytoken/"
	if resp.ManifestURL != wantManifestURL || resp.Assets[0].URL != wantAssetURL || resp.LandingURL != wantLandingURL {
		t.Fatalf("derived URLs = manifest %q asset %q landing %q", resp.ManifestURL, resp.Assets[0].URL, resp.LandingURL)
	}

	// Full read path using the returned URLs directly.
	status, _, body = env.get(resp.ManifestURL)
	if status != 200 {
		t.Fatalf("GET manifestURL status=%d", status)
	}
	latest, err := manifest.ParseManifest(body)
	if err != nil || latest.Version != "1.0.0" {
		t.Fatalf("manifest from URL invalid: %v", err)
	}
	status, _, body = env.get(resp.Assets[0].URL)
	if status != 200 || !bytes.Equal(body, data) || sha256Hex(body) != sha256Hex(data) {
		t.Fatalf("download via asset URL failed: status=%d", status)
	}
	status, _, body = env.get(resp.LandingURL)
	if status != 200 || !strings.Contains(string(body), "App-1.0.0.apk") {
		t.Fatalf("GET landingURL failed: status=%d", status)
	}

	// X-Forwarded-Proto from OpenResty is honoured when BaseURL is unset.
	data2 := []byte("forwarded proto payload")
	m2 := androidManifest("1.0.1", 101, "App-1.0.1.apk", data2)
	status, _, body = sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: m2,
		files:    []testFilePart{{field: "asset-0", filename: "App-1.0.1.apk", data: data2}},
		headers:  map[string]string{"X-Forwarded-Proto": "https"},
	})
	if status != 201 {
		t.Fatalf("publish with X-Forwarded-Proto status = %d body=%s", status, body)
	}
	resp = decodePublishResponse(t, body)
	if !strings.HasPrefix(resp.ManifestURL, "https://") {
		t.Errorf("X-Forwarded-Proto not honoured: %q", resp.ManifestURL)
	}
	if !strings.HasPrefix(resp.Assets[0].URL, "https://") {
		t.Errorf("asset URL scheme = %q", resp.Assets[0].URL)
	}
	// Still fetchable through the test server by path.
	status, _, _ = env.get(urlPath(t, resp.ManifestURL))
	if status != 200 {
		t.Errorf("GET forwarded manifest path status = %d", status)
	}
}

func TestPublishOrderIndependentMultipart(t *testing.T) {
	env := newTestEnv(t, nil)
	data := []byte("assets before manifest")
	m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", data))
	status, _, body := sendPublish(t, env, multipartOpts{
		token:       testTokenMyToken,
		manifest:    m,
		files:       []testFilePart{{field: "asset-0", filename: "App-1.0.0.dmg", data: data}},
		assetsFirst: true,
	})
	if status != 201 {
		t.Fatalf("assets-first publish status = %d body=%s", status, body)
	}
	if _, err := manifest.ParseManifest(env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")); err != nil {
		t.Errorf("manifest invalid: %v", err)
	}
}

func TestPublishIdempotent(t *testing.T) {
	env := newTestEnv(t, nil)
	t1 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(2 * time.Hour)
	env.svc.now = func() time.Time { return t1 }

	dataA := []byte("idempotent arm64 payload")
	dataB := []byte("idempotent x86_64 payload")
	m := macManifest("6.5.8",
		assetFor("arm64", "MyToken-6.5.8-arm64.dmg", dataA),
		assetFor("x86_64", "MyToken-6.5.8-x86_64.zip", dataB),
	)

	status, _, body := publishFiles(t, env, testTokenMyToken, m, dataA, dataB)
	if status != 201 {
		t.Fatalf("first publish status = %d body=%s", status, body)
	}
	versionBytes := env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")
	latestBytes := env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")

	// Re-publish identical content at a later time: 200 idempotent, original
	// publishedAt preserved and files unchanged.
	env.svc.now = func() time.Time { return t2 }
	status, _, body = publishFiles(t, env, testTokenMyToken, m, dataA, dataB)
	if status != 200 {
		t.Fatalf("idempotent publish status = %d, want 200; body=%s", status, body)
	}
	resp := decodePublishResponse(t, body)
	if resp.ManifestURL != testBaseURL+"/manifests/mytoken/mac/stable/latest.json" {
		t.Errorf("idempotent manifestURL = %q", resp.ManifestURL)
	}
	if !bytes.Equal(versionBytes, env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")) {
		t.Error("idempotent publish rewrote version manifest bytes")
	}
	if !bytes.Equal(latestBytes, env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")) {
		t.Error("idempotent publish rewrote latest.json bytes")
	}
	if got := env.latest("mytoken", "mac", "stable").PublishedAt; got != t1.Format(time.RFC3339) {
		t.Errorf("publishedAt = %q, want preserved %q", got, t1.Format(time.RFC3339))
	}
	env.assertTmpEmpty()

	// Idempotent re-publish with assets in a different order is still 200.
	env.svc.now = func() time.Time { return t2 }
	mReordered := macManifest("6.5.8",
		assetFor("x86_64", "MyToken-6.5.8-x86_64.zip", dataB),
		assetFor("arm64", "MyToken-6.5.8-arm64.dmg", dataA),
	)
	status, _, body = publishFiles(t, env, testTokenMyToken, mReordered, dataB, dataA)
	if status != 200 {
		t.Fatalf("reordered idempotent publish status = %d body=%s", status, body)
	}
	if got := env.latest("mytoken", "mac", "stable").PublishedAt; got != t1.Format(time.RFC3339) {
		t.Errorf("reordered publishedAt = %q", got)
	}
	if got := len(env.latest("mytoken", "mac", "stable").Assets); got != 2 {
		t.Errorf("assets after reordered publish = %d", got)
	}

	// Republishing the original order again is idempotent too.
	status, _, _ = publishFiles(t, env, testTokenMyToken, m, dataA, dataB)
	if status != 200 {
		t.Errorf("idempotent after reorder status = %d", status)
	}

	// A missing file is repaired by an idempotent re-publish.
	assetPath := filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", "6.5.8", "MyToken-6.5.8-arm64.dmg")
	if err := os.Remove(assetPath); err != nil {
		t.Fatal(err)
	}
	status, _, body = publishFiles(t, env, testTokenMyToken, m, dataA, dataB)
	if status != 200 {
		t.Fatalf("repair publish status = %d body=%s", status, body)
	}
	if got, err := os.ReadFile(assetPath); err != nil || !bytes.Equal(got, dataA) {
		t.Errorf("asset not repaired: err=%v", err)
	}

	// A tampered file is detected as a conflict on plain idempotent re-publish
	// and can be repaired explicitly with allowReplace=true.
	if err := os.WriteFile(assetPath, []byte("tampered bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	status, _, body = publishFiles(t, env, testTokenMyToken, m, dataA, dataB)
	expectError(t, status, body, 409, "file_conflict")
	status, _, body = sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: m,
		files: []testFilePart{
			{field: "asset-0", filename: "MyToken-6.5.8-arm64.dmg", data: dataA},
			{field: "asset-1", filename: "MyToken-6.5.8-x86_64.zip", data: dataB},
		},
		fields: map[string]string{"allowReplace": "true"},
	})
	if status != 200 {
		t.Fatalf("repair with allowReplace status = %d body=%s", status, body)
	}
	if got, err := os.ReadFile(assetPath); err != nil || !bytes.Equal(got, dataA) {
		t.Errorf("tampered asset not repaired with allowReplace: err=%v", err)
	}
	env.assertTmpEmpty()
}

func TestPublishIdempotentWithOmittedSize(t *testing.T) {
	env := newTestEnv(t, nil)
	data := []byte("size omitted payload")
	asset := assetFor("arm64", "App-1.0.0.dmg", data)
	asset.Size = nil
	m := macManifest("1.0.0", asset)

	status, _, body := publishFiles(t, env, testTokenMyToken, m, data)
	if status != 201 {
		t.Fatalf("publish status = %d body=%s", status, body)
	}
	latest := env.latest("mytoken", "mac", "stable")
	if latest.Assets[0].Size != int64(len(data)) {
		t.Errorf("stored size = %d, want actual %d", latest.Assets[0].Size, len(data))
	}
	// Repeat with size still omitted must be idempotent.
	status, _, _ = publishFiles(t, env, testTokenMyToken, m, data)
	if status != 200 {
		t.Errorf("idempotent publish status = %d, want 200", status)
	}
}

func TestPublishConflictAndAllowReplace(t *testing.T) {
	env := newTestEnv(t, nil)
	t1 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	env.svc.now = func() time.Time { return t1 }

	dataA := []byte("version 1 content A")
	dataB := []byte("version 1 content B (different length)")
	mA := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataA))
	status, _, body := publishFiles(t, env, testTokenMyToken, mA, dataA)
	if status != 201 {
		t.Fatalf("publish A status = %d body=%s", status, body)
	}
	versionPath := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions", "1.0.0.json")
	latestPath := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "latest.json")
	origVersion := append([]byte(nil), env.readFile("manifests", "mytoken", "mac", "stable", "versions", "1.0.0.json")...)
	origLatest := append([]byte(nil), env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")...)
	assetPath := filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", "1.0.0", "App-1.0.0.dmg")

	// Same version, different file content, no allowReplace -> 409.
	env.svc.now = func() time.Time { return t2 }
	mB := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataB))
	mB.Notes = "new notes"
	status, _, body = publishFiles(t, env, testTokenMyToken, mB, dataB)
	expectError(t, status, body, 409, "version_conflict")
	if got, _ := os.ReadFile(assetPath); !bytes.Equal(got, dataA) {
		t.Error("conflict overwrote existing asset")
	}
	if got, _ := os.ReadFile(versionPath); !bytes.Equal(got, origVersion) {
		t.Error("conflict modified version manifest")
	}
	if got, _ := os.ReadFile(latestPath); !bytes.Equal(got, origLatest) {
		t.Error("conflict modified latest.json")
	}
	env.assertTmpEmpty()

	// Same version, same file content, different notes -> also 409.
	mNotes := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataA))
	mNotes.Notes = "different notes"
	status, _, body = publishFiles(t, env, testTokenMyToken, mNotes, dataA)
	expectError(t, status, body, 409, "version_conflict")
	env.assertTmpEmpty()

	// Explicit allowReplace via multipart form field -> 201, content updated.
	status, _, body = sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: mB,
		files:    []testFilePart{{field: "asset-0", filename: "App-1.0.0.dmg", data: dataB}},
		fields:   map[string]string{"allowReplace": "true"},
	})
	if status != 201 {
		t.Fatalf("allowReplace publish status = %d body=%s", status, body)
	}
	if got, _ := os.ReadFile(assetPath); !bytes.Equal(got, dataB) {
		t.Error("allowReplace did not update asset content")
	}
	latest := env.latest("mytoken", "mac", "stable")
	if latest.Assets[0].SHA256 != sha256Hex(dataB) || latest.Assets[0].Size != int64(len(dataB)) {
		t.Errorf("latest asset after replace = %+v", latest.Assets[0])
	}
	if latest.Notes != "new notes" || latest.PublishedAt != t2.Format(time.RFC3339) {
		t.Errorf("latest metadata after replace = %+v", latest)
	}
	if !strings.Contains(env.landingHTML("mytoken"), "new notes") {
		t.Error("landing not regenerated after replace")
	}
	env.assertTmpEmpty()

	// Explicit allowReplace via manifest JSON field.
	env.svc.now = func() time.Time { return t2.Add(time.Hour) }
	dataC := []byte("version 1 content C")
	mC := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataC))
	mC.Notes = "third notes"
	mC.AllowReplace = true
	status, _, body = publishFiles(t, env, testTokenMyToken, mC, dataC)
	if status != 201 {
		t.Fatalf("manifest allowReplace status = %d body=%s", status, body)
	}
	if got, _ := os.ReadFile(assetPath); !bytes.Equal(got, dataC) {
		t.Error("manifest allowReplace did not update asset content")
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Assets[0].SHA256 != sha256Hex(dataC) {
		t.Errorf("latest sha after manifest allowReplace = %q", got.Assets[0].SHA256)
	}

	// allowReplace + historical=true targeting the version currently
	// referenced by latest.json must be rejected: overwriting the files while
	// leaving latest.json unchanged would make clients download bytes that
	// fail the sha256 check declared in latest.json.
	env.svc.now = func() time.Time { return t2.Add(2 * time.Hour) }
	dataD := []byte("version 1 content D historical replace")
	mD := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataD))
	mD.Notes = "fourth notes"
	versionBefore := append([]byte(nil), env.readFile("manifests", "mytoken", "mac", "stable", "versions", "1.0.0.json")...)
	latestBefore := append([]byte(nil), env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")...)
	landingBefore := env.landingHTML("mytoken")
	status, _, body = sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: mD,
		files:    []testFilePart{{field: "asset-0", filename: "App-1.0.0.dmg", data: dataD}},
		fields:   map[string]string{"allowReplace": "true", "historical": "true"},
	})
	expectError(t, status, body, 409, "latest_version_conflict")
	if got, _ := os.ReadFile(assetPath); !bytes.Equal(got, dataC) {
		t.Error("rejected historical allowReplace overwrote the asset file")
	}
	if got, _ := os.ReadFile(versionPath); !bytes.Equal(got, versionBefore) {
		t.Error("rejected historical allowReplace modified the version manifest")
	}
	if got, _ := os.ReadFile(latestPath); !bytes.Equal(got, latestBefore) {
		t.Error("rejected historical allowReplace modified latest.json")
	}
	if env.landingHTML("mytoken") != landingBefore {
		t.Error("rejected historical allowReplace changed the landing page")
	}
	env.assertTmpEmpty()

	// The same guard applies when the flags are sent inside the manifest JSON.
	mDFlags := mD
	mDFlags.AllowReplace = true
	mDFlags.Historical = true
	status, _, body = publishFiles(t, env, testTokenMyToken, mDFlags, dataD)
	expectError(t, status, body, 409, "latest_version_conflict")
	if got, _ := os.ReadFile(assetPath); !bytes.Equal(got, dataC) {
		t.Error("manifest-flag historical allowReplace overwrote the asset file")
	}
	if got, _ := os.ReadFile(latestPath); !bytes.Equal(got, latestBefore) {
		t.Error("manifest-flag historical allowReplace modified latest.json")
	}
	env.assertTmpEmpty()
}

func TestHistoricalAllowReplaceNonLatestAndCrossChannelGuard(t *testing.T) {
	env := newTestEnv(t, nil)
	env.svc.now = func() time.Time { return time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC) }

	dataA := []byte("guard v1 content A")
	dataB := []byte("guard v2 content B")
	m1 := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataA))
	if status, _, body := publishFiles(t, env, testTokenMyToken, m1, dataA); status != 201 {
		t.Fatalf("publish 1.0.0 status = %d body=%s", status, body)
	}
	m2 := macManifest("2.0.0", assetFor("arm64", "App-2.0.0.dmg", dataB))
	if status, _, body := publishFiles(t, env, testTokenMyToken, m2, dataB); status != 201 {
		t.Fatalf("publish 2.0.0 status = %d body=%s", status, body)
	}

	// 1) historical + allowReplace on a non-latest version remains allowed.
	dataC := []byte("guard v1 content C replaced historical")
	m1c := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataC))
	m1c.Notes = "replaced historical 1.0.0"
	status, _, body := sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: m1c,
		files:    []testFilePart{{field: "asset-0", filename: "App-1.0.0.dmg", data: dataC}},
		fields:   map[string]string{"allowReplace": "true", "historical": "true"},
	})
	if status != 201 {
		t.Fatalf("historical allowReplace non-latest status = %d body=%s", status, body)
	}
	resp := decodePublishResponse(t, body)
	if resp.ManifestURL != testBaseURL+"/manifests/mytoken/mac/stable/versions/1.0.0.json" {
		t.Errorf("historical manifestURL = %q", resp.ManifestURL)
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "2.0.0" {
		t.Errorf("latest moved to %q after non-latest historical replace", got.Version)
	}
	if got := env.versionManifest("mytoken", "mac", "stable", "1.0.0"); got.Assets[0].SHA256 != sha256Hex(dataC) || got.Notes != "replaced historical 1.0.0" {
		t.Errorf("non-latest version manifest not replaced: %+v", got)
	}
	if got := env.readFile("files", "mytoken", "mac", "1.0.0", "App-1.0.0.dmg"); !bytes.Equal(got, dataC) {
		t.Error("non-latest historical asset file not replaced")
	}
	// latest.json and its file still agree.
	latest := env.latest("mytoken", "mac", "stable")
	latestFile := env.readFile("files", "mytoken", "mac", "2.0.0", "App-2.0.0.dmg")
	if latest.Assets[0].SHA256 != sha256Hex(latestFile) || latest.Assets[0].Size != int64(len(latestFile)) {
		t.Errorf("latest.json inconsistent with file after non-latest historical replace")
	}
	env.assertTmpEmpty()

	// 2) Another channel's latest.json references version 1.0.0 (beta).
	mBeta := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataC))
	mBeta.Channel = "beta"
	if status, _, body := publishFiles(t, env, testTokenMyToken, mBeta, dataC); status != 201 {
		t.Fatalf("beta publish status = %d body=%s", status, body)
	}
	if got := env.latest("mytoken", "mac", "beta"); got.Version != "1.0.0" {
		t.Fatalf("beta latest = %+v", got)
	}
	dataE := []byte("guard v1 content E (conflicts with beta latest)")
	mStableE := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataE))
	mStableE.Notes = "e"

	// Even though stable's latest is 2.0.0, beta's latest points at 1.0.0, so
	// a historical replace on stable 1.0.0 is rejected.
	status, _, body = sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: mStableE,
		files:    []testFilePart{{field: "asset-0", filename: "App-1.0.0.dmg", data: dataE}},
		fields:   map[string]string{"allowReplace": "true", "historical": "true"},
	})
	expectError(t, status, body, 409, "latest_version_conflict")

	// A non-historical replace on stable would update stable's latest (which
	// is 2.0.0), not beta's, so it is rejected as a cross-channel file conflict.
	status, _, body = sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: mStableE,
		files:    []testFilePart{{field: "asset-0", filename: "App-1.0.0.dmg", data: dataE}},
		fields:   map[string]string{"allowReplace": "true"},
	})
	expectError(t, status, body, 409, "file_conflict")

	if got := env.readFile("files", "mytoken", "mac", "1.0.0", "App-1.0.0.dmg"); !bytes.Equal(got, dataC) {
		t.Error("rejected cross-channel replace modified the shared file")
	}
	if got := env.latest("mytoken", "mac", "beta"); got.Assets[0].SHA256 != sha256Hex(dataC) {
		t.Error("rejected replace changed beta latest.json")
	}
	if got := env.versionManifest("mytoken", "mac", "stable", "1.0.0"); got.Assets[0].SHA256 != sha256Hex(dataC) {
		t.Error("rejected replace changed stable 1.0.0 manifest")
	}
	env.assertTmpEmpty()
}

func TestHistoricalPublishGuardWhenVersionManifestMissing(t *testing.T) {
	env := newTestEnv(t, nil)
	env.svc.now = func() time.Time { return time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC) }
	dataA := []byte("missing manifest guard content A")
	mA := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataA))
	if status, _, body := publishFiles(t, env, testTokenMyToken, mA, dataA); status != 201 {
		t.Fatalf("publish status = %d body=%s", status, body)
	}
	versionPath := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions", "1.0.0.json")
	if err := os.Remove(versionPath); err != nil {
		t.Fatal(err)
	}

	// A historical publish with different content for a version still
	// referenced by latest.json is rejected even when versions/1.0.0.json is
	// missing (existing == nil).
	dataF := []byte("missing manifest guard content F")
	mF := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataF))
	status, _, body := sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: mF,
		files:    []testFilePart{{field: "asset-0", filename: "App-1.0.0.dmg", data: dataF}},
		fields:   map[string]string{"historical": "true"},
	})
	expectError(t, status, body, 409, "latest_version_conflict")
	if got := env.readFile("files", "mytoken", "mac", "1.0.0", "App-1.0.0.dmg"); !bytes.Equal(got, dataA) {
		t.Error("rejected historical publish overwrote file")
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Assets[0].SHA256 != sha256Hex(dataA) {
		t.Error("rejected historical publish changed latest.json")
	}
	env.assertTmpEmpty()

	// The same historical publish with identical content is a safe repair of
	// the missing version manifest and does not touch latest.json.
	status, _, body = sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: mA,
		files:    []testFilePart{{field: "asset-0", filename: "App-1.0.0.dmg", data: dataA}},
		fields:   map[string]string{"historical": "true"},
	})
	if status != 201 {
		t.Fatalf("identical historical repair status = %d body=%s", status, body)
	}
	if got := env.versionManifest("mytoken", "mac", "stable", "1.0.0"); got.Assets[0].SHA256 != sha256Hex(dataA) {
		t.Errorf("version manifest not repaired: %+v", got)
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "1.0.0" || got.Assets[0].SHA256 != sha256Hex(dataA) {
		t.Errorf("latest changed during repair: %+v", got)
	}
	env.assertTmpEmpty()
}

func TestPublishHistorical(t *testing.T) {
	env := newTestEnv(t, nil)
	t1 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return t1 }

	data2 := []byte("version 2 payload")
	m2 := macManifest("2.0.0", assetFor("arm64", "App-2.0.0.dmg", data2))
	status, _, body := publishFiles(t, env, testTokenMyToken, m2, data2)
	if status != 201 {
		t.Fatalf("publish 2.0.0 status = %d body=%s", status, body)
	}

	// historical via multipart form field.
	env.svc.now = func() time.Time { return t1.Add(time.Hour) }
	data1 := []byte("version 1 payload")
	m1 := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", data1))
	status, _, body = sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: m1,
		files:    []testFilePart{{field: "asset-0", filename: "App-1.0.0.dmg", data: data1}},
		fields:   map[string]string{"historical": "true"},
	})
	if status != 201 {
		t.Fatalf("historical publish status = %d body=%s", status, body)
	}
	resp := decodePublishResponse(t, body)
	wantVersionURL := testBaseURL + "/manifests/mytoken/mac/stable/versions/1.0.0.json"
	if resp.ManifestURL != wantVersionURL {
		t.Errorf("historical manifestURL = %q, want %q", resp.ManifestURL, wantVersionURL)
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "2.0.0" {
		t.Errorf("latest moved to %q after historical publish", got.Version)
	}
	if got := env.versionManifest("mytoken", "mac", "stable", "1.0.0"); got.Version != "1.0.0" {
		t.Errorf("version manifest = %+v", got)
	}
	if got := env.readFile("files", "mytoken", "mac", "1.0.0", "App-1.0.0.dmg"); !bytes.Equal(got, data1) {
		t.Error("historical asset file missing/wrong")
	}
	htmlBody := env.landingHTML("mytoken")
	if !strings.Contains(htmlBody, "v2.0.0") {
		t.Error("landing current version changed by historical publish")
	}
	if !strings.Contains(htmlBody, "v1.0.0") || !strings.Contains(htmlBody, wantVersionURL) {
		t.Error("landing missing historical version link")
	}

	// historical via manifest JSON field, with semver ordering checks.
	env.svc.now = func() time.Time { return t1.Add(2 * time.Hour) }
	for _, ver := range []string{"1.9.0", "1.10.0", "1.2.0"} {
		data := []byte("payload " + ver)
		m := macManifest(ver, assetFor("arm64", "App-"+ver+".dmg", data))
		m.Historical = true
		status, _, body = publishFiles(t, env, testTokenMyToken, m, data)
		if status != 201 {
			t.Fatalf("historical %s status = %d body=%s", ver, status, body)
		}
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "2.0.0" {
		t.Errorf("latest = %q after manifest-historical publishes", got.Version)
	}
	htmlBody = env.landingHTML("mytoken")
	// History must be sorted semver-descending: 1.10.0 > 1.9.0 > 1.2.0 > 1.0.0.
	order := []string{"v1.10.0", "v1.9.0", "v1.2.0", "v1.0.0"}
	last := -1
	for _, v := range order {
		idx := strings.Index(htmlBody, ">"+v+"<")
		if idx < 0 {
			t.Fatalf("landing missing history version %s", v)
		}
		if idx < last {
			t.Errorf("history order wrong: %s appears out of order", v)
		}
		last = idx
	}
	env.assertTmpEmpty()
}

func TestRollback(t *testing.T) {
	env := newTestEnv(t, nil)
	t1 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	env.svc.now = func() time.Time { return t1 }
	data1 := []byte("rollback v1 payload")
	m1 := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", data1))
	if status, _, body := publishFiles(t, env, testTokenMyToken, m1, data1); status != 201 {
		t.Fatalf("publish v1 status = %d body=%s", status, body)
	}
	env.svc.now = func() time.Time { return t2 }
	data2 := []byte("rollback v2 payload")
	m2 := macManifest("2.0.0", assetFor("arm64", "App-2.0.0.dmg", data2))
	if status, _, body := publishFiles(t, env, testTokenMyToken, m2, data2); status != 201 {
		t.Fatalf("publish v2 status = %d body=%s", status, body)
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "2.0.0" {
		t.Fatalf("latest before rollback = %q", got.Version)
	}

	rollback := func(body string) (int, []byte) {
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
		b, _ := readAll(resp)
		return resp.StatusCode, b
	}

	status, body := rollback(`{"product":"mytoken","platform":"mac","channel":"stable","version":"1.0.0"}`)
	if status != 200 {
		t.Fatalf("rollback status = %d body=%s", status, body)
	}
	var rolled manifest.Manifest
	if err := json.Unmarshal(body, &rolled); err != nil {
		t.Fatalf("rollback response not a manifest: %v\n%s", err, body)
	}
	if rolled.SchemaVersion != 1 || rolled.Version != "1.0.0" || rolled.Assets[0].SHA256 != sha256Hex(data1) {
		t.Errorf("rollback response manifest = %+v", rolled)
	}
	if rolled.PublishedAt != t1.Format(time.RFC3339) {
		t.Errorf("rollback publishedAt = %q", rolled.PublishedAt)
	}
	latest := env.latest("mytoken", "mac", "stable")
	if latest.Version != "1.0.0" || latest.Assets[0].SHA256 != sha256Hex(data1) {
		t.Errorf("latest after rollback = %+v", latest)
	}
	versionBytes := env.readFile("manifests", "mytoken", "mac", "stable", "versions", "1.0.0.json")
	latestBytes := env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")
	if !bytes.Equal(versionBytes, latestBytes) {
		t.Error("latest.json after rollback differs from versions/1.0.0.json")
	}
	htmlBody := env.landingHTML("mytoken")
	if !strings.Contains(htmlBody, "v1.0.0") || !strings.Contains(htmlBody, "v2.0.0") {
		t.Error("landing after rollback missing current or history version")
	}
	if strings.Index(htmlBody, "v1.0.0") > strings.Index(htmlBody, "v2.0.0") {
		// v1.0.0 is current (header badge) and v2.0.0 is in history; the
		// current badge must appear before the history section.
		t.Error("landing did not make rolled-back version current")
	}

	// Channel may be omitted (defaults to stable).
	status, body = rollback(`{"product":"mytoken","platform":"mac","version":"2.0.0"}`)
	if status != 200 {
		t.Fatalf("rollback default channel status = %d body=%s", status, body)
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "2.0.0" {
		t.Errorf("latest after second rollback = %q", got.Version)
	}

	// Missing version -> 404.
	status, body = rollback(`{"product":"mytoken","platform":"mac","channel":"stable","version":"9.9.9"}`)
	expectError(t, status, body, 404, "version_not_found")

	// Validation errors.
	for _, tc := range []struct {
		name, body, code string
	}{
		{"bad json", `{not json`, "invalid_request"},
		{"unknown field", `{"product":"mytoken","platform":"mac","channel":"stable","version":"1.0.0","extra":1}`, "invalid_request"},
		{"missing product", `{"platform":"mac","channel":"stable","version":"1.0.0"}`, "invalid_product"},
		{"product traversal", `{"product":"../mytoken","platform":"mac","channel":"stable","version":"1.0.0"}`, "invalid_product"},
		{"bad platform", `{"product":"mytoken","platform":"ios","channel":"stable","version":"1.0.0"}`, "invalid_platform"},
		{"bad channel", `{"product":"mytoken","platform":"mac","channel":"../stable","version":"1.0.0"}`, "invalid_channel"},
		{"version traversal", `{"product":"mytoken","platform":"mac","channel":"stable","version":"../../etc"}`, "invalid_version"},
		{"empty body", ``, "invalid_request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body := rollback(tc.body)
			expectError(t, status, body, 400, tc.code)
		})
	}

	// Auth / cross-product / method / content type.
	doReq := func(method, token, ct, body string) (int, http.Header, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, env.server.URL+"/api/v1/rollback", strings.NewReader(body))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		if token != "-" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := readAll(resp)
		return resp.StatusCode, resp.Header, b
	}
	validBody := `{"product":"mytoken","platform":"mac","channel":"stable","version":"1.0.0"}`
	status, header, body := doReq(http.MethodPost, "-", "application/json", validBody)
	expectError(t, status, body, 401, "unauthorized")
	if header.Get("WWW-Authenticate") == "" {
		t.Error("401 missing WWW-Authenticate")
	}
	status, _, body = doReq(http.MethodPost, "wrong-token", "application/json", validBody)
	expectError(t, status, body, 401, "unauthorized")
	status, _, body = doReq(http.MethodPost, testTokenOther, "application/json", validBody)
	expectError(t, status, body, 403, "forbidden_product")
	status, _, body = doReq(http.MethodGet, testTokenMyToken, "", "")
	expectError(t, status, body, 405, "method_not_allowed")
	status, _, body = doReq(http.MethodPost, testTokenMyToken, "text/plain", validBody)
	expectError(t, status, body, 415, "unsupported_media_type")
	// charset parameter accepted.
	status, _, body = doReq(http.MethodPost, testTokenMyToken, "application/json; charset=utf-8", validBody)
	if status != 200 {
		t.Fatalf("rollback with charset status = %d body=%s", status, body)
	}
	// lowercase bearer scheme accepted.
	req, _ := http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/rollback", strings.NewReader(validBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "bearer "+testTokenMyToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("lowercase bearer rollback status = %d", resp.StatusCode)
	}
	env.assertTmpEmpty()
	env.assertNoTokenInLogs(testTokenMyToken, testTokenOther)
}

func TestCrossChannelFileSharing(t *testing.T) {
	env := newTestEnv(t, nil)
	dataA := []byte("shared version content A")
	dataB := []byte("shared version content B")

	mStable := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataA))
	if status, _, body := publishFiles(t, env, testTokenMyToken, mStable, dataA); status != 201 {
		t.Fatalf("stable publish status = %d body=%s", status, body)
	}

	// Same version + same content on beta reuses the shared file path.
	mBeta := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataA))
	mBeta.Channel = "beta"
	if status, _, body := publishFiles(t, env, testTokenMyToken, mBeta, dataA); status != 201 {
		t.Fatalf("beta same-content publish status = %d body=%s", status, body)
	}
	if got := env.latest("mytoken", "mac", "beta"); got.Version != "1.0.0" || got.Channel != "beta" {
		t.Errorf("beta latest = %+v", got)
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "1.0.0" {
		t.Errorf("stable latest = %+v", got)
	}

	// Same version + different content on beta is a version conflict for
	// beta, and allowReplace still cannot clobber the file referenced by the
	// stable channel.
	mBetaDiff := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataB))
	mBetaDiff.Channel = "beta"
	status, _, body := publishFiles(t, env, testTokenMyToken, mBetaDiff, dataB)
	expectError(t, status, body, 409, "version_conflict")
	env.assertTmpEmpty()

	status, _, body = sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: mBetaDiff,
		files:    []testFilePart{{field: "asset-0", filename: "App-1.0.0.dmg", data: dataB}},
		fields:   map[string]string{"allowReplace": "true"},
	})
	expectError(t, status, body, 409, "file_conflict")
	env.assertTmpEmpty()

	// Replacing the shared file from stable is likewise refused while beta
	// references different content.
	mStableDiff := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataB))
	status, _, body = sendPublish(t, env, multipartOpts{
		token:    testTokenMyToken,
		manifest: mStableDiff,
		files:    []testFilePart{{field: "asset-0", filename: "App-1.0.0.dmg", data: dataB}},
		fields:   map[string]string{"allowReplace": "true"},
	})
	expectError(t, status, body, 409, "file_conflict")

	// Both manifests still reference content A, and the file is intact.
	if got := env.latest("mytoken", "mac", "stable"); got.Assets[0].SHA256 != sha256Hex(dataA) {
		t.Error("stable manifest changed")
	}
	if got := env.latest("mytoken", "mac", "beta"); got.Assets[0].SHA256 != sha256Hex(dataA) {
		t.Error("beta manifest changed")
	}
	if got := env.readFile("files", "mytoken", "mac", "1.0.0", "App-1.0.0.dmg"); !bytes.Equal(got, dataA) {
		t.Error("shared file changed")
	}
}

func TestStaticDevServerTraversalAndMethods(t *testing.T) {
	env := newTestEnv(t, nil)
	data := []byte("static payload")
	m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", data))
	if status, _, body := publishFiles(t, env, testTokenMyToken, m, data); status != 201 {
		t.Fatalf("publish status = %d body=%s", status, body)
	}

	// Traversal attempts against the dev static server.
	for _, p := range []string{
		"/files/../../etc/passwd",
		"/files/..%2f..%2fetc%2fpasswd",
		"/manifests/../tmp/x",
		"/p/../index.html",
		"/files/",
		"/manifests/",
		"/p/",
		"/files/mytoken/mac/1.0.0/",
		"/p/unknown/",
	} {
		req, err := http.NewRequest(http.MethodGet, env.server.URL+p, nil)
		if err != nil {
			t.Fatal(err)
		}
		// Prevent the client from cleaning the path.
		req.URL.Opaque = p
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		resp.Body.Close()
		if resp.StatusCode != 404 && resp.StatusCode != 400 {
			t.Errorf("GET %s status = %d, want 404/400", p, resp.StatusCode)
		}
	}

	// Non-GET methods on static paths are rejected in dev mode.
	resp, err := http.Post(env.server.URL+"/files/mytoken/mac/1.0.0/App-1.0.0.dmg", "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := readAll(resp)
	expectError(t, resp.StatusCode, b, 405, "method_not_allowed")

	// Landing without trailing slash redirects to the directory form.
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err = client.Get(env.server.URL + "/p/mytoken")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMovedPermanently || resp.Header.Get("Location") != "/p/mytoken/" {
		t.Errorf("GET /p/mytoken status=%d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}

	// With ServeStatic disabled (production mode) static paths 404.
	prod := newTestEnv(t, func(c *config.Config) { c.ServeStatic = false })
	data2 := []byte("prod payload")
	m2 := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", data2))
	if status, _, body := publishFiles(t, prod, testTokenMyToken, m2, data2); status != 201 {
		t.Fatalf("prod publish status = %d body=%s", status, body)
	}
	status, _, body := prod.get("/p/mytoken/")
	expectError(t, status, body, 404, "not_found")
	status, _, body = prod.get("/manifests/mytoken/mac/stable/latest.json")
	expectError(t, status, body, 404, "not_found")
	status, _, body = prod.get("/api/v1/health")
	if status != 200 {
		t.Errorf("prod health status = %d body=%s", status, body)
	}
}
