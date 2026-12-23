package landing

import (
	"bytes"
	"encoding/base64"
	stdhtml "html"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

func samplePage() Page {
	return Page{
		Product:     "mytoken",
		ProductName: "MyToken",
		GeneratedAt: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
		Platforms: []Platform{
			{
				Platform:       "mac",
				Channel:        "stable",
				Version:        "6.5.8",
				PublishedAt:    "2026-12-23T12:00:00Z",
				Notes:          "修复问题 & <script>alert(\"x\")</script>\n第二行",
				ReleasePageURL: "https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
				Assets: []manifest.Asset{
					{Arch: "arm64", Filename: "MyToken-6.5.8-arm64.dmg", URL: "https://download.example.com/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg", SHA256: strings.Repeat("a", 64), Size: 10 * 1024 * 1024},
					{Arch: "x86_64", Filename: "MyToken-6.5.8-x86_64.zip", URL: "https://download.example.com/files/mytoken/mac/6.5.8/MyToken-6.5.8-x86_64.zip", SHA256: strings.Repeat("b", 64), Size: 9 * 1024 * 1024},
				},
				History: []HistoryItem{
					{Version: "6.5.7", PublishedAt: "2026-12-01T08:00:00Z", ManifestURL: "https://download.example.com/manifests/mytoken/mac/stable/versions/6.5.7.json", Assets: []manifest.Asset{{Arch: "arm64", Filename: "MyToken-6.5.7-arm64.dmg", URL: "https://download.example.com/files/mytoken/mac/6.5.7/MyToken-6.5.7-arm64.dmg", SHA256: strings.Repeat("c", 64), Size: 1000}}},
				},
			},
			{
				Platform:    "android",
				Channel:     "stable",
				Version:     "6.5.8",
				VersionCode: 60508,
				PublishedAt: "2026-12-23T12:00:00Z",
				Notes:       "Android 更新",
				Assets: []manifest.Asset{
					{Arch: "universal", Filename: "MyToken-6.5.8-android.apk", URL: "https://download.example.com/files/mytoken/android/6.5.8/MyToken-6.5.8-android.apk", SHA256: strings.Repeat("d", 64), Size: 20 * 1024 * 1024},
				},
			},
		},
	}
}

func TestRenderMacAndAndroid(t *testing.T) {
	out, err := Render(samplePage())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	html := string(out)

	// Structure and required content.
	for _, want := range []string{
		"<!DOCTYPE html>",
		`name="viewport"`,
		"MyToken",
		"v6.5.8",
		"macOS",
		"Apple Silicon (arm64)",
		"Intel (x86_64)",
		"MyToken-6.5.8-arm64.dmg",
		"MyToken-6.5.8-x86_64.zip",
		"下载 Android APK",
		"MyToken-6.5.8-android.apk",
		"手机扫码下载 APK",
		"历史版本",
		"v6.5.7",
		"版本清单 JSON",
		"https://download.example.com/manifests/mytoken/mac/stable/versions/6.5.7.json",
		"https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
		strings.Repeat("a", 64),
		"10.0 MB",
		"20.0 MB",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing HTML missing %q", want)
		}
	}

	// Notes and product name are HTML-escaped.
	if strings.Contains(html, "<script>") {
		t.Error("unescaped <script> in landing HTML")
	}
	for _, want := range []string{"&lt;script&gt;", "修复问题 &amp;", "alert(&#34;x&#34;)"} {
		if !strings.Contains(html, want) {
			t.Errorf("expected escaped notes fragment %q", want)
		}
	}

	// No JavaScript or external resources.
	lower := strings.ToLower(html)
	for _, forbidden := range []string{"<script", "<link", "cdn.", "googleapis", "jsdelivr", "unpkg", "http://"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("landing HTML contains forbidden fragment %q", forbidden)
		}
	}

	// Embedded QR data URI must decode to a valid PNG of the configured size.
	idx := strings.Index(html, "data:image/png;base64,")
	if idx < 0 {
		t.Fatal("missing QR data URI")
	}
	rest := html[idx+len("data:image/png;base64,"):]
	end := strings.IndexAny(rest, `"'`)
	if end < 0 {
		t.Fatal("unterminated QR data URI")
	}
	// html/template escapes "+" as &#43; inside URL attributes; browsers
	// decode entities before base64 decoding, so mirror that here.
	raw, err := base64.StdEncoding.DecodeString(stdhtml.UnescapeString(rest[:end]))
	if err != nil {
		t.Fatalf("decode QR base64: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("QR is not a valid PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != QRCodeSize || b.Dy() != QRCodeSize {
		t.Errorf("QR dimensions = %dx%d, want %dx%d", b.Dx(), b.Dy(), QRCodeSize, QRCodeSize)
	}
}

func TestRenderOnlyExistingArch(t *testing.T) {
	page := samplePage()
	page.Platforms[0].Assets = page.Platforms[0].Assets[:1] // arm64 only
	page.Platforms = page.Platforms[:1]
	out, err := Render(page)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	html := string(out)
	if !strings.Contains(html, "Apple Silicon (arm64)") {
		t.Error("missing arm64 button")
	}
	if strings.Contains(html, "Intel (x86_64)") || strings.Contains(html, "MyToken-6.5.8-x86_64.zip") {
		t.Error("x86_64 button should not be rendered when asset is absent")
	}
	if strings.Contains(html, "data:image/png;base64,") {
		t.Error("mac-only page should not include a QR code")
	}
}

func TestQRChangesWithURL(t *testing.T) {
	a, err := QRDataURI("https://download.example.com/files/p/android/1.0.0/a.apk")
	if err != nil {
		t.Fatal(err)
	}
	b, err := QRDataURI("https://download.example.com/files/p/android/1.0.1/b.apk")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Error("QR data URI did not change with content")
	}
	if _, err := QRDataURI(""); err == nil {
		t.Error("expected error for empty QR content")
	}
}

func TestRenderEmptyAndEscapingDisplayName(t *testing.T) {
	out, err := Render(Page{Product: "p", ProductName: "<b>Bad & Co</b>", GeneratedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)
	if !strings.Contains(html, "&lt;b&gt;Bad &amp; Co&lt;/b&gt;") {
		t.Errorf("product name not escaped: %s", html)
	}
	if strings.Contains(html, "<b>Bad") {
		t.Error("raw HTML in product name")
	}
	if !strings.Contains(html, "暂无可用版本") {
		t.Error("missing empty state")
	}
}

func TestHumanSize(t *testing.T) {
	cases := map[int64]string{0: "0 B", 512: "512 B", 1536: "1.5 KB", 10 * 1024 * 1024: "10.0 MB", 3 * 1024 * 1024 * 1024: "3.00 GB"}
	for n, want := range cases {
		if got := humanSize(n); got != want {
			t.Errorf("humanSize(%d) = %q, want %q", n, got, want)
		}
	}
}
