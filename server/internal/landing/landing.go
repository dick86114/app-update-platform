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
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

// QRCodeSize is the pixel width/height of the generated QR PNG.
const QRCodeSize = 256

// QRDisplaySize is the CSS pixel size the QR code is displayed at on the page.
// The PNG itself is rendered at QRCodeSize so it stays crisp on high-DPI
// screens.
const QRDisplaySize = 176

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
	QRDisplaySize  int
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
	Product            string
	ProductName        string
	Monogram           string
	HeroVersion        string
	HeroPublishedHuman string
	FooterPlatforms    string
	GeneratedAt        string
	Platforms          []viewPlatform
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
  --bg: #f3f5fb;
  --bg-top: #eef2fb;
  --bg-glow: rgba(99, 102, 241, 0.14);
  --bg-glow-2: rgba(14, 165, 233, 0.10);
  --card: #ffffff;
  --panel: #f6f8fc;
  --text: #0f172a;
  --text-soft: #334155;
  --muted: #64748b;
  --border: rgba(15, 23, 42, 0.08);
  --border-strong: rgba(15, 23, 42, 0.14);
  --accent: #2563eb;
  --accent-strong: #1d4ed8;
  --accent-soft: rgba(37, 99, 235, 0.10);
  --accent-border: rgba(37, 99, 235, 0.22);
  --accent-contrast: #ffffff;
  --brand-from: #2563eb;
  --brand-to: #4f46e5;
  --btn-from: #2563eb;
  --btn-to: #4f46e5;
  --success: #15803d;
  --success-bg: rgba(22, 163, 74, 0.12);
  --success-border: rgba(22, 163, 74, 0.24);
  --code-bg: #f1f5f9;
  --shadow-card: 0 1px 2px rgba(15, 23, 42, 0.05), 0 14px 40px -18px rgba(15, 23, 42, 0.22);
  --shadow-btn: 0 10px 22px -10px rgba(37, 99, 235, 0.55);
  --shadow-btn-hover: 0 14px 28px -12px rgba(37, 99, 235, 0.65);
  --radius-lg: 20px;
  --radius-md: 14px;
  --radius-sm: 10px;
  --radius-pill: 999px;
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #0a0e17;
    --bg-top: #0d1320;
    --bg-glow: rgba(59, 130, 246, 0.16);
    --bg-glow-2: rgba(99, 102, 241, 0.12);
    --card: #121927;
    --panel: #0e1524;
    --text: #eef2f9;
    --text-soft: #cbd5e1;
    --muted: #94a3b8;
    --border: rgba(148, 163, 184, 0.14);
    --border-strong: rgba(148, 163, 184, 0.24);
    --accent: #60a5fa;
    --accent-strong: #93c5fd;
    --accent-soft: rgba(96, 165, 250, 0.12);
    --accent-border: rgba(96, 165, 250, 0.30);
    --success: #4ade80;
    --success-bg: rgba(34, 197, 94, 0.14);
    --success-border: rgba(74, 222, 128, 0.28);
    --code-bg: #0b1220;
    --shadow-card: 0 1px 2px rgba(0, 0, 0, 0.45), 0 18px 46px -20px rgba(0, 0, 0, 0.7);
    --shadow-btn: 0 12px 26px -12px rgba(37, 99, 235, 0.65);
    --shadow-btn-hover: 0 16px 32px -12px rgba(37, 99, 235, 0.75);
  }
}
* { box-sizing: border-box; }
html { -webkit-text-size-adjust: 100%; }
body {
  margin: 0;
  min-height: 100vh;
  background-color: var(--bg);
  background-image:
    radial-gradient(60rem 32rem at 50% -12rem, var(--bg-glow), transparent 70%),
    radial-gradient(40rem 28rem at 100% 0%, var(--bg-glow-2), transparent 70%),
    linear-gradient(180deg, var(--bg-top), var(--bg) 24rem);
  background-repeat: no-repeat;
  color: var(--text);
  font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", Roboto, Helvetica, Arial, sans-serif;
  line-height: 1.6;
  -webkit-font-smoothing: antialiased;
  text-rendering: optimizeLegibility;
}
.page { width: 100%; max-width: 820px; margin: 0 auto; padding: clamp(1.75rem, 5vw, 3.25rem) clamp(1rem, 4vw, 1.5rem) 3rem; }
.hero { display: flex; align-items: center; gap: 1rem; margin-bottom: 1.75rem; }
.monogram {
  flex: 0 0 auto;
  width: 68px;
  height: 68px;
  display: grid;
  place-items: center;
  border-radius: 20px;
  background: linear-gradient(135deg, var(--brand-from), var(--brand-to));
  color: #ffffff;
  font-size: 2rem;
  font-weight: 700;
  line-height: 1;
  letter-spacing: -0.02em;
  box-shadow: 0 12px 28px -10px rgba(37, 99, 235, 0.55), inset 0 1px 0 rgba(255, 255, 255, 0.28);
  user-select: none;
}
.hero-text { min-width: 0; }
.hero h1 { margin: 0; font-size: clamp(1.75rem, 4.5vw, 2.25rem); line-height: 1.15; letter-spacing: -0.025em; font-weight: 700; }
.subtitle { margin: 0.25rem 0 0; color: var(--muted); font-size: 0.98rem; }
.hero-chips { display: flex; flex-wrap: wrap; gap: 0.5rem; margin-top: 0.75rem; }
.chip {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.24rem 0.7rem;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-strong);
  background: var(--card);
  color: var(--text-soft);
  font-size: 0.8rem;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
}
.chip-stable { background: var(--accent-soft); border-color: var(--accent-border); color: var(--accent); font-weight: 600; }
.chip-dot { width: 7px; height: 7px; border-radius: 50%; background: var(--success); }
.card {
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  padding: clamp(1.15rem, 4vw, 1.75rem);
  margin-bottom: 1.25rem;
  box-shadow: var(--shadow-card);
}
.platform-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 0.75rem 1rem; flex-wrap: wrap; }
.platform-identity { display: flex; align-items: center; gap: 0.875rem; min-width: 0; }
.platform-icon {
  flex: 0 0 auto;
  width: 46px;
  height: 46px;
  display: grid;
  place-items: center;
  border-radius: 14px;
  background: var(--accent-soft);
  border: 1px solid var(--border);
  color: var(--accent);
}
.platform-icon svg { width: 26px; height: 26px; display: block; }
.platform-title-row { display: flex; align-items: center; flex-wrap: wrap; gap: 0.5rem; }
.platform-title-row h2 { margin: 0; font-size: 1.3rem; line-height: 1.25; letter-spacing: -0.015em; }
.pill {
  display: inline-flex;
  align-items: center;
  padding: 0.12rem 0.62rem;
  border-radius: var(--radius-pill);
  background: var(--code-bg);
  border: 1px solid var(--border);
  color: var(--text);
  font-size: 0.82rem;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  letter-spacing: 0.01em;
}
.tag-stable {
  display: inline-flex;
  align-items: center;
  gap: 0.3rem;
  padding: 0.12rem 0.6rem;
  border-radius: var(--radius-pill);
  background: var(--success-bg);
  border: 1px solid var(--success-border);
  color: var(--success);
  font-size: 0.76rem;
  font-weight: 600;
}
.tag-stable::before { content: ""; width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
.meta { margin: 0.3rem 0 0; color: var(--muted); font-size: 0.85rem; font-variant-numeric: tabular-nums; }
.release-link {
  display: inline-flex;
  align-items: center;
  gap: 0.3rem;
  padding: 0.35rem 0.65rem;
  border-radius: var(--radius-sm);
  color: var(--accent);
  text-decoration: none;
  font-size: 0.875rem;
  font-weight: 600;
  transition: background-color 0.15s ease, color 0.15s ease;
}
.release-link:hover { background: var(--accent-soft); color: var(--accent-strong); }
.release-link:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.release-link svg { width: 14px; height: 14px; }
.notes { margin-top: 1.15rem; }
.notes h3 { margin: 0 0 0.45rem; font-size: 0.8rem; font-weight: 600; letter-spacing: 0.06em; color: var(--muted); }
.notes-body {
  margin: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  word-break: break-word;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  padding: 0.875rem 1rem;
  font-family: inherit;
  font-size: 0.9rem;
  line-height: 1.65;
  color: var(--text-soft);
}
.downloads { display: flex; flex-direction: column; gap: 0.75rem; margin-top: 1.15rem; }
.btn {
  display: flex;
  align-items: center;
  gap: 0.85rem;
  min-height: 68px;
  padding: 0.9rem 1.15rem;
  border-radius: var(--radius-md);
  background: linear-gradient(135deg, var(--btn-from), var(--btn-to));
  color: var(--accent-contrast);
  text-decoration: none;
  box-shadow: var(--shadow-btn);
  transition: transform 0.15s ease, box-shadow 0.15s ease, filter 0.15s ease;
}
.btn:hover { transform: translateY(-1px); filter: brightness(1.06); box-shadow: var(--shadow-btn-hover); }
.btn:active { transform: translateY(0); filter: brightness(0.98); }
.btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 3px; }
.btn-icon {
  flex: 0 0 auto;
  width: 40px;
  height: 40px;
  display: grid;
  place-items: center;
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.16);
  border: 1px solid rgba(255, 255, 255, 0.22);
}
.btn-icon svg { width: 20px; height: 20px; display: block; }
.btn-text { display: flex; flex-direction: column; gap: 0.12rem; min-width: 0; text-align: left; }
.btn-title { font-size: 1rem; font-weight: 600; line-height: 1.3; }
.btn-sub { font-size: 0.78rem; font-weight: 400; opacity: 0.88; overflow-wrap: anywhere; word-break: break-all; font-variant-numeric: tabular-nums; }
.android-grid { display: flex; flex-direction: column; gap: 1rem; margin-top: 1.15rem; }
.android-grid .downloads { margin-top: 0; flex: 1 1 auto; }
.qr {
  margin: 0 auto;
  padding: 0.65rem 0.65rem 0.55rem;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  background: #ffffff;
  box-shadow: 0 8px 22px -14px rgba(15, 23, 42, 0.35);
  width: fit-content;
  text-align: center;
}
.qr img { display: block; width: 176px; height: 176px; image-rendering: pixelated; border-radius: 4px; }
.qr figcaption { margin-top: 0.35rem; color: #475569; font-size: 0.78rem; font-weight: 500; }
@media (min-width: 600px) {
  .android-grid { flex-direction: row; align-items: center; gap: 1.25rem; }
  .android-grid .downloads { flex: 1 1 auto; display: flex; flex-direction: column; justify-content: center; }
  .android-grid .downloads .btn { min-height: 76px; }
  .qr { flex: 0 0 auto; margin: 0; }
}
.disclosure {
  margin-top: 1.15rem;
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--panel);
  overflow: hidden;
}
.disclosure summary {
  display: flex;
  align-items: center;
  gap: 0.55rem;
  padding: 0.75rem 0.95rem;
  cursor: pointer;
  list-style: none;
  color: var(--text-soft);
  font-size: 0.88rem;
  font-weight: 600;
  border-radius: var(--radius-md);
  transition: background-color 0.15s ease, color 0.15s ease;
}
.disclosure summary::-webkit-details-marker { display: none; }
.disclosure summary::marker { content: ""; }
.disclosure summary:hover { background: var(--accent-soft); color: var(--text); }
.disclosure summary:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.disclosure .chev { flex: 0 0 auto; color: var(--muted); transition: transform 0.18s ease; }
.disclosure[open] .chev { transform: rotate(90deg); }
.summary-hint { margin-left: auto; color: var(--muted); font-size: 0.78rem; font-weight: 500; font-variant-numeric: tabular-nums; }
.disclosure-body { padding: 0.15rem 0.95rem 0.95rem; }
.checksum-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.6rem; }
.checksum-list li { display: flex; flex-direction: column; gap: 0.3rem; }
.checksum-file { font-size: 0.8rem; color: var(--muted); overflow-wrap: anywhere; }
.checksum-hash {
  display: block;
  padding: 0.5rem 0.65rem;
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  background: var(--code-bg);
  color: var(--text-soft);
  font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, "Liberation Mono", monospace;
  font-size: 0.78rem;
  line-height: 1.5;
  overflow-wrap: anywhere;
  word-break: break-all;
  user-select: all;
  -webkit-user-select: all;
}
.history-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.65rem; }
.history-item {
  padding: 0.7rem 0.8rem;
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  background: var(--card);
}
.history-head { display: flex; align-items: baseline; flex-wrap: wrap; gap: 0.25rem 0.6rem; }
.history .ver { font-size: 0.9rem; font-weight: 600; font-variant-numeric: tabular-nums; }
.history .date { color: var(--muted); font-size: 0.78rem; font-variant-numeric: tabular-nums; }
.hist-links { display: flex; flex-wrap: wrap; gap: 0.25rem 0.9rem; margin-top: 0.35rem; }
.hist-links a { color: var(--accent); text-decoration: none; font-size: 0.8rem; overflow-wrap: anywhere; word-break: break-all; }
.hist-links a:hover { text-decoration: underline; }
.hist-links a:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: 4px; }
.empty { text-align: center; padding: 3rem 1.5rem; }
.empty-icon {
  width: 64px;
  height: 64px;
  margin: 0 auto 1rem;
  display: grid;
  place-items: center;
  border-radius: 18px;
  background: var(--accent-soft);
  border: 1px solid var(--border);
  color: var(--accent);
}
.empty-icon svg { width: 30px; height: 30px; }
.empty h2 { margin: 0 0 0.35rem; font-size: 1.2rem; letter-spacing: -0.015em; }
.empty p { margin: 0; color: var(--muted); font-size: 0.9rem; }
.footer {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0.2rem;
  margin-top: 2.25rem;
  text-align: center;
  color: var(--muted);
  font-size: 0.8rem;
}
.footer-brand { font-weight: 500; }
.footer-generated { font-size: 0.72rem; opacity: 0.7; font-variant-numeric: tabular-nums; }
@media (max-width: 480px) {
  .monogram { width: 56px; height: 56px; border-radius: 16px; font-size: 1.65rem; }
  .notes-body { font-size: 0.86rem; }
  .btn { padding: 0.85rem 1rem; gap: 0.75rem; }
}
@media (prefers-reduced-motion: reduce) {
  .btn, .disclosure .chev, .disclosure summary, .release-link { transition: none; }
  .btn:hover { transform: none; }
}
</style>
</head>
<body>
<main class="page">
  <header class="hero">
    <div class="monogram" aria-hidden="true">{{.Monogram}}</div>
    <div class="hero-text">
      <h1>{{.ProductName}}</h1>
      <p class="subtitle">官方安装包下载</p>
      {{if .HeroVersion}}
      <div class="hero-chips">
        <span class="chip chip-stable"><span class="chip-dot" aria-hidden="true"></span>正式版 v{{.HeroVersion}}</span>
        {{if .HeroPublishedHuman}}<span class="chip">发布于 {{.HeroPublishedHuman}}</span>{{end}}
      </div>
      {{end}}
    </div>
  </header>
  {{range .Platforms}}
  <section class="card platform platform-{{.Platform}}">
    <div class="platform-head">
      <div class="platform-identity">
        <span class="platform-icon" aria-hidden="true">
          {{if .IsMac}}<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3.5" y="4" width="17" height="11.5" rx="2.2"/><path d="M2 19.5h20"/></svg>{{else if .IsAndroid}}<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M7.5 10a4.5 4.5 0 0 1 9 0"/><path d="M8.2 6.6 6.8 5.2M15.8 6.6l1.4-1.4"/><rect x="7.5" y="10" width="9" height="8" rx="2"/><path d="M9 18v1.6M15 18v1.6"/><circle cx="10.3" cy="12.6" r=".5" fill="currentColor" stroke="none"/><circle cx="13.7" cy="12.6" r=".5" fill="currentColor" stroke="none"/></svg>{{else}}<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="4" width="16" height="16" rx="3"/></svg>{{end}}
        </span>
        <div>
          <div class="platform-title-row">
            <h2>{{.PlatformTitle}}</h2>
            <span class="pill">v{{.Version}}</span>
            <span class="tag-stable">正式版</span>
          </div>
          <p class="meta">发布于 {{.PublishedHuman}}</p>
        </div>
      </div>
      {{if .ReleasePageURL}}<a class="release-link" href="{{.ReleasePageURL}}" rel="noopener noreferrer">查看发布说明<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 17 17 7"/><path d="M9 7h8v8"/></svg></a>{{end}}
    </div>
    {{if .Notes}}<div class="notes"><h3>更新说明</h3><pre class="notes-body">{{.Notes}}</pre></div>{{end}}
    {{if .IsAndroid}}
    <div class="android-grid">
      <div class="downloads">
        {{range .Assets}}
        <a class="btn" href="{{.URL}}" download="{{.Filename}}">
          <span class="btn-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4v11"/><path d="m7.5 11.5 4.5 4.5 4.5-4.5"/><path d="M5 20h14"/></svg></span>
          <span class="btn-text">
            <span class="btn-title">{{.DownloadLbl}}</span>
            <span class="btn-sub">{{.Filename}} · {{.SizeHuman}}</span>
          </span>
        </a>
        {{end}}
      </div>
      {{if .QRDataURI}}
      <figure class="qr">
        <img src="{{.QRDataURI}}" width="{{.QRDisplaySize}}" height="{{.QRDisplaySize}}" alt="Android APK 下载二维码">
        <figcaption>手机扫码下载 APK</figcaption>
      </figure>
      {{end}}
    </div>
    {{else}}
    <div class="downloads">
      {{range .Assets}}
      <a class="btn" href="{{.URL}}" download="{{.Filename}}">
        <span class="btn-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4v11"/><path d="m7.5 11.5 4.5 4.5 4.5-4.5"/><path d="M5 20h14"/></svg></span>
        <span class="btn-text">
          <span class="btn-title">{{.DownloadLbl}}</span>
          <span class="btn-sub">{{.Filename}} · {{.SizeHuman}}</span>
        </span>
      </a>
      {{end}}
    </div>
    {{end}}
    {{if .Assets}}
    <details class="disclosure checksum">
      <summary>
        <svg class="chev" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m9 6 6 6-6 6"/></svg>
        <span>SHA-256 校验值</span>
        <span class="summary-hint">{{len .Assets}} 个文件</span>
      </summary>
      <div class="disclosure-body">
        <ul class="checksum-list">
          {{range .Assets}}<li><span class="checksum-file">{{.Filename}}</span><code class="checksum-hash">{{.SHA256}}</code></li>{{end}}
        </ul>
      </div>
    </details>
    {{end}}
    {{if .History}}
    <details class="disclosure history">
      <summary>
        <svg class="chev" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m9 6 6 6-6 6"/></svg>
        <span>历史版本（{{.Channel}}）</span>
        <span class="summary-hint">{{len .History}} 个版本</span>
      </summary>
      <div class="disclosure-body">
        <ul class="history-list">
          {{range .History}}
          <li class="history-item">
            <div class="history-head"><span class="ver">v{{.Version}}</span><span class="date">{{.PublishedHuman}}</span></div>
            <div class="hist-links">{{range .Assets}}<a href="{{.URL}}">{{.Filename}}</a>{{end}}<a href="{{.ManifestURL}}">版本清单 JSON</a></div>
          </li>
          {{end}}
        </ul>
      </div>
    </details>
    {{end}}
  </section>
  {{end}}
  {{if not .Platforms}}
  <section class="card empty">
    <div class="empty-icon" aria-hidden="true">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M21 8.5 12 3 3 8.5v7L12 21l9-5.5v-7z"/><path d="M3 8.5 12 14l9-5.5"/><path d="M12 14v7"/></svg>
    </div>
    <h2>暂无正式版本</h2>
    <p>当前还没有可下载的正式版安装包，请稍后再来查看。</p>
  </section>
  {{end}}
  <footer class="footer">
    <span class="footer-brand">{{.ProductName}}{{if .FooterPlatforms}} · {{.FooterPlatforms}}{{end}}</span>
    <span class="footer-generated">页面生成于 {{.GeneratedAt}}</span>
  </footer>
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
		Monogram:    monogram(name),
		GeneratedAt: formatTime(page.GeneratedAt.UTC().Format(time.RFC3339)),
	}
	var platformTitles []string
	for _, p := range page.Platforms {
		title := platformTitle(p.Platform)
		platformTitles = append(platformTitles, title)
		v := viewPlatform{
			Platform:       p.Platform,
			PlatformTitle:  title,
			Channel:        p.Channel,
			Version:        p.Version,
			VersionCode:    p.VersionCode,
			PublishedAt:    p.PublishedAt,
			PublishedHuman: formatTime(p.PublishedAt),
			Notes:          p.Notes,
			ReleasePageURL: safeHTTPURL(p.ReleasePageURL),
			IsMac:          p.Platform == manifest.PlatformMac,
			IsAndroid:      p.Platform == manifest.PlatformAndroid,
			QRDisplaySize:  QRDisplaySize,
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
	if len(vp.Platforms) > 0 {
		vp.HeroVersion = vp.Platforms[0].Version
		vp.HeroPublishedHuman = vp.Platforms[0].PublishedHuman
	}
	vp.FooterPlatforms = strings.Join(platformTitles, " / ")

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

// safeHTTPURL returns raw when it is an absolute http(s) URL with a host and
// no control characters or userinfo; otherwise it returns "". Only URLs that
// pass this check are rendered as links on the landing page.
func safeHTTPURL(raw string) string {
	if len(raw) > 2048 {
		return ""
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return ""
	}
	if u.Host == "" || u.User != nil {
		return ""
	}
	return raw
}

// monogram returns the first character of the product name for the hero
// avatar, falling back to "?" when the name is empty.
func monogram(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "?"
	}
	r, _ := utf8.DecodeRuneInString(name)
	return strings.ToUpper(string(r))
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
