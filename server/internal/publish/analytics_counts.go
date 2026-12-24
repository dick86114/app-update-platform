package publish

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/config"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

const analyticsDedupeTTL = 10 * time.Minute

var checkUserAgentRegex = regexp.MustCompile(`(?:^|[^A-Za-z0-9])MyToken/([^\s;()]+)`)

// parseCheckUserAgentVersion extracts the MyToken/<semver> version from an
// update-check User-Agent, returning "unknown" when it does not match.
func parseCheckUserAgentVersion(ua string) string {
	m := checkUserAgentRegex.FindStringSubmatch(ua)
	if len(m) == 2 && manifest.ValidVersion(m[1]) {
		return m[1]
	}
	return "unknown"
}

// parseAnalyticsDownloadPath validates /files/<product>/<platform>/<version>/<filename>.
func parseAnalyticsDownloadPath(rel string) (product, platform, version, filename string, ok bool) {
	elems := strings.Split(rel, "/")
	if len(elems) != 4 {
		return "", "", "", "", false
	}
	product, platform, version, filename = elems[0], elems[1], elems[2], elems[3]
	if !manifest.ValidProduct(product) || !manifest.ValidPlatform(platform) || !manifest.ValidVersion(version) || !manifest.ValidFilename(platform, filename) {
		return "", "", "", "", false
	}
	return product, platform, version, filename, true
}

// parseAnalyticsCheckPath validates /manifests/<product>/<platform>/<channel>/latest.json.
func parseAnalyticsCheckPath(rel string) (product, platform string, ok bool) {
	elems := strings.Split(rel, "/")
	if len(elems) != 4 || elems[3] != "latest.json" {
		return "", "", false
	}
	product, platform, channel := elems[0], elems[1], elems[2]
	if !manifest.ValidProduct(product) || !manifest.ValidPlatform(platform) || !manifest.ValidChannel(channel) {
		return "", "", false
	}
	return product, platform, true
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

// downloadSource classifies a download as "web" when the Referer is same-origin
// with the distribution site and "app" otherwise (missing/cross-origin
// Referer, as for in-app updates).
func downloadSource(r *http.Request, cfg config.Config) string {
	referer := strings.TrimSpace(r.Header.Get("Referer"))
	if referer == "" {
		return "app"
	}
	ref, err := url.Parse(referer)
	if err != nil || ref.Scheme == "" || ref.Host == "" {
		return "app"
	}
	if base := strings.TrimSpace(cfg.BaseURL); base != "" {
		if bu, berr := url.Parse(base); berr == nil && bu.Scheme != "" && bu.Host != "" && sameOrigin(ref, bu) {
			return "web"
		}
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	switch strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))) {
	case "http":
		scheme = "http"
	case "https":
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host != "" && strings.EqualFold(ref.Scheme, scheme) && strings.EqualFold(ref.Host, host) {
		return "web"
	}
	return "app"
}

func (h *Handler) countDownload(product, platform, version, filename, source string, r *http.Request) {
	key := newFingerprintKey("download", clientIP(r), r.UserAgent(), r.URL.Path, source)
	now := h.svc.now()
	if !h.downloadDeduper.allow(key, now) {
		return
	}
	h.svc.recordDownload(product, platform, version, filename, source, now)
}

func (h *Handler) countCheck(product, platform string, r *http.Request) {
	ua := r.UserAgent()
	version := parseCheckUserAgentVersion(ua)
	key := newFingerprintKey("check", clientIP(r), ua, r.URL.Path)
	now := h.svc.now()
	if !h.checkDeduper.allow(key, now) {
		return
	}
	h.svc.recordCheck(product, platform, version, now)
}
