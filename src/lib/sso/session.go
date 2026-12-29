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
	oidc                *oidcProvider
	idToken             string
	lastActivity        time.Time
	memberKey           string // guarded by registry lock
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
	if s.oidc != nil && revokedSID(s.platformID, s.subject) {
		return "", ErrInvalid
	}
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
	if !model.EnterpriseEnabled() {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			registry.Lock()
			clear(registry.entries)
			clear(revoked)
			clear(logoutReplay)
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
	if s.oidc != nil {
		return s.refreshOIDC(ctx, old)
	}
	next, _, err := grant(ctx, "refresh", map[string]any{"grant_type": "refresh_token", "refresh_token": old})
	if err != nil || next.platformID != s.platformID || next.subject != s.subject || next.refresh == old {
		return ErrInvalid
	}
	s.credentials = next.credentials
	return nil
}

func Check(ctx context.Context, key string, activity bool) error {
	return check(ctx, key, activity, false)
}
func check(ctx context.Context, key string, activity, force bool) error {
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
	if s.oidc != nil {
		if time.Since(s.lastActivity) >= 30*time.Minute {
			Discard(key)
			return ErrInvalid
		}
		if activity {
			s.lastActivity = time.Now()
		}
	}
	// Coalesce bursts of page requests. Revocation is checked locally on every request.
	if !force && !activity && time.Since(s.checked) < 5*time.Second && time.Now().Before(s.accessUntil) {
		return nil
	}
	if s.oidc != nil && !activity {
		// Polling and passive checks may use a valid access token, never rotate it.
		if !time.Now().Before(s.accessUntil) {
			if !force && s.refresh != "" && time.Now().Before(s.refreshUntil) {
				return ErrActivityRequired
			}
			return ErrInvalid
		}
	} else if err := s.ensureAccess(ctx); err != nil {
		s.invalidate()
		return err
	}
	var active bool
	var err error
	if s.oidc != nil {
		_, err = s.oidc.profile(ctx, s.access, s.subject)
		active = err == nil
	} else {
		params := accessParams(s.access)
		params["activity"] = activity
		err = post(ctx, "session/check", params, &active)
	}
	if err == ErrInvalid || (err == nil && !active) {
		s.invalidate()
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

func Discard(key string) {
	registry.Lock()
	defer registry.Unlock()
	delete(registry.entries, key)
}

// Check one live session without extending user activity. No directory API is assumed.
func VerifySubject(ctx context.Context, subject string) error {
	registry.Lock()
	var keys []string
	for k, s := range registry.entries {
		if s.memberKey == subject {
			keys = append(keys, k)
		}
	}
	registry.Unlock()
	for _, k := range keys {
		if check(ctx, k, false, true) == nil {
			return nil
		}
	}
	return ErrInvalid
}

func BindMember(key, member string) bool {
	registry.Lock()
	defer registry.Unlock()
	s := registry.entries[key]
	if s == nil || member == "" {
		return false
	}
	s.memberKey = member
	return true
}
func RevokeMember(member string) {
	registry.Lock()
	defer registry.Unlock()
	for key, s := range registry.entries {
		if member != "" && s.memberKey == member {
			delete(registry.entries, key)
		}
	}
}
