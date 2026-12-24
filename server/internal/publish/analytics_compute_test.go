package publish

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func (e *testEnv) getAt(t *testing.T, when time.Time, method, path string, headers map[string]string) httpResult {
	t.Helper()
	e.svc.now = func() time.Time { return when }
	return doReq(t, method, e.server.URL+path, nil, headers, nil, true)
}

func (e *testEnv) heartbeatAt(t *testing.T, when time.Time, installID, platform, version, arch, osVersion, locale string, versionCode any) {
	t.Helper()
	e.svc.now = func() time.Time { return when }
	body := map[string]any{
		"schemaVersion": 1,
		"product":       "mytoken",
		"platform":      platform,
		"installId":     installID,
		"appVersion":    version,
		"arch":          arch,
		"osVersion":     osVersion,
		"locale":        locale,
	}
	if versionCode != nil {
		body["versionCode"] = versionCode
	}
	res := e.postTelemetry(t, body, nil)
	if res.status != http.StatusNoContent {
		t.Fatalf("heartbeat %s %s@%s status=%d body=%s", installID, version, when.Format(time.RFC3339), res.status, res.body)
	}
}

func (e *testEnv) publishMacAt(t *testing.T, when time.Time, version, arch, filename string, data []byte) {
	t.Helper()
	e.svc.now = func() time.Time { return when }
	m := macManifest(version, assetFor(arch, filename, data))
	status, _, body := publishFiles(t, e, testTokenMyToken, m, data)
	if status != http.StatusCreated {
		t.Fatalf("publish mac %s status=%d body=%s", version, status, body)
	}
}

func (e *testEnv) publishAndroidAt(t *testing.T, when time.Time, version string, versionCode int64, filename string, data []byte) {
	t.Helper()
	e.svc.now = func() time.Time { return when }
	m := androidManifest(version, versionCode, filename, data)
	status, _, body := publishFiles(t, e, testTokenMyToken, m, data)
	if status != http.StatusCreated {
		t.Fatalf("publish android %s status=%d body=%s", version, status, body)
	}
}

func (e *testEnv) fetchAnalytics(t *testing.T, product, rawQuery string) (httpResult, AnalyticsResponse) {
	t.Helper()
	path := "/api/v1/admin/products/" + product + "/analytics"
	if rawQuery != "" {
		path += "?" + rawQuery
	}
	res := e.apiReq(t, http.MethodGet, path, nil, "", nil, map[string]string{"Authorization": "Bearer " + testAdminToken})
	var resp AnalyticsResponse
	if res.status == http.StatusOK {
		if err := json.Unmarshal(res.body, &resp); err != nil {
			t.Fatalf("decode analytics response: %v\n%s", err, res.body)
		}
	}
	return res, resp
}

func findDaily(daily []AnalyticsDaily, date string) (AnalyticsDaily, bool) {
	for _, d := range daily {
		if d.Date == date {
			return d, true
		}
	}
	return AnalyticsDaily{}, false
}

func findAdoption(adoption []AnalyticsAdoption, platform, version string) (AnalyticsAdoption, bool) {
	for _, a := range adoption {
		if a.Platform == platform && a.Version == version {
			return a, true
		}
	}
	return AnalyticsAdoption{}, false
}

func findStale(stale []AnalyticsStale, platform, version string) (AnalyticsStale, bool) {
	for _, s := range stale {
		if s.Platform == platform && s.Version == version {
			return s, true
		}
	}
	return AnalyticsStale{}, false
}

func findVersionDist(list []AnalyticsVersionDist, platform, version string) (AnalyticsVersionDist, bool) {
	for _, v := range list {
		if v.Platform == platform && v.Version == version {
			return v, true
		}
	}
	return AnalyticsVersionDist{}, false
}

func TestAnalyticsComputation(t *testing.T) {
	env := adminEnv(t, nil)

	const (
		idA = "aaaaaaaa-0000-4000-8000-000000000001"
		idB = "aaaaaaaa-0000-4000-8000-000000000002"
		idC = "bbbbbbbb-0000-4000-8000-000000000003"
		idD = "aaaaaaaa-0000-4000-8000-000000000004"
		idE = "aaaaaaaa-0000-4000-8000-000000000005"
		idF = "aaaaaaaa-0000-4000-8000-000000000006"
	)
	ts := func(month time.Month, day, hour int) time.Time {
		return time.Date(2026, month, day, hour, 0, 0, 0, time.UTC)
	}

	// Publish stable releases: mac 6.5.8 (May 10 02:00Z), mac 6.6.0 (Jun 5
	// 02:00Z), android 6.9.0 (May 5 02:00Z), android 7.0.0 (Jun 10 02:00Z).
	mac658 := []byte("mac 6.5.8 installer")
	mac660 := []byte("mac 6.6.0 installer")
	android690 := []byte("android 6.9.0 installer")
	android700 := []byte("android 7.0.0 installer")
	env.publishAndroidAt(t, ts(time.May, 5, 2), "6.9.0", 6900, "MyToken-6.9.0.apk", android690)
	env.publishMacAt(t, ts(time.May, 10, 2), "6.5.8", "x86_64", "MyToken-6.5.8-x86_64.dmg", mac658)
	env.publishMacAt(t, ts(time.June, 5, 2), "6.6.0", "arm64", "MyToken-6.6.0-arm64.dmg", mac660)
	env.publishAndroidAt(t, ts(time.June, 10, 2), "7.0.0", 7000, "MyToken-7.0.0.apk", android700)

	// Heartbeats across the 30-day window (2026-05-17 .. 2026-06-15 UTC+8).
	env.heartbeatAt(t, ts(time.May, 6, 2), idE, "mac", "6.5.8", "arm64", "26.1", "zh-CN", 0)  // inactive >30d
	env.heartbeatAt(t, ts(time.May, 10, 1), idF, "mac", "6.5.8", "arm64", "26.1", "en-US", 0) // returning
	env.heartbeatAt(t, ts(time.May, 25, 2), idD, "mac", "6.5.8", "arm64", "26.1", "zh-CN", 0)
	env.heartbeatAt(t, ts(time.June, 1, 2), idA, "mac", "6.5.8", "arm64", "26.1", "zh-CN", 0)
	env.heartbeatAt(t, ts(time.June, 2, 2), idA, "mac", "6.5.8", "arm64", "26.1", "zh-CN", 0)
	env.heartbeatAt(t, ts(time.June, 5, 2), idB, "mac", "6.6.0", "x86_64", "26.1", "en-US", 0)
	env.heartbeatAt(t, ts(time.June, 5, 3), idF, "mac", "6.6.0", "arm64", "26.1", "en-US", 0)
	env.heartbeatAt(t, ts(time.June, 5, 4), idA, "mac", "6.6.0", "arm64", "26.1", "zh-CN", 0)
	env.heartbeatAt(t, ts(time.June, 6, 2), idB, "mac", "6.6.0", "x86_64", "26.1", "en-US", 0)
	env.heartbeatAt(t, ts(time.June, 8, 2), idA, "mac", "6.6.0", "arm64", "26.1", "zh-CN", 0)
	env.heartbeatAt(t, ts(time.June, 10, 2), idC, "android", "6.9.0", "arm64-v8a", "Android 15", "zh-CN", 6900)
	env.heartbeatAt(t, ts(time.June, 11, 4), idC, "android", "7.0.0", "arm64-v8a", "Android 15", "zh-CN", 7000)
	env.heartbeatAt(t, ts(time.June, 12, 2), idB, "mac", "6.6.0", "x86_64", "26.1", "en-US", 0)
	env.heartbeatAt(t, ts(time.June, 15, 4), idA, "mac", "6.6.0", "arm64", "26.1", "zh-CN", 0)
	env.heartbeatAt(t, ts(time.June, 15, 4), idB, "mac", "6.6.0", "x86_64", "26.1", "en-US", 0)
	env.heartbeatAt(t, ts(time.June, 15, 4), idC, "android", "7.0.0", "arm64-v8a", "Android 15", "zh-CN", 7000)
	env.heartbeatAt(t, ts(time.June, 15, 4), idD, "mac", "6.5.8", "arm64", "26.1", "zh-CN", 0)
	env.heartbeatAt(t, ts(time.June, 15, 4), idF, "mac", "6.6.0", "arm64", "26.1", "en-US", 0)

	// One web-referenced download (Jun 14) and one in-app download (Jun 15).
	downloadPath := "/files/mytoken/mac/6.6.0/MyToken-6.6.0-arm64.dmg"
	res := env.getAt(t, ts(time.June, 14, 2), http.MethodGet, downloadPath, map[string]string{
		"Referer":    testBaseURL + "/p/mytoken/",
		"X-Real-IP":  "203.0.113.10",
		"User-Agent": "Mozilla/5.0",
	})
	if res.status != http.StatusOK || string(res.body) != string(mac660) {
		t.Fatalf("web download status=%d body=%q", res.status, res.body)
	}
	res = env.getAt(t, ts(time.June, 15, 2), http.MethodGet, downloadPath, map[string]string{
		"X-Real-IP":  "203.0.113.11",
		"User-Agent": "MyToken/6.6.0 (Mac OS X 26.1)",
	})
	if res.status != http.StatusOK || string(res.body) != string(mac660) {
		t.Fatalf("app download status=%d body=%q", res.status, res.body)
	}

	// Update checks on Jun 15: MyToken/6.6.0, MyToken/6.5.8, unknown UA and an
	// android check.
	checkHeaders := []struct {
		path string
		ua   string
		ip   string
	}{
		{"/manifests/mytoken/mac/stable/latest.json", "MyToken/6.6.0 (Mac OS X 26.1)", "203.0.113.10"},
		{"/manifests/mytoken/mac/stable/latest.json", "MyToken/6.5.8", "203.0.113.10"},
		{"/manifests/mytoken/mac/stable/latest.json", "curl/8.0.0", "203.0.113.10"},
		{"/manifests/mytoken/android/stable/latest.json", "MyToken/7.0.0", "203.0.113.11"},
	}
	for _, ch := range checkHeaders {
		res = env.getAt(t, ts(time.June, 15, 3), http.MethodGet, ch.path, map[string]string{
			"User-Agent": ch.ua,
			"X-Real-IP":  ch.ip,
		})
		if res.status != http.StatusOK {
			t.Fatalf("check %s UA=%q status=%d", ch.path, ch.ua, res.status)
		}
	}

	// Query at the end of Jun 15.
	env.svc.now = func() time.Time { return ts(time.June, 15, 4) }
	res, resp := env.fetchAnalytics(t, "mytoken", "")
	if res.status != http.StatusOK {
		t.Fatalf("analytics status=%d body=%s", res.status, res.body)
	}
	if res.header.Get("Cache-Control") != "no-store" {
		t.Errorf("analytics Cache-Control = %q, want no-store", res.header.Get("Cache-Control"))
	}
	if resp.Product != "mytoken" || resp.Days != 30 || resp.GeneratedAt != "2026-06-15T04:00:00Z" {
		t.Errorf("envelope = product=%q days=%d generatedAt=%q", resp.Product, resp.Days, resp.GeneratedAt)
	}
	if resp.SampleNote != analyticsSampleNote {
		t.Errorf("sampleNote = %q", resp.SampleNote)
	}
	if resp.LatestVersions["mac"] != "6.6.0" || resp.LatestVersions["android"] != "7.0.0" || len(resp.LatestVersions) != 2 {
		t.Errorf("latestVersions = %+v", resp.LatestVersions)
	}

	// Totals.
	totals := resp.Totals
	if totals.ActiveInstalls["1d"] != 5 || totals.ActiveInstalls["7d"] != 5 || totals.ActiveInstalls["30d"] != 5 {
		t.Errorf("activeInstalls = %+v", totals.ActiveInstalls)
	}
	if totals.StickinessDauMau != 1.0 {
		t.Errorf("stickiness = %v, want 1.0", totals.StickinessDauMau)
	}
	if totals.KnownInstalls != 6 || totals.NewInstalls != 4 || totals.ReturningInstalls != 1 ||
		totals.InactiveInstalls30d != 1 {
		t.Errorf("install totals = %+v", totals)
	}
	if totals.Updates != 3 || totals.Downloads != 2 || totals.Checks != 4 {
		t.Errorf("event totals = %+v", totals)
	}
	if diff := totals.UpdatesPerActive - 0.6; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("updatesPerActive = %v, want 0.6", totals.UpdatesPerActive)
	}

	// Daily series length/ordering and selected days.
	if len(resp.Daily) != 30 || resp.Daily[0].Date != "2026-05-17" || resp.Daily[29].Date != "2026-06-15" {
		t.Fatalf("daily len=%d first=%v last=%v", len(resp.Daily), resp.Daily[0].Date, resp.Daily[len(resp.Daily)-1].Date)
	}
	if d, ok := findDaily(resp.Daily, "2026-06-01"); !ok || d.Active != 1 || d.NewInstalls != 1 || d.ByPlatform["mac"] != 1 || d.ByPlatform["android"] != 0 || d.Updates != 0 {
		t.Errorf("daily Jun 1 = %+v ok=%v", d, ok)
	}
	if d, ok := findDaily(resp.Daily, "2026-06-05"); !ok || d.Active != 3 || d.NewInstalls != 1 || d.Updates != 2 || d.ByPlatform["mac"] != 3 {
		t.Errorf("daily Jun 5 = %+v ok=%v", d, ok)
	}
	if d, ok := findDaily(resp.Daily, "2026-06-10"); !ok || d.Active != 1 || d.NewInstalls != 1 || d.Updates != 0 || d.ByPlatform["android"] != 1 {
		t.Errorf("daily Jun 10 = %+v ok=%v", d, ok)
	}
	if d, ok := findDaily(resp.Daily, "2026-06-11"); !ok || d.Active != 1 || d.Updates != 1 {
		t.Errorf("daily Jun 11 = %+v ok=%v", d, ok)
	}
	if d, ok := findDaily(resp.Daily, "2026-06-14"); !ok || d.Active != 0 || d.Downloads != 1 || d.Checks != 0 {
		t.Errorf("daily Jun 14 = %+v ok=%v", d, ok)
	}
	if d, ok := findDaily(resp.Daily, "2026-06-15"); !ok || d.Active != 5 || d.ByPlatform["mac"] != 4 || d.ByPlatform["android"] != 1 ||
		d.Downloads != 1 || d.Checks != 4 {
		t.Errorf("daily Jun 15 = %+v ok=%v", d, ok)
	}

	// Platforms.
	if len(resp.Platforms) != 2 || resp.Platforms[0].Platform != "mac" || resp.Platforms[0].ActiveInstalls != 4 ||
		resp.Platforms[0].Share != 0.8 || resp.Platforms[1].Platform != "android" || resp.Platforms[1].ActiveInstalls != 1 ||
		resp.Platforms[1].Share != 0.2 {
		t.Errorf("platforms = %+v", resp.Platforms)
	}

	// Segments.
	if len(resp.Segments.Archs) != 3 ||
		resp.Segments.Archs[0] != (AnalyticsArchSegment{Platform: "mac", Arch: "arm64", Installs: 3, Share: 0.75}) ||
		resp.Segments.Archs[1] != (AnalyticsArchSegment{Platform: "mac", Arch: "x86_64", Installs: 1, Share: 0.25}) ||
		resp.Segments.Archs[2] != (AnalyticsArchSegment{Platform: "android", Arch: "arm64-v8a", Installs: 1, Share: 1}) {
		t.Errorf("arch segments = %+v", resp.Segments.Archs)
	}
	if len(resp.Segments.OSVersions) != 2 || resp.Segments.OSVersions[0].Platform != "mac" || resp.Segments.OSVersions[0].OSVersion != "26.1" ||
		resp.Segments.OSVersions[0].Installs != 4 || resp.Segments.OSVersions[1].Platform != "android" ||
		resp.Segments.OSVersions[1].OSVersion != "Android 15" || resp.Segments.OSVersions[1].Share != 1 {
		t.Errorf("os segments = %+v", resp.Segments.OSVersions)
	}
	if len(resp.Segments.Locales) != 2 || resp.Segments.Locales[0].Locale != "zh-CN" || resp.Segments.Locales[0].Installs != 3 ||
		resp.Segments.Locales[0].Share != 0.6 || resp.Segments.Locales[1].Locale != "en-US" || resp.Segments.Locales[1].Installs != 2 ||
		resp.Segments.Locales[1].Share != 0.4 {
		t.Errorf("locale segments = %+v", resp.Segments.Locales)
	}

	// Version distribution.
	if len(resp.VersionDistribution) != 3 {
		t.Fatalf("versionDistribution = %+v", resp.VersionDistribution)
	}
	if v, ok := findVersionDist(resp.VersionDistribution, "mac", "6.6.0"); !ok || v.Installs != 3 || v.Share != 0.75 || !v.IsLatest || v.Outdated {
		t.Errorf("version dist mac 6.6.0 = %+v ok=%v", v, ok)
	}
	if v, ok := findVersionDist(resp.VersionDistribution, "mac", "6.5.8"); !ok || v.Installs != 1 || v.Share != 0.25 || v.IsLatest || !v.Outdated {
		t.Errorf("version dist mac 6.5.8 = %+v ok=%v", v, ok)
	}
	if v, ok := findVersionDist(resp.VersionDistribution, "android", "7.0.0"); !ok || v.Installs != 1 || v.Share != 1 || !v.IsLatest || v.Outdated {
		t.Errorf("version dist android 7.0.0 = %+v ok=%v", v, ok)
	}
	if resp.VersionDistribution[0].Platform != "mac" || resp.VersionDistribution[0].Version != "6.6.0" {
		t.Errorf("versionDistribution order = %+v", resp.VersionDistribution)
	}

	// Adoption.
	adopt, ok := findAdoption(resp.Adoption, "mac", "6.6.0")
	if !ok {
		t.Fatalf("adoption missing mac 6.6.0: %+v", resp.Adoption)
	}
	if adopt.PublishedAt != "2026-06-05T02:00:00Z" || adopt.DaysSinceRelease != 10 || adopt.Installs != 3 ||
		adopt.ShareOfActive != 0.75 || adopt.Share24h != 1 || adopt.Share7d != 1 {
		t.Errorf("adoption mac 6.6.0 = %+v", adopt)
	}
	if len(adopt.DailyInstalls) != 11 || adopt.DailyInstalls[0].Date != "2026-06-05" || adopt.DailyInstalls[0].Installs != 3 ||
		adopt.DailyInstalls[0].Share != 1 || adopt.DailyInstalls[len(adopt.DailyInstalls)-1].Date != "2026-06-15" ||
		adopt.DailyInstalls[len(adopt.DailyInstalls)-1].Installs != 3 || adopt.DailyInstalls[len(adopt.DailyInstalls)-1].Share != 0.75 {
		t.Errorf("adoption mac 6.6.0 dailyInstalls = %+v", adopt.DailyInstalls)
	}
	adoptOld, ok := findAdoption(resp.Adoption, "mac", "6.5.8")
	if !ok {
		t.Fatalf("adoption missing mac 6.5.8")
	}
	if adoptOld.PublishedAt != "2026-05-10T02:00:00Z" || adoptOld.DaysSinceRelease != 36 || adoptOld.Installs != 1 ||
		adoptOld.ShareOfActive != 0.25 || adoptOld.Share24h != 0 || adoptOld.Share7d != 0 || len(adoptOld.DailyInstalls) != 37 {
		t.Errorf("adoption mac 6.5.8 = %+v", adoptOld)
	}
	adoptAndroid, ok := findAdoption(resp.Adoption, "android", "7.0.0")
	if !ok {
		t.Fatalf("adoption missing android 7.0.0")
	}
	if adoptAndroid.PublishedAt != "2026-06-10T02:00:00Z" || adoptAndroid.DaysSinceRelease != 5 || adoptAndroid.Installs != 1 ||
		adoptAndroid.ShareOfActive != 1 || adoptAndroid.Share24h != 1 || adoptAndroid.Share7d != 0 ||
		len(adoptAndroid.DailyInstalls) != 6 {
		t.Errorf("adoption android 7.0.0 = %+v", adoptAndroid)
	}
	if adoptAndroid.DailyInstalls[0].Date != "2026-06-10" || adoptAndroid.DailyInstalls[0].Installs != 0 ||
		adoptAndroid.DailyInstalls[1].Date != "2026-06-11" || adoptAndroid.DailyInstalls[1].Installs != 1 {
		t.Errorf("adoption android dailyInstalls = %+v", adoptAndroid.DailyInstalls)
	}

	// Stale versions.
	if len(resp.Stale) != 1 {
		t.Fatalf("stale = %+v", resp.Stale)
	}
	st, _ := findStale(resp.Stale, "mac", "6.5.8")
	if st.Installs != 1 || st.Share != 0.25 || st.VersionsBehind != 1 ||
		st.ReleasedAt != "2026-05-10T02:00:00Z" || st.DaysSinceRelease != 36 {
		t.Errorf("stale = %+v", st)
	}

	// Update events and frequency.
	if len(resp.UpdateEvents) != 2 ||
		resp.UpdateEvents[0] != (AnalyticsUpdateEvent{From: "6.5.8", To: "6.6.0", Platform: "mac", Count: 2}) ||
		resp.UpdateEvents[1] != (AnalyticsUpdateEvent{From: "6.9.0", To: "7.0.0", Platform: "android", Count: 1}) {
		t.Errorf("updateEvents = %+v", resp.UpdateEvents)
	}
	if len(resp.UpdateFrequency) != 30 {
		t.Fatalf("updateFrequency len = %d", len(resp.UpdateFrequency))
	}
	var freqJun5, freqJun11 AnalyticsUpdateFrequency
	for _, f := range resp.UpdateFrequency {
		switch f.Date {
		case "2026-06-05":
			freqJun5 = f
		case "2026-06-11":
			freqJun11 = f
		}
	}
	if freqJun5.Updates != 2 || freqJun11.Updates != 1 || freqJun11.UpdatesPerActive != 1 ||
		freqJun5.UpdatesPerActive < 0.666 || freqJun5.UpdatesPerActive > 0.667 {
		t.Errorf("updateFrequency Jun5=%+v Jun11=%+v", freqJun5, freqJun11)
	}

	// Release adoption latency percentiles.
	ra := resp.ReleaseAdoption
	if ra.P50Hours == nil || *ra.P50Hours != 2 || ra.P75Hours == nil || *ra.P75Hours != 26 ||
		ra.P90Hours == nil || *ra.P90Hours != 26 {
		t.Errorf("releaseAdoption = %+v", ra)
	}

	// Update funnel.
	if resp.UpdateFunnel != (AnalyticsUpdateFunnel{Checks: 4, Downloads: 2, UpdatedDevices: 3, FirstLaunchNewVersion: 1}) {
		t.Errorf("updateFunnel = %+v", resp.UpdateFunnel)
	}

	// Retention cohorts D1/D7/D14/D30.
	if len(resp.Retention.Cohorts) != 4 {
		t.Fatalf("cohorts = %+v", resp.Retention.Cohorts)
	}
	cohort := func(date string) AnalyticsCohort {
		for _, c := range resp.Retention.Cohorts {
			if c.CohortDate == date {
				return c
			}
		}
		t.Fatalf("missing cohort %s", date)
		return AnalyticsCohort{}
	}
	cMay25 := cohort("2026-05-25")
	if cMay25.NewInstalls != 1 || cMay25.D1 != (AnalyticsRetain{Eligible: 1, Retained: 0, Rate: 0}) ||
		cMay25.D7 != (AnalyticsRetain{Eligible: 1, Retained: 0, Rate: 0}) ||
		cMay25.D14 != (AnalyticsRetain{Eligible: 1, Retained: 0, Rate: 0}) ||
		cMay25.D30 != (AnalyticsRetain{}) {
		t.Errorf("cohort May25 = %+v", cMay25)
	}
	cJun1 := cohort("2026-06-01")
	if cJun1.NewInstalls != 1 || cJun1.D1 != (AnalyticsRetain{Eligible: 1, Retained: 1, Rate: 1}) ||
		cJun1.D7 != (AnalyticsRetain{Eligible: 1, Retained: 1, Rate: 1}) ||
		cJun1.D14 != (AnalyticsRetain{Eligible: 1, Retained: 1, Rate: 1}) || cJun1.D30.Eligible != 0 {
		t.Errorf("cohort Jun1 = %+v", cJun1)
	}
	cJun5 := cohort("2026-06-05")
	if cJun5.NewInstalls != 1 || cJun5.D1.Rate != 1 || cJun5.D7.Rate != 1 || cJun5.D14.Eligible != 0 {
		t.Errorf("cohort Jun5 = %+v", cJun5)
	}
	cJun10 := cohort("2026-06-10")
	if cJun10.NewInstalls != 1 || cJun10.D1.Rate != 1 || cJun10.D7.Eligible != 0 {
		t.Errorf("cohort Jun10 = %+v", cJun10)
	}
	if resp.Retention.D1Rate != 0.75 {
		t.Errorf("d1Rate = %v, want 0.75", resp.Retention.D1Rate)
	}
	if diff := resp.Retention.D7Rate - 2.0/3.0; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("d7Rate = %v, want 2/3", resp.Retention.D7Rate)
	}
	if resp.Retention.D14Rate != 0.5 || resp.Retention.D30Rate != 0 {
		t.Errorf("d14Rate=%v d30Rate=%v, want 0.5/0", resp.Retention.D14Rate, resp.Retention.D30Rate)
	}

	// Downloads and checks rankings.
	if len(resp.Downloads) != 1 {
		t.Fatalf("downloads = %+v", resp.Downloads)
	}
	dl := resp.Downloads[0]
	if dl.Version != "6.6.0" || dl.Platform != "mac" || dl.Filename != "MyToken-6.6.0-arm64.dmg" ||
		dl.Count != 2 || dl.Web != 1 || dl.App != 1 || dl.LastDownloadedAt != "2026-06-15T02:00:00Z" {
		t.Errorf("download entry = %+v", dl)
	}
	if len(resp.Checks) != 4 {
		t.Fatalf("checks = %+v", resp.Checks)
	}
	wantChecks := []AnalyticsCheck{
		{Version: "6.6.0", Platform: "mac", Count: 1},
		{Version: "6.5.8", Platform: "mac", Count: 1},
		{Version: "unknown", Platform: "mac", Count: 1},
		{Version: "7.0.0", Platform: "android", Count: 1},
	}
	for i, want := range wantChecks {
		if resp.Checks[i] != want {
			t.Errorf("checks[%d] = %+v, want %+v", i, resp.Checks[i], want)
		}
	}

	// Telemetry summary.
	if resp.Telemetry.InstallsKnown != 6 || resp.Telemetry.LastHeartbeatAt == nil ||
		*resp.Telemetry.LastHeartbeatAt != "2026-06-15T04:00:00Z" {
		t.Errorf("telemetry summary = %+v", resp.Telemetry)
	}

	// Shorter windows change window-scoped metrics but not the fixed 1d/7d/30d
	// active totals.
	res, oneDay := env.fetchAnalytics(t, "mytoken", "days=1")
	if res.status != http.StatusOK || oneDay.Days != 1 || len(oneDay.Daily) != 1 || oneDay.Daily[0].Date != "2026-06-15" {
		t.Fatalf("days=1 response = status=%d days=%d daily=%+v", res.status, oneDay.Days, oneDay.Daily)
	}
	if oneDay.Totals.NewInstalls != 0 || oneDay.Totals.ReturningInstalls != 5 ||
		oneDay.Totals.ActiveInstalls["1d"] != 5 || oneDay.Totals.ActiveInstalls["30d"] != 5 ||
		len(oneDay.Retention.Cohorts) != 0 || oneDay.Totals.Updates != 0 {
		t.Errorf("days=1 totals=%+v cohorts=%+v", oneDay.Totals, oneDay.Retention.Cohorts)
	}
	res, sevenDays := env.fetchAnalytics(t, "mytoken", "days=7")
	if res.status != http.StatusOK || len(sevenDays.Daily) != 7 || sevenDays.Daily[0].Date != "2026-06-09" ||
		sevenDays.Daily[6].Date != "2026-06-15" {
		t.Fatalf("days=7 daily = %+v", sevenDays.Daily)
	}
	if sevenDays.Totals.NewInstalls != 1 || sevenDays.Totals.ReturningInstalls != 4 {
		t.Errorf("days=7 new=%d returning=%d, want 1/4", sevenDays.Totals.NewInstalls, sevenDays.Totals.ReturningInstalls)
	}
	if len(sevenDays.Retention.Cohorts) != 1 || sevenDays.Retention.Cohorts[0].CohortDate != "2026-06-10" ||
		sevenDays.Retention.D1Rate != 1 || sevenDays.Retention.D7Rate != 0 {
		t.Errorf("days=7 retention = %+v", sevenDays.Retention)
	}
}

func TestVersionDistributionOutdatedSemantics(t *testing.T) {
	env := newTestEnv(t, nil)
	now := time.Date(2026, 6, 15, 4, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return now }

	// Only a stable mac 6.6.0 release exists; android has no stable latest.
	env.publishMacAt(t, time.Date(2026, 6, 5, 2, 0, 0, 0, time.UTC), "6.6.0", "arm64", "MyToken-6.6.0-arm64.dmg", []byte("mac"))

	env.heartbeatAt(t, now, "aaaaaaaa-0000-4000-8000-000000000011", "mac", "6.6.0", "arm64", "26.1", "zh-CN", 0)
	env.heartbeatAt(t, now, "aaaaaaaa-0000-4000-8000-000000000012", "mac", "6.7.0-preview.1", "arm64", "26.1", "zh-CN", 0)
	env.heartbeatAt(t, now, "aaaaaaaa-0000-4000-8000-000000000013", "mac", "6.7.0", "arm64", "26.1", "zh-CN", 0)
	env.heartbeatAt(t, now, "aaaaaaaa-0000-4000-8000-000000000014", "mac", "6.5.9", "arm64", "26.1", "zh-CN", 0)
	env.heartbeatAt(t, now, "bbbbbbbb-0000-4000-8000-000000000015", "android", "7.0.0", "arm64-v8a", "Android 15", "zh-CN", 7000)

	resp := env.svc.ComputeAnalytics("mytoken", 30)
	if resp.LatestVersions["mac"] != "6.6.0" {
		t.Fatalf("latestVersions = %+v, want mac=6.6.0", resp.LatestVersions)
	}
	if _, ok := resp.LatestVersions["android"]; ok {
		t.Fatalf("latestVersions unexpectedly contains android: %+v", resp.LatestVersions)
	}
	for _, tc := range []struct {
		platform, version  string
		isLatest, outdated bool
	}{
		{"mac", "6.6.0", true, false},
		{"mac", "6.7.0-preview.1", false, false},
		{"mac", "6.7.0", false, false},
		{"mac", "6.5.9", false, true},
		{"android", "7.0.0", false, false},
	} {
		v, ok := findVersionDist(resp.VersionDistribution, tc.platform, tc.version)
		if !ok {
			t.Errorf("missing versionDistribution entry %s/%s: %+v", tc.platform, tc.version, resp.VersionDistribution)
			continue
		}
		if v.IsLatest != tc.isLatest || v.Outdated != tc.outdated {
			t.Errorf("%s/%s: isLatest=%v outdated=%v, want isLatest=%v outdated=%v",
				tc.platform, tc.version, v.IsLatest, v.Outdated, tc.isLatest, tc.outdated)
		}
	}
	// Stale must agree with outdated: only strictly older versions on a
	// platform with a known latest are stale.
	for _, s := range resp.Stale {
		if s.Platform == "mac" && (s.Version == "6.7.0-preview.1" || s.Version == "6.7.0") {
			t.Errorf("ahead/preview version marked stale: %+v", s)
		}
		if s.Platform == "android" {
			t.Errorf("android has no latest manifest but appeared in stale: %+v", s)
		}
	}
	if st, ok := findStale(resp.Stale, "mac", "6.5.9"); !ok || st.VersionsBehind != 1 {
		t.Errorf("stale mac 6.5.9 = %+v ok=%v", st, ok)
	}
}

func TestAnalyticsAdminEndpointValidationAndEmptyState(t *testing.T) {
	env := adminEnv(t, nil)
	fixed := time.Date(2026, 6, 15, 4, 0, 0, 0, time.UTC)
	env.svc.now = func() time.Time { return fixed }
	authHeader := map[string]string{"Authorization": "Bearer " + testAdminToken}

	// Unauthorized without a token.
	res := env.apiReq(t, http.MethodGet, "/api/v1/admin/products/mytoken/analytics", nil, "", nil, nil)
	expectError(t, res.status, res.body, http.StatusUnauthorized, "unauthorized")

	// Wrong method.
	res = env.apiReq(t, http.MethodPost, "/api/v1/admin/products/mytoken/analytics", nil, "", nil, authHeader)
	expectError(t, res.status, res.body, http.StatusMethodNotAllowed, "method_not_allowed")
	if res.header.Get("Allow") != "GET" {
		t.Errorf("Allow = %q, want GET", res.header.Get("Allow"))
	}

	// Product validation.
	res = env.apiReq(t, http.MethodGet, "/api/v1/admin/products/ghost/analytics", nil, "", nil, authHeader)
	expectError(t, res.status, res.body, http.StatusNotFound, "product_not_found")
	res = env.apiReq(t, http.MethodGet, "/api/v1/admin/products/BadProduct/analytics", nil, "", nil, authHeader)
	expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_product")

	// days validation (1-365, default 30).
	for _, q := range []string{"days=0", "days=366", "days=-1", "days=abc", "days=", "days=1.5"} {
		res, _ = env.fetchAnalytics(t, "mytoken", q)
		expectError(t, res.status, res.body, http.StatusBadRequest, "invalid_days")
	}
	for _, q := range []string{"days=1", "days=7", "days=30", "days=90", "days=180", "days=365"} {
		res, resp := env.fetchAnalytics(t, "mytoken", q)
		if res.status != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", q, res.status, res.body)
		}
		var want int
		for _, ch := range q {
			if ch >= '0' && ch <= '9' {
				want = want*10 + int(ch-'0')
			}
		}
		if resp.Days != want || len(resp.Daily) != want || len(resp.UpdateFrequency) != want {
			t.Errorf("%s: days=%d daily=%d updateFrequency=%d", q, resp.Days, len(resp.Daily), len(resp.UpdateFrequency))
		}
	}

	// Default days=30 and complete zero-value structure with no data.
	res, resp := env.fetchAnalytics(t, "mytoken", "")
	if res.status != http.StatusOK {
		t.Fatalf("default status=%d body=%s", res.status, res.body)
	}
	if resp.Days != 30 || resp.Product != "mytoken" || resp.GeneratedAt != "2026-06-15T04:00:00Z" {
		t.Errorf("default envelope = %+v", resp)
	}
	if resp.LatestVersions == nil || len(resp.LatestVersions) != 0 {
		t.Errorf("latestVersions = %#v, want empty non-nil map", resp.LatestVersions)
	}
	if resp.Totals.ActiveInstalls["1d"] != 0 || resp.Totals.ActiveInstalls["7d"] != 0 || resp.Totals.ActiveInstalls["30d"] != 0 ||
		resp.Totals.StickinessDauMau != 0 || resp.Totals.KnownInstalls != 0 || resp.Totals.NewInstalls != 0 ||
		resp.Totals.ReturningInstalls != 0 || resp.Totals.InactiveInstalls30d != 0 || resp.Totals.Updates != 0 ||
		resp.Totals.Downloads != 0 || resp.Totals.Checks != 0 || resp.Totals.UpdatesPerActive != 0 {
		t.Errorf("empty totals = %+v", resp.Totals)
	}
	for _, d := range resp.Daily {
		if d.Active != 0 || d.NewInstalls != 0 || d.Updates != 0 || d.Downloads != 0 || d.Checks != 0 ||
			d.ByPlatform["mac"] != 0 || d.ByPlatform["android"] != 0 {
			t.Errorf("non-zero empty daily entry: %+v", d)
		}
	}
	if len(resp.Platforms) != 0 || len(resp.Segments.Archs) != 0 || len(resp.Segments.OSVersions) != 0 ||
		len(resp.Segments.Locales) != 0 || len(resp.VersionDistribution) != 0 || len(resp.Adoption) != 0 ||
		len(resp.Stale) != 0 || len(resp.UpdateEvents) != 0 || len(resp.Retention.Cohorts) != 0 ||
		len(resp.Downloads) != 0 || len(resp.Checks) != 0 {
		t.Errorf("expected empty slices on no data: %+v", resp)
	}
	if resp.ReleaseAdoption.P50Hours != nil || resp.ReleaseAdoption.P75Hours != nil || resp.ReleaseAdoption.P90Hours != nil {
		t.Errorf("releaseAdoption = %+v, want nulls", resp.ReleaseAdoption)
	}
	if resp.UpdateFunnel != (AnalyticsUpdateFunnel{}) {
		t.Errorf("updateFunnel = %+v", resp.UpdateFunnel)
	}
	if resp.Retention.D1Rate != 0 || resp.Retention.D7Rate != 0 || resp.Retention.D14Rate != 0 || resp.Retention.D30Rate != 0 {
		t.Errorf("retention rates = %+v", resp.Retention)
	}
	if resp.Telemetry.InstallsKnown != 0 || resp.Telemetry.LastHeartbeatAt != nil {
		t.Errorf("telemetry = %+v", resp.Telemetry)
	}
	// JSON shape: empty arrays/maps and null (not missing) for lastHeartbeatAt.
	raw := string(res.body)
	for _, want := range []string{
		`"latestVersions":{}`, `"platforms":[]`, `"cohorts":[]`, `"archs":[]`,
		`"downloads":[]`, `"checks":[]`, `"lastHeartbeatAt":null`, `"p50Hours":null`,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("response JSON missing %s: %s", want, raw)
		}
	}

	// Admin API disabled when DIST_ADMIN_TOKEN_SHA256 is unset.
	env2 := newTestEnv(t, nil)
	res = env2.apiReq(t, http.MethodGet, "/api/v1/admin/products/mytoken/analytics", nil, "", nil, authHeader)
	expectError(t, res.status, res.body, http.StatusServiceUnavailable, "admin_not_configured")
}
