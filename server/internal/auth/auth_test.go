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
