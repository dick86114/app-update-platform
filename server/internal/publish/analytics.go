package publish

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

const analyticsSampleNote = "活跃/版本/留存数据仅来自开启匿名使用统计的设备样本；下载与检查为服务端请求计数"

// AnalyticsResponse is the full GET /api/v1/admin/products/{product}/analytics
// response document.
type AnalyticsResponse struct {
	Product             string                     `json:"product"`
	GeneratedAt         string                     `json:"generatedAt"`
	Days                int                        `json:"days"`
	LatestVersions      map[string]string          `json:"latestVersions"`
	SampleNote          string                     `json:"sampleNote"`
	Totals              AnalyticsTotals            `json:"totals"`
	Daily               []AnalyticsDaily           `json:"daily"`
	Platforms           []AnalyticsPlatform        `json:"platforms"`
	Segments            AnalyticsSegments          `json:"segments"`
	VersionDistribution []AnalyticsVersionDist     `json:"versionDistribution"`
	Adoption            []AnalyticsAdoption        `json:"adoption"`
	Stale               []AnalyticsStale           `json:"stale"`
	UpdateEvents        []AnalyticsUpdateEvent     `json:"updateEvents"`
	UpdateFrequency     []AnalyticsUpdateFrequency `json:"updateFrequency"`
	ReleaseAdoption     AnalyticsReleaseAdoption   `json:"releaseAdoption"`
	UpdateFunnel        AnalyticsUpdateFunnel      `json:"updateFunnel"`
	Retention           AnalyticsRetention         `json:"retention"`
	Downloads           []AnalyticsDownload        `json:"downloads"`
	Checks              []AnalyticsCheck           `json:"checks"`
	Telemetry           AnalyticsTelemetrySummary  `json:"telemetry"`
}

type AnalyticsTotals struct {
	ActiveInstalls      map[string]int `json:"activeInstalls"`
	StickinessDauMau    float64        `json:"stickinessDauMau"`
	KnownInstalls       int            `json:"knownInstalls"`
	NewInstalls         int            `json:"newInstalls"`
	ReturningInstalls   int            `json:"returningInstalls"`
	InactiveInstalls30d int            `json:"inactiveInstalls30d"`
	Updates             int            `json:"updates"`
	Downloads           int            `json:"downloads"`
	Checks              int            `json:"checks"`
	UpdatesPerActive    float64        `json:"updatesPerActive"`
}

type AnalyticsDaily struct {
	Date        string         `json:"date"`
	Active      int            `json:"active"`
	ByPlatform  map[string]int `json:"byPlatform"`
	NewInstalls int            `json:"newInstalls"`
	Updates     int            `json:"updates"`
	Downloads   int            `json:"downloads"`
	Checks      int            `json:"checks"`
}

type AnalyticsPlatform struct {
	Platform       string  `json:"platform"`
	ActiveInstalls int     `json:"activeInstalls"`
	Share          float64 `json:"share"`
}

type AnalyticsSegments struct {
	Archs      []AnalyticsArchSegment      `json:"archs"`
	OSVersions []AnalyticsOSVersionSegment `json:"osVersions"`
	Locales    []AnalyticsLocaleSegment    `json:"locales"`
}

type AnalyticsArchSegment struct {
	Platform string  `json:"platform"`
	Arch     string  `json:"arch"`
	Installs int     `json:"installs"`
	Share    float64 `json:"share"`
}

type AnalyticsOSVersionSegment struct {
	Platform  string  `json:"platform"`
	OSVersion string  `json:"osVersion"`
	Installs  int     `json:"installs"`
	Share     float64 `json:"share"`
}

type AnalyticsLocaleSegment struct {
	Locale   string  `json:"locale"`
	Installs int     `json:"installs"`
	Share    float64 `json:"share"`
}

type AnalyticsVersionDist struct {
	Version  string  `json:"version"`
	Platform string  `json:"platform"`
	Installs int     `json:"installs"`
	Share    float64 `json:"share"`
	IsLatest bool    `json:"isLatest"`
	Outdated bool    `json:"outdated"`
}

type AnalyticsAdoption struct {
	Version          string                 `json:"version"`
	Platform         string                 `json:"platform"`
	PublishedAt      string                 `json:"publishedAt"`
	DaysSinceRelease int                    `json:"daysSinceRelease"`
	Installs         int                    `json:"installs"`
	ShareOfActive    float64                `json:"shareOfActive"`
	Share24h         float64                `json:"share24h"`
	Share7d          float64                `json:"share7d"`
	DailyInstalls    []AnalyticsAdoptionDay `json:"dailyInstalls"`
}

type AnalyticsAdoptionDay struct {
	Date     string  `json:"date"`
	Installs int     `json:"installs"`
	Share    float64 `json:"share"`
}

type AnalyticsStale struct {
	Version          string  `json:"version"`
	Platform         string  `json:"platform"`
	Installs         int     `json:"installs"`
	Share            float64 `json:"share"`
	VersionsBehind   int     `json:"versionsBehind"`
	ReleasedAt       string  `json:"releasedAt"`
	DaysSinceRelease int     `json:"daysSinceRelease"`
}

type AnalyticsUpdateEvent struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Platform string `json:"platform"`
	Count    int    `json:"count"`
}

type AnalyticsUpdateFrequency struct {
	Date             string  `json:"date"`
	Updates          int     `json:"updates"`
	UpdatesPerActive float64 `json:"updatesPerActive"`
}

type AnalyticsReleaseAdoption struct {
	P50Hours *float64 `json:"p50Hours"`
	P75Hours *float64 `json:"p75Hours"`
	P90Hours *float64 `json:"p90Hours"`
}

type AnalyticsUpdateFunnel struct {
	Checks                int `json:"checks"`
	Downloads             int `json:"downloads"`
	UpdatedDevices        int `json:"updatedDevices"`
	FirstLaunchNewVersion int `json:"firstLaunchNewVersion"`
}

type AnalyticsRetention struct {
	Cohorts []AnalyticsCohort `json:"cohorts"`
	D1Rate  float64           `json:"d1Rate"`
	D7Rate  float64           `json:"d7Rate"`
	D14Rate float64           `json:"d14Rate"`
	D30Rate float64           `json:"d30Rate"`
}

type AnalyticsCohort struct {
	CohortDate  string          `json:"cohortDate"`
	NewInstalls int             `json:"newInstalls"`
	D1          AnalyticsRetain `json:"d1"`
	D7          AnalyticsRetain `json:"d7"`
	D14         AnalyticsRetain `json:"d14"`
	D30         AnalyticsRetain `json:"d30"`
}

type AnalyticsRetain struct {
	Eligible int     `json:"eligible"`
	Retained int     `json:"retained"`
	Rate     float64 `json:"rate"`
}

type AnalyticsDownload struct {
	Version          string `json:"version"`
	Platform         string `json:"platform"`
	Filename         string `json:"filename"`
	Count            int    `json:"count"`
	Web              int    `json:"web"`
	App              int    `json:"app"`
	LastDownloadedAt string `json:"lastDownloadedAt"`
}

type AnalyticsCheck struct {
	Version  string `json:"version"`
	Platform string `json:"platform"`
	Count    int    `json:"count"`
}

type AnalyticsTelemetrySummary struct {
	InstallsKnown   int     `json:"installsKnown"`
	LastHeartbeatAt *string `json:"lastHeartbeatAt"`
}

func analyticsRatio(num, den int) float64 {
	if den == 0 {
		return 0
	}
	return float64(num) / float64(den)
}

func analyticsVersionBefore(a, b string) bool {
	if a == "unknown" && b != "unknown" {
		return false
	}
	if b == "unknown" && a != "unknown" {
		return true
	}
	return manifest.CompareVersions(a, b) > 0
}

func analyticsPercentile(sorted []float64, p float64) *float64 {
	if len(sorted) == 0 {
		return nil
	}
	idx := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	v := sorted[idx]
	return &v
}

type analyticsDayStats struct {
	byPlatform map[string]int
	byVersion  map[string]map[string]int // platform -> version -> active devices
}

func (d analyticsDayStats) platformActive(platform string) int {
	if d.byPlatform == nil {
		return 0
	}
	return d.byPlatform[platform]
}

func (d analyticsDayStats) versionActive(platform, version string) int {
	if d.byVersion == nil {
		return 0
	}
	byVer := d.byVersion[platform]
	if byVer == nil {
		return 0
	}
	return byVer[version]
}

// ComputeAnalytics computes the analytics document for product over the last
// days UTC+8 calendar days ending today. It never fails on missing/corrupt
// analytics files; those are skipped as empty.
func (s *Service) ComputeAnalytics(product string, days int) AnalyticsResponse {
	unlock := s.locks.Lock(product)
	defer unlock()

	now := s.now()
	nowUTC := now.UTC()
	today := analyticsDayKey(now)
	windowDates := make([]string, 0, days)
	for i := days - 1; i >= 0; i-- {
		windowDates = append(windowDates, addAnalyticsDays(today, -i))
	}
	if len(windowDates) == 0 {
		windowDates = append(windowDates, today)
	}
	windowStart := windowDates[0]
	windowEnd := today
	inWindow := func(date string) bool { return date >= windowStart && date <= windowEnd }

	resp := AnalyticsResponse{
		Product:        product,
		GeneratedAt:    nowUTC.Format(time.RFC3339),
		Days:           days,
		LatestVersions: map[string]string{},
		SampleNote:     analyticsSampleNote,
		Daily:          make([]AnalyticsDaily, 0, len(windowDates)),
		Platforms:      []AnalyticsPlatform{},
		Segments: AnalyticsSegments{
			Archs:      []AnalyticsArchSegment{},
			OSVersions: []AnalyticsOSVersionSegment{},
			Locales:    []AnalyticsLocaleSegment{},
		},
		VersionDistribution: []AnalyticsVersionDist{},
		Adoption:            []AnalyticsAdoption{},
		Stale:               []AnalyticsStale{},
		UpdateEvents:        []AnalyticsUpdateEvent{},
		UpdateFrequency:     make([]AnalyticsUpdateFrequency, 0, len(windowDates)),
		Retention: AnalyticsRetention{
			Cohorts: []AnalyticsCohort{},
		},
		Downloads: []AnalyticsDownload{},
		Checks:    []AnalyticsCheck{},
	}

	rawInstalls := s.readInstallsFile(product)
	installCutoff := now.Add(-analyticsInstallRetentionDays * 24 * time.Hour)
	installs := make(map[string]analyticsInstall, len(rawInstalls.Installs))
	for key, rec := range rawInstalls.Installs {
		if t, err := time.Parse(time.RFC3339, rec.LastSeen); err == nil && t.Before(installCutoff) {
			continue
		}
		installs[key] = rec
	}
	dailyDocs := s.loadAnalyticsDailyFiles(product)

	// Per-day platform/version active snapshots (only devices with install
	// records contribute to breakdowns).
	dayStats := make(map[string]analyticsDayStats, len(dailyDocs))
	for date, doc := range dailyDocs {
		stats := analyticsDayStats{
			byPlatform: map[string]int{},
			byVersion:  map[string]map[string]int{},
		}
		for key, version := range doc.Active {
			rec, ok := installs[key]
			if !ok {
				continue
			}
			stats.byPlatform[rec.Platform]++
			if stats.byVersion[rec.Platform] == nil {
				stats.byVersion[rec.Platform] = map[string]int{}
			}
			stats.byVersion[rec.Platform][version]++
		}
		dayStats[date] = stats
	}
	statsFor := func(date string) analyticsDayStats {
		if st, ok := dayStats[date]; ok {
			return st
		}
		return analyticsDayStats{}
	}

	activeForDates := func(dates []string) map[string]struct{} {
		set := map[string]struct{}{}
		for _, date := range dates {
			if doc := dailyDocs[date]; doc != nil {
				for key := range doc.Active {
					set[key] = struct{}{}
				}
			}
		}
		return set
	}
	lastNDates := func(n int) []string {
		out := make([]string, 0, n)
		for i := n - 1; i >= 0; i-- {
			out = append(out, addAnalyticsDays(today, -i))
		}
		return out
	}
	active1d := activeForDates(lastNDates(1))
	active7d := activeForDates(lastNDates(7))
	active30d := activeForDates(lastNDates(30))
	activeWindow := activeForDates(windowDates)

	// New installs by firstSeen UTC+8 date.
	newByDate := map[string][]string{}
	newInstallsTotal := 0
	for key, rec := range installs {
		fs, err := time.Parse(time.RFC3339, rec.FirstSeen)
		if err != nil {
			continue
		}
		day := analyticsDayKey(fs)
		if inWindow(day) {
			newByDate[day] = append(newByDate[day], key)
			newInstallsTotal++
		}
	}
	returning := 0
	for key := range activeWindow {
		rec, ok := installs[key]
		if !ok {
			continue
		}
		fs, err := time.Parse(time.RFC3339, rec.FirstSeen)
		if err != nil {
			continue
		}
		if analyticsDayKey(fs) < windowStart {
			returning++
		}
	}
	inactiveCutoff := now.Add(-30 * 24 * time.Hour)
	inactive := 0
	for _, rec := range installs {
		ls, err := time.Parse(time.RFC3339, rec.LastSeen)
		if err == nil && ls.Before(inactiveCutoff) {
			inactive++
		}
	}

	updatesTotal := 0
	downloadsTotal := 0
	checksTotal := 0
	for _, date := range windowDates {
		doc := dailyDocs[date]
		if doc == nil {
			continue
		}
		updatesTotal += len(doc.Updates)
		for _, n := range doc.Downloads {
			downloadsTotal += int(n)
		}
		for _, n := range doc.Checks {
			checksTotal += int(n)
		}
	}

	// Platform totals within the query window.
	platformCounts := map[string]int{}
	for key := range activeWindow {
		if rec, ok := installs[key]; ok {
			platformCounts[rec.Platform]++
		}
	}
	totalActive := len(activeWindow)

	resp.Totals = AnalyticsTotals{
		ActiveInstalls: map[string]int{
			"1d":  len(active1d),
			"7d":  len(active7d),
			"30d": len(active30d),
		},
		StickinessDauMau:    analyticsRatio(len(active1d), len(active30d)),
		KnownInstalls:       len(installs),
		NewInstalls:         newInstallsTotal,
		ReturningInstalls:   returning,
		InactiveInstalls30d: inactive,
		Updates:             updatesTotal,
		Downloads:           downloadsTotal,
		Checks:              checksTotal,
		UpdatesPerActive:    analyticsRatio(updatesTotal, totalActive),
	}

	// Daily series.
	for _, date := range windowDates {
		doc := dailyDocs[date]
		entry := AnalyticsDaily{
			Date:        date,
			ByPlatform:  map[string]int{"mac": 0, "android": 0},
			NewInstalls: len(newByDate[date]),
		}
		if doc != nil {
			entry.Active = len(doc.Active)
			entry.Updates = len(doc.Updates)
			for _, n := range doc.Downloads {
				entry.Downloads += int(n)
			}
			for _, n := range doc.Checks {
				entry.Checks += int(n)
			}
		}
		for platform, count := range statsFor(date).byPlatform {
			entry.ByPlatform[platform] = count
		}
		resp.Daily = append(resp.Daily, entry)
	}

	// Platforms.
	for platform, count := range platformCounts {
		if count == 0 {
			continue
		}
		resp.Platforms = append(resp.Platforms, AnalyticsPlatform{
			Platform:       platform,
			ActiveInstalls: count,
			Share:          analyticsRatio(count, totalActive),
		})
	}
	sort.Slice(resp.Platforms, func(i, j int) bool {
		pi, pj := platformOrder(resp.Platforms[i].Platform), platformOrder(resp.Platforms[j].Platform)
		if pi != pj {
			return pi < pj
		}
		if resp.Platforms[i].Platform != resp.Platforms[j].Platform {
			return resp.Platforms[i].Platform < resp.Platforms[j].Platform
		}
		return resp.Platforms[i].ActiveInstalls > resp.Platforms[j].ActiveInstalls
	})

	// Segments.
	type archKey struct{ platform, arch string }
	type osKey struct{ platform, osVersion string }
	archCounts := map[archKey]int{}
	osCounts := map[osKey]int{}
	localeCounts := map[string]int{}
	versionCounts := map[string]map[string]int{}
	for key := range activeWindow {
		rec, ok := installs[key]
		if !ok {
			continue
		}
		if rec.Arch != "" {
			archCounts[archKey{rec.Platform, rec.Arch}]++
		}
		if rec.OSVersion != "" {
			osCounts[osKey{rec.Platform, rec.OSVersion}]++
		}
		if rec.Locale != "" {
			localeCounts[rec.Locale]++
		}
		if rec.LastVersion != "" {
			if versionCounts[rec.Platform] == nil {
				versionCounts[rec.Platform] = map[string]int{}
			}
			versionCounts[rec.Platform][rec.LastVersion]++
		}
	}
	for k, count := range archCounts {
		resp.Segments.Archs = append(resp.Segments.Archs, AnalyticsArchSegment{
			Platform: k.platform,
			Arch:     k.arch,
			Installs: count,
			Share:    analyticsRatio(count, platformCounts[k.platform]),
		})
	}
	sort.Slice(resp.Segments.Archs, func(i, j int) bool {
		a, b := resp.Segments.Archs[i], resp.Segments.Archs[j]
		if platformOrder(a.Platform) != platformOrder(b.Platform) {
			return platformOrder(a.Platform) < platformOrder(b.Platform)
		}
		if a.Platform != b.Platform {
			return a.Platform < b.Platform
		}
		if a.Installs != b.Installs {
			return a.Installs > b.Installs
		}
		return a.Arch < b.Arch
	})
	for k, count := range osCounts {
		resp.Segments.OSVersions = append(resp.Segments.OSVersions, AnalyticsOSVersionSegment{
			Platform:  k.platform,
			OSVersion: k.osVersion,
			Installs:  count,
			Share:     analyticsRatio(count, platformCounts[k.platform]),
		})
	}
	sort.Slice(resp.Segments.OSVersions, func(i, j int) bool {
		a, b := resp.Segments.OSVersions[i], resp.Segments.OSVersions[j]
		if platformOrder(a.Platform) != platformOrder(b.Platform) {
			return platformOrder(a.Platform) < platformOrder(b.Platform)
		}
		if a.Platform != b.Platform {
			return a.Platform < b.Platform
		}
		if a.Installs != b.Installs {
			return a.Installs > b.Installs
		}
		return a.OSVersion < b.OSVersion
	})
	for locale, count := range localeCounts {
		resp.Segments.Locales = append(resp.Segments.Locales, AnalyticsLocaleSegment{
			Locale:   locale,
			Installs: count,
			Share:    analyticsRatio(count, totalActive),
		})
	}
	sort.Slice(resp.Segments.Locales, func(i, j int) bool {
		a, b := resp.Segments.Locales[i], resp.Segments.Locales[j]
		if a.Installs != b.Installs {
			return a.Installs > b.Installs
		}
		return a.Locale < b.Locale
	})

	// Release manifest information (stable channel).
	platforms, perr := s.manifestPlatforms(product)
	if perr != nil {
		s.log.Warn("failed to list platforms for analytics", "product", product, "error", perr)
	}
	stableVersions := map[string][]manifest.Manifest{} // platform -> stable manifests (desc)
	stableVersionBy := map[string]map[string]manifest.Manifest{}
	allVersionBy := map[string]map[string]manifest.Manifest{}
	for _, platform := range platforms {
		if latest, ok, lerr := s.pickLatestManifest(product, platform); lerr == nil && ok {
			resp.LatestVersions[platform] = latest.Version
		}
		manifests, serr := s.scanVersionManifests(product, platform, manifest.ChannelStable)
		if serr != nil {
			s.log.Warn("failed to scan stable versions for analytics", "product", product, "platform", platform, "error", serr)
		} else {
			stableVersions[platform] = manifests
			byVersion := map[string]manifest.Manifest{}
			for _, m := range manifests {
				byVersion[m.Version] = m
			}
			stableVersionBy[platform] = byVersion
			allBy := make(map[string]manifest.Manifest, len(byVersion))
			for version, m := range byVersion {
				allBy[version] = m
			}
			allVersionBy[platform] = allBy
		}
		// Other channels are only a fallback for publishedAt lookups (e.g.
		// update events targeting a preview build).
		channels, cerr := s.manifestChannels(product, platform)
		if cerr != nil {
			continue
		}
		allBy := allVersionBy[platform]
		if allBy == nil {
			allBy = map[string]manifest.Manifest{}
			allVersionBy[platform] = allBy
		}
		for _, channel := range channels {
			if channel == manifest.ChannelStable {
				continue
			}
			other, oerr := s.scanVersionManifests(product, platform, channel)
			if oerr != nil {
				continue
			}
			for _, m := range other {
				if _, exists := allBy[m.Version]; !exists {
					allBy[m.Version] = m
				}
			}
		}
	}
	publishedAtFor := func(platform, version string) (time.Time, bool) {
		if by := stableVersionBy[platform]; by != nil {
			if m, ok := by[version]; ok {
				if t, err := time.Parse(time.RFC3339, m.PublishedAt); err == nil {
					return t, true
				}
			}
		}
		if by := allVersionBy[platform]; by != nil {
			if m, ok := by[version]; ok {
				if t, err := time.Parse(time.RFC3339, m.PublishedAt); err == nil {
					return t, true
				}
			}
		}
		return time.Time{}, false
	}
	versionManifestFor := func(platform, version string) (manifest.Manifest, bool) {
		if by := stableVersionBy[platform]; by != nil {
			if m, ok := by[version]; ok {
				return m, true
			}
		}
		if by := allVersionBy[platform]; by != nil {
			if m, ok := by[version]; ok {
				return m, true
			}
		}
		return manifest.Manifest{}, false
	}

	// Version distribution (window active devices by install lastVersion).
	for platform, byVersion := range versionCounts {
		latest := resp.LatestVersions[platform]
		for version, count := range byVersion {
			isLatest := latest != "" && version == latest
			outdated := latest != "" && manifest.CompareVersions(version, latest) < 0
			resp.VersionDistribution = append(resp.VersionDistribution, AnalyticsVersionDist{
				Version:  version,
				Platform: platform,
				Installs: count,
				Share:    analyticsRatio(count, platformCounts[platform]),
				IsLatest: isLatest,
				Outdated: outdated,
			})
		}
	}
	sort.Slice(resp.VersionDistribution, func(i, j int) bool {
		a, b := resp.VersionDistribution[i], resp.VersionDistribution[j]
		if platformOrder(a.Platform) != platformOrder(b.Platform) {
			return platformOrder(a.Platform) < platformOrder(b.Platform)
		}
		if a.Platform != b.Platform {
			return a.Platform < b.Platform
		}
		if a.Installs != b.Installs {
			return a.Installs > b.Installs
		}
		return analyticsVersionBefore(a.Version, b.Version)
	})

	// Adoption curves for every stable version manifest.
	retentionStart := addAnalyticsDays(today, -(analyticsDailyRetentionDays - 1))
	adoptionDayShare := func(pubDay string, offset int, platform, version string) float64 {
		target := addAnalyticsDays(pubDay, offset)
		if target > today || target < retentionStart {
			return 0
		}
		st := statsFor(target)
		return analyticsRatio(st.versionActive(platform, version), st.platformActive(platform))
	}
	for _, platform := range platforms {
		todayStats := statsFor(today)
		for _, m := range stableVersions[platform] {
			pubTime, err := time.Parse(time.RFC3339, m.PublishedAt)
			if err != nil {
				continue
			}
			pubDay := analyticsDayKey(pubTime)
			todayCount := todayStats.versionActive(platform, m.Version)
			daily := make([]AnalyticsAdoptionDay, 0)
			if pubDay <= today {
				start := pubDay
				if start < retentionStart {
					start = retentionStart
				}
				for date := start; date <= today; date = addAnalyticsDays(date, 1) {
					st := statsFor(date)
					count := st.versionActive(platform, m.Version)
					daily = append(daily, AnalyticsAdoptionDay{
						Date:     date,
						Installs: count,
						Share:    analyticsRatio(count, st.platformActive(platform)),
					})
				}
			}
			resp.Adoption = append(resp.Adoption, AnalyticsAdoption{
				Version:          m.Version,
				Platform:         platform,
				PublishedAt:      m.PublishedAt,
				DaysSinceRelease: analyticsDaysBetween(pubDay, today),
				Installs:         todayCount,
				ShareOfActive:    analyticsRatio(todayCount, todayStats.platformActive(platform)),
				Share24h:         adoptionDayShare(pubDay, 1, platform, m.Version),
				Share7d:          adoptionDayShare(pubDay, 7, platform, m.Version),
				DailyInstalls:    daily,
			})
		}
	}
	sort.Slice(resp.Adoption, func(i, j int) bool {
		a, b := resp.Adoption[i], resp.Adoption[j]
		if platformOrder(a.Platform) != platformOrder(b.Platform) {
			return platformOrder(a.Platform) < platformOrder(b.Platform)
		}
		if a.Platform != b.Platform {
			return a.Platform < b.Platform
		}
		return analyticsVersionBefore(a.Version, b.Version)
	})

	// Stale (outdated) versions among window active devices.
	for platform, latest := range resp.LatestVersions {
		if latest == "" {
			continue
		}
		staleCounts := map[string]int{}
		for key := range activeWindow {
			rec, ok := installs[key]
			if !ok || rec.Platform != platform || rec.LastVersion == "" {
				continue
			}
			if manifest.CompareVersions(rec.LastVersion, latest) < 0 {
				staleCounts[rec.LastVersion]++
			}
		}
		for version, count := range staleCounts {
			behind := 0
			for _, m := range stableVersions[platform] {
				if manifest.CompareVersions(m.Version, version) > 0 && manifest.CompareVersions(m.Version, latest) <= 0 {
					behind++
				}
			}
			if behind < 1 {
				behind = 1
			}
			releasedAt := ""
			daysSince := 0
			if m, ok := versionManifestFor(platform, version); ok {
				releasedAt = m.PublishedAt
				if t, err := time.Parse(time.RFC3339, m.PublishedAt); err == nil {
					daysSince = analyticsDaysBetween(analyticsDayKey(t), today)
				}
			}
			resp.Stale = append(resp.Stale, AnalyticsStale{
				Version:          version,
				Platform:         platform,
				Installs:         count,
				Share:            analyticsRatio(count, platformCounts[platform]),
				VersionsBehind:   behind,
				ReleasedAt:       releasedAt,
				DaysSinceRelease: daysSince,
			})
		}
	}
	sort.Slice(resp.Stale, func(i, j int) bool {
		a, b := resp.Stale[i], resp.Stale[j]
		if platformOrder(a.Platform) != platformOrder(b.Platform) {
			return platformOrder(a.Platform) < platformOrder(b.Platform)
		}
		if a.Platform != b.Platform {
			return a.Platform < b.Platform
		}
		if a.Installs != b.Installs {
			return a.Installs > b.Installs
		}
		return analyticsVersionBefore(a.Version, b.Version)
	})

	// Update events, update frequency, adoption latency and funnel.
	type updateKey struct{ from, to, platform string }
	eventCounts := map[updateKey]int{}
	updatedDevices := map[string]struct{}{}
	fallbackSeq := 0
	var windowEvents []analyticsUpdateEvent
	for _, date := range windowDates {
		doc := dailyDocs[date]
		if doc == nil {
			continue
		}
		for _, ev := range doc.Updates {
			eventCounts[updateKey{ev.From, ev.To, ev.Platform}]++
			windowEvents = append(windowEvents, ev)
			if ev.InstallKey != "" {
				updatedDevices[ev.InstallKey] = struct{}{}
			} else {
				// Older/hand-written fixtures without a stored key: treat each
				// event as its own device (best effort).
				fallbackSeq++
				updatedDevices["fallback:"+ev.From+"|"+ev.To+"|"+ev.Platform+"|"+ev.At+"#"+strconv.Itoa(fallbackSeq)] = struct{}{}
			}
		}
	}
	for k, count := range eventCounts {
		resp.UpdateEvents = append(resp.UpdateEvents, AnalyticsUpdateEvent{
			From:     k.from,
			To:       k.to,
			Platform: k.platform,
			Count:    count,
		})
	}
	sort.Slice(resp.UpdateEvents, func(i, j int) bool {
		a, b := resp.UpdateEvents[i], resp.UpdateEvents[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if platformOrder(a.Platform) != platformOrder(b.Platform) {
			return platformOrder(a.Platform) < platformOrder(b.Platform)
		}
		if a.From != b.From {
			return a.From < b.From
		}
		if a.Platform != b.Platform {
			return a.Platform < b.Platform
		}
		return a.To < b.To
	})

	for _, date := range windowDates {
		doc := dailyDocs[date]
		updates := 0
		active := 0
		if doc != nil {
			updates = len(doc.Updates)
			active = len(doc.Active)
		}
		resp.UpdateFrequency = append(resp.UpdateFrequency, AnalyticsUpdateFrequency{
			Date:             date,
			Updates:          updates,
			UpdatesPerActive: analyticsRatio(updates, active),
		})
	}

	latencies := make([]float64, 0, len(windowEvents))
	for _, ev := range windowEvents {
		published, ok := publishedAtFor(ev.Platform, ev.To)
		if !ok {
			continue
		}
		at, err := time.Parse(time.RFC3339, ev.At)
		if err != nil {
			continue
		}
		latencies = append(latencies, at.Sub(published).Hours())
	}
	sort.Float64s(latencies)
	resp.ReleaseAdoption = AnalyticsReleaseAdoption{
		P50Hours: analyticsPercentile(latencies, 50),
		P75Hours: analyticsPercentile(latencies, 75),
		P90Hours: analyticsPercentile(latencies, 90),
	}

	firstLaunchNewVersion := 0
	for _, keys := range newByDate {
		for _, key := range keys {
			rec, ok := installs[key]
			if !ok {
				continue
			}
			if latest := resp.LatestVersions[rec.Platform]; latest != "" && rec.FirstVersion == latest {
				firstLaunchNewVersion++
			}
		}
	}
	resp.UpdateFunnel = AnalyticsUpdateFunnel{
		Checks:                checksTotal,
		Downloads:             downloadsTotal,
		UpdatedDevices:        len(updatedDevices),
		FirstLaunchNewVersion: firstLaunchNewVersion,
	}

	// Retention: D1/D7/D14/D30 cohorts by firstSeen date in the window.
	cohortDates := make([]string, 0, len(newByDate))
	for date := range newByDate {
		cohortDates = append(cohortDates, date)
	}
	sort.Strings(cohortDates)
	retainedTotals := map[int]int{1: 0, 7: 0, 14: 0, 30: 0}
	eligibleTotals := map[int]int{1: 0, 7: 0, 14: 0, 30: 0}
	retentionWindow := func(keys []string, cohortDate string, daysAfter int, todayDate string) AnalyticsRetain {
		target := addAnalyticsDays(cohortDate, daysAfter)
		if target > todayDate {
			return AnalyticsRetain{}
		}
		eligible := len(keys)
		retained := 0
		if doc := dailyDocs[target]; doc != nil {
			for _, key := range keys {
				if _, ok := doc.Active[key]; ok {
					retained++
				}
			}
		}
		retainedTotals[daysAfter] += retained
		eligibleTotals[daysAfter] += eligible
		return AnalyticsRetain{Eligible: eligible, Retained: retained, Rate: analyticsRatio(retained, eligible)}
	}
	for _, cohortDate := range cohortDates {
		keys := newByDate[cohortDate]
		if len(keys) == 0 {
			continue
		}
		resp.Retention.Cohorts = append(resp.Retention.Cohorts, AnalyticsCohort{
			CohortDate:  cohortDate,
			NewInstalls: len(keys),
			D1:          retentionWindow(keys, cohortDate, 1, today),
			D7:          retentionWindow(keys, cohortDate, 7, today),
			D14:         retentionWindow(keys, cohortDate, 14, today),
			D30:         retentionWindow(keys, cohortDate, 30, today),
		})
	}
	resp.Retention.D1Rate = analyticsRatio(retainedTotals[1], eligibleTotals[1])
	resp.Retention.D7Rate = analyticsRatio(retainedTotals[7], eligibleTotals[7])
	resp.Retention.D14Rate = analyticsRatio(retainedTotals[14], eligibleTotals[14])
	resp.Retention.D30Rate = analyticsRatio(retainedTotals[30], eligibleTotals[30])

	// Downloads aggregated by version/platform/filename with web/app split.
	type dlKey struct{ version, platform, filename string }
	type dlAgg struct {
		count    int
		web      int
		app      int
		lastTime time.Time
		hasTime  bool
	}
	dlAggs := map[dlKey]*dlAgg{}
	for _, date := range windowDates {
		doc := dailyDocs[date]
		if doc == nil {
			continue
		}
		dayStart, _ := analyticsDayTime(date)
		for key, n := range doc.Downloads {
			parts := strings.Split(key, "/")
			if len(parts) != 4 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
				continue
			}
			platform, version, filename, source := parts[0], parts[1], parts[2], parts[3]
			k := dlKey{version: version, platform: platform, filename: filename}
			agg := dlAggs[k]
			if agg == nil {
				agg = &dlAgg{}
				dlAggs[k] = agg
			}
			agg.count += int(n)
			switch source {
			case "web":
				agg.web += int(n)
			case "app":
				agg.app += int(n)
			}
			t := dayStart
			if raw, has := doc.DownloadLastAt[key]; has {
				if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
					t = parsed
				}
			}
			if !agg.hasTime || t.After(agg.lastTime) {
				agg.lastTime = t
				agg.hasTime = true
			}
		}
	}
	for k, agg := range dlAggs {
		lastAt := ""
		if agg.hasTime {
			lastAt = agg.lastTime.Format(time.RFC3339)
		}
		resp.Downloads = append(resp.Downloads, AnalyticsDownload{
			Version:          k.version,
			Platform:         k.platform,
			Filename:         k.filename,
			Count:            agg.count,
			Web:              agg.web,
			App:              agg.app,
			LastDownloadedAt: lastAt,
		})
	}
	sort.Slice(resp.Downloads, func(i, j int) bool {
		a, b := resp.Downloads[i], resp.Downloads[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if platformOrder(a.Platform) != platformOrder(b.Platform) {
			return platformOrder(a.Platform) < platformOrder(b.Platform)
		}
		if a.Platform != b.Platform {
			return a.Platform < b.Platform
		}
		if a.Version != b.Version {
			return analyticsVersionBefore(a.Version, b.Version)
		}
		return a.Filename < b.Filename
	})

	// Update-check requests aggregated by platform/version.
	type checkKey struct{ version, platform string }
	checkCounts := map[checkKey]int{}
	for _, date := range windowDates {
		doc := dailyDocs[date]
		if doc == nil {
			continue
		}
		for key, n := range doc.Checks {
			parts := strings.Split(key, "/")
			if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
				continue
			}
			checkCounts[checkKey{version: parts[1], platform: parts[0]}] += int(n)
		}
	}
	for k, count := range checkCounts {
		resp.Checks = append(resp.Checks, AnalyticsCheck{
			Version:  k.version,
			Platform: k.platform,
			Count:    count,
		})
	}
	sort.Slice(resp.Checks, func(i, j int) bool {
		a, b := resp.Checks[i], resp.Checks[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if platformOrder(a.Platform) != platformOrder(b.Platform) {
			return platformOrder(a.Platform) < platformOrder(b.Platform)
		}
		if a.Platform != b.Platform {
			return a.Platform < b.Platform
		}
		return analyticsVersionBefore(a.Version, b.Version)
	})

	// Telemetry summary.
	resp.Telemetry = AnalyticsTelemetrySummary{
		InstallsKnown: len(installs),
	}
	var lastHeartbeat time.Time
	haveHeartbeat := false
	for _, rec := range installs {
		if t, err := time.Parse(time.RFC3339, rec.LastSeen); err == nil {
			if !haveHeartbeat || t.After(lastHeartbeat) {
				lastHeartbeat = t
				haveHeartbeat = true
			}
		}
	}
	if haveHeartbeat {
		formatted := lastHeartbeat.UTC().Format(time.RFC3339)
		resp.Telemetry.LastHeartbeatAt = &formatted
	}
	return resp
}
