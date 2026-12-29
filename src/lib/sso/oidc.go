package sso

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"Yearning-go/src/model"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type oidcProvider struct {
	config                   oauth2.Config
	verifier                 *oidc.IDTokenVerifier
	issuer, userInfo, logout string
}

var discovery struct {
	sync.Mutex
	provider *oidcProvider
}

// Discovery and JWKS are lazy: an unavailable IdP must not block local_admin.
func discover(ctx context.Context) (*oidcProvider, error) {
	cfg := model.C.OIDC
	if !cfg.Enable {
		return nil, ErrInvalid
	}
	discovery.Lock()
	defer discovery.Unlock()
	p := discovery.provider
	if p != nil && p.issuer == cfg.Issuer && p.config.ClientID == cfg.ClientID {
		return p, nil
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, client), cfg.Issuer)
	if err != nil {
		return nil, ErrUnavailable
	}
	var meta struct {
		JWKS    string   `json:"jwks_uri"`
		Logout  string   `json:"end_session_endpoint"`
		Methods []string `json:"token_endpoint_auth_methods_supported"`
		Algs    []string `json:"id_token_signing_alg_values_supported"`
	}
	if provider.Claims(&meta) != nil || (len(meta.Methods) > 0 && !slices.Contains(meta.Methods, cfg.AuthMethod)) || (len(meta.Algs) > 0 && !slices.Contains(meta.Algs, oidc.RS256)) {
		return nil, ErrUnavailable
	}
	ep := provider.Endpoint()
	// The company provider serves all five endpoints on the registered issuer origin.
	issuer, _ := url.Parse(cfg.Issuer)
	for _, raw := range []string{ep.AuthURL, ep.TokenURL, meta.JWKS, provider.UserInfoEndpoint(), meta.Logout} {
		u, e := url.Parse(raw)
		if e != nil || issuer == nil || u.Scheme != issuer.Scheme || u.Host != issuer.Host || u.User != nil || u.Path == "" || strings.ContainsAny(raw, "?#") {
			return nil, ErrUnavailable
		}
	}
	ep.AuthStyle = oauth2.AuthStyleInHeader
	if cfg.AuthMethod == "client_secret_post" {
		ep.AuthStyle = oauth2.AuthStyleInParams
	}
	p = &oidcProvider{issuer: cfg.Issuer, userInfo: provider.UserInfoEndpoint(), logout: meta.Logout,
		config:   oauth2.Config{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, Endpoint: ep, RedirectURL: cfg.RedirectURI, Scopes: strings.Fields(cfg.Scopes)},
		verifier: provider.VerifierContext(oidc.ClientContext(context.Background(), client), &oidc.Config{ClientID: cfg.ClientID, SupportedSigningAlgs: []string{oidc.RS256}})}
	discovery.provider = p
	return p, nil
}
func AuthorizationURL(ctx context.Context, state, nonce, verifier string) (string, error) {
	p, err := discover(ctx)
	if err != nil {
		return "", err
	}
	return p.config.AuthCodeURL(state, oauth2.SetAuthURLParam("response_mode", "query"), oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), nil
}

type idClaims struct {
	SID             string `json:"sid"`
	AuthorizedParty string `json:"azp"`
}

func (p *oidcProvider) verify(ctx context.Context, raw, access, nonce string) (*oidc.IDToken, string, error) {
	token, err := p.verifier.Verify(ctx, raw)
	var claims idClaims
	now := time.Now()
	if err != nil || token.Issuer != p.issuer || !model.ValidOIDCSubject(token.Subject) || token.IssuedAt.Unix() <= 0 || token.IssuedAt.After(now.Add(time.Minute)) || !token.Expiry.After(token.IssuedAt) || !token.Expiry.After(now) || token.Claims(&claims) != nil || (claims.AuthorizedParty != "" || len(token.Audience) > 1) && claims.AuthorizedParty != p.config.ClientID {
		return nil, "", ErrInvalid
	}
	if nonce != "" && subtle.ConstantTimeCompare([]byte(token.Nonce), []byte(nonce)) != 1 {
		return nil, "", ErrInvalid
	}
	if token.AccessTokenHash != "" && token.VerifyAccessToken(access) != nil {
		return nil, "", ErrInvalid
	}
	return token, claims.SID, nil
}

// Read the verified flag strictly as a JSON boolean; "true" is not a verified address.
func (p *oidcProvider) profile(ctx context.Context, access, subject string) (Identity, error) {
	var id Identity
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.userInfo, nil)
	if err != nil {
		return id, ErrUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+access)
	resp, err := client.Do(req)
	if err != nil {
		return id, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 400 {
		return id, ErrInvalid
	}
	if resp.StatusCode != 200 {
		return id, ErrUnavailable
	}
	var u struct {
		Sub, Name, Email string
		Username         string `json:"preferred_username"`
		Verified         any    `json:"email_verified"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(body) > 65536 || json.Unmarshal(body, &u) != nil || u.Sub != subject {
		return id, ErrInvalid
	}
	id = Identity{Active: true, OIDCSub: subject, Username: strings.TrimSpace(u.Username), RealName: strings.TrimSpace(u.Name)}
	if id.Username == "" {
		id.Username = subject
		if utf8.RuneCountInString(subject) > 128 {
			id.Username = subject[:128]
		}
	}
	if u.Verified == true {
		id.VerifiedEmail = strings.TrimSpace(u.Email)
	}
	return id, nil
}
func validAccess(t *oauth2.Token) bool {
	return t != nil && t.AccessToken != "" && strings.EqualFold(t.Type(), "Bearer") && time.Now().Before(t.Expiry)
}
func ExchangeOIDC(ctx context.Context, code, verifier, nonce string) (*Session, Identity, error) {
	var empty Identity
	if code == "" || len(code) > 4096 || verifier == "" || nonce == "" {
		return nil, empty, ErrInvalid
	}
	p, err := discover(ctx)
	if err != nil {
		return nil, empty, err
	}
	t, err := p.config.Exchange(oidc.ClientContext(ctx, client), code, oauth2.VerifierOption(verifier))
	if err != nil {
		var e *oauth2.RetrieveError
		if errors.As(err, &e) && e.Response != nil && e.Response.StatusCode < 500 {
			return nil, empty, ErrInvalid
		}
		return nil, empty, ErrUnavailable
	}
	if !validAccess(t) {
		return nil, empty, ErrInvalid
	}
	raw, _ := t.Extra("id_token").(string)
	tok, sid, err := p.verify(ctx, raw, t.AccessToken, nonce)
	if err != nil {
		return nil, empty, err
	}
	id, err := p.profile(ctx, t.AccessToken, tok.Subject)
	if err != nil {
		return nil, empty, err
	}
	now := time.Now()
	return &Session{oidc: p, idToken: raw, platformID: sid, subject: tok.Subject, checked: now, lastActivity: now, credentials: credentials{access: t.AccessToken, accessUntil: t.Expiry, refresh: t.RefreshToken, refreshUntil: now.Add(Lifetime)}}, id, nil
}

// Called only from a real request, under the session lock. Never retry a used refresh token.
func (s *Session) refreshOIDC(ctx context.Context, old string) error {
	next, err := s.oidc.config.TokenSource(oidc.ClientContext(ctx, client), &oauth2.Token{RefreshToken: old}).Token()
	if err != nil || !validAccess(next) || next.RefreshToken == "" || next.RefreshToken == old {
		return ErrInvalid
	}
	if raw, ok := next.Extra("id_token").(string); ok && raw != "" {
		token, sid, err := s.oidc.verify(ctx, raw, next.AccessToken, "")
		if err != nil || sid != s.platformID || token.Subject != s.subject {
			return ErrInvalid
		}
	}
	s.access, s.refresh, s.accessUntil = next.AccessToken, next.RefreshToken, next.Expiry
	return nil
}
