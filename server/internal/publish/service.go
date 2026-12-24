package publish

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/admin"
	"github.com/dick86114/app-update-platform/server/internal/atomicfile"
	"github.com/dick86114/app-update-platform/server/internal/auth"
	"github.com/dick86114/app-update-platform/server/internal/config"
	"github.com/dick86114/app-update-platform/server/internal/landing"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
	"github.com/dick86114/app-update-platform/server/internal/profile"
)

// UploadedAsset is a verified upload ready to be committed.
type UploadedAsset struct {
	TempPath string
	SHA256   string
	Size     int64
}

// PublishInput carries a validated publish request plus its uploaded temp
// files (aligned with Validated.Assets).
type PublishInput struct {
	Validated manifest.ValidatedPublish
	BaseURL   string
	Assets    []UploadedAsset
}

// PublishResult is the outcome of a publish.
type PublishResult struct {
	Status             int
	Manifest           manifest.Manifest
	ManifestURL        string
	VersionManifestURL string
	LandingURL         string
}

// Service owns the distribution data directory and implements publish and
// rollback operations.
type Service struct {
	cfg      config.Config
	profiles *profile.Store
	log      *slog.Logger
	locks    *keyedMutex
	now      func() time.Time

	// envEntries holds the DIST_TOKENS product/token bindings (immutable).
	envEntries []auth.Entry

	// registry holds products registered through the management API, keyed
	// by product ID. Persisted records live in <DataDir>/products/<product>.json.
	registryMu sync.RWMutex
	registry   map[string]productRecord

	// tokenEntries is the snapshot of every effective token binding (env +
	// registry) used for constant-time authentication. Rebuilt whenever the
	// registry changes so new/rotated tokens take effect immediately.
	tokenMu      sync.RWMutex
	tokenEntries []auth.Entry

	// analyticsCache caches parsed daily analytics files by path + mtime/size.
	analyticsCacheMu sync.Mutex
	analyticsCache   map[string]analyticsDailyCacheEntry
}

// NewService validates cfg, prepares the data directory layout and returns a
// Service. The data directory is created if missing.
func NewService(cfg config.Config, logger *slog.Logger) (*Service, error) {
	cfg = cfg.WithDefaults()
	if strings.TrimSpace(cfg.DataDir) == "" {
		return nil, errors.New("data directory is required")
	}
	if cfg.MaxFileBytes > cfg.MaxBodyBytes {
		return nil, errors.New("max file bytes must not exceed max body bytes")
	}
	authn, err := auth.New(cfg.Tokens)
	if err != nil {
		return nil, fmt.Errorf("configure tokens: %w", err)
	}
	if _, err := admin.NewAuthenticator(cfg.AdminTokenSHA256); err != nil {
		return nil, fmt.Errorf("configure admin token: %w", err)
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	profiles := profile.NewStore(cfg.DataDir)
	profiles.SetClock(time.Now)
	s := &Service{
		cfg:            cfg,
		profiles:       profiles,
		log:            logger,
		locks:          newKeyedMutex(),
		now:            time.Now,
		envEntries:     authn.Entries(),
		registry:       make(map[string]productRecord),
		analyticsCache: make(map[string]analyticsDailyCacheEntry),
	}
	if err := s.ensureLayout(); err != nil {
		return nil, err
	}
	s.loadRegistry()
	s.registryMu.Lock()
	s.rebuildTokenEntriesLocked()
	s.registryMu.Unlock()
	s.backfillHistories()
	s.runStartupCleanup()
	s.runStartupAnalyticsCleanup()
	return s, nil
}

// Config returns the effective configuration.
func (s *Service) Config() config.Config { return s.cfg }

// AuthenticateToken resolves a bearer token to its product, considering both
// DIST_TOKENS env products and registry products.
func (s *Service) AuthenticateToken(token string) (string, bool) {
	s.tokenMu.RLock()
	entries := s.tokenEntries
	s.tokenMu.RUnlock()
	return auth.AuthenticateEntries(token, entries)
}

// BaseURLForRequest returns the configured public base URL or derives one
// from the request (honouring TLS and X-Forwarded-Proto from OpenResty).
func (s *Service) BaseURLForRequest(r *http.Request) string {
	if s.cfg.BaseURL != "" {
		return s.cfg.BaseURL
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	switch xfp := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))); xfp {
	case "http", "https":
		scheme = xfp
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

func (s *Service) ensureLayout() error {
	dataDir := s.cfg.DataDir
	dirs := []struct {
		path string
		perm os.FileMode
	}{
		{dataDir, 0o755},
		{filepath.Join(dataDir, "files"), 0o755},
		{filepath.Join(dataDir, "manifests"), 0o755},
		{filepath.Join(dataDir, "profiles"), 0o755},
		{filepath.Join(dataDir, "products"), 0o700},
		{filepath.Join(dataDir, "settings"), 0o700},
		{filepath.Join(dataDir, "analytics"), 0o700},
		{filepath.Join(dataDir, "analytics", "installs"), 0o700},
		{filepath.Join(dataDir, "analytics", "daily"), 0o700},
		{filepath.Join(dataDir, "public"), 0o755},
		{filepath.Join(dataDir, "public", "p"), 0o755},
		{filepath.Join(dataDir, "tmp"), 0o700},
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d.path, d.perm); err != nil {
			return fmt.Errorf("create %s: %w", d.path, err)
		}
		if err := os.Chmod(d.path, d.perm); err != nil {
			return fmt.Errorf("chmod %s: %w", d.path, err)
		}
	}
	return nil
}

// safeJoin joins path elements under root, rejecting any element that could
// escape the root (empty, ".", "..", separators, NUL).
func safeJoin(root string, elems ...string) (string, error) {
	if root == "" {
		return "", errors.New("empty root")
	}
	for _, e := range elems {
		if e == "" || e == "." || e == ".." || strings.ContainsAny(e, "/\\\x00") {
			return "", fmt.Errorf("unsafe path element %q", e)
		}
	}
	joined := filepath.Join(append([]string{root}, elems...)...)
	rel, err := filepath.Rel(root, joined)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path escapes root: %q", joined)
	}
	return joined, nil
}

func (s *Service) manifestVersionFile(product, platform, channel, version string) (string, error) {
	return safeJoin(s.cfg.DataDir, "manifests", product, platform, channel, "versions", version+".json")
}

func (s *Service) manifestLatestFile(product, platform, channel string) (string, error) {
	return safeJoin(s.cfg.DataDir, "manifests", product, platform, channel, "latest.json")
}

func (s *Service) assetFile(product, platform, version, filename string) (string, error) {
	return safeJoin(s.cfg.DataDir, "files", product, platform, version, filename)
}

func (s *Service) landingFile(product string) (string, error) {
	return safeJoin(s.cfg.DataDir, "public", "p", product, "index.html")
}

func (s *Service) defaultProductName(product string) string {
	if name := strings.TrimSpace(s.cfg.ProductNames[product]); name != "" {
		return name
	}
	return product
}

// loadProfile returns the stored profile for product, falling back to the
// default profile (configured display name or product ID). Unreadable or
// corrupt profile files are logged and ignored so the landing page keeps
// rendering with defaults.
func (s *Service) loadProfile(product string) profile.Profile {
	p, ok, err := s.profiles.Load(product)
	if err != nil {
		s.log.Warn("ignoring unreadable product profile", "product", product, "error", err)
		ok = false
	}
	if !ok {
		return profile.Default(product, s.defaultProductName(product))
	}
	if strings.TrimSpace(p.Name) == "" {
		p.Name = s.defaultProductName(product)
	}
	if p.SchemaVersion == 0 {
		p.SchemaVersion = profile.SchemaVersion
	}
	p.Product = product
	return p
}

// Publish commits a validated publish request. It is safe for concurrent use;
// operations for the same product are serialised so latest.json and the
// landing page are always generated from a consistent state.
func (s *Service) Publish(in PublishInput) (PublishResult, error) {
	v := in.Validated
	var zero PublishResult

	// Defence in depth: re-verify declared digests/sizes against the uploads.
	if len(in.Assets) != len(v.Assets) {
		return zero, apiErr(http.StatusBadRequest, "missing_asset", "manifest declares %d assets but %d were uploaded", len(v.Assets), len(in.Assets))
	}
	for i, a := range v.Assets {
		up := in.Assets[i]
		if up.TempPath == "" {
			return zero, apiErr(http.StatusBadRequest, "missing_asset", "asset-%d is missing", i)
		}
		if up.SHA256 != a.SHA256 {
			return zero, apiErr(http.StatusBadRequest, "checksum_mismatch", "asset-%d (%s): declared sha256 %s does not match uploaded content (%s)", i, a.Filename, a.SHA256, up.SHA256)
		}
		if a.Size != nil && *a.Size != up.Size {
			return zero, apiErr(http.StatusBadRequest, "size_mismatch", "asset-%d (%s): declared size %d does not match uploaded size %d", i, a.Filename, *a.Size, up.Size)
		}
		if up.Size <= 0 {
			return zero, apiErr(http.StatusBadRequest, "empty_asset", "asset-%d (%s) is empty", i, a.Filename)
		}
	}

	unlock := s.locks.Lock(v.Product)
	defer unlock()

	now := s.now().UTC()
	versionPath, err := s.manifestVersionFile(v.Product, v.Platform, v.Channel, v.Version)
	if err != nil {
		return zero, errInternal("resolve version manifest path: %v", err)
	}

	var existing *manifest.Manifest
	existingBytes, err := os.ReadFile(versionPath)
	switch {
	case err == nil:
		m, perr := manifest.ParseManifest(existingBytes)
		if perr != nil {
			return zero, apiErr(http.StatusInternalServerError, "corrupt_manifest", "existing version manifest is corrupt: %v", perr)
		}
		if m.Product != v.Product || m.Platform != v.Platform || m.Channel != v.Channel || m.Version != v.Version {
			return zero, apiErr(http.StatusInternalServerError, "corrupt_manifest", "existing version manifest identity does not match its path")
		}
		existing = &m
	case os.IsNotExist(err):
		// new version
	default:
		return zero, errInternal("read existing version manifest: %v", err)
	}

	candidate := buildManifest(v, in.BaseURL, now, in.Assets)

	if existing != nil {
		if semanticallyEqual(*existing, candidate) {
			// Idempotent re-publish: keep the original publishedAt, refresh
			// URLs to the current base URL, and make sure pointers/files exist.
			m := candidate
			m.PublishedAt = existing.PublishedAt
			// allowReplace may be used to repair a tampered/missing file for
			// the same content; without it a differing file is a conflict.
			if v.AllowReplace {
				if err := s.guardLatestConsistency(v, candidate); err != nil {
					return zero, err
				}
			}
			if err := s.commit(v, m, in.Assets, in.BaseURL, v.AllowReplace); err != nil {
				return zero, err
			}
			s.autoCleanupAfterPublishLocked(v.Product, in.BaseURL)
			return s.result(200, m, in.BaseURL, v.Historical), nil
		}
		if !v.AllowReplace {
			return zero, apiErr(http.StatusConflict, "version_conflict",
				"version %s already exists with different content; set allowReplace=true to replace it", v.Version)
		}
		// Explicit replacement: files may be overwritten, but never in a way
		// that leaves a latest.json pointer referencing different bytes.
		if err := s.guardLatestConsistency(v, candidate); err != nil {
			return zero, err
		}
		if err := s.commit(v, candidate, in.Assets, in.BaseURL, true); err != nil {
			return zero, err
		}
		s.autoCleanupAfterPublishLocked(v.Product, in.BaseURL)
		return s.result(201, candidate, in.BaseURL, v.Historical), nil
	}

	// New version for this channel: it may still collide with another
	// channel's version manifest or a latest.json that references the same
	// version (e.g. after a repaired/deleted version manifest).
	if err := s.guardLatestConsistency(v, candidate); err != nil {
		return zero, err
	}
	if err := s.commit(v, candidate, in.Assets, in.BaseURL, v.AllowReplace); err != nil {
		return zero, err
	}
	s.autoCleanupAfterPublishLocked(v.Product, in.BaseURL)
	return s.result(201, candidate, in.BaseURL, v.Historical), nil
}

type latestReference struct {
	channel  string
	manifest manifest.Manifest
}

// latestReferences returns every channel whose latest.json points at version
// for this product/platform.
func (s *Service) latestReferences(product, platform, version string) ([]latestReference, error) {
	platformDir, err := safeJoin(s.cfg.DataDir, "manifests", product, platform)
	if err != nil {
		return nil, err
	}
	channels, err := os.ReadDir(platformDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var refs []latestReference
	for _, ch := range channels {
		if !ch.IsDir() || !manifest.ValidChannel(ch.Name()) {
			continue
		}
		path, err := s.manifestLatestFile(product, platform, ch.Name())
		if err != nil {
			continue
		}
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		m, perr := manifest.ParseManifest(data)
		if perr != nil {
			s.log.Warn("skipping corrupt latest manifest", "product", product, "platform", platform, "channel", ch.Name(), "error", perr)
			continue
		}
		if m.Product == product && m.Platform == platform && m.Channel == ch.Name() && m.Version == version {
			refs = append(refs, latestReference{channel: ch.Name(), manifest: m})
		}
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].channel < refs[j].channel })
	return refs, nil
}

// guardLatestConsistency protects the invariant that every latest.json always
// matches the bytes on disk. Changing the content of a version that a
// latest.json points at is only safe when this publish also updates that
// latest.json (a non-historical publish on the same channel) or when the new
// content is identical to what latest.json already declares.
//
// In particular, historical=true + allowReplace=true on the version currently
// referenced by latest.json is rejected with 409 latest_version_conflict
// instead of overwriting files that latest.json still describes with the old
// sha256/size.
func (s *Service) guardLatestConsistency(v manifest.ValidatedPublish, candidate manifest.Manifest) error {
	refs, err := s.latestReferences(v.Product, v.Platform, v.Version)
	if err != nil {
		return errInternal("scan latest manifests: %v", err)
	}
	for _, ref := range refs {
		if ref.channel == v.Channel && !v.Historical {
			continue // commit atomically updates this channel's latest.json
		}
		if contentEqual(ref.manifest, candidate) {
			continue // identical content; files stay consistent with latest.json
		}
		if v.Historical {
			return apiErr(http.StatusConflict, "latest_version_conflict",
				"version %s is currently referenced by latest.json of channel %q; replacing its content with historical=true would leave latest.json inconsistent — publish without historical=true on channel %q (or roll back first)",
				v.Version, ref.channel, ref.channel)
		}
		// Non-historical publish on another channel cannot update ref.channel's
		// latest.json, and files are shared across channels.
		return apiErr(http.StatusConflict, "file_conflict",
			"version %s is referenced by latest.json of channel %q with different content; publish that channel or roll back first",
			v.Version, ref.channel)
	}
	return nil
}

// commit preflights file conflicts, moves uploaded temp files into place and
// atomically writes the version manifest, latest.json (unless historical) and
// the product landing page. The caller must hold the product lock.
func (s *Service) commit(v manifest.ValidatedPublish, m manifest.Manifest, assets []UploadedAsset, baseURL string, allowReplace bool) error {
	if err := s.preflightFiles(v, assets, allowReplace); err != nil {
		return err
	}
	for i, a := range v.Assets {
		final, err := s.assetFile(v.Product, v.Platform, v.Version, a.Filename)
		if err != nil {
			return errInternal("resolve asset path: %v", err)
		}
		if err := s.placeFile(final, assets[i].TempPath, m.Assets[i].SHA256, m.Assets[i].Size, allowReplace); err != nil {
			return err
		}
	}

	data, err := manifest.Marshal(m)
	if err != nil {
		return errInternal("encode manifest: %v", err)
	}
	versionPath, err := s.manifestVersionFile(v.Product, v.Platform, v.Channel, v.Version)
	if err != nil {
		return errInternal("resolve version manifest path: %v", err)
	}
	if err := atomicfile.WriteFile(versionPath, data, 0o644); err != nil {
		return errInternal("write version manifest: %v", err)
	}
	if !v.Historical {
		latestPath, err := s.manifestLatestFile(v.Product, v.Platform, v.Channel)
		if err != nil {
			return errInternal("resolve latest manifest path: %v", err)
		}
		if err := atomicfile.WriteFile(latestPath, data, 0o644); err != nil {
			return errInternal("write latest manifest: %v", err)
		}
	}
	if err := s.regenerateLanding(v.Product, baseURL); err != nil {
		return err
	}
	return nil
}

// preflightFiles rejects conflicting target files before anything is moved,
// so a conflict never leaves a partially updated version directory.
func (s *Service) preflightFiles(v manifest.ValidatedPublish, assets []UploadedAsset, allowReplace bool) error {
	for i, a := range v.Assets {
		// File paths are shared across channels for the same version. Never
		// let a publish in one channel contradict another channel's manifest.
		if err := s.checkOtherChannelConflict(v, a.Filename, assets[i].SHA256); err != nil {
			return err
		}
		final, err := s.assetFile(v.Product, v.Platform, v.Version, a.Filename)
		if err != nil {
			return errInternal("resolve asset path: %v", err)
		}
		info, err := os.Stat(final)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return errInternal("stat asset %s: %v", a.Filename, err)
		}
		if info.IsDir() {
			return apiErr(http.StatusConflict, "file_conflict", "target path for %s is a directory", a.Filename)
		}
		if info.Size() == assets[i].Size {
			if existingSHA, herr := hashFile(final); herr == nil && existingSHA == assets[i].SHA256 {
				continue
			}
		}
		if !allowReplace {
			return apiErr(http.StatusConflict, "file_conflict",
				"file %s already exists for %s/%s/%s with different content", a.Filename, v.Product, v.Platform, v.Version)
		}
	}
	return nil
}

// checkOtherChannelConflict reports a 409 if another channel's manifest for
// the same version references filename with a different digest.
func (s *Service) checkOtherChannelConflict(v manifest.ValidatedPublish, filename, sha string) error {
	platformDir, err := safeJoin(s.cfg.DataDir, "manifests", v.Product, v.Platform)
	if err != nil {
		return errInternal("resolve manifests directory: %v", err)
	}
	channels, err := os.ReadDir(platformDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return errInternal("list channels: %v", err)
	}
	for _, ch := range channels {
		if !ch.IsDir() || !manifest.ValidChannel(ch.Name()) || ch.Name() == v.Channel {
			continue
		}
		path, err := s.manifestVersionFile(v.Product, v.Platform, ch.Name(), v.Version)
		if err != nil {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		m, err := manifest.ParseManifest(data)
		if err != nil {
			continue
		}
		for _, ea := range m.Assets {
			if ea.Filename == filename && ea.SHA256 != sha {
				return apiErr(http.StatusConflict, "file_conflict",
					"file %s for version %s is also referenced by channel %q with different content", filename, v.Version, ch.Name())
			}
		}
	}
	return nil
}

// placeFile moves a verified temp file into its final path. If an identical
// file already exists the temp file is discarded; a differing file is only
// overwritten when allowReplace is true.
func (s *Service) placeFile(final, tempPath, sha string, size int64, allowReplace bool) error {
	info, err := os.Stat(final)
	if err == nil {
		if info.IsDir() {
			return apiErr(http.StatusConflict, "file_conflict", "target path is a directory")
		}
		if info.Size() == size {
			if existingSHA, herr := hashFile(final); herr == nil && existingSHA == sha {
				_ = os.Remove(tempPath)
				return nil
			}
		}
		if !allowReplace {
			return apiErr(http.StatusConflict, "file_conflict", "target file already exists with different content")
		}
	} else if !os.IsNotExist(err) {
		return errInternal("stat target file: %v", err)
	}

	dir := filepath.Dir(final)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errInternal("create asset directory: %v", err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		return errInternal("chmod asset directory: %v", err)
	}
	if err := os.Rename(tempPath, final); err != nil {
		return errInternal("move asset into place: %v", err)
	}
	_ = atomicfile.SyncDir(dir)
	return nil
}

func (s *Service) result(status int, m manifest.Manifest, baseURL string, historical bool) PublishResult {
	versionURL := manifest.JoinURL(baseURL, manifest.VersionManifestPath(m.Product, m.Platform, m.Channel, m.Version))
	latestURL := manifest.JoinURL(baseURL, manifest.LatestManifestPath(m.Product, m.Platform, m.Channel))
	manifestURL := latestURL
	// Historical publishes do not move latest.json, so point at the version
	// manifest that actually reflects this publish.
	if historical {
		manifestURL = versionURL
	}
	return PublishResult{
		Status:             status,
		Manifest:           m,
		ManifestURL:        manifestURL,
		VersionManifestURL: versionURL,
		LandingURL:         manifest.JoinURL(baseURL, manifest.LandingPath(m.Product)),
	}
}

func buildManifest(v manifest.ValidatedPublish, baseURL string, publishedAt time.Time, assets []UploadedAsset) manifest.Manifest {
	m := manifest.Manifest{
		SchemaVersion:       manifest.SchemaVersion,
		Product:             v.Product,
		Platform:            v.Platform,
		Channel:             v.Channel,
		Version:             v.Version,
		VersionCode:         v.VersionCode,
		PublishedAt:         publishedAt.UTC().Format(time.RFC3339),
		Notes:               v.Notes,
		Mandatory:           v.Mandatory,
		MinSupportedVersion: v.MinSupportedVersion,
		ReleasePageURL:      v.ReleasePageURL,
		Assets:              make([]manifest.Asset, 0, len(v.Assets)),
	}
	for i, a := range v.Assets {
		m.Assets = append(m.Assets, manifest.Asset{
			Arch:        a.Arch,
			Filename:    a.Filename,
			DisplayName: a.DisplayName,
			URL:         manifest.JoinURL(baseURL, manifest.FilePath(v.Product, v.Platform, v.Version, a.Filename)),
			SHA256:      a.SHA256,
			Size:        assets[i].Size,
		})
	}
	return m
}

// semanticallyEqual compares manifest content, ignoring publishedAt and asset
// URLs (which are derived from the configured base URL) and comparing assets
// as a set keyed by arch+filename.
func semanticallyEqual(a, b manifest.Manifest) bool {
	if a.SchemaVersion != b.SchemaVersion ||
		a.Product != b.Product ||
		a.Platform != b.Platform ||
		a.Channel != b.Channel ||
		a.Version != b.Version ||
		a.VersionCode != b.VersionCode ||
		a.Notes != b.Notes ||
		a.Mandatory != b.Mandatory ||
		a.ReleasePageURL != b.ReleasePageURL {
		return false
	}
	if !equalStringPtr(a.MinSupportedVersion, b.MinSupportedVersion) {
		return false
	}
	if len(a.Assets) != len(b.Assets) {
		return false
	}
	type key struct{ arch, filename string }
	am := make(map[key]manifest.Asset, len(a.Assets))
	for _, x := range a.Assets {
		am[key{x.Arch, x.Filename}] = x
	}
	for _, y := range b.Assets {
		x, ok := am[key{y.Arch, y.Filename}]
		if !ok || x.SHA256 != y.SHA256 || x.Size != y.Size || x.DisplayName != y.DisplayName {
			return false
		}
	}
	return true
}

// contentEqual compares manifest content ignoring the channel (files and
// assets are shared across channels for a given version) as well as
// publishedAt and derived URLs.
func contentEqual(a, b manifest.Manifest) bool {
	a.Channel = b.Channel
	return semanticallyEqual(a, b)
}

func equalStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Rollback atomically points latest.json at an existing version manifest and
// regenerates the landing page. It returns the manifest that became latest.
func (s *Service) Rollback(req manifest.RollbackRequest, baseURL string) (manifest.Manifest, error) {
	var zero manifest.Manifest
	v, err := manifest.ValidateRollbackFields(req)
	if err != nil {
		return zero, mapValidationError(err)
	}
	unlock := s.locks.Lock(v.Product)
	defer unlock()

	versionPath, err := s.manifestVersionFile(v.Product, v.Platform, v.Channel, v.Version)
	if err != nil {
		return zero, errInternal("resolve version manifest path: %v", err)
	}
	data, err := os.ReadFile(versionPath)
	if os.IsNotExist(err) {
		return zero, apiErr(http.StatusNotFound, "version_not_found", "version %s not found for %s/%s/%s", v.Version, v.Product, v.Platform, v.Channel)
	}
	if err != nil {
		return zero, errInternal("read version manifest: %v", err)
	}
	m, err := manifest.ParseManifest(data)
	if err != nil {
		return zero, apiErr(http.StatusInternalServerError, "corrupt_manifest", "version manifest is corrupt: %v", err)
	}
	if m.Product != v.Product || m.Platform != v.Platform || m.Channel != v.Channel || m.Version != v.Version {
		return zero, apiErr(http.StatusInternalServerError, "corrupt_manifest", "version manifest identity does not match its path")
	}

	out, err := manifest.Marshal(m)
	if err != nil {
		return zero, errInternal("encode manifest: %v", err)
	}
	latestPath, err := s.manifestLatestFile(v.Product, v.Platform, v.Channel)
	if err != nil {
		return zero, errInternal("resolve latest manifest path: %v", err)
	}
	if err := atomicfile.WriteFile(latestPath, out, 0o644); err != nil {
		return zero, errInternal("write latest manifest: %v", err)
	}
	if err := s.regenerateLanding(v.Product, baseURL); err != nil {
		return zero, err
	}
	return m, nil
}

// regenerateLanding rebuilds public/p/<product>/index.html from the stored
// latest manifests. The caller must hold the product lock.
func (s *Service) regenerateLanding(product, baseURL string) error {
	page, err := s.buildLandingPage(product, baseURL)
	if err != nil {
		return errInternal("build landing page: %v", err)
	}
	html, err := landing.Render(page)
	if err != nil {
		return errInternal("render landing page: %v", err)
	}
	path, err := s.landingFile(product)
	if err != nil {
		return errInternal("resolve landing path: %v", err)
	}
	if err := atomicfile.WriteFile(path, html, 0o644); err != nil {
		return errInternal("write landing page: %v", err)
	}
	if err := s.regenerateHistories(product); err != nil {
		return errInternal("regenerate history index: %v", err)
	}
	return nil
}

func platformOrder(platform string) int {
	switch platform {
	case manifest.PlatformMac:
		return 0
	case manifest.PlatformAndroid:
		return 1
	default:
		return 2
	}
}

// buildLandingPage gathers the current stable latest manifest per platform and
// the stable history. Only the stable channel is ever shown publicly; beta and
// other channels remain publishable and readable through the manifest API.
func (s *Service) buildLandingPage(product, baseURL string) (landing.Page, error) {
	prof := s.loadProfile(product)
	page := landing.Page{
		Product:     product,
		ProductName: prof.Name,
		Tagline:     prof.Tagline,
		IconURL:     prof.IconURL,
		WebsiteURL:  prof.WebsiteURL,
		ReleasesURL: prof.ReleasesURL,
		GeneratedAt: s.now().UTC(),
	}
	platformsDir, err := safeJoin(s.cfg.DataDir, "manifests", product)
	if err != nil {
		return page, err
	}
	entries, err := os.ReadDir(platformsDir)
	if os.IsNotExist(err) {
		return page, nil
	}
	if err != nil {
		return page, err
	}
	var platforms []string
	for _, e := range entries {
		if e.IsDir() && manifest.ValidPlatform(e.Name()) {
			platforms = append(platforms, e.Name())
		}
	}
	sort.Slice(platforms, func(i, j int) bool {
		oi, oj := platformOrder(platforms[i]), platformOrder(platforms[j])
		if oi != oj {
			return oi < oj
		}
		return platforms[i] < platforms[j]
	})

	for _, platform := range platforms {
		latest, ok, err := s.pickLatestManifest(product, platform)
		if err != nil {
			return page, err
		}
		if !ok {
			continue
		}
		p := landing.Platform{
			Platform:       platform,
			Channel:        manifest.ChannelStable,
			Version:        latest.Version,
			VersionCode:    latest.VersionCode,
			PublishedAt:    latest.PublishedAt,
			Notes:          latest.Notes,
			ReleasePageURL: latest.ReleasePageURL,
			Assets:         latest.Assets,
		}
		if platform == manifest.PlatformAndroid {
			for i := range latest.Assets {
				if latest.Assets[i].Arch == "universal" {
					p.APK = &latest.Assets[i]
					break
				}
			}
			if p.APK == nil && len(latest.Assets) > 0 {
				p.APK = &latest.Assets[0]
			}
		}
		history, err := s.listHistory(product, platform, manifest.ChannelStable, latest.Version, baseURL)
		if err != nil {
			return page, err
		}
		p.History = history
		page.Platforms = append(page.Platforms, p)
	}
	return page, nil
}

// pickLatestManifest returns the stable channel's latest manifest for
// product/platform. Other channels (beta, preview, ...) are never shown on the
// public landing page; when stable has no latest.json the platform is omitted
// (and the page renders an empty state if no platform has a stable release).
func (s *Service) pickLatestManifest(product, platform string) (m manifest.Manifest, ok bool, err error) {
	var zero manifest.Manifest
	path, err := s.manifestLatestFile(product, platform, manifest.ChannelStable)
	if err != nil {
		return zero, false, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return zero, false, nil
	}
	if err != nil {
		return zero, false, err
	}
	parsed, perr := manifest.ParseManifest(data)
	if perr != nil {
		s.log.Warn("skipping corrupt latest manifest", "product", product, "platform", platform, "channel", manifest.ChannelStable, "error", perr)
		return zero, false, nil
	}
	if parsed.Product != product || parsed.Platform != platform || parsed.Channel != manifest.ChannelStable {
		s.log.Warn("skipping mismatched latest manifest", "product", product, "platform", platform, "channel", manifest.ChannelStable)
		return zero, false, nil
	}
	return parsed, true, nil
}

const maxHistoryEntries = 50

func (s *Service) listHistory(product, platform, channel, currentVersion, baseURL string) ([]landing.HistoryItem, error) {
	manifests, err := s.scanVersionManifests(product, platform, channel)
	if err != nil {
		return nil, err
	}
	filtered := make([]manifest.Manifest, 0, len(manifests))
	for _, m := range manifests {
		if m.Version == currentVersion {
			continue
		}
		filtered = append(filtered, m)
	}
	if len(filtered) > maxHistoryEntries {
		filtered = filtered[:maxHistoryEntries]
	}
	out := make([]landing.HistoryItem, 0, len(filtered))
	for _, m := range filtered {
		out = append(out, landing.HistoryItem{
			Version:     m.Version,
			PublishedAt: m.PublishedAt,
			ManifestURL: manifest.JoinURL(baseURL, manifest.VersionManifestPath(product, platform, channel, m.Version)),
			Assets:      m.Assets,
		})
	}
	return out, nil
}

// keyedMutex serialises operations per key (product ID).
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func newKeyedMutex() *keyedMutex {
	return &keyedMutex{locks: make(map[string]*sync.Mutex)}
}

func (k *keyedMutex) Lock(key string) func() {
	k.mu.Lock()
	l, ok := k.locks[key]
	if !ok {
		l = &sync.Mutex{}
		k.locks[key] = l
	}
	k.mu.Unlock()
	l.Lock()
	return l.Unlock
}
