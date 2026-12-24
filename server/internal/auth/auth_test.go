package auth

import (
	"strings"
	"testing"
)

func TestAuthenticate(t *testing.T) {
	tokenA := "token-for-product-a"
	tokenB := "token-for-product-b"
	a, err := New(map[string]string{
		"alpha": HashToken(tokenA),
		"beta":  HashToken(tokenB),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if p, ok := a.Authenticate(tokenA); !ok || p != "alpha" {
		t.Errorf("tokenA => %q, %v; want alpha, true", p, ok)
	}
	if p, ok := a.Authenticate(tokenB); !ok || p != "beta" {
		t.Errorf("tokenB => %q, %v; want beta, true", p, ok)
	}
	for _, bad := range []string{"", "wrong", tokenA + "x", "token-for-product-a ", "TOKEN-FOR-PRODUCT-A"} {
		if p, ok := a.Authenticate(bad); ok {
			t.Errorf("Authenticate(%q) unexpectedly succeeded as %q", bad, p)
		}
	}
}

func TestNewRejectsBadConfig(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Error("expected error for empty token map")
	}
	if _, err := New(map[string]string{"p": "short"}); err == nil {
		t.Error("expected error for short hash")
	}
	if _, err := New(map[string]string{"p": strings.Repeat("z", 64)}); err == nil {
		t.Error("expected error for non-hex hash")
	}
	dup := HashToken("same")
	if _, err := New(map[string]string{"p1": dup, "p2": strings.ToUpper(dup)}); err == nil {
		t.Error("expected error for duplicate hash")
	}
	// Uppercase hex is accepted and normalised.
	if _, err := New(map[string]string{"p": strings.ToUpper(HashToken("tok"))}); err != nil {
		t.Errorf("uppercase hash should be accepted: %v", err)
	}
}

func TestParseAuthorization(t *testing.T) {
	good := map[string]string{
		"Bearer abc":       "abc",
		"bearer abc":       "abc",
		"BEARER   abc  ":   "abc",
		"  Bearer\tabc":    "", // tab is not a valid separator here
		"Basic abc":        "",
		"Bearer":           "",
		"Bearer ":          "",
		"Bearer a b":       "",
		"":                 "",
		"Bearer abc def":   "",
		"Token abc":        "",
		"Bearer  spaced  ": "spaced",
	}
	for header, want := range good {
		got, ok := ParseAuthorization(header)
		if want == "" {
			if ok {
				t.Errorf("ParseAuthorization(%q) = %q, true; want failure", header, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("ParseAuthorization(%q) = %q, %v; want %q, true", header, got, ok, want)
		}
	}
}

func TestNewEntriesAndAuthenticateEntries(t *testing.T) {
	ha, _ := ParseHash(HashToken("token-a"))
	hb, _ := ParseHash(HashToken("token-b"))
	if _, err := ParseHash("short"); err == nil {
		t.Error("ParseHash accepted a short hash")
	}
	if _, err := NewEntries(nil); err == nil {
		t.Error("NewEntries accepted an empty list")
	}
	if _, err := NewEntries([]Entry{{Product: "a", Hash: ha}, {Product: "a", Hash: hb}}); err == nil {
		t.Error("NewEntries accepted duplicate products")
	}
	if _, err := NewEntries([]Entry{{Product: "a", Hash: ha}, {Product: "b", Hash: ha}}); err == nil {
		t.Error("NewEntries accepted duplicate hashes")
	}
	authn, err := NewEntries([]Entry{{Product: "beta", Hash: hb}, {Product: "alpha", Hash: ha}})
	if err != nil {
		t.Fatalf("NewEntries: %v", err)
	}
	entries := authn.Entries()
	if len(entries) != 2 || entries[0].Product != "alpha" || entries[1].Product != "beta" {
		t.Errorf("Entries() = %+v", entries)
	}
	// Mutating the returned copy does not affect the authenticator.
	entries[0].Product = "mutated"
	if p, ok := authn.Authenticate("token-a"); !ok || p != "alpha" {
		t.Errorf("Authenticate after copy mutation = %q, %v", p, ok)
	}
	if p, ok := AuthenticateEntries("token-b", entries); !ok || p != "beta" {
		t.Errorf("AuthenticateEntries = %q, %v", p, ok)
	}
	if _, ok := AuthenticateEntries("wrong", entries); ok {
		t.Error("AuthenticateEntries accepted wrong token")
	}
	if _, ok := AuthenticateEntries("", entries); ok {
		t.Error("AuthenticateEntries accepted empty token")
	}
	if _, ok := AuthenticateEntries("token-a", nil); ok {
		t.Error("AuthenticateEntries accepted nil entries")
	}
	// Duplicated hashes must not authenticate (exactly one match required).
	dup := []Entry{{Product: "a", Hash: ha}, {Product: "b", Hash: ha}}
	if p, ok := AuthenticateEntries("token-a", dup); ok {
		t.Errorf("duplicate hash authenticated as %q", p)
	}
}
