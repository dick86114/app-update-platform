package publish

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/atomicfile"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

const (
	// historySchemaVersion is the only history.json schema version written.
	historySchemaVersion = 1
	// maxHistoryIndexEntries caps the releases array of history.json.
	maxHistoryIndexEntries = 100
)

// History is the static release history index stored at
// manifests/<product>/<platform>/<channel>/history.json (schemaVersion 1).
// It is a public read-only document designed for update clients to render
// release notes and version history from the distribution origin.
type History struct {
	SchemaVersion int              `json:"schemaVersion"`
	Product       string           `json:"product"`
	Platform      string           `json:"platform"`
	Channel       string           `json:"channel"`
	GeneratedAt   string           `json:"generatedAt"`
	Releases      []HistoryRelease `json:"releases"`
}

// HistoryRelease is one release entry in history.json. Assets are deliberately
// omitted to keep the index small; clients fetch latest.json or
// versions/<version>.json for download URLs and checksums.
type HistoryRelease struct {
	Version             string  `json:"version"`
	VersionCode         int64   `json:"versionCode"`
	PublishedAt         string  `json:"publishedAt"`
	Notes               string  `json:"notes"`
	Mandatory           bool    `json:"mandatory"`
	MinSupportedVersion *string `json:"minSupportedVersion"`
	ReleasePageURL      string  `json:"releasePageURL"`
}

// historyPath returns the data-directory path of history.json for
// product/platform/channel.
func (s *Service) historyPath(product, platform, channel string) (string, error) {
	return safeJoin(s.cfg.DataDir, "manifests", product, platform, channel, "history.json")
}

// buildHistory assembles a History document from validated manifests. Releases
// are sorted by semantic version descending, capped at maxHistoryIndexEntries
// and never include assets. An empty input still produces a non-nil slices so
// the JSON contains "releases": [].
func buildHistory(product, platform, channel string, manifests []manifest.Manifest, generatedAt time.Time) History {
	sorted := append([]manifest.Manifest(nil), manifests...)
	sort.Slice(sorted, func(i, j int) bool {
		return manifest.CompareVersions(sorted[i].Version, sorted[j].Version) > 0
	})
	if len(sorted) > maxHistoryIndexEntries {
		sorted = sorted[:maxHistoryIndexEntries]
	}
	releases := make([]HistoryRelease, 0, len(sorted))
	for _, m := range sorted {
		releases = append(releases, HistoryRelease{
			Version:             m.Version,
			VersionCode:         m.VersionCode,
			PublishedAt:         m.PublishedAt,
			Notes:               m.Notes,
			Mandatory:           m.Mandatory,
			MinSupportedVersion: m.MinSupportedVersion,
			ReleasePageURL:      m.ReleasePageURL,
		})
	}
	return History{
		SchemaVersion: historySchemaVersion,
		Product:       product,
		Platform:      platform,
		Channel:       channel,
		GeneratedAt:   generatedAt.UTC().Format(time.RFC3339),
		Releases:      releases,
	}
}

// marshalHistory encodes h in the same stable, human-readable form as
// manifest.Marshal: HTML escaping disabled, two-space indent, trailing newline.
func marshalHistory(h History) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(h); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// scanVersionManifests loads every valid version manifest under
// manifests/<product>/<platform>/<channel>/versions/*.json. Unreadable,
// corrupt and identity-mismatched files are skipped with a warning; the result
// is sorted by semantic version descending. A missing versions directory yields
// (nil, nil).
func (s *Service) scanVersionManifests(product, platform, channel string) ([]manifest.Manifest, error) {
	versionsDir, err := safeJoin(s.cfg.DataDir, "manifests", product, platform, channel, "versions")
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(versionsDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	items := make([]manifest.Manifest, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		version := strings.TrimSuffix(e.Name(), ".json")
		if !manifest.ValidVersion(version) {
			continue
		}
		data, rerr := os.ReadFile(filepath.Join(versionsDir, e.Name()))
		if rerr != nil {
			s.log.Warn("skipping unreadable version manifest",
				"product", product, "platform", platform, "channel", channel,
				"version", version, "file", e.Name(), "error", rerr)
			continue
		}
		m, perr := manifest.ParseManifest(data)
		if perr != nil {
			s.log.Warn("skipping corrupt version manifest",
				"product", product, "platform", platform, "channel", channel,
				"version", version, "file", e.Name(), "error", perr)
			continue
		}
		if m.Product != product || m.Platform != platform || m.Channel != channel || m.Version != version {
			s.log.Warn("skipping mismatched version manifest",
				"product", product, "platform", platform, "channel", channel,
				"version", version, "file", e.Name())
			continue
		}
		items = append(items, m)
	}
	sort.Slice(items, func(i, j int) bool {
		return manifest.CompareVersions(items[i].Version, items[j].Version) > 0
	})
	return items, nil
}

// regenerateHistory rebuilds manifests/<product>/<platform>/<channel>/history.json
// from the versions/*.json manifests on disk using an atomic write. The caller
// must hold the product lock (or be in single-threaded startup).
func (s *Service) regenerateHistory(product, platform, channel string) error {
	manifests, err := s.scanVersionManifests(product, platform, channel)
	if err != nil {
		return fmt.Errorf("scan version manifests: %w", err)
	}
	history := buildHistory(product, platform, channel, manifests, s.now())
	data, err := marshalHistory(history)
	if err != nil {
		return fmt.Errorf("encode history index: %w", err)
	}
	path, err := s.historyPath(product, platform, channel)
	if err != nil {
		return err
	}
	if err := atomicfile.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write history index: %w", err)
	}
	return nil
}

// regenerateHistories rebuilds history.json for every existing valid
// platform/channel directory of product. Every directory is attempted even when
// one fails; all failures are returned joined. The caller must hold the product
// lock.
func (s *Service) regenerateHistories(product string) error {
	productDir, err := safeJoin(s.cfg.DataDir, "manifests", product)
	if err != nil {
		return err
	}
	platformEntries, err := os.ReadDir(productDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, pe := range platformEntries {
		if !pe.IsDir() || !manifest.ValidPlatform(pe.Name()) {
			continue
		}
		platform := pe.Name()
		platformDir, err := safeJoin(productDir, platform)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", platform, err))
			continue
		}
		channelEntries, err := os.ReadDir(platformDir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", platform, err))
			continue
		}
		for _, ce := range channelEntries {
			if !ce.IsDir() || !manifest.ValidChannel(ce.Name()) {
				continue
			}
			channel := ce.Name()
			if err := s.regenerateHistory(product, platform, channel); err != nil {
				errs = append(errs, fmt.Errorf("%s/%s: %w", platform, channel, err))
			}
		}
	}
	return errors.Join(errs...)
}

// backfillHistories generates history.json for every existing product's valid
// platform/channel directories on startup, so data published before history
// indexes existed is available without re-publishing. Failures are logged and
// never block startup or the remaining directories/products.
func (s *Service) backfillHistories() {
	manifestsDir, err := safeJoin(s.cfg.DataDir, "manifests")
	if err != nil {
		s.log.Warn("skipping history index backfill", "error", err)
		return
	}
	entries, err := os.ReadDir(manifestsDir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		s.log.Warn("skipping history index backfill", "error", err)
		return
	}
	var products []string
	for _, e := range entries {
		if e.IsDir() && manifest.ValidProduct(e.Name()) {
			products = append(products, e.Name())
		}
	}
	sort.Strings(products)
	for _, product := range products {
		if err := s.regenerateHistories(product); err != nil {
			s.log.Warn("failed to backfill history index", "product", product, "error", err)
		}
	}
}
