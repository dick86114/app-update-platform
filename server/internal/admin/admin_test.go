package admin

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestAuthenticator(t *testing.T) {
	unconfigured, err := NewAuthenticator("")
	if err != nil {
		t.Fatalf("NewAuthenticator(empty): %v", err)
	}
	if unconfigured.Configured() {
		t.Error("empty hash should be unconfigured")
	}
	if unconfigured.Verify("anything") {
		t.Error("unconfigured authenticator must reject all tokens")
	}

	secret := "correct horse battery staple"
	authn, err := NewAuthenticator(hashOf(secret))
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	if !authn.Configured() {
		t.Error("configured authenticator reports Configured=false")
	}
	if !authn.Verify(secret) {
		t.Error("valid token rejected")
	}
	for _, bad := range []string{"", "wrong", secret + " ", strings.ToUpper(secret), hashOf(secret)} {
		if authn.Verify(bad) {
			t.Errorf("invalid token %q accepted", bad)
		}
	}

	// Uppercase hex hash is accepted and normalised by hex decoding.
	upper, err := NewAuthenticator(strings.ToUpper(hashOf(secret)))
	if err != nil || !upper.Verify(secret) {
		t.Errorf("uppercase hash not accepted: %v", err)
	}

	for _, bad := range []string{"abc", strings.Repeat("g", 64), strings.Repeat("a", 63), strings.Repeat("a", 65)} {
		if _, err := NewAuthenticator(bad); err == nil {
			t.Errorf("NewAuthenticator(%q) should fail", bad)
		}
	}
}

func TestSessionStoreLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	store := NewSessionStoreWithClock(clock)

	sess, err := store.Create()
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(sess.Token) != 64 {
		t.Errorf("session token length = %d, want 64 hex chars", len(sess.Token))
	}
	if !sess.ExpiresAt.Equal(now.Add(SessionTTL)) {
		t.Errorf("expiresAt = %v, want %v", sess.ExpiresAt, now.Add(SessionTTL))
	}
	if exp, ok := store.Get(sess.Token); !ok || !exp.Equal(sess.ExpiresAt) {
		t.Errorf("Get = %v, %v", exp, ok)
	}
	if _, ok := store.Get(""); ok {
		t.Error("empty token accepted")
	}
	if _, ok := store.Get("nonexistent"); ok {
		t.Error("unknown token accepted")
	}

	// Expiry is checked lazily.
	now = now.Add(SessionTTL)
	if _, ok := store.Get(sess.Token); ok {
		t.Error("expired session still valid")
	}
	if store.Len() != 0 {
		t.Errorf("expired session not removed lazily: len=%d", store.Len())
	}

	// Delete removes sessions immediately.
	sess2, _ := store.Create()
	store.Delete(sess2.Token)
	if _, ok := store.Get(sess2.Token); ok {
		t.Error("deleted session still valid")
	}
}

func TestSessionStoreCapAndPrune(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	store := NewSessionStoreWithClock(clock)

	tokens := make([]string, 0, MaxSessions+1)
	for i := 0; i < MaxSessions; i++ {
		s, err := store.Create()
		if err != nil {
			t.Fatalf("Create %d: %v", i, err)
		}
		tokens = append(tokens, s.Token)
		now = now.Add(time.Second)
	}
	if store.Len() != MaxSessions {
		t.Fatalf("len = %d, want %d", store.Len(), MaxSessions)
	}
	// Creating one more evicts the earliest-expiring (oldest) session.
	extra, err := store.Create()
	if err != nil {
		t.Fatalf("Create extra: %v", err)
	}
	if store.Len() != MaxSessions {
		t.Errorf("len after cap = %d, want %d", store.Len(), MaxSessions)
	}
	if _, ok := store.Get(tokens[0]); ok {
		t.Error("oldest session should have been evicted")
	}
	if _, ok := store.Get(tokens[len(tokens)-1]); !ok {
		t.Error("newest existing session was evicted")
	}
	if _, ok := store.Get(extra.Token); !ok {
		t.Error("new session missing")
	}

	// Expired sessions are pruned on Create even when at capacity.
	now = now.Add(SessionTTL + time.Hour)
	s, err := store.Create()
	if err != nil {
		t.Fatalf("Create after expiry: %v", err)
	}
	if store.Len() != 1 {
		t.Errorf("len after expiry prune = %d, want 1", store.Len())
	}
	if _, ok := store.Get(s.Token); !ok {
		t.Error("new session missing after prune")
	}
}

func TestLoginLimiter(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	limiter := NewLoginLimiterWithClock(clock)

	ip := "203.0.113.5"
	if blocked, _ := limiter.Blocked(ip); blocked {
		t.Fatal("fresh IP should not be blocked")
	}
	for i := 0; i < MaxLoginFailures; i++ {
		limiter.RecordFailure(ip)
		blocked, _ := limiter.Blocked(ip)
		if i+1 < MaxLoginFailures && blocked {
			t.Fatalf("blocked too early after %d failures", i+1)
		}
		if i+1 == MaxLoginFailures && !blocked {
			t.Fatalf("expected block after %d failures", i+1)
		}
	}
	blocked, retry := limiter.Blocked(ip)
	if !blocked {
		t.Fatalf("expected block after %d failures", MaxLoginFailures)
	}
	if retry <= 0 || retry > LoginWindow {
		t.Errorf("retry = %v, want within (0, %v]", retry, LoginWindow)
	}

	// Other IPs are independent.
	if blocked, _ := limiter.Blocked("198.51.100.9"); blocked {
		t.Error("other IP should not be blocked")
	}

	// The block expires once the oldest failures slide out of the window.
	now = now.Add(LoginWindow + time.Second)
	if blocked, _ := limiter.Blocked(ip); blocked {
		t.Error("IP should be unblocked after the window")
	}

	// Successful login resets the failure counter.
	for i := 0; i < MaxLoginFailures-1; i++ {
		limiter.RecordFailure(ip)
	}
	limiter.Reset(ip)
	for i := 0; i < MaxLoginFailures; i++ {
		limiter.RecordFailure(ip)
	}
	blocked, _ = limiter.Blocked(ip)
	if !blocked {
		t.Error("expected block after reset + max failures")
	}
}
