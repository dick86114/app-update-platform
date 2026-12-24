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
	"github.com/dick86114/app-update-platform/server/internal/profile"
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
	Tagline     string
	IconURL     string
	WebsiteURL  string
	ReleasesURL string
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
	Anchor         string
	Channel        string
	Version        string
	VersionCode    int64
	PublishedAt    string
	PublishedHuman string
	Notes          string
	NotesVersion   string
	ReleasePageURL string
	Subtitle       string
	SummaryFile    string
	SummarySize    string
	ChecksumShort  string
	Assets         []viewAsset
	QRDataURI      template.URL
	QRDisplaySize  int
	QRURL          string
	History        []viewHistory
	IsMac          bool
	IsAndroid      bool
}

type viewAsset struct {
	Arch         string
	Filename     string
	DisplayName  string
	DisplayLabel string
	URL          string
	SHA256       string
	Size         int64
	SizeHuman    string
	DownloadLbl  string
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
	Tagline            string
	IconURL            string
	FaviconType        string
	FaviconHref        template.URL
	WebsiteURL         string
	ReleasesURL        string
	HeroLead           string
	HeroDesc           string
	HeroVersionChip    string
	NavVersionChip     string
	HeroPublishedHuman string
	HeroMeta           string
	HeroMac            bool
	HeroAndroid        bool
	SummaryVersion     string
	NotesVersion       string
	DownloadIntro      string
	FooterPlatforms    string
	GeneratedAt        string
	HasNotes           bool
	HasHistory         bool
	AssetCount         int
	HistoryCount       int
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
<link rel="icon" type="{{.FaviconType}}" href="{{.FaviconHref}}">
<style>
:root {
  color-scheme: light dark;
  --font: -apple-system, BlinkMacSystemFont, "SF Pro Display", "SF Pro Text", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", system-ui, sans-serif;
  --mono: ui-monospace, "SF Mono", SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace;
  --bg: #ffffff;
  --bg-alt: #f5f5f7;
  --surface: #ffffff;
  --surface-2: #f5f5f7;
  --ink: #1d1d1f;
  --ink-2: #424246;
  --muted: #6e6e73;
  --hair: rgba(0, 0, 0, 0.1);
  --hair-soft: rgba(0, 0, 0, 0.06);
  --accent: #0066cc;
  --accent-hover: #0058b0;
  --btn-bg: #0071e3;
  --btn-hover: #0062c4;
  --accent-soft: rgba(0, 113, 227, 0.09);
  --accent-line: rgba(0, 113, 227, 0.22);
  --green: #1a7f37;
  --green-bg: rgba(52, 199, 89, 0.14);
  --stage-1: #e9f3ff;
  --stage-2: #f7faff;
  --card-mac: linear-gradient(155deg, #edf5ff 0%, #f7f9fc 70%);
  --card-android: linear-gradient(155deg, #ecf9f0 0%, #f7f9fc 70%);
  --shadow-stage: 0 44px 90px -54px rgba(0, 64, 150, 0.45);
  --shadow-pop: 0 26px 60px -26px rgba(15, 40, 80, 0.35), 0 2px 6px rgba(15, 40, 80, 0.06);
  --nav-bg: rgba(255, 255, 255, 0.72);
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #000000;
    --bg-alt: #101012;
    --surface: #161618;
    --surface-2: #1c1c1f;
    --ink: #f5f5f7;
    --ink-2: #cfcfd4;
    --muted: #9c9ca3;
    --hair: rgba(255, 255, 255, 0.13);
    --hair-soft: rgba(255, 255, 255, 0.08);
    --accent: #2997ff;
    --accent-hover: #57adff;
    --btn-bg: #0a6ad1;
    --btn-hover: #095cb8;
    --accent-soft: rgba(41, 151, 255, 0.14);
    --accent-line: rgba(41, 151, 255, 0.32);
    --green: #56d97c;
    --green-bg: rgba(48, 209, 88, 0.16);
    --stage-1: #0f1c2e;
    --stage-2: #0b0d11;
    --card-mac: linear-gradient(155deg, #101a29 0%, #141519 72%);
    --card-android: linear-gradient(155deg, #0e1f18 0%, #141519 72%);
    --shadow-stage: 0 44px 90px -54px rgba(0, 0, 0, 0.9);
    --shadow-pop: 0 26px 60px -26px rgba(0, 0, 0, 0.8), 0 2px 6px rgba(0, 0, 0, 0.4);
    --nav-bg: rgba(22, 22, 24, 0.72);
  }
}
*, *::before, *::after { box-sizing: border-box; }
html { -webkit-text-size-adjust: 100%; }
@media (prefers-reduced-motion: no-preference) {
  html { scroll-behavior: smooth; }
}
body {
  margin: 0;
  font-family: var(--font);
  font-size: 17px;
  line-height: 1.55;
  color: var(--ink);
  background: var(--bg);
  -webkit-font-smoothing: antialiased;
  text-rendering: optimizeLegibility;
}
a { color: var(--accent); }
button, summary { font-family: inherit; }
:focus-visible { outline: 2px solid var(--accent); outline-offset: 3px; border-radius: 8px; }
.skip {
  position: absolute; left: 16px; top: -64px; z-index: 80; padding: 10px 16px; border-radius: 999px;
  background: var(--btn-bg); color: #fff; font-size: 14px; font-weight: 600; text-decoration: none;
}
.skip:focus { top: 14px; }
.wrap { width: min(1200px, calc(100% - 48px)); margin: 0 auto; }

/* Nav */
.nav {
  position: sticky; top: 0; z-index: 50;
  background: var(--nav-bg);
  -webkit-backdrop-filter: saturate(180%) blur(20px);
  backdrop-filter: saturate(180%) blur(20px);
  border-bottom: 1px solid var(--hair-soft);
}
.nav-in { height: 52px; display: flex; align-items: center; gap: 22px; }
.nav-brand { display: inline-flex; align-items: center; gap: 9px; text-decoration: none; color: var(--ink); font-size: 17px; font-weight: 650; letter-spacing: -0.015em; min-width: 0; }
.nav-mark { width: 26px; height: 26px; border-radius: 7px; overflow: hidden; display: grid; place-items: center; flex: 0 0 auto; box-shadow: 0 3px 8px -3px rgba(10, 25, 45, 0.5); }
.nav-mark img { width: 26px; height: 26px; display: block; object-fit: cover; }
.mark-mono { width: 100%; height: 100%; display: grid; place-items: center; background: linear-gradient(135deg, #1c2532, #2f6fed); color: #ffffff; font-size: 13px; font-weight: 700; line-height: 1; }
.nav-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.nav-div { width: 1px; height: 16px; background: var(--hair); margin: 0 2px; flex: 0 0 auto; }
.nav-brand small { font-size: 13px; font-weight: 500; color: var(--muted); letter-spacing: 0; }
.nav-links { display: flex; align-items: center; gap: 4px; margin: 0 auto; }
.nav-links a { display: inline-flex; align-items: center; min-height: 32px; padding: 0 12px; border-radius: 999px; color: var(--ink-2); text-decoration: none; font-size: 13px; font-weight: 500; transition: background-color 0.15s ease, color 0.15s ease; }
.nav-links a:hover { background: var(--accent-soft); color: var(--ink); }
.nav-right { display: flex; align-items: center; gap: 12px; margin-left: auto; }
.nav-pill {
  display: inline-flex; align-items: center; gap: 6px; padding: 5px 11px; border-radius: 999px;
  background: var(--green-bg); color: var(--green); font-size: 12px; font-weight: 600; white-space: nowrap; font-variant-numeric: tabular-nums;
}
.dot { width: 6px; height: 6px; border-radius: 50%; background: currentColor; flex: 0 0 auto; }
.nav-release { display: inline-flex; align-items: center; gap: 3px; color: var(--accent); text-decoration: none; font-size: 13px; font-weight: 550; white-space: nowrap; }
.nav-release:hover { text-decoration: underline; }
.nav-release svg { width: 12px; height: 12px; }

/* Hero */
.hero {
  background:
    radial-gradient(46rem 30rem at 82% 16%, rgba(120, 180, 255, 0.22), transparent 68%),
    linear-gradient(180deg, var(--bg) 0%, var(--stage-2) 72%, var(--bg) 100%);
  padding: 66px 0 70px;
}
.hero-grid { display: grid; grid-template-columns: minmax(0, 1.02fr) minmax(0, 0.98fr); gap: 54px; align-items: center; }
.hero-copy { min-width: 0; }
.release-line { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; font-size: 14px; color: var(--muted); font-variant-numeric: tabular-nums; }
.release-line .nav-pill { padding: 4px 10px; }
.hero h1 {
  margin: 18px 0 14px;
  font-size: clamp(3.4rem, 7.2vw, 6.4rem);
  line-height: 0.96;
  letter-spacing: -0.052em;
  font-weight: 700;
  overflow-wrap: anywhere;
}
.hero-lead {
  margin: 0;
  max-width: 520px;
  font-size: clamp(1.2rem, 2.05vw, 1.5rem);
  line-height: 1.42;
  font-weight: 600;
  letter-spacing: -0.018em;
  color: var(--ink);
  text-wrap: balance;
  overflow-wrap: anywhere;
}
.hero-desc { margin: 14px 0 0; max-width: 500px; font-size: 16px; line-height: 1.62; color: var(--muted); }
.hero-cta { display: flex; flex-wrap: wrap; align-items: center; gap: 12px 16px; margin-top: 28px; }
.pill-btn {
  display: inline-flex; align-items: center; justify-content: center; gap: 8px;
  min-height: 50px; padding: 0 26px; border-radius: 999px;
  font-size: 16px; font-weight: 600; text-decoration: none; border: 1px solid transparent;
  transition: background-color 0.16s ease, transform 0.12s ease, box-shadow 0.16s ease, border-color 0.16s ease;
}
.pill-btn svg { width: 17px; height: 17px; }
.pill-btn-primary { background: var(--btn-bg); color: #fff; box-shadow: 0 10px 24px -12px rgba(0, 113, 227, 0.8); }
.pill-btn-primary:hover { background: var(--btn-hover); }
.pill-btn-secondary { background: var(--surface); color: var(--ink); border-color: var(--hair); }
.pill-btn-secondary:hover { border-color: var(--accent-line); background: var(--accent-soft); }
.pill-btn:active { transform: scale(0.98); }
.hero-meta { margin: 18px 0 0; font-size: 13px; color: var(--muted); font-variant-numeric: tabular-nums; }
.hero-links { display: flex; flex-wrap: wrap; gap: 8px 18px; margin-top: 20px; }
.hero-links a { display: inline-flex; align-items: center; gap: 4px; min-height: 28px; font-size: 14px; font-weight: 550; text-decoration: none; }
.hero-links a:hover { text-decoration: underline; }
.hero-links svg { width: 13px; height: 13px; }

/* Product stage */
.stage-wrap { min-width: 0; }
.stage {
  position: relative; border-radius: 32px; padding: 34px 24px 24px;
  background:
    radial-gradient(28rem 20rem at 18% 0%, rgba(255, 255, 255, 0.7), transparent 62%),
    linear-gradient(160deg, var(--stage-1), var(--stage-2));
  border: 1px solid var(--hair-soft);
  box-shadow: var(--shadow-stage);
}
@media (prefers-color-scheme: dark) {
  .stage { background: radial-gradient(28rem 20rem at 18% 0%, rgba(60, 130, 230, 0.18), transparent 62%), linear-gradient(160deg, var(--stage-1), var(--stage-2)); }
}
.app-badge {
  position: absolute; top: -22px; left: 22px; width: 70px; height: 70px; border-radius: 18px; overflow: hidden;
  box-shadow: 0 16px 32px -14px rgba(10, 25, 45, 0.6), inset 0 1px 0 rgba(255, 255, 255, 0.2);
  border: 3px solid var(--surface); background: var(--surface);
}
.app-badge img { width: 100%; height: 100%; display: block; object-fit: cover; }
.monogram {
  width: 100%; height: 100%; display: grid; place-items: center;
  background: linear-gradient(135deg, #1c2532, #2f6fed);
  color: #ffffff; font-size: 2rem; font-weight: 700; line-height: 1; letter-spacing: -0.02em;
  user-select: none;
}
.menubar {
  display: flex; align-items: center; gap: 12px; min-height: 34px; padding: 0 12px; margin-top: 18px;
  background: rgba(255, 255, 255, 0.72); border: 1px solid rgba(0, 0, 0, 0.06); border-radius: 11px;
  -webkit-backdrop-filter: blur(14px); backdrop-filter: blur(14px);
  font-size: 12px; color: #1d1d1f;
  box-shadow: 0 6px 18px -12px rgba(15, 30, 50, 0.35);
}
@media (prefers-color-scheme: dark) {
  .menubar { background: rgba(38, 40, 46, 0.88); border-color: rgba(255, 255, 255, 0.1); color: #f0f0f2; }
}
.mb-left { display: inline-flex; align-items: center; gap: 6px; font-weight: 650; min-width: 0; }
.mb-left > .mb-mark { width: 16px; height: 16px; border-radius: 4px; overflow: hidden; display: grid; place-items: center; flex: 0 0 auto; }
.mb-mark img { width: 16px; height: 16px; display: block; object-fit: cover; }
.mb-mark .mark-mono { font-size: 9px; }
.mb-menu { display: flex; gap: 12px; color: inherit; opacity: 0.74; font-weight: 500; }
.mb-right { margin-left: auto; display: inline-flex; align-items: center; gap: 10px; font-variant-numeric: tabular-nums; font-weight: 550; white-space: nowrap; }
.mb-meter { display: inline-flex; align-items: center; gap: 5px; padding: 2px 7px; border-radius: 6px; background: rgba(0, 113, 227, 0.12); color: #005bb8; font-weight: 650; }
@media (prefers-color-scheme: dark) { .mb-meter { background: rgba(41, 151, 255, 0.2); color: #7cc0ff; } }
.summary {
  margin: 18px auto 0; width: calc(100% - 12px); padding: 16px;
  background: rgba(255, 255, 255, 0.92); border: 1px solid rgba(0, 0, 0, 0.08); border-radius: 22px;
  -webkit-backdrop-filter: blur(22px) saturate(160%); backdrop-filter: blur(22px) saturate(160%);
  box-shadow: var(--shadow-pop); color: #1d1d1f;
}
@media (prefers-color-scheme: dark) {
  .summary { background: rgba(30, 32, 37, 0.94); border-color: rgba(255, 255, 255, 0.12); color: #f5f5f7; }
}
.summary-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 8px; }
.summary-title { min-width: 0; }
.summary-title strong { display: block; font-size: 15px; font-weight: 650; letter-spacing: -0.01em; }
.summary-title span { font-size: 12px; color: #6e6e73; }
@media (prefers-color-scheme: dark) { .summary-title span { color: #9c9ca3; } }
.summary-row { display: flex; align-items: baseline; flex-wrap: wrap; gap: 4px 8px; padding: 10px 0; border-top: 1px solid rgba(0, 0, 0, 0.08); }
@media (prefers-color-scheme: dark) { .summary-row { border-top-color: rgba(255, 255, 255, 0.1); } }
.summary-plat { font-size: 13.5px; font-weight: 650; }
.summary-ver { font-family: var(--mono); font-size: 12px; font-weight: 600; padding: 2px 7px; border-radius: 999px; background: rgba(118, 118, 128, 0.14); }
.summary-file { flex: 1 1 100%; font-family: var(--mono); font-size: 11.5px; color: #6e6e73; overflow-wrap: anywhere; }
.summary-size { font-size: 12px; color: #6e6e73; font-variant-numeric: tabular-nums; }
@media (prefers-color-scheme: dark) { .summary-file, .summary-size { color: #9c9ca3; } }
.summary-foot { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-top: 6px; padding-top: 10px; border-top: 1px solid rgba(0, 0, 0, 0.08); font-size: 12px; font-variant-numeric: tabular-nums; }
@media (prefers-color-scheme: dark) { .summary-foot { border-top-color: rgba(255, 255, 255, 0.1); } }
.summary-status { display: inline-flex; align-items: center; gap: 5px; font-weight: 600; color: #1a7f37; }
@media (prefers-color-scheme: dark) { .summary-status { color: #56d97c; } }
.summary-status .dot { width: 6px; height: 6px; }
.summary-foot a { font-weight: 600; text-decoration: none; }
.summary-foot a:hover { text-decoration: underline; }
.summary-empty strong { display: block; font-size: 15px; font-weight: 650; overflow-wrap: anywhere; }
.summary-empty p { margin: 6px 0 0; font-size: 13px; color: #6e6e73; }
@media (prefers-color-scheme: dark) { .summary-empty p { color: #9c9ca3; } }
.stage-caption { margin: 12px 2px 0; font-size: 12px; color: var(--muted); text-align: center; }

/* Sections */
.section { padding: 84px 0; }
.section-alt { background: var(--bg-alt); }
.sec-head { display: flex; align-items: flex-end; justify-content: space-between; gap: 24px; margin-bottom: 32px; }
.sec-head h2 { margin: 0; font-size: clamp(2rem, 3.5vw, 2.75rem); line-height: 1.08; font-weight: 700; letter-spacing: -0.035em; }
.sec-head p { margin: 0 0 4px; max-width: 340px; font-size: 15px; line-height: 1.55; color: var(--muted); text-align: right; }

/* Platform cards */
.platform-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 22px; align-items: stretch; }
.platform-card {
  display: flex; flex-direction: column; padding: 30px; border-radius: 28px;
  border: 1px solid var(--hair-soft);
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.03);
  min-width: 0;
}
.platform-card.mac { background: var(--card-mac); }
.platform-card.android { background: var(--card-android); }
.platform-card.other { background: var(--bg-alt); }
.pc-head { display: flex; align-items: center; gap: 14px; }
.pc-icon {
  width: 50px; height: 50px; flex: 0 0 auto; border-radius: 14px; display: grid; place-items: center;
  background: var(--surface); border: 1px solid var(--hair-soft); color: var(--accent);
  box-shadow: 0 6px 14px -10px rgba(10, 30, 60, 0.35);
}
.platform-card.android .pc-icon { color: var(--green); }
.pc-icon svg { width: 25px; height: 25px; }
.pc-head h3 { margin: 0; font-size: 27px; line-height: 1.15; font-weight: 650; letter-spacing: -0.025em; }
.pc-head p { margin: 2px 0 0; font-size: 14px; color: var(--muted); overflow-wrap: anywhere; }
.pc-ver { margin-left: auto; align-self: flex-start; font-family: var(--mono); font-size: 12px; font-weight: 600; padding: 4px 9px; border-radius: 999px; background: var(--surface); border: 1px solid var(--hair-soft); color: var(--ink-2); white-space: nowrap; }
.pc-assets { margin-top: 22px; }
.pc-asset { padding-top: 18px; border-top: 1px solid var(--hair); }
.pc-asset + .pc-asset { margin-top: 18px; }
.pc-file { min-width: 0; }
.pc-name { margin: 0; font-size: 16px; font-weight: 650; letter-spacing: -0.012em; overflow-wrap: anywhere; }
.pc-meta { margin: 5px 0 0; font-size: 14px; color: var(--muted); font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.pc-btn {
  display: flex; align-items: center; justify-content: center; gap: 8px; width: 100%; min-height: 52px; margin-top: 16px; padding: 0 20px;
  border-radius: 999px; background: var(--btn-bg); color: #fff; text-decoration: none; font-size: 16px; font-weight: 600;
  box-shadow: 0 10px 24px -14px rgba(0, 113, 227, 0.85);
  transition: background-color 0.16s ease, transform 0.12s ease;
}
.pc-btn:hover { background: var(--btn-hover); }
.pc-btn:active { transform: scale(0.985); }
.pc-btn svg { width: 18px; height: 18px; flex: 0 0 auto; }
.pc-btn span { overflow-wrap: anywhere; }
.pc-links { display: flex; flex-wrap: wrap; gap: 6px 18px; margin-top: 15px; }
.pc-links a { display: inline-flex; align-items: center; gap: 4px; min-height: 28px; font-size: 13.5px; font-weight: 550; text-decoration: none; }
.pc-links a:hover { text-decoration: underline; }
.pc-links svg { width: 12px; height: 12px; }
.pc-qr {
  display: flex; align-items: center; gap: 16px; margin-top: 20px; padding-top: 18px; border-top: 1px solid var(--hair);
}
.pc-qr-box { width: 132px; height: 132px; flex: 0 0 auto; padding: 9px; background: #fff; border-radius: 16px; border: 1px solid var(--hair-soft); box-shadow: 0 12px 26px -18px rgba(10, 25, 45, 0.45); }
.pc-qr-box img { display: block; width: 100%; height: 100%; image-rendering: pixelated; border-radius: 4px; }
.pc-qr-copy { min-width: 0; }
.pc-qr-copy strong { display: block; font-size: 15px; font-weight: 650; }
.pc-qr-copy p { margin: 4px 0 0; font-size: 14px; line-height: 1.55; color: var(--muted); }
.pc-qr-copy code { display: inline-block; margin-top: 7px; font-family: var(--mono); font-size: 12px; color: var(--ink-2); word-break: break-all; }

/* Release notes editorial */
.notes-grid { display: grid; grid-template-columns: 280px minmax(0, 1fr); gap: 56px; align-items: start; }
.notes-aside { position: sticky; top: 80px; }
.notes-aside h2 { margin: 0 0 12px; font-size: clamp(2rem, 3.5vw, 2.75rem); line-height: 1.08; font-weight: 700; letter-spacing: -0.035em; }
.notes-aside .aside-meta { margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 8px; font-size: 14px; color: var(--muted); font-variant-numeric: tabular-nums; }
.notes-aside .aside-link { display: inline-flex; align-items: center; gap: 4px; margin-top: 14px; min-height: 32px; font-size: 14px; font-weight: 550; text-decoration: none; }
.notes-aside .aside-link:hover { text-decoration: underline; }
.notes-aside .aside-link svg { width: 13px; height: 13px; }
.notes-main { min-width: 0; }
.note-block { padding: 4px 0 22px; border-top: 1px solid var(--hair); }
.note-block:first-child { padding-top: 0; border-top: 0; }
.note-block + .note-block { padding-top: 22px; }
.note-block h3 { margin: 0 0 10px; font-size: 14px; font-weight: 650; color: var(--ink); letter-spacing: 0.01em; }
.notes-body {
  margin: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  word-break: break-word;
  font-family: inherit;
  font-size: 17px;
  line-height: 1.7;
  color: var(--ink-2);
}

/* Checksum & history accordions */
.acc-panel { background: var(--surface); border: 1px solid var(--hair-soft); border-radius: 28px; overflow: hidden; box-shadow: 0 1px 2px rgba(0, 0, 0, 0.03); }
.acc + .acc { border-top: 1px solid var(--hair); }
.acc summary {
  display: flex; align-items: center; gap: 12px; min-height: 78px; padding: 0 28px; cursor: pointer; list-style: none;
  font-size: 20px; font-weight: 650; letter-spacing: -0.02em; color: var(--ink);
  transition: background-color 0.15s ease;
}
.acc summary::-webkit-details-marker { display: none; }
.acc summary::marker { content: ""; }
.acc summary:hover { background: var(--hair-soft); }
.acc summary:focus-visible { outline-offset: -4px; border-radius: 24px; }
.acc-hint { margin-left: auto; font-size: 13px; font-weight: 500; color: var(--muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
.acc-plus { width: 18px; height: 18px; color: var(--muted); transition: transform 0.2s ease; flex: 0 0 auto; }
.acc[open] .acc-plus { transform: rotate(45deg); }
.acc-body { padding: 0 28px 26px; }
.hash-row { padding: 14px 0; border-top: 1px solid var(--hair); }
.hash-row:first-child { border-top: 0; padding-top: 2px; }
.hash-file { display: flex; flex-wrap: wrap; align-items: center; gap: 7px; font-size: 14px; font-weight: 600; margin-bottom: 8px; overflow-wrap: anywhere; }
.hash-file span { font-family: var(--mono); font-size: 12px; font-weight: 500; color: var(--muted); }
.hash-code {
  display: block; padding: 11px 13px; border-radius: 12px; background: var(--bg-alt);
  font-family: var(--mono); font-size: 13px; line-height: 1.55; color: var(--ink-2);
  overflow-wrap: anywhere; word-break: break-all; user-select: all; -webkit-user-select: all;
}
.hist-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 32px; }
.hist-col { min-width: 0; }
.hist-col h3 { margin: 0 0 6px; font-size: 13px; font-weight: 600; color: var(--muted); }
.hist-item { padding: 12px 0; border-top: 1px solid var(--hair); }
.hist-item:first-of-type { border-top: 0; }
.hist-top { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; }
.hist-ver { font-size: 15px; font-weight: 650; font-variant-numeric: tabular-nums; }
.hist-date { font-size: 12.5px; color: var(--muted); font-variant-numeric: tabular-nums; }
.hist-links { display: flex; flex-wrap: wrap; gap: 4px 14px; margin-top: 4px; font-size: 13px; }
.hist-links a { text-decoration: none; overflow-wrap: anywhere; }
.hist-links a:hover { text-decoration: underline; }

/* Empty state */
.card.empty {
  background: var(--surface); border: 1px solid var(--hair-soft); border-radius: 28px;
  padding: 48px 24px; text-align: center; max-width: 640px; margin: 0 auto;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.03);
}
.empty-icon {
  width: 72px; height: 72px; margin: 0 auto 18px; border-radius: 20px; overflow: hidden;
  display: grid; place-items: center; background: var(--surface-2); border: 1px solid var(--hair-soft);
  box-shadow: 0 12px 26px -18px rgba(10, 25, 45, 0.45);
}
.empty-icon img { width: 100%; height: 100%; display: block; object-fit: cover; }
.empty-icon .monogram { font-size: 2rem; }
.empty h2 { margin: 0 0 8px; font-size: 1.5rem; letter-spacing: -0.02em; }
.empty p { margin: 0; color: var(--muted); font-size: 15px; }

/* Footer */
.footer { border-top: 1px solid var(--hair-soft); padding: 26px 0 40px; font-size: 12.5px; color: var(--muted); }
.footer-in { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px 24px; }
.footer-brand { display: inline-flex; align-items: center; gap: 8px; color: var(--ink); font-size: 13px; font-weight: 600; }
.footer-brand .f-mark { width: 22px; height: 22px; border-radius: 6px; overflow: hidden; display: grid; place-items: center; flex: 0 0 auto; }
.f-mark img { width: 22px; height: 22px; display: block; object-fit: cover; }
.f-mark .mark-mono { font-size: 11px; }
.footer a { color: var(--accent); text-decoration: none; }
.footer a:hover { text-decoration: underline; }
.footer-generated { font-variant-numeric: tabular-nums; }

@media (max-width: 980px) {
  .hero-grid { grid-template-columns: 1fr; gap: 46px; }
  .hero { padding: 44px 0 56px; }
  .stage-wrap { max-width: 560px; margin: 0 auto; width: 100%; }
  .notes-grid { grid-template-columns: 1fr; gap: 22px; }
  .notes-aside { position: static; }
  .sec-head { flex-direction: column; align-items: flex-start; gap: 10px; }
  .sec-head p { text-align: left; max-width: 460px; }
}
@media (max-width: 760px) {
  body { font-size: 16px; }
  .wrap { width: calc(100% - 36px); }
  .nav-in { height: 48px; gap: 10px; }
  .nav-links { display: none; }
  .nav-brand small, .nav-brand .nav-div { display: none; }
  .nav-release { display: none; }
  .nav-right { gap: 8px; }
  .nav-pill { max-width: 52vw; overflow: hidden; text-overflow: ellipsis; }
  .hero { padding: 30px 0 42px; }
  .hero h1 { margin: 14px 0 12px; font-size: clamp(2.9rem, 15vw, 4.4rem); }
  .hero-lead { font-size: 20px; }
  .hero-desc { font-size: 15px; }
  .hero-cta { flex-direction: column; align-items: stretch; gap: 10px; margin-top: 22px; }
  .pill-btn { min-height: 50px; width: 100%; }
  .hero-meta { font-size: 12.5px; }
  .hero-links { margin-top: 16px; }
  .stage { padding: 32px 12px 14px; border-radius: 26px; }
  .app-badge { width: 58px; height: 58px; top: -18px; left: 16px; border-radius: 15px; }
  .monogram { font-size: 1.65rem; }
  .menubar { padding: 0 9px; gap: 8px; font-size: 12px; min-height: 32px; }
  .mb-menu { display: none; }
  .mb-right { gap: 7px; }
  .summary { width: 100%; margin-top: 14px; padding: 12px; border-radius: 18px; }
  .section { padding: 56px 0; }
  .sec-head { margin-bottom: 24px; }
  .platform-grid { grid-template-columns: 1fr; gap: 16px; }
  .platform-card { padding: 22px; border-radius: 24px; }
  .pc-head h3 { font-size: 24px; }
  .platform-card .pc-ver { display: none; }
  .pc-btn { font-size: 15px; padding: 0 14px; }
  .pc-qr { flex-direction: column; align-items: center; text-align: center; gap: 14px; }
  .pc-qr-box { width: 150px; height: 150px; }
  .notes-grid { gap: 18px; }
  .notes-body { font-size: 16px; }
  .acc summary { min-height: 68px; padding: 0 18px; font-size: 17px; gap: 9px; }
  .acc-hint { font-size: 12px; }
  .acc-body { padding: 0 18px 20px; }
  .hash-code { font-size: 12.5px; padding: 10px; }
  .hist-grid { grid-template-columns: 1fr; gap: 20px; }
  .footer { padding: 22px 0 32px; }
  .footer-in { flex-direction: column; align-items: flex-start; gap: 8px; }
}
@media (prefers-reduced-motion: reduce) {
  *, *::before, *::after { transition-duration: 0.001ms !important; animation: none !important; scroll-behavior: auto !important; }
  .pill-btn:active, .pc-btn:active { transform: none; }
}
@media (prefers-reduced-transparency: reduce) {
  .nav, .menubar, .summary { -webkit-backdrop-filter: none; backdrop-filter: none; background: var(--surface); }
  .summary { border-color: var(--hair); }
}
@media (prefers-contrast: more) {
  :root { --hair: rgba(0, 0, 0, 0.32); --hair-soft: rgba(0, 0, 0, 0.24); --muted: #3c3c40; }
}
</style>
</head>
<body>
<a class="skip" href="#top">跳到内容</a>
{{if .Platforms}}
<header class="nav">
  <div class="wrap nav-in">
    <a class="nav-brand" href="#top" aria-label="{{.ProductName}} 下载页顶部">
      <span class="nav-mark">{{if .IconURL}}<img src="{{.IconURL}}" alt="" width="26" height="26">{{else}}<span class="mark-mono" aria-hidden="true">{{.Monogram}}</span>{{end}}</span>
      <span class="nav-name">{{.ProductName}}</span>
      <span class="nav-div" aria-hidden="true"></span>
      <small>下载</small>
    </a>
    <nav class="nav-links" aria-label="页面导航">
      <a href="#download">下载</a>
      {{if .HasNotes}}<a href="#notes">更新说明</a>{{end}}
      <a href="#checksum">校验值</a>
      {{if .HasHistory}}<a href="#history">历史版本</a>{{end}}
    </nav>
    <div class="nav-right">
      <span class="nav-pill"><span class="dot" aria-hidden="true"></span>{{.NavVersionChip}} 正式版</span>
      {{if .ReleasesURL}}<a class="nav-release" href="{{.ReleasesURL}}" target="_blank" rel="noopener noreferrer">发布页<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 17 17 7"/><path d="M9 7h8v8"/></svg></a>{{end}}
    </div>
  </div>
</header>
{{end}}
<main id="top">
  <section class="hero" aria-labelledby="hero-title">
    <div class="wrap hero-grid">
      <div class="hero-copy">
        {{if .Platforms}}
        <div class="release-line">
          <span class="nav-pill"><span class="dot" aria-hidden="true"></span>{{.HeroVersionChip}}</span>
          {{if .HeroPublishedHuman}}<span>发布于 {{.HeroPublishedHuman}}</span>{{end}}
        </div>
        {{end}}
        <h1 id="hero-title">{{.ProductName}}</h1>
        <p class="hero-lead">{{.HeroLead}}</p>
        <p class="hero-desc">{{.HeroDesc}}</p>
        {{if .Platforms}}
        <div class="hero-cta">
          {{if .HeroMac}}<a class="pill-btn pill-btn-primary" href="#macos"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 4v11"/><path d="m7.5 11.5 4.5 4.5 4.5-4.5"/><path d="M5 20h14"/></svg>下载 macOS 版</a>{{end}}
          {{if .HeroAndroid}}<a class="pill-btn {{if .HeroMac}}pill-btn-secondary{{else}}pill-btn-primary{{end}}" href="#android"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 4v11"/><path d="m7.5 11.5 4.5 4.5 4.5-4.5"/><path d="M5 20h14"/></svg>下载 Android APK</a>{{end}}
        </div>
        {{if .HeroMeta}}<p class="hero-meta">{{.HeroMeta}}</p>{{end}}
        {{end}}
        <div class="hero-links">
          {{if .HasNotes}}<a href="#notes">查看本次更新<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 5v14"/><path d="m6 13 6 6 6-6"/></svg></a>{{end}}
          {{if .Platforms}}<a href="#checksum">核对 SHA-256 校验值<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 5v14"/><path d="m6 13 6 6 6-6"/></svg></a>{{end}}
          {{if .WebsiteURL}}<a href="{{.WebsiteURL}}" target="_blank" rel="noopener noreferrer">访问官网<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 17 17 7"/><path d="M9 7h8v8"/></svg></a>{{end}}
          {{if .ReleasesURL}}<a href="{{.ReleasesURL}}" target="_blank" rel="noopener noreferrer">查看发布页<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 17 17 7"/><path d="M9 7h8v8"/></svg></a>{{end}}
        </div>
      </div>
      <div class="stage-wrap">
        <div class="stage">
          <div class="app-badge">{{if .IconURL}}<img src="{{.IconURL}}" alt="{{.ProductName}} 图标" width="70" height="70">{{else}}<div class="monogram" aria-hidden="true">{{.Monogram}}</div>{{end}}</div>
          <div class="menubar" aria-hidden="true">
            <span class="mb-left"><span class="mb-mark">{{if .IconURL}}<img src="{{.IconURL}}" alt="" width="16" height="16">{{else}}<span class="mark-mono" aria-hidden="true">{{.Monogram}}</span>{{end}}</span>{{.ProductName}}</span>
            <span class="mb-menu"><span>正式版</span><span>校验</span><span>历史</span></span>
            <span class="mb-right">{{if .NavVersionChip}}<span class="mb-meter">{{.NavVersionChip}}</span>{{end}}<span>官方下载</span></span>
          </div>
          {{if .Platforms}}
          <div class="summary" aria-label="最新正式版概览">
            <div class="summary-head">
              <div class="summary-title"><strong>最新正式版</strong><span>{{if .HeroPublishedHuman}}{{.HeroPublishedHuman}} 发布{{else}}当前版本{{end}}</span></div>
              <span class="pc-ver">{{.SummaryVersion}}</span>
            </div>
            {{range .Platforms}}
            <div class="summary-row">
              <span class="summary-plat">{{.PlatformTitle}}</span>
              <span class="summary-ver">v{{.Version}}</span>
              {{if .SummarySize}}<span class="summary-size">{{.SummarySize}}</span>{{end}}
              {{if .SummaryFile}}<span class="summary-file">{{.SummaryFile}}</span>{{end}}
            </div>
            {{end}}
            <div class="summary-foot">
              <span class="summary-status"><span class="dot" aria-hidden="true"></span>仅展示 stable 正式版</span>
              <a href="#download">前往下载</a>
            </div>
          </div>
          {{else}}
          <div class="summary summary-empty">
            <strong>{{.ProductName}}</strong>
            <p>首个正式版发布后将在此显示版本与安装包信息。</p>
          </div>
          {{end}}
        </div>
        {{if .Platforms}}<p class="stage-caption">{{.ProductName}} 当前正式版发布信息，来自本分发平台的正式版清单。</p>{{end}}
      </div>
    </div>
  </section>

  {{if .Platforms}}
  <section class="section" id="download" aria-labelledby="download-title">
    <div class="wrap">
      <div class="sec-head">
        <h2 id="download-title">选择平台</h2>
        <p>{{.DownloadIntro}}</p>
      </div>
      <div class="platform-grid">
        {{range .Platforms}}
        <article class="platform-card {{if .IsMac}}mac{{else if .IsAndroid}}android{{else}}other{{end}}" id="{{.Anchor}}" aria-labelledby="{{.Anchor}}-title">
          <div class="pc-head">
            <span class="pc-icon" aria-hidden="true">{{if .IsMac}}<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3.5" y="4" width="17" height="11.5" rx="2.2"/><path d="M2 19.5h20"/></svg>{{else if .IsAndroid}}<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M7.5 10a4.5 4.5 0 0 1 9 0"/><path d="M8.2 6.6 6.8 5.2M15.8 6.6l1.4-1.4"/><rect x="7.5" y="10" width="9" height="8" rx="2"/><path d="M9 18v1.6M15 18v1.6"/><circle cx="10.3" cy="12.6" r=".5" fill="currentColor" stroke="none"/><circle cx="13.7" cy="12.6" r=".5" fill="currentColor" stroke="none"/></svg>{{else}}<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="4" width="16" height="16" rx="3"/></svg>{{end}}</span>
            <div>
              <h3 id="{{.Anchor}}-title">{{.PlatformTitle}}</h3>
              <p>{{.Subtitle}}</p>
            </div>
            <span class="pc-ver">v{{.Version}}</span>
          </div>
          <div class="pc-assets">
            {{range .Assets}}
            <div class="pc-asset">
              <div class="pc-file">
                <p class="pc-name">{{.Filename}}</p>
                <p class="pc-meta">{{.DisplayLabel}} · {{.SizeHuman}}</p>
              </div>
              <a class="pc-btn" href="{{.URL}}" download="{{.Filename}}">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 4v11"/><path d="m7.5 11.5 4.5 4.5 4.5-4.5"/><path d="M5 20h14"/></svg>
                <span>{{.DownloadLbl}}</span>
              </a>
            </div>
            {{end}}
          </div>
          <div class="pc-links">
            {{if .Notes}}<a href="#notes">更新说明</a>{{end}}
            {{if .ReleasePageURL}}<a href="{{.ReleasePageURL}}" target="_blank" rel="noopener noreferrer">查看发布说明<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 17 17 7"/><path d="M9 7h8v8"/></svg></a>{{end}}
            {{if .ChecksumShort}}<a href="#checksum">SHA-256 {{.ChecksumShort}}</a>{{end}}
          </div>
          {{if .IsAndroid}}
          <div class="pc-qr">
            {{if .QRDataURI}}<div class="pc-qr-box"><img src="{{.QRDataURI}}" width="{{.QRDisplaySize}}" height="{{.QRDisplaySize}}" alt="Android APK 下载二维码"></div>{{end}}
            <div class="pc-qr-copy">
              <strong>手机扫码下载 APK</strong>
              <p>用手机相机对准二维码，即可打开当前正式版安装包的下载地址。</p>
              {{if .QRURL}}<code>{{.QRURL}}</code>{{end}}
            </div>
          </div>
          {{end}}
        </article>
        {{end}}
      </div>
    </div>
  </section>

  {{if .HasNotes}}
  <section class="section" id="notes" aria-labelledby="notes-title">
    <div class="wrap notes-grid">
      <aside class="notes-aside">
        <h2 id="notes-title">更新说明</h2>
        <p class="aside-meta"><span class="pc-ver">{{.NotesVersion}}</span>{{if .HeroPublishedHuman}}<span>{{.HeroPublishedHuman}}</span>{{end}}</p>
        {{if .ReleasesURL}}<a class="aside-link" href="{{.ReleasesURL}}" target="_blank" rel="noopener noreferrer">查看完整发布说明<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 17 17 7"/><path d="M9 7h8v8"/></svg></a>{{end}}
      </aside>
      <div class="notes-main">
        {{range .Platforms}}{{if .Notes}}
        <div class="note-block">
          <h3>{{.PlatformTitle}} · 正式版 v{{.Version}}</h3>
          <pre class="notes-body">{{.Notes}}</pre>
        </div>
        {{end}}{{end}}
      </div>
    </div>
  </section>
  {{end}}

  <section class="section section-alt" id="checksum" aria-labelledby="checksum-title">
    <div class="wrap">
      <div class="sec-head">
        <h2 id="checksum-title">校验与历史</h2>
        <p>下载后可重新计算 SHA-256 并比对，确认安装包来自官方分发源。</p>
      </div>
      <div class="acc-panel">
        <details class="acc checksum" open>
          <summary>
            <span>SHA-256 校验值</span>
            <span class="acc-hint">{{.AssetCount}} 个文件</span>
            <svg class="acc-plus" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg>
          </summary>
          <div class="acc-body">
            {{range .Platforms}}{{ $p := . }}{{range .Assets}}
            <div class="hash-row">
              <div class="hash-file">{{$p.PlatformTitle}} · {{.Filename}} <span>· {{.SizeHuman}}</span></div>
              <code class="hash-code">{{.SHA256}}</code>
            </div>
            {{end}}{{end}}
          </div>
        </details>
        {{if .HasHistory}}
        <details class="acc history" id="history">
          <summary>
            <span>历史版本（stable）</span>
            <span class="acc-hint">{{.HistoryCount}} 个版本</span>
            <svg class="acc-plus" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg>
          </summary>
          <div class="acc-body">
            <div class="hist-grid">
              {{range .Platforms}}{{if .History}}
              <div class="hist-col">
                <h3>{{.PlatformTitle}} · 正式版</h3>
                {{range .History}}
                <div class="hist-item">
                  <div class="hist-top"><span class="hist-ver">v{{.Version}}</span><span class="hist-date">{{.PublishedHuman}}</span></div>
                  <div class="hist-links">{{range .Assets}}<a href="{{.URL}}">{{.Filename}}</a>{{end}}<a href="{{.ManifestURL}}">版本清单 JSON</a></div>
                </div>
                {{end}}
              </div>
              {{end}}{{end}}
            </div>
          </div>
        </details>
        {{end}}
      </div>
    </div>
  </section>
  {{else}}
  <section class="section">
    <div class="wrap">
      <section class="card empty">
        <div class="empty-icon">{{if .IconURL}}<img src="{{.IconURL}}" alt="{{.ProductName}} 图标" width="72" height="72">{{else}}<div class="monogram" aria-hidden="true">{{.Monogram}}</div>{{end}}</div>
        <h2>暂无正式版本</h2>
        <p>当前还没有可下载的正式版安装包，请稍后再来查看。</p>
      </section>
    </div>
  </section>
  {{end}}
</main>

<footer class="footer">
  <div class="wrap footer-in">
    <span class="footer-brand"><span class="f-mark">{{if .IconURL}}<img src="{{.IconURL}}" alt="" width="22" height="22">{{else}}<span class="mark-mono" aria-hidden="true">{{.Monogram}}</span>{{end}}</span>{{.ProductName}}{{if .FooterPlatforms}} · {{.FooterPlatforms}}{{end}}</span>
    <span class="footer-generated">由 app-update-platform 静态生成 · 页面生成于 {{.GeneratedAt}}</span>
    <a href="#top">回到顶部</a>
  </div>
</footer>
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
	tagline := strings.TrimSpace(page.Tagline)
	mono := monogram(name)
	iconURL := safeIconURL(page.Product, page.IconURL)
	faviconType, faviconHref := favicon(iconURL, mono)
	vp := viewPage{
		Product:     page.Product,
		ProductName: name,
		Monogram:    mono,
		Tagline:     tagline,
		IconURL:     iconURL,
		FaviconType: faviconType,
		FaviconHref: faviconHref,
		WebsiteURL:  safeHTTPURL(page.WebsiteURL),
		ReleasesURL: safeHTTPURL(page.ReleasesURL),
		GeneratedAt: formatTime(page.GeneratedAt.UTC().Format(time.RFC3339)),
	}
	if len(page.Platforms) > 0 {
		if tagline != "" {
			vp.HeroLead = tagline
			vp.HeroDesc = "官方安装包下载 · 发布包均提供 SHA-256 校验值，下载后可核对确认。"
		} else {
			vp.HeroLead = "官方安装包下载"
			vp.HeroDesc = "发布包均提供 SHA-256 校验值，下载后可核对确认。"
		}
	} else {
		if tagline != "" {
			vp.HeroLead = tagline
			vp.HeroDesc = "官方安装包下载 · 首个正式版发布后将在这里提供下载与校验信息。"
		} else {
			vp.HeroLead = "官方安装包下载"
			vp.HeroDesc = "首个正式版发布后将在这里提供下载与校验信息。"
		}
	}

	var platformTitles []string
	var versionParts []string
	versionSet := make(map[string]struct{})
	var latestTime time.Time
	var latestPublished string
	for _, p := range page.Platforms {
		title := platformTitle(p.Platform)
		platformTitles = append(platformTitles, title)
		versionParts = append(versionParts, title+" v"+p.Version)
		versionSet[p.Version] = struct{}{}
		if t, err := time.Parse(time.RFC3339, p.PublishedAt); err == nil {
			if latestPublished == "" || t.After(latestTime) {
				latestTime = t
				latestPublished = formatTime(p.PublishedAt)
			}
		} else if latestPublished == "" && p.PublishedAt != "" {
			latestPublished = formatTime(p.PublishedAt)
		}

		v := viewPlatform{
			Platform:       p.Platform,
			PlatformTitle:  title,
			Anchor:         platformAnchor(p.Platform),
			Channel:        p.Channel,
			Version:        p.Version,
			VersionCode:    p.VersionCode,
			PublishedAt:    p.PublishedAt,
			PublishedHuman: formatTime(p.PublishedAt),
			Notes:          trimmedNotes(p.Notes),
			ReleasePageURL: safeHTTPURL(p.ReleasePageURL),
			IsMac:          p.Platform == manifest.PlatformMac,
			IsAndroid:      p.Platform == manifest.PlatformAndroid,
			QRDisplaySize:  QRDisplaySize,
		}
		for _, a := range p.Assets {
			v.Assets = append(v.Assets, newViewAsset(p.Platform, a))
		}
		v.Subtitle = platformSubtitle(p.Platform, title, p.Assets, p.VersionCode)
		if len(v.Assets) > 0 {
			v.SummaryFile = v.Assets[0].Filename
			v.SummarySize = v.Assets[0].SizeHuman
			v.ChecksumShort = shortSHA(v.Assets[0].SHA256)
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
			v.QRURL = apk.URL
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
		if strings.TrimSpace(p.Notes) != "" {
			vp.HasNotes = true
		}
		if len(p.History) > 0 {
			vp.HasHistory = true
			vp.HistoryCount += len(p.History)
		}
		vp.AssetCount += len(v.Assets)
		if v.IsMac {
			vp.HeroMac = true
		}
		if v.IsAndroid {
			vp.HeroAndroid = true
		}
		vp.Platforms = append(vp.Platforms, v)
	}

	if len(vp.Platforms) > 0 {
		if len(vp.Platforms) == 1 {
			vp.HeroVersionChip = "正式版 v" + vp.Platforms[0].Version
			vp.NavVersionChip = "v" + vp.Platforms[0].Version
			vp.SummaryVersion = "v" + vp.Platforms[0].Version
			vp.NotesVersion = "v" + vp.Platforms[0].Version
		} else {
			joined := strings.Join(versionParts, " · ")
			vp.HeroVersionChip = "正式版 · " + joined
			vp.NavVersionChip = joined
			if len(versionSet) == 1 {
				vp.SummaryVersion = "v" + vp.Platforms[0].Version
				vp.NotesVersion = "v" + vp.Platforms[0].Version
			} else {
				vp.SummaryVersion = "最新发布"
				vp.NotesVersion = uniqueVersions(vp.Platforms)
			}
		}
		vp.HeroPublishedHuman = latestPublished
		if len(vp.Platforms[0].Assets) > 0 {
			a := vp.Platforms[0].Assets[0]
			vp.HeroMeta = a.DisplayLabel + " · " + a.SizeHuman
		}
		vp.DownloadIntro = "以下为当前正式版安装包，安装前可核对 SHA-256 校验值。"
	}
	vp.FooterPlatforms = strings.Join(platformTitles, " / ")

	var buf bytes.Buffer
	if err := pageTemplate.Execute(&buf, vp); err != nil {
		return nil, fmt.Errorf("render landing template: %w", err)
	}
	return buf.Bytes(), nil
}

func newViewAsset(platform string, a manifest.Asset) viewAsset {
	displayName := strings.TrimSpace(a.DisplayName)
	displayLabel := displayName
	if displayLabel == "" {
		switch platform {
		case manifest.PlatformMac:
			displayLabel = archLabel(a.Arch)
		case manifest.PlatformAndroid:
			displayLabel = "Android APK"
		default:
			displayLabel = a.Arch
		}
	}
	label := "下载"
	switch platform {
	case manifest.PlatformMac:
		if displayName != "" {
			label = "下载 " + displayName
		} else {
			label = "下载 macOS · " + archLabel(a.Arch)
		}
	case manifest.PlatformAndroid:
		if displayName != "" {
			label = "下载 " + displayName
		} else {
			label = "下载 Android APK"
		}
	default:
		label = "下载 " + displayLabel
	}
	return viewAsset{
		Arch:         a.Arch,
		Filename:     a.Filename,
		DisplayName:  displayName,
		DisplayLabel: displayLabel,
		URL:          a.URL,
		SHA256:       a.SHA256,
		Size:         a.Size,
		SizeHuman:    humanSize(a.Size),
		DownloadLbl:  label,
	}
}

func platformSubtitle(platform, title string, assets []manifest.Asset, versionCode int64) string {
	switch platform {
	case manifest.PlatformMac:
		labels := make([]string, 0, len(assets))
		for _, a := range assets {
			labels = append(labels, archLabel(a.Arch))
		}
		if len(labels) == 0 {
			return "macOS 安装包"
		}
		return strings.Join(labels, " · ")
	case manifest.PlatformAndroid:
		if versionCode > 0 {
			return fmt.Sprintf("通用 APK · versionCode %d", versionCode)
		}
		return "通用 APK"
	default:
		return title + " 安装包"
	}
}

func trimmedNotes(notes string) string {
	if strings.TrimSpace(notes) == "" {
		return ""
	}
	return notes
}

func uniqueVersions(platforms []viewPlatform) string {
	seen := make(map[string]struct{}, len(platforms))
	var out []string
	for _, p := range platforms {
		if _, ok := seen[p.Version]; ok {
			continue
		}
		seen[p.Version] = struct{}{}
		out = append(out, "v"+p.Version)
	}
	return strings.Join(out, " / ")
}

func platformAnchor(platform string) string {
	switch platform {
	case manifest.PlatformMac:
		return "macos"
	case manifest.PlatformAndroid:
		return "android"
	default:
		return "platform-" + platform
	}
}

func shortSHA(sha string) string {
	if len(sha) > 8 {
		return sha[:8] + "…"
	}
	return sha
}

// safeIconURL returns raw only when it is a server-generated icon path for
// product; otherwise it returns "" so the page falls back to the monogram.
func safeIconURL(product, raw string) string {
	if profile.ValidIconURL(product, raw) {
		return raw
	}
	return ""
}

// favicon returns the MIME type and href for the single <link rel="icon"> in
// the page head. A validated uploaded product icon is used directly (relative
// to the server root); without one it falls back to an inline SVG data URI
// carrying the product monogram, keeping the page free of external resources.
func favicon(iconURL, mono string) (string, template.URL) {
	if iconURL != "" {
		if strings.HasSuffix(iconURL, ".jpg") {
			return "image/jpeg", template.URL(iconURL)
		}
		return "image/png", template.URL(iconURL)
	}
	return "image/svg+xml", defaultFavicon(mono)
}

// defaultFavicon builds a self-contained SVG favicon matching the landing
// page's monogram tile (dark-to-blue gradient, white bold letter). Only
// system fonts are referenced; the namespace URI is an identifier, not a
// fetched resource.
func defaultFavicon(mono string) template.URL {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">` +
		`<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">` +
		`<stop offset="0" stop-color="#1c2532"/><stop offset="1" stop-color="#2f6fed"/>` +
		`</linearGradient></defs>` +
		`<rect width="64" height="64" rx="14" fill="url(#g)"/>` +
		`<text x="32" y="32" text-anchor="middle" dominant-baseline="central" fill="#fff" ` +
		`font-family="-apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'PingFang SC', 'Microsoft YaHei', sans-serif" ` +
		`font-size="34" font-weight="700">` + xmlText(mono) + `</text></svg>`
	return template.URL("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg)))
}

// xmlText escapes s for use as XML text content and replaces characters that
// are not valid in XML 1.0 with "?".
func xmlText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			if !validXMLRune(r) {
				b.WriteString("?")
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

func validXMLRune(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r' ||
		(r >= 0x20 && r <= 0xD7FF) ||
		(r >= 0xE000 && r <= 0xFFFD) ||
		(r >= 0x10000 && r <= 0x10FFFF)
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
