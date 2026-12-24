package landing

import (
	"bytes"
	"encoding/base64"
	stdhtml "html"
	"image/png"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dick86114/applish/server/internal/manifest"
)

const testIconURL = "/p/mytoken/assets/icon-0123456789ab.png"

var (
	linkTagRe     = regexp.MustCompile(`(?i)<link\b[^>]*>`)
	faviconLinkRe = regexp.MustCompile(`^<link rel="icon" type="(image/png|image/jpeg|image/svg\+xml)" href="([^"]*)">$`)
)

// assertOnlyFaviconLink checks that the page contains exactly one <link>
// element, that it is the favicon with an allowed MIME type, and that its href
// is either a validated same-product icon path or the inline SVG data URI.
// It returns the href attribute value.
func assertOnlyFaviconLink(t *testing.T, html, product string) string {
	t.Helper()
	links := linkTagRe.FindAllString(html, -1)
	if len(links) != 1 {
		t.Fatalf("expected exactly one <link> (favicon), got %d: %v", len(links), links)
	}
	link := links[0]
	// html/template escapes "+" in attribute values as &#43;, so match against
	// the entity-decoded markup (browsers decode entities before parsing).
	decoded := stdhtml.UnescapeString(link)
	m := faviconLinkRe.FindStringSubmatch(decoded)
	if m == nil {
		t.Fatalf("unexpected <link> markup %q", link)
	}
	lower := strings.ToLower(decoded)
	for _, forbidden := range []string{"stylesheet", "preconnect", "dns-prefetch", "preload", "prefetch", "http://", "https://", "//", "<script"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("favicon <link> contains forbidden fragment %q: %q", forbidden, link)
		}
	}
	href := m[2]
	iconPrefix := "/p/" + product + "/assets/icon-"
	if !strings.HasPrefix(href, iconPrefix) && !strings.HasPrefix(href, "data:image/svg+xml;base64,") {
		t.Errorf("favicon href is neither a product icon path nor an inline SVG data URI: %q", href)
	}
	return href
}

// assertNoExternalResources checks that the page stays zero-JS and does not
// load external resources (scripts, stylesheets, images, fonts, CSS imports).
// Ordinary navigation links in <a href> are not resource loads.
func assertNoExternalResources(t *testing.T, html string) {
	t.Helper()
	lower := strings.ToLower(html)
	for _, forbidden := range []string{"<script", "<iframe", "<object", "<embed", "@import", "javascript:", "onclick=", "cdn.", "googleapis", "jsdelivr", "unpkg"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("landing HTML contains forbidden fragment %q", forbidden)
		}
	}
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(?:src|srcset|poster)\s*=\s*["']\s*(?:https?:)?//`),
		regexp.MustCompile(`(?i)url\(\s*["']?\s*(?:https?:)?//`),
	}
	for _, re := range patterns {
		if loc := re.FindString(lower); loc != "" {
			t.Errorf("landing HTML loads an external resource: %q", loc)
		}
	}
}

// decodeFaviconSVG extracts the single favicon <link> from html, requires it
// to be the inline SVG monogram fallback, and returns the decoded SVG.
func decodeFaviconSVG(t *testing.T, html string) string {
	t.Helper()
	links := linkTagRe.FindAllString(html, -1)
	if len(links) != 1 {
		t.Fatalf("expected exactly one <link> (favicon), got %d: %v", len(links), links)
	}
	// html/template escapes "+" in attribute values as &#43;; browsers decode
	// entities before base64 decoding, so mirror that here.
	decoded := stdhtml.UnescapeString(links[0])
	const prefix = `href="data:image/svg+xml;base64,`
	idx := strings.Index(decoded, prefix)
	if idx < 0 {
		t.Fatalf("missing inline SVG favicon data URI in %q", links[0])
	}
	rest := decoded[idx+len(prefix):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		t.Fatal("unterminated favicon data URI")
	}
	raw, err := base64.StdEncoding.DecodeString(rest[:end])
	if err != nil {
		t.Fatalf("decode favicon base64: %v", err)
	}
	return string(raw)
}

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

func renderString(t *testing.T, page Page) string {
	t.Helper()
	out, err := Render(page)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	return string(out)
}

func TestRenderMacAndAndroid(t *testing.T) {
	html := renderString(t, samplePage())

	// Structure and required content.
	for _, want := range []string{
		"<!DOCTYPE html>",
		`lang="zh-CN"`,
		`name="viewport"`,
		`class="monogram"`,
		">M</div>",
		"MyToken",
		"官方安装包下载",
		"正式版 · macOS v6.5.8 · Android v6.5.8",
		"macOS v6.5.8 · Android v6.5.8",
		"v6.5.8",
		"正式版",
		"macOS",
		"Android",
		"最新正式版",
		"v6.5.8",
		"选择平台",
		"校验与历史",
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
		"versionCode 60508",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing HTML missing %q", want)
		}
	}

	// Direction B editorial structure: sticky nav, hero stage/brand summary,
	// platform cards, editorial notes and accordion sections.
	for _, want := range []string{
		`<header class="nav">`,
		`class="nav-links"`,
		`hero-grid`,
		`class="stage"`,
		`class="summary"`,
		`class="platform-grid"`,
		`class="platform-card mac"`,
		`class="platform-card android"`,
		`id="macos"`,
		`id="android"`,
		`notes-grid`,
		`id="notes"`,
		`<details class="acc checksum" open>`,
		`<details class="acc history" id="history">`,
		`href="#download"`,
		`href="#checksum"`,
		`href="#history"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing HTML missing direction-B structure %q", want)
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
		"<summary>",
		"SHA-256 校验值",
		"user-select: all",
		"summary:focus-visible",
		":focus-visible",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing HTML missing details/accessibility fragment %q", want)
		}
	}

	// Direction B design tokens, light/dark theming, responsive and
	// reduced-motion rules.
	for _, want := range []string{
		":root {",
		"@media (prefers-color-scheme: dark)",
		"--bg:",
		"--bg-alt:",
		"--surface:",
		"--ink:",
		"--muted:",
		"--hair:",
		"--accent:",
		"--btn-bg:",
		"--card-mac:",
		"--card-android:",
		"var(--surface)",
		"radial-gradient(",
		"linear-gradient(160deg",
		"position: sticky",
		"@media (max-width: 980px)",
		"@media (max-width: 760px)",
		"@media (prefers-reduced-motion: reduce)",
		"@media (prefers-contrast: more)",
		"scroll-behavior",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing HTML missing design token %q", want)
		}
	}

	// No JavaScript, external resources or fabricated demo data. The single
	// <link> allowed is the favicon; everything else stays forbidden.
	lower := strings.ToLower(html)
	for _, forbidden := range []string{"<script", "cdn.", "googleapis", "jsdelivr", "unpkg", "http://", "javascript:", "onclick=", "@import", "routin", "演示数据"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("landing HTML contains forbidden fragment %q", forbidden)
		}
	}
	if href := assertOnlyFaviconLink(t, html, "mytoken"); !strings.HasPrefix(href, "data:image/svg+xml;base64,") {
		t.Errorf("default page should use the inline SVG monogram favicon, got href %q", href)
	}
	if svg := decodeFaviconSVG(t, html); !strings.Contains(svg, ">M</text>") {
		t.Errorf("default favicon SVG missing monogram: %s", svg)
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

func TestRenderProfileFieldsAndIcon(t *testing.T) {
	page := samplePage()
	page.Tagline = "把多个大模型服务收进菜单栏 & <b>菜单</b>"
	page.WebsiteURL = "https://example.com/product"
	page.ReleasesURL = "https://example.com/releases"
	page.IconURL = testIconURL
	html := renderString(t, page)

	for _, want := range []string{
		"把多个大模型服务收进菜单栏 &amp; &lt;b&gt;菜单&lt;/b&gt;",
		`href="https://example.com/product"`,
		`href="https://example.com/releases"`,
		`<img src="/p/mytoken/assets/icon-0123456789ab.png"`,
		`<link rel="icon" type="image/png" href="/p/mytoken/assets/icon-0123456789ab.png">`,
		"访问官网",
		"查看发布页",
		"查看完整发布说明",
		`class="hero-lead">把多个大模型服务收进菜单栏`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing HTML missing profile fragment %q", want)
		}
	}
	if strings.Contains(html, `class="monogram"`) {
		t.Error("page with a valid icon should not render the monogram fallback")
	}
	if strings.Contains(html, "<b>菜单</b>") {
		t.Error("tagline was not HTML-escaped")
	}
	if href := assertOnlyFaviconLink(t, html, "mytoken"); strings.HasPrefix(href, "data:image/svg+xml") {
		t.Error("page with a valid icon should not render the default SVG favicon")
	}
	assertNoExternalResources(t, html)
}

func TestRenderUnsafeProfileFieldsDropped(t *testing.T) {
	page := samplePage()
	page.Tagline = ""
	page.WebsiteURL = "javascript:alert(1)"
	page.ReleasesURL = "https://user:pass@example.com/x"
	page.IconURL = "https://evil.example/icon.png"
	html := renderString(t, page)

	for _, forbidden := range []string{"javascript:alert", "user:pass", "evil.example", "icon.png"} {
		if strings.Contains(html, forbidden) {
			t.Errorf("unsafe profile value leaked into HTML: %q", forbidden)
		}
	}
	if !strings.Contains(html, `class="monogram"`) {
		t.Error("expected monogram fallback when iconURL is invalid")
	}
	if strings.Contains(html, `/p/mytoken/assets/`) {
		t.Error("invalid icon URL should not be rendered")
	}
	if href := assertOnlyFaviconLink(t, html, "mytoken"); !strings.HasPrefix(href, "data:image/svg+xml;base64,") {
		t.Errorf("invalid icon URL should fall back to the default favicon, got href %q", href)
	}
	if svg := decodeFaviconSVG(t, html); !strings.Contains(svg, ">M</text>") {
		t.Errorf("default favicon missing monogram: %s", svg)
	}
	if !strings.Contains(html, "官方安装包下载") {
		t.Error("expected fallback hero copy when tagline is empty")
	}
	assertNoExternalResources(t, html)
	// An icon URL belonging to another product is also rejected.
	page.IconURL = "/p/other/assets/icon-0123456789ab.png"
	html = renderString(t, page)
	if strings.Contains(html, "/p/other/assets/") {
		t.Error("cross-product icon URL should be rejected")
	}
	if href := assertOnlyFaviconLink(t, html, "mytoken"); !strings.HasPrefix(href, "data:image/svg+xml;base64,") {
		t.Errorf("cross-product icon URL should fall back to the default favicon, got href %q", href)
	}
	page.IconURL = "/p/mytoken/assets/icon-0123456789ab.svg"
	html = renderString(t, page)
	if strings.Contains(html, "icon-0123456789ab.svg") {
		t.Error("non png/jpg icon URL should be rejected")
	}
	if href := assertOnlyFaviconLink(t, html, "mytoken"); !strings.HasPrefix(href, "data:image/svg+xml;base64,") {
		t.Errorf("unsupported icon type should fall back to the default favicon, got href %q", href)
	}
}

func TestRenderFaviconUploadedIconTypes(t *testing.T) {
	cases := []struct {
		name     string
		iconURL  string
		wantType string
	}{
		{"png", "/p/mytoken/assets/icon-0123456789ab.png", "image/png"},
		{"jpg", "/p/mytoken/assets/icon-fedcba987654.jpg", "image/jpeg"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page := samplePage()
			page.IconURL = tc.iconURL
			html := renderString(t, page)
			want := `<link rel="icon" type="` + tc.wantType + `" href="` + tc.iconURL + `">`
			if !strings.Contains(html, want) {
				t.Errorf("favicon link missing: want %q", want)
			}
			if href := assertOnlyFaviconLink(t, html, "mytoken"); href != tc.iconURL {
				t.Errorf("favicon href = %q, want %q", href, tc.iconURL)
			}
			if href := assertOnlyFaviconLink(t, html, "mytoken"); strings.HasPrefix(href, "data:image/svg+xml") {
				t.Error("page with an uploaded icon must not render the fallback SVG favicon")
			}
			assertNoExternalResources(t, html)
		})
	}
}

func TestRenderFaviconFollowsIconChanges(t *testing.T) {
	pngURL := "/p/mytoken/assets/icon-0123456789ab.png"
	jpgURL := "/p/mytoken/assets/icon-fedcba987654.jpg"

	// No icon: inline SVG monogram fallback.
	page := samplePage()
	html := renderString(t, page)
	if href := assertOnlyFaviconLink(t, html, "mytoken"); !strings.HasPrefix(href, "data:image/svg+xml;base64,") {
		t.Fatalf("no icon should use the inline SVG favicon, got %q", href)
	}
	if svg := decodeFaviconSVG(t, html); !strings.Contains(svg, ">M</text>") {
		t.Errorf("default favicon missing monogram: %s", svg)
	}

	// Upload PNG: favicon switches to the product icon.
	page.IconURL = pngURL
	html = renderString(t, page)
	if !strings.Contains(html, `<link rel="icon" type="image/png" href="`+pngURL+`">`) {
		t.Error("favicon did not switch to the uploaded PNG icon")
	}
	if href := assertOnlyFaviconLink(t, html, "mytoken"); strings.HasPrefix(href, "data:image/svg+xml") {
		t.Error("fallback favicon should be gone once an icon is uploaded")
	}

	// Replace with a JPEG (new content hash): favicon follows the new href/type.
	page.IconURL = jpgURL
	html = renderString(t, page)
	if !strings.Contains(html, `<link rel="icon" type="image/jpeg" href="`+jpgURL+`">`) {
		t.Error("favicon did not switch to the replacement JPEG icon")
	}
	if strings.Contains(html, pngURL) {
		t.Error("stale PNG icon URL still rendered after replacement")
	}
	assertOnlyFaviconLink(t, html, "mytoken")

	// Remove the icon: favicon reverts to the monogram SVG and no icon path remains.
	page.IconURL = ""
	html = renderString(t, page)
	if href := assertOnlyFaviconLink(t, html, "mytoken"); !strings.HasPrefix(href, "data:image/svg+xml;base64,") {
		t.Fatalf("removed icon should revert to the inline SVG favicon, got %q", href)
	}
	if strings.Contains(html, "/p/mytoken/assets/") {
		t.Error("removed icon URL should no longer be rendered")
	}
	if svg := decodeFaviconSVG(t, html); !strings.Contains(svg, ">M</text>") {
		t.Errorf("reverted favicon missing monogram: %s", svg)
	}
	assertNoExternalResources(t, html)
}

func TestRenderFaviconMonogramEscaping(t *testing.T) {
	cases := []struct {
		name        string
		productName string
		wantText    string
	}{
		{"markup", "<b>Bad & Co</b>", "&lt;"},
		{"chinese", "我的应用", "我"},
		{"control character", "\x01App", "?"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Render(Page{Product: "mytoken", ProductName: tc.productName, GeneratedAt: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)})
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			html := string(out)
			assertOnlyFaviconLink(t, html, "mytoken")
			assertNoExternalResources(t, html)
			svg := decodeFaviconSVG(t, html)
			if !strings.Contains(svg, ">"+tc.wantText+"</text>") {
				t.Errorf("favicon SVG monogram = missing %q: %s", tc.wantText, svg)
			}
			if strings.Contains(svg, "<b>") {
				t.Errorf("unescaped markup in favicon SVG: %s", svg)
			}
			if strings.ContainsRune(svg, 0x01) {
				t.Errorf("control character leaked into favicon SVG: %q", svg)
			}
			// The only URL-like string allowed is the SVG namespace identifier.
			rest := strings.ReplaceAll(svg, `xmlns="http://www.w3.org/2000/svg"`, "")
			for _, forbidden := range []string{"<script", "<image", "<use", "xlink:href", "href=", "http://", "https://"} {
				if strings.Contains(strings.ToLower(rest), forbidden) {
					t.Errorf("favicon SVG contains forbidden fragment %q: %s", forbidden, svg)
				}
			}
		})
	}
}

func TestRenderDisplayNamePriority(t *testing.T) {
	page := samplePage()
	page.Platforms = page.Platforms[:1]
	page.Platforms[0].Assets[0].DisplayName = "macOS · 自定义安装包"
	page.Platforms[0].Assets[1].DisplayName = "macOS · Intel 安装包"
	html := renderString(t, page)

	for _, want := range []string{
		"macOS · 自定义安装包",
		"下载 macOS · 自定义安装包",
		"macOS · Intel 安装包",
		"下载 macOS · Intel 安装包",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("displayName not rendered: missing %q", want)
		}
	}
	for _, unwanted := range []string{
		"下载 macOS · Apple Silicon (arm64)",
		"下载 macOS · Intel (x86_64)",
	} {
		if strings.Contains(html, unwanted) {
			t.Errorf("default button label %q should be overridden by displayName", unwanted)
		}
	}

	// Android displayName replaces the default "下载 Android APK" label.
	page = samplePage()
	page.Platforms = page.Platforms[1:]
	page.Platforms[0].Assets[0].DisplayName = "Android 通用安装包"
	html = renderString(t, page)
	if !strings.Contains(html, "<span>下载 Android 通用安装包</span>") {
		t.Error("Android displayName not used as button label")
	}
	if strings.Contains(html, "<span>下载 Android APK</span>") {
		t.Error("default Android button label should be overridden by displayName")
	}
}

func TestRenderHeroShowsPerPlatformVersions(t *testing.T) {
	page := samplePage()
	page.Platforms[0].Version = "6.5.9"
	page.Platforms[1].Version = "6.5.8"
	html := renderString(t, page)
	for _, want := range []string{
		"正式版 · macOS v6.5.9 · Android v6.5.8",
		"macOS v6.5.9 · Android v6.5.8",
		"最新发布",
		`<span class="pc-ver">v6.5.9</span>`,
		`<span class="pc-ver">v6.5.8</span>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("hero/card version missing %q", want)
		}
	}

	// Single platform keeps the compact "正式版 vX" chip.
	page = samplePage()
	page.Platforms = page.Platforms[:1]
	page.Platforms[0].Version = "6.5.9"
	html = renderString(t, page)
	if !strings.Contains(html, "正式版 v6.5.9") {
		t.Error("single-platform hero chip missing 正式版 v6.5.9")
	}
	if strings.Contains(html, "Android v") {
		t.Error("mac-only page should not mention an Android version")
	}
}

func TestRenderApplishBranding(t *testing.T) {
	html := renderString(t, samplePage())
	for _, want := range []string{
		"由 applish 静态生成 · 页面生成于",
		"来自 applish 的正式版清单",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landing page missing applish branding %q", want)
		}
	}
	if strings.Contains(html, "app-update-platform") {
		t.Error("landing page still mentions the legacy product name")
	}
}

func TestRenderOnlyExistingArch(t *testing.T) {
	page := samplePage()
	page.Platforms[0].Assets = page.Platforms[0].Assets[:1] // arm64 only
	page.Platforms = page.Platforms[:1]
	html := renderString(t, page)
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
	html := renderString(t, page)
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
		`id="download"`,
		`id="checksum"`,
	} {
		if strings.Contains(html, unwanted) {
			t.Errorf("empty state should not contain %q", unwanted)
		}
	}
	if !strings.Contains(html, `aria-hidden="true">&lt;</div>`) {
		t.Errorf("monogram should use the escaped first character: %s", html)
	}
}

func TestRenderEmptyWithProfileIconAndTagline(t *testing.T) {
	page := Page{
		Product:     "mytoken",
		ProductName: "MyToken",
		Tagline:     "把多个大模型服务的用量收进菜单栏。",
		IconURL:     testIconURL,
		WebsiteURL:  "https://example.com/product",
		GeneratedAt: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
	}
	html := renderString(t, page)
	for _, want := range []string{
		"MyToken",
		"把多个大模型服务的用量收进菜单栏。",
		`<img src="/p/mytoken/assets/icon-0123456789ab.png"`,
		`<link rel="icon" type="image/png" href="/p/mytoken/assets/icon-0123456789ab.png">`,
		"暂无正式版本",
		`href="https://example.com/product"`,
		"访问官网",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("empty state with profile missing %q", want)
		}
	}
	for _, unwanted := range []string{
		"下载 macOS",
		"下载 Android APK",
		"SHA-256 校验值",
		"历史版本",
		"data:image/png;base64,",
		"正式版 v",
		"查看发布说明",
	} {
		if strings.Contains(html, unwanted) {
			t.Errorf("empty state with profile should not contain %q", unwanted)
		}
	}
	if strings.Contains(html, `class="monogram"`) {
		t.Error("empty state with a valid icon should not render the monogram")
	}
	assertOnlyFaviconLink(t, html, "mytoken")
	assertNoExternalResources(t, html)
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
			html := renderString(t, page)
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
