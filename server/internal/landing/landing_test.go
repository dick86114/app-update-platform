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
				Notes:       "Android 更新\n支持扫码下载",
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
		`lang="zh-CN"`,
		`name="viewport"`,
		`class="monogram"`,
		">M</div>",
		"MyToken",
		"官方安装包下载",
		"正式版 v6.5.8",
		"v6.5.8",
		"正式版",
		"macOS",
		"Android",
		"Apple Silicon (arm64)",
		"Intel (x86_64)",
		"MyToken-6.5.8-arm64.dmg",
		"MyToken-6.5.8-x86_64.zip",
		`download="MyToken-6.5.8-arm64.dmg"`,
		"下载 macOS · Apple Silicon (arm64)",
		"下载 macOS · Intel (x86_64)",
		"下载 Android APK",
		"MyToken-6.5.8-android.apk",
		"手机扫码下载 APK",
		"查看发布说明",
		"历史版本",
		"历史版本（stable）",
		"v6.5.7",
		"版本清单 JSON",
		"https://download.example.com/manifests/mytoken/mac/stable/versions/6.5.7.json",
		"https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
		strings.Repeat("a", 64),
		strings.Repeat("d", 64),
		"10.0 MB",
		"20.0 MB",
		"9.0 MB",
		"MyToken · macOS / Android",
		"页面生成于",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing HTML missing %q", want)
		}
	}

	// Notes are HTML-escaped and newlines preserved by the pre-wrap panel.
	if strings.Contains(html, "<script>") {
		t.Error("unescaped <script> in landing HTML")
	}
	for _, want := range []string{
		"&lt;script&gt;",
		"修复问题 &amp;",
		"alert(&#34;x&#34;)",
		"支持扫码下载",
		`class="notes-body"`,
		"white-space: pre-wrap",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing HTML missing escaped notes fragment %q", want)
		}
	}

	// Details sections for SHA-256 checksums and history with accessible summaries.
	for _, want := range []string{
		`<details class="disclosure checksum">`,
		`<details class="disclosure history">`,
		"<summary>",
		"SHA-256 校验值",
		"user-select: all",
		"summary:focus-visible",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing HTML missing details/accessibility fragment %q", want)
		}
	}

	// Unified design tokens and light/dark theming.
	for _, want := range []string{
		":root {",
		"@media (prefers-color-scheme: dark)",
		"--bg:",
		"--card:",
		"--panel:",
		"--text:",
		"--muted:",
		"--border:",
		"--accent:",
		"--radius-lg:",
		"--shadow-card:",
		"var(--card)",
		"linear-gradient(135deg, var(--brand-from), var(--brand-to))",
		"radial-gradient(",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing HTML missing design token %q", want)
		}
	}

	// No JavaScript or external resources.
	lower := strings.ToLower(html)
	for _, forbidden := range []string{"<script", "<link", "cdn.", "googleapis", "jsdelivr", "unpkg", "http://", "javascript:", "onclick=", "@import"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("landing HTML contains forbidden fragment %q", forbidden)
		}
	}

	// Embedded QR data URI must decode to a valid PNG of the configured size,
	// and be displayed at QRDisplaySize.
	if !strings.Contains(html, `width="176" height="176"`) {
		t.Error("QR image does not use the compact display size")
	}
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
	if strings.Contains(html, "手机扫码下载 APK") {
		t.Error("mac-only page should not include Android scan caption")
	}
}

func TestRenderAndroidOnlyAndMissingReleaseLink(t *testing.T) {
	page := samplePage()
	page.Platforms = page.Platforms[1:]
	out, err := Render(page)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	html := string(out)
	for _, want := range []string{"Android", "下载 Android APK", "手机扫码下载 APK", "data:image/png;base64,"} {
		if !strings.Contains(html, want) {
			t.Errorf("android-only page missing %q", want)
		}
	}
	if strings.Contains(html, "查看发布说明") {
		t.Error("Android card without releasePageURL must not render a release link")
	}
	if strings.Contains(html, "macOS") {
		t.Error("android-only page should not mention macOS")
	}
	if !strings.Contains(html, "MyToken · Android") {
		t.Error("footer missing product and platform")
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
	for _, want := range []string{
		"暂无正式版本",
		"当前还没有可下载的正式版安装包",
		`class="card empty"`,
		"官方安装包下载",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("empty state missing %q", want)
		}
	}
	for _, unwanted := range []string{
		"下载 Android APK",
		"SHA-256 校验值",
		"历史版本",
		"data:image/png;base64,",
		`class="hero-chips"`,
		"正式版 v",
		"查看发布说明",
	} {
		if strings.Contains(html, unwanted) {
			t.Errorf("empty state should not contain %q", unwanted)
		}
	}
	if !strings.Contains(html, `aria-hidden="true">&lt;</div>`) {
		t.Errorf("monogram should use the escaped first character: %s", html)
	}
}

func TestRenderEmptyDisplayNameFallsBackToProductID(t *testing.T) {
	out, err := Render(Page{Product: "mytoken", GeneratedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)
	if !strings.Contains(html, "<title>mytoken 下载</title>") {
		t.Error("missing product fallback name in title")
	}
	if !strings.Contains(html, "mytoken") {
		t.Error("missing product fallback name")
	}
	if !strings.Contains(html, "暂无正式版本") {
		t.Error("missing empty state")
	}
	// Monogram is upper-cased first letter.
	if !strings.Contains(html, ">M</div>") {
		t.Error("missing monogram for fallback product id")
	}
}

func TestRenderReleasePageURLSafety(t *testing.T) {
	cases := []struct {
		name      string
		url       string
		wantLink  bool
		wantHref  string
		forbidden string
	}{
		{
			name:     "https with query escaped",
			url:      "https://example.com/releases/tag/v1?x=1&y=2",
			wantLink: true,
			wantHref: `href="https://example.com/releases/tag/v1?x=1&amp;y=2"`,
		},
		{
			name:     "http allowed",
			url:      "http://example.com/release",
			wantLink: true,
			wantHref: `href="http://example.com/release"`,
		},
		{
			name:      "javascript scheme dropped",
			url:       `javascript:alert(1)`,
			forbidden: "javascript:alert",
		},
		{
			name:      "data scheme dropped",
			url:       "data:text/html,<script>alert(1)</script>",
			forbidden: "data:text/html",
		},
		{
			name:      "protocol relative dropped",
			url:       "//evil.example/path",
			forbidden: "evil.example",
		},
		{
			name:      "userinfo dropped",
			url:       "https://user:pass@example.com/x",
			forbidden: "user:pass",
		},
		{
			name:     "quote injection normalized and escaped",
			url:      `https://example.com/x" onmouseover="alert(1)`,
			wantLink: true,
			wantHref: `href="https://example.com/x%22%20onmouseover=%22alert%281%29"`,
			// The raw attribute-breaking sequence must not survive.
			forbidden: `onmouseover="alert(1)`,
		},
		{
			name:      "control character dropped",
			url:       "https://example.com/x\n<script>",
			forbidden: "<script>",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page := samplePage()
			page.Platforms = page.Platforms[:1]
			page.Platforms[0].ReleasePageURL = tc.url
			out, err := Render(page)
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			html := string(out)
			if strings.Contains(html, "<script>") {
				t.Error("unescaped script tag in HTML")
			}
			if tc.forbidden != "" && strings.Contains(html, tc.forbidden) {
				t.Errorf("HTML contains forbidden fragment %q", tc.forbidden)
			}
			if tc.wantLink {
				if !strings.Contains(html, "查看发布说明") {
					t.Error("missing release link")
				}
				if !strings.Contains(html, tc.wantHref) {
					t.Errorf("missing expected href %q", tc.wantHref)
				}
			} else {
				if strings.Contains(html, "查看发布说明") {
					t.Error("unsafe release URL should not render a link")
				}
			}
		})
	}
}

func TestSafeHTTPURL(t *testing.T) {
	valid := []string{"https://example.com/a", "http://example.com", "HTTPS://Example.com/x?y=1"}
	for _, raw := range valid {
		if got := safeHTTPURL(raw); got == "" {
			t.Errorf("safeHTTPURL(%q) rejected a valid URL", raw)
		}
	}
	invalid := []string{"", "javascript:alert(1)", "data:text/html,x", "//example.com", "https://user@example.com", "/relative", "ftp://example.com", "https://example.com/\x00", " https://example.com\n"}
	for _, raw := range invalid {
		if got := safeHTTPURL(raw); got != "" {
			t.Errorf("safeHTTPURL(%q) = %q, want empty", raw, got)
		}
	}
}

func TestMonogram(t *testing.T) {
	cases := map[string]string{
		"MyToken":  "M",
		"mytoken":  "M",
		"我的应用":     "我",
		"  padded": "P",
		"":         "?",
		"   ":      "?",
		"<b>x":     "<",
	}
	for in, want := range cases {
		if got := monogram(in); got != want {
			t.Errorf("monogram(%q) = %q, want %q", in, got, want)
		}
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
