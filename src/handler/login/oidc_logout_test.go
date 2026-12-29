package login

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/model"
	"github.com/cookieY/yee"
)

func TestOIDCLoginAndLogoutLandings(t *testing.T) {
	old := model.C
	t.Cleanup(func() { model.C = old })
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			t.Error("unexpected IdP request")
			w.WriteHeader(400)
			return
		}
		base := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token",
			"userinfo_endpoint": base + "/userinfo", "jwks_uri": base + "/jwks", "end_session_endpoint": base + "/logout",
		})
	}))
	defer idp.Close()
	model.C = model.Config{OIDC: model.OIDCConfig{Enable: true, AutoLogin: true, ClientID: "example", Issuer: idp.URL, RedirectURI: "https://web.invalid/sso/callback"}}
	app := yee.New()
	app.GET("/sso/state", SSOState)
	app.GET("/sso/callback", SSOCallback)
	// Exercise the logout flow after the browser pair was validated but the session is gone.
	app.POST("/begin", func(c yee.Context) error { return oidcLogout(c, "missing") })
	app.GET("/sso/end-session", OIDCEndSession)
	app.GET("/sso/signed-out", OIDCSignedOut)
	request := func(method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}
	readCookie := func(rec *httptest.ResponseRecorder, name string) *http.Cookie {
		t.Helper()
		for _, c := range rec.Result().Cookies() {
			if c.Name == name && c.Value != "" && c.HttpOnly && c.Secure {
				return c
			}
		}
		t.Fatalf("missing %s", name)
		return nil
	}
	state := request("GET", "/sso/state", nil)
	if !strings.Contains(state.Body.String(), `"autoLogin":true`) || state.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing login preference")
	}
	key, err := ssoFlows.save(loginFlow{expires: time.Now().Add(time.Minute), state: "bound", verifier: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	flow := &http.Cookie{Name: flowCookie, Value: key}
	denied := request("GET", "/sso/callback?state=bound&error=access_denied&code=ignored", flow)
	if denied.Header().Get("Location") != "/#/login?ssoError=denied" {
		t.Fatal("did not stop at manual login")
	}
	if request("GET", "/sso/callback?state=bound&code=ignored", flow).Header().Get("Location") != "/#/login?ssoError=expired" {
		t.Fatal("login state reused")
	}
	start := request("POST", "/begin", nil)
	if start.Code != 200 || !strings.Contains(start.Body.String(), "/sso/end-session") {
		t.Fatal("missing logout navigation")
	}
	ticket := readCookie(start, logoutCookie)
	end := request("GET", "/sso/end-session", ticket)
	html := end.Body.String()
	if end.Code != 200 || strings.Contains(html, "id_token_hint") || !strings.Contains(html, `action="`+idp.URL+`/logout"`) || !strings.Contains(html, `name="client_id" value="example"`) || !strings.Contains(html, model.C.OIDC.SignedOutURI()) {
		t.Fatal("expected confirmation form without ID token")
	}
	if request("GET", "/sso/end-session", ticket).Header().Get("Location") != "/#/login" {
		t.Fatal("logout ticket reused")
	}
	nonce := readCookie(end, logoutStateCookie)
	path := "/sso/signed-out?state=" + url.QueryEscape(nonce.Value)
	done := request("GET", path, nonce)
	if done.Code != 303 || done.Header().Get("Location") != "/#/login" || request("GET", path, nonce).Code != 400 {
		t.Fatal("logout state must be consumed once and land on manual login")
	}
}
