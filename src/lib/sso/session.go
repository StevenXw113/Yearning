package sso

import (
	"context"
	"sync"
	"time"

	"Yearning-go/src/model"
	"golang.org/x/oauth2"
)

const CookieName = "yearning_sso"
const Lifetime = 8 * time.Hour

type credentials struct {
	access, refresh           string
	accessUntil, refreshUntil time.Time
}

type Session struct {
	platformID, subject string
	expires             time.Time  // guarded by registry lock
	mu                  sync.Mutex // serializes refresh and check, never held by back-channel logout
	credentials
	checked time.Time
}

var registry = struct {
	sync.Mutex
	entries map[string]*Session
}{entries: make(map[string]*Session)}

// Pending sessions are revocable even before the browser completes sign-in.
func (s *Session) Register() (string, error) {
	registry.Lock()
	defer registry.Unlock()
	if len(registry.entries) >= 16384 {
		return "", ErrUnavailable
	}
	key := oauth2.GenerateVerifier()
	s.expires = time.Now().Add(time.Minute)
	registry.entries[key] = s
	return key, nil
}

func lookup(key string) *Session {
	registry.Lock()
	defer registry.Unlock()
	s := registry.entries[key]
	if s != nil && !time.Now().Before(s.expires) {
		delete(registry.entries, key)
		return nil
	}
	return s
}

func Activate(ctx context.Context, key string) error {
	if err := Check(ctx, key, false); err != nil {
		return err
	}
	registry.Lock()
	defer registry.Unlock()
	s := registry.entries[key]
	if s == nil {
		return ErrInvalid
	}
	s.expires = time.Now().Add(Lifetime)
	return nil
}

func invalidate(platformID string) {
	registry.Lock()
	defer registry.Unlock()
	for key, s := range registry.entries {
		if s.platformID == platformID {
			delete(registry.entries, key)
		}
	}
}

func Cleanup(ctx context.Context) {
	if !model.C.SSO.Enable {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			registry.Lock()
			clear(registry.entries)
			registry.Unlock()
			return
		case now := <-ticker.C:
			registry.Lock()
			for key, s := range registry.entries {
				if !now.Before(s.expires) {
					delete(registry.entries, key)
				}
			}
			registry.Unlock()
		}
	}
}

// A refresh is single-use. Even an ambiguous transport failure retires this session.
func (s *Session) ensureAccess(ctx context.Context) error {
	if time.Now().Add(5 * time.Second).Before(s.accessUntil) {
		return nil
	}
	if !time.Now().Before(s.refreshUntil) {
		return ErrInvalid
	}
	old := s.refresh
	if old == "" {
		return ErrInvalid
	}
	s.refresh = ""
	next, _, err := grant(ctx, "refresh", map[string]any{"grant_type": "refresh_token", "refresh_token": old})
	if err != nil || next.platformID != s.platformID || next.subject != s.subject || next.refresh == old {
		return ErrInvalid
	}
	s.credentials = next.credentials
	return nil
}

func Check(ctx context.Context, key string, activity bool) error {
	s := lookup(key)
	if s == nil {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if lookup(key) != s {
		return ErrInvalid
	}
	if ctx.Err() != nil {
		return ErrUnavailable
	}
	// Coalesce bursts of page requests. Revocation is checked locally on every request.
	if !activity && time.Since(s.checked) < 5*time.Second && time.Now().Before(s.accessUntil) {
		return nil
	}
	if err := s.ensureAccess(ctx); err != nil {
		invalidate(s.platformID)
		return err
	}
	params := accessParams(s.access)
	params["activity"] = activity
	var active bool
	err := post(ctx, "session/check", params, &active)
	if err == ErrInvalid || (err == nil && !active) {
		invalidate(s.platformID)
		return ErrInvalid
	}
	if err != nil {
		s.checked = time.Time{}
		return err
	}
	if lookup(key) != s {
		return ErrInvalid
	}
	s.checked = time.Now()
	return nil
}

func Logout(key string) error {
	s := lookup(key)
	if s == nil {
		return nil
	}
	// Revoke locally before any network I/O, including on client disconnect.
	invalidate(s.platformID)
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.ensureAccess(ctx); err != nil {
		return err
	}
	params := accessParams(s.access)
	params["forgetDevice"] = false
	return post(ctx, "session/logout", params, nil)
}
