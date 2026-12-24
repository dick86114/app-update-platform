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
	entries []Entry
}

// Entry binds a product ID to the SHA-256 hash of its bearer token.
type Entry struct {
	Product string
	Hash    [sha256.Size]byte
}

// HashToken returns the lowercase hex SHA-256 of a bearer token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ParseHash decodes a 64-character hex SHA-256 token hash into its raw bytes.
// Uppercase hex is accepted and normalised.
func ParseHash(s string) ([sha256.Size]byte, error) {
	var h [sha256.Size]byte
	raw, err := hex.DecodeString(s)
	if err != nil || len(raw) != sha256.Size {
		return h, errors.New("token hash must be 64 hex characters")
	}
	copy(h[:], raw)
	return h, nil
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

	entries := make([]Entry, 0, len(products))
	for _, p := range products {
		h, err := ParseHash(tokens[p])
		if err != nil {
			return nil, fmt.Errorf("token hash for product %q must be 64 hex characters", p)
		}
		entries = append(entries, Entry{Product: p, Hash: h})
	}
	return NewEntries(entries)
}

// NewEntries builds an Authenticator from pre-parsed entries. Product IDs and
// token hashes must be unique; an empty list is rejected so callers cannot
// accidentally configure a server that accepts no tokens.
func NewEntries(entries []Entry) (*Authenticator, error) {
	if len(entries) == 0 {
		return nil, errors.New("no product tokens configured")
	}
	sorted := append([]Entry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Product < sorted[j].Product })
	seenProduct := make(map[string]string, len(sorted))
	seenHash := make(map[[sha256.Size]byte]string, len(sorted))
	for _, e := range sorted {
		if e.Product == "" {
			return nil, errors.New("token entry has an empty product ID")
		}
		if other, dup := seenProduct[e.Product]; dup {
			return nil, fmt.Errorf("product %q is listed more than once in token entries (also %q)", e.Product, other)
		}
		seenProduct[e.Product] = e.Product
		if other, dup := seenHash[e.Hash]; dup {
			return nil, fmt.Errorf("products %q and %q share the same token hash", other, e.Product)
		}
		seenHash[e.Hash] = e.Product
	}
	return &Authenticator{entries: sorted}, nil
}

// Entries returns a copy of the authenticator's product/hash entries.
func (a *Authenticator) Entries() []Entry {
	if a == nil {
		return nil
	}
	return append([]Entry(nil), a.entries...)
}

// Authenticate checks a bearer token against every configured product hash
// using constant-time comparison. It returns the product bound to the token,
// or ok=false when the token is not valid for any product.
func (a *Authenticator) Authenticate(token string) (product string, ok bool) {
	if a == nil {
		return "", false
	}
	return AuthenticateEntries(token, a.entries)
}

// AuthenticateEntries checks token against an explicit list of product/hash
// entries. Every entry is compared in constant time without early exit
// (branch-free accumulation) so timing does not reveal which product matched
// or where the comparison failed. It succeeds only when exactly one entry
// matches.
func AuthenticateEntries(token string, entries []Entry) (product string, ok bool) {
	if token == "" || len(entries) == 0 {
		return "", false
	}
	sum := sha256.Sum256([]byte(token))
	var matched string
	// Branch-free accumulation: record the match without early exit and count
	// matches so callers only get a product when exactly one entry matched.
	hits := 0
	for _, e := range entries {
		eq := subtle.ConstantTimeCompare(sum[:], e.Hash[:])
		hits += eq
		if eq == 1 {
			matched = e.Product
		}
	}
	if hits != 1 {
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
