package profile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

func TestValidateInputHappyPath(t *testing.T) {
	in, err := ValidateInput(Input{
		Name:        "  MyToken  ",
		Tagline:     "  把多个大模型服务的用量、余额和重置时间，收进 macOS 菜单栏。 ",
		WebsiteURL:  " https://github.com/dick86114/MyToken ",
		ReleasesURL: "https://github.com/dick86114/MyToken/releases",
	})
	if err != nil {
		t.Fatalf("ValidateInput: %v", err)
	}
	if in.Name != "MyToken" {
		t.Errorf("Name = %q, want trimmed", in.Name)
	}
	if in.Tagline != "把多个大模型服务的用量、余额和重置时间，收进 macOS 菜单栏。" {
		t.Errorf("Tagline = %q", in.Tagline)
	}
	if in.WebsiteURL != "https://github.com/dick86114/MyToken" {
		t.Errorf("WebsiteURL = %q", in.WebsiteURL)
	}

	// Empty optional fields are allowed and cleared.
	in, err = ValidateInput(Input{Name: "App", Tagline: "", WebsiteURL: "", ReleasesURL: "  "})
	if err != nil {
		t.Fatalf("ValidateInput minimal: %v", err)
	}
	if in.Tagline != "" || in.WebsiteURL != "" || in.ReleasesURL != "" {
		t.Errorf("optional fields not cleared: %+v", in)
	}

	// 64-byte name and 160-byte tagline are accepted at the limit.
	in, err = ValidateInput(Input{Name: strings.Repeat("a", 64), Tagline: strings.Repeat("b", 160)})
	if err != nil {
		t.Fatalf("ValidateInput at limits: %v", err)
	}
	if len(in.Name) != 64 || len(in.Tagline) != 160 {
		t.Errorf("limits not preserved: %d/%d", len(in.Name), len(in.Tagline))
	}
}

func TestValidateInputRejects(t *testing.T) {
	cases := []struct {
		name  string
		in    Input
		code  string
		field string
	}{
		{"empty name", Input{Name: ""}, "invalid_name", "name"},
		{"whitespace name", Input{Name: "   "}, "invalid_name", "name"},
		{"name too long", Input{Name: strings.Repeat("a", 65)}, "invalid_name", "name"},
		{"name newline", Input{Name: "a\nb"}, "invalid_name", "name"},
		{"name tab", Input{Name: "a\tb"}, "invalid_name", "name"},
		{"name control", Input{Name: "a\x01b"}, "invalid_name", "name"},
		{"tagline too long", Input{Name: "App", Tagline: strings.Repeat("b", 161)}, "invalid_tagline", "tagline"},
		{"tagline newline", Input{Name: "App", Tagline: "a\nb"}, "invalid_tagline", "tagline"},
		{"tagline control", Input{Name: "App", Tagline: "a\x7fb"}, "invalid_tagline", "tagline"},
		{"website javascript", Input{Name: "App", WebsiteURL: "javascript:alert(1)"}, "invalid_website_url", "websiteURL"},
		{"website relative", Input{Name: "App", WebsiteURL: "/product"}, "invalid_website_url", "websiteURL"},
		{"website protocol relative", Input{Name: "App", WebsiteURL: "//example.com/x"}, "invalid_website_url", "websiteURL"},
		{"website userinfo", Input{Name: "App", WebsiteURL: "https://user:pass@example.com"}, "invalid_website_url", "websiteURL"},
		{"website no host", Input{Name: "App", WebsiteURL: "https:///path"}, "invalid_website_url", "websiteURL"},
		{"website ftp", Input{Name: "App", WebsiteURL: "ftp://example.com"}, "invalid_website_url", "websiteURL"},
		{"website control", Input{Name: "App", WebsiteURL: "https://example.com/\x00"}, "invalid_website_url", "websiteURL"},
		{"website too long", Input{Name: "App", WebsiteURL: "https://example.com/" + strings.Repeat("a", 2050)}, "invalid_website_url", "websiteURL"},
		{"releases data", Input{Name: "App", ReleasesURL: "data:text/html,x"}, "invalid_releases_url", "releasesURL"},
		{"releases userinfo", Input{Name: "App", ReleasesURL: "https://u:p@example.com/r"}, "invalid_releases_url", "releasesURL"},
		{"releases relative", Input{Name: "App", ReleasesURL: "releases"}, "invalid_releases_url", "releasesURL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateInput(tc.in)
			if err == nil {
				t.Fatalf("expected error %s", tc.code)
			}
			ve, ok := err.(*manifest.ValidationError)
			if !ok {
				t.Fatalf("error type = %T, want *manifest.ValidationError", err)
			}
			if ve.Code != tc.code {
				t.Errorf("code = %q, want %q", ve.Code, tc.code)
			}
			if ve.Field != tc.field {
				t.Errorf("field = %q, want %q", ve.Field, tc.field)
			}
			if ve.Message == "" {
				t.Error("empty error message")
			}
		})
	}
}

func TestStoreRoundTripAndDefaults(t *testing.T) {
	if got := Default("mytoken", "MyToken"); got.Name != "MyToken" || got.SchemaVersion != SchemaVersion || got.Product != "mytoken" {
		t.Errorf("Default = %+v", got)
	}
	if got := Default("mytoken", ""); got.Name != "mytoken" {
		t.Errorf("Default fallback = %+v", got)
	}

	store := NewStore(t.TempDir())
	if _, ok, err := store.Load("mytoken"); err != nil || ok {
		t.Fatalf("Load missing = ok:%v err:%v", ok, err)
	}
	want := Profile{
		SchemaVersion: SchemaVersion,
		Product:       "mytoken",
		Name:          "MyToken",
		Tagline:       "tagline",
		WebsiteURL:    "https://example.com",
		ReleasesURL:   "https://example.com/releases",
		IconURL:       IconPublicPath("mytoken", "0123456789ab", "png"),
		UpdatedAt:     "2026-12-24T00:00:00Z",
	}
	if err := store.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	path := filepath.Join(filepath.Dir(store.Dir()), "profiles", "mytoken.json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat profile: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("profile perm = %o, want 644", info.Mode().Perm())
	}
	got, ok, err := store.Load("mytoken")
	if err != nil || !ok {
		t.Fatalf("Load = ok:%v err:%v", ok, err)
	}
	if got != want {
		t.Errorf("round trip mismatch:\n got %+v\nwant %+v", got, want)
	}
	// Saving must not leave temp files behind.
	entries, err := os.ReadDir(store.Dir())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "mytoken.json" {
		t.Errorf("unexpected files in profiles dir: %v", entries)
	}
}

func TestStoreRejectsCorruptAndMismatchedProfiles(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	if err := os.MkdirAll(store.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"corrupt.json":     `{"schemaVersion":1,"product":"corrupt","name":`,
		"wrongschema.json": `{"schemaVersion":2,"product":"wrongschema","name":"App"}`,
		"mismatch.json":    `{"schemaVersion":1,"product":"other","name":"App"}`,
		"badname.json":     `{"schemaVersion":1,"product":"badname","name":""}`,
		"badicon.json":     `{"schemaVersion":1,"product":"badicon","name":"App","iconURL":"https://evil/x.png"}`,
		"trailing.json":    `{"schemaVersion":1,"product":"trailing","name":"App"} {}`,
	}
	for file, content := range cases {
		product := strings.TrimSuffix(file, ".json")
		if err := os.WriteFile(filepath.Join(store.Dir(), file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := store.Load(product); err == nil || ok {
			t.Errorf("Load(%s) = ok:%v err:%v, want error", product, ok, err)
		}
	}

	if _, err := store.Path("../escape"); err == nil {
		t.Error("Path accepted invalid product")
	}
	if err := store.Save(Profile{Product: "../escape"}); err == nil {
		t.Error("Save accepted invalid product")
	}
}

func TestIconURLHelpers(t *testing.T) {
	valid := []struct {
		product string
		url     string
	}{
		{"mytoken", "/p/mytoken/assets/icon-0123456789ab.png"},
		{"mytoken", "/p/mytoken/assets/icon-abcdef012345.jpg"},
		{"other", "/p/other/assets/icon-0123456789ab.png"},
	}
	for _, tc := range valid {
		if !ValidIconURL(tc.product, tc.url) {
			t.Errorf("ValidIconURL(%q, %q) = false, want true", tc.product, tc.url)
		}
	}
	invalid := []struct {
		product string
		url     string
	}{
		{"mytoken", ""},
		{"mytoken", "/p/other/assets/icon-0123456789ab.png"},
		{"mytoken", "/p/mytoken/assets/icon-0123456789AB.png"},
		{"mytoken", "/p/mytoken/assets/icon-0123456789a.png"},
		{"mytoken", "/p/mytoken/assets/icon-0123456789ab.svg"},
		{"mytoken", "/p/mytoken/assets/icon-0123456789ab.png/../x"},
		{"mytoken", "https://example.com/p/mytoken/assets/icon-0123456789ab.png"},
		{"../mytoken", "/p/mytoken/assets/icon-0123456789ab.png"},
	}
	for _, tc := range invalid {
		if ValidIconURL(tc.product, tc.url) {
			t.Errorf("ValidIconURL(%q, %q) = true, want false", tc.product, tc.url)
		}
	}
	if got := IconPublicPath("mytoken", "0123456789ab", "jpg"); got != "/p/mytoken/assets/icon-0123456789ab.jpg" {
		t.Errorf("IconPublicPath = %q", got)
	}
	rel, ok := IconRelPath("mytoken", "/p/mytoken/assets/icon-0123456789ab.png")
	if !ok || rel != "p/mytoken/assets/icon-0123456789ab.png" {
		t.Errorf("IconRelPath = %q, %v", rel, ok)
	}
	if _, ok := IconRelPath("mytoken", "https://evil/x.png"); ok {
		t.Error("IconRelPath accepted unsafe URL")
	}
}
