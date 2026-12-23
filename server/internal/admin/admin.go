// Package admin implements management authentication for dist-publisher:
// constant-time admin token verification (SHA-256 hashes only), in-memory
// session cookies with expiry/cap/cleanup, and per-IP login failure rate
// limiting.
package admin

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Management authentication constants.
const (
	SessionCookieName = "dist_admin_session"
	SessionTTL        = 12 * time.Hour
	MaxSessions       = 100
	SessionTokenBytes = 32

	LoginWindow      = 5 * time.Minute
	MaxLoginFailures = 10
)

// HashToken returns the lowercase hex SHA-256 of a management token. It is
// used to generate DIST_ADMIN_TOKEN_SHA256 values without storing plaintext
// tokens on the server.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Authenticator verifies a management token against a configured SHA-256 hash
// using constant-time comparison. An empty hash means the admin API is not
// configured.
type Authenticator struct {
	hash       [sha256.Size]byte
	configured bool
}

// NewAuthenticator builds an Authenticator from a 64-character hex SHA-256
// hash. An empty hash returns an unconfigured Authenticator (configured=false)
// and no error. Invalid hashes return an error that never echoes the value.
func NewAuthenticator(hexHash string) (*Authenticator, error) {
	if hexHash == "" {
		return &Authenticator{}, nil
	}
	raw, err := hex.DecodeString(hexHash)
	if err != nil || len(raw) != sha256.Size {
		return nil, errors.New("admin token hash must be 64 hex characters")
	}
	a := &Authenticator{configured: true}
	copy(a.hash[:], raw)
	return a, nil
}

// Configured reports whether a management token hash was configured.
func (a *Authenticator) Configured() bool {
	return a != nil && a.configured
}

// Verify checks token against the configured hash in constant time. It always
// returns false when the authenticator is not configured or token is empty.
func (a *Authenticator) Verify(token string) bool {
	if !a.Configured() || token == "" {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(sum[:], a.hash[:]) == 1
}

// Session is a newly created admin session.
type Session struct {
	Token     string
	ExpiresAt time.Time
}

// SessionStore keeps admin sessions in memory (token -> expiry). It is safe
// for concurrent use, enforces a hard cap and lazily prunes expired entries.
type SessionStore struct {
	mu       sync.Mutex
	sessions map[string]time.Time
	now      func() time.Time
	ttl      time.Duration
	max      int
}

// NewSessionStore returns a SessionStore with the default clock, TTL and cap.
func NewSessionStore() *SessionStore {
	return NewSessionStoreWithClock(time.Now)
}

// NewSessionStoreWithClock returns a SessionStore using clock for expiry.
func NewSessionStoreWithClock(clock func() time.Time) *SessionStore {
	if clock == nil {
		clock = time.Now
	}
	return &SessionStore{
		sessions: make(map[string]time.Time),
		now:      clock,
		ttl:      SessionTTL,
		max:      MaxSessions,
	}
}

// Now returns the store's current time.
func (s *SessionStore) Now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now()
}

// Create issues a new session token (32 random bytes, hex encoded). Expired
// sessions are pruned first; when the store is at capacity the session that
// expires soonest is evicted.
func (s *SessionStore) Create() (Session, error) {
	raw := make([]byte, SessionTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return Session{}, fmt.Errorf("generate session token: %w", err)
	}
	token := hex.EncodeToString(raw)

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.pruneLocked(now)
	if s.max > 0 && len(s.sessions) >= s.max {
		// Evict the session that expires earliest (oldest created).
		var oldestToken string
		var oldestExpiry time.Time
		for tok, exp := range s.sessions {
			if oldestToken == "" || exp.Before(oldestExpiry) {
				oldestToken = tok
				oldestExpiry = exp
			}
		}
		if oldestToken != "" {
			delete(s.sessions, oldestToken)
		}
	}
	expires := now.Add(s.ttl)
	s.sessions[token] = expires
	return Session{Token: token, ExpiresAt: expires}, nil
}

// Get returns the expiry for a valid, unexpired session token. Expired
// sessions are removed lazily.
func (s *SessionStore) Get(token string) (time.Time, bool) {
	if token == "" {
		return time.Time{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	exp, ok := s.sessions[token]
	if !ok {
		return time.Time{}, false
	}
	if !exp.After(now) {
		delete(s.sessions, token)
		return time.Time{}, false
	}
	return exp, true
}

// Delete removes a session token if present.
func (s *SessionStore) Delete(token string) {
	if token == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, token)
}

// Len returns the number of stored sessions (including expired ones not yet
// pruned).
func (s *SessionStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions)
}

// Prune removes all expired sessions and returns how many were removed.
func (s *SessionStore) Prune() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pruneLocked(s.now())
}

func (s *SessionStore) pruneLocked(now time.Time) int {
	removed := 0
	for tok, exp := range s.sessions {
		if !exp.After(now) {
			delete(s.sessions, tok)
			removed++
		}
	}
	return removed
}

// LoginLimiter tracks failed login attempts per client IP within a sliding
// window. Exceeding MaxLoginFailures fails blocked requests with 429.
type LoginLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	now      func() time.Time
	window   time.Duration
	max      int
	maxKeys  int
}

// NewLoginLimiter returns a LoginLimiter with the default clock and limits.
func NewLoginLimiter() *LoginLimiter {
	return NewLoginLimiterWithClock(time.Now)
}

// NewLoginLimiterWithClock returns a LoginLimiter using clock.
func NewLoginLimiterWithClock(clock func() time.Time) *LoginLimiter {
	if clock == nil {
		clock = time.Now
	}
	return &LoginLimiter{
		attempts: make(map[string][]time.Time),
		now:      clock,
		window:   LoginWindow,
		max:      MaxLoginFailures,
		maxKeys:  4096,
	}
}

// Blocked reports whether ip has reached the failure limit in the current
// window and, if so, how long until the oldest counted failure expires.
func (l *LoginLimiter) Blocked(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	recent := l.recentLocked(ip, now)
	if len(recent) < l.max {
		return false, 0
	}
	retry := recent[0].Add(l.window).Sub(now)
	if retry < 0 {
		retry = 0
	}
	return true, retry
}

// RecordFailure records a failed login attempt for ip.
func (l *LoginLimiter) RecordFailure(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	recent := l.recentLocked(ip, now)
	recent = append(recent, now)
	l.attempts[ip] = recent
	if len(l.attempts) > l.maxKeys {
		l.pruneKeysLocked(now)
	}
}

// Reset clears recorded failures for ip (called after a successful login).
func (l *LoginLimiter) Reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, ip)
}

func (l *LoginLimiter) recentLocked(ip string, now time.Time) []time.Time {
	all := l.attempts[ip]
	if len(all) == 0 {
		return nil
	}
	cutoff := now.Add(-l.window)
	keep := all[:0]
	for _, t := range all {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(l.attempts, ip)
		return nil
	}
	l.attempts[ip] = keep
	return keep
}

func (l *LoginLimiter) pruneKeysLocked(now time.Time) {
	cutoff := now.Add(-l.window)
	for ip, all := range l.attempts {
		fresh := false
		for _, t := range all {
			if t.After(cutoff) {
				fresh = true
				break
			}
		}
		if !fresh {
			delete(l.attempts, ip)
		}
	}
}
