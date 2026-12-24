package publish

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dick86114/app-update-platform/server/internal/config"
)

func adminPublishFields(over map[string]string) map[string]string {
	f := map[string]string{
		"platform": "mac",
		"channel":  "stable",
		"version":  "6.5.8",
		"arch":     "arm64",
	}
	for k, v := range over {
		if v == "__delete__" {
			delete(f, k)
			continue
		}
		f[k] = v
	}
	return f
}

func TestAdminPublishMacHappyPath(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	data := []byte("admin published dmg payload 0123456789")
	res := env.adminMultipart(t, "/api/v1/admin/products/mytoken/publish", cookie, adminMultipartOpts{
		fields: adminPublishFields(map[string]string{
			"notes":               "Admin notes & <b>tag</b>\nsecond line",
			"mandatory":           "true",
			"minSupportedVersion": "6.0.0",
			"releasePageURL":      "https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
			"displayName":         "macOS · 自定义安装包",
			"allowReplace":        "false",
		}),
		fileName: "MyToken-6.5.8-arm64.dmg",
		fileData: data,
	})
	if res.status != http.StatusCreated {
		t.Fatalf("admin publish status=%d body=%s", res.status, res.body)
	}
	resp := decodePublishResponse(t, res.body)
	if resp.Product != "mytoken" || resp.Platform != "mac" || resp.Channel != "stable" || resp.Version != "6.5.8" {
		t.Errorf("publish response identity = %+v", resp)
	}
	wantLatest := testBaseURL + "/manifests/mytoken/mac/stable/latest.json"
	wantVersion := testBaseURL + "/manifests/mytoken/mac/stable/versions/6.5.8.json"
	wantFile := testBaseURL + "/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg"
	if resp.ManifestURL != wantLatest || resp.VersionManifestURL != wantVersion || resp.LandingURL != testBaseURL+"/p/mytoken/" {
		t.Errorf("publish response URLs = %+v", resp)
	}
	if len(resp.Assets) != 1 {
		t.Fatalf("assets = %d", len(resp.Assets))
	}
	gotAsset := resp.Assets[0]
	if gotAsset.Arch != "arm64" || gotAsset.Filename != "MyToken-6.5.8-arm64.dmg" || gotAsset.URL != wantFile ||
		gotAsset.SHA256 != sha256Hex(data) || gotAsset.Size != int64(len(data)) || gotAsset.DisplayName != "macOS · 自定义安装包" {
		t.Errorf("asset = %+v", gotAsset)
	}

	// Files and manifests on disk.
	if got := env.readFile("files", "mytoken", "mac", "6.5.8", "MyToken-6.5.8-arm64.dmg"); !bytes.Equal(got, data) {
		t.Error("stored file content mismatch")
	}
	if info, err := os.Stat(filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", "6.5.8", "MyToken-6.5.8-arm64.dmg")); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("stored file mode = %v err=%v", info.Mode().Perm(), err)
	}
	vm := env.versionManifest("mytoken", "mac", "stable", "6.5.8")
	if vm.Notes != "Admin notes & <b>tag</b>\nsecond line" || !vm.Mandatory || vm.MinSupportedVersion == nil || *vm.MinSupportedVersion != "6.0.0" ||
		vm.ReleasePageURL != "https://github.com/dick86114/MyToken/releases/tag/v6.5.8" {
		t.Errorf("manifest metadata = %+v", vm)
	}
	if len(vm.Assets) != 1 || vm.Assets[0].DisplayName != "macOS · 自定义安装包" || vm.Assets[0].URL != wantFile {
		t.Errorf("manifest assets = %+v", vm.Assets)
	}
	if !bytes.Equal(env.readFile("manifests", "mytoken", "mac", "stable", "latest.json"), env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.8.json")) {
		t.Error("latest.json differs from version manifest")
	}

	// Landing page regenerated with displayName, escaped notes and release link.
	html := env.landingHTML("mytoken")
	for _, want := range []string{
		"MyToken", "v6.5.8", "MyToken-6.5.8-arm64.dmg",
		"macOS · 自定义安装包", "下载 macOS · 自定义安装包",
		"Admin notes &amp; &lt;b&gt;tag&lt;/b&gt;",
		"https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing missing %q", want)
		}
	}
	if strings.Contains(html, "<b>tag</b>") {
		t.Error("notes not escaped in landing page")
	}
	if !strings.Contains(html, sha256Hex(data)) {
		t.Error("landing missing full sha256")
	}

	// Static reads work for the admin-published release.
	status, _, body := env.get("/manifests/mytoken/mac/stable/latest.json")
	if status != 200 || !bytes.Contains(body, []byte(`"version": "6.5.8"`)) {
		t.Errorf("latest read status=%d body=%s", status, body)
	}
	status, _, body = env.get("/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg")
	if status != 200 || !bytes.Equal(body, data) {
		t.Errorf("file read status=%d", status)
	}
	env.assertTmpEmpty()
}

func TestAdminPublishIdempotentConflictAndReplace(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	dataA := []byte("admin publish version A content")
	fields := adminPublishFields(map[string]string{"notes": "notes A"})
	res := env.adminMultipart(t, "/api/v1/admin/products/mytoken/publish", cookie, adminMultipartOpts{fields: fields, fileName: "App-6.5.8.dmg", fileData: dataA})
	if res.status != 201 {
		t.Fatalf("first publish status=%d body=%s", res.status, res.body)
	}
	publishedAt := env.versionManifest("mytoken", "mac", "stable", "6.5.8").PublishedAt

	// Identical re-publish is idempotent (200, original publishedAt kept).
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/publish", cookie, adminMultipartOpts{fields: fields, fileName: "App-6.5.8.dmg", fileData: dataA})
	if res.status != 200 {
		t.Fatalf("idempotent publish status=%d body=%s", res.status, res.body)
	}
	if got := env.versionManifest("mytoken", "mac", "stable", "6.5.8"); got.PublishedAt != publishedAt {
		t.Errorf("publishedAt changed on idempotent publish: %q -> %q", publishedAt, got.PublishedAt)
	}

	// Different content without allowReplace is a version conflict.
	dataB := []byte("admin publish version B content different")
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/publish", cookie, adminMultipartOpts{fields: fields, fileName: "App-6.5.8.dmg", fileData: dataB})
	expectError(t, res.status, res.body, http.StatusConflict, "version_conflict")
	if got := env.readFile("files", "mytoken", "mac", "6.5.8", "App-6.5.8.dmg"); !bytes.Equal(got, dataA) {
		t.Error("conflicting publish changed the stored file")
	}

	// allowReplace=true replaces content atomically and returns 201.
	replaceFields := adminPublishFields(map[string]string{"notes": "notes B", "allowReplace": "true"})
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/publish", cookie, adminMultipartOpts{fields: replaceFields, fileName: "App-6.5.8.dmg", fileData: dataB})
	if res.status != 201 {
		t.Fatalf("replace publish status=%d body=%s", res.status, res.body)
	}
	resp := decodePublishResponse(t, res.body)
	if len(resp.Assets) != 1 || resp.Assets[0].SHA256 != sha256Hex(dataB) || resp.Assets[0].Size != int64(len(dataB)) {
		t.Errorf("replaced asset = %+v", resp.Assets)
	}
	if got := env.readFile("files", "mytoken", "mac", "6.5.8", "App-6.5.8.dmg"); !bytes.Equal(got, dataB) {
		t.Error("replaced file content mismatch")
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Notes != "notes B" || got.Assets[0].SHA256 != sha256Hex(dataB) {
		t.Errorf("latest after replace = %+v", got)
	}
	if !strings.Contains(env.landingHTML("mytoken"), "notes B") {
		t.Error("landing page not regenerated after replace")
	}

	// Invalid boolean form value.
	badFields := adminPublishFields(map[string]string{"version": "6.5.9", "allowReplace": "maybe"})
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/publish", cookie, adminMultipartOpts{fields: badFields, fileName: "App-6.5.9.dmg", fileData: []byte("x")})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_field")
	env.assertTmpEmpty()
}

func TestAdminPublishAndroidAndUnknownFields(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	andData := []byte("android apk payload from admin")
	fields := map[string]string{
		"platform":    "android",
		"channel":     "stable",
		"version":     "6.5.8",
		"versionCode": "60508",
		"notes":       "Android admin notes",
		"displayName": "Android 通用安装包",
		// Unknown fields (including historical/product) must be ignored and
		// never override the URL product or move latest semantics.
		"historical": "true",
		"product":    "other",
		"unknown":    "ignored",
	}
	res := env.adminMultipart(t, "/api/v1/admin/products/mytoken/publish", cookie, adminMultipartOpts{
		fields: fields, fileName: "MyToken-6.5.8-android.apk", fileData: andData,
	})
	if res.status != 201 {
		t.Fatalf("android admin publish status=%d body=%s", res.status, res.body)
	}
	resp := decodePublishResponse(t, res.body)
	if resp.Product != "mytoken" || resp.Platform != "android" || len(resp.Assets) != 1 || resp.Assets[0].Arch != "universal" {
		t.Errorf("android publish response = %+v", resp)
	}
	vm := env.versionManifest("mytoken", "android", "stable", "6.5.8")
	if vm.VersionCode != 60508 || vm.Assets[0].DisplayName != "Android 通用安装包" {
		t.Errorf("android manifest = %+v", vm)
	}
	// The URL product was used: other product has no releases.
	if entries, err := os.ReadDir(filepath.Join(env.cfg.DataDir, "manifests")); err == nil {
		for _, e := range entries {
			if e.Name() == "other" {
				t.Error("admin publish wrote to the form-provided product instead of URL product")
			}
		}
	}
	if got := env.latest("mytoken", "android", "stable"); got.Version != "6.5.8" {
		t.Errorf("android latest = %+v", got)
	}
	html := env.landingHTML("mytoken")
	for _, want := range []string{"Android", "下载 Android 通用安装包", "手机扫码下载 APK", "data:image/png;base64,", "versionCode 60508"} {
		if !strings.Contains(html, want) {
			t.Errorf("android landing missing %q", want)
		}
	}

	// Android validation errors.
	badAndroid := map[string]struct {
		fields map[string]string
		file   string
		code   string
	}{
		"missing versionCode": {
			map[string]string{"platform": "android", "version": "6.5.9"},
			"App-6.5.9.apk", "invalid_version_code",
		},
		"non numeric versionCode": {
			map[string]string{"platform": "android", "version": "6.5.9", "versionCode": "abc"},
			"App-6.5.9.apk", "invalid_version_code",
		},
		"zero versionCode": {
			map[string]string{"platform": "android", "version": "6.5.9", "versionCode": "0"},
			"App-6.5.9.apk", "invalid_version_code",
		},
		"wrong arch": {
			map[string]string{"platform": "android", "version": "6.5.9", "versionCode": "1", "arch": "arm64"},
			"App-6.5.9.apk", "invalid_arch",
		},
		"wrong extension": {
			map[string]string{"platform": "android", "version": "6.5.9", "versionCode": "1"},
			"App-6.5.9.dmg", "invalid_filename",
		},
	}
	for name, tc := range badAndroid {
		res := env.adminMultipart(t, "/api/v1/admin/products/mytoken/publish", cookie, adminMultipartOpts{
			fields: tc.fields, fileName: tc.file, fileData: []byte("android bad " + name),
		})
		if res.status != 400 {
			t.Errorf("%s: status=%d body=%s", name, res.status, res.body)
			continue
		}
		if e := decodeError(t, res.body); e.Error != tc.code {
			t.Errorf("%s: code=%q want %q", name, e.Error, tc.code)
		}
	}
	env.assertTmpEmpty()
}

func TestAdminPublishValidationAndUploadErrors(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)
	path := "/api/v1/admin/products/mytoken/publish"

	base := func(over map[string]string) map[string]string {
		return adminPublishFields(over)
	}
	cases := []struct {
		name   string
		fields map[string]string
		file   string
		data   []byte
		code   string
		status int
	}{
		{"missing platform", base(map[string]string{"platform": "__delete__"}), "App.dmg", []byte("x"), "invalid_platform", 400},
		{"bad platform", base(map[string]string{"platform": "ios"}), "App.dmg", []byte("x"), "invalid_platform", 400},
		{"bad channel", base(map[string]string{"channel": "../stable"}), "App.dmg", []byte("x"), "invalid_channel", 400},
		{"bad version", base(map[string]string{"version": "6.5"}), "App.dmg", []byte("x"), "invalid_version", 400},
		{"mac missing arch", base(map[string]string{"arch": "__delete__"}), "App.dmg", []byte("x"), "invalid_arch", 400},
		{"mac unknown arch", base(map[string]string{"arch": "universal"}), "App.dmg", []byte("x"), "invalid_arch", 400},
		{"bad extension", base(nil), "App.exe", []byte("x"), "invalid_filename", 400},
		{"filename space", base(nil), "my app.dmg", []byte("x"), "invalid_filename", 400},
		{"releasePageURL javascript", base(map[string]string{"releasePageURL": "javascript:alert(1)"}), "App.dmg", []byte("x"), "invalid_release_page_url", 400},
		{"minSupportedVersion greater", base(map[string]string{"minSupportedVersion": "9.0.0"}), "App.dmg", []byte("x"), "invalid_min_supported_version", 400},
		{"minSupportedVersion invalid", base(map[string]string{"minSupportedVersion": "latest"}), "App.dmg", []byte("x"), "invalid_min_supported_version", 400},
		{"displayName too long", base(map[string]string{"displayName": strings.Repeat("d", 81)}), "App.dmg", []byte("x"), "invalid_display_name", 400},
		{"displayName newline", base(map[string]string{"displayName": "a\nb"}), "App.dmg", []byte("x"), "invalid_display_name", 400},
		{"mandatory invalid", base(map[string]string{"mandatory": "maybe"}), "App.dmg", []byte("x"), "invalid_field", 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := env.adminMultipart(t, path, cookie, adminMultipartOpts{fields: tc.fields, fileName: tc.file, fileData: tc.data})
			expectError(t, res.status, res.body, tc.status, tc.code)
		})
	}

	// Missing / empty file.
	res := env.adminMultipart(t, path, cookie, adminMultipartOpts{fields: base(nil), omitFile: true})
	expectError(t, res.status, res.body, http.StatusBadRequest, "missing_asset")
	res = env.adminMultipart(t, path, cookie, adminMultipartOpts{fields: base(nil), fileName: "Empty.dmg", fileData: nil})
	expectError(t, res.status, res.body, http.StatusBadRequest, "empty_asset")

	// Duplicate file part.
	res = env.adminMultipart(t, path, cookie, adminMultipartOpts{
		fields: base(map[string]string{"version": "6.5.9"}), fileName: "App-6.5.9.dmg", fileData: []byte("x"),
		extraParts: []testFilePart{{field: "file", filename: "second.dmg", data: []byte("y")}},
	})
	expectError(t, res.status, res.body, http.StatusBadRequest, "duplicate_asset")

	// Duplicate form field.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("platform", "mac")
	_ = mw.WriteField("platform", "mac")
	for k, v := range base(map[string]string{"version": "6.5.9"}) {
		_ = mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", "App-6.5.9.dmg")
	_, _ = fw.Write([]byte("dup field payload"))
	_ = mw.Close()
	res = env.apiReq(t, http.MethodPost, path, &buf, mw.FormDataContentType(), []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_field")

	// Wrong content type.
	res = env.apiReq(t, http.MethodPost, path, strings.NewReader("{}"), "application/json", []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusUnsupportedMediaType, "unsupported_media_type")

	// No artifacts from any failure above.
	env.assertTmpEmpty()
	if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "manifests", "mytoken")); !os.IsNotExist(err) {
		t.Error("failed admin publishes created manifests")
	}
	if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "files", "mytoken")); !os.IsNotExist(err) {
		t.Error("failed admin publishes created files")
	}

	// Unknown fields alone do not fail; they are ignored.
	okFields := base(map[string]string{"version": "6.5.9", "unknown": "value", "another": "value"})
	res = env.adminMultipart(t, path, cookie, adminMultipartOpts{fields: okFields, fileName: "App-6.5.9.dmg", fileData: []byte("ok payload")})
	if res.status != 201 {
		t.Fatalf("publish with unknown fields status=%d body=%s", res.status, res.body)
	}

	// notes too large (small notes limit).
	notesEnv := adminEnv(t, func(c *config.Config) { c.MaxNotesBytes = 32 })
	notesCookie := notesEnv.mustLogin(t)
	res = notesEnv.adminMultipart(t, path, notesCookie, adminMultipartOpts{
		fields:   base(map[string]string{"notes": strings.Repeat("n", 33)}),
		fileName: "App-6.5.8.dmg", fileData: []byte("x"),
	})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_notes")
	notesEnv.assertTmpEmpty()

	// file too large (small file limit, body limit large enough to reach it).
	fileEnv := adminEnv(t, func(c *config.Config) { c.MaxFileBytes = 100; c.MaxBodyBytes = 1024 })
	fileCookie := fileEnv.mustLogin(t)
	res = fileEnv.adminMultipart(t, path, fileCookie, adminMultipartOpts{
		fields:   base(map[string]string{"version": "6.5.8"}),
		fileName: "App-6.5.8.dmg", fileData: bytes.Repeat([]byte("f"), 101),
	})
	expectError(t, res.status, res.body, http.StatusRequestEntityTooLarge, "file_too_large")
	fileEnv.assertTmpEmpty()

	// body too large (Content-Length exceeds MaxBodyBytes).
	bodyEnv := adminEnv(t, func(c *config.Config) { c.MaxFileBytes = 100; c.MaxBodyBytes = 200 })
	bodyCookie := bodyEnv.mustLogin(t)
	res = bodyEnv.adminMultipart(t, path, bodyCookie, adminMultipartOpts{
		fields:   base(map[string]string{"version": "6.5.8"}),
		fileName: "App-6.5.8.dmg", fileData: bytes.Repeat([]byte("b"), 300),
	})
	expectError(t, res.status, res.body, http.StatusRequestEntityTooLarge, "payload_too_large")
	bodyEnv.assertTmpEmpty()
}

func TestAdminPublishOrderIndependentAndDuplicateJSONCheck(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)

	// File part before/after fields still works.
	data := []byte("order independent payload")
	res := env.adminMultipart(t, "/api/v1/admin/products/mytoken/publish", cookie, adminMultipartOpts{
		fields:   adminPublishFields(map[string]string{"version": "6.5.8", "displayName": "Order Test"}),
		fileName: "Order-6.5.8.dmg", fileData: data,
		order: []string{"file", "platform", "version", "channel", "arch", "displayName"},
	})
	if res.status != 201 {
		t.Fatalf("order-independent admin publish status=%d body=%s", res.status, res.body)
	}
	var resp publishResponse
	if err := json.Unmarshal(res.body, &resp); err != nil || resp.Version != "6.5.8" {
		t.Errorf("response = %+v err=%v", resp, err)
	}
	env.assertTmpEmpty()
}
