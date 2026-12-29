package sso

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Yearning-go/src/model"
	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
)

// Exercise the protocol without an enterprise account, network dependency or database.
func TestOIDCProtocol(t *testing.T) {
	old := model.C
	t.Cleanup(func() { model.C = old; discovery.provider = nil })
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const sub = "001900719925474099312345"
	const callback = "https://127.0.0.1:443/sso/callback"
	for _, method := range []string{"client_secret_basic", "client_secret_post"} {
		t.Run(method, func(t *testing.T) {
			ctx := context.Background()
			var rotations atomic.Int32
			portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				base := "http://" + r.Host
				w.Header().Set("Content-Type", "application/json")
				write := func(v any) {
					if err := json.NewEncoder(w).Encode(v); err != nil {
						t.Error(err)
					}
				}
				switch r.URL.Path {
				case "/.well-known/openid-configuration":
					write(map[string]any{
						"issuer":                                base,
						"authorization_endpoint":                base + "/oidc/authorize",
						"token_endpoint":                        base + "/oidc/token",
						"userinfo_endpoint":                     base + "/oidc/userinfo",
						"jwks_uri":                              base + "/oidc/jwks",
						"end_session_endpoint":                  base + "/oidc/logout",
						"token_endpoint_auth_methods_supported": []string{method},
						"id_token_signing_alg_values_supported": []string{"RS256"},
					})
				case "/oidc/jwks":
					write(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "fixture", Algorithm: "RS256", Use: "sig"}}})
				case "/oidc/token":
					if r.Method != "POST" || r.ParseForm() != nil {
						t.Error("expected form POST")
						w.WriteHeader(400)
						return
					}
					f := r.PostForm
					user, pass, basic := r.BasicAuth()
					if method == "client_secret_basic" {
						if !basic || user != "client" || pass != "fixture" || f.Has("client_secret") || f.Has("client_id") {
							t.Error("wrong Basic authentication")
						}
					} else if r.Header.Get("Authorization") != "" || f.Get("client_id") != "client" || f.Get("client_secret") != "fixture" {
						t.Error("wrong POST authentication")
					}
					if f.Get("grant_type") == "refresh_token" {
						if f.Get("refresh_token") != "first" || f.Has("scope") || rotations.Add(1) != 1 {
							t.Error("unexpected refresh")
						}
						write(map[string]any{"access_token": "new", "refresh_token": "second", "token_type": "Bearer", "expires_in": 300})
						return
					}
					if f.Get("grant_type") != "authorization_code" || f.Get("code_verifier") != "verifier" || f.Get("redirect_uri") != callback {
						t.Error("incorrect exchange")
					}
					now := time.Now()
					token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": base, "aud": "client", "sub": sub, "sid": "sid", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "nonce": "nonce"})
					token.Header["kid"] = "fixture"
					raw, err := token.SignedString(key)
					if err != nil {
						t.Error(err)
						return
					}
					write(map[string]any{"id_token": raw, "access_token": f.Get("code"), "refresh_token": "first", "token_type": "Bearer", "expires_in": 300})
				case "/oidc/userinfo":
					switch r.Header.Get("Authorization") {
					case "Bearer mismatch":
						write(map[string]any{"sub": "different"})
					case "Bearer verified":
						write(map[string]any{"sub": sub, "email": "user@example.invalid", "email_verified": true})
					case "Bearer unverified":
						write(map[string]any{"sub": sub, "email": "user@example.invalid", "email_verified": "true"})
					case "Bearer new", "Bearer absent":
						write(map[string]any{"sub": sub})
					default:
						t.Error("unexpected UserInfo request")
						w.WriteHeader(401)
					}
				default:
					t.Error("unexpected IdP path")
					w.WriteHeader(404)
				}
			}))
			defer portal.Close()
			model.C.OIDC = model.OIDCConfig{Enable: true, Issuer: portal.URL, ClientID: "client", ClientSecret: "fixture", AuthMethod: method, Scopes: "openid profile email", RedirectURI: callback}
			dest, err := AuthorizationURL(ctx, "state", "nonce", "verifier")
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(dest)
			if err != nil {
				t.Fatal(err)
			}
			expected := url.Values{"client_id": {"client"}, "response_type": {"code"}, "response_mode": {"query"}, "redirect_uri": {callback}, "scope": {"openid profile email"}, "nonce": {"nonce"}, "state": {"state"}, "code_challenge_method": {"S256"}, "code_challenge": {oauth2.S256ChallengeFromVerifier("verifier")}}
			if !strings.HasPrefix(dest, portal.URL+"/oidc/authorize?") || u.Query().Encode() != expected.Encode() {
				t.Fatal("unexpected authorization URL")
			}
			if _, _, err := ExchangeOIDC(ctx, "mismatch", "verifier", "nonce"); err != ErrInvalid {
				t.Fatal("accepted inconsistent subject")
			}
			if _, _, err := ExchangeOIDC(ctx, "verified", "verifier", "other"); err != ErrInvalid {
				t.Fatal("accepted wrong nonce")
			}
			for code, want := range map[string]string{"verified": "user@example.invalid", "unverified": "", "absent": ""} {
				_, id, err := ExchangeOIDC(ctx, code, "verifier", "nonce")
				if err != nil || id.OIDCSub != sub || id.Username != sub || id.VerifiedEmail != want {
					t.Fatalf("invalid %s identity", code)
				}
			}
			s, _, err := ExchangeOIDC(ctx, "absent", "verifier", "nonce")
			if err != nil {
				t.Fatal(err)
			}
			handle, err := s.Register()
			if err != nil {
				t.Fatal(err)
			}
			defer Discard(handle)
			s.accessUntil = time.Now().Add(-time.Second)
			before := s.lastActivity
			if Check(ctx, handle, false) != ErrActivityRequired || rotations.Load() != 0 || s.lastActivity != before {
				t.Fatal("poll renewed session")
			}
			if Check(ctx, handle, true) != nil || rotations.Load() != 1 || s.refresh != "second" {
				t.Fatal("user request did not rotate once")
			}
			endpoint, hint := BeginOIDCLogout(handle)
			if endpoint != portal.URL+"/oidc/logout" || hint == "" || hint != s.idToken || lookup(handle) != nil {
				t.Fatal("incomplete local logout")
			}
		})
	}
}
