package manifest

import (
	"encoding/json"
	"strings"
	"testing"
)

func int64Ptr(v int64) *int64 { return &v }
func strPtr(v string) *string { return &v }

func validMacRequest() PublishRequest {
	return PublishRequest{
		Product:  "mytoken",
		Platform: "mac",
		Channel:  "stable",
		Version:  "6.5.8",
		Notes:    "Bug fixes",
		Assets: []PublishAsset{
			{
				Arch:     "arm64",
				Filename: "MyToken-6.5.8-arm64.dmg",
				SHA256:   strings.Repeat("a", 64),
				Size:     int64Ptr(100),
			},
		},
	}
}

func TestValidatePublishMacHappyPath(t *testing.T) {
	req := validMacRequest()
	req.Channel = ""
	req.MinSupportedVersion = strPtr("6.0.0")
	req.ReleasePageURL = "https://github.com/dick86114/MyToken/releases/tag/v6.5.8"
	req.Mandatory = true
	req.Assets[0].SHA256 = strings.Repeat("A", 64) // uppercase normalised
	req.Assets = append(req.Assets, PublishAsset{
		Arch:     "x86_64",
		Filename: "MyToken-6.5.8-x86_64.zip",
		SHA256:   strings.Repeat("b", 64),
	})

	got, err := ValidatePublish(req, DefaultLimits())
	if err != nil {
		t.Fatalf("ValidatePublish: %v", err)
	}
	if got.Channel != "stable" {
		t.Errorf("channel = %q, want stable", got.Channel)
	}
	if got.VersionCode != 0 {
		t.Errorf("versionCode = %d, want 0", got.VersionCode)
	}
	if got.Assets[0].SHA256 != strings.Repeat("a", 64) {
		t.Errorf("sha256 not lowercased: %q", got.Assets[0].SHA256)
	}
	if got.Assets[1].Size != nil {
		t.Errorf("expected nil size when omitted")
	}
	if !got.Mandatory || got.MinSupportedVersion == nil || *got.MinSupportedVersion != "6.0.0" {
		t.Errorf("optional fields lost: %+v", got)
	}
}

func TestValidatePublishAndroid(t *testing.T) {
	req := PublishRequest{
		Product:     "mytoken",
		Platform:    "android",
		Version:     "6.5.8",
		VersionCode: int64Ptr(60508),
		Notes:       "android notes",
		Assets: []PublishAsset{{
			Arch:     "", // defaults to universal
			Filename: "MyToken-6.5.8-android.apk",
			SHA256:   strings.Repeat("c", 64),
		}},
	}
	got, err := ValidatePublish(req, DefaultLimits())
	if err != nil {
		t.Fatalf("ValidatePublish: %v", err)
	}
	if got.Channel != "stable" {
		t.Errorf("channel = %q", got.Channel)
	}
	if got.VersionCode != 60508 {
		t.Errorf("versionCode = %d", got.VersionCode)
	}
	if got.Assets[0].Arch != "universal" {
		t.Errorf("arch = %q, want universal", got.Assets[0].Arch)
	}
}

func TestValidatePublishRejects(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*PublishRequest)
		code string
	}{
		{"bad product uppercase", func(r *PublishRequest) { r.Product = "MyToken" }, "invalid_product"},
		{"bad product traversal", func(r *PublishRequest) { r.Product = "../mytoken" }, "invalid_product"},
		{"bad platform", func(r *PublishRequest) { r.Platform = "ios" }, "invalid_platform"},
		{"bad channel", func(r *PublishRequest) { r.Channel = "../stable" }, "invalid_channel"},
		{"bad version", func(r *PublishRequest) { r.Version = "6.5" }, "invalid_version"},
		{"version traversal", func(r *PublishRequest) { r.Version = "../../etc" }, "invalid_version"},
		{"negative versionCode", func(r *PublishRequest) { r.VersionCode = int64Ptr(-1) }, "invalid_version_code"},
		{"android missing versionCode", func(r *PublishRequest) {
			r.Platform = "android"
			r.Assets[0].Arch = "universal"
			r.Assets[0].Filename = "app.apk"
			r.VersionCode = nil
		}, "invalid_version_code"},
		{"android zero versionCode", func(r *PublishRequest) {
			r.Platform = "android"
			r.Assets[0].Arch = "universal"
			r.Assets[0].Filename = "app.apk"
			r.VersionCode = int64Ptr(0)
		}, "invalid_version_code"},
		{"notes too long", func(r *PublishRequest) { r.Notes = strings.Repeat("x", 100_001) }, "invalid_notes"},
		{"minSupportedVersion invalid", func(r *PublishRequest) { r.MinSupportedVersion = strPtr("latest") }, "invalid_min_supported_version"},
		{"minSupportedVersion greater", func(r *PublishRequest) { r.MinSupportedVersion = strPtr("9.0.0") }, "invalid_min_supported_version"},
		{"releasePageURL javascript", func(r *PublishRequest) { r.ReleasePageURL = "javascript:alert(1)" }, "invalid_release_page_url"},
		{"releasePageURL relative", func(r *PublishRequest) { r.ReleasePageURL = "/releases/v1" }, "invalid_release_page_url"},
		{"releasePageURL userinfo", func(r *PublishRequest) { r.ReleasePageURL = "https://user:pass@example.com/x" }, "invalid_release_page_url"},
		{"no assets", func(r *PublishRequest) { r.Assets = nil }, "invalid_assets"},
		{"too many assets", func(r *PublishRequest) {
			r.Assets = nil
			for i := 0; i < 9; i++ {
				r.Assets = append(r.Assets, PublishAsset{
					Arch:     "arm64",
					Filename: "app" + string(rune('a'+i)) + ".dmg",
					SHA256:   strings.Repeat("a", 64),
				})
			}
		}, "too_many_assets"},
		{"mac unknown arch", func(r *PublishRequest) { r.Assets[0].Arch = "universal" }, "invalid_arch"},
		{"mac missing arch", func(r *PublishRequest) { r.Assets[0].Arch = "" }, "invalid_arch"},
		{"duplicate arch", func(r *PublishRequest) {
			r.Assets = append(r.Assets, PublishAsset{Arch: "arm64", Filename: "other.dmg", SHA256: strings.Repeat("b", 64)})
		}, "duplicate_arch"},
		{"duplicate filename", func(r *PublishRequest) {
			r.Assets = append(r.Assets, PublishAsset{Arch: "x86_64", Filename: "MyToken-6.5.8-arm64.dmg", SHA256: strings.Repeat("b", 64)})
		}, "duplicate_filename"},
		{"filename traversal", func(r *PublishRequest) { r.Assets[0].Filename = "../evil.dmg" }, "invalid_filename"},
		{"filename hidden", func(r *PublishRequest) { r.Assets[0].Filename = ".hidden.dmg" }, "invalid_filename"},
		{"filename double dot", func(r *PublishRequest) { r.Assets[0].Filename = "a..b.dmg" }, "invalid_filename"},
		{"filename slash", func(r *PublishRequest) { r.Assets[0].Filename = "dir/app.dmg" }, "invalid_filename"},
		{"filename space", func(r *PublishRequest) { r.Assets[0].Filename = "my app.dmg" }, "invalid_filename"},
		{"filename wrong ext", func(r *PublishRequest) { r.Assets[0].Filename = "app.exe" }, "invalid_filename"},
		{"android wrong ext", func(r *PublishRequest) {
			r.Platform = "android"
			r.VersionCode = int64Ptr(1)
			r.Assets[0].Arch = "universal"
			r.Assets[0].Filename = "app.dmg"
		}, "invalid_filename"},
		{"android wrong arch", func(r *PublishRequest) {
			r.Platform = "android"
			r.VersionCode = int64Ptr(1)
			r.Assets[0].Arch = "arm64"
			r.Assets[0].Filename = "app.apk"
		}, "invalid_arch"},
		{"bad sha", func(r *PublishRequest) { r.Assets[0].SHA256 = "abc" }, "invalid_sha256"},
		{"non hex sha", func(r *PublishRequest) { r.Assets[0].SHA256 = strings.Repeat("z", 64) }, "invalid_sha256"},
		{"zero size", func(r *PublishRequest) { r.Assets[0].Size = int64Ptr(0) }, "invalid_size"},
		{"negative size", func(r *PublishRequest) { r.Assets[0].Size = int64Ptr(-5) }, "invalid_size"},
		{"size over limit", func(r *PublishRequest) { r.Assets[0].Size = int64Ptr(1001) }, "invalid_size"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := validMacRequest()
			tc.mod(&req)
			limits := DefaultLimits()
			limits.MaxFileBytes = 1000
			_, err := ValidatePublish(req, limits)
			if err == nil {
				t.Fatalf("expected error %s, got nil", tc.code)
			}
			ve, ok := err.(*ValidationError)
			if !ok {
				t.Fatalf("error type = %T, want *ValidationError", err)
			}
			if ve.Code != tc.code {
				t.Fatalf("code = %q, want %q (%v)", ve.Code, tc.code, err)
			}
		})
	}
}

func TestValidFilename(t *testing.T) {
	good := map[string][]string{
		"mac":     {"MyToken-6.5.8-arm64.dmg", "app.zip", "A_b-1.2.DMG"},
		"android": {"app.apk", "MyToken-6.5.8-android.apk"},
	}
	for platform, names := range good {
		for _, n := range names {
			if !ValidFilename(platform, n) {
				t.Errorf("ValidFilename(%q, %q) = false, want true", platform, n)
			}
		}
	}
	bad := []string{"", ".", "..", ".env", "a..b.dmg", "a/b.dmg", "a\\b.dmg", "a b.dmg", "app.exe", "app.dmg.exe", "app.", strings.Repeat("a", 198) + ".dmg"}
	for _, n := range bad {
		if ValidFilename("mac", n) {
			t.Errorf("ValidFilename(mac, %q) = true, want false", n)
		}
	}
}

func TestParsePublishRequestStrict(t *testing.T) {
	if _, err := ParsePublishRequest([]byte(`{"product":"p","unknown":1}`)); err == nil {
		t.Fatal("expected unknown field error")
	}
	if _, err := ParsePublishRequest([]byte(`{"product":"p"} garbage`)); err == nil {
		t.Fatal("expected trailing data error")
	}
	req, err := ParsePublishRequest([]byte(`{"product":"p","platform":"mac","version":"1.0.0","assets":[],"historical":true,"allowReplace":true}`))
	if err != nil {
		t.Fatalf("ParsePublishRequest: %v", err)
	}
	if !req.Historical || !req.AllowReplace {
		t.Errorf("flags not decoded: %+v", req)
	}
}

func TestMarshalAndParseManifestRoundTrip(t *testing.T) {
	m := Manifest{
		SchemaVersion:       SchemaVersion,
		Product:             "mytoken",
		Platform:            "mac",
		Channel:             "stable",
		Version:             "6.5.8",
		VersionCode:         0,
		PublishedAt:         "2026-12-23T12:00:00Z",
		Notes:               "notes with <html> & \"quotes\"",
		Mandatory:           false,
		MinSupportedVersion: nil,
		ReleasePageURL:      "https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
		Assets: []Asset{{
			Arch:     "arm64",
			Filename: "MyToken-6.5.8-arm64.dmg",
			URL:      "https://download.example.com/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg",
			SHA256:   strings.Repeat("a", 64),
			Size:     1234,
		}},
	}
	data, err := Marshal(m)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	// Required contract fields must be present, including explicit null.
	for _, field := range []string{`"schemaVersion": 1`, `"minSupportedVersion": null`, `"versionCode": 0`, `"releasePageURL"`, `"assets"`} {
		if !strings.Contains(string(data), field) {
			t.Errorf("marshalled manifest missing %s:\n%s", field, data)
		}
	}
	// HTML escaping disabled for readability.
	if !strings.Contains(string(data), `<html> & \"quotes\"`) {
		t.Errorf("expected unescaped HTML in notes, got:\n%s", data)
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Error("manifest should end with newline")
	}
	got, err := ParseManifest(data)
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if got.Notes != m.Notes || got.Assets[0].URL != m.Assets[0].URL || got.MinSupportedVersion != nil {
		t.Errorf("round trip mismatch: %+v", got)
	}

	// Also ensure it is valid generic JSON.
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
}

func TestParseManifestRejectsBadDocs(t *testing.T) {
	base := Manifest{
		SchemaVersion: 1, Product: "mytoken", Platform: "mac", Channel: "stable",
		Version: "1.0.0", PublishedAt: "2026-12-23T12:00:00Z",
		Assets: []Asset{{Arch: "arm64", Filename: "a.dmg", URL: "https://x/a.dmg", SHA256: strings.Repeat("a", 64), Size: 1}},
	}
	good, _ := Marshal(base)
	if _, err := ParseManifest(good); err != nil {
		t.Fatalf("baseline should parse: %v", err)
	}
	badCases := map[string]func(*Manifest){
		"schema":  func(m *Manifest) { m.SchemaVersion = 2 },
		"product": func(m *Manifest) { m.Product = "../x" },
		"asset":   func(m *Manifest) { m.Assets[0].Filename = "../x.dmg" },
		"time":    func(m *Manifest) { m.PublishedAt = "yesterday" },
		"empty":   func(m *Manifest) { m.Assets = nil },
	}
	for name, mod := range badCases {
		m := base
		m.Assets = append([]Asset(nil), base.Assets...)
		mod(&m)
		data, _ := json.Marshal(m)
		if _, err := ParseManifest(data); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestPathHelpers(t *testing.T) {
	if got := FilePath("mytoken", "mac", "6.5.8", "a.dmg"); got != "/files/mytoken/mac/6.5.8/a.dmg" {
		t.Errorf("FilePath = %q", got)
	}
	if got := LatestManifestPath("mytoken", "mac", "stable"); got != "/manifests/mytoken/mac/stable/latest.json" {
		t.Errorf("LatestManifestPath = %q", got)
	}
	if got := VersionManifestPath("mytoken", "android", "stable", "6.5.8"); got != "/manifests/mytoken/android/stable/versions/6.5.8.json" {
		t.Errorf("VersionManifestPath = %q", got)
	}
	if got := LandingPath("mytoken"); got != "/p/mytoken/" {
		t.Errorf("LandingPath = %q", got)
	}
	if got := JoinURL("https://download.example.com/", "/p/mytoken/"); got != "https://download.example.com/p/mytoken/" {
		t.Errorf("JoinURL = %q", got)
	}
}

func TestValidateBaseURL(t *testing.T) {
	got, err := ValidateBaseURL("https://download.example.com/")
	if err != nil || got != "https://download.example.com" {
		t.Fatalf("ValidateBaseURL = %q, %v", got, err)
	}
	for _, bad := range []string{"", "download.example.com", "ftp://x", "https://x/path?q=1", "https://u:p@x", "javascript:alert(1)"} {
		if _, err := ValidateBaseURL(bad); err == nil {
			t.Errorf("ValidateBaseURL(%q) expected error", bad)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.0", "1.0.1", -1},
		{"1.10.0", "1.9.0", 1},
		{"2.0.0", "10.0.0", -1},
		{"1.0.0-beta.1", "1.0.0", -1},
		{"1.0.0", "1.0.0-beta.1", 1},
		{"1.0.0-beta.1", "1.0.0-beta.2", -1},
		{"1.0.0-beta.2", "1.0.0-beta.10", -1},
		{"1.0.0-alpha", "1.0.0-beta", -1},
		{"1.0.0-1", "1.0.0-alpha", -1},
		{"1.0.0-beta", "1.0.0-beta.1", -1},
		{"1.0.0-rc.1", "1.0.0-beta.9", 1},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestValidateRollbackFields(t *testing.T) {
	got, err := ValidateRollbackFields(RollbackRequest{Product: "mytoken", Platform: "mac", Version: "6.5.7"})
	if err != nil {
		t.Fatalf("ValidateRollbackFields: %v", err)
	}
	if got.Channel != "stable" {
		t.Errorf("default channel = %q", got.Channel)
	}
	for _, bad := range []RollbackRequest{
		{Product: "../x", Platform: "mac", Version: "1.0.0"},
		{Product: "p", Platform: "ios", Version: "1.0.0"},
		{Product: "p", Platform: "mac", Version: "../1.0.0"},
		{Product: "p", Platform: "mac", Channel: "../x", Version: "1.0.0"},
	} {
		if _, err := ValidateRollbackFields(bad); err == nil {
			t.Errorf("expected error for %+v", bad)
		}
	}
}

func TestDisplayNameValidationAndCompat(t *testing.T) {
	// Valid displayName passes validation and is trimmed.
	req := validMacRequest()
	req.Assets[0].DisplayName = "  macOS · Apple Silicon (arm64)  "
	got, err := ValidatePublish(req, DefaultLimits())
	if err != nil {
		t.Fatalf("ValidatePublish: %v", err)
	}
	if got.Assets[0].DisplayName != "macOS · Apple Silicon (arm64)" {
		t.Errorf("displayName = %q", got.Assets[0].DisplayName)
	}

	// Empty displayName stays empty.
	req = validMacRequest()
	got, err = ValidatePublish(req, DefaultLimits())
	if err != nil || got.Assets[0].DisplayName != "" {
		t.Errorf("empty displayName = %q, err=%v", got.Assets[0].DisplayName, err)
	}

	// 80-byte limit is inclusive.
	req = validMacRequest()
	req.Assets[0].DisplayName = strings.Repeat("x", 80)
	if _, err := ValidatePublish(req, DefaultLimits()); err != nil {
		t.Errorf("80-byte displayName rejected: %v", err)
	}

	rejects := map[string]string{
		"too long": strings.Repeat("x", 81),
		"newline":  "line1\nline2",
		"carriage": "line1\rline2",
		"tab":      "a\tb",
		"control":  "a\x01b",
		"del":      "a\x7fb",
	}
	for name, dn := range rejects {
		req := validMacRequest()
		req.Assets[0].DisplayName = dn
		_, err := ValidatePublish(req, DefaultLimits())
		ve, ok := err.(*ValidationError)
		if !ok || ve.Code != "invalid_display_name" {
			t.Errorf("%s: err = %v, want invalid_display_name", name, err)
		}
	}

	// Existing manifests without displayName still parse.
	oldJSON := `{
  "schemaVersion": 1,
  "product": "mytoken",
  "platform": "mac",
  "channel": "stable",
  "version": "6.5.8",
  "versionCode": 0,
  "publishedAt": "2026-12-23T12:00:00Z",
  "notes": "old manifest",
  "mandatory": false,
  "minSupportedVersion": null,
  "releasePageURL": "",
  "assets": [{"arch":"arm64","filename":"a.dmg","url":"https://x/a.dmg","sha256":"` + strings.Repeat("a", 64) + `","size":1}]
}`
	m, err := ParseManifest([]byte(oldJSON))
	if err != nil {
		t.Fatalf("old manifest without displayName rejected: %v", err)
	}
	if m.Assets[0].DisplayName != "" {
		t.Errorf("unexpected displayName %q", m.Assets[0].DisplayName)
	}

	// displayName round-trips through Marshal/ParseManifest and stays omitted
	// when empty.
	m.Assets[0].DisplayName = "macOS · Apple Silicon (arm64)"
	data, err := Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"displayName": "macOS · Apple Silicon (arm64)"`) {
		t.Errorf("marshalled manifest missing displayName:\n%s", data)
	}
	parsed, err := ParseManifest(data)
	if err != nil || parsed.Assets[0].DisplayName != "macOS · Apple Silicon (arm64)" {
		t.Errorf("displayName round trip failed: %+v err=%v", parsed.Assets, err)
	}
	m.Assets[0].DisplayName = ""
	data, _ = Marshal(m)
	if strings.Contains(string(data), "displayName") {
		t.Errorf("empty displayName should be omitted:\n%s", data)
	}

	// Bad displayName in a stored manifest is rejected.
	m.Assets[0].DisplayName = strings.Repeat("x", 81)
	if _, err := Marshal(m); err != nil {
		t.Fatal(err)
	}
	bad, _ := Marshal(m)
	if _, err := ParseManifest(bad); err == nil {
		t.Error("ParseManifest accepted an invalid displayName")
	}
}

func TestValidatePublicURL(t *testing.T) {
	valid := []string{
		"https://example.com/a",
		"http://example.com",
		"  https://example.com/x?y=1  ",
	}
	for _, raw := range valid {
		if got, err := ValidatePublicURL(raw); err != nil || got != strings.TrimSpace(raw) {
			t.Errorf("ValidatePublicURL(%q) = %q, %v", raw, got, err)
		}
	}
	invalid := []string{
		"",
		"   ",
		"javascript:alert(1)",
		"data:text/html,x",
		"ftp://example.com",
		"//example.com",
		"/relative",
		"https://user:pass@example.com",
		"https://example.com/\x00",
		"https://example.com/" + strings.Repeat("a", 2050),
	}
	for _, raw := range invalid {
		if _, err := ValidatePublicURL(raw); err == nil {
			t.Errorf("ValidatePublicURL(%q) succeeded, want error", raw)
		}
	}
}
