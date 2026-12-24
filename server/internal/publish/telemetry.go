package publish

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

const (
	telemetryBodyLimit     = 4 << 10
	telemetryRatePerMinute = 120
	telemetryRateWindow    = time.Minute
	telemetryMaxOptional   = 32
)

var (
	telemetryUUDIDRegex  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	telemetryIDRegex     = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
	telemetryPlatformRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	telemetryAndroidArch = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
)

type telemetryRequest struct {
	SchemaVersion int             `json:"schemaVersion"`
	Product       string          `json:"product"`
	Platform      string          `json:"platform"`
	InstallID     string          `json:"installId"`
	AppVersion    string          `json:"appVersion"`
	VersionCode   json.RawMessage `json:"versionCode"`
	Arch          string          `json:"arch"`
	OSVersion     string          `json:"osVersion"`
	Locale        string          `json:"locale"`
}

func analyticsSHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func analyticsKeyForInstall(installID string) string {
	return analyticsSHA256Hex([]byte(installID))[:32]
}

func parseTelemetryBody(data []byte) (telemetryRequest, *APIError) {
	var req telemetryRequest
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&req); err != nil {
		return req, apiErr(http.StatusBadRequest, "invalid_request", "request body is not valid JSON")
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return req, apiErr(http.StatusBadRequest, "invalid_request", "request body contains trailing data")
	}
	return req, nil
}

func parseTelemetryVersionCode(raw json.RawMessage) (int64, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0, true
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return 0, false
		}
		str = strings.TrimSpace(str)
		if str == "" {
			return 0, true
		}
		n, err := strconv.ParseInt(str, 10, 64)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func validateTelemetryOptional(raw string) (string, bool) {
	for _, r := range raw {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", true
	}
	if utf8.RuneCountInString(value) > telemetryMaxOptional {
		return "", false
	}
	return value, true
}

func validateTelemetryFields(req telemetryRequest) (telemetryEvent, *APIError) {
	var ev telemetryEvent
	if req.SchemaVersion != 1 {
		return ev, apiErr(http.StatusBadRequest, "invalid_request", "schemaVersion must be 1")
	}
	if !telemetryPlatformRe.MatchString(req.Platform) {
		return ev, apiErr(http.StatusBadRequest, "invalid_platform", "platform must match ^[a-z0-9][a-z0-9_-]{0,31}$")
	}
	if req.InstallID == "" || (!telemetryUUDIDRegex.MatchString(req.InstallID) && !telemetryIDRegex.MatchString(req.InstallID)) {
		return ev, apiErr(http.StatusBadRequest, "invalid_install_id", "installId must be a UUID or 16-64 characters of [A-Za-z0-9_-]")
	}
	if !manifest.ValidVersion(req.AppVersion) {
		return ev, apiErr(http.StatusBadRequest, "invalid_app_version", "appVersion must be a semantic version such as 6.6.0 (optionally with -prerelease)")
	}
	versionCode, ok := parseTelemetryVersionCode(req.VersionCode)
	if !ok || versionCode < 0 {
		return ev, apiErr(http.StatusBadRequest, "invalid_version_code", "versionCode must be a non-negative integer")
	}
	if req.Platform == manifest.PlatformMac {
		if req.Arch != "arm64" && req.Arch != "x86_64" {
			return ev, apiErr(http.StatusBadRequest, "invalid_arch", "arch for platform mac must be arm64 or x86_64")
		}
	} else if !telemetryAndroidArch.MatchString(req.Arch) {
		return ev, apiErr(http.StatusBadRequest, "invalid_arch", "arch must match ^[A-Za-z0-9_-]{1,32}$")
	}
	osVersion, ok := validateTelemetryOptional(req.OSVersion)
	if !ok {
		return ev, apiErr(http.StatusBadRequest, "invalid_os_version", "osVersion must be at most 32 characters without control characters")
	}
	locale, ok := validateTelemetryOptional(req.Locale)
	if !ok {
		return ev, apiErr(http.StatusBadRequest, "invalid_locale", "locale must be at most 32 characters without control characters")
	}
	ev = telemetryEvent{
		Product:     req.Product,
		Platform:    req.Platform,
		InstallKey:  analyticsKeyForInstall(req.InstallID),
		AppVersion:  req.AppVersion,
		VersionCode: versionCode,
		Arch:        req.Arch,
		OSVersion:   osVersion,
		Locale:      locale,
	}
	return ev, nil
}

// handleTelemetry implements POST /api/v1/telemetry.
func (h *Handler) handleTelemetry(w http.ResponseWriter, r *http.Request) {
	ipKey := analyticsSHA256Hex([]byte("telemetry-ip:" + clientIP(r)))[:32]
	if allowed, retry := h.telemetryLimiter.Allow(ipKey, h.svc.now()); !allowed {
		secs := int(math.Ceil(retry.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		h.writeAPIError(w, r, apiErr(http.StatusTooManyRequests, "rate_limited", "too many telemetry requests; try again later"))
		return
	}
	if !h.requireJSONContentType(w, r) {
		return
	}
	data, ok := h.readJSONBody(w, r, telemetryBodyLimit)
	if !ok {
		return
	}
	req, aerr := parseTelemetryBody(data)
	if aerr != nil {
		h.writeAPIError(w, r, aerr)
		return
	}
	if req.SchemaVersion != 1 {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_request", "schemaVersion must be 1"))
		return
	}
	if !manifest.ValidProduct(req.Product) {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_product", "product must match ^[a-z0-9][a-z0-9_-]{0,31}$"))
		return
	}
	if !h.svc.HasProduct(req.Product) {
		h.writeAPIError(w, r, apiErr(http.StatusNotFound, "product_not_found", "product %q is not configured", req.Product))
		return
	}
	ev, aerr := validateTelemetryFields(req)
	if aerr != nil {
		h.writeAPIError(w, r, aerr)
		return
	}
	h.svc.recordTelemetry(ev)
	// Log only product/platform/version; never the installId, IP or User-Agent.
	h.log.Info("telemetry heartbeat accepted", "product", ev.Product, "platform", ev.Platform, "version", ev.AppVersion)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusNoContent)
}

// slidingWindowLimiter allows at most limit events per key within window.
type slidingWindowLimiter struct {
	mu      sync.Mutex
	window  time.Duration
	limit   int
	maxKeys int
	events  map[string][]time.Time
}

func newSlidingWindowLimiter(limit int, window time.Duration) *slidingWindowLimiter {
	return &slidingWindowLimiter{
		window:  window,
		limit:   limit,
		maxKeys: 4096,
		events:  map[string][]time.Time{},
	}
}

// Allow records a request for key at now and reports whether it is within the
// limit. When denied, retry is the time until the oldest counted request
// leaves the window.
func (l *slidingWindowLimiter) Allow(key string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-l.window)
	recent := l.events[key]
	keep := recent[:0]
	for _, t := range recent {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= l.limit {
		retry := keep[0].Add(l.window).Sub(now)
		if retry < 0 {
			retry = 0
		}
		if len(keep) == 0 {
			delete(l.events, key)
		} else {
			l.events[key] = keep
		}
		return false, retry
	}
	keep = append(keep, now)
	l.events[key] = keep
	if len(l.events) > l.maxKeys {
		l.pruneLocked(cutoff)
	}
	return true, 0
}

func (l *slidingWindowLimiter) pruneLocked(cutoff time.Time) {
	for key, events := range l.events {
		fresh := false
		for _, t := range events {
			if t.After(cutoff) {
				fresh = true
				break
			}
		}
		if !fresh {
			delete(l.events, key)
		}
	}
}

// fingerprintDeduper remembers hashed fingerprints for ttl and reports whether
// a fingerprint is new. It is purely in-memory; plaintext IP/UA never enter it.
type fingerprintDeduper struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxEntries int
	entries    map[string]time.Time
}

func newFingerprintDeduper(ttl time.Duration) *fingerprintDeduper {
	return &fingerprintDeduper{
		ttl:        ttl,
		maxEntries: 100000,
		entries:    map[string]time.Time{},
	}
}

// allow returns true and records the fingerprint when it has not been seen in
// the last ttl; otherwise it returns false.
func (d *fingerprintDeduper) allow(key string, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if exp, ok := d.entries[key]; ok && now.Before(exp) {
		return false
	}
	if len(d.entries) >= d.maxEntries {
		for k, exp := range d.entries {
			if !now.Before(exp) {
				delete(d.entries, k)
			}
		}
		if len(d.entries) >= d.maxEntries {
			d.entries = map[string]time.Time{}
		}
	}
	d.entries[key] = now.Add(d.ttl)
	return true
}

func newFingerprintKey(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(fmt.Sprintf("%d:", len(p)))
		b.WriteString(p)
		b.WriteByte('|')
	}
	return analyticsSHA256Hex([]byte(b.String()))[:32]
}
