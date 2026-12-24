package publish

import (
	"bytes"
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
	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

// Retention policy constants and bounds.
const (
	RetentionSchemaVersion = 1
	DefaultKeepVersions    = 5
	DefaultKeepDays        = 0
	MinKeepVersions        = 1
	MaxKeepVersions        = 100
	MinKeepDays            = 0
	MaxKeepDays            = 3650
)

// RetentionSettings is the persisted cleanup policy for a product
// (<DataDir>/settings/<product>.json).
type RetentionSettings struct {
	SchemaVersion int    `json:"schemaVersion"`
	Product       string `json:"product"`
	KeepVersions  int    `json:"keepVersions"`
	KeepDays      int    `json:"keepDays"`
	AutoCleanup   bool   `json:"autoCleanup"`
	UpdatedAt     string `json:"updatedAt"`
}

// RetentionInput carries the editable fields accepted by
// PUT /api/v1/admin/products/{product}/retention. Omitted fields keep their
// current value (or the default when no settings file exists yet).
type RetentionInput struct {
	KeepVersions *int  `json:"keepVersions"`
	KeepDays     *int  `json:"keepDays"`
	AutoCleanup  *bool `json:"autoCleanup"`
}

// CleanupCandidate is a version selected for deletion by retention or manual
// cleanup. Bytes is the size of the installer files under
// files/<product>/<platform>/<version>/.
type CleanupCandidate struct {
	Platform    string   `json:"platform"`
	Version     string   `json:"version"`
	Bytes       int64    `json:"bytes"`
	Channels    []string `json:"channels"`
	PublishedAt string   `json:"publishedAt"`
	Reason      string   `json:"reason"`
}

// CleanupSkip is a version that would otherwise be a candidate but is kept.
type CleanupSkip struct {
	Platform string `json:"platform"`
	Version  string `json:"version"`
	Reason   string `json:"reason"`
}

// CleanupResult is the response of POST /api/v1/admin/products/{product}/cleanup.
type CleanupResult struct {
	DryRun       bool               `json:"dryRun"`
	KeepVersions int                `json:"keepVersions"`
	KeepDays     int                `json:"keepDays"`
	Candidates   []CleanupCandidate `json:"candidates"`
	Skipped      []CleanupSkip      `json:"skipped"`
	Deleted      []CleanupCandidate `json:"deleted"`
	FreedBytes   int64              `json:"freedBytes"`
}

// DeleteReleaseResult is the response of
// DELETE /api/v1/admin/products/{product}/releases/{platform}/{version}.
type DeleteReleaseResult struct {
	Deleted    bool   `json:"deleted"`
	Platform   string `json:"platform"`
	Version    string `json:"version"`
	FreedBytes int64  `json:"freedBytes"`
}

func (s *Service) settingsDir() string {
	return filepath.Join(s.cfg.DataDir, "settings")
}

func (s *Service) retentionPath(product string) (string, error) {
	if !manifest.ValidProduct(product) {
		return "", fmt.Errorf("invalid product %q", product)
	}
	return safeJoin(s.cfg.DataDir, "settings", product+".json")
}

func defaultRetention(product string) RetentionSettings {
	return RetentionSettings{
		SchemaVersion: RetentionSchemaVersion,
		Product:       product,
		KeepVersions:  DefaultKeepVersions,
		KeepDays:      DefaultKeepDays,
		AutoCleanup:   true,
	}
}

func validateRetentionValues(keepVersions, keepDays int) *APIError {
	if keepVersions < MinKeepVersions || keepVersions > MaxKeepVersions {
		return apiErr(http.StatusBadRequest, "invalid_retention", "keepVersions must be between %d and %d", MinKeepVersions, MaxKeepVersions)
	}
	if keepDays < MinKeepDays || keepDays > MaxKeepDays {
		return apiErr(http.StatusBadRequest, "invalid_retention", "keepDays must be between %d and %d", MinKeepDays, MaxKeepDays)
	}
	return nil
}

// loadRetention reads the product's settings file, falling back to defaults
// (keepVersions=5, keepDays=0, autoCleanup=true) when it is missing or
// unreadable/corrupt.
func (s *Service) loadRetention(product string) RetentionSettings {
	def := defaultRetention(product)
	path, err := s.retentionPath(product)
	if err != nil {
		return def
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return def
	}
	if err != nil {
		s.log.Warn("ignoring unreadable retention settings", "product", product, "error", err)
		return def
	}
	var settings RetentionSettings
	dec := json.NewDecoder(bytes.NewReader(data))
	if derr := dec.Decode(&settings); derr != nil {
		s.log.Warn("ignoring corrupt retention settings", "product", product, "error", derr)
		return def
	}
	var trailing any
	if derr := dec.Decode(&trailing); !errors.Is(derr, io.EOF) {
		s.log.Warn("ignoring retention settings with trailing data", "product", product)
		return def
	}
	if settings.SchemaVersion != RetentionSchemaVersion || settings.Product != product {
		s.log.Warn("ignoring retention settings with mismatched envelope", "product", product)
		return def
	}
	if verr := validateRetentionValues(settings.KeepVersions, settings.KeepDays); verr != nil {
		s.log.Warn("ignoring retention settings out of range", "product", product, "error", verr)
		return def
	}
	return settings
}

func encodeRetention(settings RetentionSettings) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(settings); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *Service) writeRetention(product string, settings RetentionSettings) error {
	dir := s.settingsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create settings directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("chmod settings directory: %w", err)
	}
	path, err := s.retentionPath(product)
	if err != nil {
		return err
	}
	data, err := encodeRetention(settings)
	if err != nil {
		return fmt.Errorf("encode retention settings: %w", err)
	}
	if err := atomicfile.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write retention settings: %w", err)
	}
	return nil
}

// GetRetention returns the effective retention settings for product.
func (s *Service) GetRetention(product string) (RetentionSettings, error) {
	var zero RetentionSettings
	if err := manifest.ValidateProductField(product); err != nil {
		return zero, mapValidationError(err)
	}
	unlock := s.locks.Lock(product)
	defer unlock()
	return s.loadRetention(product), nil
}

// SaveRetention validates and persists retention settings for product and
// returns the saved values. The new policy applies to subsequent cleanup runs
// immediately.
func (s *Service) SaveRetention(product string, in RetentionInput) (RetentionSettings, error) {
	var zero RetentionSettings
	if err := manifest.ValidateProductField(product); err != nil {
		return zero, mapValidationError(err)
	}
	unlock := s.locks.Lock(product)
	defer unlock()

	settings := s.loadRetention(product)
	if in.KeepVersions != nil {
		settings.KeepVersions = *in.KeepVersions
	}
	if in.KeepDays != nil {
		settings.KeepDays = *in.KeepDays
	}
	if in.AutoCleanup != nil {
		settings.AutoCleanup = *in.AutoCleanup
	}
	if verr := validateRetentionValues(settings.KeepVersions, settings.KeepDays); verr != nil {
		return zero, verr
	}
	settings.SchemaVersion = RetentionSchemaVersion
	settings.Product = product
	settings.UpdatedAt = s.now().UTC().Format(timeFormatRFC3339)
	if err := s.writeRetention(product, settings); err != nil {
		return zero, errInternal("save retention settings: %v", err)
	}
	s.log.Info("retention settings updated", "product", product, "keepVersions", settings.KeepVersions, "keepDays", settings.KeepDays, "autoCleanup", settings.AutoCleanup)
	return settings, nil
}

// keepByPublishTime evaluates the keepDays condition for one manifest.
// keepDays must be > 0. A missing or unparseable publishedAt is treated
// conservatively as kept and reported via issue so the caller can record a
// skipped entry and avoid deleting a version by mistake.
func keepByPublishTime(raw string, keepDays int, now time.Time) (kept bool, issue string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return true, "missing_published_at"
	}
	published, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return true, "invalid_published_at"
	}
	return now.Sub(published) <= time.Duration(keepDays)*24*time.Hour, ""
}

// evaluateChannelRetention applies the retention rule to one
// (product, platform, channel) version list. manifests must be sorted by
// semantic version descending. A version is kept when it is the channel's
// latest, within keepVersions, or (keepDays > 0) published within keepDays
// days; any other version is returned as a candidate with a reason code.
func evaluateChannelRetention(platform, latest string, manifests []manifest.Manifest, keepVersions, keepDays int, now time.Time) (candidates map[string]string, skipped []CleanupSkip, conservative map[string]bool) {
	candidates = make(map[string]string)
	conservative = make(map[string]bool)
	for i, m := range manifests {
		if m.Version == latest {
			continue
		}
		if i < keepVersions {
			continue
		}
		if keepDays > 0 {
			kept, issue := keepByPublishTime(m.PublishedAt, keepDays, now)
			if issue != "" {
				skipped = append(skipped, CleanupSkip{Platform: platform, Version: m.Version, Reason: issue})
				conservative[m.Version] = true
				continue
			}
			if kept {
				continue
			}
			candidates[m.Version] = "exceeds_keep_versions_and_days"
			continue
		}
		candidates[m.Version] = "exceeds_keep_versions"
	}
	return candidates, skipped, conservative
}

// manifestPlatforms returns valid platform directories for product under
// manifests/, sorted mac, android, others. A missing product directory yields
// (nil, nil).
func (s *Service) manifestPlatforms(product string) ([]string, error) {
	productDir, err := safeJoin(s.cfg.DataDir, "manifests", product)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(productDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	platforms := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && manifest.ValidPlatform(e.Name()) {
			platforms = append(platforms, e.Name())
		}
	}
	sort.Slice(platforms, func(i, j int) bool {
		oi, oj := platformOrder(platforms[i]), platformOrder(platforms[j])
		if oi != oj {
			return oi < oj
		}
		return platforms[i] < platforms[j]
	})
	return platforms, nil
}

// manifestChannels returns valid channel directories for product/platform
// under manifests/, sorted stable, beta, preview, others. A missing platform
// directory yields (nil, nil).
func (s *Service) manifestChannels(product, platform string) ([]string, error) {
	platformDir, err := safeJoin(s.cfg.DataDir, "manifests", product, platform)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(platformDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	channels := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && manifest.ValidChannel(e.Name()) {
			channels = append(channels, e.Name())
		}
	}
	sort.Slice(channels, func(i, j int) bool {
		ci, cj := channelOrder(channels[i]), channelOrder(channels[j])
		if ci != cj {
			return ci < cj
		}
		return channels[i] < channels[j]
	})
	return channels, nil
}

// computeCleanupLocked evaluates retention across every platform and channel
// of product and returns deduplicated candidates and skipped entries. The
// caller must hold the product lock.
func (s *Service) computeCleanupLocked(product string, keepVersions, keepDays int, now time.Time) ([]CleanupCandidate, []CleanupSkip, error) {
	platforms, err := s.manifestPlatforms(product)
	if err != nil {
		return nil, nil, errInternal("list platforms for %s: %v", product, err)
	}
	candidates := make([]CleanupCandidate, 0)
	skipped := make([]CleanupSkip, 0)
	for _, platform := range platforms {
		channels, cerr := s.manifestChannels(product, platform)
		if cerr != nil {
			s.log.Warn("skipping platform during retention evaluation", "product", product, "platform", platform, "error", cerr)
			continue
		}
		channelsWithVersion := make(map[string]map[string]struct{})
		flagged := make(map[string]string)
		publishedAt := make(map[string]string)
		conservative := make(map[string]bool)
		for _, channel := range channels {
			manifests, serr := s.scanVersionManifests(product, platform, channel)
			if serr != nil {
				s.log.Warn("skipping channel during retention evaluation", "product", product, "platform", platform, "channel", channel, "error", serr)
				continue
			}
			if len(manifests) == 0 {
				continue
			}
			latest := s.latestVersionFor(product, platform, channel)
			manifestByVersion := make(map[string]manifest.Manifest, len(manifests))
			for _, m := range manifests {
				manifestByVersion[m.Version] = m
				if channelsWithVersion[m.Version] == nil {
					channelsWithVersion[m.Version] = make(map[string]struct{})
				}
				channelsWithVersion[m.Version][channel] = struct{}{}
			}
			chCandidates, chSkipped, chConservative := evaluateChannelRetention(platform, latest, manifests, keepVersions, keepDays, now)
			skipped = append(skipped, chSkipped...)
			for version := range chConservative {
				conservative[version] = true
			}
			for version, reason := range chCandidates {
				if _, exists := flagged[version]; !exists {
					flagged[version] = reason
					if m, ok := manifestByVersion[version]; ok {
						publishedAt[version] = m.PublishedAt
					}
				}
			}
		}

		versionSet := make(map[string]struct{}, len(channelsWithVersion))
		for version := range channelsWithVersion {
			versionSet[version] = struct{}{}
		}
		versions := make([]string, 0, len(versionSet))
		for version := range versionSet {
			versions = append(versions, version)
		}
		sort.Slice(versions, func(i, j int) bool {
			return manifest.CompareVersions(versions[i], versions[j]) > 0
		})

		for _, version := range versions {
			reason, isCandidate := flagged[version]
			if !isCandidate {
				continue
			}
			if conservative[version] {
				// Retained conservatively due to a missing/invalid publishedAt
				// in one channel; never delete the shared version directory.
				continue
			}
			refs, lerr := s.latestReferences(product, platform, version)
			if lerr != nil {
				s.log.Warn("skipping cleanup candidate after latest check failed", "product", product, "platform", platform, "version", version, "error", lerr)
				skipped = append(skipped, CleanupSkip{Platform: platform, Version: version, Reason: "latest_check_failed"})
				continue
			}
			if len(refs) > 0 {
				skipped = append(skipped, CleanupSkip{Platform: platform, Version: version, Reason: "referenced_by_latest"})
				continue
			}
			chans := make([]string, 0, len(channelsWithVersion[version]))
			for ch := range channelsWithVersion[version] {
				chans = append(chans, ch)
			}
			sort.Slice(chans, func(i, j int) bool {
				ci, cj := channelOrder(chans[i]), channelOrder(chans[j])
				if ci != cj {
					return ci < cj
				}
				return chans[i] < chans[j]
			})
			candidates = append(candidates, CleanupCandidate{
				Platform:    platform,
				Version:     version,
				Bytes:       s.versionDirBytesTolerant(product, platform, version),
				Channels:    chans,
				PublishedAt: publishedAt[version],
				Reason:      reason,
			})
		}
	}
	skipped = dedupeCleanupSkips(skipped)
	return candidates, skipped, nil
}

func dedupeCleanupSkips(in []CleanupSkip) []CleanupSkip {
	if len(in) == 0 {
		return []CleanupSkip{}
	}
	sort.SliceStable(in, func(i, j int) bool {
		if platformOrder(in[i].Platform) != platformOrder(in[j].Platform) {
			return platformOrder(in[i].Platform) < platformOrder(in[j].Platform)
		}
		if in[i].Platform != in[j].Platform {
			return in[i].Platform < in[j].Platform
		}
		if in[i].Version != in[j].Version {
			return manifest.CompareVersions(in[i].Version, in[j].Version) > 0
		}
		return in[i].Reason < in[j].Reason
	})
	out := make([]CleanupSkip, 0, len(in))
	for _, sk := range in {
		if len(out) > 0 && out[len(out)-1] == sk {
			continue
		}
		out = append(out, sk)
	}
	return out
}

// executeCleanupLocked computes and (unless dryRun) executes retention cleanup
// for product. The caller must hold the product lock.
func (s *Service) executeCleanupLocked(product string, settings RetentionSettings, dryRun bool, baseURL string) (CleanupResult, error) {
	now := s.now().UTC()
	candidates, skipped, err := s.computeCleanupLocked(product, settings.KeepVersions, settings.KeepDays, now)
	if err != nil {
		return CleanupResult{}, err
	}
	result := CleanupResult{
		DryRun:       dryRun,
		KeepVersions: settings.KeepVersions,
		KeepDays:     settings.KeepDays,
		Candidates:   candidates,
		Skipped:      skipped,
		Deleted:      []CleanupCandidate{},
	}
	deletedAny := false
	if !dryRun {
		for _, c := range candidates {
			refs, lerr := s.latestReferences(product, c.Platform, c.Version)
			if lerr != nil || len(refs) > 0 {
				result.Skipped = append(result.Skipped, CleanupSkip{Platform: c.Platform, Version: c.Version, Reason: "referenced_by_latest"})
				continue
			}
			freed, derr := s.deleteVersionFilesAndManifestsLocked(product, c.Platform, c.Version)
			if derr != nil {
				if deletedAny {
					if rerr := s.regenerateLanding(product, baseURL); rerr != nil {
						s.log.Warn("failed to regenerate landing after partial cleanup", "product", product, "error", rerr)
					}
				}
				return result, derr
			}
			deletedAny = true
			result.Deleted = append(result.Deleted, c)
			result.FreedBytes += freed
			s.log.Info("cleanup deleted version", "product", product, "platform", c.Platform, "version", c.Version, "freedBytes", freed)
		}
		result.Skipped = dedupeCleanupSkips(result.Skipped)
		if deletedAny {
			if rerr := s.regenerateLanding(product, baseURL); rerr != nil {
				return result, rerr
			}
		}
	}
	if len(result.Candidates) > 0 || len(result.Deleted) > 0 || len(result.Skipped) > 0 {
		s.log.Info("cleanup completed",
			"product", product,
			"dryRun", dryRun,
			"keepVersions", settings.KeepVersions,
			"keepDays", settings.KeepDays,
			"candidates", len(result.Candidates),
			"deleted", len(result.Deleted),
			"skipped", len(result.Skipped),
			"freedBytes", result.FreedBytes,
		)
	}
	for _, sk := range result.Skipped {
		s.log.Info("cleanup skipped version", "product", product, "platform", sk.Platform, "version", sk.Version, "reason", sk.Reason)
	}
	return result, nil
}

// Cleanup runs retention cleanup for product. dryRun computes candidates and
// skipped entries without deleting anything.
func (s *Service) Cleanup(product string, dryRun bool, baseURL string) (CleanupResult, error) {
	var zero CleanupResult
	if err := manifest.ValidateProductField(product); err != nil {
		return zero, mapValidationError(err)
	}
	unlock := s.locks.Lock(product)
	defer unlock()
	settings := s.loadRetention(product)
	return s.executeCleanupLocked(product, settings, dryRun, baseURL)
}

// autoCleanupAfterPublishLocked runs retention cleanup for the published
// product when autoCleanup is enabled. Errors are logged and never fail the
// publish itself. The caller must hold the product lock.
func (s *Service) autoCleanupAfterPublishLocked(product, baseURL string) {
	settings := s.loadRetention(product)
	if !settings.AutoCleanup {
		return
	}
	res, err := s.executeCleanupLocked(product, settings, false, baseURL)
	if err != nil {
		s.log.Warn("auto cleanup after publish failed", "product", product, "error", err)
		return
	}
	if len(res.Deleted) > 0 || len(res.Skipped) > 0 {
		s.log.Info("auto cleanup after publish",
			"product", product,
			"deleted", len(res.Deleted),
			"skipped", len(res.Skipped),
			"freedBytes", res.FreedBytes,
		)
	}
}

// runStartupCleanup runs retention cleanup once at startup for every
// effective product whose autoCleanup is enabled, after layout and history
// backfill have completed. Failures are logged and never block startup.
func (s *Service) runStartupCleanup() {
	for _, product := range s.productIDs() {
		unlock := s.locks.Lock(product)
		settings := s.loadRetention(product)
		if !settings.AutoCleanup {
			unlock()
			continue
		}
		res, err := s.executeCleanupLocked(product, settings, false, s.cfg.BaseURL)
		unlock()
		if err != nil {
			s.log.Warn("startup cleanup failed", "product", product, "error", err)
			continue
		}
		if len(res.Deleted) > 0 || len(res.Skipped) > 0 {
			s.log.Info("startup cleanup finished",
				"product", product,
				"deleted", len(res.Deleted),
				"skipped", len(res.Skipped),
				"freedBytes", res.FreedBytes,
			)
		}
	}
}

// DeleteRelease deletes one (product, platform, version) across every channel,
// removing manifests and the shared installer directory, then rebuilds the
// landing page and all history indexes. It refuses to delete a version
// referenced by any channel's latest.json and refuses unsafe/symlink paths.
func (s *Service) DeleteRelease(product, platform, version, baseURL string) (DeleteReleaseResult, error) {
	var zero DeleteReleaseResult
	v, err := manifest.ValidateRollbackFields(manifest.RollbackRequest{
		Product:  product,
		Platform: platform,
		Channel:  manifest.ChannelStable,
		Version:  version,
	})
	if err != nil {
		return zero, mapValidationError(err)
	}
	product, platform, version = v.Product, v.Platform, v.Version

	unlock := s.locks.Lock(product)
	defer unlock()

	refs, lerr := s.latestReferences(product, platform, version)
	if lerr != nil {
		return zero, errInternal("scan latest manifests: %v", lerr)
	}
	if len(refs) > 0 {
		return zero, latestProtectedError(product, platform, version, refs)
	}
	exists, eerr := s.versionExistsLocked(product, platform, version)
	if eerr != nil {
		return zero, eerr
	}
	if !exists {
		return zero, apiErr(http.StatusNotFound, "version_not_found", "version %s not found for %s/%s", version, product, platform)
	}
	freed, derr := s.deleteVersionFilesAndManifestsLocked(product, platform, version)
	if derr != nil {
		return zero, derr
	}
	if rerr := s.regenerateLanding(product, baseURL); rerr != nil {
		return zero, rerr
	}
	s.log.Info("release version deleted", "product", product, "platform", platform, "version", version, "freedBytes", freed)
	return DeleteReleaseResult{Deleted: true, Platform: platform, Version: version, FreedBytes: freed}, nil
}

func latestProtectedError(product, platform, version string, refs []latestReference) *APIError {
	channels := make([]string, 0, len(refs))
	for _, ref := range refs {
		channels = append(channels, ref.channel)
	}
	return apiErr(http.StatusConflict, "version_is_latest",
		"version %s for %s/%s is referenced by latest.json of channel(s) %s and cannot be deleted",
		version, product, platform, strings.Join(channels, ", "))
}

// versionExistsLocked reports whether a version manifest exists in any channel
// or the installer directory exists for product/platform/version.
func (s *Service) versionExistsLocked(product, platform, version string) (bool, error) {
	filesDir, err := safeJoin(s.cfg.DataDir, "files", product, platform, version)
	if err != nil {
		return false, errInternal("resolve installer directory: %v", err)
	}
	if _, lerr := os.Lstat(filesDir); lerr == nil {
		return true, nil
	} else if !os.IsNotExist(lerr) {
		return false, errInternal("stat installer directory: %v", lerr)
	}
	channels, cerr := s.manifestChannels(product, platform)
	if cerr != nil {
		return false, errInternal("list channels: %v", cerr)
	}
	for _, channel := range channels {
		path, perr := s.manifestVersionFile(product, platform, channel, version)
		if perr != nil {
			continue
		}
		if _, lerr := os.Lstat(path); lerr == nil {
			return true, nil
		} else if !os.IsNotExist(lerr) {
			return false, errInternal("stat version manifest: %v", lerr)
		}
	}
	return false, nil
}

func unsafePathError(rel string) *APIError {
	return apiErr(http.StatusConflict, "unsafe_path", "refusing to follow symbolic link or unsafe path: %s", rel)
}

// checkNoSymlinkPath verifies that every existing path component of
// <dataDir>/<elems...> is not a symbolic link. Missing components are allowed.
func (s *Service) checkNoSymlinkPath(elems ...string) error {
	root := s.cfg.DataDir
	if _, err := safeJoin(root, elems...); err != nil {
		return apiErr(http.StatusConflict, "unsafe_path", "unsafe path: %v", err)
	}
	cur := root
	for i, e := range elems {
		cur = filepath.Join(cur, e)
		info, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return errInternal("stat %s: %v", strings.Join(elems[:i+1], "/"), err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return unsafePathError(strings.Join(elems[:i+1], "/"))
		}
	}
	return nil
}

// inspectVersionDirForRemoval validates that the installer directory for
// product/platform/version is a plain directory tree with no symbolic links
// and returns its regular-file byte count. Missing directories are tolerated.
func (s *Service) inspectVersionDirForRemoval(product, platform, version string) (int64, bool, error) {
	elems := []string{"files", product, platform, version}
	if err := s.checkNoSymlinkPath(elems...); err != nil {
		return 0, false, err
	}
	dir, err := safeJoin(s.cfg.DataDir, elems...)
	if err != nil {
		return 0, false, apiErr(http.StatusConflict, "unsafe_path", "unsafe path: %v", err)
	}
	info, lerr := os.Lstat(dir)
	if os.IsNotExist(lerr) {
		return 0, false, nil
	}
	if lerr != nil {
		return 0, false, errInternal("stat installer directory: %v", lerr)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return 0, true, unsafePathError(strings.Join(elems, "/"))
	}
	if !info.IsDir() {
		return 0, true, unsafePathError(strings.Join(elems, "/"))
	}
	var total int64
	walkErr := filepath.WalkDir(dir, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			if os.IsNotExist(werr) {
				return nil
			}
			return werr
		}
		if p == dir {
			return nil
		}
		rel, rerr := filepath.Rel(s.cfg.DataDir, p)
		if rerr != nil {
			return rerr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return unsafePathError(filepath.ToSlash(rel))
		}
		if d.IsDir() {
			return nil
		}
		finfo, ierr := d.Info()
		if ierr != nil {
			if os.IsNotExist(ierr) {
				return nil
			}
			return ierr
		}
		if !finfo.Mode().IsRegular() {
			return apiErr(http.StatusConflict, "unsafe_path", "refusing to delete non-regular file: %s", filepath.ToSlash(rel))
		}
		total += finfo.Size()
		return nil
	})
	if walkErr != nil {
		if ae, ok := walkErr.(*APIError); ok {
			return 0, true, ae
		}
		return 0, true, errInternal("scan installer directory: %v", walkErr)
	}
	return total, true, nil
}

// deleteVersionFilesAndManifestsLocked removes a version's manifests in every
// channel and its shared files directory, returning the installer bytes freed.
// It performs path-safety and latest-reference checks before deleting
// anything, so a rejected request leaves the data untouched. The caller must
// hold the product lock and rebuild landing/history afterwards.
func (s *Service) deleteVersionFilesAndManifestsLocked(product, platform, version string) (int64, error) {
	refs, lerr := s.latestReferences(product, platform, version)
	if lerr != nil {
		return 0, errInternal("scan latest manifests: %v", lerr)
	}
	if len(refs) > 0 {
		return 0, latestProtectedError(product, platform, version, refs)
	}
	channels, cerr := s.manifestChannels(product, platform)
	if cerr != nil {
		return 0, errInternal("list channels: %v", cerr)
	}
	type manifestTarget struct {
		channel string
		path    string
	}
	var targets []manifestTarget
	for _, channel := range channels {
		elems := []string{"manifests", product, platform, channel, "versions", version + ".json"}
		path, perr := s.manifestVersionFile(product, platform, channel, version)
		if perr != nil {
			return 0, apiErr(http.StatusConflict, "unsafe_path", "unsafe version manifest path: %v", perr)
		}
		if err := s.checkNoSymlinkPath(elems...); err != nil {
			return 0, err
		}
		info, lerr := os.Lstat(path)
		if os.IsNotExist(lerr) {
			continue
		}
		if lerr != nil {
			return 0, errInternal("stat version manifest: %v", lerr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return 0, unsafePathError(strings.Join(elems, "/"))
		}
		if info.IsDir() {
			return 0, unsafePathError(strings.Join(elems, "/"))
		}
		targets = append(targets, manifestTarget{channel: channel, path: path})
	}
	freed, filesDirExists, ierr := s.inspectVersionDirForRemoval(product, platform, version)
	if ierr != nil {
		return 0, ierr
	}
	filesDir, ferr := safeJoin(s.cfg.DataDir, "files", product, platform, version)
	if ferr != nil {
		return 0, apiErr(http.StatusConflict, "unsafe_path", "unsafe installer path: %v", ferr)
	}

	for _, t := range targets {
		if err := os.Remove(t.path); err != nil && !os.IsNotExist(err) {
			return 0, errInternal("remove version manifest for channel %s: %v", t.channel, err)
		}
		_ = atomicfile.SyncDir(filepath.Dir(t.path))
	}
	if filesDirExists {
		if err := os.RemoveAll(filesDir); err != nil {
			return 0, errInternal("remove installer directory: %v", err)
		}
		_ = atomicfile.SyncDir(filepath.Dir(filesDir))
	}
	return freed, nil
}
