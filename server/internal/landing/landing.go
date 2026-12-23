// Package landing renders the static product download page (/p/<product>/).
// Pages are fully self-contained: inline CSS, no JavaScript, no external
// resources. The Android QR code is an embedded PNG data URI encoding the
// APK's static download URL.
package landing

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html/template"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

// QRCodeSize is the pixel width/height of the generated QR PNG.
const QRCodeSize = 256

// Page is the view model for a product landing page.
type Page struct {
	Product     string
	ProductName string
	GeneratedAt time.Time
	Platforms   []Platform
}

// Platform is one platform card (mac or android) showing the current latest
// version plus historical versions of the selected channel.
type Platform struct {
	Platform       string
	Channel        string
	Version        string
	VersionCode    int64
	PublishedAt    string
	Notes          string
	ReleasePageURL string
	Assets         []manifest.Asset
	// APK is the asset encoded into the QR code (Android only).
	APK *manifest.Asset
	// QRDataURI is filled in by Render.
	QRDataURI template.URL
	History   []HistoryItem
}

// HistoryItem is one historical version entry on the landing page.
type HistoryItem struct {
	Version     string
	PublishedAt string
	ManifestURL string
	Assets      []manifest.Asset
}

type viewPlatform struct {
	Platform       string
	PlatformTitle  string
	Channel        string
	Version        string
	VersionCode    int64
	PublishedAt    string
	PublishedHuman string
	Notes          string
	ReleasePageURL string
	Assets         []viewAsset
	QRDataURI      template.URL
	History        []viewHistory
	IsMac          bool
	IsAndroid      bool
}

type viewAsset struct {
	Arch        string
	Filename    string
	URL         string
	SHA256      string
	Size        int64
	SizeHuman   string
	DownloadLbl string
}

type viewHistory struct {
	Version        string
	PublishedAt    string
	PublishedHuman string
	ManifestURL    string
	Assets         []viewAsset
}

type viewPage struct {
	Product     string
	ProductName string
	GeneratedAt string
	Platforms   []viewPlatform
}

var pageTemplate = template.Must(template.New("landing").Funcs(template.FuncMap{
	"archLabel": archLabel,
}).Parse(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{.ProductName}} 下载</title>
<style>
:root {
  color-scheme: light dark;
  --bg: #f5f6f8;
  --card: #ffffff;
  --text: #16181d;
  --muted: #5b6472;
  --border: #e2e6ec;
  --accent: #2563eb;
  --accent-text: #ffffff;
  --accent-hover: #1d4ed8;
  --code-bg: #f0f2f5;
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #0f1115;
    --card: #171a21;
    --text: #e8ebf0;
    --muted: #9aa4b2;
    --border: #2a303b;
    --accent: #3b82f6;
    --accent-text: #ffffff;
    --accent-hover: #60a5fa;
    --code-bg: #222833;
  }
}
* { box-sizing: border-box; }
html { -webkit-text-size-adjust: 100%; }
body {
  margin: 0;
  background: var(--bg);
  color: var(--text);
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", Roboto, Helvetica, Arial, sans-serif;
  line-height: 1.6;
}
.page { max-width: 760px; margin: 0 auto; padding: 32px 16px 48px; }
header { margin-bottom: 24px; }
h1 { font-size: 1.9rem; line-height: 1.2; margin: 0 0 4px; letter-spacing: -0.02em; }
.subtitle { color: var(--muted); margin: 0; font-size: 0.95rem; }
.card {
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 14px;
  padding: 20px;
  margin-bottom: 20px;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.04);
}
.platform-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.platform-head h2 { font-size: 1.25rem; margin: 0; }
.badge {
  display: inline-block;
  background: var(--code-bg);
  border: 1px solid var(--border);
  border-radius: 999px;
  padding: 2px 12px;
  font-size: 0.9rem;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.meta { color: var(--muted); font-size: 0.875rem; margin: 6px 0 16px; }
.meta a { color: var(--accent); }
.notes { margin: 0 0 16px; }
.notes h3 { font-size: 0.95rem; margin: 0 0 6px; color: var(--muted); font-weight: 600; }
.notes pre {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-word;
  background: var(--code-bg);
  border-radius: 10px;
  padding: 12px 14px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 0.85rem;
  line-height: 1.55;
}
.downloads { display: flex; flex-direction: column; gap: 10px; }
.btn {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  text-decoration: none;
  background: var(--accent);
  color: var(--accent-text);
  border-radius: 10px;
  padding: 12px 18px;
  font-weight: 600;
  transition: background-color 0.15s ease;
}
.btn:hover, .btn:focus-visible { background: var(--accent-hover); }
.btn-title { font-size: 1rem; }
.btn-sub { font-size: 0.78rem; font-weight: 400; opacity: 0.9; word-break: break-all; }
.android-grid { display: flex; flex-direction: column; gap: 16px; align-items: stretch; }
.qr {
  margin: 4px auto 0;
  text-align: center;
  padding: 12px;
  border: 1px solid var(--border);
  border-radius: 12px;
  background: #ffffff;
  width: fit-content;
}
.qr img { display: block; width: 200px; height: 200px; image-rendering: pixelated; }
.qr figcaption { color: #4b5563; font-size: 0.82rem; margin-top: 6px; }
details { margin-top: 16px; border-top: 1px solid var(--border); padding-top: 12px; }
summary { cursor: pointer; color: var(--muted); font-size: 0.9rem; font-weight: 600; }
.checksum ul, .history ul { list-style: none; padding: 0; margin: 10px 0 0; }
.checksum li { margin: 6px 0; font-size: 0.8rem; word-break: break-all; }
.checksum code { background: var(--code-bg); padding: 2px 6px; border-radius: 6px; font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.checksum .fname { color: var(--muted); margin-left: 6px; }
.history li { padding: 8px 0; border-bottom: 1px dashed var(--border); font-size: 0.875rem; }
.history li:last-child { border-bottom: 0; }
.history .ver { font-weight: 600; font-variant-numeric: tabular-nums; }
.history .date { color: var(--muted); font-size: 0.8rem; margin-left: 8px; }
.history .hist-links { display: block; margin-top: 2px; word-break: break-all; }
.history a { color: var(--accent); margin-right: 10px; font-size: 0.82rem; }
footer { color: var(--muted); font-size: 0.78rem; text-align: center; margin-top: 28px; }
@media (min-width: 560px) {
  .android-grid { flex-direction: row; align-items: center; }
  .android-grid .downloads { flex: 1 1 auto; }
  .android-grid .qr { flex: 0 0 auto; margin: 0; }
}
</style>
</head>
<body>
<main class="page">
  <header>
    <h1>{{.ProductName}}</h1>
    <p class="subtitle">官方安装包下载</p>
  </header>
  {{range .Platforms}}
  <section class="card platform platform-{{.Platform}}">
    <div class="platform-head">
      <h2>{{.PlatformTitle}}</h2>
      <span class="badge">v{{.Version}}</span>
    </div>
    <p class="meta">发布于 {{.PublishedHuman}}{{if .ReleasePageURL}} · <a href="{{.ReleasePageURL}}" rel="noopener noreferrer">发布说明</a>{{end}}</p>
    {{if .Notes}}<div class="notes"><h3>更新说明</h3><pre>{{.Notes}}</pre></div>{{end}}
    {{if .IsAndroid}}
    <div class="android-grid">
      <div class="downloads">
        {{range .Assets}}
        <a class="btn" href="{{.URL}}" download="{{.Filename}}">
          <span class="btn-title">下载 Android APK</span>
          <span class="btn-sub">{{.Filename}} · {{.SizeHuman}}</span>
        </a>
        {{end}}
      </div>
      {{if .QRDataURI}}
      <figure class="qr">
        <img src="{{.QRDataURI}}" width="200" height="200" alt="Android APK 下载二维码">
        <figcaption>手机扫码下载 APK</figcaption>
      </figure>
      {{end}}
    </div>
    {{else}}
    <div class="downloads">
      {{range .Assets}}
      <a class="btn" href="{{.URL}}" download="{{.Filename}}">
        <span class="btn-title">{{.DownloadLbl}}</span>
        <span class="btn-sub">{{.Filename}} · {{.SizeHuman}}</span>
      </a>
      {{end}}
    </div>
    {{end}}
    {{if .Assets}}
    <details class="checksum">
      <summary>SHA-256 校验值</summary>
      <ul>
        {{range .Assets}}<li><code>{{.SHA256}}</code><span class="fname">{{.Filename}}</span></li>{{end}}
      </ul>
    </details>
    {{end}}
    {{if .History}}
    <details class="history">
      <summary>历史版本（{{.Channel}}）</summary>
      <ul>
        {{range .History}}
        <li>
          <span class="ver">v{{.Version}}</span><span class="date">{{.PublishedHuman}}</span>
          <span class="hist-links">{{range .Assets}}<a href="{{.URL}}">{{.Filename}}</a>{{end}}<a href="{{.ManifestURL}}">版本清单 JSON</a></span>
        </li>
        {{end}}
      </ul>
    </details>
    {{end}}
  </section>
  {{end}}
  {{if not .Platforms}}
  <section class="card">
    <p>暂无可用版本。</p>
  </section>
  {{end}}
  <footer>{{.Product}} · 页面生成于 {{.GeneratedAt}}</footer>
</main>
</body>
</html>
`))

// Render produces the complete landing page HTML. QR codes are generated for
// Android platform cards from the APK's static URL.
func Render(page Page) ([]byte, error) {
	name := strings.TrimSpace(page.ProductName)
	if name == "" {
		name = page.Product
	}
	vp := viewPage{
		Product:     page.Product,
		ProductName: name,
		GeneratedAt: formatTime(page.GeneratedAt.UTC().Format(time.RFC3339)),
	}
	for _, p := range page.Platforms {
		v := viewPlatform{
			Platform:       p.Platform,
			PlatformTitle:  platformTitle(p.Platform),
			Channel:        p.Channel,
			Version:        p.Version,
			VersionCode:    p.VersionCode,
			PublishedAt:    p.PublishedAt,
			PublishedHuman: formatTime(p.PublishedAt),
			Notes:          p.Notes,
			ReleasePageURL: p.ReleasePageURL,
			IsMac:          p.Platform == manifest.PlatformMac,
			IsAndroid:      p.Platform == manifest.PlatformAndroid,
		}
		for _, a := range p.Assets {
			v.Assets = append(v.Assets, newViewAsset(p.Platform, a))
		}
		if p.Platform == manifest.PlatformAndroid && len(p.Assets) > 0 {
			apk := p.APK
			if apk == nil {
				for i := range p.Assets {
					if p.Assets[i].Arch == "universal" {
						apk = &p.Assets[i]
						break
					}
				}
				if apk == nil {
					apk = &p.Assets[0]
				}
			}
			if apk.URL != "" {
				uri, err := QRDataURI(apk.URL)
				if err != nil {
					return nil, fmt.Errorf("generate QR code for %s: %w", apk.Filename, err)
				}
				v.QRDataURI = uri
			}
		}
		for _, h := range p.History {
			vh := viewHistory{
				Version:        h.Version,
				PublishedAt:    h.PublishedAt,
				PublishedHuman: formatTime(h.PublishedAt),
				ManifestURL:    h.ManifestURL,
			}
			for _, a := range h.Assets {
				vh.Assets = append(vh.Assets, newViewAsset(p.Platform, a))
			}
			v.History = append(v.History, vh)
		}
		vp.Platforms = append(vp.Platforms, v)
	}

	var buf bytes.Buffer
	if err := pageTemplate.Execute(&buf, vp); err != nil {
		return nil, fmt.Errorf("render landing template: %w", err)
	}
	return buf.Bytes(), nil
}

func newViewAsset(platform string, a manifest.Asset) viewAsset {
	label := "下载"
	switch platform {
	case manifest.PlatformMac:
		label = "下载 macOS · " + archLabel(a.Arch)
	case manifest.PlatformAndroid:
		label = "下载 Android APK"
	}
	return viewAsset{
		Arch:        a.Arch,
		Filename:    a.Filename,
		URL:         a.URL,
		SHA256:      a.SHA256,
		Size:        a.Size,
		SizeHuman:   humanSize(a.Size),
		DownloadLbl: label,
	}
}

// QRDataURI encodes content as a QR code PNG and returns a data: URI that can
// be embedded directly in an <img> element.
func QRDataURI(content string) (template.URL, error) {
	if content == "" {
		return "", fmt.Errorf("empty QR content")
	}
	png, err := qrcode.Encode(content, qrcode.Medium, QRCodeSize)
	if err != nil {
		return "", err
	}
	return template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png)), nil
}

func platformTitle(platform string) string {
	switch platform {
	case manifest.PlatformMac:
		return "macOS"
	case manifest.PlatformAndroid:
		return "Android"
	default:
		return platform
	}
}

func archLabel(arch string) string {
	switch arch {
	case "arm64":
		return "Apple Silicon (arm64)"
	case "x86_64":
		return "Intel (x86_64)"
	case "universal":
		return "通用 APK (universal)"
	default:
		return arch
	}
}

func humanSize(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)
	switch {
	case n >= gib:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gib))
	case n >= mib:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mib))
	case n >= kib:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kib))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func formatTime(raw string) string {
	if raw == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}
