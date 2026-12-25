package service

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"Yearning-go/src/model"
	"Yearning-go/src/router"
	"github.com/cookieY/yee"
	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
)

func TestOIDCApplicationLive(t *testing.T) {
	db := pv003DB(t)
	if err := db.AutoMigrate(&model.CoreMember{}, &model.CoreMemberRole{}, &model.CoreMemberRoleEvent{}); err != nil {
		t.Fatal(err)
	}
	old := model.GloOther.Load()
	model.GloOther.Store(&model.Other{})
	defer model.GloOther.Store(old)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const id = "fixture-client"
	const secret = "fixture-secret"
	const subject = "employee:900719925474099312345678901234"
	var portal *httptest.Server
	var mu sync.Mutex
	var request url.Values
	var sid string
	var refreshes int
	var logs []string
	sign := func(signer *rsa.PrivateKey, typ string, claims jwt.MapClaims) string {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "fixture"
		token.Header["typ"] = typ
		value, err := token.SignedString(signer)
		if err != nil {
			panic(err)
		}
		return value
	}
	portal = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		write := func(v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			write(map[string]any{"issuer": portal.URL, "authorization_endpoint": portal.URL + "/oidc/authorize", "token_endpoint": portal.URL + "/oidc/token", "userinfo_endpoint": portal.URL + "/oidc/userinfo", "jwks_uri": portal.URL + "/oidc/jwks", "end_session_endpoint": portal.URL + "/oidc/logout", "token_endpoint_auth_methods_supported": []string{"client_secret_basic"}, "id_token_signing_alg_values_supported": []string{"RS256"}})
		case "/oidc/jwks":
			write(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "fixture", Algorithm: "RS256", Use: "sig"}}})
		case "/oidc/token":
			username, password, ok := r.BasicAuth()
			_ = r.ParseForm()
			if !ok || username != id || password != secret || r.Form.Has("client_secret") {
				w.WriteHeader(401)
				return
			}
			if r.Form.Get("grant_type") == "refresh_token" {
				if r.Form.Get("refresh_token") != "rotate-once" || r.Form.Has("scope") {
					w.WriteHeader(400)
					return
				}
				refreshes++
				write(map[string]any{"access_token": "rotated", "refresh_token": "new-refresh", "token_type": "Bearer", "expires_in": 300})
				return
			}
			if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("redirect_uri") != request.Get("redirect_uri") || oauth2.S256ChallengeFromVerifier(r.Form.Get("code_verifier")) != request.Get("code_challenge") {
				w.WriteHeader(400)
				return
			}
			code := r.Form.Get("code")
			if code == "denied" {
				w.WriteHeader(403)
				return
			}
			now := time.Now()
			c := jwt.MapClaims{"iss": portal.URL, "sub": subject, "aud": id, "nonce": request.Get("nonce"), "sid": sid, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
			switch code {
			case "bad-nonce":
				c["nonce"] = "unrelated"
			case "bad-aud":
				c["aud"] = "other-client"
			case "bad-iat":
				delete(c, "iat")
			}
			expires := 300
			if code == "rotate" {
				expires = 4
			}
			write(map[string]any{"id_token": sign(key, "JWT", c), "access_token": code, "token_type": "Bearer", "expires_in": expires, "refresh_token": "rotate-once"})
		case "/oidc/userinfo":
			access := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if access == "" || access == "revoked" {
				w.WriteHeader(401)
				return
			}
			logs = append(logs, access)
			sub := subject
			if access == "wrong-sub" {
				sub = "other"
			}
			var verified any = true
			if access == "unverified" {
				verified = "true"
			}
			write(map[string]any{"sub": sub, "name": "OIDC member", "preferred_username": "local_admin", "email": "fixture@example.invalid", "email_verified": verified})
		default:
			w.WriteHeader(404)
		}
	}))
	defer portal.Close()
	model.C.SSO = model.SSOConfig{}
	model.C.OIDC = model.OIDCConfig{Enable: true, Issuer: portal.URL, ClientID: id, ClientSecret: secret, Scopes: "openid profile email", AuthMethod: "client_secret_basic", AdminSubjects: []string{subject}}
	app := yee.New()
	router.AddRouter(app)
	host := httptest.NewServer(app)
	defer host.Close()
	model.C.OIDC.RedirectURI = host.URL + "/sso/callback"
	type browser struct {
		client *http.Client
		pair   string
	}
	newBrowser := func() *browser {
		jar, _ := cookiejar.New(nil)
		return &browser{client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	}
	call := func(b *browser, method, path, contentType, body string, status int) (string, string) {
		t.Helper()
		r, err := http.NewRequest(method, host.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if b.pair != "" {
			r.Header.Set("Authorization", "Bearer "+b.pair)
		}
		r.Header.Set("Origin", host.URL)
		r.Header.Set("Content-Type", contentType)
		r.Header.Set("X-Yearning-Activity", "1")
		resp, err := b.client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != status {
			t.Fatalf("%s: status %d, want %d", path, resp.StatusCode, status)
		}
		raw, _ := io.ReadAll(resp.Body)
		return string(raw), resp.Header.Get("Location")
	}
	begin := func(b *browser, session string) string {
		t.Helper()
		_, loc := call(b, "GET", "/sso/login?returnTo=/apply/list", "", "", 302)
		u, err := url.Parse(loc)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("client_id") != id || q.Get("redirect_uri") != model.C.OIDC.RedirectURI || q.Get("response_type") != "code" || q.Get("scope") != "openid profile email" || q.Get("code_challenge_method") != "S256" || q.Get("state") == "" || q.Get("nonce") == "" || q.Get("state") == q.Get("nonce") || q.Has("client_secret") {
			t.Fatal("invalid authorization parameters")
		}
		mu.Lock()
		request, sid = q, session
		mu.Unlock()
		return q.Get("state")
	}
	callback := func(b *browser, code, state string) string {
		_, loc := call(b, "GET", "/sso/callback?"+url.Values{"code": {code}, "state": {state}}.Encode(), "", "", 302)
		return loc
	}
	b := newBrowser()
	state := begin(b, "different-state")
	if !strings.Contains(callback(b, "ok", state+"x"), "expired") || !strings.Contains(callback(b, "ok", state), "expired") {
		t.Fatal("state not consumed")
	}
	for _, code := range []string{"denied", "bad-nonce", "bad-aud", "bad-iat", "wrong-sub", "revoked"} {
		if !strings.Contains(callback(b, code, begin(b, code)), "denied") {
			t.Fatalf("accepted %s", code)
		}
	}
	login := func(b *browser, code, session string) string {
		t.Helper()
		if callback(b, code, begin(b, session)) != "/#/login?ssoLogin=1" {
			t.Fatal("callback failed")
		}
		raw, _ := call(b, "POST", "/sso/session", "application/json", "{}", 200)
		var result struct {
			Payload struct{ Token, User, ReturnTo string }
		}
		if json.Unmarshal([]byte(raw), &result) != nil || !strings.HasPrefix(result.Payload.Token, "sso.") || result.Payload.ReturnTo != "/apply/list" {
			t.Fatal("missing paired session")
		}
		b.pair = result.Payload.Token
		return result.Payload.User
	}
	user := login(b, "rotate", "first")
	const access = "/api/v2/access"
	raw, _ := call(b, "GET", access, "", "", 200)
	if !strings.Contains(raw, `"system_admin"`) {
		t.Fatal("missing explicit bootstrap grant")
	}
	if err := checkAdminSetup(db); err != nil {
		t.Fatal(err)
	}
	var member model.CoreMember
	if err := db.Where("username=?", user).Take(&member).Error; err != nil || member.SSOUserID != subject || member.Email != "fixture@example.invalid" || member.Subject != model.OIDCSubject(subject) || user == model.LocalAdminUsername {
		t.Fatal("wrong OIDC member binding")
	}
	b2 := newBrowser()
	if login(b2, "unverified", "second") != user {
		t.Fatal("wrong repeat identity")
	}
	if db.First(&member, member.ID).Error != nil || member.Email != "" {
		t.Fatal("unverified email stored")
	}
	mu.Lock()
	rotated := refreshes == 1 && strings.Contains(strings.Join(logs, ","), "rotated")
	mu.Unlock()
	if !rotated {
		t.Fatal("refresh not rotated")
	}
	notice := func(sid, jti, typ string, nonce bool) string {
		now := time.Now()
		c := jwt.MapClaims{"iss": portal.URL, "sub": subject, "aud": id, "sid": sid, "jti": jti, "events": map[string]any{"http://schemas.openid.net/event/backchannel-logout": map[string]any{}}, "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()}
		if nonce {
			c["nonce"] = "must-reject"
		}
		return url.Values{"logout_token": {sign(key, typ, c)}}.Encode()
	}
	const back = "/sso/oidc-backchannel-logout"
	const form = "application/x-www-form-urlencoded"
	call(newBrowser(), "POST", back, form, notice("first", "wrong-typ", "JWT", false), 400)
	call(newBrowser(), "POST", back, form, notice("first", "nonce", "logout+jwt", true), 400)
	call(b, "GET", access, "", "", 200)
	token := notice("first", "jti1", "logout+jwt", false)
	call(newBrowser(), "POST", back, form, token, 204)
	call(newBrowser(), "POST", back, form, token, 204)
	call(b, "GET", access, "", "", 401)
	call(b2, "GET", access, "", "", 200)
	raw, _ = call(b2, "POST", "/sso/logout", "application/json", "{}", 200)
	if !strings.Contains(raw, "/sso/end-session") {
		t.Fatal("missing logout navigation")
	}
	call(b2, "GET", access, "", "", 401)
	raw, _ = call(b2, "GET", "/sso/end-session", "", "", 200)
	if !strings.Contains(raw, portal.URL+"/oidc/logout") || !strings.Contains(raw, "id_token_hint") || !strings.Contains(raw, model.C.OIDC.SignedOutURI()) {
		t.Fatal("wrong end-session form")
	}
	u, _ := url.Parse(model.C.OIDC.SignedOutURI())
	for _, cookie := range b2.client.Jar.Cookies(u) {
		if cookie.Name == "yearning_oidc_logout_state" {
			state = cookie.Value
		}
	}
	call(b2, "GET", "/sso/signed-out?state="+url.QueryEscape(state), "", "", 303)
	call(b2, "GET", "/sso/signed-out?state="+url.QueryEscape(state), "", "", 400)
}
