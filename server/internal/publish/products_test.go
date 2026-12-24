package publish

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/auth"
	"github.com/dick86114/app-update-platform/server/internal/config"
)

func isLowerHex(s string, n int) bool {
	if len(s) != n {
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

func TestAdminCreateProductAndRegistryAuth(t *testing.T) {
	env := adminEnv(t, func(c *config.Config) {
		c.ProductNames["named"] = "Named Product"
	})
	cookie := env.mustLogin(t)
	fixedNow := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return fixedNow }

	// Invalid product IDs and profile fields are rejected without side effects.
	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{"uppercase id", map[string]any{"product": "BadApp"}, "invalid_product"},
		{"too long id", map[string]any{"product": strings.Repeat("a", 33)}, "invalid_product"},
		{"bad characters", map[string]any{"product": "app.name"}, "invalid_product"},
		{"missing id", map[string]any{"name": "X"}, "invalid_product"},
		{"tagline too long", map[string]any{"product": "badprofile", "tagline": strings.Repeat("t", 161)}, "invalid_tagline"},
		{"invalid website", map[string]any{"product": "badprofile", "websiteURL": "javascript:alert(1)"}, "invalid_website_url"},
		{"invalid releases url", map[string]any{"product": "badprofile", "releasesURL": "ftp://example.com"}, "invalid_releases_url"},
		{"name too long", map[string]any{"product": "badprofile", "name": strings.Repeat("n", 65)}, "invalid_name"},
	} {
		res := env.apiJSON(t, http.MethodPost, "/api/v1/admin/products", tc.body, []*http.Cookie{cookie})
		expectError(t, res.status, res.body, http.StatusBadRequest, tc.want)
		if res.header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", tc.name, res.header.Get("Cache-Control"))
		}
	}
	if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "products", "badprofile.json")); !os.IsNotExist(err) {
		t.Errorf("invalid create request left a registry file: err=%v", err)
	}

	// Create a registry product with a profile. The plaintext token appears
	// exactly once in the response and is never persisted or logged.
	createBody := map[string]any{
		"product":     "newapp",
		"name":        "  New App  ",
		"tagline":     "Brand new app",
		"websiteURL":  "https://example.com/newapp",
		"releasesURL": "https://example.com/newapp/releases",
	}
	res := env.apiJSON(t, http.MethodPost, "/api/v1/admin/products", createBody, []*http.Cookie{cookie})
	if res.status != http.StatusCreated {
		t.Fatalf("create product status=%d body=%s", res.status, res.body)
	}
	if res.header.Get("Cache-Control") != "no-store" {
		t.Errorf("create product Cache-Control = %q", res.header.Get("Cache-Control"))
	}
	var created CreateProductResult
	if err := json.Unmarshal(res.body, &created); err != nil {
		t.Fatalf("decode create response: %v; body=%s", err, res.body)
	}
	if created.Product != "newapp" || !isLowerHex(created.Token, 64) {
		t.Fatalf("create response product=%q token=%q", created.Product, created.Token)
	}
	if created.Profile.Name != "New App" || created.Profile.Tagline != "Brand new app" ||
		created.Profile.WebsiteURL != "https://example.com/newapp" ||
		created.Profile.ReleasesURL != "https://example.com/newapp/releases" ||
		created.Profile.SchemaVersion != 1 || created.Profile.Product != "newapp" ||
		created.Profile.IconURL != "" || created.Profile.UpdatedAt != fixedNow.Format(time.RFC3339) {
		t.Errorf("created profile = %+v", created.Profile)
	}
	token := created.Token
	tokenHash := auth.HashToken(token)

	// Registry file: 0600, atomic JSON, hash only (no plaintext token).
	regPath := filepath.Join(env.cfg.DataDir, "products", "newapp.json")
	info, err := os.Stat(regPath)
	if err != nil {
		t.Fatalf("stat registry file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("registry file mode = %o, want 0600", info.Mode().Perm())
	}
	regData, err := os.ReadFile(regPath)
	if err != nil {
		t.Fatalf("read registry file: %v", err)
	}
	if bytes.Contains(regData, []byte(token)) {
		t.Fatal("registry file contains the plaintext publish token")
	}
	var reg map[string]any
	if err := json.Unmarshal(regData, &reg); err != nil {
		t.Fatalf("registry file is not valid JSON: %v", err)
	}
	if reg["schemaVersion"].(float64) != 1 || reg["product"] != "newapp" ||
		reg["publishTokenSHA256"] != tokenHash ||
		reg["createdAt"] != fixedNow.Format(time.RFC3339) ||
		reg["updatedAt"] != fixedNow.Format(time.RFC3339) {
		t.Errorf("registry record = %v", reg)
	}
	// No stray temporary files remain next to the registry record.
	if entries, err := os.ReadDir(filepath.Join(env.cfg.DataDir, "products")); err != nil || len(entries) != 1 {
		t.Errorf("products dir entries = %v err=%v", entries, err)
	}

	// Initial profile and empty-state landing page.
	profData, err := os.ReadFile(filepath.Join(env.cfg.DataDir, "profiles", "newapp.json"))
	if err != nil {
		t.Fatalf("read created profile: %v", err)
	}
	if bytes.Contains(profData, []byte(token)) || bytes.Contains(profData, []byte(tokenHash)) {
		t.Error("profile file must not contain token or token hash")
	}
	html := env.landingHTML("newapp")
	for _, want := range []string{"New App", "Brand new app", "暂无正式版本"} {
		if !strings.Contains(html, want) {
			t.Errorf("empty landing page missing %q", want)
		}
	}

	// The new token authenticates immediately without a restart, while env
	// tokens keep working alongside registry products.
	if p, ok := env.svc.AuthenticateToken(token); !ok || p != "newapp" {
		t.Fatalf("AuthenticateToken(new token) = %q, %v; want newapp, true", p, ok)
	}
	for _, tc := range []struct{ token, product string }{
		{testTokenMyToken, "mytoken"},
		{testTokenOther, "other"},
	} {
		if p, ok := env.svc.AuthenticateToken(tc.token); !ok || p != tc.product {
			t.Errorf("env token auth after create = %q, %v; want %s", p, ok, tc.product)
		}
	}

	// The new product's publish API, admin releases/profile/storage/retention
	// endpoints all work.
	data := []byte("newapp installer payload")
	m := testManifest{
		Product: "newapp", Platform: "mac", Channel: "stable", Version: "1.0.0",
		Notes:  "first release",
		Assets: []testAsset{assetFor("arm64", "NewApp-1.0.0.dmg", data)},
	}
	if status, _, body := publishFiles(t, env, token, m, data); status != http.StatusCreated {
		t.Fatalf("publish with registry token status=%d body=%s", status, body)
	}
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/newapp/releases", nil, []*http.Cookie{cookie})
	if res.status != 200 || !strings.Contains(string(res.body), `"version":"1.0.0"`) {
		t.Errorf("newapp releases status=%d body=%s", res.status, res.body)
	}
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/newapp/storage", nil, []*http.Cookie{cookie})
	if res.status != 200 || !strings.Contains(string(res.body), `"product":"newapp"`) {
		t.Errorf("newapp storage status=%d body=%s", res.status, res.body)
	}
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/newapp/retention", nil, []*http.Cookie{cookie})
	if res.status != 200 || !strings.Contains(string(res.body), `"keepVersions":5`) {
		t.Errorf("newapp retention status=%d body=%s", res.status, res.body)
	}
	if html := env.landingHTML("newapp"); !strings.Contains(html, "v1.0.0") {
		t.Error("newapp landing page missing published version")
	}

	// GET /api/v1/admin/products lists env and registry products with source
	// metadata and never exposes any token hash.
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("list products status=%d body=%s", res.status, res.body)
	}
	if res.header.Get("Cache-Control") != "no-store" {
		t.Errorf("list products Cache-Control = %q", res.header.Get("Cache-Control"))
	}
	if strings.Contains(string(res.body), tokenHash) || bytes.Contains(res.body, []byte(token)) {
		t.Error("products list leaked a token or token hash")
	}
	var list productsResponse
	if err := json.Unmarshal(res.body, &list); err != nil {
		t.Fatalf("decode products: %v", err)
	}
	if len(list.Products) != 3 || list.Products[0].Product != "mytoken" || list.Products[1].Product != "newapp" || list.Products[2].Product != "other" {
		t.Fatalf("products order = %+v", list.Products)
	}
	if list.Products[0].Source != "env" || list.Products[0].CanRotateToken || list.Products[0].CreatedAt != "" || list.Products[0].UpdatedAt != "" {
		t.Errorf("env product summary = %+v", list.Products[0])
	}
	newSummary := list.Products[1]
	if newSummary.Source != "registry" || !newSummary.CanRotateToken ||
		newSummary.CreatedAt != fixedNow.Format(time.RFC3339) || newSummary.UpdatedAt != fixedNow.Format(time.RFC3339) ||
		newSummary.ReleaseCount != 1 || newSummary.Profile.Name != "New App" {
		t.Errorf("registry product summary = %+v", newSummary)
	}
	if list.Products[2].Source != "env" || list.Products[2].CanRotateToken {
		t.Errorf("other env summary = %+v", list.Products[2])
	}

	// Duplicate IDs (registry or env) return 409 product_exists.
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products", createBody, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusConflict, "product_exists")
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products", map[string]any{"product": "mytoken", "name": "X"}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusConflict, "product_exists")
	if p, ok := env.svc.AuthenticateToken(token); !ok || p != "newapp" {
		t.Errorf("original token changed after duplicate attempts")
	}

	// Default name: product ID when no DIST_PRODUCT_NAMES entry, configured
	// product name when present; whitespace-only name also falls back.
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products", map[string]any{"product": "minimal", "name": "   "}, []*http.Cookie{cookie})
	if res.status != http.StatusCreated {
		t.Fatalf("create minimal status=%d body=%s", res.status, res.body)
	}
	var minimal CreateProductResult
	_ = json.Unmarshal(res.body, &minimal)
	if minimal.Profile.Name != "minimal" || !isLowerHex(minimal.Token, 64) {
		t.Errorf("minimal product = %+v", minimal)
	}
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products", map[string]any{"product": "named"}, []*http.Cookie{cookie})
	if res.status != http.StatusCreated {
		t.Fatalf("create named status=%d body=%s", res.status, res.body)
	}
	var named CreateProductResult
	_ = json.Unmarshal(res.body, &named)
	if named.Profile.Name != "Named Product" {
		t.Errorf("named product profile = %+v", named.Profile)
	}

	// Tokens can also be rotated for a freshly created product and persist.
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/newapp/token/rotate", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("rotate app token status=%d body=%s", res.status, res.body)
	}
	var rotated RotateTokenResult
	_ = json.Unmarshal(res.body, &rotated)
	if rotated.Product != "newapp" || !isLowerHex(rotated.Token, 64) || rotated.Token == token {
		t.Errorf("rotate response = %+v", rotated)
	}

	// No plaintext tokens or hashes ever appear in logs.
	logs := env.logs.String()
	for _, secret := range []string{token, rotated.Token, auth.HashToken(rotated.Token), tokenHash, minimal.Token, named.Token} {
		if secret != "" && strings.Contains(logs, secret) {
			t.Errorf("logs contain a publish token or hash")
		}
	}
}

func TestAdminRotateProductToken(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)
	createdAt := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return createdAt }

	res := env.apiJSON(t, http.MethodPost, "/api/v1/admin/products", map[string]any{"product": "rotateapp", "name": "Rotate App"}, []*http.Cookie{cookie})
	if res.status != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", res.status, res.body)
	}
	var created CreateProductResult
	_ = json.Unmarshal(res.body, &created)
	token1 := created.Token
	if p, ok := env.svc.AuthenticateToken(token1); !ok || p != "rotateapp" {
		t.Fatalf("initial token auth = %q, %v", p, ok)
	}

	rotatedAt := createdAt.Add(2 * time.Hour)
	env.svc.now = func() time.Time { return rotatedAt }
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/rotateapp/token/rotate", nil, []*http.Cookie{cookie})
	if res.status != http.StatusOK {
		t.Fatalf("rotate status=%d body=%s", res.status, res.body)
	}
	if res.header.Get("Cache-Control") != "no-store" {
		t.Errorf("rotate Cache-Control = %q", res.header.Get("Cache-Control"))
	}
	var rotated RotateTokenResult
	if err := json.Unmarshal(res.body, &rotated); err != nil {
		t.Fatalf("decode rotate: %v", err)
	}
	token2 := rotated.Token
	if rotated.Product != "rotateapp" || token2 == token1 || !isLowerHex(token2, 64) {
		t.Fatalf("rotated response = %+v", rotated)
	}
	if strings.Contains(string(res.body), auth.HashToken(token2)) || strings.Contains(string(res.body), token1) {
		t.Error("rotate response leaked old token or hash")
	}

	// Old token is invalid immediately; new token works immediately.
	if p, ok := env.svc.AuthenticateToken(token1); ok {
		t.Errorf("old token still authenticates as %q", p)
	}
	if p, ok := env.svc.AuthenticateToken(token2); !ok || p != "rotateapp" {
		t.Fatalf("new token auth = %q, %v; want rotateapp, true", p, ok)
	}
	data := []byte("rotate app payload")
	m := testManifest{
		Product: "rotateapp", Platform: "mac", Channel: "stable", Version: "1.0.0",
		Notes: "release", Assets: []testAsset{assetFor("arm64", "RotateApp-1.0.0.dmg", data)},
	}
	if status, _, body := publishFiles(t, env, token1, m, data); status != http.StatusUnauthorized {
		t.Errorf("publish with old token status=%d body=%s", status, body)
	}
	if status, _, body := publishFiles(t, env, token2, m, data); status != http.StatusCreated {
		t.Fatalf("publish with rotated token status=%d body=%s", status, body)
	}

	// Registry record updated: hash replaced, createdAt preserved, updatedAt bumped.
	regData, err := os.ReadFile(filepath.Join(env.cfg.DataDir, "products", "rotateapp.json"))
	if err != nil {
		t.Fatalf("read registry record: %v", err)
	}
	if bytes.Contains(regData, []byte(token1)) || bytes.Contains(regData, []byte(token2)) {
		t.Error("registry file contains a plaintext token")
	}
	var reg map[string]any
	_ = json.Unmarshal(regData, &reg)
	if reg["publishTokenSHA256"] != auth.HashToken(token2) || reg["publishTokenSHA256"] == auth.HashToken(token1) {
		t.Errorf("rotated hash in registry = %v", reg["publishTokenSHA256"])
	}
	if reg["createdAt"] != createdAt.Format(time.RFC3339) || reg["updatedAt"] != rotatedAt.Format(time.RFC3339) {
		t.Errorf("rotation timestamps = created=%v updated=%v", reg["createdAt"], reg["updatedAt"])
	}

	// Env-managed products cannot be rotated through the API.
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/token/rotate", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusConflict, "env_managed_product")
	if !strings.Contains(string(res.body), "DIST_TOKENS") {
		t.Errorf("env_managed_product message should mention DIST_TOKENS: %s", res.body)
	}
	if p, ok := env.svc.AuthenticateToken(testTokenMyToken); !ok || p != "mytoken" {
		t.Errorf("env token affected by rejected rotate: %q, %v", p, ok)
	}
	if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "products", "mytoken.json")); !os.IsNotExist(err) {
		t.Errorf("rotate env product created a registry file: err=%v", err)
	}

	// Unknown and invalid products.
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/nope/token/rotate", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "product_not_found")
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/Bad/token/rotate", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_product")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/rotateapp/token/rotate", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
	if allow := res.header.Get("Allow"); allow != "POST" {
		t.Errorf("rotate Allow = %q", allow)
	}

	// New token persists in a restarted service instance using the same data dir.
	cfg := env.cfg
	cfg.AdminStaticDir = filepath.Join(t.TempDir(), "admin-dist")
	logs := &syncBuffer{}
	logger := newTestLogger(logs)
	svc2, err := NewService(cfg, logger)
	if err != nil {
		t.Fatalf("NewService restart: %v", err)
	}
	if !svc2.HasProduct("rotateapp") {
		t.Error("registry product missing after restart")
	}
	if p, ok := svc2.AuthenticateToken(token2); !ok || p != "rotateapp" {
		t.Errorf("rotated token after restart = %q, %v", p, ok)
	}
	if _, ok := svc2.AuthenticateToken(token1); ok {
		t.Error("old token authenticates after restart")
	}

	logsText := env.logs.String()
	for _, secret := range []string{token1, token2, auth.HashToken(token1), auth.HashToken(token2)} {
		if strings.Contains(logsText, secret) {
			t.Error("logs contain a publish token or hash")
		}
	}
}

func TestProductRegistryConflictSkippedOnLoad(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)
	res := env.apiJSON(t, http.MethodPost, "/api/v1/admin/products", map[string]any{"product": "reala", "name": "Real A"}, []*http.Cookie{cookie})
	if res.status != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", res.status, res.body)
	}
	var created CreateProductResult
	_ = json.Unmarshal(res.body, &created)

	// Seed corrupt, conflicting and symlinked registry records on disk.
	productsDir := filepath.Join(env.cfg.DataDir, "products")
	if err := os.WriteFile(filepath.Join(productsDir, "corrupt.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Shares mytoken's env token hash: must be ignored so auth stays unambiguous.
	dupEnv := map[string]any{
		"schemaVersion": 1, "product": "dupenv",
		"publishTokenSHA256": auth.HashToken(testTokenMyToken),
		"createdAt":          "2026-12-24T00:00:00Z", "updatedAt": "2026-12-24T00:00:00Z",
	}
	dupEnvData, _ := json.Marshal(dupEnv)
	if err := os.WriteFile(filepath.Join(productsDir, "dupenv.json"), dupEnvData, 0o600); err != nil {
		t.Fatal(err)
	}
	// Shares the registry product's hash: must be ignored too.
	dupReg := map[string]any{
		"schemaVersion": 1, "product": "zduprega",
		"publishTokenSHA256": auth.HashToken(created.Token),
		"createdAt":          "2026-12-24T00:00:00Z", "updatedAt": "2026-12-24T00:00:00Z",
	}
	dupRegData, _ := json.Marshal(dupReg)
	if err := os.WriteFile(filepath.Join(productsDir, "zduprega.json"), dupRegData, 0o600); err != nil {
		t.Fatal(err)
	}
	// Symlinked record must be ignored (not followed).
	outside := filepath.Join(t.TempDir(), "outside.json")
	validOutside := map[string]any{
		"schemaVersion": 1, "product": "linked",
		"publishTokenSHA256": auth.HashToken("linked-token"),
		"createdAt":          "2026-12-24T00:00:00Z", "updatedAt": "2026-12-24T00:00:00Z",
	}
	outData, _ := json.Marshal(validOutside)
	if err := os.WriteFile(outside, outData, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(productsDir, "linked.json")); err != nil {
		t.Fatal(err)
	}

	logs := &syncBuffer{}
	logger := newTestLogger(logs)
	svc, err := NewService(env.cfg, logger)
	if err != nil {
		t.Fatalf("NewService with conflicting registry: %v", err)
	}
	if svc.HasProduct("dupenv") || svc.HasProduct("zduprega") || svc.HasProduct("corrupt") || svc.HasProduct("linked") {
		t.Error("conflicting/invalid registry records must be skipped")
	}
	if !svc.HasProduct("reala") || !svc.HasProduct("mytoken") {
		t.Error("valid registry and env products must remain available")
	}
	if p, ok := svc.AuthenticateToken(testTokenMyToken); !ok || p != "mytoken" {
		t.Errorf("env token auth after conflict = %q, %v; want mytoken", p, ok)
	}
	if p, ok := svc.AuthenticateToken(created.Token); !ok || p != "reala" {
		t.Errorf("registry token auth after conflict = %q, %v; want reala", p, ok)
	}
	if p, ok := svc.AuthenticateToken("linked-token"); ok {
		t.Errorf("symlinked registry record authenticated as %q", p)
	}
	list, err := svc.ListProducts()
	if err != nil {
		t.Fatalf("ListProducts: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("products = %+v, want mytoken, other, reala", list)
	}
	logText := logs.String()
	for _, want := range []string{"ignoring invalid product registry file", "shares a token hash", "symbolic link in product registry"} {
		if !strings.Contains(logText, want) {
			t.Errorf("registry load logs missing %q:\n%s", want, logText)
		}
	}
	// The symlinked target file was never modified.
	after, err := os.ReadFile(outside)
	if err != nil || !bytes.Equal(after, outData) {
		t.Errorf("symlinked registry target was modified: err=%v", err)
	}
}

func newTestLogger(logs *syncBuffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func TestTokenHashUniquenessChecks(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)
	res := env.apiJSON(t, http.MethodPost, "/api/v1/admin/products", map[string]any{"product": "uniqueapp", "name": "Unique"}, []*http.Cookie{cookie})
	if res.status != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", res.status, res.body)
	}
	var created CreateProductResult
	_ = json.Unmarshal(res.body, &created)

	env.svc.registryMu.RLock()
	defer env.svc.registryMu.RUnlock()
	regHash, err := auth.ParseHash(auth.HashToken(created.Token))
	if err != nil {
		t.Fatal(err)
	}
	if !env.svc.tokenHashInUseLocked(regHash) {
		t.Error("registry token hash not reported as in use")
	}
	envHash := env.svc.envEntries[0].Hash
	if !env.svc.tokenHashInUseLocked(envHash) {
		t.Error("env token hash not reported as in use")
	}
	// A fresh candidate is always outside the set of in-use hashes.
	for i := 0; i < 5; i++ {
		_, hexHash, gerr := env.svc.newUniquePublishTokenLocked()
		if gerr != nil {
			t.Fatalf("newUniquePublishTokenLocked: %v", gerr)
		}
		h, perr := auth.ParseHash(hexHash)
		if perr != nil {
			t.Fatalf("parse generated hash: %v", perr)
		}
		if env.svc.tokenHashInUseLocked(h) {
			t.Errorf("generated token hash collides with an existing hash")
		}
	}
}
