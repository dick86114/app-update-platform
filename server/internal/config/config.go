// Package config loads the distribution publisher configuration from
// environment variables (typically a systemd EnvironmentFile).
package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

// Defaults for the publisher.
const (
	DefaultListenAddr        = "127.0.0.1:8081"
	DefaultDataDir           = "/srv/app-dist"
	DefaultAdminStaticDir    = "/usr/local/share/dist-admin"
	DefaultMaxBodyBytes      = int64(1) << 30 // 1 GiB
	DefaultMaxFileBytes      = int64(512) << 20
	DefaultMaxManifestBytes  = int64(1) << 20
	DefaultMaxAssets         = 8
	DefaultMaxNotesBytes     = 100_000
	DefaultUploadTimeout     = 10 * time.Minute
	DefaultReadHeaderTimeout = 10 * time.Second
	DefaultIdleTimeout       = 120 * time.Second
	DefaultWriteTimeout      = 15 * time.Minute
)

// Config is the runtime configuration of dist-publisher.
type Config struct {
	// ListenAddr is the loopback address the HTTP API binds to.
	ListenAddr string
	// DataDir is the root of files/, manifests/, public/ and tmp/.
	DataDir string
	// BaseURL is the optional public base URL (e.g. https://download.example.com).
	// When empty, URLs are derived from each request's Host/X-Forwarded-Proto.
	BaseURL string
	// Tokens maps product ID to the lowercase hex SHA-256 of its bearer token.
	Tokens map[string]string
	// ProductNames maps product ID to a display name for landing pages.
	ProductNames map[string]string
	// AdminTokenSHA256 is the lowercase hex SHA-256 of the management token.
	// When empty the admin API returns 503 admin_not_configured and /admin
	// shows an installation hint page.
	AdminTokenSHA256 string
	// AdminStaticDir is the directory containing the built admin SPA
	// (index.html and assets/). Defaults to /usr/local/share/dist-admin.
	AdminStaticDir string

	MaxBodyBytes     int64
	MaxFileBytes     int64
	MaxManifestBytes int64
	MaxAssets        int
	MaxNotesBytes    int
	UploadTimeout    time.Duration

	ReadHeaderTimeout time.Duration
	IdleTimeout       time.Duration
	WriteTimeout      time.Duration

	// ServeStatic enables serving /manifests/, /files/ and /p/ from the data
	// directory in-process. Production uses OpenResty for static reads; this
	// is for local development and end-to-end testing only.
	ServeStatic bool
}

// WithDefaults fills zero-valued limits and timeouts with production defaults.
func (c Config) WithDefaults() Config {
	if c.ListenAddr == "" {
		c.ListenAddr = DefaultListenAddr
	}
	if c.MaxBodyBytes <= 0 {
		c.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if c.MaxFileBytes <= 0 {
		c.MaxFileBytes = DefaultMaxFileBytes
	}
	if c.MaxManifestBytes <= 0 {
		c.MaxManifestBytes = DefaultMaxManifestBytes
	}
	if c.MaxAssets <= 0 {
		c.MaxAssets = DefaultMaxAssets
	}
	if c.MaxNotesBytes <= 0 {
		c.MaxNotesBytes = DefaultMaxNotesBytes
	}
	if c.UploadTimeout <= 0 {
		c.UploadTimeout = DefaultUploadTimeout
	}
	if c.ReadHeaderTimeout <= 0 {
		c.ReadHeaderTimeout = DefaultReadHeaderTimeout
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = DefaultIdleTimeout
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = DefaultWriteTimeout
	}
	if c.ProductNames == nil {
		c.ProductNames = map[string]string{}
	}
	if c.AdminStaticDir == "" {
		c.AdminStaticDir = DefaultAdminStaticDir
	}
	return c
}

// Limits returns the manifest validation limits derived from the config.
func (c Config) Limits() manifest.Limits {
	return manifest.Limits{
		MaxAssets:     c.MaxAssets,
		MaxNotesBytes: c.MaxNotesBytes,
		MaxFileBytes:  c.MaxFileBytes,
	}
}

// Load reads configuration from getenv (normally os.Getenv).
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		ListenAddr: strings.TrimSpace(getenv("DIST_LISTEN_ADDR")),
		DataDir:    strings.TrimSpace(getenv("DIST_DATA_DIR")),
		BaseURL:    strings.TrimSpace(getenv("DIST_BASE_URL")),
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = DefaultListenAddr
	}
	if cfg.DataDir == "" {
		cfg.DataDir = DefaultDataDir
	}

	if raw := strings.TrimSpace(getenv("DIST_BASE_URL")); raw != "" {
		normalized, err := manifest.ValidateBaseURL(raw)
		if err != nil {
			return cfg, fmt.Errorf("DIST_BASE_URL: %w", err)
		}
		cfg.BaseURL = normalized
	}

	tokens, err := parseTokens(getenv("DIST_TOKENS"))
	if err != nil {
		return cfg, err
	}
	cfg.Tokens = tokens

	names, err := parseProductNames(getenv("DIST_PRODUCT_NAMES"), tokens)
	if err != nil {
		return cfg, err
	}
	cfg.ProductNames = names

	if v := strings.ToLower(strings.TrimSpace(getenv("DIST_ADMIN_TOKEN_SHA256"))); v != "" {
		if !isSHA256Hex(v) {
			return cfg, errors.New("DIST_ADMIN_TOKEN_SHA256 must be 64 hex characters (SHA-256 of the admin token)")
		}
		cfg.AdminTokenSHA256 = v
	}
	if v := strings.TrimSpace(getenv("DIST_ADMIN_STATIC_DIR")); v != "" {
		cfg.AdminStaticDir = v
	}

	if v := strings.TrimSpace(getenv("DIST_MAX_BODY_BYTES")); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return cfg, fmt.Errorf("DIST_MAX_BODY_BYTES must be a positive integer")
		}
		cfg.MaxBodyBytes = n
	}
	if v := strings.TrimSpace(getenv("DIST_MAX_FILE_BYTES")); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return cfg, fmt.Errorf("DIST_MAX_FILE_BYTES must be a positive integer")
		}
		cfg.MaxFileBytes = n
	}
	if v := strings.TrimSpace(getenv("DIST_UPLOAD_TIMEOUT")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return cfg, fmt.Errorf("DIST_UPLOAD_TIMEOUT must be a positive duration such as 10m")
		}
		cfg.UploadTimeout = d
	}
	if v := strings.TrimSpace(getenv("DIST_SERVE_STATIC")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return cfg, fmt.Errorf("DIST_SERVE_STATIC must be true or false")
		}
		cfg.ServeStatic = b
	}

	cfg = cfg.WithDefaults()
	if cfg.MaxFileBytes > cfg.MaxBodyBytes {
		return cfg, errors.New("DIST_MAX_FILE_BYTES must not exceed DIST_MAX_BODY_BYTES")
	}
	return cfg, nil
}

func parseTokens(raw string) (map[string]string, error) {
	entries := splitList(raw)
	if len(entries) == 0 {
		return nil, errors.New("DIST_TOKENS must configure at least one product=sha256 entry")
	}
	out := make(map[string]string, len(entries))
	seenHash := make(map[string]string, len(entries))
	for _, entry := range entries {
		product, hash, ok := strings.Cut(entry, "=")
		if !ok {
			return nil, fmt.Errorf("DIST_TOKENS entry must be product=sha256, got %q", redactEntry(entry))
		}
		product = strings.TrimSpace(product)
		hash = strings.ToLower(strings.TrimSpace(hash))
		if !manifest.ValidProduct(product) {
			return nil, fmt.Errorf("DIST_TOKENS product %q must match ^[a-z0-9][a-z0-9_-]{0,31}$", product)
		}
		if !isSHA256Hex(hash) {
			return nil, fmt.Errorf("DIST_TOKENS hash for product %q must be 64 hex characters (SHA-256 of the token)", product)
		}
		if _, dup := out[product]; dup {
			return nil, fmt.Errorf("DIST_TOKENS lists product %q more than once", product)
		}
		if other, dup := seenHash[hash]; dup {
			return nil, fmt.Errorf("DIST_TOKENS products %q and %q share the same token hash", other, product)
		}
		out[product] = hash
		seenHash[hash] = product
	}
	return out, nil
}

// redactEntry avoids echoing a token value that a user may have pasted by
// mistake; only the key part is shown.
func redactEntry(entry string) string {
	if i := strings.IndexByte(entry, '='); i >= 0 {
		return entry[:i] + "=<redacted>"
	}
	return "<invalid>"
}

func parseProductNames(raw string, tokens map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, entry := range splitList(raw) {
		product, name, ok := strings.Cut(entry, "=")
		if !ok {
			return nil, fmt.Errorf("DIST_PRODUCT_NAMES entry must be product=Display Name")
		}
		product = strings.TrimSpace(product)
		name = strings.TrimSpace(name)
		if !manifest.ValidProduct(product) {
			return nil, fmt.Errorf("DIST_PRODUCT_NAMES product %q is invalid", product)
		}
		if _, ok := tokens[product]; !ok {
			return nil, fmt.Errorf("DIST_PRODUCT_NAMES references unconfigured product %q", product)
		}
		if name == "" || len(name) > 64 {
			return nil, fmt.Errorf("DIST_PRODUCT_NAMES display name for %q must be 1-64 bytes", product)
		}
		if strings.ContainsAny(name, "\r\n\t") {
			return nil, fmt.Errorf("DIST_PRODUCT_NAMES display name for %q must be a single line", product)
		}
		if _, dup := out[product]; dup {
			return nil, fmt.Errorf("DIST_PRODUCT_NAMES lists product %q more than once", product)
		}
		out[product] = name
	}
	return out, nil
}

// splitList splits a comma-separated list, tolerating surrounding whitespace
// and newlines.
func splitList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func isSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
