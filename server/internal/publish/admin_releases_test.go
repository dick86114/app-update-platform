package publish

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func decodeRelease(t *testing.T, body []byte) Release {
	t.Helper()
	var r releaseResponse
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatalf("decode release response %q: %v", body, err)
	}
	return r.Release
}

func mustPublish(t *testing.T, env *testEnv, m testManifest, datas ...[]byte) {
	t.Helper()
	if status, _, body := publishFiles(t, env, testTokenMyToken, m, datas...); status != http.StatusCreated {
		t.Fatalf("publish %s/%s %s status=%d body=%s", m.Platform, m.Channel, m.Version, status, body)
	}
}

func TestAdminReleasesListSortingAndCorrupt(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	// mac stable 6.5.8, 6.5.9, 6.5.10 (semver order differs from lexicographic).
	for _, v := range []string{"6.5.8", "6.5.9", "6.5.10"} {
		data := []byte("mac stable " + v)
		m := macManifest(v, assetFor("arm64", "MyToken-"+v+"-arm64.dmg", data))
		mustPublish(t, env, m, data)
	}
	// mac other channels.
	for _, tc := range []struct{ channel, version string }{
		{"beta", "6.6.0-beta.1"},
		{"preview", "6.7.0-preview.1"},
		{"nightly", "6.8.0"},
	} {
		data := []byte("mac " + tc.channel + " " + tc.version)
		m := macManifest(tc.version, assetFor("arm64", "MyToken-"+tc.version+"-arm64.dmg", data))
		m.Channel = tc.channel
		mustPublish(t, env, m, data)
	}
	// android stable + beta.
	andData := []byte("android stable 6.5.8")
	mustPublish(t, env, androidManifest("6.5.8", 60508, "MyToken-6.5.8-android.apk", andData), andData)
	andBetaData := []byte("android beta 6.6.0-beta.1")
	andBeta := androidManifest("6.6.0-beta.1", 60600, "MyToken-6.6.0-beta.1-android.apk", andBetaData)
	andBeta.Channel = "beta"
	mustPublish(t, env, andBeta, andBetaData)

	// Corrupt and mismatched version manifests are skipped with a warning.
	versionsDir := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions")
	if err := os.WriteFile(filepath.Join(versionsDir, "9.9.9.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	valid, err := os.ReadFile(filepath.Join(versionsDir, "6.5.10.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionsDir, "9.9.8.json"), valid, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionsDir, "notaversion.json"), valid, 0o644); err != nil {
		t.Fatal(err)
	}

	res := env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("list releases status=%d body=%s", res.status, res.body)
	}
	var lr releasesResponse
	if err := json.Unmarshal(res.body, &lr); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if lr.Product != "mytoken" || lr.Profile.Product != "mytoken" || lr.Profile.Name != "MyToken" {
		t.Errorf("response identity/profile = %+v", lr)
	}
	type wantRel struct {
		platform, channel, version string
		isLatest                   bool
	}
	want := []wantRel{
		{"mac", "stable", "6.5.10", true},
		{"mac", "stable", "6.5.9", false},
		{"mac", "stable", "6.5.8", false},
		{"mac", "beta", "6.6.0-beta.1", true},
		{"mac", "preview", "6.7.0-preview.1", true},
		{"mac", "nightly", "6.8.0", true},
		{"android", "stable", "6.5.8", true},
		{"android", "beta", "6.6.0-beta.1", true},
	}
	if len(lr.Releases) != len(want) {
		t.Fatalf("got %d releases, want %d: %+v", len(lr.Releases), len(want), lr.Releases)
	}
	for i, w := range want {
		got := lr.Releases[i]
		if got.Platform != w.platform || got.Channel != w.channel || got.Version != w.version || got.IsLatest != w.isLatest {
			t.Errorf("release[%d] = %s/%s/%s latest=%v, want %s/%s/%s latest=%v",
				i, got.Platform, got.Channel, got.Version, got.IsLatest,
				w.platform, w.channel, w.version, w.isLatest)
		}
		if got.SchemaVersion != 1 || got.Product != "mytoken" || len(got.Assets) != 1 {
			t.Errorf("release[%d] manifest fields = %+v", i, got.Manifest)
		}
	}
	// Android versionCode is preserved in the flattened release object.
	if lr.Releases[6].VersionCode != 60508 {
		t.Errorf("android versionCode = %d", lr.Releases[6].VersionCode)
	}
	// JSON includes manifest fields and isLatest at the top level.
	var raw map[string]any
	if err := json.Unmarshal(res.body, &raw); err != nil {
		t.Fatal(err)
	}
	rel0 := raw["releases"].([]any)[0].(map[string]any)
	for _, key := range []string{"schemaVersion", "product", "platform", "channel", "version", "versionCode", "publishedAt", "notes", "mandatory", "minSupportedVersion", "releasePageURL", "assets", "isLatest"} {
		if _, ok := rel0[key]; !ok {
			t.Errorf("release JSON missing key %q", key)
		}
	}
	if logs := env.logs.String(); !strings.Contains(logs, "skipping corrupt version manifest") || !strings.Contains(logs, "skipping mismatched version manifest") {
		t.Error("expected warnings for corrupt/mismatched release manifests")
	}

	// /products releaseCount reflects the valid releases per product.
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("products status=%d body=%s", res.status, res.body)
	}
	var pl productsResponse
	if err := json.Unmarshal(res.body, &pl); err != nil {
		t.Fatal(err)
	}
	if len(pl.Products) != 2 || pl.Products[0].Product != "mytoken" || pl.Products[0].ReleaseCount != len(want) {
		t.Errorf("products = %+v", pl.Products)
	}
	if pl.Products[1].Product != "other" || pl.Products[1].ReleaseCount != 0 {
		t.Errorf("other product summary = %+v", pl.Products[1])
	}
}

func TestAdminReleaseGet(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	dataOld := []byte("mac 6.5.7")
	mOld := macManifest("6.5.7", assetFor("arm64", "MyToken-6.5.7-arm64.dmg", dataOld))
	mustPublish(t, env, mOld, dataOld)
	dataNew := []byte("mac 6.5.8")
	mNew := macManifest("6.5.8", assetFor("arm64", "MyToken-6.5.8-arm64.dmg", dataNew))
	mustPublish(t, env, mNew, dataNew)

	res := env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.8", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("get latest status=%d body=%s", res.status, res.body)
	}
	rel := decodeRelease(t, res.body)
	if rel.Version != "6.5.8" || !rel.IsLatest || rel.Product != "mytoken" {
		t.Errorf("release 6.5.8 = %+v", rel.Manifest)
	}
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.7", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("get old status=%d body=%s", res.status, res.body)
	}
	rel = decodeRelease(t, res.body)
	if rel.Version != "6.5.7" || rel.IsLatest {
		t.Errorf("release 6.5.7 isLatest = %v", rel.IsLatest)
	}

	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases/mac/stable/9.9.9", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "version_not_found")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases/ios/stable/6.5.8", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_platform")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_version")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/nope/releases/mac/stable/6.5.8", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "product_not_found")
}

func TestAdminReleasePatchMetadata(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	dataOld := []byte("mac 6.5.7 payload")
	mOld := macManifest("6.5.7", assetFor("arm64", "MyToken-6.5.7-arm64.dmg", dataOld))
	mOld.Historical = true
	mustPublish(t, env, mOld, dataOld)

	data := []byte("mac 6.5.8 payload")
	m := macManifest("6.5.8", assetFor("arm64", "MyToken-6.5.8-arm64.dmg", data))
	m.Notes = "old notes"
	m.MinSupportedVersion = strPtr("6.0.0")
	m.ReleasePageURL = "https://example.com/releases/v1"
	mustPublish(t, env, m, data)

	orig := env.versionManifest("mytoken", "mac", "stable", "6.5.8")
	origBytes := env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")

	res := env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.8", map[string]any{
		"notes":               "new notes\nline two",
		"mandatory":           true,
		"minSupportedVersion": "6.1.0",
		"releasePageURL":      "https://example.com/releases/v2",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("patch status=%d body=%s", res.status, res.body)
	}
	var pr releasePatchResponse
	if err := json.Unmarshal(res.body, &pr); err != nil {
		t.Fatalf("decode patch response: %v", err)
	}
	if pr.LandingURL != "/p/mytoken/" {
		t.Errorf("landingURL = %q", pr.LandingURL)
	}
	rel := pr.Release
	if rel.Notes != "new notes\nline two" || !rel.Mandatory || rel.MinSupportedVersion == nil || *rel.MinSupportedVersion != "6.1.0" || rel.ReleasePageURL != "https://example.com/releases/v2" {
		t.Errorf("patched release metadata = %+v", rel.Manifest)
	}
	if !rel.IsLatest {
		t.Error("6.5.8 should remain latest")
	}
	if rel.PublishedAt != orig.PublishedAt || rel.VersionCode != orig.VersionCode || len(rel.Assets) != 1 || rel.Assets[0] != orig.Assets[0] {
		t.Errorf("patch changed immutable fields:\n got %+v\nwant publishedAt=%s assets=%+v", rel.Manifest, orig.PublishedAt, orig.Assets)
	}
	// Disk: version manifest and latest.json both updated.
	versionBytes := env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")
	if !bytes.Contains(versionBytes, []byte(`"notes": "new notes\nline two"`)) || !bytes.Contains(versionBytes, []byte(`"mandatory": true`)) {
		t.Errorf("version manifest not updated:\n%s", versionBytes)
	}
	latestDisk := env.latest("mytoken", "mac", "stable")
	if latestDisk.Notes != "new notes\nline two" || !latestDisk.Mandatory || latestDisk.MinSupportedVersion == nil || *latestDisk.MinSupportedVersion != "6.1.0" || latestDisk.ReleasePageURL != "https://example.com/releases/v2" {
		t.Errorf("latest.json not updated: %+v", latestDisk)
	}
	if bytes.Equal(origBytes, env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")) {
		t.Error("version manifest bytes unchanged after patch")
	}
	// Landing page regenerated with new notes/links.
	html := env.landingHTML("mytoken")
	if !strings.Contains(html, "new notes") || !strings.Contains(html, "line two") || strings.Contains(html, "old notes") {
		t.Error("landing page not regenerated with patched notes")
	}
	if !strings.Contains(html, "https://example.com/releases/v2") {
		t.Error("landing page missing patched releasePageURL")
	}
	// GET single release reflects the patch.
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.8", nil, []*http.Cookie{cookie})
	if res.status != 200 || decodeRelease(t, res.body).Notes != "new notes\nline two" {
		t.Errorf("GET after patch = %d %s", res.status, res.body)
	}

	// Clearing optional fields.
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.8", map[string]any{
		"mandatory":           false,
		"minSupportedVersion": "",
		"releasePageURL":      "",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("clear patch status=%d body=%s", res.status, res.body)
	}
	rel = decodeRelease(t, res.body)
	if rel.Mandatory || rel.MinSupportedVersion != nil || rel.ReleasePageURL != "" {
		t.Errorf("fields not cleared: %+v", rel.Manifest)
	}
	diskJSON := string(env.readFile("manifests", "mytoken", "mac", "stable", "latest.json"))
	if !strings.Contains(diskJSON, `"minSupportedVersion": null`) || !strings.Contains(diskJSON, `"releasePageURL": ""`) {
		t.Errorf("cleared fields not serialized as null/empty:\n%s", diskJSON)
	}
	if strings.Contains(env.landingHTML("mytoken"), "查看发布说明") {
		t.Error("cleared releasePageURL still rendered on landing page")
	}

	// Patching a non-latest version updates its version manifest only.
	latestBefore := env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.7", map[string]any{
		"notes": "historical notes updated",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("patch historical status=%d body=%s", res.status, res.body)
	}
	rel = decodeRelease(t, res.body)
	if rel.IsLatest || rel.Notes != "historical notes updated" {
		t.Errorf("historical patch = %+v", rel.Manifest)
	}
	if !bytes.Equal(latestBefore, env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")) {
		t.Error("patching a non-latest release changed latest.json")
	}
	if got := env.versionManifest("mytoken", "mac", "stable", "6.5.7"); got.Notes != "historical notes updated" {
		t.Errorf("historical version manifest not updated: %+v", got)
	}

	// Empty patch is a no-op success.
	before := env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.8", map[string]any{}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Errorf("empty patch status=%d body=%s", res.status, res.body)
	}
	if !bytes.Equal(before, env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")) {
		t.Error("empty patch changed manifest bytes")
	}

	env.assertTmpEmpty()
}

func TestAdminReleasePatchValidationErrors(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	dataA := []byte("arm64 payload for validation tests")
	dataB := []byte("x86_64 payload for validation tests")
	m := macManifest("6.5.8",
		assetFor("arm64", "App-6.5.8-arm64.dmg", dataA),
		assetFor("x86_64", "App-6.5.8-x86_64.zip", dataB),
	)
	mustPublish(t, env, m, dataA, dataB)

	manifestBefore := env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")
	latestBefore := env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")
	landingBefore := env.landingHTML("mytoken")
	filesBefore := listDirNames(t, filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", "6.5.8"))
	path := "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.8"

	fullAssets := func(mod func(a *assetPatchJSON)) []assetPatchJSON {
		arr := []assetPatchJSON{
			{Arch: "arm64", Filename: strPtr("App-6.5.8-arm64.dmg")},
			{Arch: "x86_64", Filename: strPtr("App-6.5.8-x86_64.zip")},
		}
		if mod != nil {
			mod(&arr[0])
		}
		return arr
	}

	cases := []struct {
		name string
		body any
		code string
	}{
		{"notes too long", map[string]any{"notes": strings.Repeat("x", env.cfg.MaxNotesBytes+1)}, "invalid_notes"},
		{"msv equal version", map[string]any{"minSupportedVersion": "6.5.8"}, "invalid_min_supported_version"},
		{"msv greater", map[string]any{"minSupportedVersion": "9.0.0"}, "invalid_min_supported_version"},
		{"msv invalid", map[string]any{"minSupportedVersion": "latest"}, "invalid_min_supported_version"},
		{"release url javascript", map[string]any{"releasePageURL": "javascript:alert(1)"}, "invalid_release_page_url"},
		{"release url relative", map[string]any{"releasePageURL": "/releases/v1"}, "invalid_release_page_url"},
		{"release url userinfo", map[string]any{"releasePageURL": "https://u:p@example.com/x"}, "invalid_release_page_url"},
		{"assets empty", map[string]any{"assets": []assetPatchJSON{}}, "invalid_assets"},
		{"assets missing arch", map[string]any{"assets": []assetPatchJSON{{Arch: "arm64", Filename: strPtr("App-6.5.8-arm64.dmg")}}}, "invalid_assets"},
		{"assets unknown arch", map[string]any{"assets": []assetPatchJSON{
			{Arch: "arm64", Filename: strPtr("App-6.5.8-arm64.dmg")},
			{Arch: "universal", Filename: strPtr("App-6.5.8-universal.dmg")},
		}}, "invalid_assets"},
		{"assets duplicate arch", map[string]any{"assets": []assetPatchJSON{
			{Arch: "arm64", Filename: strPtr("App-6.5.8-arm64.dmg")},
			{Arch: "arm64", Filename: strPtr("App-6.5.8-arm64b.dmg")},
		}}, "invalid_arch"},
		{"filename traversal", map[string]any{"assets": fullAssets(func(a *assetPatchJSON) { a.Filename = strPtr("../evil.dmg") })}, "invalid_filename"},
		{"filename hidden", map[string]any{"assets": fullAssets(func(a *assetPatchJSON) { a.Filename = strPtr(".hidden.dmg") })}, "invalid_filename"},
		{"filename space", map[string]any{"assets": fullAssets(func(a *assetPatchJSON) { a.Filename = strPtr("my app.dmg") })}, "invalid_filename"},
		{"filename wrong ext", map[string]any{"assets": fullAssets(func(a *assetPatchJSON) { a.Filename = strPtr("App-6.5.8-arm64.exe") })}, "invalid_filename"},
		{"filename extension changed", map[string]any{"assets": fullAssets(func(a *assetPatchJSON) { a.Filename = strPtr("App-6.5.8-arm64.zip") })}, "invalid_filename"},
		{"displayName too long", map[string]any{"assets": fullAssets(func(a *assetPatchJSON) { a.DisplayName = strPtr(strings.Repeat("d", 81)) })}, "invalid_display_name"},
		{"displayName newline", map[string]any{"assets": fullAssets(func(a *assetPatchJSON) { a.DisplayName = strPtr("a\nb") })}, "invalid_display_name"},
		{"notes valid but asset invalid is atomic", map[string]any{
			"notes":  "SHOULD-NOT-APPLY",
			"assets": fullAssets(func(a *assetPatchJSON) { a.Filename = strPtr("bad name.dmg") }),
		}, "invalid_filename"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := env.apiJSON(t, http.MethodPatch, path, tc.body, []*http.Cookie{cookie})
			expectError(t, res.status, res.body, http.StatusBadRequest, tc.code)
		})
	}

	// Malformed JSON and wrong content type.
	res := env.apiReq(t, http.MethodPatch, path, strings.NewReader("{bad"), "application/json", []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_request")
	res = env.apiReq(t, http.MethodPatch, path, strings.NewReader(`{"notes":"x"}`), "text/plain", []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusUnsupportedMediaType, "unsupported_media_type")

	// Nothing was modified by any rejected request.
	if !bytes.Equal(manifestBefore, env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")) {
		t.Error("rejected patches modified the version manifest")
	}
	if !bytes.Equal(latestBefore, env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")) {
		t.Error("rejected patches modified latest.json")
	}
	if got := env.landingHTML("mytoken"); got != landingBefore {
		t.Error("rejected patches modified the landing page")
	}
	if got := listDirNames(t, filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", "6.5.8")); strings.Join(got, ",") != strings.Join(filesBefore, ",") {
		t.Errorf("rejected patches changed files: %v -> %v", filesBefore, got)
	}
	env.assertTmpEmpty()

	// duplicate_filename: two architectures targeting the same filename (only
	// possible when both assets share the same extension).
	dupDataA := []byte("dmg a")
	dupDataB := []byte("dmg b")
	dupM := macManifest("1.0.0",
		assetFor("arm64", "A-1.0.0.dmg", dupDataA),
		assetFor("x86_64", "B-1.0.0.dmg", dupDataB),
	)
	mustPublish(t, env, dupM, dupDataA, dupDataB)
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/1.0.0", map[string]any{
		"assets": []assetPatchJSON{
			{Arch: "arm64", Filename: strPtr("same.dmg")},
			{Arch: "x86_64", Filename: strPtr("same.dmg")},
		},
	}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "duplicate_filename")

	// Missing release / invalid path segments.
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/9.9.9", map[string]any{"notes": "x"}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "version_not_found")
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/ios/stable/6.5.8", map[string]any{"notes": "x"}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_platform")
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5", map[string]any{"notes": "x"}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_version")
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/nope/releases/mac/stable/6.5.8", map[string]any{"notes": "x"}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "product_not_found")
}

func listDirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestAdminReleasePatchRename(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	dataArm := []byte("arm64 original bytes 0123456789")
	dataIntel := []byte("x86_64 original bytes abcdefghijklmnopqrstuvwxyz")
	m := macManifest("6.5.8",
		assetFor("arm64", "MyToken-6.5.8-arm64.dmg", dataArm),
		assetFor("x86_64", "MyToken-6.5.8-x86_64.dmg", dataIntel),
	)
	m.Notes = "release notes"
	mustPublish(t, env, m, dataArm, dataIntel)

	versionDir := filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", "6.5.8")
	path := "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.8"

	patch := map[string]any{
		"assets": []map[string]any{
			{"arch": "arm64", "filename": "MyToken-6.5.8-mac-arm64.dmg", "displayName": "macOS · Apple Silicon (arm64)"},
			{"arch": "x86_64", "filename": "MyToken-6.5.8-x86_64.dmg", "displayName": "macOS · Intel (x86_64)"},
		},
	}
	res := env.apiJSON(t, http.MethodPatch, path, patch, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("rename patch status=%d body=%s", res.status, res.body)
	}
	var pr releasePatchResponse
	if err := json.Unmarshal(res.body, &pr); err != nil {
		t.Fatal(err)
	}
	rel := pr.Release
	if !rel.IsLatest || pr.LandingURL != "/p/mytoken/" || len(rel.Assets) != 2 {
		t.Fatalf("rename response = %+v", pr)
	}
	newArmName := "MyToken-6.5.8-mac-arm64.dmg"
	wantNewURL := testBaseURL + "/files/mytoken/mac/6.5.8/" + newArmName
	if rel.Assets[0].Filename != newArmName || rel.Assets[0].URL != wantNewURL || rel.Assets[0].DisplayName != "macOS · Apple Silicon (arm64)" {
		t.Errorf("renamed arm64 asset = %+v", rel.Assets[0])
	}
	if rel.Assets[0].SHA256 != sha256Hex(dataArm) || rel.Assets[0].Size != int64(len(dataArm)) {
		t.Errorf("rename changed sha/size: %+v", rel.Assets[0])
	}
	if rel.Assets[1].Filename != "MyToken-6.5.8-x86_64.dmg" || rel.Assets[1].DisplayName != "macOS · Intel (x86_64)" || rel.Assets[1].URL != testBaseURL+"/files/mytoken/mac/6.5.8/MyToken-6.5.8-x86_64.dmg" {
		t.Errorf("unchanged x86_64 asset = %+v", rel.Assets[1])
	}

	// New path exists with the original content and 0644; old path is kept as
	// a compatibility alias with the same content.
	newPath := filepath.Join(versionDir, newArmName)
	oldPath := filepath.Join(versionDir, "MyToken-6.5.8-arm64.dmg")
	if got, err := os.ReadFile(newPath); err != nil || !bytes.Equal(got, dataArm) {
		t.Errorf("new file missing or wrong content: %v", err)
	}
	if info, err := os.Stat(newPath); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("new file mode = %v err=%v", info.Mode().Perm(), err)
	}
	if got, err := os.ReadFile(oldPath); err != nil || !bytes.Equal(got, dataArm) {
		t.Errorf("old alias missing or wrong content: %v", err)
	}
	// Both old and new URLs are served by the static read path.
	for _, u := range []string{
		"/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg",
		"/files/mytoken/mac/6.5.8/" + newArmName,
	} {
		status, _, body := env.get(u)
		if status != 200 || !bytes.Equal(body, dataArm) {
			t.Errorf("GET %s status=%d len=%d", u, status, len(body))
		}
	}

	// Version manifest, latest.json and landing page are updated.
	vm := env.versionManifest("mytoken", "mac", "stable", "6.5.8")
	if vm.Assets[0].Filename != newArmName || vm.Assets[0].URL != wantNewURL || vm.Assets[0].DisplayName != "macOS · Apple Silicon (arm64)" {
		t.Errorf("version manifest not updated: %+v", vm.Assets[0])
	}
	if !bytes.Equal(env.readFile("manifests", "mytoken", "mac", "stable", "latest.json"), env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")) {
		t.Error("latest.json differs from version manifest after rename")
	}
	html := env.landingHTML("mytoken")
	for _, want := range []string{newArmName, "下载 macOS · Apple Silicon (arm64)", "下载 macOS · Intel (x86_64)"} {
		if !strings.Contains(html, want) {
			t.Errorf("landing missing %q after rename", want)
		}
	}
	if strings.Contains(html, "MyToken-6.5.8-arm64.dmg") {
		t.Error("landing still shows the old filename")
	}
	// New URL from the manifest is reachable.
	status, _, body := env.get(urlPath(t, wantNewURL))
	if status != 200 || !bytes.Equal(body, dataArm) {
		t.Errorf("GET new manifest URL status=%d", status)
	}

	// Renaming back to the original name reuses the existing alias with the
	// same sha (no conflict, no data loss).
	res = env.apiJSON(t, http.MethodPatch, path, map[string]any{
		"assets": []map[string]any{
			{"arch": "arm64", "filename": "MyToken-6.5.8-arm64.dmg", "displayName": "macOS · Apple Silicon (arm64)"},
			{"arch": "x86_64", "filename": "MyToken-6.5.8-x86_64.dmg", "displayName": "macOS · Intel (x86_64)"},
		},
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("rename-back status=%d body=%s", res.status, res.body)
	}
	rel = decodeRelease(t, res.body)
	if rel.Assets[0].Filename != "MyToken-6.5.8-arm64.dmg" || rel.Assets[0].URL != testBaseURL+"/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg" {
		t.Errorf("rename back asset = %+v", rel.Assets[0])
	}
	for _, p := range []string{oldPath, newPath} {
		if got, err := os.ReadFile(p); err != nil || !bytes.Equal(got, dataArm) {
			t.Errorf("file %s missing after rename-back: %v", filepath.Base(p), err)
		}
	}

	// Renaming onto an existing file with different content is rejected with
	// 409 file_conflict and leaves everything untouched. The other arch is
	// given a distinct new name so only the on-disk conflict applies.
	manifestBefore := env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")
	filesBefore := listDirNames(t, versionDir)
	res = env.apiJSON(t, http.MethodPatch, path, map[string]any{
		"assets": []map[string]any{
			{"arch": "arm64", "filename": "MyToken-6.5.8-x86_64.dmg", "displayName": "macOS · Apple Silicon (arm64)"},
			{"arch": "x86_64", "filename": "MyToken-6.5.8-x86_64-new.dmg", "displayName": "macOS · Intel (x86_64)"},
		},
	}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusConflict, "file_conflict")
	if !bytes.Equal(manifestBefore, env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")) {
		t.Error("conflicting rename modified manifest")
	}
	if got := listDirNames(t, versionDir); strings.Join(got, ",") != strings.Join(filesBefore, ",") {
		t.Errorf("conflicting rename changed files: %v -> %v", filesBefore, got)
	}

	// Validation failure mixed with a rename candidate is atomic.
	filesBefore = listDirNames(t, versionDir)
	res = env.apiJSON(t, http.MethodPatch, path, map[string]any{
		"notes": "SHOULD-NOT-APPLY",
		"assets": []map[string]any{
			{"arch": "arm64", "filename": "new-name.dmg", "displayName": "bad\nname"},
			{"arch": "x86_64", "filename": "MyToken-6.5.8-x86_64.dmg", "displayName": "macOS · Intel (x86_64)"},
		},
	}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_display_name")
	if !bytes.Equal(manifestBefore, env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")) {
		t.Error("failed rename patch modified manifest")
	}
	if got := listDirNames(t, versionDir); strings.Join(got, ",") != strings.Join(filesBefore, ",") {
		t.Errorf("failed rename patch changed files: %v -> %v", filesBefore, got)
	}
	env.assertTmpEmpty()

	// Missing source file for a rename is reported as 409 file_missing and
	// leaves the manifest untouched.
	if err := os.Remove(filepath.Join(versionDir, "MyToken-6.5.8-arm64.dmg")); err != nil {
		t.Fatal(err)
	}
	res = env.apiJSON(t, http.MethodPatch, path, map[string]any{
		"assets": []map[string]any{
			{"arch": "arm64", "filename": "Brand-New-Name.dmg", "displayName": "macOS · Apple Silicon (arm64)"},
			{"arch": "x86_64", "filename": "MyToken-6.5.8-x86_64.dmg", "displayName": "macOS · Intel (x86_64)"},
		},
	}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusConflict, "file_missing")
	if !bytes.Equal(manifestBefore, env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")) {
		t.Error("file_missing rename modified manifest")
	}
	if _, err := os.Stat(filepath.Join(versionDir, "Brand-New-Name.dmg")); !os.IsNotExist(err) {
		t.Error("file_missing rename created a target file")
	}
	env.assertTmpEmpty()
}

func TestAdminReleaseRenameCrossChannelAndNonLatest(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	// Shared version 2.0.0 exists on stable and beta with identical content.
	data := []byte("shared 2.0.0 payload")
	mStable := macManifest("2.0.0", assetFor("arm64", "App-2.0.0.dmg", data))
	mStable.Notes = "shared notes"
	mustPublish(t, env, mStable, data)
	mBeta := macManifest("2.0.0", assetFor("arm64", "App-2.0.0.dmg", data))
	mBeta.Channel = "beta"
	mBeta.Notes = "shared notes"
	mustPublish(t, env, mBeta, data)
	// Historical 1.0.0 stable release (latest remains 2.0.0).
	dataOld := []byte("historical 1.0.0 payload")
	mOld := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", dataOld))
	mOld.Historical = true
	mustPublish(t, env, mOld, dataOld)

	// Rename on stable propagates to beta's version manifest and latest.json.
	res := env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/2.0.0", map[string]any{
		"assets": []map[string]any{
			{"arch": "arm64", "filename": "App-2.0.0-renamed.dmg", "displayName": "macOS · Shared"},
		},
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("cross-channel rename status=%d body=%s", res.status, res.body)
	}
	wantURL := testBaseURL + "/files/mytoken/mac/2.0.0/App-2.0.0-renamed.dmg"
	for _, ch := range []string{"stable", "beta"} {
		vm := env.versionManifest("mytoken", "mac", ch, "2.0.0")
		if vm.Assets[0].Filename != "App-2.0.0-renamed.dmg" || vm.Assets[0].URL != wantURL {
			t.Errorf("%s version manifest not updated: %+v", ch, vm.Assets[0])
		}
		if vm.Notes != "shared notes" {
			t.Errorf("%s notes changed: %q", ch, vm.Notes)
		}
		latest := env.latest("mytoken", "mac", ch)
		if latest.Version != "2.0.0" || latest.Assets[0].Filename != "App-2.0.0-renamed.dmg" || latest.Assets[0].URL != wantURL {
			t.Errorf("%s latest not updated: %+v", ch, latest)
		}
		if !bytes.Equal(
			env.readFile("manifests", "mytoken", "mac", ch, "latest.json"),
			env.readFile("manifests", "mytoken", "mac", ch, "versions", "2.0.0.json"),
		) {
			t.Errorf("%s latest.json differs from version manifest", ch)
		}
	}
	// Beta's displayName was not patched (metadata is per channel), while its
	// filename/URL follow the shared file.
	betaVM := env.versionManifest("mytoken", "mac", "beta", "2.0.0")
	if betaVM.Assets[0].DisplayName != "" {
		t.Errorf("beta displayName should not be changed by stable patch: %q", betaVM.Assets[0].DisplayName)
	}
	for _, u := range []string{"/files/mytoken/mac/2.0.0/App-2.0.0.dmg", "/files/mytoken/mac/2.0.0/App-2.0.0-renamed.dmg"} {
		if status, _, body := env.get(u); status != 200 || !bytes.Equal(body, data) {
			t.Errorf("GET %s status=%d", u, status)
		}
	}

	// Renaming the non-latest historical version updates only its manifest.
	latestBefore := env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/1.0.0", map[string]any{
		"assets": []map[string]any{
			{"arch": "arm64", "filename": "App-1.0.0-renamed.dmg"},
		},
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("historical rename status=%d body=%s", res.status, res.body)
	}
	rel := decodeRelease(t, res.body)
	if rel.IsLatest || rel.Assets[0].Filename != "App-1.0.0-renamed.dmg" {
		t.Errorf("historical rename release = %+v", rel.Manifest)
	}
	if !bytes.Equal(latestBefore, env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")) {
		t.Error("renaming a non-latest release changed latest.json")
	}
	if got := env.versionManifest("mytoken", "mac", "stable", "1.0.0"); got.Assets[0].Filename != "App-1.0.0-renamed.dmg" {
		t.Errorf("historical version manifest not updated: %+v", got.Assets[0])
	}
	if status, _, body := env.get("/files/mytoken/mac/1.0.0/App-1.0.0.dmg"); status != 200 || !bytes.Equal(body, dataOld) {
		t.Errorf("old historical URL status=%d", status)
	}
	if status, _, body := env.get("/files/mytoken/mac/1.0.0/App-1.0.0-renamed.dmg"); status != 200 || !bytes.Equal(body, dataOld) {
		t.Errorf("new historical URL status=%d", status)
	}
	env.assertTmpEmpty()
}

func TestAdminRollback(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	dataOld := []byte("mac 6.5.7 rollback payload")
	mOld := macManifest("6.5.7", assetFor("arm64", "MyToken-6.5.7-arm64.dmg", dataOld))
	mOld.Notes = "NOTES-657"
	mustPublish(t, env, mOld, dataOld)
	dataNew := []byte("mac 6.5.8 rollback payload")
	mNew := macManifest("6.5.8", assetFor("arm64", "MyToken-6.5.8-arm64.dmg", dataNew))
	mNew.Notes = "NOTES-658"
	mustPublish(t, env, mNew, dataNew)

	res := env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/rollback", map[string]string{
		"platform": "mac", "channel": "stable", "version": "6.5.7",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("rollback status=%d body=%s", res.status, res.body)
	}
	var rr adminRollbackResponse
	if err := json.Unmarshal(res.body, &rr); err != nil {
		t.Fatalf("decode rollback response: %v", err)
	}
	if rr.Version != "6.5.7" || rr.Product != "mytoken" || rr.Manifest.Notes != "NOTES-657" {
		t.Errorf("rollback manifest = %+v", rr.Manifest)
	}
	if rr.LandingURL != "/p/mytoken/" {
		t.Errorf("rollback landingURL = %q", rr.LandingURL)
	}
	// Response carries the same top-level manifest fields as the publish API.
	var raw map[string]any
	if err := json.Unmarshal(res.body, &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"schemaVersion", "product", "platform", "channel", "version", "publishedAt", "notes", "assets", "landingURL"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("rollback response missing key %q", key)
		}
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "6.5.7" {
		t.Errorf("latest after rollback = %q", got.Version)
	}
	html := env.landingHTML("mytoken")
	if !strings.Contains(html, "正式版 v6.5.7") || !strings.Contains(html, "NOTES-657") || strings.Contains(html, "NOTES-658") {
		t.Error("landing page not regenerated after rollback")
	}
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.7", nil, []*http.Cookie{cookie})
	if rel := decodeRelease(t, res.body); !rel.IsLatest {
		t.Error("rolled back version should be latest")
	}
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.8", nil, []*http.Cookie{cookie})
	if rel := decodeRelease(t, res.body); rel.IsLatest {
		t.Error("previous version should no longer be latest")
	}

	// explicit product matching the URL product is accepted
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/rollback", map[string]string{
		"product": "mytoken", "platform": "mac", "channel": "stable", "version": "6.5.8",
	}, []*http.Cookie{cookie})
	if res.status != 200 || decodeRollbackVersion(t, res.body) != "6.5.8" {
		t.Errorf("rollback with matching product = %d %s", res.status, res.body)
	}

	// errors
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/rollback", map[string]string{
		"platform": "mac", "channel": "stable", "version": "9.9.9",
	}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "version_not_found")
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/rollback", map[string]string{
		"product": "other", "platform": "mac", "channel": "stable", "version": "6.5.7",
	}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusForbidden, "forbidden_product")
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/rollback", map[string]string{
		"platform": "ios", "channel": "stable", "version": "6.5.7",
	}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_platform")
	res = env.apiReq(t, http.MethodPost, "/api/v1/admin/products/mytoken/rollback", strings.NewReader("{bad"), "application/json", []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_request")
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/nope/rollback", map[string]string{
		"platform": "mac", "channel": "stable", "version": "6.5.7",
	}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "product_not_found")

	env.assertTmpEmpty()
}

func decodeRollbackVersion(t *testing.T, body []byte) string {
	t.Helper()
	var rr adminRollbackResponse
	if err := json.Unmarshal(body, &rr); err != nil {
		t.Fatalf("decode rollback response: %v", err)
	}
	return rr.Version
}
