package publish

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/auth"
	"github.com/dick86114/app-update-platform/server/internal/config"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

func setRetention(t *testing.T, env *testEnv, keepVersions int, keepDays int, autoCleanup bool) RetentionSettings {
	t.Helper()
	settings, err := env.svc.SaveRetention("mytoken", RetentionInput{
		KeepVersions: &keepVersions,
		KeepDays:     &keepDays,
		AutoCleanup:  &autoCleanup,
	})
	if err != nil {
		t.Fatalf("SaveRetention: %v", err)
	}
	return settings
}

func publishAt(t *testing.T, env *testEnv, m testManifest, data []byte, now time.Time) {
	t.Helper()
	env.svc.now = func() time.Time { return now }
	if status, _, body := publishFiles(t, env, testTokenMyToken, m, data); status != http.StatusCreated {
		t.Fatalf("publish %s %s/%s status=%d body=%s", m.Version, m.Platform, m.Channel, status, body)
	}
}

func TestRetentionSettingsAPI(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)
	fixedNow := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return fixedNow }

	// Defaults when no settings file exists.
	res := env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/retention", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("GET retention status=%d body=%s", res.status, res.body)
	}
	if res.header.Get("Cache-Control") != "no-store" {
		t.Errorf("GET retention Cache-Control = %q", res.header.Get("Cache-Control"))
	}
	var settings RetentionSettings
	if err := json.Unmarshal(res.body, &settings); err != nil {
		t.Fatalf("decode retention: %v", err)
	}
	if settings.SchemaVersion != 1 || settings.Product != "mytoken" || settings.KeepVersions != 5 ||
		settings.KeepDays != 0 || !settings.AutoCleanup {
		t.Errorf("default retention = %+v", settings)
	}

	// PUT saves all fields atomically and returns the stored settings.
	res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/retention", map[string]any{
		"keepVersions": 3, "keepDays": 30, "autoCleanup": false,
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PUT retention status=%d body=%s", res.status, res.body)
	}
	if res.header.Get("Cache-Control") != "no-store" {
		t.Errorf("PUT retention Cache-Control = %q", res.header.Get("Cache-Control"))
	}
	if err := json.Unmarshal(res.body, &settings); err != nil {
		t.Fatalf("decode PUT retention: %v", err)
	}
	if settings.KeepVersions != 3 || settings.KeepDays != 30 || settings.AutoCleanup ||
		settings.UpdatedAt != fixedNow.Format(time.RFC3339) {
		t.Errorf("saved retention = %+v", settings)
	}
	settingsPath := filepath.Join(env.cfg.DataDir, "settings", "mytoken.json")
	info, err := os.Stat(settingsPath)
	if err != nil {
		t.Fatalf("stat settings file: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("settings file mode = %o, want 0644", info.Mode().Perm())
	}
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatalf("settings file is not JSON: %v", err)
	}
	if stored["schemaVersion"].(float64) != 1 || stored["product"] != "mytoken" ||
		stored["keepVersions"].(float64) != 3 || stored["keepDays"].(float64) != 30 ||
		stored["autoCleanup"] != false || stored["updatedAt"] != fixedNow.Format(time.RFC3339) {
		t.Errorf("stored settings = %v", stored)
	}

	// Omitted fields keep their current values (legacy clients that do not send
	// keepDays keep the saved value / default 0).
	env.svc.now = func() time.Time { return fixedNow.Add(time.Hour) }
	res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/retention", map[string]any{"keepVersions": 7}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PUT partial status=%d body=%s", res.status, res.body)
	}
	_ = json.Unmarshal(res.body, &settings)
	if settings.KeepVersions != 7 || settings.KeepDays != 30 || settings.AutoCleanup {
		t.Errorf("partial PUT kept wrong values: %+v", settings)
	}
	if settings.UpdatedAt != fixedNow.Add(time.Hour).Format(time.RFC3339) {
		t.Errorf("partial PUT updatedAt = %q", settings.UpdatedAt)
	}
	res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/retention", map[string]any{"keepDays": 0}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PUT keepDays status=%d body=%s", res.status, res.body)
	}
	_ = json.Unmarshal(res.body, &settings)
	if settings.KeepVersions != 7 || settings.KeepDays != 0 || settings.AutoCleanup {
		t.Errorf("partial keepDays PUT = %+v", settings)
	}
	res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/retention", map[string]any{"autoCleanup": true}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PUT autoCleanup status=%d body=%s", res.status, res.body)
	}
	_ = json.Unmarshal(res.body, &settings)
	if settings.KeepVersions != 7 || settings.KeepDays != 0 || !settings.AutoCleanup {
		t.Errorf("partial autoCleanup PUT = %+v", settings)
	}

	// Another product without a file uses defaults and keeps keepDays=0 when
	// only keepVersions is supplied.
	res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/other/retention", map[string]any{"keepVersions": 2}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PUT other retention status=%d body=%s", res.status, res.body)
	}
	var other RetentionSettings
	_ = json.Unmarshal(res.body, &other)
	if other.Product != "other" || other.KeepVersions != 2 || other.KeepDays != 0 || !other.AutoCleanup {
		t.Errorf("other retention = %+v", other)
	}

	// Boundaries are accepted.
	for _, tc := range []struct{ keepVersions, keepDays int }{
		{1, 0}, {100, 3650}, {5, 10},
	} {
		res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/retention", map[string]any{
			"keepVersions": tc.keepVersions, "keepDays": tc.keepDays, "autoCleanup": true,
		}, []*http.Cookie{cookie})
		if res.status != 200 {
			t.Errorf("PUT boundary %+v status=%d body=%s", tc, res.status, res.body)
		}
	}
	// Set a known good value before invalid attempts.
	res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/retention", map[string]any{"keepVersions": 4, "keepDays": 5, "autoCleanup": true}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PUT reset status=%d", res.status)
	}
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"keepVersions zero", map[string]any{"keepVersions": 0}},
		{"keepVersions negative", map[string]any{"keepVersions": -3}},
		{"keepVersions too high", map[string]any{"keepVersions": 101}},
		{"keepDays negative", map[string]any{"keepDays": -1}},
		{"keepDays too high", map[string]any{"keepDays": 3651}},
	} {
		res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/retention", tc.body, []*http.Cookie{cookie})
		expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_retention")
		if tc.name == "" {
			t.Fatal("unreachable")
		}
	}
	res = env.apiReq(t, http.MethodPut, "/api/v1/admin/products/mytoken/retention", strings.NewReader(`{"keepVersions":"three"}`), "application/json", []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_retention")
	res = env.apiReq(t, http.MethodPut, "/api/v1/admin/products/mytoken/retention", strings.NewReader(`{"keepVersions":`), "application/json", []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_request")
	res = env.apiReq(t, http.MethodPut, "/api/v1/admin/products/mytoken/retention", strings.NewReader(`{"keepVersions":1}`), "text/plain", []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusUnsupportedMediaType, "unsupported_media_type")

	// Invalid values left the earlier valid settings untouched.
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/retention", nil, []*http.Cookie{cookie})
	_ = json.Unmarshal(res.body, &settings)
	if settings.KeepVersions != 4 || settings.KeepDays != 5 || !settings.AutoCleanup {
		t.Errorf("settings changed by invalid PUT: %+v", settings)
	}

	// Unknown/invalid products and wrong methods.
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/nope/retention", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "product_not_found")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/Bad/retention", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_product")
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/retention", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
	if allow := res.header.Get("Allow"); allow != "GET, PUT" {
		t.Errorf("retention Allow = %q", allow)
	}

	// Registry products have their own retention settings.
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products", map[string]any{"product": "retapp", "name": "Retention App"}, []*http.Cookie{cookie})
	if res.status != 201 {
		t.Fatalf("create retapp status=%d body=%s", res.status, res.body)
	}
	res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/retapp/retention", map[string]any{"keepVersions": 9, "keepDays": 12, "autoCleanup": false}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PUT retapp retention status=%d body=%s", res.status, res.body)
	}
	var ret SettingsOnly
	_ = json.Unmarshal(res.body, &ret)
	if ret.KeepVersions != 9 || ret.KeepDays != 12 || ret.AutoCleanup {
		t.Errorf("retapp retention = %+v", ret)
	}
}

// SettingsOnly decodes only the policy fields (minimal helper).
type SettingsOnly struct {
	KeepVersions int  `json:"keepVersions"`
	KeepDays     int  `json:"keepDays"`
	AutoCleanup  bool `json:"autoCleanup"`
}

func TestEvaluateChannelRetentionRules(t *testing.T) {
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	mk := func(version, publishedAt string) manifest.Manifest {
		return manifest.Manifest{Version: version, PublishedAt: publishedAt}
	}

	// Count rule: keepVersions=1 keeps the newest version plus latest.
	manifests := []manifest.Manifest{
		mk("3.0.0", "2026-12-23T00:00:00Z"),
		mk("2.0.0", "2026-12-22T00:00:00Z"),
		mk("1.0.0", "2026-12-21T00:00:00Z"),
	}
	cands, skipped, conservative := evaluateChannelRetention("mac", "3.0.0", manifests, 1, 0, now)
	if len(cands) != 2 || cands["2.0.0"] != "exceeds_keep_versions" || cands["1.0.0"] != "exceeds_keep_versions" {
		t.Errorf("count candidates = %v", cands)
	}
	if len(skipped) != 0 || len(conservative) != 0 {
		t.Errorf("unexpected skipped=%v conservative=%v", skipped, conservative)
	}
	// keepDays=0 disables the time condition entirely, even for old versions
	// within keepVersions.
	cands, _, _ = evaluateChannelRetention("mac", "3.0.0", manifests, 2, 0, now)
	if len(cands) != 1 || cands["1.0.0"] == "" {
		t.Errorf("keepDays=0 candidates = %v", cands)
	}
	// Latest is always kept even when outside keepVersions.
	cands, _, _ = evaluateChannelRetention("mac", "1.0.0", manifests, 1, 0, now)
	if _, ok := cands["1.0.0"]; ok {
		t.Errorf("latest must never be a candidate: %v", cands)
	}
	if _, ok := cands["3.0.0"]; ok {
		t.Errorf("newest version within keepVersions is a candidate: %v", cands)
	}

	// Union with keepDays: a version beyond keepVersions is kept when published
	// within keepDays days (including the exact boundary).
	union := []manifest.Manifest{
		mk("4.0.0", "2026-12-23T00:00:00Z"), // 1 day old, i=0 newest
		mk("3.0.0", "2026-12-14T00:00:00Z"), // exactly 10 days old
		mk("2.0.0", "2026-12-13T00:00:00Z"), // 11 days old
		mk("1.0.0", "2026-12-01T00:00:00Z"), // 23 days old
	}
	cands, skipped, conservative = evaluateChannelRetention("mac", "4.0.0", union, 1, 10, now)
	if len(cands) != 2 || cands["2.0.0"] != "exceeds_keep_versions_and_days" || cands["1.0.0"] != "exceeds_keep_versions_and_days" {
		t.Errorf("union candidates = %v", cands)
	}
	if _, ok := cands["3.0.0"]; ok {
		t.Errorf("version at exactly keepDays boundary must be kept: %v", cands)
	}
	if len(skipped) != 0 || len(conservative) != 0 {
		t.Errorf("unexpected union skipped=%v conservative=%v", skipped, conservative)
	}

	// A version newer than keepDays but beyond keepVersions is kept by time only
	// when keepVersions is 0? keepVersions min is 1; test that i<keepVersions
	// keeps even an ancient version.
	ancient := []manifest.Manifest{
		mk("2.0.0", "2026-12-23T00:00:00Z"),
		mk("1.0.0", "2020-01-01T00:00:00Z"),
	}
	cands, _, _ = evaluateChannelRetention("mac", "2.0.0", ancient, 2, 10, now)
	if len(cands) != 0 {
		t.Errorf("keepVersions must keep ancient version: %v", cands)
	}

	// Missing or unparseable publishedAt is conservatively kept and reported.
	broken := []manifest.Manifest{
		mk("3.0.0", "2026-12-23T00:00:00Z"),
		mk("2.0.0", ""),
		mk("1.0.0", "not-a-timestamp"),
	}
	cands, skipped, conservative = evaluateChannelRetention("mac", "3.0.0", broken, 1, 10, now)
	if len(cands) != 0 {
		t.Errorf("conservative keep produced candidates: %v", cands)
	}
	if !conservative["2.0.0"] || !conservative["1.0.0"] {
		t.Errorf("conservative map = %v", conservative)
	}
	reasons := map[string]string{}
	for _, sk := range skipped {
		reasons[sk.Version] = sk.Reason
	}
	if reasons["2.0.0"] != "missing_published_at" || reasons["1.0.0"] != "invalid_published_at" {
		t.Errorf("skipped reasons = %v", reasons)
	}
}

func TestAutoCleanupAfterPublishByCount(t *testing.T) {
	env := adminEnv(t, nil)
	fixedNow := time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return fixedNow }

	payloads := map[string][]byte{}
	for i := 0; i < 7; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		data := []byte(fmt.Sprintf("auto count payload %d", i))
		payloads[version] = data
		m := macManifest(version, assetFor("arm64", "MyToken-"+version+".dmg", data))
		mustPublish(t, env, m, data)
	}

	// Default keepVersions=5 keeps 1.0.2..1.0.6; older versions are removed
	// automatically after each publish.
	for i := 0; i < 7; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		manifestPath := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions", version+".json")
		filePath := filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", version, "MyToken-"+version+".dmg")
		_, merr := os.Stat(manifestPath)
		_, ferr := os.Stat(filePath)
		if i < 2 {
			if !os.IsNotExist(merr) || !os.IsNotExist(ferr) {
				t.Errorf("old version %s should be auto-cleaned: manifestErr=%v fileErr=%v", version, merr, ferr)
			}
		} else {
			if merr != nil || ferr != nil {
				t.Errorf("retained version %s missing: manifestErr=%v fileErr=%v", version, merr, ferr)
			}
		}
	}
	if latest := env.latest("mytoken", "mac", "stable"); latest.Version != "1.0.6" {
		t.Errorf("latest = %q, want 1.0.6", latest.Version)
	}
	h, _ := env.history("mytoken", "mac", "stable")
	if len(h.Releases) != 5 || h.Releases[0].Version != "1.0.6" || h.Releases[4].Version != "1.0.2" {
		t.Errorf("history after auto cleanup = %+v", h.Releases)
	}
	html := env.landingHTML("mytoken")
	for _, want := range []string{"v1.0.6", "v1.0.5", "v1.0.2"} {
		if !strings.Contains(html, want) {
			t.Errorf("landing page missing retained version %s", want)
		}
	}
	for _, gone := range []string{"v1.0.0", "v1.0.1"} {
		if strings.Contains(html, gone) {
			t.Errorf("landing page still mentions cleaned version %s", gone)
		}
	}
	logs := env.logs.String()
	if !strings.Contains(logs, "auto cleanup after publish") || !strings.Contains(logs, "freedBytes") {
		t.Errorf("auto cleanup logs missing summary:\n%s", logs)
	}
}

func TestAutoCleanupUnionKeepDays(t *testing.T) {
	env := adminEnv(t, nil)
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	setRetention(t, env, 1, 10, true)

	publishVersion := func(version string, at time.Time) {
		data := []byte("union payload " + version)
		m := macManifest(version, assetFor("arm64", "MyToken-"+version+".dmg", data))
		publishAt(t, env, m, data, at)
	}
	// 1.0.0 at day 0.
	publishVersion("1.0.0", base)
	// 1.0.1 at day 10: 1.0.0 is exactly 10 days old => kept by keepDays.
	publishVersion("1.0.1", base.Add(10*24*time.Hour))
	if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions", "1.0.0.json")); err != nil {
		t.Fatalf("version at keepDays boundary was deleted: %v", err)
	}
	// 1.0.2 at day 19: 1.0.0 is 19 days old (i=2, beyond N=1) => deleted;
	// 1.0.1 is 9 days old => kept by keepDays even though beyond N.
	publishVersion("1.0.2", base.Add(19*24*time.Hour))
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{"1.0.0", false},
		{"1.0.1", true},
		{"1.0.2", true},
	} {
		_, err := os.Stat(filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions", tc.version+".json"))
		if tc.want && err != nil {
			t.Errorf("version %s should be retained by keepDays: %v", tc.version, err)
		}
		if !tc.want && !os.IsNotExist(err) {
			t.Errorf("version %s should have been deleted: %v", tc.version, err)
		}
	}
	// 1.0.3 at day 25: 1.0.1 is 15 days old => deleted; 1.0.2 is 6 days old =>
	// kept by keepDays.
	publishVersion("1.0.3", base.Add(25*24*time.Hour))
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{"1.0.0", false},
		{"1.0.1", false},
		{"1.0.2", true},
		{"1.0.3", true},
	} {
		_, err := os.Stat(filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions", tc.version+".json"))
		if tc.want && err != nil {
			t.Errorf("version %s should be retained: %v", tc.version, err)
		}
		if !tc.want && !os.IsNotExist(err) {
			t.Errorf("version %s should be deleted: %v", tc.version, err)
		}
	}
	h, _ := env.history("mytoken", "mac", "stable")
	if len(h.Releases) != 2 || h.Releases[0].Version != "1.0.3" || h.Releases[1].Version != "1.0.2" {
		t.Errorf("history after union cleanup = %+v", h.Releases)
	}
	if latest := env.latest("mytoken", "mac", "stable"); latest.Version != "1.0.3" {
		t.Errorf("latest = %q", latest.Version)
	}
}

func TestAutoCleanupDisabled(t *testing.T) {
	env := adminEnv(t, nil)
	now := time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }
	setRetention(t, env, 1, 0, false)
	for i := 0; i < 4; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		data := []byte("disabled payload " + version)
		m := macManifest(version, assetFor("arm64", "MyToken-"+version+".dmg", data))
		mustPublish(t, env, m, data)
	}
	h, _ := env.history("mytoken", "mac", "stable")
	if len(h.Releases) != 4 {
		t.Errorf("autoCleanup=false should keep all versions, history has %d", len(h.Releases))
	}
	for i := 0; i < 4; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", version, "MyToken-"+version+".dmg")); err != nil {
			t.Errorf("autoCleanup=false deleted %s: %v", version, err)
		}
	}
}

func TestManualCleanupDryRunAndExecute(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)
	fixedNow := time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return fixedNow }
	setRetention(t, env, 2, 0, false)

	payloads := map[string][]byte{}
	for i := 0; i < 5; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		data := []byte(fmt.Sprintf("manual cleanup payload %d", i))
		payloads[version] = data
		m := macManifest(version, assetFor("arm64", "MyToken-"+version+".dmg", data))
		mustPublish(t, env, m, data)
	}
	historyBefore, _ := env.history("mytoken", "mac", "stable")
	if len(historyBefore.Releases) != 5 {
		t.Fatalf("setup history has %d releases", len(historyBefore.Releases))
	}
	_, historyRawBefore := env.history("mytoken", "mac", "stable")

	// dryRun lists the 3 oldest candidates and touches nothing.
	res := env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/cleanup", map[string]any{"dryRun": true}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("dryRun cleanup status=%d body=%s", res.status, res.body)
	}
	if res.header.Get("Cache-Control") != "no-store" {
		t.Errorf("cleanup Cache-Control = %q", res.header.Get("Cache-Control"))
	}
	var preview CleanupResult
	if err := json.Unmarshal(res.body, &preview); err != nil {
		t.Fatalf("decode cleanup preview: %v", err)
	}
	if !preview.DryRun || preview.KeepVersions != 2 || preview.KeepDays != 0 {
		t.Errorf("preview header = %+v", preview)
	}
	if len(preview.Candidates) != 3 || preview.Candidates[0].Version != "1.0.2" ||
		preview.Candidates[1].Version != "1.0.1" || preview.Candidates[2].Version != "1.0.0" {
		t.Errorf("preview candidates = %+v", preview.Candidates)
	}
	for _, c := range preview.Candidates {
		if c.Platform != "mac" || c.Reason != "exceeds_keep_versions" ||
			c.PublishedAt != fixedNow.Format(time.RFC3339) ||
			len(c.Channels) != 1 || c.Channels[0] != "stable" ||
			c.Bytes != int64(len(payloads[c.Version])) {
			t.Errorf("candidate %+v", c)
		}
	}
	if len(preview.Skipped) != 0 || len(preview.Deleted) != 0 || preview.FreedBytes != 0 {
		t.Errorf("preview deleted/skipped/freed = %+v", preview)
	}
	_, historyRawAfterPreview := env.history("mytoken", "mac", "stable")
	if !bytes.Equal(historyRawBefore, historyRawAfterPreview) {
		t.Error("dryRun modified history.json")
	}
	for i := 0; i < 5; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions", version+".json")); err != nil {
			t.Errorf("dryRun deleted manifest %s: %v", version, err)
		}
	}

	// Execute cleanup; the 3 candidates are deleted across manifests + files
	// and landing/history are rebuilt.
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/cleanup", map[string]any{"dryRun": false}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("execute cleanup status=%d body=%s", res.status, res.body)
	}
	var executed CleanupResult
	if err := json.Unmarshal(res.body, &executed); err != nil {
		t.Fatalf("decode cleanup execute: %v", err)
	}
	if executed.DryRun || len(executed.Candidates) != 3 || len(executed.Deleted) != 3 {
		t.Errorf("executed cleanup = %+v", executed)
	}
	var wantFreed int64
	for i := 0; i < 3; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		wantFreed += int64(len(payloads[version]))
		if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions", version+".json")); !os.IsNotExist(err) {
			t.Errorf("deleted version %s manifest still exists: %v", version, err)
		}
		if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", version)); !os.IsNotExist(err) {
			t.Errorf("deleted version %s files still exist: %v", version, err)
		}
	}
	if executed.FreedBytes != wantFreed {
		t.Errorf("freedBytes = %d, want %d", executed.FreedBytes, wantFreed)
	}
	h, _ := env.history("mytoken", "mac", "stable")
	if len(h.Releases) != 2 || h.Releases[0].Version != "1.0.4" || h.Releases[1].Version != "1.0.3" {
		t.Errorf("history after execute = %+v", h.Releases)
	}
	if latest := env.latest("mytoken", "mac", "stable"); latest.Version != "1.0.4" {
		t.Errorf("latest changed to %q", latest.Version)
	}
	html := env.landingHTML("mytoken")
	if !strings.Contains(html, "v1.0.4") || !strings.Contains(html, "v1.0.3") {
		t.Error("landing page missing retained versions")
	}
	for _, gone := range []string{"v1.0.0", "v1.0.1", "v1.0.2"} {
		if strings.Contains(html, gone) {
			t.Errorf("landing page still mentions deleted version %s", gone)
		}
	}
	logs := env.logs.String()
	if !strings.Contains(logs, "cleanup completed") || !strings.Contains(logs, "freedBytes") {
		t.Errorf("cleanup logs missing summary:\n%s", logs)
	}

	// Idempotent: a second cleanup finds nothing.
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/cleanup", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("second cleanup status=%d body=%s", res.status, res.body)
	}
	var second CleanupResult
	_ = json.Unmarshal(res.body, &second)
	if second.DryRun || len(second.Candidates) != 0 || len(second.Deleted) != 0 || second.FreedBytes != 0 {
		t.Errorf("second cleanup = %+v", second)
	}

	// Empty body defaults to dryRun=false; malformed JSON is rejected.
	res = env.apiReq(t, http.MethodPost, "/api/v1/admin/products/mytoken/cleanup", strings.NewReader(`{}`), "application/json", []*http.Cookie{cookie}, nil)
	if res.status != 200 {
		t.Errorf("cleanup with {} status=%d body=%s", res.status, res.body)
	}
	res = env.apiReq(t, http.MethodPost, "/api/v1/admin/products/mytoken/cleanup", strings.NewReader(`{"dryRun":`), "application/json", []*http.Cookie{cookie}, nil)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_request")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/cleanup", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
	res = env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/nope/cleanup", map[string]any{}, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "product_not_found")
}

func TestCleanupCrossChannelLatestProtectionAndSyncDelete(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)
	now := time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }
	setRetention(t, env, 1, 0, false)

	data1 := []byte("shared 1.0.0 payload")
	mBeta1 := macManifest("1.0.0", assetFor("arm64", "MyToken-1.0.0.dmg", data1))
	mBeta1.Channel = "beta"
	mustPublish(t, env, mBeta1, data1)
	mStable1 := macManifest("1.0.0", assetFor("arm64", "MyToken-1.0.0.dmg", data1))
	mustPublish(t, env, mStable1, data1)
	data2 := []byte("stable 2.0.0 payload")
	mStable2 := macManifest("2.0.0", assetFor("arm64", "MyToken-2.0.0.dmg", data2))
	mustPublish(t, env, mStable2, data2)

	// 1.0.0 is beyond keepVersions in stable but is beta's latest: cleanup must
	// skip it and report the reason.
	res := env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/cleanup", map[string]any{"dryRun": false}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("cleanup status=%d body=%s", res.status, res.body)
	}
	var cleaned CleanupResult
	if err := json.Unmarshal(res.body, &cleaned); err != nil {
		t.Fatal(err)
	}
	if len(cleaned.Candidates) != 0 || len(cleaned.Deleted) != 0 || cleaned.FreedBytes != 0 {
		t.Errorf("cross-channel latest version was treated as candidate: %+v", cleaned)
	}
	if len(cleaned.Skipped) != 1 || cleaned.Skipped[0].Platform != "mac" ||
		cleaned.Skipped[0].Version != "1.0.0" || cleaned.Skipped[0].Reason != "referenced_by_latest" {
		t.Errorf("skipped = %+v", cleaned.Skipped)
	}
	for _, rel := range [][]string{
		{"manifests", "mytoken", "mac", "stable", "versions", "1.0.0.json"},
		{"manifests", "mytoken", "mac", "beta", "versions", "1.0.0.json"},
		{"files", "mytoken", "mac", "1.0.0", "MyToken-1.0.0.dmg"},
	} {
		if _, err := os.Stat(filepath.Join(append([]string{env.cfg.DataDir}, rel...)...)); err != nil {
			t.Errorf("cross-channel latest protected path missing: %v", err)
		}
	}

	// Manual DELETE must also refuse while beta's latest.json references it.
	res = env.apiJSON(t, http.MethodDelete, "/api/v1/admin/products/mytoken/releases/mac/1.0.0", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusConflict, "version_is_latest")
	if !strings.Contains(string(res.body), "beta") {
		t.Errorf("version_is_latest message should name channel beta: %s", res.body)
	}
	if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", "1.0.0", "MyToken-1.0.0.dmg")); err != nil {
		t.Errorf("files removed by rejected delete: %v", err)
	}

	// Move beta's latest to 2.0.0 (same content as stable 2.0.0) so 1.0.0 is no
	// longer referenced by any latest.json; then manual delete removes it from
	// both channels synchronously.
	mBeta2 := macManifest("2.0.0", assetFor("arm64", "MyToken-2.0.0.dmg", data2))
	mBeta2.Channel = "beta"
	mustPublish(t, env, mBeta2, data2)
	res = env.apiJSON(t, http.MethodDelete, "/api/v1/admin/products/mytoken/releases/mac/1.0.0", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("DELETE release status=%d body=%s", res.status, res.body)
	}
	if res.header.Get("Cache-Control") != "no-store" {
		t.Errorf("DELETE release Cache-Control = %q", res.header.Get("Cache-Control"))
	}
	var del DeleteReleaseResult
	if err := json.Unmarshal(res.body, &del); err != nil {
		t.Fatalf("decode delete: %v", err)
	}
	if !del.Deleted || del.Platform != "mac" || del.Version != "1.0.0" || del.FreedBytes != int64(len(data1)) {
		t.Errorf("delete result = %+v", del)
	}
	for _, rel := range [][]string{
		{"manifests", "mytoken", "mac", "stable", "versions", "1.0.0.json"},
		{"manifests", "mytoken", "mac", "beta", "versions", "1.0.0.json"},
		{"files", "mytoken", "mac", "1.0.0"},
	} {
		if _, err := os.Stat(filepath.Join(append([]string{env.cfg.DataDir}, rel...)...)); !os.IsNotExist(err) {
			t.Errorf("deleted path still exists: %v (err=%v)", rel, err)
		}
	}
	// Latest pointers untouched and both histories rebuilt.
	for _, ch := range []string{"stable", "beta"} {
		if latest := env.latest("mytoken", "mac", ch); latest.Version != "2.0.0" {
			t.Errorf("%s latest = %q, want 2.0.0", ch, latest.Version)
		}
		h, _ := env.history("mytoken", "mac", ch)
		if len(h.Releases) != 1 || h.Releases[0].Version != "2.0.0" {
			t.Errorf("%s history after sync delete = %+v", ch, h.Releases)
		}
	}
	html := env.landingHTML("mytoken")
	if !strings.Contains(html, "v2.0.0") || strings.Contains(html, "v1.0.0") {
		t.Error("landing page not rebuilt after sync delete")
	}

	// Deleting the same version again is 404; deleting any latest is 409.
	res = env.apiJSON(t, http.MethodDelete, "/api/v1/admin/products/mytoken/releases/mac/1.0.0", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "version_not_found")
	res = env.apiJSON(t, http.MethodDelete, "/api/v1/admin/products/mytoken/releases/mac/2.0.0", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusConflict, "version_is_latest")
	if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", "2.0.0", "MyToken-2.0.0.dmg")); err != nil {
		t.Errorf("latest version files removed: %v", err)
	}

	// Validation and routing errors.
	res = env.apiJSON(t, http.MethodDelete, "/api/v1/admin/products/mytoken/releases/windows/2.0.0", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_platform")
	res = env.apiJSON(t, http.MethodDelete, "/api/v1/admin/products/mytoken/releases/mac/not-a-version", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_version")
	res = env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/releases/mac/2.0.0", nil, []*http.Cookie{cookie})
	// GET on the 4-segment route is not supported (the 5-segment release GET
	// route requires a channel).
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
	if allow := res.header.Get("Allow"); allow != "DELETE" {
		t.Errorf("release delete Allow = %q", allow)
	}
	res = env.apiJSON(t, http.MethodDelete, "/api/v1/admin/products/nope/releases/mac/2.0.0", nil, []*http.Cookie{cookie})
	expectError(t, res.status, res.body, http.StatusNotFound, "product_not_found")
}

func TestCleanupConservativePublishedAtOnDisk(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)
	now := time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }
	setRetention(t, env, 1, 10, false)

	// Publish 1.0.1 and 1.0.2 (latest) normally; seed 1.0.0 with an empty
	// publishedAt so it cannot be parsed. It must not be deleted.
	data1 := []byte("valid 1.0.1")
	m1 := macManifest("1.0.1", assetFor("arm64", "MyToken-1.0.1.dmg", data1))
	publishAt(t, env, m1, data1, now.Add(-20*24*time.Hour))
	data2 := []byte("valid 1.0.2")
	m2 := macManifest("1.0.2", assetFor("arm64", "MyToken-1.0.2.dmg", data2))
	env.svc.now = func() time.Time { return now }
	mustPublish(t, env, m2, data2)

	versionsDir := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions")
	broken := diskManifest("mytoken", "mac", "stable", "1.0.0", 0, "missing publishedAt")
	broken.PublishedAt = ""
	brokenData, err := manifest.Marshal(broken)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionsDir, "1.0.0.json"), brokenData, 0o644); err != nil {
		t.Fatal(err)
	}

	res := env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/cleanup", map[string]any{"dryRun": false}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("cleanup status=%d body=%s", res.status, res.body)
	}
	// The unparseable manifest is skipped by scanning (warning) and retained;
	// the valid stale 1.0.1 is deleted.
	if _, err := os.Stat(filepath.Join(versionsDir, "1.0.0.json")); err != nil {
		t.Errorf("conservatively kept version was deleted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(versionsDir, "1.0.1.json")); !os.IsNotExist(err) {
		t.Errorf("stale valid version should be deleted: %v", err)
	}
	if logs := env.logs.String(); !strings.Contains(logs, "skipping corrupt version manifest") {
		t.Errorf("expected warning for unparseable publishedAt:\n%s", logs)
	}
}

func TestStartupCleanup(t *testing.T) {
	makeDataDir := func(t *testing.T, versions int, settings *RetentionSettings) string {
		t.Helper()
		dataDir := t.TempDir()
		now := time.Now().UTC()
		for i := 0; i < versions; i++ {
			version := fmt.Sprintf("1.0.%d", i)
			m := diskManifest("mytoken", "mac", "stable", version, 0, "notes "+version)
			m.PublishedAt = now.Add(-time.Duration(versions-i) * 24 * time.Hour).Format(time.RFC3339)
			dir := filepath.Join(dataDir, "manifests", "mytoken", "mac", "stable", "versions")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			data, err := manifest.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, version+".json"), data, 0o600); err != nil {
				t.Fatal(err)
			}
			if i == versions-1 {
				latestDir := filepath.Join(dataDir, "manifests", "mytoken", "mac", "stable")
				if err := os.WriteFile(filepath.Join(latestDir, "latest.json"), data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			fileDir := filepath.Join(dataDir, "files", "mytoken", "mac", version)
			if err := os.MkdirAll(fileDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(fileDir, m.Assets[0].Filename), bytes.Repeat([]byte("x"), 100+i), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if settings != nil {
			dir := filepath.Join(dataDir, "settings")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			data, err := encodeRetention(*settings)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "mytoken.json"), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dataDir
	}
	newService := func(t *testing.T, dataDir string) (*Service, *syncBuffer) {
		t.Helper()
		cfg := config.Config{
			ListenAddr:   "127.0.0.1:0",
			DataDir:      dataDir,
			BaseURL:      testBaseURL,
			Tokens:       map[string]string{"mytoken": auth.HashToken(testTokenMyToken)},
			ProductNames: map[string]string{"mytoken": "MyToken"},
			ServeStatic:  true,
		}
		logs := &syncBuffer{}
		logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		svc, err := NewService(cfg, logger)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		return svc, logs
	}

	// Default settings (autoCleanup=true, keepVersions=5): startup removes
	// 1.0.0 from manifests and files, keeps the newest 5, rebuilds history and
	// landing page.
	dataDir := makeDataDir(t, 6, nil)
	svc, logs := newService(t, dataDir)
	if !svc.HasProduct("mytoken") {
		t.Fatal("product missing")
	}
	versionsDir := filepath.Join(dataDir, "manifests", "mytoken", "mac", "stable", "versions")
	if _, err := os.Stat(filepath.Join(versionsDir, "1.0.0.json")); !os.IsNotExist(err) {
		t.Errorf("startup cleanup did not delete old manifest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "files", "mytoken", "mac", "1.0.0")); !os.IsNotExist(err) {
		t.Errorf("startup cleanup did not delete old files: %v", err)
	}
	for i := 1; i < 6; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		if _, err := os.Stat(filepath.Join(versionsDir, version+".json")); err != nil {
			t.Errorf("retained manifest %s missing: %v", version, err)
		}
	}
	histRaw, err := os.ReadFile(filepath.Join(dataDir, "manifests", "mytoken", "mac", "stable", "history.json"))
	if err != nil {
		t.Fatalf("read history after startup cleanup: %v", err)
	}
	hist := decodeHistory(t, histRaw)
	if len(hist.Releases) != 5 || hist.Releases[0].Version != "1.0.5" || hist.Releases[4].Version != "1.0.1" {
		t.Errorf("history after startup cleanup = %+v", hist.Releases)
	}
	landingRaw, err := os.ReadFile(filepath.Join(dataDir, "public", "p", "mytoken", "index.html"))
	if err != nil {
		t.Fatalf("read landing after startup cleanup: %v", err)
	}
	if !strings.Contains(string(landingRaw), "v1.0.5") || strings.Contains(string(landingRaw), "v1.0.0") {
		t.Error("landing page not rebuilt after startup cleanup")
	}
	logText := logs.String()
	if !strings.Contains(logText, "startup cleanup finished") || !strings.Contains(logText, "freedBytes") {
		t.Errorf("startup cleanup logs missing freed bytes:\n%s", logText)
	}

	// autoCleanup=false settings file: startup keeps all versions.
	disabled := RetentionSettings{SchemaVersion: 1, Product: "mytoken", KeepVersions: 5, KeepDays: 0, AutoCleanup: false, UpdatedAt: "2026-12-24T00:00:00Z"}
	dataDir2 := makeDataDir(t, 6, &disabled)
	_, _ = newService(t, dataDir2)
	if _, err := os.Stat(filepath.Join(dataDir2, "manifests", "mytoken", "mac", "stable", "versions", "1.0.0.json")); err != nil {
		t.Errorf("startup cleanup ran despite autoCleanup=false: %v", err)
	}

	// keepVersions=1 + keepDays=10 at startup retains versions published in the
	// last 10 days (all fixture versions) and removes nothing.
	union := RetentionSettings{SchemaVersion: 1, Product: "mytoken", KeepVersions: 1, KeepDays: 10, AutoCleanup: true, UpdatedAt: "2026-12-24T00:00:00Z"}
	dataDir3 := makeDataDir(t, 4, &union)
	_, _ = newService(t, dataDir3)
	for i := 0; i < 4; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		if _, err := os.Stat(filepath.Join(dataDir3, "manifests", "mytoken", "mac", "stable", "versions", version+".json")); err != nil {
			t.Errorf("keepDays should retain recent version %s: %v", version, err)
		}
	}
}

func TestConcurrentPublishAndCleanupKeepManifestsIntact(t *testing.T) {
	env := newTestEnv(t, nil)
	env.svc.now = func() time.Time { return time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC) }
	setRetention(t, env, 2, 0, true)

	const n = 8
	type job struct {
		version  string
		manifest []byte
		filename string
		data     []byte
	}
	jobs := make([]job, 0, n)
	for i := 0; i < n; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		data := []byte(fmt.Sprintf("concurrent cleanup payload %d", i))
		filename := fmt.Sprintf("MyToken-%s.dmg", version)
		m := macManifest(version, assetFor("arm64", filename, data))
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, job{version: version, manifest: raw, filename: filename, data: data})
	}

	var wg sync.WaitGroup
	errs := make(chan string, n+16)
	start := make(chan struct{})
	for _, j := range jobs {
		wg.Add(1)
		go func(j job) {
			defer wg.Done()
			<-start
			status, body, err := postPublishConcurrent(env.server.URL, testTokenMyToken, j.manifest, "asset-0", j.filename, j.data)
			if err != nil || status != http.StatusCreated {
				errs <- fmt.Sprintf("publish %s: status=%d err=%v body=%s", j.version, status, err, body)
			}
		}(j)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 12; i++ {
			if i%2 == 0 {
				if _, err := env.svc.Cleanup("mytoken", true, testBaseURL); err != nil {
					errs <- fmt.Sprintf("dryRun cleanup: %v", err)
				}
				continue
			}
			if _, err := env.svc.Cleanup("mytoken", false, testBaseURL); err != nil {
				errs <- fmt.Sprintf("cleanup: %v", err)
			}
		}
	}()
	close(start)
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}

	// The final state must be consistent: latest.json points at an existing
	// manifest/file, every remaining version manifest has its installer
	// directory and vice versa, history matches, and retention holds (top 2 by
	// semver union latest => at most 3 versions).
	latest := env.latest("mytoken", "mac", "stable")
	latestManifestPath := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions", latest.Version+".json")
	if _, err := os.Stat(latestManifestPath); err != nil {
		t.Fatalf("latest.json points at missing version manifest %s: %v", latest.Version, err)
	}
	if len(latest.Assets) != 1 {
		t.Fatalf("latest assets = %+v", latest.Assets)
	}
	latestFile := filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", latest.Version, latest.Assets[0].Filename)
	if _, err := os.Stat(latestFile); err != nil {
		t.Fatalf("latest installer file missing: %v", err)
	}
	versionsDir := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions")
	entries, err := os.ReadDir(versionsDir)
	if err != nil {
		t.Fatalf("read versions dir: %v", err)
	}
	manifestVersions := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		version := strings.TrimSuffix(e.Name(), ".json")
		m := env.versionManifest("mytoken", "mac", "stable", version)
		if m.Version != version || len(m.Assets) != 1 {
			t.Errorf("corrupt version manifest %s: %+v", version, m)
		}
		manifestVersions[version] = true
		if _, serr := os.Stat(filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac", version, m.Assets[0].Filename)); serr != nil {
			t.Errorf("manifest %s has no installer file: %v", version, serr)
		}
	}
	if !manifestVersions[latest.Version] {
		t.Errorf("latest %s not among manifest versions %v", latest.Version, manifestVersions)
	}
	if len(manifestVersions) == 0 || len(manifestVersions) > 3 {
		t.Errorf("retained versions = %v, want 1..3 (top 2 + latest)", manifestVersions)
	}
	fileDirs, err := os.ReadDir(filepath.Join(env.cfg.DataDir, "files", "mytoken", "mac"))
	if err != nil {
		t.Fatalf("read files dir: %v", err)
	}
	for _, d := range fileDirs {
		if !manifestVersions[d.Name()] {
			t.Errorf("installer directory %s has no version manifest", d.Name())
		}
	}
	h, _ := env.history("mytoken", "mac", "stable")
	if len(h.Releases) != len(manifestVersions) {
		t.Errorf("history releases = %d, manifests = %d", len(h.Releases), len(manifestVersions))
	}
	html := env.landingHTML("mytoken")
	if !strings.Contains(html, "v"+latest.Version) {
		t.Errorf("landing page missing latest version %s", latest.Version)
	}
	env.assertTmpEmpty()
}

func TestRetentionSettingsFileCorruptFallsBackToDefaults(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)
	settingsDir := filepath.Join(env.cfg.DataDir, "settings")
	if err := os.MkdirAll(settingsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, "mytoken.json"), []byte(`{"schemaVersion":1,"product":"mytoken","keepVersions":999,"keepDays":-1,"autoCleanup":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res := env.apiJSON(t, http.MethodGet, "/api/v1/admin/products/mytoken/retention", nil, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("GET retention with corrupt file status=%d body=%s", res.status, res.body)
	}
	var settings RetentionSettings
	_ = json.Unmarshal(res.body, &settings)
	if settings.KeepVersions != 5 || settings.KeepDays != 0 || !settings.AutoCleanup {
		t.Errorf("corrupt settings did not fall back to defaults: %+v", settings)
	}
}
