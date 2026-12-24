package publish

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/atomicfile"
	"github.com/dick86114/app-update-platform/server/internal/auth"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
	"github.com/dick86114/app-update-platform/server/internal/profile"
)

const (
	productRecordSchemaVersion = 1
	publishTokenBytes          = 32
)

// productRecord is the persisted registry entry for a product created through
// the management API. Only the SHA-256 hash of the publish token is stored;
// the plaintext token is returned exactly once when it is created or rotated.
type productRecord struct {
	SchemaVersion      int    `json:"schemaVersion"`
	Product            string `json:"product"`
	PublishTokenSHA256 string `json:"publishTokenSHA256"`
	CreatedAt          string `json:"createdAt"`
	UpdatedAt          string `json:"updatedAt"`
}

// CreateProductRequest is the JSON body of POST /api/v1/admin/products.
type CreateProductRequest struct {
	Product     string `json:"product"`
	Name        string `json:"name"`
	Tagline     string `json:"tagline"`
	WebsiteURL  string `json:"websiteURL"`
	ReleasesURL string `json:"releasesURL"`
}

// CreateProductResult is returned once by POST /api/v1/admin/products. Token is
// the only occurrence of the plaintext publish token.
type CreateProductResult struct {
	Product string          `json:"product"`
	Token   string          `json:"token"`
	Profile profile.Profile `json:"profile"`
}

// RotateTokenResult is returned once by POST
// /api/v1/admin/products/{product}/token/rotate.
type RotateTokenResult struct {
	Product string `json:"product"`
	Token   string `json:"token"`
}

func (s *Service) registryDir() string {
	return filepath.Join(s.cfg.DataDir, "products")
}

func (s *Service) registryPath(product string) (string, error) {
	if !manifest.ValidProduct(product) {
		return "", fmt.Errorf("invalid product %q", product)
	}
	return safeJoin(s.cfg.DataDir, "products", product+".json")
}

// loadRegistry reads <DataDir>/products/*.json on startup. Corrupt,
// identity-mismatched or conflicting records are logged and skipped so the
// server never starts with ambiguous token bindings.
func (s *Service) loadRegistry() {
	dir := s.registryDir()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		s.log.Warn("failed to read product registry", "error", err)
		return
	}
	records := make(map[string]productRecord)
	seenHash := make(map[[sha256.Size]byte]string, len(s.envEntries)+len(entries))
	for _, e := range s.envEntries {
		seenHash[e.Hash] = e.Product
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		product := strings.TrimSuffix(entry.Name(), ".json")
		if !manifest.ValidProduct(product) {
			s.log.Warn("ignoring product registry file with invalid product ID", "file", entry.Name())
			continue
		}
		path, perr := s.registryPath(product)
		if perr != nil {
			s.log.Warn("ignoring product registry file with unsafe path", "file", entry.Name(), "error", perr)
			continue
		}
		info, lerr := os.Lstat(path)
		if lerr != nil {
			s.log.Warn("ignoring unreadable product registry file", "product", product, "error", lerr)
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			s.log.Warn("ignoring symbolic link in product registry", "product", product)
			continue
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			s.log.Warn("ignoring unreadable product registry file", "product", product, "error", rerr)
			continue
		}
		rec, verr := decodeProductRecord(data, product)
		if verr != nil {
			s.log.Warn("ignoring invalid product registry file", "product", product, "error", verr)
			continue
		}
		if _, isEnv := s.cfg.Tokens[product]; isEnv {
			s.log.Warn("ignoring product registry file that duplicates a DIST_TOKENS product", "product", product)
			continue
		}
		if _, dup := records[product]; dup {
			s.log.Warn("ignoring duplicate product registry file", "product", product)
			continue
		}
		h, herr := auth.ParseHash(rec.PublishTokenSHA256)
		if herr != nil {
			s.log.Warn("ignoring product registry file with invalid token hash", "product", product)
			continue
		}
		if other, dup := seenHash[h]; dup {
			s.log.Warn("ignoring product registry file that shares a token hash", "product", product, "other_product", other)
			continue
		}
		seenHash[h] = product
		records[product] = rec
	}
	s.registryMu.Lock()
	s.registry = records
	s.registryMu.Unlock()
}

func decodeProductRecord(data []byte, product string) (productRecord, error) {
	var rec productRecord
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&rec); err != nil {
		return rec, fmt.Errorf("decode product record: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return rec, errors.New("product record contains trailing data")
	}
	if rec.SchemaVersion != productRecordSchemaVersion {
		return rec, fmt.Errorf("unsupported product record schemaVersion %d", rec.SchemaVersion)
	}
	if rec.Product != product {
		return rec, errors.New("product record product does not match its path")
	}
	hash := strings.ToLower(strings.TrimSpace(rec.PublishTokenSHA256))
	if _, err := auth.ParseHash(hash); err != nil {
		return rec, errors.New("publishTokenSHA256 must be 64 hex characters")
	}
	rec.PublishTokenSHA256 = hash
	if strings.TrimSpace(rec.CreatedAt) == "" || strings.TrimSpace(rec.UpdatedAt) == "" {
		return rec, errors.New("product record is missing timestamps")
	}
	if _, err := time.Parse(time.RFC3339, rec.CreatedAt); err != nil {
		return rec, fmt.Errorf("product record createdAt is not RFC3339: %w", err)
	}
	if _, err := time.Parse(time.RFC3339, rec.UpdatedAt); err != nil {
		return rec, fmt.Errorf("product record updatedAt is not RFC3339: %w", err)
	}
	return rec, nil
}

func encodeProductRecord(rec productRecord) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rec); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeRegistryRecordLocked persists rec atomically with mode 0600. The caller
// must hold registryMu (and normally the product lock).
func (s *Service) writeRegistryRecordLocked(rec productRecord) error {
	dir := s.registryDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create product registry directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("chmod product registry directory: %w", err)
	}
	path, err := s.registryPath(rec.Product)
	if err != nil {
		return err
	}
	data, err := encodeProductRecord(rec)
	if err != nil {
		return fmt.Errorf("encode product record: %w", err)
	}
	if err := atomicfile.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write product record: %w", err)
	}
	return nil
}

func generatePublishToken() (token string, hashHex string, hash [sha256.Size]byte, err error) {
	raw := make([]byte, publishTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", hash, fmt.Errorf("generate publish token: %w", err)
	}
	token = hex.EncodeToString(raw)
	hash = sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(hash[:]), hash, nil
}

// tokenHashInUseLocked reports whether hash is already bound to any env or
// registry product. The caller must hold registryMu.
func (s *Service) tokenHashInUseLocked(hash [sha256.Size]byte) bool {
	for _, e := range s.envEntries {
		if e.Hash == hash {
			return true
		}
	}
	for _, rec := range s.registry {
		h, err := auth.ParseHash(rec.PublishTokenSHA256)
		if err != nil {
			continue
		}
		if h == hash {
			return true
		}
	}
	return false
}

// newUniquePublishTokenLocked generates a token whose hash is not bound to any
// existing product. The caller must hold registryMu.
func (s *Service) newUniquePublishTokenLocked() (token string, hashHex string, err error) {
	for attempt := 0; attempt < 16; attempt++ {
		candidate, hexHash, hash, gerr := generatePublishToken()
		if gerr != nil {
			return "", "", gerr
		}
		if !s.tokenHashInUseLocked(hash) {
			return candidate, hexHash, nil
		}
	}
	return "", "", errors.New("could not generate a unique publish token")
}

// rebuildTokenEntriesLocked rebuilds the in-memory token snapshot so registry
// changes take effect for authentication immediately. The caller must hold
// registryMu for writing.
func (s *Service) rebuildTokenEntriesLocked() {
	entries := make([]auth.Entry, 0, len(s.envEntries)+len(s.registry))
	seenHash := make(map[[sha256.Size]byte]string, len(s.envEntries)+len(s.registry))
	for _, e := range s.envEntries {
		if _, dup := seenHash[e.Hash]; dup {
			continue
		}
		seenHash[e.Hash] = e.Product
		entries = append(entries, e)
	}
	ids := make([]string, 0, len(s.registry))
	for id := range s.registry {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if _, isEnv := s.cfg.Tokens[id]; isEnv {
			continue
		}
		rec := s.registry[id]
		h, err := auth.ParseHash(rec.PublishTokenSHA256)
		if err != nil {
			s.log.Warn("skipping product registry entry with invalid token hash", "product", id)
			continue
		}
		if other, dup := seenHash[h]; dup {
			s.log.Warn("skipping product registry entry that shares a token hash", "product", id, "other_product", other)
			continue
		}
		seenHash[h] = id
		entries = append(entries, auth.Entry{Product: id, Hash: h})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Product < entries[j].Product })
	s.tokenMu.Lock()
	s.tokenEntries = entries
	s.tokenMu.Unlock()
}

// productIDs returns the sorted set of effective product IDs (DIST_TOKENS env
// products plus registry products).
func (s *Service) productIDs() []string {
	s.registryMu.RLock()
	ids := make([]string, 0, len(s.cfg.Tokens)+len(s.registry))
	seen := make(map[string]struct{}, len(s.cfg.Tokens)+len(s.registry))
	for id := range s.cfg.Tokens {
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for id := range s.registry {
		if _, ok := seen[id]; ok {
			continue
		}
		ids = append(ids, id)
	}
	s.registryMu.RUnlock()
	sort.Strings(ids)
	return ids
}

// CreateProduct registers a new product, generates a publish token (returned
// once in plaintext; only its SHA-256 hash is stored), saves its initial
// profile and renders an empty-state landing page.
func (s *Service) CreateProduct(in CreateProductRequest, baseURL string) (CreateProductResult, error) {
	var zero CreateProductResult
	product := in.Product
	if err := manifest.ValidateProductField(product); err != nil {
		return zero, mapValidationError(err)
	}
	if s.HasProduct(product) {
		return zero, apiErr(http.StatusConflict, "product_exists", "product %q already exists", product)
	}
	name := in.Name
	if strings.TrimSpace(name) == "" {
		name = s.defaultProductName(product)
	}
	cleaned, err := profile.ValidateInput(profile.Input{
		Name:        name,
		Tagline:     in.Tagline,
		WebsiteURL:  in.WebsiteURL,
		ReleasesURL: in.ReleasesURL,
	})
	if err != nil {
		return zero, mapValidationError(err)
	}

	unlock := s.locks.Lock(product)
	defer unlock()

	s.registryMu.Lock()
	defer s.registryMu.Unlock()

	if _, isEnv := s.cfg.Tokens[product]; isEnv {
		return zero, apiErr(http.StatusConflict, "product_exists", "product %q already exists", product)
	}
	if _, dup := s.registry[product]; dup {
		return zero, apiErr(http.StatusConflict, "product_exists", "product %q already exists", product)
	}

	token, hashHex, gerr := s.newUniquePublishTokenLocked()
	if gerr != nil {
		return zero, errInternal("generate publish token: %v", gerr)
	}
	now := s.now().UTC().Format(timeFormatRFC3339)
	rec := productRecord{
		SchemaVersion:      productRecordSchemaVersion,
		Product:            product,
		PublishTokenSHA256: hashHex,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	prof := profile.Profile{
		SchemaVersion: profile.SchemaVersion,
		Product:       product,
		Name:          cleaned.Name,
		Tagline:       cleaned.Tagline,
		WebsiteURL:    cleaned.WebsiteURL,
		ReleasesURL:   cleaned.ReleasesURL,
		UpdatedAt:     now,
	}
	if err := s.profiles.Save(prof); err != nil {
		return zero, errInternal("save profile: %v", err)
	}
	if err := s.regenerateLanding(product, baseURL); err != nil {
		s.rollbackCreatedProductFiles(product)
		return zero, err
	}
	if err := s.writeRegistryRecordLocked(rec); err != nil {
		s.rollbackCreatedProductFiles(product)
		return zero, errInternal("save product registry record: %v", err)
	}
	s.registry[product] = rec
	s.rebuildTokenEntriesLocked()
	s.log.Info("product created", "product", product)
	return CreateProductResult{Product: product, Token: token, Profile: prof}, nil
}

// rollbackCreatedProductFiles removes the profile and landing page written for
// a product whose registration failed before the registry record was saved.
func (s *Service) rollbackCreatedProductFiles(product string) {
	if path, err := s.profiles.Path(product); err == nil {
		_ = os.Remove(path)
	}
	if path, err := s.landingFile(product); err == nil {
		_ = os.Remove(path)
	}
}

// RotateToken generates a new publish token for a registry-managed product,
// replaces its stored hash and updatedAt, and returns the new plaintext token
// once. The previous token stops working immediately. Tokens of env-managed
// products cannot be rotated through the API (409 env_managed_product).
func (s *Service) RotateToken(product string) (RotateTokenResult, error) {
	var zero RotateTokenResult
	if err := manifest.ValidateProductField(product); err != nil {
		return zero, mapValidationError(err)
	}
	unlock := s.locks.Lock(product)
	defer unlock()

	s.registryMu.Lock()
	defer s.registryMu.Unlock()

	if _, isEnv := s.cfg.Tokens[product]; isEnv {
		return zero, apiErr(http.StatusConflict, "env_managed_product",
			"product %q is managed by DIST_TOKENS in the service environment; update the environment variable and restart to change its token", product)
	}
	rec, ok := s.registry[product]
	if !ok {
		return zero, apiErr(http.StatusNotFound, "product_not_found", "product %q is not configured", product)
	}
	token, hashHex, gerr := s.newUniquePublishTokenLocked()
	if gerr != nil {
		return zero, errInternal("generate publish token: %v", gerr)
	}
	rec.PublishTokenSHA256 = hashHex
	rec.UpdatedAt = s.now().UTC().Format(timeFormatRFC3339)
	if err := s.writeRegistryRecordLocked(rec); err != nil {
		return zero, errInternal("save product registry record: %v", err)
	}
	s.registry[product] = rec
	s.rebuildTokenEntriesLocked()
	s.log.Info("product token rotated", "product", product)
	return RotateTokenResult{Product: product, Token: token}, nil
}
