package publish

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
)

func (h *Handler) handleAdminTokenRotate(w http.ResponseWriter, r *http.Request, product string) {
	res, err := h.svc.RotateToken(product)
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleAdminRetentionGet(w http.ResponseWriter, r *http.Request, product string) {
	settings, err := h.svc.GetRetention(product)
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *Handler) handleAdminRetentionPut(w http.ResponseWriter, r *http.Request, product string) {
	if !h.requireJSONContentType(w, r) {
		return
	}
	data, ok := h.readJSONBody(w, r, maxProfileBodyBytes)
	if !ok {
		return
	}
	var in RetentionInput
	if err := json.Unmarshal(data, &in); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_retention", "keepVersions must be an integer, keepDays must be an integer and autoCleanup must be a boolean"))
			return
		}
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_request", "request body is not valid JSON"))
		return
	}
	settings, err := h.svc.SaveRetention(product, in)
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *Handler) handleAdminStorageGet(w http.ResponseWriter, r *http.Request, product string) {
	usage, err := h.svc.StorageUsage(product)
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, usage)
}

func (h *Handler) readDryRunBody(w http.ResponseWriter, r *http.Request) (bool, bool) {
	if !h.requireJSONContentType(w, r) {
		return false, false
	}
	data, ok := h.readJSONBody(w, r, maxProfileBodyBytes)
	if !ok {
		return false, false
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return false, true
	}
	var req struct {
		DryRun bool `json:"dryRun"`
	}
	if err := json.Unmarshal(data, &req); err != nil {
		h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_request", "request body is not valid JSON"))
		return false, false
	}
	return req.DryRun, true
}

func (h *Handler) handleAdminCleanup(w http.ResponseWriter, r *http.Request, product string) {
	dryRun, ok := h.readDryRunBody(w, r)
	if !ok {
		return
	}
	res, err := h.svc.Cleanup(product, dryRun, h.svc.BaseURLForRequest(r))
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleAdminSweep(w http.ResponseWriter, r *http.Request, product string) {
	dryRun, ok := h.readDryRunBody(w, r)
	if !ok {
		return
	}
	res, err := h.svc.Sweep(product, dryRun, h.svc.BaseURLForRequest(r))
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleAdminReleaseDelete(w http.ResponseWriter, r *http.Request, product, platform, version string) {
	res, err := h.svc.DeleteRelease(product, platform, version, h.svc.BaseURLForRequest(r))
	if err != nil {
		h.writeAPIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
