package publish

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/auth"
	"github.com/dick86114/app-update-platform/server/internal/config"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

func decodeHistory(t *testing.T, raw []byte) History {
	t.Helper()
	var h History
	if err := json.Unmarshal(raw, &h); err != nil {
		t.Fatalf("decode history %q: %v", raw, err)
	}
	return h
}

func (e *testEnv) history(product, platform, channel string) (History, []byte) {
	e.t.Helper()
	raw := e.readFile("manifests", product, platform, channel, "history.json")
	return decodeHistory(e.t, raw), raw
}

func assertHistoryReleases(t *testing.T, h History, manifests ...manifest.Manifest) {
	t.Helper()
	if len(h.Releases) != len(manifests) {
		t.Fatalf("history releases = %d, want %d: %+v", len(h.Releases), len(manifests), h.Releases)
	}
	for i, m := range manifests {
		got := h.Releases[i]
		if got.Version != m.Version || got.VersionCode != m.VersionCode || got.PublishedAt != m.PublishedAt ||
			got.Notes != m.Notes || got.Mandatory != m.Mandatory || got.ReleasePageURL != m.ReleasePageURL {
			t.Errorf("history release[%d] = %+v, want manifest %+v", i, got, m)
		}
		if !equalStringPtr(got.MinSupportedVersion, m.MinSupportedVersion) {
			t.Errorf("history release[%d] minSupportedVersion = %v, want %v", i, got.MinSupportedVersion, m.MinSupportedVersion)
		}
	}
}

func assertHistorySchemaKeys(t *testing.T, raw []byte) {
	t.Helper()
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("decode history top-level: %v", err)
	}
	wantTop := []string{"schemaVersion", "product", "platform", "channel", "generatedAt", "releases"}
	if len(top) != len(wantTop) {
		t.Errorf("history top-level has %d keys, want %d: %v", len(top), len(wantTop), top)
	}
	for _, k := range wantTop {
		if _, ok := top[k]; !ok {
			t.Errorf("history missing top-level key %q", k)
		}
	}
	var rels []map[string]json.RawMessage
	if err := json.Unmarshal(top["releases"], &rels); err != nil {
		t.Fatalf("decode history releases: %v", err)
	}
	wantRel := []string{"version", "versionCode", "publishedAt", "notes", "mandatory", "minSupportedVersion", "releasePageURL"}
	for i, rel := range rels {
		if len(rel) != len(wantRel) {
			t.Errorf("release[%d] has %d keys, want %d: %v", i, len(rel), len(wantRel), rel)
		}
		for _, k := range wantRel {
			if _, ok := rel[k]; !ok {
				t.Errorf("release[%d] missing key %q", i, k)
			}
		}
		for _, forbidden := range []string{"assets", "assets[]"} {
			if _, ok := rel[forbidden]; ok {
				t.Errorf("release[%d] must not contain %q", i, forbidden)
			}
		}
	}
}

// TestHistoryGeneratedOnPublish verifies that publishing builds history.json
// for the affected channel: per-platform release lists, field mapping from
// manifests, semver-descending order (not publish or lexical order), JSON
// formatting and the absence of assets.
func TestHistoryGeneratedOnPublish(t *testing.T) {
	env := newTestEnv(t, nil)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }

	data58 := []byte("mac 6.5.8 payload")
	m58 := macManifest("6.5.8", assetFor("arm64", "MyToken-6.5.8-arm64.dmg", data58))
	m58.Notes = "mac 6.5.8 notes & <b>tag</b>\nsecond line"
	m58.Mandatory = true
	m58.MinSupportedVersion = strPtr("6.0.0")
	m58.ReleasePageURL = "https://github.com/dick86114/MyToken/releases/tag/v6.5.8"
	if status, _, body := publishFiles(t, env, testTokenMyToken, m58, data58); status != 201 {
		t.Fatalf("publish 6.5.8 status=%d body=%s", status, body)
	}

	now = now.Add(2 * time.Hour) // 12:00
	data510 := []byte("mac 6.5.10 payload")
	m510 := macManifest("6.5.10", assetFor("arm64", "MyToken-6.5.10-arm64.dmg", data510))
	m510.Notes = "mac 6.5.10 notes"
	if status, _, body := publishFiles(t, env, testTokenMyToken, m510, data510); status != 201 {
		t.Fatalf("publish 6.5.10 status=%d body=%s", status, body)
	}

	// Historical publish: included in history even though it does not move
	// latest.json, and published between the two versions above.
	now = time.Date(2026, 12, 23, 11, 0, 0, 0, time.UTC)
	data59 := []byte("mac 6.5.9 payload")
	m59 := macManifest("6.5.9", assetFor("arm64", "MyToken-6.5.9-arm64.dmg", data59))
	m59.Notes = "mac 6.5.9 notes"
	m59.MinSupportedVersion = strPtr("6.1.0")
	m59.ReleasePageURL = "https://github.com/dick86114/MyToken/releases/tag/v6.5.9"
	m59.Historical = true
	if status, _, body := publishFiles(t, env, testTokenMyToken, m59, data59); status != 201 {
		t.Fatalf("publish 6.5.9 historical status=%d body=%s", status, body)
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "6.5.10" {
		t.Fatalf("latest version = %q, want 6.5.10", got.Version)
	}

	h, raw := env.history("mytoken", "mac", "stable")
	if h.SchemaVersion != 1 || h.Product != "mytoken" || h.Platform != "mac" || h.Channel != "stable" {
		t.Errorf("history envelope = %+v", h)
	}
	if h.GeneratedAt != "2026-12-23T11:00:00Z" {
		t.Errorf("history generatedAt = %q, want 2026-12-23T11:00:00Z", h.GeneratedAt)
	}
	// Semver descending: 6.5.10 > 6.5.9 > 6.5.8 (lexicographic would differ).
	wantOrder := []manifest.Manifest{
		env.versionManifest("mytoken", "mac", "stable", "6.5.10"),
		env.versionManifest("mytoken", "mac", "stable", "6.5.9"),
		env.versionManifest("mytoken", "mac", "stable", "6.5.8"),
	}
	assertHistoryReleases(t, h, wantOrder...)
	if h.Releases[0].PublishedAt != "2026-12-23T12:00:00Z" || h.Releases[1].PublishedAt != "2026-12-23T11:00:00Z" || h.Releases[2].PublishedAt != "2026-12-23T10:00:00Z" {
		t.Errorf("publishedAt values not preserved: %+v", h.Releases)
	}
	if h.Releases[0].MinSupportedVersion != nil || h.Releases[0].ReleasePageURL != "" {
		t.Errorf("release[0] optional fields = %+v", h.Releases[0])
	}
	if h.Releases[2].MinSupportedVersion == nil || *h.Releases[2].MinSupportedVersion != "6.0.0" ||
		!h.Releases[2].Mandatory || h.Releases[2].ReleasePageURL != m58.ReleasePageURL {
		t.Errorf("release[2] metadata = %+v", h.Releases[2])
	}

	// JSON formatting matches manifest.Marshal: 2-space indent, trailing
	// newline, HTML escaping disabled.
	if !bytes.HasSuffix(raw, []byte("\n")) {
		t.Error("history.json does not end with a newline")
	}
	wantPrefix := "{\n  \"schemaVersion\": 1,\n  \"product\": \"mytoken\",\n  \"platform\": \"mac\",\n  \"channel\": \"stable\",\n  \"generatedAt\": \"2026-12-23T11:00:00Z\",\n  \"releases\": [\n    {\n      \"version\": \"6.5.10\",\n"
	if !strings.HasPrefix(string(raw), wantPrefix) {
		t.Errorf("history.json prefix mismatch:\n%s", raw)
	}
	if !strings.Contains(string(raw), `"notes": "mac 6.5.8 notes & <b>tag</b>\nsecond line"`) {
		t.Errorf("notes not kept readable/unescaped in history.json:\n%s", raw)
	}
	if strings.Contains(string(raw), `\u003c`) || strings.Contains(string(raw), `\u0026`) {
		t.Errorf("history.json HTML-escaped notes:\n%s", raw)
	}
	if !strings.Contains(string(raw), `"minSupportedVersion": null`) || !strings.Contains(string(raw), `"releasePageURL": ""`) {
		t.Errorf("history.json missing null/empty optional fields:\n%s", raw)
	}
	assertHistorySchemaKeys(t, raw)

	info, err := os.Stat(filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "history.json"))
	if err != nil {
		t.Fatalf("stat history.json: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("history.json mode = %o, want 0644", info.Mode().Perm())
	}

	// Android has its own history with versionCode and fields.
	now = time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)
	andData58 := []byte("android 6.5.8 payload")
	and58 := androidManifest("6.5.8", 60508, "MyToken-6.5.8-android.apk", andData58)
	if status, _, body := publishFiles(t, env, testTokenMyToken, and58, andData58); status != 201 {
		t.Fatalf("android publish status=%d body=%s", status, body)
	}
	andData66 := []byte("android 6.6.0 payload")
	and66 := androidManifest("6.6.0", 60600, "MyToken-6.6.0-android.apk", andData66)
	and66.Notes = "android 6.6.0 notes"
	and66.Mandatory = true
	and66.MinSupportedVersion = strPtr("6.5.8")
	if status, _, body := publishFiles(t, env, testTokenMyToken, and66, andData66); status != 201 {
		t.Fatalf("android publish 6.6.0 status=%d body=%s", status, body)
	}
	ah, araw := env.history("mytoken", "android", "stable")
	if ah.SchemaVersion != 1 || ah.Product != "mytoken" || ah.Platform != "android" || ah.Channel != "stable" {
		t.Errorf("android history envelope = %+v", ah)
	}
	if ah.GeneratedAt != "2026-12-23T13:00:00Z" {
		t.Errorf("android history generatedAt = %q", ah.GeneratedAt)
	}
	assertHistoryReleases(t, ah,
		env.versionManifest("mytoken", "android", "stable", "6.6.0"),
		env.versionManifest("mytoken", "android", "stable", "6.5.8"),
	)
	if ah.Releases[0].VersionCode != 60600 || ah.Releases[1].VersionCode != 60508 {
		t.Errorf("android versionCode values = %d, %d", ah.Releases[0].VersionCode, ah.Releases[1].VersionCode)
	}
	assertHistorySchemaKeys(t, araw)

	// Mac history content is unaffected by the Android publish (only
	// generatedAt refreshes because every channel of the product is rebuilt).
	mh, _ := env.history("mytoken", "mac", "stable")
	assertHistoryReleases(t, mh, wantOrder...)

	// Beta channel keeps its own history and never leaks into stable.
	betaData := []byte("mac beta payload")
	betaM := macManifest("6.7.0-beta.1", assetFor("arm64", "MyToken-6.7.0-beta.1-arm64.dmg", betaData))
	betaM.Channel = "beta"
	betaM.Notes = "BETA-ONLY-NOTES"
	if status, _, body := publishFiles(t, env, testTokenMyToken, betaM, betaData); status != 201 {
		t.Fatalf("beta publish status=%d body=%s", status, body)
	}
	bh, _ := env.history("mytoken", "mac", "beta")
	if bh.Channel != "beta" || len(bh.Releases) != 1 || bh.Releases[0].Version != "6.7.0-beta.1" || bh.Releases[0].Notes != "BETA-ONLY-NOTES" {
		t.Errorf("beta history = %+v", bh)
	}
	mh, _ = env.history("mytoken", "mac", "stable")
	assertHistoryReleases(t, mh, wantOrder...)

	// latest.json is unchanged in schema/content by history generation.
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "6.5.10" || got.Notes != m510.Notes {
		t.Errorf("latest.json changed unexpectedly: %+v", got)
	}
}

// TestHistoryEmptyReleases verifies that existing channel directories with no
// valid versions (empty, or containing only ignored/corrupt files) still get a
// history.json with an empty releases array.
func TestHistoryEmptyReleases(t *testing.T) {
	env := newTestEnv(t, nil)
	env.svc.now = func() time.Time { return time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC) }

	// No stable directory at all (only beta was published): stable has no
	// history.json, beta does.
	betaData := []byte("beta payload")
	betaM := macManifest("1.0.0-beta.1", assetFor("arm64", "MyToken-1.0.0-beta.1-arm64.dmg", betaData))
	betaM.Channel = "beta"
	if status, _, body := publishFiles(t, env, testTokenMyToken, betaM, betaData); status != 201 {
		t.Fatalf("beta publish status=%d body=%s", status, body)
	}
	if _, err := os.Stat(filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "history.json")); !os.IsNotExist(err) {
		t.Errorf("stable history.json should not exist without a stable directory: err=%v", err)
	}

	// An existing empty channel directory gets releases: [].
	emptyDir := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "android", "stable")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := env.svc.regenerateHistories("mytoken"); err != nil {
		t.Fatalf("regenerateHistories: %v", err)
	}
	h, raw := env.history("mytoken", "android", "stable")
	if h.Releases == nil || len(h.Releases) != 0 {
		t.Errorf("empty channel releases = %#v, want empty non-nil slice", h.Releases)
	}
	if h.GeneratedAt != "2026-12-24T02:00:00Z" {
		t.Errorf("empty channel generatedAt = %q", h.GeneratedAt)
	}
	if !strings.Contains(string(raw), "\"releases\": []") {
		t.Errorf("empty channel history.json = %s, want releases: []", raw)
	}

	// A channel with only corrupt/invalid version files also gets releases: [].
	corruptDir := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "preview", "versions")
	if err := os.MkdirAll(corruptDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(corruptDir, "1.0.0.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(corruptDir, "notaversion.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := env.svc.regenerateHistories("mytoken"); err != nil {
		t.Fatalf("regenerateHistories: %v", err)
	}
	ph, praw := env.history("mytoken", "mac", "preview")
	if len(ph.Releases) != 0 || !strings.Contains(string(praw), "\"releases\": []") {
		t.Errorf("corrupt-only channel history = %s", praw)
	}
	if !strings.Contains(env.logs.String(), "skipping corrupt version manifest") {
		t.Error("expected warning for corrupt version manifest")
	}
}

// TestHistoryCapAt100 verifies that history.json is truncated to the 100
// newest releases sorted by semantic version descending.
func TestHistoryCapAt100(t *testing.T) {
	env := newTestEnv(t, nil)
	env.svc.now = func() time.Time { return time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC) }

	versionsDir := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions")
	if err := os.MkdirAll(versionsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 105; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		m := diskManifest("mytoken", "mac", "stable", version, 0, "notes "+version)
		data, err := manifest.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(versionsDir, version+".json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.svc.regenerateHistory("mytoken", "mac", "stable"); err != nil {
		t.Fatalf("regenerateHistory: %v", err)
	}
	h, raw := env.history("mytoken", "mac", "stable")
	if len(h.Releases) != maxHistoryIndexEntries {
		t.Fatalf("history releases = %d, want %d", len(h.Releases), maxHistoryIndexEntries)
	}
	if h.Releases[0].Version != "1.0.104" || h.Releases[99].Version != "1.0.5" {
		t.Errorf("history cap boundaries = first %q last %q, want 1.0.104 / 1.0.5", h.Releases[0].Version, h.Releases[99].Version)
	}
	for i := 1; i < len(h.Releases); i++ {
		if manifest.CompareVersions(h.Releases[i-1].Version, h.Releases[i].Version) <= 0 {
			t.Fatalf("history not sorted semver descending at %d: %q then %q", i, h.Releases[i-1].Version, h.Releases[i].Version)
		}
	}
	for _, old := range []string{"1.0.0", "1.0.4"} {
		if strings.Contains(string(raw), `"version": "`+old+`"`) {
			t.Errorf("history still contains truncated version %s", old)
		}
	}
	assertHistorySchemaKeys(t, raw)
}

// TestBuildHistory exercises buildHistory directly: semver sorting, cap,
// non-mutation of the input, UTC normalization of generatedAt, empty releases
// and formatting.
func TestBuildHistory(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	generated := time.Date(2026, 12, 24, 10, 30, 0, 0, loc)
	minSupported := "6.0.0"
	manifests := []manifest.Manifest{
		diskManifest("mytoken", "mac", "stable", "1.0.2", 0, "notes 2"),
		diskManifest("mytoken", "mac", "stable", "1.0.10", 0, "notes 10"),
		diskManifest("mytoken", "mac", "stable", "2.0.0-beta.1", 0, "beta notes"),
		diskManifest("mytoken", "mac", "stable", "2.0.0", 0, "release notes"),
		diskManifest("mytoken", "mac", "stable", "1.0.1", 0, "notes 1"),
	}
	manifests[0].MinSupportedVersion = &minSupported
	manifests[0].Mandatory = true
	manifests[0].ReleasePageURL = "https://example.com/r/1.0.2"
	originalOrder := append([]manifest.Manifest(nil), manifests...)

	h := buildHistory("mytoken", "mac", "stable", manifests, generated)
	if h.SchemaVersion != 1 || h.Product != "mytoken" || h.Platform != "mac" || h.Channel != "stable" {
		t.Errorf("buildHistory envelope = %+v", h)
	}
	if h.GeneratedAt != "2026-12-24T02:30:00Z" {
		t.Errorf("generatedAt = %q, want UTC 2026-12-24T02:30:00Z", h.GeneratedAt)
	}
	wantVersions := []string{"2.0.0", "2.0.0-beta.1", "1.0.10", "1.0.2", "1.0.1"}
	if len(h.Releases) != len(wantVersions) {
		t.Fatalf("releases = %d, want %d", len(h.Releases), len(wantVersions))
	}
	for i, want := range wantVersions {
		if h.Releases[i].Version != want {
			t.Errorf("release[%d].version = %q, want %q", i, h.Releases[i].Version, want)
		}
	}
	if h.Releases[3].Mandatory != true || h.Releases[3].MinSupportedVersion == nil || *h.Releases[3].MinSupportedVersion != "6.0.0" ||
		h.Releases[3].ReleasePageURL != "https://example.com/r/1.0.2" {
		t.Errorf("release[3] metadata = %+v", h.Releases[3])
	}
	if h.Releases[0].Mandatory || h.Releases[0].MinSupportedVersion != nil || h.Releases[0].ReleasePageURL != "" {
		t.Errorf("release[0] defaults = %+v", h.Releases[0])
	}
	if !reflect.DeepEqual(manifests, originalOrder) {
		t.Error("buildHistory mutated its input slice")
	}

	// Empty input still encodes releases: [].
	empty := buildHistory("other", "android", "stable", nil, generated)
	emptyRaw, err := marshalHistory(empty)
	if err != nil {
		t.Fatalf("marshalHistory: %v", err)
	}
	if empty.Releases == nil || len(empty.Releases) != 0 {
		t.Errorf("empty history releases = %#v", empty.Releases)
	}
	if !strings.Contains(string(emptyRaw), "\"releases\": []") {
		t.Errorf("empty history JSON = %s", emptyRaw)
	}
	if !bytes.HasSuffix(emptyRaw, []byte("\n")) {
		t.Error("marshaled history missing trailing newline")
	}

	// 105 inputs are capped to the newest 100.
	many := make([]manifest.Manifest, 0, 105)
	for i := 0; i < 105; i++ {
		many = append(many, diskManifest("mytoken", "mac", "stable", fmt.Sprintf("3.0.%d", i), 0, "notes"))
	}
	capped := buildHistory("mytoken", "mac", "stable", many, generated)
	if len(capped.Releases) != 100 || capped.Releases[0].Version != "3.0.104" || capped.Releases[99].Version != "3.0.5" {
		t.Errorf("capped history = len %d first %q last %q", len(capped.Releases), capped.Releases[0].Version, capped.Releases[len(capped.Releases)-1].Version)
	}
}

// TestHistoryUpdatesOnReleasePatch verifies that PATCH edits to release
// metadata (notes, mandatory, minSupportedVersion, releasePageURL) are
// reflected in history.json, including clearing optional fields and patching
// non-latest versions.
func TestHistoryUpdatesOnReleasePatch(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)
	now := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }

	data58 := []byte("mac 6.5.8 payload")
	m58 := macManifest("6.5.8", assetFor("arm64", "MyToken-6.5.8-arm64.dmg", data58))
	m58.Notes = "old 6.5.8 notes"
	mustPublish(t, env, m58, data58)
	data59 := []byte("mac 6.5.9 payload")
	m59 := macManifest("6.5.9", assetFor("arm64", "MyToken-6.5.9-arm64.dmg", data59))
	m59.Notes = "old 6.5.9 notes"
	m59.ReleasePageURL = "https://example.com/releases/v1"
	mustPublish(t, env, m59, data59)

	h, _ := env.history("mytoken", "mac", "stable")
	if h.GeneratedAt != "2026-12-24T02:00:00Z" || len(h.Releases) != 2 {
		t.Fatalf("initial history = %+v", h)
	}
	if h.Releases[0].Version != "6.5.9" || h.Releases[0].Notes != "old 6.5.9 notes" || h.Releases[0].Mandatory ||
		h.Releases[0].MinSupportedVersion != nil || h.Releases[0].ReleasePageURL != "https://example.com/releases/v1" {
		t.Errorf("initial 6.5.9 entry = %+v", h.Releases[0])
	}

	// Patch all editable metadata on the latest release.
	now = time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC)
	res := env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.9", map[string]any{
		"notes":               "patched notes\nline two & <b>tag</b>",
		"mandatory":           true,
		"minSupportedVersion": "6.1.0",
		"releasePageURL":      "https://example.com/releases/v2",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("PATCH status=%d body=%s", res.status, res.body)
	}
	h, raw := env.history("mytoken", "mac", "stable")
	if h.GeneratedAt != "2026-12-24T03:00:00Z" {
		t.Errorf("history generatedAt after patch = %q", h.GeneratedAt)
	}
	top := h.Releases[0]
	if top.Version != "6.5.9" || top.Notes != "patched notes\nline two & <b>tag</b>" || !top.Mandatory ||
		top.MinSupportedVersion == nil || *top.MinSupportedVersion != "6.1.0" || top.ReleasePageURL != "https://example.com/releases/v2" {
		t.Errorf("patched history entry = %+v", top)
	}
	if h.Releases[1].Version != "6.5.8" || h.Releases[1].Notes != "old 6.5.8 notes" || h.Releases[1].Mandatory ||
		h.Releases[1].MinSupportedVersion != nil || h.Releases[1].ReleasePageURL != "" {
		t.Errorf("untouched history entry = %+v", h.Releases[1])
	}
	if !strings.Contains(string(raw), `"notes": "patched notes\nline two & <b>tag</b>"`) {
		t.Errorf("patched notes missing/escaped in history.json:\n%s", raw)
	}
	if !strings.Contains(string(raw), `"minSupportedVersion": "6.1.0"`) {
		t.Errorf("patched minSupportedVersion missing in history.json:\n%s", raw)
	}
	assertHistorySchemaKeys(t, raw)

	// Clear optional fields.
	now = time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.9", map[string]any{
		"mandatory":           false,
		"minSupportedVersion": "",
		"releasePageURL":      "",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("clear PATCH status=%d body=%s", res.status, res.body)
	}
	h, raw = env.history("mytoken", "mac", "stable")
	top = h.Releases[0]
	if h.GeneratedAt != "2026-12-24T04:00:00Z" {
		t.Errorf("history generatedAt after clear = %q", h.GeneratedAt)
	}
	if top.Mandatory || top.MinSupportedVersion != nil || top.ReleasePageURL != "" {
		t.Errorf("cleared history entry = %+v", top)
	}
	if !strings.Contains(string(raw), `"minSupportedVersion": null`) || !strings.Contains(string(raw), `"releasePageURL": ""`) {
		t.Errorf("cleared fields not serialized as null/empty:\n%s", raw)
	}

	// Patching a non-latest release updates its history entry only.
	res = env.apiJSON(t, http.MethodPatch, "/api/v1/admin/products/mytoken/releases/mac/stable/6.5.8", map[string]any{
		"notes":     "patched historical notes",
		"mandatory": true,
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("historical PATCH status=%d body=%s", res.status, res.body)
	}
	h, _ = env.history("mytoken", "mac", "stable")
	if h.Releases[1].Version != "6.5.8" || h.Releases[1].Notes != "patched historical notes" || !h.Releases[1].Mandatory {
		t.Errorf("patched historical history entry = %+v", h.Releases[1])
	}
	if h.Releases[0].Version != "6.5.9" || h.Releases[0].Notes != "patched notes\nline two & <b>tag</b>" {
		t.Errorf("latest history entry changed by historical patch = %+v", h.Releases[0])
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "6.5.9" {
		t.Errorf("latest.json changed by patch: %q", got.Version)
	}
	env.assertTmpEmpty()
}

// TestHistorySurvivesRollbackProfileAndIcon verifies that rollback, profile
// updates and icon upload/removal each rebuild history.json without losing or
// altering release entries.
func TestHistorySurvivesRollbackProfileAndIcon(t *testing.T) {
	env := adminEnv(t, nil)
	cookie := env.mustLogin(t)
	now := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }

	data58 := []byte("mac 6.5.8 payload")
	m58 := macManifest("6.5.8", assetFor("arm64", "MyToken-6.5.8-arm64.dmg", data58))
	m58.Notes = "notes 6.5.8"
	m58.Mandatory = true
	m58.MinSupportedVersion = strPtr("6.0.0")
	m58.ReleasePageURL = "https://github.com/dick86114/MyToken/releases/tag/v6.5.8"
	mustPublish(t, env, m58, data58)
	data59 := []byte("mac 6.5.9 payload")
	m59 := macManifest("6.5.9", assetFor("arm64", "MyToken-6.5.9-arm64.dmg", data59))
	m59.Notes = "notes 6.5.9"
	mustPublish(t, env, m59, data59)

	h, _ := env.history("mytoken", "mac", "stable")
	if h.GeneratedAt != "2026-12-24T02:00:00Z" || len(h.Releases) != 2 {
		t.Fatalf("initial history = %+v", h)
	}
	baseline := append([]HistoryRelease(nil), h.Releases...)

	assertRebuilt := func(step string, wantTime string) {
		t.Helper()
		got, raw := env.history("mytoken", "mac", "stable")
		if got.GeneratedAt != wantTime {
			t.Errorf("%s: generatedAt = %q, want %q", step, got.GeneratedAt, wantTime)
		}
		if !reflect.DeepEqual(got.Releases, baseline) {
			t.Errorf("%s: history releases changed:\n got %+v\nwant %+v", step, got.Releases, baseline)
		}
		assertHistorySchemaKeys(t, raw)
	}

	// Rollback to 6.5.8: history keeps both versions, latest moves.
	now = time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC)
	res := env.apiJSON(t, http.MethodPost, "/api/v1/admin/products/mytoken/rollback", map[string]string{
		"platform": "mac", "channel": "stable", "version": "6.5.8",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("rollback status=%d body=%s", res.status, res.body)
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "6.5.8" {
		t.Fatalf("latest after rollback = %q", got.Version)
	}
	assertRebuilt("rollback", "2026-12-24T03:00:00Z")

	// Profile update.
	now = time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)
	res = env.apiJSON(t, http.MethodPut, "/api/v1/admin/products/mytoken/profile", map[string]string{
		"name":        "MyToken Studio",
		"tagline":     "把多个大模型服务的用量、余额和重置时间，收进 macOS 菜单栏。",
		"websiteURL":  "https://github.com/dick86114/MyToken",
		"releasesURL": "https://github.com/dick86114/MyToken/releases",
	}, []*http.Cookie{cookie})
	if res.status != 200 {
		t.Fatalf("profile update status=%d body=%s", res.status, res.body)
	}
	assertRebuilt("profile update", "2026-12-24T04:00:00Z")

	// Icon upload.
	now = time.Date(2026, 12, 24, 5, 0, 0, 0, time.UTC)
	pngData := testPNG(t, 64, 64)
	res = env.adminMultipart(t, "/api/v1/admin/products/mytoken/icon", cookie, adminMultipartOpts{
		fileName: "icon.png", fileData: pngData,
	})
	if res.status != 200 {
		t.Fatalf("icon upload status=%d body=%s", res.status, res.body)
	}
	assertRebuilt("icon upload", "2026-12-24T05:00:00Z")

	// Icon removal.
	now = time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC)
	res = env.apiReq(t, http.MethodDelete, "/api/v1/admin/products/mytoken/icon", nil, "", []*http.Cookie{cookie}, nil)
	if res.status != 200 {
		t.Fatalf("icon delete status=%d body=%s", res.status, res.body)
	}
	assertRebuilt("icon delete", "2026-12-24T06:00:00Z")
	env.assertTmpEmpty()
}

// TestHistorySkipsCorruptAndMismatchedManifests verifies that corrupt,
// unreadable, invalid-name and identity-mismatched version files are skipped
// with warnings while valid releases still appear in history.json and on the
// landing page.
func TestHistorySkipsCorruptAndMismatchedManifests(t *testing.T) {
	env := newTestEnv(t, nil)
	now := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }

	data58 := []byte("mac 6.5.8 payload")
	m58 := macManifest("6.5.8", assetFor("arm64", "MyToken-6.5.8-arm64.dmg", data58))
	mustPublish(t, env, m58, data58)
	data59 := []byte("mac 6.5.9 payload")
	m59 := macManifest("6.5.9", assetFor("arm64", "MyToken-6.5.9-arm64.dmg", data59))
	mustPublish(t, env, m59, data59)

	versionsDir := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "stable", "versions")
	valid59 := env.readFile("manifests", "mytoken", "mac", "stable", "versions", "6.5.9.json")
	writeVersion := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(versionsDir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Corrupt JSON.
	writeVersion("9.9.9.json", []byte("{not json"))
	// Valid JSON but identity fields do not match the path.
	writeVersion("9.9.8.json", valid59) // version 6.5.9 != filename 9.9.8
	productMismatch := env.versionManifest("mytoken", "mac", "stable", "6.5.9")
	productMismatch.Product = "other"
	productMismatch.Version = "9.9.7"
	if b, err := manifest.Marshal(productMismatch); err != nil {
		t.Fatal(err)
	} else {
		writeVersion("9.9.7.json", b)
	}
	channelMismatch := env.versionManifest("mytoken", "mac", "stable", "6.5.9")
	channelMismatch.Channel = "beta"
	channelMismatch.Version = "9.9.6"
	if b, err := manifest.Marshal(channelMismatch); err != nil {
		t.Fatal(err)
	} else {
		writeVersion("9.9.6.json", b)
	}
	platformMismatch := diskManifest("mytoken", "android", "stable", "9.9.5", 999, "android mismatch")
	if b, err := manifest.Marshal(platformMismatch); err != nil {
		t.Fatal(err)
	} else {
		writeVersion("9.9.5.json", b)
	}
	// Invalid filename and non-file entries are ignored.
	writeVersion("notaversion.json", valid59)
	writeVersion("9.9.4.txt", valid59)
	if err := os.Mkdir(filepath.Join(versionsDir, "9.9.3.json"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Trigger a full regeneration through a new publish.
	now = now.Add(time.Hour)
	data66 := []byte("mac 6.6.0 payload")
	m66 := macManifest("6.6.0", assetFor("arm64", "MyToken-6.6.0-arm64.dmg", data66))
	if status, _, body := publishFiles(t, env, testTokenMyToken, m66, data66); status != 201 {
		t.Fatalf("publish status=%d body=%s", status, body)
	}

	h, _ := env.history("mytoken", "mac", "stable")
	assertHistoryReleases(t, h,
		env.versionManifest("mytoken", "mac", "stable", "6.6.0"),
		env.versionManifest("mytoken", "mac", "stable", "6.5.9"),
		env.versionManifest("mytoken", "mac", "stable", "6.5.8"),
	)
	logs := env.logs.String()
	for _, want := range []string{
		"skipping corrupt version manifest",
		"skipping mismatched version manifest",
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs missing %q:\n%s", want, logs)
		}
	}
	for _, leaked := range []string{"9.9.9", "9.9.8", "9.9.7", "9.9.6", "9.9.5", "notaversion"} {
		if strings.Contains(string(env.readFile("manifests", "mytoken", "mac", "stable", "history.json")), `"version": "`+leaked+`"`) {
			t.Errorf("history contains skipped version %s", leaked)
		}
	}

	// The landing page shares the same scanning rules: it still lists valid
	// history versions and skips the bad files.
	html := env.landingHTML("mytoken")
	for _, want := range []string{"v6.5.9", "v6.5.8", "/manifests/mytoken/mac/stable/versions/6.5.9.json"} {
		if !strings.Contains(html, want) {
			t.Errorf("landing missing %q", want)
		}
	}
	for _, leaked := range []string{"9.9.9", "9.9.8", "9.9.7", "9.9.6", "9.9.5"} {
		if strings.Contains(html, leaked) {
			t.Errorf("landing contains skipped version %s", leaked)
		}
	}
}

// TestHistoryRegenerationAttemptsAllChannels verifies that a failing channel
// directory does not stop history.json from being regenerated for the other
// channels, and that the failure is surfaced like a landing regeneration error.
func TestHistoryRegenerationAttemptsAllChannels(t *testing.T) {
	env := newTestEnv(t, nil)
	now := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }

	data58 := []byte("mac 6.5.8 payload")
	m58 := macManifest("6.5.8", assetFor("arm64", "MyToken-6.5.8-arm64.dmg", data58))
	mustPublish(t, env, m58, data58)
	betaData := []byte("mac beta payload")
	betaM := macManifest("6.6.0-beta.1", assetFor("arm64", "MyToken-6.6.0-beta.1-arm64.dmg", betaData))
	betaM.Channel = "beta"
	mustPublish(t, env, betaM, betaData)

	// A channel whose versions path is a regular file fails to scan; it sorts
	// before beta/stable so the successful writes prove iteration continued.
	brokenDir := filepath.Join(env.cfg.DataDir, "manifests", "mytoken", "mac", "aa-broken")
	if err := os.MkdirAll(brokenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenDir, "versions"), []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}

	now = now.Add(time.Hour)
	data59 := []byte("mac 6.5.9 payload")
	m59 := macManifest("6.5.9", assetFor("arm64", "MyToken-6.5.9-arm64.dmg", data59))
	status, _, body := publishFiles(t, env, testTokenMyToken, m59, data59)
	if status != http.StatusInternalServerError {
		t.Fatalf("publish with broken channel status=%d body=%s, want 500", status, body)
	}
	expectError(t, status, body, http.StatusInternalServerError, "internal_error")
	if msg := decodeError(t, body).Message; !strings.Contains(msg, "regenerate history index") || !strings.Contains(msg, "aa-broken") {
		t.Errorf("internal error message = %q, want broken channel context", msg)
	}
	if got := env.latest("mytoken", "mac", "stable"); got.Version != "6.5.9" {
		t.Errorf("latest after publish = %q", got.Version)
	}

	// beta and stable histories were regenerated despite the broken directory.
	stableH, _ := env.history("mytoken", "mac", "stable")
	assertHistoryReleases(t, stableH,
		env.versionManifest("mytoken", "mac", "stable", "6.5.9"),
		env.versionManifest("mytoken", "mac", "stable", "6.5.8"),
	)
	betaH, _ := env.history("mytoken", "mac", "beta")
	assertHistoryReleases(t, betaH, env.versionManifest("mytoken", "mac", "beta", "6.6.0-beta.1"))
	if _, err := os.Stat(filepath.Join(brokenDir, "history.json")); !os.IsNotExist(err) {
		t.Errorf("broken channel unexpectedly has history.json: err=%v", err)
	}

	// Removing the broken directory lets future regeneration succeed.
	if err := os.RemoveAll(brokenDir); err != nil {
		t.Fatal(err)
	}
	if err := env.svc.regenerateHistories("mytoken"); err != nil {
		t.Fatalf("regenerateHistories after cleanup: %v", err)
	}
}

func diskManifest(product, platform, channel, version string, versionCode int64, notes string) manifest.Manifest {
	arch := "arm64"
	filename := "App-" + version + ".dmg"
	if platform == manifest.PlatformAndroid {
		arch = "universal"
		filename = "App-" + version + ".apk"
	}
	return manifest.Manifest{
		SchemaVersion:       manifest.SchemaVersion,
		Product:             product,
		Platform:            platform,
		Channel:             channel,
		Version:             version,
		VersionCode:         versionCode,
		PublishedAt:         "2026-12-23T12:00:00Z",
		Notes:               notes,
		Mandatory:           false,
		MinSupportedVersion: nil,
		ReleasePageURL:      "",
		Assets: []manifest.Asset{{
			Arch:     arch,
			Filename: filename,
			URL:      "https://download.example.com/files/" + product + "/" + platform + "/" + version + "/" + filename,
			SHA256:   strings.Repeat("a", 64),
			Size:     123,
		}},
	}
}

func writeSeedManifest(t *testing.T, dataDir, product, platform, channel, version string, m manifest.Manifest) []byte {
	t.Helper()
	dir := filepath.Join(dataDir, "manifests", product, platform, channel, "versions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := manifest.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, version+".json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return data
}

func seedLatest(t *testing.T, dataDir, product, platform, channel string, data []byte) {
	t.Helper()
	dir := filepath.Join(dataDir, "manifests", product, platform, channel)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "latest.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestHistoryBackfillOnStartup simulates upgrading an existing data directory
// that only has versions/latest manifests (no history.json): NewService fills
// in history.json for every valid platform/channel directory, tolerates a
// broken directory and corrupt manifest, and never fails startup.
func TestHistoryBackfillOnStartup(t *testing.T) {
	dataDir := t.TempDir()

	// mac/stable with 6.5.8 and 6.5.9, a stale history.json and a corrupt
	// version file.
	minSupported := "6.0.0"
	mac58 := diskManifest("mytoken", "mac", "stable", "6.5.8", 0, "legacy mac 6.5.8 notes")
	mac58.Mandatory = true
	mac58.MinSupportedVersion = &minSupported
	mac58.ReleasePageURL = "https://github.com/dick86114/MyToken/releases/tag/v6.5.8"
	writeSeedManifest(t, dataDir, "mytoken", "mac", "stable", "6.5.8", mac58)
	mac59 := diskManifest("mytoken", "mac", "stable", "6.5.9", 0, "legacy mac 6.5.9 notes")
	mac59Data := writeSeedManifest(t, dataDir, "mytoken", "mac", "stable", "6.5.9", mac59)
	seedLatest(t, dataDir, "mytoken", "mac", "stable", mac59Data)
	stableDir := filepath.Join(dataDir, "manifests", "mytoken", "mac", "stable")
	if err := os.WriteFile(filepath.Join(stableDir, "versions", "9.9.9.json"), []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stableDir, "history.json"), []byte(`{"schemaVersion":1,"releases":[{"version":"0.0.1"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// android/stable.
	and58 := diskManifest("mytoken", "android", "stable", "6.5.8", 60508, "legacy android 6.5.8 notes")
	and58Data := writeSeedManifest(t, dataDir, "mytoken", "android", "stable", "6.5.8", and58)
	seedLatest(t, dataDir, "mytoken", "android", "stable", and58Data)

	// mac/beta and mac/preview.
	beta := diskManifest("mytoken", "mac", "beta", "6.6.0-beta.1", 0, "beta notes")
	betaData := writeSeedManifest(t, dataDir, "mytoken", "mac", "beta", "6.6.0-beta.1", beta)
	seedLatest(t, dataDir, "mytoken", "mac", "beta", betaData)
	preview := diskManifest("mytoken", "mac", "preview", "6.7.0-preview.1", 0, "preview notes")
	previewData := writeSeedManifest(t, dataDir, "mytoken", "mac", "preview", "6.7.0-preview.1", preview)
	seedLatest(t, dataDir, "mytoken", "mac", "preview", previewData)

	// Broken channel: versions is a regular file, so scanning fails for this
	// directory only (it sorts before preview/stable, proving iteration and
	// startup continue).
	brokenDir := filepath.Join(dataDir, "manifests", "mytoken", "mac", "broken")
	if err := os.MkdirAll(brokenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenDir, "versions"), []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Invalid platform/channel/product directories are ignored.
	if err := os.MkdirAll(filepath.Join(dataDir, "manifests", "mytoken", "windows", "stable", "versions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "manifests", "mytoken", "mac", "BadChannel", "versions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "manifests", "BadProduct", "mac", "stable", "versions"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		ListenAddr: "127.0.0.1:0",
		DataDir:    dataDir,
		BaseURL:    testBaseURL,
		Tokens:     map[string]string{"mytoken": auth.HashToken(testTokenMyToken)},
		ProductNames: map[string]string{
			"mytoken": "MyToken",
		},
		ServeStatic: true,
	}
	logs := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	before := time.Now().Add(-2 * time.Second)
	svc, err := NewService(cfg, logger)
	if err != nil {
		t.Fatalf("NewService with legacy data dir failed: %v", err)
	}
	after := time.Now().Add(2 * time.Second)

	checkHistory := func(platform, channel string) History {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dataDir, "manifests", "mytoken", platform, channel, "history.json"))
		if err != nil {
			t.Fatalf("read %s/%s history.json: %v", platform, channel, err)
		}
		h := decodeHistory(t, raw)
		if h.SchemaVersion != 1 || h.Product != "mytoken" || h.Platform != platform || h.Channel != channel {
			t.Errorf("%s/%s history envelope = %+v", platform, channel, h)
		}
		gt, perr := time.Parse(time.RFC3339, h.GeneratedAt)
		if perr != nil {
			t.Errorf("%s/%s generatedAt %q not RFC3339: %v", platform, channel, h.GeneratedAt, perr)
		} else {
			if gt.Before(before) || gt.After(after) {
				t.Errorf("%s/%s generatedAt %s outside [%s, %s]", platform, channel, h.GeneratedAt, before, after)
			}
			if _, offset := gt.Zone(); offset != 0 {
				t.Errorf("%s/%s generatedAt %q is not UTC", platform, channel, h.GeneratedAt)
			}
		}
		assertHistorySchemaKeys(t, raw)
		return h
	}

	// mac/stable: stale history replaced, 6.5.9 then 6.5.8, corrupt 9.9.9 skipped.
	macH := checkHistory("mac", "stable")
	assertHistoryReleases(t, macH, mac59, mac58)
	if macH.Releases[1].MinSupportedVersion == nil || *macH.Releases[1].MinSupportedVersion != "6.0.0" || !macH.Releases[1].Mandatory ||
		macH.Releases[1].ReleasePageURL != mac58.ReleasePageURL {
		t.Errorf("backfilled mac 6.5.8 entry = %+v", macH.Releases[1])
	}
	stableRaw, _ := os.ReadFile(filepath.Join(stableDir, "history.json"))
	if strings.Contains(string(stableRaw), "0.0.1") || strings.Contains(string(stableRaw), "9.9.9") {
		t.Errorf("stale/corrupt data leaked into backfilled history:\n%s", stableRaw)
	}
	if info, serr := os.Stat(filepath.Join(stableDir, "history.json")); serr != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("backfilled history mode = %v err=%v", info, serr)
	}

	// android/stable, mac/beta, mac/preview all backfilled independently.
	andH := checkHistory("android", "stable")
	assertHistoryReleases(t, andH, and58)
	if andH.Releases[0].VersionCode != 60508 {
		t.Errorf("backfilled android versionCode = %d", andH.Releases[0].VersionCode)
	}
	betaH := checkHistory("mac", "beta")
	assertHistoryReleases(t, betaH, beta)
	previewH := checkHistory("mac", "preview")
	assertHistoryReleases(t, previewH, preview)

	// Broken channel produced no history but did not stop startup or the other
	// directories (preview/stable sort after broken).
	if _, err := os.Stat(filepath.Join(brokenDir, "history.json")); !os.IsNotExist(err) {
		t.Errorf("broken channel unexpectedly has history.json: err=%v", err)
	}
	logText := logs.String()
	for _, want := range []string{"failed to backfill history index", "mac/broken", "skipping corrupt version manifest"} {
		if !strings.Contains(logText, want) {
			t.Errorf("startup logs missing %q:\n%s", want, logText)
		}
	}
	for _, unwanted := range []string{"BadProduct", "BadChannel", "windows"} {
		if strings.Contains(logText, unwanted) {
			t.Errorf("startup logs mention ignored path %q:\n%s", unwanted, logText)
		}
	}

	// The broken channel is still reported by a later regeneration attempt,
	// while the other directories keep succeeding.
	if err := svc.regenerateHistories("mytoken"); err == nil || !strings.Contains(err.Error(), "mac/broken") {
		t.Errorf("regenerateHistories after startup = %v, want error mentioning mac/broken", err)
	}
	if refetched := checkHistory("mac", "stable"); !reflect.DeepEqual(refetched.Releases, macH.Releases) {
		t.Errorf("releases changed after later regeneration: %+v", refetched.Releases)
	}
}

// TestHistoryBackfillEmptyDataDir verifies startup on a fresh/empty data
// directory is a no-op for history and does not log errors.
func TestHistoryBackfillEmptyDataDir(t *testing.T) {
	dataDir := t.TempDir()
	cfg := config.Config{
		ListenAddr: "127.0.0.1:0",
		DataDir:    dataDir,
		BaseURL:    testBaseURL,
		Tokens:     map[string]string{"mytoken": auth.HashToken(testTokenMyToken)},
	}
	logs := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if _, err := NewService(cfg, logger); err != nil {
		t.Fatalf("NewService on empty data dir: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(dataDir, "manifests"))
	if err != nil {
		t.Fatalf("read manifests dir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("empty data dir manifests entries = %v, want none", entries)
	}
	if strings.Contains(logs.String(), "failed to backfill history index") {
		t.Errorf("unexpected backfill warning on empty data dir:\n%s", logs.String())
	}
}

// TestHistoryStaticServing verifies history.json is publicly readable through
// the static handler with JSON content type and no-cache, and that latest.json
// keeps its existing behavior.
func TestHistoryStaticServing(t *testing.T) {
	env := newTestEnv(t, nil)
	env.svc.now = func() time.Time { return time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC) }
	data := []byte("mac 6.5.8 payload")
	m := macManifest("6.5.8", assetFor("arm64", "MyToken-6.5.8-arm64.dmg", data))
	mustPublish(t, env, m, data)

	diskHistory := env.readFile("manifests", "mytoken", "mac", "stable", "history.json")
	status, header, body := env.get("/manifests/mytoken/mac/stable/history.json")
	if status != 200 || !bytes.Equal(body, diskHistory) {
		t.Fatalf("GET history.json status=%d body=%s", status, body)
	}
	if ct := header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("history Content-Type = %q, want application/json", ct)
	}
	if cc := header.Get("Cache-Control"); !strings.Contains(cc, "no-cache") {
		t.Errorf("history Cache-Control = %q, want no-cache", cc)
	}
	if x := header.Get("X-Content-Type-Options"); x != "nosniff" {
		t.Errorf("history X-Content-Type-Options = %q, want nosniff", x)
	}
	h := decodeHistory(t, body)
	if h.SchemaVersion != 1 || h.Product != "mytoken" || h.Platform != "mac" || h.Channel != "stable" || len(h.Releases) != 1 || h.Releases[0].Version != "6.5.8" {
		t.Errorf("served history = %+v", h)
	}

	// HEAD works and returns no body.
	res := env.apiReq(t, http.MethodHead, "/manifests/mytoken/mac/stable/history.json", nil, "", nil, nil)
	if res.status != 200 || len(res.body) != 0 {
		t.Errorf("HEAD history status=%d len=%d", res.status, len(res.body))
	}

	// latest.json is unchanged in content and headers.
	diskLatest := env.readFile("manifests", "mytoken", "mac", "stable", "latest.json")
	status, latestHeader, latestBody := env.get("/manifests/mytoken/mac/stable/latest.json")
	if status != 200 || !bytes.Equal(latestBody, diskLatest) {
		t.Fatalf("GET latest.json status=%d body=%s", status, latestBody)
	}
	if ct := latestHeader.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("latest Content-Type = %q", ct)
	}
	if cc := latestHeader.Get("Cache-Control"); !strings.Contains(cc, "no-cache") {
		t.Errorf("latest Cache-Control = %q", cc)
	}
	latest := env.latest("mytoken", "mac", "stable")
	if latest.Version != "6.5.8" || latest.Notes != m.Notes || len(latest.Assets) != 1 {
		t.Errorf("latest.json changed: %+v", latest)
	}

	// A channel without a directory has no history.json.
	status, _, body = env.get("/manifests/mytoken/mac/beta/history.json")
	if status != http.StatusNotFound {
		t.Errorf("GET missing history.json status=%d body=%s, want 404", status, body)
	}
}
