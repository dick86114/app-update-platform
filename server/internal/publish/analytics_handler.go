package publish

import (
	"net/http"
	"strconv"
)

const (
	analyticsDefaultDays = 30
	analyticsMinDays     = 1
	analyticsMaxDays     = 365
)

// handleAdminAnalytics serves
// GET /api/v1/admin/products/{product}/analytics?days=30.
func (h *Handler) handleAdminAnalytics(w http.ResponseWriter, r *http.Request, product string) {
	days := analyticsDefaultDays
	if values, present := r.URL.Query()["days"]; present {
		if len(values) == 0 {
			h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_days", "days must be an integer between %d and %d", analyticsMinDays, analyticsMaxDays))
			return
		}
		n, err := strconv.Atoi(values[0])
		if err != nil || n < analyticsMinDays || n > analyticsMaxDays {
			h.writeAPIError(w, r, apiErr(http.StatusBadRequest, "invalid_days", "days must be an integer between %d and %d", analyticsMinDays, analyticsMaxDays))
			return
		}
		days = n
	}
	resp := h.svc.ComputeAnalytics(product, days)
	writeJSON(w, http.StatusOK, resp)
}
