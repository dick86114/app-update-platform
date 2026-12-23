// Package auth implements per-product bearer token authentication. The
// server only ever stores SHA-256 hashes of tokens; comparisons are performed
// in constant time against every configured product so timing does not reveal
// which product a token belongs to.
package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Authenticator maps token hashes to product IDs.
type Authenticator struct {
	entries []entry
}

type entry struct {
	product string
	hash    [sha256.Size]byte
}

// HashToken returns the lowercase hex SHA-256 of a bearer token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// New builds an Authenticator from a product -> SHA-256 hex map.
func New(tokens map[string]string) (*Authenticator, error) {
	if len(tokens) == 0 {
		return nil, errors.New("no product tokens configured")
	}
	products := make([]string, 0, len(tokens))
	for p := range tokens {
		products = append(products, p)
	}
	sort.Strings(products)

	a := &Authenticator{}
	seen := make(map[[sha256.Size]byte]string, len(tokens))
	for _, p := range products {
		raw, err := hex.DecodeString(tokens[p])
		if err != nil || len(raw) != sha256.Size {
			return nil, fmt.Errorf("token hash for product %q must be 64 hex characters", p)
		}
		var h [sha256.Size]byte
		copy(h[:], raw)
		if other, dup := seen[h]; dup {
			return nil, fmt.Errorf("products %q and %q share the same token hash", other, p)
		}
		seen[h] = p
		a.entries = append(a.entries, entry{product: p, hash: h})
	}
	return a, nil
}

// Authenticate checks a bearer token against every configured product hash
// using constant-time comparison. It returns the product bound to the token,
// or ok=false when the token is not valid for any product.
func (a *Authenticator) Authenticate(token string) (product string, ok bool) {
	if a == nil || token == "" {
		return "", false
	}
	sum := sha256.Sum256([]byte(token))
	var matched string
	var found int
	for _, e := range a.entries {
		eq := subtle.ConstantTimeCompare(sum[:], e.hash[:])
		// Branch-free accumulation: record the match without early exit.
		if eq == 1 {
			matched = e.product
		}
		found |= eq
	}
	if found != 1 {
		return "", false
	}
	return matched, true
}

// ParseAuthorization extracts the bearer token from an Authorization header
// value. The scheme is matched case-insensitively.
func ParseAuthorization(header string) (token string, ok bool) {
	header = strings.TrimSpace(header)
	if header == "" {
		return "", false
	}
	i := strings.IndexByte(header, ' ')
	if i <= 0 {
		return "", false
	}
	if !strings.EqualFold(header[:i], "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(header[i+1:])
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", false
	}
	return token, true
}
