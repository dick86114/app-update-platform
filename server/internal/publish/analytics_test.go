package publish

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/config"
)

func baseTelemetryMap() map[string]any {
	return map[string]any{
		"schemaVersion": 1,
		"product":       "mytoken",
		"platform":      "mac",
		"installId":     "11111111-1111-4111-8111-111111111111",
		"appVersion":    "6.6.0",
		"versionCode":   0,
		"arch":          "arm64",
		"osVersion":     "26.1",
		"locale":        "zh-CN",
	}
}

func telemetryMapWith(overrides map[string]any) map[string]any {
	m := baseTelemetryMap()
	for k, v := range overrides {
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	return m
}

func (e *testEnv) postTelemetry(t *testing.T, body any, headers map[string]string) httpResult {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal telemetry body: %v", err)
	}
	return e.apiReq(t, http.MethodPost, "/api/v1/telemetry", bytes.NewReader(data), "application/json", nil, headers)
}

func expectInstallKey(installID string) string {
	sum := sha256.Sum256([]byte(installID))
	return hex.EncodeToString(sum[:])[:32]
}

func TestTelemetryValidation(t *testing.T) {
	env := newTestEnv(t, nil)
	fixed := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return fixed }

	// Wrong method.
	res := env.apiReq(t, http.MethodGet, "/api/v1/telemetry", nil, "", nil, nil)
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
	if allow := res.header.Get("Allow"); allow != "POST" {
		t.Errorf("Allow = %q, want POST", allow)
	}

	// Wrong content type.
	res = env.apiReq(t, http.MethodPost, "/api/v1/telemetry", strings.NewReader("{}"), "text/plain", nil, nil)
	expectError(t, res.status, res.body, http.StatusUnsupportedMediaType, "unsupported_media_type")

	// Invalid JSON / trailing data.
	res = env.apiReq(t, http.MethodPost, "/api/v1/telemetry", strings.NewReader("{"), "application/json", nil, nil)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_request")
	res = env.apiReq(t, http.MethodPost, "/api/v1/telemetry", strings.NewReader(`{"schemaVersion":1}{}`), "application/json", nil, nil)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_request")

	// schemaVersion must be 1.
	for _, v := range []any{0, 2, nil} {
		body := telemetryMapWith(map[string]any{"schemaVersion": v})
		res = env.postTelemetry(t, body, nil)
		expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_request")
	}

	// Product validation: malformed 400, unknown 404.
	res = env.postTelemetry(t, telemetryMapWith(map[string]any{"product": "BadProduct"}), nil)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_product")
	res = env.postTelemetry(t, telemetryMapWith(map[string]any{"product": "ghost"}), nil)
	expectError(t, res.status, res.body, http.StatusNotFound, "product_not_found")

	// Platform validation; other valid platform identifiers are accepted.
	for _, p := range []any{"", "MAC", "bad platform"} {
		res = env.postTelemetry(t, telemetryMapWith(map[string]any{"platform": p}), nil)
		expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_platform")
	}

	// installId: UUID or 16-64 chars of [A-Za-z0-9_-].
	for _, id := range []any{"", "short", "bad id with spaces", strings.Repeat("a", 65), "has/slash-1234567890"} {
		res = env.postTelemetry(t, telemetryMapWith(map[string]any{"installId": id}), nil)
		expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_install_id")
	}

	// appVersion must be semver (prerelease allowed).
	for _, v := range []any{"6.6", "v6.6.0", "6.6.0.1", ""} {
		res = env.postTelemetry(t, telemetryMapWith(map[string]any{"appVersion": v}), nil)
		expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_app_version")
	}

	// versionCode must be a non-negative integer (numeric strings allowed).
	for _, v := range []any{-1, "abc", 1.5, true, map[string]any{}} {
		res = env.postTelemetry(t, telemetryMapWith(map[string]any{"versionCode": v}), nil)
		expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_version_code")
	}

	// arch rules per platform.
	for _, tc := range []struct {
		platform string
		arch     any
		ok       bool
	}{
		{"mac", "arm64", true},
		{"mac", "x86_64", true},
		{"mac", "universal", false},
		{"mac", "", false},
		{"android", "arm64-v8a", true},
		{"android", "armeabi-v7a", true},
		{"android", "x86", true},
		{"android", "x86_64", true},
		{"android", "universal", true},
		{"android", "bad arch!", false},
		{"android", strings.Repeat("a", 33), false},
	} {
		res = env.postTelemetry(t, telemetryMapWith(map[string]any{"platform": tc.platform, "arch": tc.arch}), nil)
		if tc.ok {
			if res.status != http.StatusNoContent {
				t.Fatalf("platform=%s arch=%v: status=%d body=%s, want 204", tc.platform, tc.arch, res.status, res.body)
			}
		} else {
			expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_arch")
		}
	}

	// osVersion / locale: optional strings <= 32 characters, no control chars.
	for _, v := range []any{strings.Repeat("x", 33), "26.1\nbad", "bad\x00value", "bad\x7fvalue"} {
		res = env.postTelemetry(t, telemetryMapWith(map[string]any{"osVersion": v}), nil)
		expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_os_version")
	}
	for _, v := range []any{strings.Repeat("x", 33), "zh-CN\r\n", "zh\tCN", "zh\x1fCN"} {
		res = env.postTelemetry(t, telemetryMapWith(map[string]any{"locale": v}), nil)
		expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_locale")
	}

	// Optional fields, prerelease version, numeric string versionCode, unknown
	// fields and other valid platforms are accepted with 204 + no-store.
	validCases := []map[string]any{
		telemetryMapWith(map[string]any{"appVersion": "6.6.0-preview.1"}),
		telemetryMapWith(map[string]any{"versionCode": "6600", "platform": "android", "arch": "arm64-v8a"}),
		telemetryMapWith(map[string]any{"installId": "abcdefghijklmnop"}), // 16 chars
		telemetryMapWith(map[string]any{"installId": strings.Repeat("Z", 64)}),
		telemetryMapWith(map[string]any{"osVersion": strings.Repeat("字", 32)}),
		telemetryMapWith(map[string]any{"osVersion": nil, "locale": nil, "versionCode": nil}),
		telemetryMapWith(map[string]any{"platform": "windows", "arch": "amd64"}),
		telemetryMapWith(map[string]any{"unknownField": map[string]any{"ignored": true}}),
	}
	for i, body := range validCases {
		res = env.postTelemetry(t, body, nil)
		if res.status != http.StatusNoContent {
			t.Fatalf("valid case %d: status=%d body=%s", i, res.status, res.body)
		}
		if got := res.header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("valid case %d: Cache-Control = %q, want no-store", i, got)
		}
		if len(res.body) != 0 {
			t.Errorf("valid case %d: 204 response has body %q", i, res.body)
		}
	}
}

func TestTelemetryRateAndBodyLimits(t *testing.T) {
	env := newTestEnv(t, nil)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }

	// Body limit is 4 KiB.
	oversized := telemetryMapWith(map[string]any{"junk": strings.Repeat("x", 5000)})
	res := env.postTelemetry(t, oversized, map[string]string{"X-Real-IP": "198.51.100.1"})
	expectError(t, res.status, res.body, http.StatusRequestEntityTooLarge, "payload_too_large")

	// 120 requests/minute per IP.
	body := telemetryMapWith(map[string]any{"installId": "second-install-id-1234"})
	headers := map[string]string{"X-Real-IP": "203.0.113.5"}
	for i := 0; i < telemetryRatePerMinute; i++ {
		res = env.postTelemetry(t, body, headers)
		if res.status != http.StatusNoContent {
			t.Fatalf("request %d: status=%d body=%s, want 204", i, res.status, res.body)
		}
	}
	res = env.postTelemetry(t, body, headers)
	expectError(t, res.status, res.body, http.StatusTooManyRequests, "rate_limited")
	retryHeader := res.header.Get("Retry-After")
	retry, err := strconv.Atoi(retryHeader)
	if err != nil || retry < 1 {
		t.Errorf("Retry-After = %q, want positive integer seconds", retryHeader)
	}
	if got := res.header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("429 Cache-Control = %q, want no-store", got)
	}

	// Another IP is unaffected while the first is limited.
	res = env.postTelemetry(t, body, map[string]string{"X-Real-IP": "203.0.113.6"})
	if res.status != http.StatusNoContent {
		t.Fatalf("other IP status=%d body=%s, want 204", res.status, res.body)
	}

	// After the window slides, the first IP is allowed again.
	now = now.Add(time.Minute + time.Second)
	res = env.postTelemetry(t, body, headers)
	if res.status != http.StatusNoContent {
		t.Fatalf("after window status=%d body=%s, want 204", res.status, res.body)
	}
}

func TestTelemetryStorageHashIdempotencyAndMigration(t *testing.T) {
	env := newTestEnv(t, nil)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }

	installID := "22222222-2222-4222-8222-222222222222"
	// Include an unknown field; it must be ignored rather than stored.
	body := telemetryMapWith(map[string]any{"installId": installID, "unknown": "ignored-value"})
	headers := map[string]string{
		"X-Real-IP":  "198.51.100.7",
		"User-Agent": "MyToken/6.6.0 (Mac OS X 26.1)",
	}
	res := env.postTelemetry(t, body, headers)
	if res.status != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", res.status, res.body)
	}

	installKey := expectInstallKey(installID)
	if installKey != analyticsKeyForInstall(installID) {
		t.Fatalf("install key mismatch: test=%s code=%s", installKey, analyticsKeyForInstall(installID))
	}

	installsPath := filepath.Join(env.cfg.DataDir, "analytics", "installs", "mytoken.json")
	dailyPath := filepath.Join(env.cfg.DataDir, "analytics", "daily", "mytoken", "2026-06-01.json")

	installsData, err := os.ReadFile(installsPath)
	if err != nil {
		t.Fatalf("read installs file: %v", err)
	}
	var installsDoc analyticsInstallsFile
	if err := json.Unmarshal(installsData, &installsDoc); err != nil {
		t.Fatalf("decode installs file: %v", err)
	}
	if installsDoc.SchemaVersion != 1 || len(installsDoc.Installs) != 1 {
		t.Fatalf("installs doc = %+v", installsDoc)
	}
	rec, ok := installsDoc.Installs[installKey]
	if !ok {
		t.Fatalf("installs doc missing hashed key %s: %+v", installKey, installsDoc.Installs)
	}
	if rec.Platform != "mac" || rec.Arch != "arm64" || rec.OSVersion != "26.1" || rec.Locale != "zh-CN" ||
		rec.FirstVersion != "6.6.0" || rec.LastVersion != "6.6.0" ||
		rec.FirstSeen != "2026-06-01T12:00:00Z" || rec.LastSeen != "2026-06-01T12:00:00Z" {
		t.Errorf("install record = %+v", rec)
	}

	// Hashing + privacy: plaintext installId, IP and UA never reach disk.
	for _, forbidden := range []string{installID, "198.51.100.7", "MyToken/6.6.0"} {
		if bytes.Contains(installsData, []byte(forbidden)) {
			t.Errorf("installs file contains forbidden plaintext %q", forbidden)
		}
	}
	dailyData, err := os.ReadFile(dailyPath)
	if err != nil {
		t.Fatalf("read daily file: %v", err)
	}
	if bytes.Contains(dailyData, []byte(installID)) {
		t.Error("daily file contains plaintext installId")
	}
	var dailyDoc analyticsDailyFile
	if err := json.Unmarshal(dailyData, &dailyDoc); err != nil {
		t.Fatalf("decode daily file: %v", err)
	}
	if dailyDoc.SchemaVersion != 1 || dailyDoc.Date != "2026-06-01" || len(dailyDoc.Active) != 1 ||
		dailyDoc.Active[installKey] != "6.6.0" || len(dailyDoc.Updates) != 0 {
		t.Errorf("daily doc = %+v", dailyDoc)
	}
	if len(dailyDoc.Downloads) != 0 || len(dailyDoc.Checks) != 0 {
		t.Errorf("unexpected downloads/checks in fresh daily doc: %+v", dailyDoc)
	}

	// Logs never contain the installId, client IP or User-Agent.
	logs := env.logs.String()
	for _, forbidden := range []string{installID, "198.51.100.7", "MyToken/6.6.0"} {
		if strings.Contains(logs, forbidden) {
			t.Errorf("logs contain forbidden plaintext %q", forbidden)
		}
	}

	// File and directory modes.
	if info, err := os.Stat(installsPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("installs file mode = %v err=%v, want 0600", info, err)
	}
	if info, err := os.Stat(dailyPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("daily file mode = %v err=%v, want 0600", info, err)
	}
	if info, err := os.Stat(filepath.Join(env.cfg.DataDir, "analytics")); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("analytics dir mode = %v err=%v, want 0700", info, err)
	}

	// Same key, same version: idempotent upsert, no update event.
	now = time.Date(2026, 6, 1, 13, 0, 0, 0, time.UTC)
	res = env.postTelemetry(t, body, map[string]string{"X-Real-IP": "198.51.100.7"})
	if res.status != http.StatusNoContent {
		t.Fatalf("idempotent status=%d body=%s", res.status, res.body)
	}
	installsDoc = readInstallsDoc(t, installsPath)
	if len(installsDoc.Installs) != 1 {
		t.Fatalf("installs after idempotent = %+v", installsDoc.Installs)
	}
	rec = installsDoc.Installs[installKey]
	if rec.FirstSeen != "2026-06-01T12:00:00Z" || rec.LastSeen != "2026-06-01T13:00:00Z" {
		t.Errorf("install after idempotent = %+v", rec)
	}
	dailyDoc = readDailyDoc(t, dailyPath)
	if len(dailyDoc.Updates) != 0 || dailyDoc.Active[installKey] != "6.6.0" {
		t.Errorf("daily after idempotent = %+v", dailyDoc)
	}

	// Version migration appends exactly one update event and records the new
	// active version.
	now = time.Date(2026, 6, 2, 1, 0, 0, 0, time.UTC) // 09:00 UTC+8 June 2
	migrated := telemetryMapWith(map[string]any{"installId": installID, "appVersion": "6.7.0", "versionCode": "6700"})
	res = env.postTelemetry(t, migrated, nil)
	if res.status != http.StatusNoContent {
		t.Fatalf("migration status=%d body=%s", res.status, res.body)
	}
	installsDoc = readInstallsDoc(t, installsPath)
	rec = installsDoc.Installs[installKey]
	if rec.FirstVersion != "6.6.0" || rec.LastVersion != "6.7.0" || rec.FirstSeen != "2026-06-01T12:00:00Z" ||
		rec.LastSeen != "2026-06-02T01:00:00Z" {
		t.Errorf("install after migration = %+v", rec)
	}
	daily2Path := filepath.Join(env.cfg.DataDir, "analytics", "daily", "mytoken", "2026-06-02.json")
	dailyDoc = readDailyDoc(t, daily2Path)
	if dailyDoc.Active[installKey] != "6.7.0" {
		t.Errorf("migrated daily active = %+v", dailyDoc.Active)
	}
	if len(dailyDoc.Updates) != 1 {
		t.Fatalf("updates after migration = %+v, want 1 event", dailyDoc.Updates)
	}
	ev := dailyDoc.Updates[0]
	if ev.From != "6.6.0" || ev.To != "6.7.0" || ev.Platform != "mac" || ev.Arch != "arm64" ||
		ev.At != "2026-06-02T01:00:00Z" || ev.VersionCode != 6700 || ev.InstallKey != installKey {
		t.Errorf("update event = %+v", ev)
	}
	againPath := dailyPath
	if raw, err := os.ReadFile(againPath); err != nil || bytes.Contains(raw, []byte(installID)) {
		t.Errorf("daily file contains installId or is unreadable: err=%v", err)
	}

	// Repeating the same new version does not append another event.
	now = time.Date(2026, 6, 2, 2, 0, 0, 0, time.UTC)
	res = env.postTelemetry(t, migrated, nil)
	if res.status != http.StatusNoContent {
		t.Fatalf("repeat status=%d body=%s", res.status, res.body)
	}
	dailyDoc = readDailyDoc(t, daily2Path)
	if len(dailyDoc.Updates) != 1 {
		t.Errorf("repeat appended update event: %+v", dailyDoc.Updates)
	}
	installsDoc = readInstallsDoc(t, installsPath)
	if installsDoc.Installs[installKey].LastSeen != "2026-06-02T02:00:00Z" {
		t.Errorf("lastSeen after repeat = %+v", installsDoc.Installs[installKey])
	}

	// Generic 16-character install id is a separate key.
	other := telemetryMapWith(map[string]any{
		"installId": "abcdefghijklmnop",
		"arch":      "x86_64",
		"locale":    "en-US",
	})
	res = env.postTelemetry(t, other, nil)
	if res.status != http.StatusNoContent {
		t.Fatalf("other install status=%d body=%s", res.status, res.body)
	}
	installsDoc = readInstallsDoc(t, installsPath)
	if len(installsDoc.Installs) != 2 {
		t.Errorf("installs keys = %d, want 2", len(installsDoc.Installs))
	}
	if _, ok := installsDoc.Installs[expectInstallKey("abcdefghijklmnop")]; !ok {
		t.Errorf("missing generic install key")
	}
}

func readInstallsDoc(t *testing.T, path string) analyticsInstallsFile {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var doc analyticsInstallsFile
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode %s: %v\n%s", path, err, data)
	}
	return doc
}

func readDailyDoc(t *testing.T, path string) analyticsDailyFile {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var doc analyticsDailyFile
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode %s: %v\n%s", path, err, data)
	}
	return doc
}

func TestTelemetryUTCPlus8DayBoundary(t *testing.T) {
	env := newTestEnv(t, nil)
	now := time.Date(2026, 6, 1, 15, 59, 0, 0, time.UTC) // 23:59 UTC+8 June 1
	env.svc.now = func() time.Time { return now }

	body := telemetryMapWith(nil)
	res := env.postTelemetry(t, body, nil)
	if res.status != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", res.status, res.body)
	}
	dailyDir := filepath.Join(env.cfg.DataDir, "analytics", "daily", "mytoken")
	if _, err := os.Stat(filepath.Join(dailyDir, "2026-06-01.json")); err != nil {
		t.Fatalf("June 1 daily file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dailyDir, "2026-06-02.json")); !os.IsNotExist(err) {
		t.Fatalf("June 2 daily file unexpectedly exists: %v", err)
	}

	// 16:01 UTC is 00:01 UTC+8 on June 2.
	now = time.Date(2026, 6, 1, 16, 1, 0, 0, time.UTC)
	res = env.postTelemetry(t, body, nil)
	if res.status != http.StatusNoContent {
		t.Fatalf("second status=%d body=%s", res.status, res.body)
	}
	if _, err := os.Stat(filepath.Join(dailyDir, "2026-06-02.json")); err != nil {
		t.Fatalf("June 2 daily file missing: %v", err)
	}
	key := expectInstallKey("11111111-1111-4111-8111-111111111111")
	j1 := readDailyDoc(t, filepath.Join(dailyDir, "2026-06-01.json"))
	j2 := readDailyDoc(t, filepath.Join(dailyDir, "2026-06-02.json"))
	if len(j1.Active) != 1 || len(j2.Active) != 1 || j1.Active[key] != "6.6.0" || j2.Active[key] != "6.6.0" {
		t.Errorf("day boundary active maps: j1=%+v j2=%+v", j1.Active, j2.Active)
	}
	if len(j2.Updates) != 0 {
		t.Errorf("same version across day boundary produced update event: %+v", j2.Updates)
	}
	installs := readInstallsDoc(t, filepath.Join(env.cfg.DataDir, "analytics", "installs", "mytoken.json"))
	rec := installs.Installs[key]
	if rec.FirstSeen != "2026-06-01T15:59:00Z" || rec.LastSeen != "2026-06-01T16:01:00Z" {
		t.Errorf("boundary install record = %+v", rec)
	}

	resp := env.svc.ComputeAnalytics("mytoken", 2)
	if len(resp.Daily) != 2 || resp.Daily[0].Date != "2026-06-01" || resp.Daily[1].Date != "2026-06-02" {
		t.Fatalf("daily = %+v", resp.Daily)
	}
	if resp.Daily[0].Active != 1 || resp.Daily[1].Active != 1 {
		t.Errorf("daily active counts = %+v", resp.Daily)
	}
	if resp.Totals.ActiveInstalls["1d"] != 1 || resp.Totals.ActiveInstalls["7d"] != 1 || resp.Totals.ActiveInstalls["30d"] != 1 {
		t.Errorf("activeInstalls = %+v", resp.Totals.ActiveInstalls)
	}
	if resp.Telemetry.LastHeartbeatAt == nil || *resp.Telemetry.LastHeartbeatAt != "2026-06-01T16:01:00Z" {
		t.Errorf("lastHeartbeatAt = %v", resp.Telemetry.LastHeartbeatAt)
	}
}

func TestAnalyticsRetentionCleanup(t *testing.T) {
	env := newTestEnv(t, nil)
	now := time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }
	today := analyticsDayKey(now)

	installsPath := filepath.Join(env.cfg.DataDir, "analytics", "installs", "mytoken.json")
	doc := newAnalyticsInstallsFile()
	doc.Installs["old"] = analyticsInstall{
		Platform: "mac", Arch: "arm64", FirstVersion: "6.0.0", FirstSeen: now.Add(-400 * 24 * time.Hour).Format(time.RFC3339),
		LastVersion: "6.0.0", LastSeen: now.Add(-366 * 24 * time.Hour).Format(time.RFC3339),
	}
	doc.Installs["boundary"] = analyticsInstall{
		Platform: "mac", Arch: "arm64", FirstVersion: "6.0.0", FirstSeen: now.Add(-366 * 24 * time.Hour).Format(time.RFC3339),
		LastVersion: "6.0.0", LastSeen: now.Add(-365 * 24 * time.Hour).Format(time.RFC3339),
	}
	doc.Installs["recent"] = analyticsInstall{
		Platform: "mac", Arch: "arm64", FirstVersion: "6.0.0", FirstSeen: now.Add(-30 * 24 * time.Hour).Format(time.RFC3339),
		LastVersion: "6.0.0", LastSeen: now.Add(-time.Hour).Format(time.RFC3339),
	}
	data, err := encodeAnalyticsJSON(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installsPath, data, 0o600); err != nil {
		t.Fatal(err)
	}

	dailyDir := filepath.Join(env.cfg.DataDir, "analytics", "daily", "mytoken")
	if err := os.MkdirAll(dailyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldDate := addAnalyticsDays(today, -400)
	boundaryDate := addAnalyticsDays(today, -399)
	for _, date := range []string{oldDate, boundaryDate, today} {
		d := newAnalyticsDailyFile(date)
		raw, err := encodeAnalyticsJSON(d)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dailyDir, date+".json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	env.svc.runStartupAnalyticsCleanup()

	installs := readInstallsDoc(t, installsPath)
	if _, ok := installs.Installs["old"]; ok {
		t.Error("install older than 365 days was not removed")
	}
	if _, ok := installs.Installs["boundary"]; !ok {
		t.Error("install exactly 365 days old was removed")
	}
	if _, ok := installs.Installs["recent"]; !ok {
		t.Error("recent install was removed")
	}
	if _, err := os.Stat(filepath.Join(dailyDir, oldDate+".json")); !os.IsNotExist(err) {
		t.Errorf("daily file older than 400 days still exists: %v", err)
	}
	for _, date := range []string{boundaryDate, today} {
		if _, err := os.Stat(filepath.Join(dailyDir, date+".json")); err != nil {
			t.Errorf("daily file %s should be kept: %v", date, err)
		}
	}

	// Telemetry upserts also prune expired install records.
	doc = newAnalyticsInstallsFile()
	doc.Installs["stale"] = analyticsInstall{
		Platform: "mac", Arch: "arm64", FirstVersion: "6.0.0", FirstSeen: now.Add(-400 * 24 * time.Hour).Format(time.RFC3339),
		LastVersion: "6.0.0", LastSeen: now.Add(-366 * 24 * time.Hour).Format(time.RFC3339),
	}
	raw, _ := encodeAnalyticsJSON(doc)
	if err := os.WriteFile(installsPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	res := env.postTelemetry(t, telemetryMapWith(nil), nil)
	if res.status != http.StatusNoContent {
		t.Fatalf("telemetry status=%d body=%s", res.status, res.body)
	}
	installs = readInstallsDoc(t, installsPath)
	if _, ok := installs.Installs["stale"]; ok {
		t.Error("telemetry upsert did not prune expired install record")
	}
	if len(installs.Installs) != 1 {
		t.Errorf("installs after prune = %d, want 1", len(installs.Installs))
	}
}

func TestAnalyticsCorruptAndMissingFilesTolerance(t *testing.T) {
	env := newTestEnv(t, nil)
	now := time.Date(2026, 6, 15, 4, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }
	today := analyticsDayKey(now)

	installsPath := filepath.Join(env.cfg.DataDir, "analytics", "installs", "mytoken.json")
	dailyDir := filepath.Join(env.cfg.DataDir, "analytics", "daily", "mytoken")
	if err := os.MkdirAll(dailyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installsPath, []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dailyDir, today+".json"), []byte("not json at all"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Wrong schema version / mismatched date are also skipped.
	badDate := addAnalyticsDays(today, -2)
	wrong := newAnalyticsDailyFile(addAnalyticsDays(badDate, -1))
	rawWrong, _ := encodeAnalyticsJSON(wrong)
	if err := os.WriteFile(filepath.Join(dailyDir, badDate+".json"), rawWrong, 0o600); err != nil {
		t.Fatal(err)
	}
	// Invalid filename in the daily directory is ignored.
	if err := os.WriteFile(filepath.Join(dailyDir, "not-a-date.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	resp := env.svc.ComputeAnalytics("mytoken", 30)
	if resp.Telemetry.InstallsKnown != 0 || resp.Telemetry.LastHeartbeatAt != nil {
		t.Errorf("telemetry summary on corrupt installs = %+v", resp.Telemetry)
	}
	if len(resp.Daily) != 30 {
		t.Errorf("daily len = %d, want 30", len(resp.Daily))
	}
	if resp.Totals.ActiveInstalls["1d"] != 0 || resp.Totals.KnownInstalls != 0 {
		t.Errorf("totals on corrupt files = %+v", resp.Totals)
	}
	if resp.LatestVersions == nil || resp.Platforms == nil || resp.Adoption == nil {
		t.Errorf("expected non-nil empty structures on corrupt/no data: %+v", resp)
	}

	// Telemetry overwrites corrupt files with fresh valid data.
	res := env.postTelemetry(t, telemetryMapWith(nil), nil)
	if res.status != http.StatusNoContent {
		t.Fatalf("telemetry status=%d body=%s", res.status, res.body)
	}
	resp = env.svc.ComputeAnalytics("mytoken", 30)
	if resp.Telemetry.InstallsKnown != 1 || resp.Telemetry.LastHeartbeatAt == nil {
		t.Errorf("telemetry summary after recovery = %+v", resp.Telemetry)
	}
	if resp.Daily[len(resp.Daily)-1].Active != 1 {
		t.Errorf("today active after recovery = %d, want 1", resp.Daily[len(resp.Daily)-1].Active)
	}
	// A corrupt older file in the window still does not break queries.
	if err := os.WriteFile(filepath.Join(dailyDir, addAnalyticsDays(today, -1)+".json"), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	resp = env.svc.ComputeAnalytics("mytoken", 30)
	if resp.Totals.ActiveInstalls["1d"] != 1 {
		t.Errorf("active 1d after corrupt older file = %d, want 1", resp.Totals.ActiveInstalls["1d"])
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return data
}

func TestTelemetryRegistryProductAndServeStaticDisabled(t *testing.T) {
	env := adminEnv(t, nil)
	fixed := time.Date(2026, 6, 15, 4, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return fixed }
	authHeader := map[string]string{"Authorization": "Bearer " + testAdminToken}

	// A registry product (not in DIST_TOKENS) is accepted by telemetry and
	// analytics just like an env product.
	createBody := map[string]any{"product": "newapp", "name": "New App"}
	res := env.apiReq(t, http.MethodPost, "/api/v1/admin/products", bytes.NewReader(mustJSON(t, createBody)), "application/json", nil, authHeader)
	if res.status != http.StatusCreated {
		t.Fatalf("create product status=%d body=%s", res.status, res.body)
	}
	res = env.postTelemetry(t, telemetryMapWith(map[string]any{"product": "newapp"}), nil)
	if res.status != http.StatusNoContent {
		t.Fatalf("telemetry for registry product status=%d body=%s", res.status, res.body)
	}
	res = env.apiReq(t, http.MethodGet, "/api/v1/admin/products/newapp/analytics", nil, "", nil, authHeader)
	if res.status != http.StatusOK {
		t.Fatalf("analytics for registry product status=%d body=%s", res.status, res.body)
	}
	var resp AnalyticsResponse
	if err := json.Unmarshal(res.body, &resp); err != nil {
		t.Fatalf("decode analytics: %v", err)
	}
	if resp.Product != "newapp" || resp.Telemetry.InstallsKnown != 1 || resp.Totals.ActiveInstalls["1d"] != 1 {
		t.Errorf("registry analytics = %+v", resp)
	}

	// The env product "other" is also valid.
	res = env.postTelemetry(t, telemetryMapWith(map[string]any{"product": "other"}), nil)
	if res.status != http.StatusNoContent {
		t.Fatalf("telemetry for other env product status=%d body=%s", res.status, res.body)
	}

	// With DIST_SERVE_STATIC=false the Go server does not handle /files or
	// /manifests, so those requests 404 and are not counted; telemetry and
	// analytics still work.
	env2 := newTestEnv(t, func(c *config.Config) { c.ServeStatic = false })
	env2.svc.now = func() time.Time { return fixed }
	data := []byte("installer bytes")
	if status, _, body := publishFiles(t, env2, testTokenMyToken, macManifest("1.0.0", assetFor("arm64", "MyToken-1.0.0-arm64.dmg", data)), data); status != http.StatusCreated {
		t.Fatalf("publish status=%d body=%s", status, body)
	}
	if status, _, _ := env2.get("/files/mytoken/mac/1.0.0/MyToken-1.0.0-arm64.dmg"); status != http.StatusNotFound {
		t.Errorf("static file status with ServeStatic=false = %d, want 404", status)
	}
	if status, _, _ := env2.get("/manifests/mytoken/mac/stable/latest.json"); status != http.StatusNotFound {
		t.Errorf("manifest status with ServeStatic=false = %d, want 404", status)
	}
	res = env2.postTelemetry(t, telemetryMapWith(nil), nil)
	if res.status != http.StatusNoContent {
		t.Fatalf("telemetry with ServeStatic=false status=%d body=%s", res.status, res.body)
	}
	resp = env2.svc.ComputeAnalytics("mytoken", 30)
	if len(resp.Downloads) != 0 || len(resp.Checks) != 0 || resp.Totals.Downloads != 0 || resp.Totals.Checks != 0 {
		t.Errorf("counts recorded while ServeStatic=false: %+v %+v", resp.Downloads, resp.Checks)
	}
	if resp.Telemetry.InstallsKnown != 1 {
		t.Errorf("telemetry with ServeStatic=false not recorded: %+v", resp.Telemetry)
	}
}
