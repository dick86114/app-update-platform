package publish

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"strings"

	"github.com/dick86114/app-update-platform/server/internal/atomicfile"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
	"github.com/dick86114/app-update-platform/server/internal/profile"
)

// ProductSummary is one entry of GET /api/v1/admin/products.
type ProductSummary struct {
	Product        string          `json:"product"`
	Profile        profile.Profile `json:"profile"`
	ReleaseCount   int             `json:"releaseCount"`
	Source         string          `json:"source"`
	CreatedAt      string          `json:"createdAt,omitempty"`
	UpdatedAt      string          `json:"updatedAt,omitempty"`
	CanRotateToken bool            `json:"canRotateToken"`
}

// Product source values returned by ListProducts.
const (
	ProductSourceEnv      = "env"
	ProductSourceRegistry = "registry"
)

// HasProduct reports whether product is effective: configured in DIST_TOKENS
// or registered through the management API.
func (s *Service) HasProduct(product string) bool {
	if _, ok := s.cfg.Tokens[product]; ok {
		return true
	}
	s.registryMu.RLock()
	defer s.registryMu.RUnlock()
	_, ok := s.registry[product]
	return ok
}

// ListProducts returns the effective products (DIST_TOKENS env products plus
// registry products, sorted by ID) with their effective profile and total
// release count. Token hashes are never included.
func (s *Service) ListProducts() ([]ProductSummary, error) {
	ids := s.productIDs()
	out := make([]ProductSummary, 0, len(ids))
	for _, id := range ids {
		releases, err := s.listReleaseManifests(id)
		if err != nil {
			return nil, errInternal("list releases for %s: %v", id, err)
		}
		summary := ProductSummary{
			Product:      id,
			Profile:      s.loadProfile(id),
			ReleaseCount: len(releases),
		}
		if _, isEnv := s.cfg.Tokens[id]; isEnv {
			summary.Source = ProductSourceEnv
			summary.CanRotateToken = false
		} else if rec, ok := s.registryRecord(id); ok {
			summary.Source = ProductSourceRegistry
			summary.CreatedAt = rec.CreatedAt
			summary.UpdatedAt = rec.UpdatedAt
			summary.CanRotateToken = true
		}
		out = append(out, summary)
	}
	return out, nil
}

func (s *Service) registryRecord(product string) (productRecord, bool) {
	s.registryMu.RLock()
	defer s.registryMu.RUnlock()
	rec, ok := s.registry[product]
	return rec, ok
}

// SaveProfile validates and persists the editable profile fields, regenerates
// the landing page and returns the saved profile plus the landing page path.
func (s *Service) SaveProfile(product string, in profile.Input, baseURL string) (profile.Profile, string, error) {
	var zero profile.Profile
	cleaned, err := profile.ValidateInput(in)
	if err != nil {
		return zero, "", mapValidationError(err)
	}

	unlock := s.locks.Lock(product)
	defer unlock()

	cur := s.loadProfile(product)
	cur.SchemaVersion = profile.SchemaVersion
	cur.Product = product
	cur.Name = cleaned.Name
	cur.Tagline = cleaned.Tagline
	cur.WebsiteURL = cleaned.WebsiteURL
	cur.ReleasesURL = cleaned.ReleasesURL
	cur.UpdatedAt = s.now().UTC().Format(timeFormatRFC3339)
	if err := s.profiles.Save(cur); err != nil {
		return zero, "", errInternal("save profile: %v", err)
	}
	if err := s.regenerateLanding(product, baseURL); err != nil {
		return zero, "", err
	}
	return cur, manifest.LandingPath(product), nil
}

const timeFormatRFC3339 = "2006-01-02T15:04:05Z07:00"

// SetIcon stores an uploaded product icon at its content-addressed public path
// (public/p/<product>/assets/icon-<sha12>.<ext>), updates profile.iconURL,
// regenerates the landing page and removes the previous icon file when it is
// no longer referenced. ext must be "png" or "jpg".
func (s *Service) SetIcon(product string, data []byte, ext, baseURL string) (profile.Profile, string, error) {
	var zero profile.Profile
	if ext != "png" && ext != "jpg" {
		return zero, "", errInternal("unsupported icon extension %q", ext)
	}
	if len(data) == 0 {
		return zero, "", apiErr(http.StatusBadRequest, "empty_icon", "icon file is empty")
	}

	unlock := s.locks.Lock(product)
	defer unlock()

	sum := sha256.Sum256(data)
	sha12 := hex.EncodeToString(sum[:])[:12]
	iconURL := profile.IconPublicPath(product, sha12, ext)
	filename := "icon-" + sha12 + "." + ext

	assetsDir, err := safeJoin(s.cfg.DataDir, "public", "p", product, "assets")
	if err != nil {
		return zero, "", errInternal("resolve icon directory: %v", err)
	}
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		return zero, "", errInternal("create icon directory: %v", err)
	}
	if err := os.Chmod(assetsDir, 0o755); err != nil {
		return zero, "", errInternal("chmod icon directory: %v", err)
	}
	target, err := safeJoin(assetsDir, filename)
	if err != nil {
		return zero, "", errInternal("resolve icon path: %v", err)
	}
	if err := atomicfile.WriteFile(target, data, 0o644); err != nil {
		return zero, "", errInternal("write icon file: %v", err)
	}

	cur := s.loadProfile(product)
	oldIcon := cur.IconURL
	cur.SchemaVersion = profile.SchemaVersion
	cur.Product = product
	if strings.TrimSpace(cur.Name) == "" {
		cur.Name = s.defaultProductName(product)
	}
	cur.IconURL = iconURL
	cur.UpdatedAt = s.now().UTC().Format(timeFormatRFC3339)
	if err := s.profiles.Save(cur); err != nil {
		_ = os.Remove(target)
		return zero, "", errInternal("save profile: %v", err)
	}
	if err := s.regenerateLanding(product, baseURL); err != nil {
		return zero, "", err
	}
	if oldIcon != "" && oldIcon != iconURL {
		s.removeIconFile(product, oldIcon)
	}
	return cur, manifest.LandingPath(product), nil
}

// ClearIcon clears profile.iconURL so the landing page falls back to the
// monogram, regenerates the landing page and removes the old icon file.
func (s *Service) ClearIcon(product, baseURL string) (profile.Profile, string, error) {
	var zero profile.Profile
	unlock := s.locks.Lock(product)
	defer unlock()

	cur := s.loadProfile(product)
	oldIcon := cur.IconURL
	if oldIcon != "" {
		cur.SchemaVersion = profile.SchemaVersion
		cur.Product = product
		if strings.TrimSpace(cur.Name) == "" {
			cur.Name = s.defaultProductName(product)
		}
		cur.IconURL = ""
		cur.UpdatedAt = s.now().UTC().Format(timeFormatRFC3339)
		if err := s.profiles.Save(cur); err != nil {
			return zero, "", errInternal("save profile: %v", err)
		}
		if err := s.regenerateLanding(product, baseURL); err != nil {
			return zero, "", err
		}
		s.removeIconFile(product, oldIcon)
	}
	return cur, manifest.LandingPath(product), nil
}

func (s *Service) removeIconFile(product, iconURL string) {
	rel, ok := profile.IconRelPath(product, iconURL)
	if !ok {
		s.log.Warn("skipping removal of unrecognized icon path", "product", product)
		return
	}
	elems := append([]string{"public"}, strings.Split(rel, "/")...)
	path, err := safeJoin(s.cfg.DataDir, elems...)
	if err != nil {
		s.log.Warn("skipping removal of unsafe icon path", "product", product, "error", err)
		return
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		s.log.Warn("failed to remove old icon file", "product", product, "error", err)
	}
}
