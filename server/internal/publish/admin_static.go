package publish

import (
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
)

const adminNotConfiguredPage = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>管理后台尚未启用</title>
<style>
body { margin: 0; min-height: 100vh; display: grid; place-items: center; padding: 24px; background: #f5f5f7; color: #1d1d1f; font-family: -apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", system-ui, sans-serif; line-height: 1.6; }
main { max-width: 520px; background: #ffffff; border-radius: 18px; padding: 32px; box-shadow: 0 20px 50px -30px rgba(15, 40, 80, 0.35); border: 1px solid rgba(0, 0, 0, 0.06); }
h1 { margin: 0 0 12px; font-size: 24px; letter-spacing: -0.02em; }
p { margin: 0 0 10px; font-size: 15px; color: #424246; }
code { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 13px; background: #f5f5f7; padding: 2px 6px; border-radius: 6px; }
@media (prefers-color-scheme: dark) { body { background: #101012; color: #f5f5f7; } main { background: #161618; border-color: rgba(255, 255, 255, 0.1); } p { color: #cfcfd4; } code { background: #1c1c1f; } }
</style>
</head>
<body>
<main>
<h1>管理后台尚未启用</h1>
<p>服务端还没有配置管理口令，管理后台暂时不可用。</p>
<p>请在服务端环境变量中设置 <code>DIST_ADMIN_TOKEN_SHA256</code>（管理口令的 SHA-256 值）后重新启动服务。</p>
</main>
</body>
</html>
`

const adminInstallPage = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>管理后台尚未安装</title>
<style>
body { margin: 0; min-height: 100vh; display: grid; place-items: center; padding: 24px; background: #f5f5f7; color: #1d1d1f; font-family: -apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", system-ui, sans-serif; line-height: 1.6; }
main { max-width: 520px; background: #ffffff; border-radius: 18px; padding: 32px; box-shadow: 0 20px 50px -30px rgba(15, 40, 80, 0.35); border: 1px solid rgba(0, 0, 0, 0.06); }
h1 { margin: 0 0 12px; font-size: 24px; letter-spacing: -0.02em; }
p { margin: 0 0 10px; font-size: 15px; color: #424246; }
@media (prefers-color-scheme: dark) { body { background: #101012; color: #f5f5f7; } main { background: #161618; border-color: rgba(255, 255, 255, 0.1); } p { color: #cfcfd4; } }
</style>
</head>
<body>
<main>
<h1>管理后台尚未安装</h1>
<p>尚未部署管理后台静态资源，请检查部署配置后重试。</p>
</main>
</body>
</html>
`

// serveAdmin serves the management SPA from Config.AdminStaticDir:
//
//	GET /admin    -> 302 /admin/
//	GET /admin/   -> index.html (Cache-Control: no-cache)
//	GET /admin/assets/<hashed> -> immutable
//	other paths   -> index.html fallback (SPA routes); missing assets 404
//
// /admin does not depend on ServeStatic. When the admin token is not
// configured or the static directory/index.html is missing, a friendly 503
// installation hint page is returned without leaking filesystem paths.
func (h *Handler) serveAdmin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.methodNotAllowed(w, r, "GET, HEAD")
		return
	}
	if !h.adminConfigured() {
		h.serveAdminHint(w, r, adminNotConfiguredPage)
		return
	}
	staticDir := h.svc.cfg.AdminStaticDir
	indexPath, err := safeJoin(staticDir, "index.html")
	if err != nil {
		h.serveAdminHint(w, r, adminInstallPage)
		return
	}
	indexInfo, ierr := os.Stat(indexPath)
	if ierr != nil || !indexInfo.Mode().IsRegular() {
		h.serveAdminHint(w, r, adminInstallPage)
		return
	}
	if r.URL.Path == "/admin" {
		http.Redirect(w, r, "/admin/", http.StatusFound)
		return
	}

	rel := strings.TrimPrefix(r.URL.Path, "/admin/")
	if rel == "" {
		h.serveAdminFile(w, r, indexPath, "index.html", "no-cache")
		return
	}
	if strings.HasSuffix(rel, "/") {
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
		return
	}
	rawElems := strings.Split(rel, "/")
	for _, e := range rawElems {
		if e == "" || e == "." || e == ".." || strings.ContainsAny(e, "\\\x00") {
			h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
			return
		}
	}
	full, jerr := safeJoin(staticDir, rawElems...)
	if jerr != nil {
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
		return
	}
	if info, serr := os.Stat(full); serr == nil {
		if info.Mode().IsRegular() {
			cache := "no-cache"
			if strings.HasPrefix(rel, "assets/") {
				cache = "public, max-age=31536000, immutable"
			}
			h.serveAdminFile(w, r, full, rel, cache)
			return
		}
		// Directories are never listed.
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
		return
	} else if !os.IsNotExist(serr) {
		h.serveAdminHint(w, r, adminInstallPage)
		return
	}

	// Missing file: asset-looking requests are 404, anything else falls back
	// to index.html for client-side routes.
	if strings.HasPrefix(rel, "assets/") || path.Ext(rawElems[len(rawElems)-1]) != "" {
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
		return
	}
	h.serveAdminFile(w, r, indexPath, "index.html", "no-cache")
}

func (h *Handler) serveAdminFile(w http.ResponseWriter, r *http.Request, full, rel, cacheControl string) {
	f, err := os.Open(full)
	if err != nil {
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
		return
	}
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if ct := adminContentType(rel); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func (h *Handler) serveAdminHint(w http.ResponseWriter, r *http.Request, page string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusServiceUnavailable)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(page))
	}
}

func adminContentType(rel string) string {
	switch strings.ToLower(path.Ext(rel)) {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json", ".map":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".txt":
		return "text/plain; charset=utf-8"
	}
	if ct := mime.TypeByExtension(path.Ext(rel)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}
