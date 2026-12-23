package manifest

import (
	"errors"
	"net/url"
	"strings"
)

// parseHTTPURL parses an absolute http(s) URL without control characters.
func parseHTTPURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, errors.New("URL is empty")
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return nil, errors.New("URL contains control characters")
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("URL is not valid")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, errors.New("URL must use http or https")
	}
	if u.Host == "" {
		return nil, errors.New("URL must include a host")
	}
	u.Scheme = scheme
	return u, nil
}

// ValidateBaseURL validates a configured distribution base URL and returns it
// without a trailing slash.
func ValidateBaseURL(raw string) (string, error) {
	u, err := parseHTTPURL(raw)
	if err != nil {
		return "", err
	}
	if u.User != nil {
		return "", errors.New("base URL must not contain userinfo")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("base URL must not contain a query or fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}
