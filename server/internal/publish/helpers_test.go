package publish

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/dick86114/app-update-platform/server/internal/auth"
	"github.com/dick86114/app-update-platform/server/internal/config"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

const (
	testTokenMyToken = "test-token-mytoken-0123456789abcdef"
	testTokenOther   = "test-token-other-fedcba9876543210"
	testBaseURL      = "https://download.example.com"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type testEnv struct {
	t       *testing.T
	cfg     config.Config
	svc     *Service
	handler *Handler
	server  *httptest.Server
	logs    *syncBuffer
}

func newTestEnv(t *testing.T, mutate func(*config.Config)) *testEnv {
	t.Helper()
	cfg := config.Config{
		ListenAddr: "127.0.0.1:0",
		DataDir:    t.TempDir(),
		BaseURL:    testBaseURL,
		Tokens: map[string]string{
			"mytoken": auth.HashToken(testTokenMyToken),
			"other":   auth.HashToken(testTokenOther),
		},
		ProductNames: map[string]string{"mytoken": "MyToken", "other": "Other App"},
		ServeStatic:  true,
	}
	if mutate != nil {
		mutate(&cfg)
	}
	logs := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	svc, err := NewService(cfg, logger)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	h := NewHandler(svc, logger)
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return &testEnv{t: t, cfg: svc.Config(), svc: svc, handler: h, server: ts, logs: logs}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func int64Ptr(v int64) *int64 { return &v }
func strPtr(v string) *string { return &v }

type testAsset struct {
	Arch     string `json:"arch,omitempty"`
	Filename string `json:"filename"`
	SHA256   string `json:"sha256"`
	Size     *int64 `json:"size,omitempty"`
}

type testManifest struct {
	Product             string      `json:"product"`
	Platform            string      `json:"platform"`
	Channel             string      `json:"channel,omitempty"`
	Version             string      `json:"version"`
	VersionCode         *int64      `json:"versionCode,omitempty"`
	Notes               string      `json:"notes"`
	Mandatory           bool        `json:"mandatory,omitempty"`
	MinSupportedVersion *string     `json:"minSupportedVersion,omitempty"`
	ReleasePageURL      string      `json:"releasePageURL,omitempty"`
	Assets              []testAsset `json:"assets"`
	AllowReplace        bool        `json:"allowReplace,omitempty"`
	Historical          bool        `json:"historical,omitempty"`
}

func assetFor(arch, filename string, data []byte) testAsset {
	return testAsset{Arch: arch, Filename: filename, SHA256: sha256Hex(data), Size: int64Ptr(int64(len(data)))}
}

func macManifest(version string, assets ...testAsset) testManifest {
	return testManifest{
		Product:  "mytoken",
		Platform: "mac",
		Channel:  "stable",
		Version:  version,
		Notes:    "release notes " + version,
		Assets:   assets,
	}
}

func androidManifest(version string, code int64, filename string, data []byte) testManifest {
	return testManifest{
		Product:     "mytoken",
		Platform:    "android",
		Channel:     "stable",
		Version:     version,
		VersionCode: int64Ptr(code),
		Notes:       "android notes " + version,
		Assets:      []testAsset{assetFor("universal", filename, data)},
	}
}

type testFilePart struct {
	field    string
	filename string
	data     []byte
}

type multipartOpts struct {
	token             string
	authHeader        string // non-empty overrides; "-" omits Authorization
	manifest          any    // testManifest, string or []byte
	files             []testFilePart
	extraParts        []testFilePart
	fields            map[string]string
	assetsFirst       bool
	omitManifest      bool
	duplicateManifest bool
	contentType       string
	rawBody           []byte
	headers           map[string]string
}

func sendPublish(t *testing.T, env *testEnv, opts multipartOpts) (int, http.Header, []byte) {
	t.Helper()
	var body io.Reader
	contentType := opts.contentType
	if opts.rawBody != nil {
		body = bytes.NewReader(opts.rawBody)
	} else {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		writeManifest := func() {
			if opts.omitManifest {
				return
			}
			var data []byte
			switch v := opts.manifest.(type) {
			case string:
				data = []byte(v)
			case []byte:
				data = v
			default:
				var err error
				data, err = json.Marshal(v)
				if err != nil {
					t.Fatalf("marshal manifest: %v", err)
				}
			}
			fw, err := mw.CreateFormField("manifest")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fw.Write(data); err != nil {
				t.Fatal(err)
			}
			if opts.duplicateManifest {
				fw2, err := mw.CreateFormField("manifest")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := fw2.Write(data); err != nil {
					t.Fatal(err)
				}
			}
		}
		writeFiles := func() {
			for _, f := range opts.files {
				field := f.field
				if field == "" {
					field = "asset-0"
				}
				fw, err := mw.CreateFormFile(field, f.filename)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := fw.Write(f.data); err != nil {
					t.Fatal(err)
				}
			}
			for _, f := range opts.extraParts {
				field := f.field
				if field == "" {
					field = "extra"
				}
				fw, err := mw.CreateFormFile(field, f.filename)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := fw.Write(f.data); err != nil {
					t.Fatal(err)
				}
			}
		}
		if opts.assetsFirst {
			writeFiles()
			writeManifest()
		} else {
			writeManifest()
			writeFiles()
		}
		for k, v := range opts.fields {
			fw, err := mw.CreateFormField(k)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fw.Write([]byte(v)); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		body = &buf
		if contentType == "" {
			contentType = mw.FormDataContentType()
		}
	}
	req, err := http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/publish", body)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	switch {
	case opts.authHeader == "-":
		// no Authorization header
	case opts.authHeader != "":
		req.Header.Set("Authorization", opts.authHeader)
	case opts.token != "":
		req.Header.Set("Authorization", "Bearer "+opts.token)
	}
	for k, v := range opts.headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("publish request: %v", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, data
}

// publishFiles publishes manifest m with datas aligned to m.Assets.
func publishFiles(t *testing.T, env *testEnv, token string, m testManifest, datas ...[]byte) (int, http.Header, []byte) {
	t.Helper()
	files := make([]testFilePart, len(datas))
	for i, d := range datas {
		name := ""
		if i < len(m.Assets) {
			name = m.Assets[i].Filename
		}
		files[i] = testFilePart{field: fmt.Sprintf("asset-%d", i), filename: name, data: d}
	}
	return sendPublish(t, env, multipartOpts{token: token, manifest: m, files: files})
}

func decodePublishResponse(t *testing.T, body []byte) publishResponse {
	t.Helper()
	var r publishResponse
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatalf("decode publish response %q: %v", body, err)
	}
	return r
}

func decodeError(t *testing.T, body []byte) errorResponse {
	t.Helper()
	var e errorResponse
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatalf("decode error response %q: %v", body, err)
	}
	return e
}

func expectError(t *testing.T, status int, body []byte, wantStatus int, wantCode string) {
	t.Helper()
	if status != wantStatus {
		t.Fatalf("status = %d, want %d; body=%s", status, wantStatus, body)
	}
	e := decodeError(t, body)
	if e.Error != wantCode {
		t.Fatalf("error code = %q, want %q; body=%s", e.Error, wantCode, body)
	}
	if e.Message == "" {
		t.Errorf("error message is empty")
	}
}

func (e *testEnv) readFile(rel ...string) []byte {
	e.t.Helper()
	p := filepath.Join(append([]string{e.cfg.DataDir}, rel...)...)
	data, err := os.ReadFile(p)
	if err != nil {
		e.t.Fatalf("read %s: %v", p, err)
	}
	return data
}

func (e *testEnv) readManifest(rel ...string) manifest.Manifest {
	e.t.Helper()
	data := e.readFile(rel...)
	m, err := manifest.ParseManifest(data)
	if err != nil {
		e.t.Fatalf("parse manifest %v: %v\n%s", rel, err, data)
	}
	return m
}

func (e *testEnv) latest(product, platform, channel string) manifest.Manifest {
	e.t.Helper()
	return e.readManifest("manifests", product, platform, channel, "latest.json")
}

func (e *testEnv) versionManifest(product, platform, channel, version string) manifest.Manifest {
	e.t.Helper()
	return e.readManifest("manifests", product, platform, channel, "versions", version+".json")
}

func (e *testEnv) landingHTML(product string) string {
	e.t.Helper()
	return string(e.readFile("public", "p", product, "index.html"))
}

func (e *testEnv) get(pathOrURL string) (int, http.Header, []byte) {
	e.t.Helper()
	target := pathOrURL
	if strings.HasPrefix(pathOrURL, "/") {
		target = e.server.URL + pathOrURL
	}
	resp, err := http.Get(target)
	if err != nil {
		e.t.Fatalf("GET %s: %v", target, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, data
}

func (e *testEnv) tmpEntries() []os.DirEntry {
	e.t.Helper()
	entries, err := os.ReadDir(filepath.Join(e.cfg.DataDir, "tmp"))
	if err != nil {
		e.t.Fatalf("read tmp dir: %v", err)
	}
	return entries
}

func (e *testEnv) assertTmpEmpty() {
	e.t.Helper()
	if entries := e.tmpEntries(); len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, en := range entries {
			names = append(names, en.Name())
		}
		e.t.Errorf("tmp dir not empty: %v", names)
	}
}

// assertNoArtifacts checks that no files exist under files/, manifests/ or
// public/p/ (used after failed publishes to prove cleanup).
func (e *testEnv) assertNoArtifacts() {
	e.t.Helper()
	for _, sub := range []string{"files", "manifests", filepath.Join("public", "p")} {
		root := filepath.Join(e.cfg.DataDir, sub)
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				e.t.Errorf("unexpected artifact after failed request: %s", p)
			}
			return nil
		})
		if err != nil {
			e.t.Fatalf("walk %s: %v", root, err)
		}
	}
	e.assertTmpEmpty()
}

func (e *testEnv) assertNoTokenInLogs(tokens ...string) {
	e.t.Helper()
	logs := e.logs.String()
	for _, tok := range tokens {
		if tok != "" && strings.Contains(logs, tok) {
			e.t.Errorf("logs contain token value")
		}
	}
}

func urlPath(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse URL %q: %v", raw, err)
	}
	return u.Path
}

// extractQRDataURI finds the embedded QR data URI in landing HTML.
func extractQRDataURI(t *testing.T, htmlBody string) string {
	t.Helper()
	const prefix = "data:image/png;base64,"
	idx := strings.Index(htmlBody, prefix)
	if idx < 0 {
		t.Fatalf("landing HTML has no QR data URI")
	}
	rest := htmlBody[idx:]
	end := strings.IndexAny(rest, `"'`)
	if end < 0 {
		t.Fatalf("unterminated QR data URI")
	}
	return rest[:end]
}
