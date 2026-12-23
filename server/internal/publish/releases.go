package publish

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/dick86114/app-update-platform/server/internal/atomicfile"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
	"github.com/dick86114/app-update-platform/server/internal/profile"
)

// Release is a stored manifest plus whether the channel's latest.json points
// at this version.
type Release struct {
	manifest.Manifest
	IsLatest bool `json:"isLatest"`
}

// AssetPatch carries optional asset edits for a release. Arch identifies the
// existing asset; Filename and DisplayName are applied only when non-nil.
type AssetPatch struct {
	Arch        string
	Filename    *string
	DisplayName *string
}

// ReleasePatch carries optional metadata edits for a release. Only non-nil
// fields are applied.
type ReleasePatch struct {
	Notes               *string
	Mandatory           *bool
	MinSupportedVersion *string
	ReleasePageURL      *string
	Assets              *[]AssetPatch
}

// ListReleases returns the product profile and all valid release manifests
// ordered by platform (mac, android, others), channel (stable, beta, preview,
// others) and semantic version descending. Corrupt manifest files are skipped
// with a warning.
func (s *Service) ListReleases(product string) (profile.Profile, []Release, error) {
	releases, err := s.listReleaseManifests(product)
	if err != nil {
		return profile.Profile{}, nil, errInternal("list releases for %s: %v", product, err)
	}
	return s.loadProfile(product), releases, nil
}

func platformOrderValue(platform string) int {
	return platformOrder(platform)
}

func channelOrder(channel string) int {
	switch channel {
	case manifest.ChannelStable:
		return 0
	case manifest.ChannelBeta:
		return 1
	case manifest.ChannelPreview:
		return 2
	default:
		return 3
	}
}

func (s *Service) listReleaseManifests(product string) ([]Release, error) {
	out := make([]Release, 0)
	productDir, err := safeJoin(s.cfg.DataDir, "manifests", product)
	if err != nil {
		return nil, err
	}
	platformEntries, err := os.ReadDir(productDir)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var platforms []string
	for _, e := range platformEntries {
		if e.IsDir() && manifest.ValidPlatform(e.Name()) {
			platforms = append(platforms, e.Name())
		}
	}
	sort.Slice(platforms, func(i, j int) bool {
		oi, oj := platformOrderValue(platforms[i]), platformOrderValue(platforms[j])
		if oi != oj {
			return oi < oj
		}
		return platforms[i] < platforms[j]
	})

	for _, platform := range platforms {
		platformDir, perr := safeJoin(productDir, platform)
		if perr != nil {
			return nil, perr
		}
		channelEntries, cerr := os.ReadDir(platformDir)
		if os.IsNotExist(cerr) {
			continue
		}
		if cerr != nil {
			return nil, cerr
		}
		var channels []string
		for _, e := range channelEntries {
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

		for _, channel := range channels {
			latestVersion := s.latestVersionFor(product, platform, channel)
			versionsDir, verr := safeJoin(platformDir, channel, "versions")
			if verr != nil {
				return nil, verr
			}
			entries, rerr := os.ReadDir(versionsDir)
			if os.IsNotExist(rerr) {
				continue
			}
			if rerr != nil {
				return nil, rerr
			}
			rels := make([]Release, 0, len(entries))
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
					continue
				}
				version := strings.TrimSuffix(e.Name(), ".json")
				if !manifest.ValidVersion(version) {
					continue
				}
				data, readErr := os.ReadFile(filepath.Join(versionsDir, e.Name()))
				if readErr != nil {
					s.log.Warn("skipping unreadable version manifest", "product", product, "platform", platform, "channel", channel, "version", version, "error", readErr)
					continue
				}
				m, parseErr := manifest.ParseManifest(data)
				if parseErr != nil {
					s.log.Warn("skipping corrupt version manifest", "product", product, "platform", platform, "channel", channel, "version", version, "error", parseErr)
					continue
				}
				if m.Product != product || m.Platform != platform || m.Channel != channel || m.Version != version {
					s.log.Warn("skipping mismatched version manifest", "product", product, "platform", platform, "channel", channel, "version", version)
					continue
				}
				rels = append(rels, Release{
					Manifest: m,
					IsLatest: latestVersion != "" && version == latestVersion,
				})
			}
			sort.Slice(rels, func(i, j int) bool {
				return manifest.CompareVersions(rels[i].Version, rels[j].Version) > 0
			})
			out = append(out, rels...)
		}
	}
	return out, nil
}

// latestVersionFor returns the version referenced by latest.json for
// product/platform/channel, or "" when the file is missing, corrupt or does
// not belong to this product/platform/channel.
func (s *Service) latestVersionFor(product, platform, channel string) string {
	path, err := s.manifestLatestFile(product, platform, channel)
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.log.Warn("skipping unreadable latest manifest", "product", product, "platform", platform, "channel", channel, "error", err)
		}
		return ""
	}
	m, err := manifest.ParseManifest(data)
	if err != nil {
		s.log.Warn("skipping corrupt latest manifest", "product", product, "platform", platform, "channel", channel, "error", err)
		return ""
	}
	if m.Product != product || m.Platform != platform || m.Channel != channel {
		s.log.Warn("skipping mismatched latest manifest", "product", product, "platform", platform, "channel", channel)
		return ""
	}
	return m.Version
}

// GetRelease returns one release with its isLatest flag.
func (s *Service) GetRelease(product, platform, channel, version string) (Release, error) {
	var zero Release
	v, err := manifest.ValidateRollbackFields(manifest.RollbackRequest{
		Product: product, Platform: platform, Channel: channel, Version: version,
	})
	if err != nil {
		return zero, mapValidationError(err)
	}
	versionPath, err := s.manifestVersionFile(v.Product, v.Platform, v.Channel, v.Version)
	if err != nil {
		return zero, errInternal("resolve version manifest path: %v", err)
	}
	data, err := os.ReadFile(versionPath)
	if os.IsNotExist(err) {
		return zero, apiErr(http.StatusNotFound, "version_not_found", "version %s not found for %s/%s/%s", v.Version, v.Product, v.Platform, v.Channel)
	}
	if err != nil {
		return zero, errInternal("read version manifest: %v", err)
	}
	m, err := manifest.ParseManifest(data)
	if err != nil {
		return zero, apiErr(http.StatusInternalServerError, "corrupt_manifest", "version manifest is corrupt: %v", err)
	}
	if m.Product != v.Product || m.Platform != v.Platform || m.Channel != v.Channel || m.Version != v.Version {
		return zero, apiErr(http.StatusInternalServerError, "corrupt_manifest", "version manifest identity does not match its path")
	}
	latest := s.latestVersionFor(v.Product, v.Platform, v.Channel)
	return Release{Manifest: m, IsLatest: latest == v.Version}, nil
}

type renameOp struct {
	arch    string
	oldName string
	newName string
	sha     string
	size    int64
}

type manifestWrite struct {
	path string
	data []byte
}

// UpdateRelease applies metadata and asset edits to an existing release under
// the product lock. When filenames change, files are hardlinked (or copied)
// to their new paths while the old paths are kept as compatibility aliases;
// the version manifest, the channel latest.json (when it points at this
// version) and any other channel manifests referencing the renamed files are
// rewritten atomically, then the landing page is regenerated.
func (s *Service) UpdateRelease(product, platform, channel, version string, patch ReleasePatch, baseURL string) (Release, string, error) {
	var zero Release
	v, err := manifest.ValidateRollbackFields(manifest.RollbackRequest{
		Product: product, Platform: platform, Channel: channel, Version: version,
	})
	if err != nil {
		return zero, "", mapValidationError(err)
	}
	product, platform, channel, version = v.Product, v.Platform, v.Channel, v.Version

	unlock := s.locks.Lock(product)
	defer unlock()

	versionPath, err := s.manifestVersionFile(product, platform, channel, version)
	if err != nil {
		return zero, "", errInternal("resolve version manifest path: %v", err)
	}
	data, err := os.ReadFile(versionPath)
	if os.IsNotExist(err) {
		return zero, "", apiErr(http.StatusNotFound, "version_not_found", "version %s not found for %s/%s/%s", version, product, platform, channel)
	}
	if err != nil {
		return zero, "", errInternal("read version manifest: %v", err)
	}
	cur, err := manifest.ParseManifest(data)
	if err != nil {
		return zero, "", apiErr(http.StatusInternalServerError, "corrupt_manifest", "version manifest is corrupt: %v", err)
	}
	if cur.Product != product || cur.Platform != platform || cur.Channel != channel || cur.Version != version {
		return zero, "", apiErr(http.StatusInternalServerError, "corrupt_manifest", "version manifest identity does not match its path")
	}

	latestPath, err := s.manifestLatestFile(product, platform, channel)
	if err != nil {
		return zero, "", errInternal("resolve latest manifest path: %v", err)
	}
	latestIsVersion := false
	if ldata, lerr := os.ReadFile(latestPath); lerr == nil {
		if lm, perr := manifest.ParseManifest(ldata); perr != nil {
			s.log.Warn("skipping corrupt latest manifest", "product", product, "platform", platform, "channel", channel, "error", perr)
		} else if lm.Product == product && lm.Platform == platform && lm.Channel == channel && lm.Version == version {
			latestIsVersion = true
		}
	} else if !os.IsNotExist(lerr) {
		return zero, "", errInternal("read latest manifest: %v", lerr)
	}

	updated := cur
	updated.Assets = append([]manifest.Asset(nil), cur.Assets...)

	if patch.Notes != nil {
		if len(*patch.Notes) > s.cfg.MaxNotesBytes {
			return zero, "", apiErr(http.StatusBadRequest, "invalid_notes", "notes exceeds %d bytes", s.cfg.MaxNotesBytes)
		}
		updated.Notes = *patch.Notes
	}
	if patch.Mandatory != nil {
		updated.Mandatory = *patch.Mandatory
	}
	if patch.MinSupportedVersion != nil {
		msv := strings.TrimSpace(*patch.MinSupportedVersion)
		if msv == "" {
			updated.MinSupportedVersion = nil
		} else {
			if !manifest.ValidVersion(msv) {
				return zero, "", apiErr(http.StatusBadRequest, "invalid_min_supported_version", "minSupportedVersion must be a semantic version")
			}
			if manifest.CompareVersions(msv, version) >= 0 {
				return zero, "", apiErr(http.StatusBadRequest, "invalid_min_supported_version", "minSupportedVersion must be less than version %s", version)
			}
			msvCopy := msv
			updated.MinSupportedVersion = &msvCopy
		}
	}
	if patch.ReleasePageURL != nil {
		raw := strings.TrimSpace(*patch.ReleasePageURL)
		if raw == "" {
			updated.ReleasePageURL = ""
		} else {
			clean, uerr := manifest.ValidatePublicURL(raw)
			if uerr != nil {
				return zero, "", apiErr(http.StatusBadRequest, "invalid_release_page_url", "releasePageURL: %s", uerr.Error())
			}
			updated.ReleasePageURL = clean
		}
	}

	var renames []renameOp
	if patch.Assets != nil {
		assets, ops, aerr := applyAssetPatch(cur, *patch.Assets, platform)
		if aerr != nil {
			return zero, "", aerr
		}
		updated.Assets = assets
		renames = ops
		for _, op := range renames {
			for i := range updated.Assets {
				if updated.Assets[i].Arch == op.arch {
					updated.Assets[i].URL = manifest.JoinURL(baseURL, manifest.FilePath(product, platform, version, op.newName))
				}
			}
		}
	}

	var followups []manifestWrite
	if len(renames) > 0 {
		versionDir, derr := safeJoin(s.cfg.DataDir, "files", product, platform, version)
		if derr != nil {
			return zero, "", errInternal("resolve version directory: %v", derr)
		}
		for _, op := range renames {
			oldPath, oerr := safeJoin(versionDir, op.oldName)
			if oerr != nil {
				return zero, "", errInternal("resolve source asset path: %v", oerr)
			}
			newPath, nerr := safeJoin(versionDir, op.newName)
			if nerr != nil {
				return zero, "", errInternal("resolve target asset path: %v", nerr)
			}
			targetOK := false
			info, serr := os.Stat(newPath)
			switch {
			case serr == nil:
				if info.IsDir() {
					return zero, "", apiErr(http.StatusConflict, "file_conflict", "target path for %s is a directory", op.newName)
				}
				if info.Size() == op.size {
					if sh, herr := hashFile(newPath); herr == nil && sh == op.sha {
						targetOK = true
					}
				}
				if !targetOK {
					return zero, "", apiErr(http.StatusConflict, "file_conflict", "file %s already exists for %s/%s/%s with different content", op.newName, product, platform, version)
				}
			case !os.IsNotExist(serr):
				return zero, "", errInternal("stat rename target %s: %v", op.newName, serr)
			}
			if !targetOK {
				st, sterr := os.Stat(oldPath)
				if sterr != nil || st.IsDir() {
					return zero, "", apiErr(http.StatusConflict, "file_missing", "source file %s is missing from the version directory", op.oldName)
				}
			}
		}
		otherWrites, oerr := s.collectRenameFollowups(product, platform, channel, version, renames, baseURL)
		if oerr != nil {
			return zero, "", oerr
		}
		followups = append(followups, otherWrites...)
	}

	// Apply file renames: hardlink old -> new (keeping the old path as a
	// compatibility alias so old URLs keep returning 200), falling back to an
	// atomic copy. An existing target with identical content is reused.
	if len(renames) > 0 {
		versionDir, _ := safeJoin(s.cfg.DataDir, "files", product, platform, version)
		for _, op := range renames {
			oldPath, _ := safeJoin(versionDir, op.oldName)
			newPath, _ := safeJoin(versionDir, op.newName)
			if _, serr := os.Stat(newPath); serr == nil {
				continue
			}
			if err := os.MkdirAll(versionDir, 0o755); err != nil {
				return zero, "", errInternal("create version directory: %v", err)
			}
			if err := os.Chmod(versionDir, 0o755); err != nil {
				return zero, "", errInternal("chmod version directory: %v", err)
			}
			if err := os.Link(oldPath, newPath); err != nil {
				if cerr := copyFileAtomic(oldPath, newPath, 0o644); cerr != nil {
					return zero, "", errInternal("rename asset %s -> %s: %v", op.oldName, op.newName, cerr)
				}
			}
			_ = atomicfile.SyncDir(versionDir)
		}
	}

	curBytes, err := manifest.Marshal(updated)
	if err != nil {
		return zero, "", errInternal("encode manifest: %v", err)
	}
	if err := atomicfile.WriteFile(versionPath, curBytes, 0o644); err != nil {
		return zero, "", errInternal("write version manifest: %v", err)
	}
	if latestIsVersion {
		if err := atomicfile.WriteFile(latestPath, curBytes, 0o644); err != nil {
			return zero, "", errInternal("write latest manifest: %v", err)
		}
	}
	for _, w := range followups {
		if err := atomicfile.WriteFile(w.path, w.data, 0o644); err != nil {
			return zero, "", errInternal("write updated manifest: %v", err)
		}
	}
	if err := s.regenerateLanding(product, baseURL); err != nil {
		return zero, "", err
	}
	return Release{Manifest: updated, IsLatest: latestIsVersion}, manifest.LandingPath(product), nil
}

// collectRenameFollowups returns atomic writes that keep other channels'
// manifests consistent when files of a shared version were renamed. Only
// entries whose filename and SHA-256 match a rename are rewritten.
func (s *Service) collectRenameFollowups(product, platform, currentChannel, version string, renames []renameOp, baseURL string) ([]manifestWrite, error) {
	platformDir, err := safeJoin(s.cfg.DataDir, "manifests", product, platform)
	if err != nil {
		return nil, errInternal("resolve manifests directory: %v", err)
	}
	chEntries, err := os.ReadDir(platformDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, errInternal("list channels: %v", err)
	}
	renameByOld := make(map[string]renameOp, len(renames))
	for _, op := range renames {
		renameByOld[op.oldName] = op
	}
	applyRenames := func(m manifest.Manifest) (manifest.Manifest, bool) {
		changed := false
		for i := range m.Assets {
			op, ok := renameByOld[m.Assets[i].Filename]
			if !ok || m.Assets[i].SHA256 != op.sha {
				continue
			}
			m.Assets[i].Filename = op.newName
			m.Assets[i].URL = manifest.JoinURL(baseURL, manifest.FilePath(product, platform, version, op.newName))
			changed = true
		}
		return m, changed
	}
	var writes []manifestWrite
	for _, e := range chEntries {
		if !e.IsDir() || !manifest.ValidChannel(e.Name()) || e.Name() == currentChannel {
			continue
		}
		ch := e.Name()
		appendUpdated := func(path string, m manifest.Manifest) error {
			nm, changed := applyRenames(m)
			if !changed {
				return nil
			}
			b, merr := manifest.Marshal(nm)
			if merr != nil {
				return errInternal("encode manifest: %v", merr)
			}
			writes = append(writes, manifestWrite{path: path, data: b})
			return nil
		}
		vp, verr := s.manifestVersionFile(product, platform, ch, version)
		if verr == nil {
			if data, rerr := os.ReadFile(vp); rerr == nil {
				m, perr := manifest.ParseManifest(data)
				if perr != nil {
					s.log.Warn("skipping corrupt version manifest", "product", product, "platform", platform, "channel", ch, "version", version, "error", perr)
				} else if m.Product == product && m.Platform == platform && m.Channel == ch && m.Version == version {
					if werr := appendUpdated(vp, m); werr != nil {
						return nil, werr
					}
				}
			} else if !os.IsNotExist(rerr) {
				return nil, errInternal("read version manifest: %v", rerr)
			}
		}
		lp, lerr := s.manifestLatestFile(product, platform, ch)
		if lerr == nil {
			if data, rerr := os.ReadFile(lp); rerr == nil {
				m, perr := manifest.ParseManifest(data)
				if perr != nil {
					s.log.Warn("skipping corrupt latest manifest", "product", product, "platform", platform, "channel", ch, "error", perr)
				} else if m.Product == product && m.Platform == platform && m.Channel == ch && m.Version == version {
					if werr := appendUpdated(lp, m); werr != nil {
						return nil, werr
					}
				}
			} else if !os.IsNotExist(rerr) {
				return nil, errInternal("read latest manifest: %v", rerr)
			}
		}
	}
	return writes, nil
}

func applyAssetPatch(cur manifest.Manifest, patches []AssetPatch, platform string) ([]manifest.Asset, []renameOp, *APIError) {
	if len(patches) == 0 {
		return nil, nil, apiErr(http.StatusBadRequest, "invalid_assets", "assets must include every existing architecture")
	}
	if len(patches) != len(cur.Assets) {
		return nil, nil, apiErr(http.StatusBadRequest, "invalid_assets", "assets must cover exactly the existing architectures (%d)", len(cur.Assets))
	}
	idxByArch := make(map[string]int, len(cur.Assets))
	for i, a := range cur.Assets {
		idxByArch[a.Arch] = i
	}
	out := append([]manifest.Asset(nil), cur.Assets...)
	seenArch := make(map[string]bool, len(patches))
	seenName := make(map[string]string, len(patches))
	var renames []renameOp
	for _, p := range patches {
		arch := strings.TrimSpace(p.Arch)
		idx, ok := idxByArch[arch]
		if !ok {
			return nil, nil, apiErr(http.StatusBadRequest, "invalid_assets", "asset arch %q does not exist in this release", arch)
		}
		if seenArch[arch] {
			return nil, nil, apiErr(http.StatusBadRequest, "invalid_arch", "duplicate asset arch %q", arch)
		}
		seenArch[arch] = true
		curA := cur.Assets[idx]

		newName := curA.Filename
		if p.Filename != nil {
			name := strings.TrimSpace(*p.Filename)
			if !manifest.ValidFilename(platform, name) {
				return nil, nil, apiErr(http.StatusBadRequest, "invalid_filename",
					"assets[%s].filename must match ^[A-Za-z0-9._-]+$, must not start with '.' or contain '..', and must use an allowed extension for the platform", arch)
			}
			if !strings.EqualFold(filenameExt(curA.Filename), filenameExt(name)) {
				return nil, nil, apiErr(http.StatusBadRequest, "invalid_filename",
					"assets[%s].filename must keep the existing extension %s", arch, filenameExt(curA.Filename))
			}
			newName = name
		}

		newDisplay := curA.DisplayName
		if p.DisplayName != nil {
			dn, derr := manifest.ValidateDisplayName(*p.DisplayName)
			if derr != nil {
				return nil, nil, apiErr(http.StatusBadRequest, "invalid_display_name", "assets[%s].displayName: %s", arch, derr.Error())
			}
			newDisplay = dn
		}

		if other, dup := seenName[newName]; dup {
			return nil, nil, apiErr(http.StatusBadRequest, "duplicate_filename", "asset %q uses the same filename as arch %q", arch, other)
		}
		seenName[newName] = arch

		if newName != curA.Filename {
			renames = append(renames, renameOp{arch: arch, oldName: curA.Filename, newName: newName, sha: curA.SHA256, size: curA.Size})
		}
		out[idx].Filename = newName
		out[idx].DisplayName = newDisplay
	}
	return out, renames, nil
}

func filenameExt(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[i:]
	}
	return ""
}

func copyFileAtomic(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := atomicfile.SyncAndClose(tmp, perm); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("sync copy: %w", err)
	}
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	_ = atomicfile.SyncDir(dir)
	return nil
}
