package publish

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/admin"
	"github.com/dick86114/app-update-platform/server/internal/auth"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

// Handler is the HTTP API for the distribution publisher:
//
//	GET  /api/v1/health
//	POST /api/v1/publish
//	POST /api/v1/rollback
//
// When Config.ServeStatic is enabled it also serves /manifests/, /files/ and
// /p/ from the data directory (development/testing only; OpenResty serves
// these paths in production).
type Handler struct {
	svc       *Service
	log       *slog.Logger
	adminAuth *admin.Authenticator
	sessions  *admin.SessionStore
	limiter   *admin.LoginLimiter

	telemetryLimiter *slidingWindowLimiter
	downloadDeduper  *fingerprintDeduper
	checkDeduper     *fingerprintDeduper
}

// NewHandler returns a Handler for svc.
func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	authn, err := admin.NewAuthenticator(svc.cfg.AdminTokenSHA256)
	if err != nil {
		logger.Error("invalid admin token hash; admin API disabled", "error", err)
		authn, _ = admin.NewAuthenticator("")
	}
	return &Handler{
		svc:              svc,
		log:              logger,
		adminAuth:        authn,
		sessions:         admin.NewSessionStore(),
		limiter:          admin.NewLoginLimiter(),
		telemetryLimiter: newSlidingWindowLimiter(telemetryRatePerMinute, telemetryRateWindow),
		downloadDeduper:  newFingerprintDeduper(analyticsDedupeTTL),
		checkDeduper:     newFingerprintDeduper(analyticsDedupeTTL),
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.wrote {
		s.status = code
		s.wrote = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if !s.wrote {
		s.status = http.StatusOK
		s.wrote = true
	}
	return s.ResponseWriter.Write(b)
}

// Unwrap allows http.ResponseController to reach the underlying writer (used
// for per-request read deadlines on uploads).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	defer func() {
		attrs := []any{
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		}
		// Telemetry and public static read paths must not persist client IPs in
		// logs (analytics rate limiting / dedupe keep only hashed keys in memory).
		p := r.URL.Path
		if p != "/api/v1/telemetry" && !strings.HasPrefix(p, "/files/") && !strings.HasPrefix(p, "/manifests/") {
			attrs = append(attrs, "remote", r.RemoteAddr)
		}
		h.log.Info("request", attrs...)
	}()

	switch {
	case r.URL.Path == "/api/v1/health":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			h.writeAPIError(rec, r, apiErr(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed"))
			return
		}
		writeJSON(rec, http.StatusOK, map[string]string{"status": "ok"})

	case r.URL.Path == "/api/v1/publish":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			h.writeAPIError(rec, r, apiErr(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed"))
			return
		}
		h.handlePublish(rec, r)

	case r.URL.Path == "/api/v1/rollback":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			h.writeAPIError(rec, r, apiErr(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed"))
			return
		}
		h.handleRollback(rec, r)

	case r.URL.Path == "/api/v1/telemetry":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			h.writeAPIError(rec, r, apiErr(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed"))
			return
		}
		h.handleTelemetry(rec, r)

	case r.URL.Path == "/api/v1/admin/login":
		h.handleAdminLogin(rec, r)

	case r.URL.Path == "/api/v1/admin/logout":
		h.handleAdminLogout(rec, r)

	case r.URL.Path == "/api/v1/admin/session":
		h.handleAdminSession(rec, r)

	case r.URL.Path == "/api/v1/admin/products":
		h.handleAdminProducts(rec, r)

	case strings.HasPrefix(r.URL.Path, "/api/v1/admin/products/"):
		h.handleAdminProduct(rec, r)

	case r.URL.Path == "/api/v1/admin" || strings.HasPrefix(r.URL.Path, "/api/v1/admin/"):
		if h.requireAdminConfigured(rec, r) {
			h.writeAPIError(rec, r, apiErr(http.StatusNotFound, "not_found", "unknown endpoint"))
		}

	case r.URL.Path == "/admin" || strings.HasPrefix(r.URL.Path, "/admin/"):
		h.serveAdmin(rec, r)

	default:
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.writeAPIError(rec, r, apiErr(http.StatusNotFound, "not_found", "unknown endpoint"))
			return
		}
		if h.svc.cfg.ServeStatic {
			h.serveStatic(rec, r)
			return
		}
		h.writeAPIError(rec, r, apiErr(http.StatusNotFound, "not_found", "not found"))
	}
}

func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request) (string, *APIError) {
	token, ok := auth.ParseAuthorization(r.Header.Get("Authorization"))
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="app-dist"`)
		return "", apiErr(http.StatusUnauthorized, "unauthorized", "missing or invalid Authorization header")
	}
	product, ok := h.svc.AuthenticateToken(token)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="app-dist"`)
		return "", apiErr(http.StatusUnauthorized, "unauthorized", "invalid token")
	}
	return product, nil
}

type publishResponse struct {
	Product            string           `json:"product"`
	Platform           string           `json:"platform"`
	Channel            string           `json:"channel"`
	Version            string           `json:"version"`
	ManifestURL        string           `json:"manifestURL"`
	VersionManifestURL string           `json:"versionManifestURL"`
	LandingURL         string           `json:"landingURL"`
	Assets             []manifest.Asset `json:"assets"`
}

func (h *Handler) handlePublish(w http.ResponseWriter, r *http.Request) {
	authProduct, aerr := h.authenticate(w, r)
	if aerr != nil {
		h.writeAPIError(w, r, aerr)
		return
	}

	up, uerr := h.readUpload(w, r)
	if uerr != nil {
		h.writeAPIError(w, r, uerr)
		return
	}
	defer up.Cleanup()

	req, err := manifest.ParsePublishRequest(up.manifestData)
	if err != nil {
		h.writeAPIError(w, r, mapValidationError(err))
		return
	}
	if err := manifest.ValidateProductField(req.Product); err != nil {
		h.writeAPIError(w, r, mapValidationError(err))
		return
	}
	if req.Product != authProduct {
		h.writeAPIError(w, r, apiErr(http.StatusForbidden, "forbidden_product", "token is not authorized to publish product %q", req.Product))
		return
	}

	v, err := manifest.ValidatePublish(req, h.svc.cfg.Limits())
	if err != nil {
		h.writeAPIError(w, r, mapValidationError(err))
		return
	}
	if up.historical != nil && *up.historical {
		v.Historical = true
	}
	if up.allowReplace != nil && *up.allowReplace {
		v.AllowReplace = true
	}

	// Match uploaded parts to the declared assets by index.
	for i := range v.Assets {
		if _, ok := up.assets[i]; !ok {
			h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "missing_asset", "multipart field asset-%d is required for %s", i, v.Assets[i].Filename))
			return
		}
	}
	for idx := range up.assets {
		if idx >= len(v.Assets) {
			h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "unexpected_asset", "multipart field asset-%d is not declared in manifest.assets", idx))
			return
		}
	}

	aligned := make([]UploadedAsset, len(v.Assets))
	for i, a := range v.Assets {
		ua := up.assets[i]
		if ua.sha256 != a.SHA256 {
			h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "checksum_mismatch",
				"asset-%d (%s): declared sha256 %s does not match uploaded content (%s)", i, a.Filename, a.SHA256, ua.sha256))
			return
		}
		if a.Size != nil && *a.Size != ua.size {
			h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "size_mismatch",
				"asset-%d (%s): declared size %d does not match uploaded size %d", i, a.Filename, *a.Size, ua.size))
			return
		}
		aligned[i] = UploadedAsset{TempPath: ua.tempPath, SHA256: ua.sha256, Size: ua.size}
	}

	res, perr := h.svc.Publish(PublishInput{
		Validated: v,
		BaseURL:   h.svc.BaseURLForRequest(r),
		Assets:    aligned,
	})
	if perr != nil {
		h.writeAPIError(w, r, perr)
		return
	}

	writeJSON(w, res.Status, publishResponse{
		Product:            res.Manifest.Product,
		Platform:           res.Manifest.Platform,
		Channel:            res.Manifest.Channel,
		Version:            res.Manifest.Version,
		ManifestURL:        res.ManifestURL,
		VersionManifestURL: res.VersionManifestURL,
		LandingURL:         res.LandingURL,
		Assets:             res.Manifest.Assets,
	})
}

func (h *Handler) handleRollback(w http.ResponseWriter, r *http.Request) {
	authProduct, aerr := h.authenticate(w, r)
	if aerr != nil {
		h.writeAPIError(w, r, aerr)
		return
	}

	if ct := r.Header.Get("Content-Type"); ct != "" {
		mt, _, err := mime.ParseMediaType(ct)
		if err != nil || mt != "application/json" {
			h.writeAPIError(w, r, apiErr(http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json"))
			return
		}
	}
	body := http.MaxBytesReader(w, r.Body, 64<<10)
	data, err := io.ReadAll(body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			h.writeAPIError(w, r, apiErr(http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 65536 bytes"))
			return
		}
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_request", "failed to read request body: %v", err))
		return
	}
	req, err := manifest.ParseRollbackRequest(data)
	if err != nil {
		h.writeAPIError(w, r, mapValidationError(err))
		return
	}
	if err := manifest.ValidateProductField(req.Product); err != nil {
		h.writeAPIError(w, r, mapValidationError(err))
		return
	}
	if req.Product != authProduct {
		h.writeAPIError(w, r, apiErr(http.StatusForbidden, "forbidden_product", "token is not authorized to roll back product %q", req.Product))
		return
	}
	v, err := manifest.ValidateRollbackFields(req)
	if err != nil {
		h.writeAPIError(w, r, mapValidationError(err))
		return
	}

	m, rerr := h.svc.Rollback(v, h.svc.BaseURLForRequest(r))
	if rerr != nil {
		h.writeAPIError(w, r, rerr)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// serveStatic is a minimal static file server used only when
// Config.ServeStatic is enabled (local development/testing). Production
// static reads are served by OpenResty.
func (h *Handler) serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		h.writeAPIError(w, r, apiErr(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed"))
		return
	}
	switch {
	case strings.HasPrefix(r.URL.Path, "/manifests/"):
		w.Header().Set("Cache-Control", "no-cache")
		rel := strings.TrimPrefix(r.URL.Path, "/manifests/")
		var hook func()
		if r.Method == http.MethodGet && r.Header.Get("Range") == "" {
			if product, platform, ok := parseAnalyticsCheckPath(rel); ok && h.svc.HasProduct(product) {
				hook = func() { h.countCheck(product, platform, r) }
			}
		}
		h.serveFile(w, r, filepath.Join(h.svc.cfg.DataDir, "manifests"), rel, hook)
	case strings.HasPrefix(r.URL.Path, "/files/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		rel := strings.TrimPrefix(r.URL.Path, "/files/")
		var hook func()
		if r.Method == http.MethodGet && r.Header.Get("Range") == "" {
			if product, platform, version, filename, ok := parseAnalyticsDownloadPath(rel); ok && h.svc.HasProduct(product) {
				hook = func() {
					source := downloadSource(r, h.svc.cfg)
					h.countDownload(product, platform, version, filename, source, r)
				}
			}
		}
		h.serveFile(w, r, filepath.Join(h.svc.cfg.DataDir, "files"), rel, hook)
	case strings.HasPrefix(r.URL.Path, "/p/"):
		rel := strings.TrimPrefix(r.URL.Path, "/p/")
		if ext, ok := iconAssetExt(rel); ok {
			// Uploaded product icons are content-addressed; cache them
			// immutably and serve with an explicit image content type.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			if ext == "png" {
				w.Header().Set("Content-Type", "image/png")
			} else {
				w.Header().Set("Content-Type", "image/jpeg")
			}
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if rel != "" && !strings.HasSuffix(rel, "/") && !strings.Contains(path.Base(rel), ".") {
			http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
			return
		}
		if rel == "" || strings.HasSuffix(rel, "/") {
			rel += "index.html"
		}
		h.serveFile(w, r, filepath.Join(h.svc.cfg.DataDir, "public", "p"), rel, nil)
	default:
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
	}
}

// serveFile serves one static file. hook, when non-nil, runs after the file
// has been opened and validated but before response bytes are written; it is
// used for non-blocking analytics counting on successful reads.
func (h *Handler) serveFile(w http.ResponseWriter, r *http.Request, root, rel string, hook func()) {
	rel = strings.TrimPrefix(rel, "/")
	clean := path.Clean("/" + rel)
	if clean == "/" || strings.HasSuffix(clean, "/") {
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
		return
	}
	elems := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	full, err := safeJoin(root, elems...)
	if err != nil {
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
		return
	}
	f, err := os.Open(full)
	if err != nil {
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "not found"))
		return
	}
	if hook != nil {
		hook()
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

type errorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *Handler) writeAPIError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *APIError
	if errors.As(err, &ae) {
		writeJSON(w, ae.Status, errorResponse{Error: ae.Code, Message: ae.Message})
		return
	}
	// Never echo internal error details to clients; log them server-side
	// (requests never log Authorization headers or bodies).
	h.log.Error("internal error", "method", r.Method, "path", r.URL.Path, "error", err)
	writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal_error", Message: "internal server error"})
}

// iconAssetExt reports whether rel (relative to /p/) is a content-addressed
// product icon path (<product>/assets/icon-<sha12>.(png|jpg)) and returns its
// extension ("png" or "jpg").
func iconAssetExt(rel string) (string, bool) {
	elems := strings.Split(rel, "/")
	if len(elems) != 3 || elems[1] != "assets" {
		return "", false
	}
	product := elems[0]
	if !manifest.ValidProduct(product) {
		return "", false
	}
	name := elems[2]
	if !strings.HasPrefix(name, "icon-") {
		return "", false
	}
	rest := strings.TrimPrefix(name, "icon-")
	var sha12, ext string
	switch {
	case strings.HasSuffix(rest, ".png"):
		sha12, ext = strings.TrimSuffix(rest, ".png"), "png"
	case strings.HasSuffix(rest, ".jpg"):
		sha12, ext = strings.TrimSuffix(rest, ".jpg"), "jpg"
	default:
		return "", false
	}
	if len(sha12) != 12 {
		return "", false
	}
	for i := 0; i < len(sha12); i++ {
		c := sha12[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", false
		}
	}
	return ext, true
}
