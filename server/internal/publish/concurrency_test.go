package publish

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"sync"
	"testing"
	"time"
)

// postPublishConcurrent is a goroutine-safe publish helper (no testing.T calls).
func postPublishConcurrent(serverURL, token string, manifestJSON []byte, field, filename string, data []byte) (int, []byte, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormField("manifest")
	if err != nil {
		return 0, nil, err
	}
	if _, err := fw.Write(manifestJSON); err != nil {
		return 0, nil, err
	}
	afw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		return 0, nil, err
	}
	if _, err := afw.Write(data); err != nil {
		return 0, nil, err
	}
	if err := mw.Close(); err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequest(http.MethodPost, serverURL+"/api/v1/publish", &buf)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, body, nil
}

func TestConcurrentSameVersionPublishes(t *testing.T) {
	env := newTestEnv(t, nil)
	env.svc.now = func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) }
	data := []byte("concurrent same version payload")
	m := macManifest("1.0.0", assetFor("arm64", "App-1.0.0.dmg", data))
	manifestJSON, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}

	const n = 8
	type result struct {
		status int
		body   []byte
	}
	results := make(chan result, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			status, body, err := postPublishConcurrent(env.server.URL, testTokenMyToken, manifestJSON, "asset-0", "App-1.0.0.dmg", data)
			if err != nil {
				results <- result{status: -1, body: []byte(err.Error())}
				return
			}
			results <- result{status: status, body: body}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	created, idempotent := 0, 0
	for r := range results {
		switch r.status {
		case http.StatusCreated:
			created++
		case http.StatusOK:
			idempotent++
		default:
			t.Errorf("unexpected concurrent publish status %d body=%s", r.status, r.body)
		}
	}
	if created != 1 || idempotent != n-1 {
		t.Errorf("created=%d idempotent=%d, want 1/%d", created, idempotent, n-1)
	}

	latest := env.latest("mytoken", "mac", "stable")
	if latest.Version != "1.0.0" || latest.Assets[0].SHA256 != sha256Hex(data) {
		t.Errorf("latest after concurrent publishes = %+v", latest)
	}
	if got := env.readFile("files", "mytoken", "mac", "1.0.0", "App-1.0.0.dmg"); !bytes.Equal(got, data) {
		t.Error("asset content corrupt after concurrent publishes")
	}
	if html := env.landingHTML("mytoken"); !bytes.Contains([]byte(html), []byte("v1.0.0")) {
		t.Error("landing page missing version after concurrent publishes")
	}
	env.assertTmpEmpty()
	env.assertNoTokenInLogs(testTokenMyToken)
}

func TestConcurrentDifferentVersions(t *testing.T) {
	env := newTestEnv(t, nil)
	env.svc.now = func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) }
	// Disable automatic retention cleanup so all 10 versions remain on disk
	// for the concurrency assertions below.
	keep := 100
	auto := false
	if _, err := env.svc.SaveRetention("mytoken", RetentionInput{KeepVersions: &keep, AutoCleanup: &auto}); err != nil {
		t.Fatalf("disable auto cleanup: %v", err)
	}

	const n = 10
	payloads := make(map[string][]byte, n)
	type job struct {
		version  string
		manifest []byte
		filename string
		data     []byte
	}
	jobs := make([]job, 0, n)
	for i := 0; i < n; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		data := []byte(fmt.Sprintf("concurrent version %d payload", i))
		payloads[version] = data
		filename := fmt.Sprintf("App-%s.dmg", version)
		m := macManifest(version, assetFor("arm64", filename, data))
		manifestJSON, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, job{version: version, manifest: manifestJSON, filename: filename, data: data})
	}

	var wg sync.WaitGroup
	errs := make(chan string, n)
	start := make(chan struct{})
	for _, j := range jobs {
		wg.Add(1)
		go func(j job) {
			defer wg.Done()
			<-start
			status, body, err := postPublishConcurrent(env.server.URL, testTokenMyToken, j.manifest, "asset-0", j.filename, j.data)
			if err != nil {
				errs <- fmt.Sprintf("%s: %v", j.version, err)
				return
			}
			if status != http.StatusCreated {
				errs <- fmt.Sprintf("%s: status %d body=%s", j.version, status, body)
			}
		}(j)
	}
	close(start)
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}

	// latest.json must be valid JSON and point at one of the published versions.
	latest := env.latest("mytoken", "mac", "stable")
	data, ok := payloads[latest.Version]
	if !ok {
		t.Fatalf("latest version %q is not one of the published versions", latest.Version)
	}
	if len(latest.Assets) != 1 || latest.Assets[0].SHA256 != sha256Hex(data) || latest.Assets[0].Size != int64(len(data)) {
		t.Errorf("latest assets inconsistent: %+v", latest.Assets)
	}
	if got := env.readFile("files", "mytoken", "mac", latest.Version, latest.Assets[0].Filename); !bytes.Equal(got, data) {
		t.Error("latest asset file content mismatch")
	}
	// Every version manifest and file must exist and parse.
	for version, payload := range payloads {
		vm := env.versionManifest("mytoken", "mac", "stable", version)
		if vm.Version != version || vm.Assets[0].SHA256 != sha256Hex(payload) {
			t.Errorf("version %s manifest inconsistent: %+v", version, vm)
		}
		if got := env.readFile("files", "mytoken", "mac", version, vm.Assets[0].Filename); !bytes.Equal(got, payload) {
			t.Errorf("version %s file mismatch", version)
		}
	}
	html := env.landingHTML("mytoken")
	if !bytes.Contains([]byte(html), []byte("v"+latest.Version)) {
		t.Errorf("landing missing latest version %s", latest.Version)
	}
	// History lists all other versions (n-1 <= maxHistoryEntries).
	for version := range payloads {
		if version == latest.Version {
			continue
		}
		if !bytes.Contains([]byte(html), []byte("v"+version)) {
			t.Errorf("landing history missing version %s", version)
		}
	}
	env.assertTmpEmpty()
}

func TestConcurrentDifferentProducts(t *testing.T) {
	env := newTestEnv(t, nil)
	env.svc.now = func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) }

	myData := []byte("mytoken concurrent payload")
	myM := macManifest("2.0.0", assetFor("arm64", "MyToken-2.0.0.dmg", myData))
	myJSON, _ := json.Marshal(myM)

	otherData := []byte("other concurrent payload")
	otherM := testManifest{
		Product: "other", Platform: "android", Channel: "stable", Version: "3.0.0",
		VersionCode: int64Ptr(300), Notes: "other notes",
		Assets: []testAsset{assetFor("universal", "Other-3.0.0.apk", otherData)},
	}
	otherJSON, _ := json.Marshal(otherM)

	var wg sync.WaitGroup
	type outcome struct {
		name   string
		status int
		body   []byte
		err    error
	}
	outcomes := make(chan outcome, 2)
	start := make(chan struct{})
	for _, item := range []struct {
		name     string
		token    string
		manifest []byte
		filename string
		data     []byte
	}{
		{"mytoken", testTokenMyToken, myJSON, "MyToken-2.0.0.dmg", myData},
		{"other", testTokenOther, otherJSON, "Other-3.0.0.apk", otherData},
	} {
		wg.Add(1)
		go func(item struct {
			name     string
			token    string
			manifest []byte
			filename string
			data     []byte
		}) {
			defer wg.Done()
			<-start
			status, body, err := postPublishConcurrent(env.server.URL, item.token, item.manifest, "asset-0", item.filename, item.data)
			outcomes <- outcome{name: item.name, status: status, body: body, err: err}
		}(item)
	}
	close(start)
	wg.Wait()
	close(outcomes)
	for o := range outcomes {
		if o.err != nil || o.status != http.StatusCreated {
			t.Errorf("%s publish: status=%d err=%v body=%s", o.name, o.status, o.err, o.body)
		}
	}

	if got := env.latest("mytoken", "mac", "stable"); got.Version != "2.0.0" {
		t.Errorf("mytoken latest = %+v", got)
	}
	if got := env.latest("other", "android", "stable"); got.Version != "3.0.0" || got.VersionCode != 300 {
		t.Errorf("other latest = %+v", got)
	}
	if html := env.landingHTML("mytoken"); !bytes.Contains([]byte(html), []byte("MyToken")) {
		t.Error("mytoken landing missing display name")
	}
	if html := env.landingHTML("other"); !bytes.Contains([]byte(html), []byte("Other App")) || !bytes.Contains([]byte(html), []byte("data:image/png;base64,")) {
		t.Error("other landing missing display name or Android QR")
	}
	env.assertTmpEmpty()
}
