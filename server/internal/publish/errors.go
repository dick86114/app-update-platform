package publish

import (
	"fmt"
	"net/http"

	"github.com/dick86114/app-update-platform/server/internal/manifest"
)

// APIError is an error that maps directly to an HTTP JSON error response.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s (%d): %s", e.Code, e.Status, e.Message)
}

func apiErr(status int, code, format string, args ...any) *APIError {
	return &APIError{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

func errInternal(format string, args ...any) *APIError {
	return apiErr(http.StatusInternalServerError, "internal_error", format, args...)
}

// mapValidationError converts a manifest.ValidationError to a 400 APIError.
func mapValidationError(err error) *APIError {
	if ve, ok := err.(*manifest.ValidationError); ok {
		return &APIError{Status: http.StatusBadRequest, Code: ve.Code, Message: ve.Error()}
	}
	return apiErr(http.StatusBadRequest, "bad_request", "%s", err.Error())
}
