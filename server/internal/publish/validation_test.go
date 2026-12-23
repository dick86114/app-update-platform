package publish

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/dick86114/app-update-platform/server/internal/config"
)

func optsFor(m testManifest, datas ...[]byte) multipartOpts {
	files := make([]testFilePart, len(datas))
	for i, d := range datas {
		name := ""
		if i < len(m.Assets) {
			name = m.Assets[i].Filename
		}
		files[i] = testFilePart{field: fmt.Sprintf("asset-%d", i), filename: name, data: d}
	}
	return multipartOpts{token: testTokenMyToken, manifest: m, files: files}
}

func TestAuth(t *testing.T) {
	data := []byte("auth payload")
	m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", data))

	cases := []struct {
		name       string
		build      func() multipartOpts
		wantStatus int
		wantCode   string
		wantWWW    bool
	}{
		{
			name: "missing authorization header",
			build: func() multipartOpts {
				o := optsFor(m, data)
				o.token = ""
				o.authHeader = "-"
				return o
			},
			wantStatus: 401,
			wantCode:   "unauthorized",
			wantWWW:    true,
		},
		{
			name: "wrong token",
			build: func() multipartOpts {
				o := optsFor(m, data)
				o.token = "definitely-not-a-valid-token"
				return o
			},
			wantStatus: 401,
			wantCode:   "unauthorized",
			wantWWW:    true,
		},
		{
			name: "basic scheme",
			build: func() multipartOpts {
				o := optsFor(m, data)
				o.authHeader = "Basic dXNlcjpwYXNz"
				return o
			},
			wantStatus: 401,
			wantCode:   "unauthorized",
			wantWWW:    true,
		},
		{
			name: "bearer without token",
			build: func() multipartOpts {
				o := optsFor(m, data)
				o.authHeader = "Bearer"
				return o
			},
			wantStatus: 401,
			wantCode:   "unauthorized",
			wantWWW:    true,
		},
		{
			name: "bearer with spaces in token",
			build: func() multipartOpts {
				o := optsFor(m, data)
				o.authHeader = "Bearer abc def"
				return o
			},
			wantStatus: 401,
			wantCode:   "unauthorized",
			wantWWW:    true,
		},
		{
			name: "cross product token",
			build: func() multipartOpts {
				o := optsFor(m, data)
				o.token = testTokenOther
				return o
			},
			wantStatus: 403,
			wantCode:   "forbidden_product",
		},
		{
			name: "cross product token for other product",
			build: func() multipartOpts {
				otherData := []byte("other product payload")
				otherM := testManifest{
					Product:  "other",
					Platform: "mac",
					Channel:  "stable",
					Version:  "2.0.0",
					Notes:    "other notes",
					Assets:   []testAsset{assetFor("arm64", "Other-2.0.0.dmg", otherData)},
				}
				o := optsFor(otherM, otherData)
				o.token = testTokenMyToken
				return o
			},
			wantStatus: 403,
			wantCode:   "forbidden_product",
		},
		{
			name: "unconfigured product with valid token",
			build: func() multipartOpts {
				m3 := m
				m3.Product = "third"
				o := optsFor(m3, data)
				o.token = testTokenMyToken
				return o
			},
			wantStatus: 403,
			wantCode:   "forbidden_product",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t, nil)
			status, header, body := sendPublish(t, env, tc.build())
			expectError(t, status, body, tc.wantStatus, tc.wantCode)
			if tc.wantWWW {
				if got := header.Get("WWW-Authenticate"); !strings.Contains(got, "Bearer") {
					t.Errorf("WWW-Authenticate = %q", got)
				}
			}
			env.assertNoArtifacts()
			env.assertNoTokenInLogs(testTokenMyToken, testTokenOther, "definitely-not-a-valid-token")
			if strings.Contains(string(body), testTokenMyToken) || strings.Contains(string(body), testTokenOther) {
				t.Error("error body contains token")
			}
		})
	}
}

func TestAuthForbiddenStatus(t *testing.T) {
	data := []byte("auth payload")
	m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", data))

	env := newTestEnv(t, nil)
	o := optsFor(m, data)
	o.token = testTokenOther
	status, _, body := sendPublish(t, env, o)
	expectError(t, status, body, http.StatusForbidden, "forbidden_product")

	otherData := []byte("other product payload")
	otherM := testManifest{
		Product: "other", Platform: "mac", Channel: "stable", Version: "2.0.0",
		Notes: "other notes", Assets: []testAsset{assetFor("arm64", "Other-2.0.0.dmg", otherData)},
	}
	o = optsFor(otherM, otherData)
	o.token = testTokenMyToken
	status, _, body = sendPublish(t, env, o)
	expectError(t, status, body, http.StatusForbidden, "forbidden_product")

	// Invalid product syntax is a 400 even with a valid token.
	mBad := m
	mBad.Product = "../mytoken"
	status, _, body = sendPublish(t, env, optsFor(mBad, data))
	expectError(t, status, body, http.StatusBadRequest, "invalid_product")
	env.assertNoArtifacts()

	// Lowercase bearer scheme is accepted.
	o = optsFor(m, data)
	o.token = ""
	o.authHeader = "bearer " + testTokenMyToken
	status, _, body = sendPublish(t, env, o)
	if status != 201 {
		t.Fatalf("lowercase bearer publish status = %d body=%s", status, body)
	}
}

func TestPublishValidationErrors(t *testing.T) {
	validData := func() []byte { return []byte("validation payload data") }

	type testCase struct {
		name       string
		build      func() (multipartOpts, func(*config.Config))
		wantStatus int
		wantCode   string
	}

	simple := func(name string, mod func(*testManifest), wantStatus int, wantCode string) testCase {
		return testCase{
			name: name,
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				mod(&m)
				return optsFor(m, d), nil
			},
			wantStatus: wantStatus,
			wantCode:   wantCode,
		}
	}

	cases := []testCase{
		// Integrity / asset matching.
		{
			name: "checksum mismatch",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", []byte("declared other bytes")))
				return optsFor(m, d), nil
			},
			wantStatus: 400, wantCode: "checksum_mismatch",
		},
		{
			name: "size mismatch",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				m.Assets[0].Size = int64Ptr(int64(len(d)) + 1)
				return optsFor(m, d), nil
			},
			wantStatus: 400, wantCode: "size_mismatch",
		},
		{
			name: "missing second asset",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0",
					assetFor("arm64", "App-1.0.0-arm64.dmg", d),
					assetFor("x86_64", "App-1.0.0-x86_64.zip", d),
				)
				o := optsFor(m, d)
				o.files = o.files[:1]
				return o, nil
			},
			wantStatus: 400, wantCode: "missing_asset",
		},
		{
			name: "missing first asset (gap)",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0",
					assetFor("arm64", "App-1.0.0-arm64.dmg", d),
					assetFor("x86_64", "App-1.0.0-x86_64.zip", d),
				)
				o := optsFor(m, d)
				o.files = []testFilePart{
					{field: "asset-0", filename: "App-1.0.0-arm64.dmg", data: d},
					{field: "asset-2", filename: "extra", data: d},
				}
				return o, nil
			},
			wantStatus: 400, wantCode: "missing_asset",
		},
		{
			name: "unexpected extra asset",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.files = append(o.files, testFilePart{field: "asset-1", filename: "extra", data: d})
				return o, nil
			},
			wantStatus: 400, wantCode: "unexpected_asset",
		},
		{
			name: "duplicate asset part",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.files = append(o.files, testFilePart{field: "asset-0", filename: "dup", data: d})
				return o, nil
			},
			wantStatus: 400, wantCode: "duplicate_asset",
		},
		{
			name: "invalid asset field name",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.files[0].field = "asset-x"
				return o, nil
			},
			wantStatus: 400, wantCode: "invalid_asset_field",
		},
		{
			name: "asset field with leading zero",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.files[0].field = "asset-00"
				return o, nil
			},
			wantStatus: 400, wantCode: "invalid_asset_field",
		},
		{
			name: "too many assets in manifest",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0")
				for i := 0; i < 9; i++ {
					m.Assets = append(m.Assets, assetFor("arm64", fmt.Sprintf("App-%d.dmg", i), d))
				}
				o := optsFor(m, d)
				o.files = o.files[:1]
				return o, nil
			},
			wantStatus: 400, wantCode: "too_many_assets",
		},
		{
			name: "too many asset parts",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.files = append(o.files, testFilePart{field: "asset-8", filename: "extra", data: d})
				return o, nil
			},
			wantStatus: 400, wantCode: "too_many_assets",
		},
		{
			name: "empty asset",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.files[0].data = []byte{}
				return o, nil
			},
			wantStatus: 400, wantCode: "empty_asset",
		},
		{
			name: "file too large",
			build: func() (multipartOpts, func(*config.Config)) {
				big := make([]byte, 2048)
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", big))
				return optsFor(m, big), func(c *config.Config) {
					c.MaxFileBytes = 1024
					c.MaxBodyBytes = 1 << 20
				}
			},
			wantStatus: 413, wantCode: "file_too_large",
		},
		{
			name: "body too large",
			build: func() (multipartOpts, func(*config.Config)) {
				big := make([]byte, 8192)
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", big))
				return optsFor(m, big), func(c *config.Config) {
					c.MaxFileBytes = 4096
					c.MaxBodyBytes = 4096
				}
			},
			wantStatus: 413, wantCode: "payload_too_large",
		},
		{
			name: "manifest too large",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				m.Notes = strings.Repeat("x", 300)
				return optsFor(m, d), func(c *config.Config) { c.MaxManifestBytes = 200 }
			},
			wantStatus: 413, wantCode: "manifest_too_large",
		},
		{
			name: "missing manifest field",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.omitManifest = true
				return o, nil
			},
			wantStatus: 400, wantCode: "missing_manifest",
		},
		{
			name: "duplicate manifest field",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.duplicateManifest = true
				return o, nil
			},
			wantStatus: 400, wantCode: "duplicate_manifest",
		},
		{
			name: "unexpected multipart field",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.fields = map[string]string{"foo": "bar"}
				return o, nil
			},
			wantStatus: 400, wantCode: "unexpected_field",
		},
		{
			name: "invalid historical flag",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.fields = map[string]string{"historical": "maybe"}
				return o, nil
			},
			wantStatus: 400, wantCode: "invalid_field",
		},
		{
			name: "invalid allowReplace flag",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.fields = map[string]string{"allowReplace": "2"}
				return o, nil
			},
			wantStatus: 400, wantCode: "invalid_field",
		},
		{
			name: "non multipart content type",
			build: func() (multipartOpts, func(*config.Config)) {
				return multipartOpts{token: testTokenMyToken, contentType: "application/json", rawBody: []byte(`{}`)}, nil
			},
			wantStatus: 415, wantCode: "unsupported_media_type",
		},
		{
			name: "multipart without boundary",
			build: func() (multipartOpts, func(*config.Config)) {
				return multipartOpts{token: testTokenMyToken, contentType: "multipart/form-data", rawBody: []byte("x")}, nil
			},
			wantStatus: 415, wantCode: "unsupported_media_type",
		},
		{
			name: "malformed multipart body",
			build: func() (multipartOpts, func(*config.Config)) {
				return multipartOpts{token: testTokenMyToken, contentType: "multipart/form-data; boundary=xyz", rawBody: []byte("--xyz\r\nBadHeaderWithoutColon\r\n\r\nbody")}, nil
			},
			wantStatus: 400, wantCode: "malformed_multipart",
		},
		{
			name: "invalid manifest json",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.manifest = "{not json"
				return o, nil
			},
			wantStatus: 400, wantCode: "invalid_manifest",
		},
		{
			name: "manifest with unknown field",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.manifest = `{"product":"mytoken","platform":"mac","version":"1.0.0","notes":"","assets":[],"bogus":1}`
				return o, nil
			},
			wantStatus: 400, wantCode: "invalid_manifest",
		},
		{
			name: "manifest with trailing data",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.manifest = `{"product":"mytoken","platform":"mac","version":"1.0.0","notes":"","assets":[]} garbage`
				return o, nil
			},
			wantStatus: 400, wantCode: "invalid_manifest",
		},
		{
			name: "manifest wrong field type",
			build: func() (multipartOpts, func(*config.Config)) {
				d := validData()
				m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", d))
				o := optsFor(m, d)
				o.manifest = `{"product":123,"platform":"mac","version":"1.0.0","notes":"","assets":[]}`
				return o, nil
			},
			wantStatus: 400, wantCode: "invalid_manifest",
		},

		// Field validation.
		simple("invalid product traversal", func(m *testManifest) { m.Product = "../mytoken" }, 400, "invalid_product"),
		simple("invalid product uppercase", func(m *testManifest) { m.Product = "MyToken" }, 400, "invalid_product"),
		simple("invalid product empty", func(m *testManifest) { m.Product = "" }, 400, "invalid_product"),
		simple("invalid platform", func(m *testManifest) { m.Platform = "ios" }, 400, "invalid_platform"),
		simple("invalid platform traversal", func(m *testManifest) { m.Platform = "../mac" }, 400, "invalid_platform"),
		simple("invalid channel traversal", func(m *testManifest) { m.Channel = "../stable" }, 400, "invalid_channel"),
		simple("invalid channel uppercase", func(m *testManifest) { m.Channel = "Stable" }, 400, "invalid_channel"),
		simple("invalid version", func(m *testManifest) { m.Version = "1.0" }, 400, "invalid_version"),
		simple("invalid version traversal", func(m *testManifest) { m.Version = "../../etc" }, 400, "invalid_version"),
		simple("no assets", func(m *testManifest) { m.Assets = nil }, 400, "invalid_assets"),
		simple("invalid sha short", func(m *testManifest) { m.Assets[0].SHA256 = "abc" }, 400, "invalid_sha256"),
		simple("invalid sha non hex", func(m *testManifest) { m.Assets[0].SHA256 = strings.Repeat("z", 64) }, 400, "invalid_sha256"),
		simple("zero size", func(m *testManifest) { m.Assets[0].Size = int64Ptr(0) }, 400, "invalid_size"),
		simple("negative size", func(m *testManifest) { m.Assets[0].Size = int64Ptr(-1) }, 400, "invalid_size"),
		simple("size over max file", func(m *testManifest) { m.Assets[0].Size = int64Ptr(1 << 40) }, 400, "invalid_size"),
		simple("notes too long", func(m *testManifest) { m.Notes = strings.Repeat("x", 100_001) }, 400, "invalid_notes"),
		simple("min supported version invalid", func(m *testManifest) { m.MinSupportedVersion = strPtr("latest") }, 400, "invalid_min_supported_version"),
		simple("min supported version greater", func(m *testManifest) { m.MinSupportedVersion = strPtr("9.0.0") }, 400, "invalid_min_supported_version"),
		simple("release page javascript url", func(m *testManifest) { m.ReleasePageURL = "javascript:alert(1)" }, 400, "invalid_release_page_url"),
		simple("release page relative url", func(m *testManifest) { m.ReleasePageURL = "/releases/1" }, 400, "invalid_release_page_url"),
		simple("mac missing arch", func(m *testManifest) { m.Assets[0].Arch = "" }, 400, "invalid_arch"),
		simple("mac universal arch", func(m *testManifest) { m.Assets[0].Arch = "universal" }, 400, "invalid_arch"),
		simple("duplicate arch", func(m *testManifest) {
			m.Assets = append(m.Assets, testAsset{Arch: "arm64", Filename: "Other.dmg", SHA256: strings.Repeat("a", 64)})
		}, 400, "duplicate_arch"),
		simple("duplicate filename", func(m *testManifest) {
			m.Assets = append(m.Assets, testAsset{Arch: "x86_64", Filename: "App-1.0.0.dmg", SHA256: strings.Repeat("a", 64)})
		}, 400, "duplicate_filename"),
		simple("filename traversal", func(m *testManifest) { m.Assets[0].Filename = "../evil.dmg" }, 400, "invalid_filename"),
		simple("filename hidden", func(m *testManifest) { m.Assets[0].Filename = ".hidden.dmg" }, 400, "invalid_filename"),
		simple("filename double dot", func(m *testManifest) { m.Assets[0].Filename = "a..b.dmg" }, 400, "invalid_filename"),
		simple("filename slash", func(m *testManifest) { m.Assets[0].Filename = "dir/app.dmg" }, 400, "invalid_filename"),
		simple("filename backslash", func(m *testManifest) { m.Assets[0].Filename = `a\b.dmg` }, 400, "invalid_filename"),
		simple("filename space", func(m *testManifest) { m.Assets[0].Filename = "my app.dmg" }, 400, "invalid_filename"),
		simple("filename wrong ext", func(m *testManifest) { m.Assets[0].Filename = "app.exe" }, 400, "invalid_filename"),
		simple("filename double ext", func(m *testManifest) { m.Assets[0].Filename = "app.dmg.exe" }, 400, "invalid_filename"),
		simple("filename too long", func(m *testManifest) { m.Assets[0].Filename = strings.Repeat("a", 200) + ".dmg" }, 400, "invalid_filename"),
		simple("android missing versionCode", func(m *testManifest) {
			m.Platform = "android"
			m.VersionCode = nil
			m.Assets[0].Arch = "universal"
			m.Assets[0].Filename = "App-1.0.0.apk"
		}, 400, "invalid_version_code"),
		simple("android zero versionCode", func(m *testManifest) {
			m.Platform = "android"
			m.VersionCode = int64Ptr(0)
			m.Assets[0].Arch = "universal"
			m.Assets[0].Filename = "App-1.0.0.apk"
		}, 400, "invalid_version_code"),
		simple("android wrong extension", func(m *testManifest) {
			m.Platform = "android"
			m.VersionCode = int64Ptr(1)
			m.Assets[0].Arch = "universal"
		}, 400, "invalid_filename"),
		simple("android wrong arch", func(m *testManifest) {
			m.Platform = "android"
			m.VersionCode = int64Ptr(1)
			m.Assets[0].Arch = "arm64"
			m.Assets[0].Filename = "App-1.0.0.apk"
		}, 400, "invalid_arch"),
		simple("negative versionCode", func(m *testManifest) { m.VersionCode = int64Ptr(-1) }, 400, "invalid_version_code"),
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t, nil)
			opts, mutate := tc.build()
			if mutate != nil {
				// Recreate env with mutated config.
				env = newTestEnv(t, mutate)
			}
			status, _, body := sendPublish(t, env, opts)
			expectError(t, status, body, tc.wantStatus, tc.wantCode)
			env.assertNoArtifacts()
			env.assertNoTokenInLogs(testTokenMyToken, testTokenOther)
			if strings.Contains(string(body), testTokenMyToken) {
				t.Error("error body contains token")
			}
		})
	}
}

func TestPublishMethodAndContentType(t *testing.T) {
	env := newTestEnv(t, nil)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		req, err := http.NewRequest(method, env.server.URL+"/api/v1/publish", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := readAll(resp)
		if resp.StatusCode != 405 {
			t.Errorf("%s publish status = %d body=%s", method, resp.StatusCode, body)
		}
		if allow := resp.Header.Get("Allow"); allow != "POST" {
			t.Errorf("%s publish Allow = %q", method, allow)
		}
	}
	// Unauthorized request with a non-multipart content type still returns
	// 401 first (authentication precedes body inspection).
	status, _, body := sendPublish(t, env, multipartOpts{contentType: "application/json", rawBody: []byte("{}")})
	expectError(t, status, body, 401, "unauthorized")
}
