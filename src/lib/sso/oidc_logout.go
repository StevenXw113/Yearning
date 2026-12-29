package sso

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/url"
	"time"

	"Yearning-go/src/model"
	"github.com/go-jose/go-jose/v4"
)

const logoutEvent = "http://schemas.openid.net/event/backchannel-logout"

type oidcSessionID struct{ sid, sub string }

// Guarded by registry's lock. Keep tombstones through the longest accepted
// login transaction so an in-flight callback cannot recreate a revoked session.
var revoked = map[oidcSessionID]time.Time{}
var logoutReplay = map[string]time.Time{}

func revokedSID(sid, sub string) bool { return time.Now().Before(revoked[oidcSessionID{sid, sub}]) }

func BackchannelOIDC(r *http.Request) int {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/x-www-form-urlencoded" {
		return http.StatusBadRequest
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 32769))
	if err != nil || len(raw) > 32768 {
		return http.StatusBadRequest
	}
	form, err := url.ParseQuery(string(raw))
	if err != nil || len(form["logout_token"]) != 1 {
		return http.StatusBadRequest
	}
	compact := form.Get("logout_token")
	signed, err := jose.ParseSignedCompact(compact, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil || len(signed.Signatures) != 1 || signed.Signatures[0].Protected.ExtraHeaders["typ"] != "logout+jwt" {
		return http.StatusBadRequest
	}
	p, err := discover(r.Context())
	if err != nil {
		return http.StatusServiceUnavailable
	}
	t, err := p.verifier.Verify(r.Context(), compact)
	if err != nil {
		return http.StatusBadRequest
	}
	now := time.Now()
	var claims map[string]any
	if t.Claims(&claims) != nil {
		return http.StatusBadRequest
	}
	sid, _ := claims["sid"].(string)
	jti, _ := claims["jti"].(string)
	events, _ := claims["events"].(map[string]any)
	event, ok := events[logoutEvent].(map[string]any)
	azp, _ := claims["azp"].(string)
	_, nonce := claims["nonce"]
	if (len(t.Audience) > 1 || azp != "") && azp != p.config.ClientID {
		return http.StatusBadRequest
	}
	if t.Issuer != p.issuer || !model.ValidOIDCSubject(t.Subject) || sid == "" || jti == "" || !ok || len(event) != 0 || nonce ||
		t.IssuedAt.Before(now.Add(-5*time.Minute)) || t.IssuedAt.After(now.Add(time.Minute)) || !t.Expiry.After(now) || !t.Expiry.After(t.IssuedAt) {
		return http.StatusBadRequest
	}
	registry.Lock()
	defer registry.Unlock()
	for key, expiry := range logoutReplay {
		if !now.Before(expiry) {
			delete(logoutReplay, key)
		}
	}
	for key, expiry := range revoked {
		if !now.Before(expiry) {
			delete(revoked, key)
		}
	}
	if _, seen := logoutReplay[jti]; seen {
		return http.StatusNoContent
	}
	if len(logoutReplay) >= 32768 || len(revoked) >= 32768 {
		return http.StatusServiceUnavailable
	}
	logoutReplay[jti] = minTime(t.Expiry, t.IssuedAt.Add(5*time.Minute))
	revoked[oidcSessionID{sid, t.Subject}] = now.Add(11 * time.Minute)
	for key, s := range registry.entries {
		if s.oidc != nil && s.platformID == sid && s.subject == t.Subject {
			delete(registry.entries, key)
		}
	}
	return http.StatusNoContent
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func OIDCLogoutEndpoint(ctx context.Context) (string, error) {
	p, err := discover(ctx)
	if err != nil {
		return "", err
	}
	return p.logout, nil
}

// Pull the server-only logout hint and revoke all local OIDC handles for this sid+sub.
func BeginOIDCLogout(key string) (endpoint, hint string) {
	registry.Lock()
	defer registry.Unlock()
	s := registry.entries[key]
	if s == nil || s.oidc == nil || !time.Now().Before(s.expires) {
		return "", ""
	}
	for k, other := range registry.entries {
		if other == s || (s.platformID != "" && other.oidc != nil && other.platformID == s.platformID && other.subject == s.subject) {
			delete(registry.entries, k)
		}
	}
	return s.oidc.logout, s.idToken
}

func (s *Session) invalidate() {
	if s.oidc == nil {
		invalidate(s.platformID)
		return
	}
	registry.Lock()
	defer registry.Unlock()
	for k, other := range registry.entries {
		if other == s || (s.platformID != "" && other.oidc != nil && other.platformID == s.platformID && other.subject == s.subject) {
			delete(registry.entries, k)
		}
	}
}
