package publish

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/atomicfile"
	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

const (
	adminFieldMax       = 256
	adminReleaseURLMax  = 2048
	adminDisplayNameMax = 512
)

// handleAdminPublish accepts a multipart/form-data publish request bound to
// the URL product, streams the installer to a temp file while hashing it,
// then reuses the regular manifest validation and publish pipeline.
func (h *Handler) handleAdminPublish(w http.ResponseWriter, r *http.Request, product string) {
	cfg := h.svc.cfg
	if r.ContentLength > cfg.MaxBodyBytes {
		h.writeAPIError(w, r, apiErr(http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds %d bytes", cfg.MaxBodyBytes))
		return
	}
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		h.writeAPIError(w, r, apiErr(http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be multipart/form-data with a boundary"))
		return
	}

	body := http.MaxBytesReader(w, r.Body, cfg.MaxBodyBytes)
	if rc := http.NewResponseController(w); rc != nil {
		_ = rc.SetReadDeadline(time.Now().Add(cfg.UploadTimeout))
		defer func() { _ = rc.SetReadDeadline(time.Time{}) }()
	}

	mr := multipart.NewReader(body, params["boundary"])
	fields := make(map[string]string)
	var file *uploadedAsset
	fileName := ""
	fileSeen := false

	cleanup := func() {
		if file != nil && file.tempPath != "" {
			_ = os.Remove(file.tempPath)
		}
	}
	fail := func(e *APIError) {
		cleanup()
		h.writeAPIError(w, r, e)
	}

	for {
		part, perr := mr.NextPart()
		if errors.Is(perr, io.EOF) {
			break
		}
		if perr != nil {
			fail(mapReadError(perr, cfg))
			return
		}
		name := part.FormName()
		switch name {
		case "file":
			if fileSeen {
				_ = part.Close()
				fail(apiErr(http.StatusBadRequest, "duplicate_asset", "multipart field \"file\" was sent more than once"))
				return
			}
			fn := part.FileName()
			ua, aerr := h.receiveAdminFile(part)
			_ = part.Close()
			if aerr != nil {
				fail(aerr)
				return
			}
			file = ua
			fileSeen = true
			fileName = fn

		case "platform", "channel", "version", "arch", "notes", "versionCode", "mandatory", "minSupportedVersion", "releasePageURL", "displayName", "allowReplace":
			if _, dup := fields[name]; dup {
				_ = part.Close()
				fail(apiErr(http.StatusBadRequest, "invalid_field", "multipart field %q was sent more than once", name))
				return
			}
			limit := int64(adminFieldMax)
			switch name {
			case "notes":
				limit = int64(cfg.MaxNotesBytes)
			case "releasePageURL":
				limit = adminReleaseURLMax
			case "displayName":
				limit = adminDisplayNameMax
			case "versionCode", "mandatory", "allowReplace":
				limit = 32
			}
			val, rerr := readLimited(part, limit)
			_ = part.Close()
			if rerr != nil {
				if _, ok := rerr.(tooLargeError); ok {
					if name == "notes" {
						fail(apiErr(http.StatusBadRequest, "invalid_notes", "notes exceeds %d bytes", cfg.MaxNotesBytes))
					} else {
						fail(apiErr(http.StatusBadRequest, "invalid_field", "value for %s is too long", name))
					}
					return
				}
				fail(mapFieldReadError(rerr, "invalid_field", "invalid value for "+name))
				return
			}
			fields[name] = string(val)

		default:
			// Unknown multipart fields are ignored and never written.
			_ = part.Close()
		}
	}

	defer cleanup()

	if !fileSeen || file == nil {
		fail(apiErr(http.StatusBadRequest, "missing_asset", "multipart field \"file\" is required"))
		return
	}
	if fileName == "" {
		fail(apiErr(http.StatusBadRequest, "invalid_filename", "file part must include a filename"))
		return
	}

	var versionCode *int64
	if raw := strings.TrimSpace(fields["versionCode"]); raw != "" {
		n, perr := strconv.ParseInt(raw, 10, 64)
		if perr != nil {
			fail(apiErr(http.StatusBadRequest, "invalid_version_code", "versionCode must be an integer"))
			return
		}
		versionCode = &n
	}
	parseBoolField := func(key string) (*bool, *APIError) {
		raw, ok := fields[key]
		if !ok {
			return nil, nil
		}
		b, perr := strconv.ParseBool(strings.TrimSpace(raw))
		if perr != nil {
			return nil, apiErr(http.StatusBadRequest, "invalid_field", "%s must be true or false", key)
		}
		return &b, nil
	}
	mandatory, merr := parseBoolField("mandatory")
	if merr != nil {
		fail(merr)
		return
	}
	allowReplace, aerr := parseBoolField("allowReplace")
	if aerr != nil {
		fail(aerr)
		return
	}
	var minSupported *string
	if raw, ok := fields["minSupportedVersion"]; ok {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			minSupported = &trimmed
		}
	}

	size := file.size
	req := manifest.PublishRequest{
		Product:             product,
		Platform:            fields["platform"],
		Channel:             fields["channel"],
		Version:             fields["version"],
		VersionCode:         versionCode,
		Notes:               fields["notes"],
		Mandatory:           mandatory != nil && *mandatory,
		MinSupportedVersion: minSupported,
		ReleasePageURL:      fields["releasePageURL"],
		AllowReplace:        allowReplace != nil && *allowReplace,
		Assets: []manifest.PublishAsset{{
			Arch:        fields["arch"],
			Filename:    fileName,
			DisplayName: fields["displayName"],
			SHA256:      file.sha256,
			Size:        &size,
		}},
	}
	v, verr := manifest.ValidatePublish(req, cfg.Limits())
	if verr != nil {
		fail(mapValidationError(verr))
		return
	}

	res, perr := h.svc.Publish(PublishInput{
		Validated: v,
		BaseURL:   h.svc.BaseURLForRequest(r),
		Assets:    []UploadedAsset{{TempPath: file.tempPath, SHA256: file.sha256, Size: file.size}},
	})
	if perr != nil {
		cleanup()
		h.writeAPIError(w, r, perr)
		return
	}
	// Publish either moved or removed the temp file; make sure nothing is left.
	cleanup()
	file.tempPath = ""
	writeJSON(w, res.Status, publishResponseFor(res))
}

func publishResponseFor(res PublishResult) publishResponse {
	return publishResponse{
		Product:            res.Manifest.Product,
		Platform:           res.Manifest.Platform,
		Channel:            res.Manifest.Channel,
		Version:            res.Manifest.Version,
		ManifestURL:        res.ManifestURL,
		VersionManifestURL: res.VersionManifestURL,
		LandingURL:         res.LandingURL,
		Assets:             res.Manifest.Assets,
	}
}

// receiveAdminFile streams the multipart file part into <data>/tmp, hashing as
// it goes and enforcing the upload size limits.
func (h *Handler) receiveAdminFile(part *multipart.Part) (*uploadedAsset, *APIError) {
	cfg := h.svc.cfg
	tmpDir := filepath.Join(cfg.DataDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return nil, errInternal("create temp directory: %v", err)
	}
	tmp, err := os.CreateTemp(tmpDir, "upload-*.part")
	if err != nil {
		return nil, errInternal("create temp file: %v", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	hsh := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmp, hsh), io.LimitReader(part, cfg.MaxFileBytes+1))
	if copyErr != nil {
		cleanup()
		var mbe *http.MaxBytesError
		if errors.As(copyErr, &mbe) {
			return nil, apiErr(http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds %d bytes", cfg.MaxBodyBytes)
		}
		return nil, apiErr(http.StatusBadRequest, "malformed_multipart", "failed to read file: %v", copyErr)
	}
	if n > cfg.MaxFileBytes {
		cleanup()
		return nil, apiErr(http.StatusRequestEntityTooLarge, "file_too_large", "file exceeds maximum file size of %d bytes", cfg.MaxFileBytes)
	}
	if n == 0 {
		cleanup()
		return nil, apiErr(http.StatusBadRequest, "empty_asset", "uploaded file is empty")
	}
	if err := atomicfile.SyncAndClose(tmp, 0o644); err != nil {
		_ = os.Remove(tmpPath)
		return nil, errInternal("finalize temp file: %v", err)
	}
	return &uploadedAsset{
		index:    0,
		tempPath: tmpPath,
		sha256:   hex.EncodeToString(hsh.Sum(nil)),
		size:     n,
	}, nil
}
