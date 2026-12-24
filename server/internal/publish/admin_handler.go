package publish

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/admin"
	"github.com/dick86114/app-update-platform/server/internal/auth"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
	"github.com/dick86114/app-update-platform/server/internal/profile"
)

const (
	maxIconBytes        = 512 << 10
	maxIconBodyOverhead = 256 << 10
	maxProfileBodyBytes = 64 << 10
	maxPatchBodyBytes   = 1 << 20
	maxLoginBodyBytes   = 8 << 10
	maxIconDimension    = 4096
)

type productsResponse struct {
	Products []ProductSummary `json:"products"`
}

type releasesResponse struct {
	Product  string          `json:"product"`
	Profile  profile.Profile `json:"profile"`
	Releases []Release       `json:"releases"`
}

type releaseResponse struct {
	Release Release `json:"release"`
}

type releasePatchResponse struct {
	Release    Release `json:"release"`
	LandingURL string  `json:"landingURL"`
}

type profileResponse struct {
	Profile    profile.Profile `json:"profile"`
	LandingURL string          `json:"landingURL"`
}

type sessionResponse struct {
	Authenticated bool   `json:"authenticated"`
	ExpiresAt     string `json:"expiresAt"`
}

type adminRollbackResponse struct {
	manifest.Manifest
	LandingURL string `json:"landingURL"`
}

func (h *Handler) adminConfigured() bool {
	return h.adminAuth != nil && h.adminAuth.Configured()
}

func (h *Handler) methodNotAllowed(w http.ResponseWriter, r *http.Request, allow string) {
	w.Header().Set("Allow", allow)
	h.writeAPIError(w, r, apiErr(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed"))
}

func (h *Handler) requireAdminConfigured(w http.ResponseWriter, r *http.Request) bool {
	if h.adminConfigured() {
		return true
	}
	h.writeAPIError(w, r, apiErr(http.StatusServiceUnavailable, "admin_not_configured", "admin API is not configured on this server"))
	return false
}

// authenticateAdmin accepts either a valid session cookie or an
// Authorization: Bearer <admin token> header (constant-time verified).
func (h *Handler) authenticateAdmin(r *http.Request) (time.Time, bool) {
	if c, err := r.Cookie(admin.SessionCookieName); err == nil && c.Value != "" {
		if exp, ok := h.sessions.Get(c.Value); ok {
			return exp, true
		}
	}
	if token, ok := auth.ParseAuthorization(r.Header.Get("Authorization")); ok {
		if h.adminAuth.Verify(token) {
			return h.sessions.Now().Add(admin.SessionTTL), true
		}
	}
	return time.Time{}, false
}

func (h *Handler) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := h.authenticateAdmin(r); ok {
		return true
	}
	h.writeAPIError(w, r, apiErr(http.StatusUnauthorized, "unauthorized", "management authentication required"))
	return false
}

func (h *Handler) secureCookie(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return true
	}
	return strings.HasPrefix(strings.ToLower(h.svc.cfg.BaseURL), "https://")
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     admin.SessionCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   h.secureCookie(r),
	})
}

func clientIP(r *http.Request) string {
	if raw := strings.TrimSpace(r.Header.Get("X-Real-IP")); raw != "" && net.ParseIP(raw) != nil {
		return raw
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if first != "" && net.ParseIP(first) != nil {
			return first
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (h *Handler) requireJSONContentType(w http.ResponseWriter, r *http.Request) bool {
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		return true
	}
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil || mt != "application/json" {
		h.writeAPIError(w, r, apiErr(http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json"))
		return false
	}
	return true
}

func (h *Handler) readJSONBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	body := http.MaxBytesReader(w, r.Body, limit)
	data, err := io.ReadAll(body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			h.writeAPIError(w, r, apiErr(http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds %d bytes", limit))
		} else {
			h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_request", "failed to read request body: %v", err))
		}
		return nil, false
	}
	return data, true
}

func (h *Handler) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.methodNotAllowed(w, r, "POST")
		return
	}
	if !h.requireAdminConfigured(w, r) {
		return
	}
	if !h.requireJSONContentType(w, r) {
		return
	}
	ip := clientIP(r)
	if blocked, retry := h.limiter.Blocked(ip); blocked {
		secs := int(math.Ceil(retry.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		h.writeAPIError(w, r, apiErr(http.StatusTooManyRequests, "rate_limited", "too many failed login attempts; try again later"))
		return
	}
	data, ok := h.readJSONBody(w, r, maxLoginBodyBytes)
	if !ok {
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(data, &req); err != nil {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_request", "request body is not valid JSON"))
		return
	}
	if req.Token == "" || !h.adminAuth.Verify(req.Token) {
		h.limiter.RecordFailure(ip)
		h.log.Warn("admin login failed", "remote", ip)
		h.writeAPIError(w, r, apiErr(http.StatusUnauthorized, "invalid_token", "invalid admin token"))
		return
	}
	h.limiter.Reset(ip)
	sess, err := h.sessions.Create()
	if err != nil {
		h.log.Error("create admin session", "error", err)
		h.writeAPIError(w, r, apiErr(http.StatusInternalServerError, "internal_error", "internal server error"))
		return
	}
	h.setSessionCookie(w, r, sess.Token, int(admin.SessionTTL/time.Second))
	h.log.Info("admin login succeeded", "remote", ip)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.methodNotAllowed(w, r, "POST")
		return
	}
	if !h.requireAdminConfigured(w, r) {
		return
	}
	if c, err := r.Cookie(admin.SessionCookieName); err == nil && c.Value != "" {
		h.sessions.Delete(c.Value)
	}
	h.setSessionCookie(w, r, "", -1)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleAdminSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		h.methodNotAllowed(w, r, "GET")
		return
	}
	if !h.requireAdminConfigured(w, r) {
		return
	}
	expires, ok := h.authenticateAdmin(r)
	if !ok {
		h.writeAPIError(w, r, apiErr(http.StatusUnauthorized, "unauthorized", "management authentication required"))
		return
	}
	writeJSON(w, http.StatusOK, sessionResponse{
		Authenticated: true,
		ExpiresAt:     expires.UTC().Format(time.RFC3339),
	})
}

func (h *Handler) handleAdminProducts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		h.methodNotAllowed(w, r, "GET, POST")
		return
	}
	if !h.requireAdminConfigured(w, r) {
		return
	}
	if !h.requireAdmin(w, r) {
		return
	}
	if r.Method == http.MethodGet {
		products, err := h.svc.ListProducts()
		if err != nil {
			h.writeAPIError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, productsResponse{Products: products})
		return
	}
	h.handleAdminProductCreate(w, r)
}

func (h *Handler) handleAdminProductCreate(w http.ResponseWriter, r *http.Request) {
	if !h.requireJSONContentType(w, r) {
		return
	}
	data, ok := h.readJSONBody(w, r, maxProfileBodyBytes)
	if !ok {
		return
	}
	var in CreateProductRequest
	if err := json.Unmarshal(data, &in); err != nil {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_request", "request body is not valid JSON"))
		return
	}
	res, err := h.svc.CreateProduct(in, h.svc.BaseURLForRequest(r))
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *Handler) resolveAdminProduct(w http.ResponseWriter, r *http.Request, product string) bool {
	if !manifest.ValidProduct(product) {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_product", "product must match ^[a-z0-9][a-z0-9_-]{0,31}$"))
		return false
	}
	if !h.svc.HasProduct(product) {
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "product_not_found", "product %q is not configured", product))
		return false
	}
	return true
}

// handleAdminProduct routes /api/v1/admin/products/<product>/...
func (h *Handler) handleAdminProduct(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminConfigured(w, r) {
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/admin/products/")
	segs := strings.Split(rest, "/")
	product := segs[0]

	switch {
	case len(segs) == 2 && segs[1] == "profile":
		if r.Method != http.MethodPut {
			h.methodNotAllowed(w, r, "PUT")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		h.handleAdminProfilePut(w, r, product)

	case len(segs) == 2 && segs[1] == "icon":
		if r.Method != http.MethodPost && r.Method != http.MethodDelete {
			h.methodNotAllowed(w, r, "POST, DELETE")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		if r.Method == http.MethodPost {
			h.handleAdminIconUpload(w, r, product)
		} else {
			h.handleAdminIconDelete(w, r, product)
		}

	case len(segs) == 2 && segs[1] == "rollback":
		if r.Method != http.MethodPost {
			h.methodNotAllowed(w, r, "POST")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		h.handleAdminRollback(w, r, product)

	case len(segs) == 2 && segs[1] == "publish":
		if r.Method != http.MethodPost {
			h.methodNotAllowed(w, r, "POST")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		h.handleAdminPublish(w, r, product)

	case len(segs) == 2 && segs[1] == "releases":
		if r.Method != http.MethodGet {
			h.methodNotAllowed(w, r, "GET")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		h.handleAdminReleases(w, r, product)

	case len(segs) == 5 && segs[1] == "releases":
		if r.Method != http.MethodGet && r.Method != http.MethodPatch {
			h.methodNotAllowed(w, r, "GET, PATCH")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		platform, channel, version := segs[2], segs[3], segs[4]
		if r.Method == http.MethodGet {
			h.handleAdminReleaseGet(w, r, product, platform, channel, version)
		} else {
			h.handleAdminReleasePatch(w, r, product, platform, channel, version)
		}

	case len(segs) == 4 && segs[1] == "releases":
		if r.Method != http.MethodDelete {
			h.methodNotAllowed(w, r, "DELETE")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		h.handleAdminReleaseDelete(w, r, product, segs[2], segs[3])

	case len(segs) == 3 && segs[1] == "token" && segs[2] == "rotate":
		if r.Method != http.MethodPost {
			h.methodNotAllowed(w, r, "POST")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		h.handleAdminTokenRotate(w, r, product)

	case len(segs) == 2 && segs[1] == "retention":
		if r.Method != http.MethodGet && r.Method != http.MethodPut {
			h.methodNotAllowed(w, r, "GET, PUT")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		if r.Method == http.MethodGet {
			h.handleAdminRetentionGet(w, r, product)
		} else {
			h.handleAdminRetentionPut(w, r, product)
		}

	case len(segs) == 2 && segs[1] == "storage":
		if r.Method != http.MethodGet {
			h.methodNotAllowed(w, r, "GET")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		h.handleAdminStorageGet(w, r, product)

	case len(segs) == 2 && segs[1] == "cleanup":
		if r.Method != http.MethodPost {
			h.methodNotAllowed(w, r, "POST")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		h.handleAdminCleanup(w, r, product)

	case len(segs) == 2 && segs[1] == "sweep":
		if r.Method != http.MethodPost {
			h.methodNotAllowed(w, r, "POST")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		h.handleAdminSweep(w, r, product)

	case len(segs) == 2 && segs[1] == "analytics":
		if r.Method != http.MethodGet {
			h.methodNotAllowed(w, r, "GET")
			return
		}
		if !h.requireAdmin(w, r) || !h.resolveAdminProduct(w, r, product) {
			return
		}
		h.handleAdminAnalytics(w, r, product)

	default:
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "not_found", "unknown endpoint"))
	}
}

func (h *Handler) handleAdminProfilePut(w http.ResponseWriter, r *http.Request, product string) {
	if !h.requireJSONContentType(w, r) {
		return
	}
	data, ok := h.readJSONBody(w, r, maxProfileBodyBytes)
	if !ok {
		return
	}
	var in profile.Input
	if err := json.Unmarshal(data, &in); err != nil {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_request", "request body is not valid JSON"))
		return
	}
	prof, landingURL, err := h.svc.SaveProfile(product, in, h.svc.BaseURLForRequest(r))
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, profileResponse{Profile: prof, LandingURL: landingURL})
}

func (h *Handler) handleAdminIconUpload(w http.ResponseWriter, r *http.Request, product string) {
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		h.writeAPIError(w, r, apiErr(http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be multipart/form-data with a boundary"))
		return
	}
	body := http.MaxBytesReader(w, r.Body, maxIconBytes+maxIconBodyOverhead)
	if rc := http.NewResponseController(w); rc != nil {
		_ = rc.SetReadDeadline(time.Now().Add(h.svc.cfg.UploadTimeout))
		defer func() { _ = rc.SetReadDeadline(time.Time{}) }()
	}
	mr := multipart.NewReader(body, params["boundary"])
	var data []byte
	seen := false
	for {
		part, perr := mr.NextPart()
		if errors.Is(perr, io.EOF) {
			break
		}
		if perr != nil {
			h.writeAPIError(w, r, mapReadError(perr, h.svc.cfg))
			return
		}
		name := part.FormName()
		if name != "file" {
			_ = part.Close()
			continue
		}
		if seen {
			_ = part.Close()
			h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "duplicate_file", "multipart field \"file\" was sent more than once"))
			return
		}
		seen = true
		buf, rerr := readLimited(part, maxIconBytes)
		_ = part.Close()
		if rerr != nil {
			var mbe *http.MaxBytesError
			if errors.As(rerr, &mbe) {
				h.writeAPIError(w, r, apiErr(http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds maximum size"))
				return
			}
			if _, ok := rerr.(tooLargeError); ok {
				h.writeAPIError(w, r, apiErr(http.StatusRequestEntityTooLarge, "icon_too_large", "icon file exceeds maximum size of %d bytes", maxIconBytes))
				return
			}
			h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "malformed_multipart", "failed to read icon file: %v", rerr))
			return
		}
		data = buf
	}
	if !seen {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_icon", "multipart field \"file\" is required"))
		return
	}
	if len(data) == 0 {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "empty_icon", "icon file is empty"))
		return
	}
	imgCfg, format, derr := image.DecodeConfig(bytes.NewReader(data))
	if derr != nil {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_image", "icon file is not a valid PNG or JPEG image"))
		return
	}
	if format != "png" && format != "jpeg" {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "unsupported_icon_type", "icon must be a PNG or JPEG image"))
		return
	}
	if imgCfg.Width <= 0 || imgCfg.Height <= 0 || imgCfg.Width > maxIconDimension || imgCfg.Height > maxIconDimension {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_icon", "icon dimensions must be between 1 and %d pixels", maxIconDimension))
		return
	}
	ext := "png"
	if format == "jpeg" {
		ext = "jpg"
	}
	prof, landingURL, serr := h.svc.SetIcon(product, data, ext, h.svc.BaseURLForRequest(r))
	if serr != nil {
		h.writeAPIError(w, r, serr)
		return
	}
	writeJSON(w, http.StatusOK, profileResponse{Profile: prof, LandingURL: landingURL})
}

func (h *Handler) handleAdminIconDelete(w http.ResponseWriter, r *http.Request, product string) {
	prof, landingURL, err := h.svc.ClearIcon(product, h.svc.BaseURLForRequest(r))
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, profileResponse{Profile: prof, LandingURL: landingURL})
}

func (h *Handler) handleAdminReleases(w http.ResponseWriter, r *http.Request, product string) {
	prof, releases, err := h.svc.ListReleases(product)
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, releasesResponse{Product: product, Profile: prof, Releases: releases})
}

func (h *Handler) handleAdminReleaseGet(w http.ResponseWriter, r *http.Request, product, platform, channel, version string) {
	rel, err := h.svc.GetRelease(product, platform, channel, version)
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, releaseResponse{Release: rel})
}

type assetPatchJSON struct {
	Arch        string  `json:"arch"`
	Filename    *string `json:"filename"`
	DisplayName *string `json:"displayName"`
}

type releasePatchJSON struct {
	Notes               *string           `json:"notes"`
	Mandatory           *bool             `json:"mandatory"`
	MinSupportedVersion *string           `json:"minSupportedVersion"`
	ReleasePageURL      *string           `json:"releasePageURL"`
	Assets              *[]assetPatchJSON `json:"assets"`
}

func (h *Handler) handleAdminReleasePatch(w http.ResponseWriter, r *http.Request, product, platform, channel, version string) {
	if !h.requireJSONContentType(w, r) {
		return
	}
	data, ok := h.readJSONBody(w, r, maxPatchBodyBytes)
	if !ok {
		return
	}
	var body releasePatchJSON
	if err := json.Unmarshal(data, &body); err != nil {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_request", "request body is not valid JSON"))
		return
	}
	patch := ReleasePatch{
		Notes:               body.Notes,
		Mandatory:           body.Mandatory,
		MinSupportedVersion: body.MinSupportedVersion,
		ReleasePageURL:      body.ReleasePageURL,
	}
	if body.Assets != nil {
		patches := make([]AssetPatch, 0, len(*body.Assets))
		for _, a := range *body.Assets {
			patches = append(patches, AssetPatch{Arch: a.Arch, Filename: a.Filename, DisplayName: a.DisplayName})
		}
		patch.Assets = &patches
	}
	rel, landingURL, err := h.svc.UpdateRelease(product, platform, channel, version, patch, h.svc.BaseURLForRequest(r))
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, releasePatchResponse{Release: rel, LandingURL: landingURL})
}

func (h *Handler) handleAdminRollback(w http.ResponseWriter, r *http.Request, product string) {
	if !h.requireJSONContentType(w, r) {
		return
	}
	data, ok := h.readJSONBody(w, r, 64<<10)
	if !ok {
		return
	}
	req, err := manifest.ParseRollbackRequest(data)
	if err != nil {
		h.writeAPIError(w, r, mapValidationError(err))
		return
	}
	if req.Product != "" {
		if err := manifest.ValidateProductField(req.Product); err != nil {
			h.writeAPIError(w, r, mapValidationError(err))
			return
		}
		if req.Product != product {
			h.writeAPIError(w, r, apiErr(http.StatusForbidden, "forbidden_product", "request product does not match the URL product"))
			return
		}
	}
	req.Product = product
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
	writeJSON(w, http.StatusOK, adminRollbackResponse{
		Manifest:   m,
		LandingURL: manifest.LandingPath(product),
	})
}
