// Package profile stores per-product public profile metadata (display name,
// tagline, website/release links and uploaded icon URL) under
// <DataDir>/profiles/<product>.json with atomic writes and strict validation.
package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/atomicfile"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

// Profile schema constants and field limits.
const (
	SchemaVersion   = 1
	MaxNameBytes    = 64
	MaxTaglineBytes = 160
	MaxURLBytes     = 2048
)

// Profile is the persisted public profile of a product.
type Profile struct {
	SchemaVersion int    `json:"schemaVersion"`
	Product       string `json:"product"`
	Name          string `json:"name"`
	Tagline       string `json:"tagline"`
	WebsiteURL    string `json:"websiteURL"`
	ReleasesURL   string `json:"releasesURL"`
	IconURL       string `json:"iconURL"`
	UpdatedAt     string `json:"updatedAt"`
}

// Input carries the editable profile fields accepted from the admin API.
type Input struct {
	Name        string `json:"name"`
	Tagline     string `json:"tagline"`
	WebsiteURL  string `json:"websiteURL"`
	ReleasesURL string `json:"releasesURL"`
}

// Store reads and writes profile JSON files in a single directory.
type Store struct {
	dir string
	now func() time.Time
}

// NewStore returns a Store rooted at <dataDir>/profiles.
func NewStore(dataDir string) *Store {
	return &Store{dir: filepath.Join(dataDir, "profiles"), now: time.Now}
}

// Dir returns the profile storage directory.
func (s *Store) Dir() string { return s.dir }

// SetClock overrides the clock used for UpdatedAt (tests).
func (s *Store) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// Now returns the store's current time.
func (s *Store) Now() time.Time { return s.now() }

// Default returns the fallback profile for a product when no profile file has
// been saved yet: the display name defaults to the configured product name or
// the product ID.
func Default(product, fallbackName string) Profile {
	name := strings.TrimSpace(fallbackName)
	if name == "" {
		name = product
	}
	return Profile{
		SchemaVersion: SchemaVersion,
		Product:       product,
		Name:          name,
	}
}

// Path returns the file path for product's profile.
func (s *Store) Path(product string) (string, error) {
	if !manifest.ValidProduct(product) {
		return "", fmt.Errorf("invalid product %q", product)
	}
	p := filepath.Join(s.dir, product+".json")
	rel, err := filepath.Rel(s.dir, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("profile path escapes store: %q", product)
	}
	return p, nil
}

// Load reads the profile for product. It returns ok=false when no profile file
// exists. Corrupt or mismatched files return an error.
func (s *Store) Load(product string) (Profile, bool, error) {
	path, err := s.Path(product)
	if err != nil {
		return Profile{}, false, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Profile{}, false, nil
	}
	if err != nil {
		return Profile{}, false, err
	}
	var p Profile
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&p); err != nil {
		return Profile{}, false, fmt.Errorf("decode profile: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return Profile{}, false, errors.New("profile contains trailing data")
	}
	if p.SchemaVersion != SchemaVersion {
		return Profile{}, false, fmt.Errorf("unsupported profile schemaVersion %d", p.SchemaVersion)
	}
	if p.Product != product {
		return Profile{}, false, errors.New("profile product does not match its path")
	}
	if _, err := ValidateInput(Input{
		Name:        p.Name,
		Tagline:     p.Tagline,
		WebsiteURL:  p.WebsiteURL,
		ReleasesURL: p.ReleasesURL,
	}); err != nil {
		return Profile{}, false, fmt.Errorf("stored profile is invalid: %w", err)
	}
	if p.IconURL != "" && !ValidIconURL(product, p.IconURL) {
		return Profile{}, false, errors.New("stored profile iconURL is invalid")
	}
	return p, true, nil
}

// Save atomically writes p to <dir>/<product>.json.
func (s *Store) Save(p Profile) error {
	if !manifest.ValidProduct(p.Product) {
		return fmt.Errorf("invalid product %q", p.Product)
	}
	path, err := s.Path(p.Product)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create profiles directory: %w", err)
	}
	if err := os.Chmod(s.dir, 0o755); err != nil {
		return fmt.Errorf("chmod profiles directory: %w", err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(p); err != nil {
		return fmt.Errorf("encode profile: %w", err)
	}
	if err := atomicfile.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write profile: %w", err)
	}
	return nil
}

// ValidateInput trims and validates editable profile fields.
func ValidateInput(in Input) (Input, error) {
	out := Input{}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		return out, invalid("name", "invalid_name", "name is required")
	}
	if len(name) > MaxNameBytes {
		return out, invalid("name", "invalid_name", fmt.Sprintf("name exceeds %d bytes", MaxNameBytes))
	}
	if !validSingleLine(name) {
		return out, invalid("name", "invalid_name", "name must be a single line without control characters")
	}
	out.Name = name

	tagline := strings.TrimSpace(in.Tagline)
	if len(tagline) > MaxTaglineBytes {
		return out, invalid("tagline", "invalid_tagline", fmt.Sprintf("tagline exceeds %d bytes", MaxTaglineBytes))
	}
	if !validSingleLine(tagline) {
		return out, invalid("tagline", "invalid_tagline", "tagline must be a single line without control characters")
	}
	out.Tagline = tagline

	website, err := ValidateURLField(in.WebsiteURL, "websiteURL", "invalid_website_url")
	if err != nil {
		return out, err
	}
	out.WebsiteURL = website

	releases, err := ValidateURLField(in.ReleasesURL, "releasesURL", "invalid_releases_url")
	if err != nil {
		return out, err
	}
	out.ReleasesURL = releases

	return out, nil
}

// ValidateURLField trims and validates an optional absolute http(s) URL.
func ValidateURLField(raw, field, code string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if len(raw) > MaxURLBytes {
		return "", invalid(field, code, fmt.Sprintf("%s exceeds %d bytes", field, MaxURLBytes))
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return "", invalid(field, code, field+" must not contain control characters")
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", invalid(field, code, field+" is not a valid URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", invalid(field, code, field+" must use http or https")
	}
	if u.Host == "" {
		return "", invalid(field, code, field+" must include a host")
	}
	if u.User != nil {
		return "", invalid(field, code, field+" must not contain userinfo")
	}
	return raw, nil
}

func validSingleLine(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func invalid(field, code, msg string) *manifest.ValidationError {
	return &manifest.ValidationError{Field: field, Code: code, Message: msg}
}

var iconURLRegexp = regexp.MustCompile(`^/p/[a-z0-9][a-z0-9_-]{0,31}/assets/icon-[0-9a-f]{12}\.(png|jpg)$`)

// IconPublicPath returns the content-addressed public URL path for an uploaded
// product icon. ext is "png" or "jpg".
func IconPublicPath(product, sha12, ext string) string {
	return "/p/" + product + "/assets/icon-" + sha12 + "." + ext
}

// ValidIconURL reports whether raw is a server-generated icon path belonging
// to product.
func ValidIconURL(product, raw string) bool {
	if !manifest.ValidProduct(product) || !iconURLRegexp.MatchString(raw) {
		return false
	}
	prefix := "/p/" + product + "/assets/"
	if !strings.HasPrefix(raw, prefix) {
		return false
	}
	rest := strings.TrimPrefix(raw, prefix)
	// icon-<12 lowercase hex>.(png|jpg)
	if len(rest) != len("icon-")+12+len(".png") {
		return false
	}
	ext := rest[len(rest)-4:]
	return ext == ".png" || ext == ".jpg"
}

// IconRelPath returns the path of an icon URL relative to <DataDir>/public:
// e.g. "p/<product>/assets/icon-<sha12>.png".
func IconRelPath(product, iconURL string) (string, bool) {
	if !ValidIconURL(product, iconURL) {
		return "", false
	}
	return strings.TrimPrefix(iconURL, "/"), true
}
