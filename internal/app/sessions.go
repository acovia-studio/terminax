package app

import (
	"crypto/rand"
	"encoding/base64"
	"sync"
	"time"

	"acovia.net/terminax/internal/auth"
)

const (
	// SessionLifetime is the sliding session lifetime.
	SessionLifetime = 7 * 24 * time.Hour
	// LoginFailureWindow is the rate-limit window per source address.
	LoginFailureWindow = 5 * time.Minute
	// LoginFailureLimit is the number of failures allowed per window.
	LoginFailureLimit = 10
)

type authSession struct {
	Username    string
	Fingerprint string
	Expires     time.Time
}

type loginFailures struct {
	Count int
	Reset time.Time
}

// Sessions owns in-memory login sessions and login rate limiting.
type Sessions struct {
	store *auth.Store
	now   func() time.Time
	mu    sync.Mutex

	sessions map[string]authSession
	failures map[string]loginFailures
}

// NewSessions returns an empty session store backed by store.
func NewSessions(store *auth.Store) *Sessions {
	return &Sessions{
		store:    store,
		now:      time.Now,
		sessions: make(map[string]authSession),
		failures: make(map[string]loginFailures),
	}
}

// Create starts a session for an authenticated user.
func (s *Sessions) Create(username string, user auth.User) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, session := range s.sessions {
		if !now.Before(session.Expires) {
			delete(s.sessions, key)
		}
	}
	s.sessions[token] = authSession{
		Username:    username,
		Fingerprint: user.Fingerprint(),
		Expires:     now.Add(SessionLifetime),
	}
	return token, nil
}

// Current returns the username for a valid session token.
func (s *Sessions) Current(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	now := s.now()
	s.mu.Lock()
	session, ok := s.sessions[token]
	if ok && !now.Before(session.Expires) {
		delete(s.sessions, token)
		ok = false
	}
	s.mu.Unlock()
	if !ok {
		return "", false
	}
	users, err := s.store.Load()
	if err != nil {
		s.Destroy(token)
		return "", false
	}
	user, ok := users[session.Username]
	if !ok || user.Fingerprint() != session.Fingerprint {
		s.Destroy(token)
		return "", false
	}
	return session.Username, true
}

// Renew extends a session when less than half of its lifetime remains.
func (s *Sessions) Renew(token string) bool {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[token]
	if !ok || !now.Before(session.Expires) || session.Expires.Sub(now) >= SessionLifetime/2 {
		return false
	}
	session.Expires = now.Add(SessionLifetime)
	s.sessions[token] = session
	return true
}

// Destroy removes one session.
func (s *Sessions) Destroy(token string) {
	s.mu.Lock()
	delete(s.sessions, token)
	s.mu.Unlock()
}

// Attempt reserves one login attempt for ip. Successful logins must call
// ClearFailures to release the reservation.
func (s *Sessions) Attempt(ip string) bool {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	failures, ok := s.failures[ip]
	if ok && now.Before(failures.Reset) && failures.Count >= LoginFailureLimit {
		return false
	}
	if !ok || !now.Before(failures.Reset) {
		failures = loginFailures{Reset: now.Add(LoginFailureWindow)}
	}
	failures.Count++
	s.failures[ip] = failures
	s.pruneLocked(now)
	return true
}

func (s *Sessions) pruneLocked(now time.Time) {
	if len(s.failures) <= 256 {
		return
	}
	for key, entry := range s.failures {
		if !now.Before(entry.Reset) {
			delete(s.failures, key)
		}
	}
}

// ClearFailures clears failed-login state for ip.
func (s *Sessions) ClearFailures(ip string) {
	s.mu.Lock()
	delete(s.failures, ip)
	s.mu.Unlock()
}
