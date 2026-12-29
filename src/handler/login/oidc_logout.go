package login

import (
	"bytes"
	"html/template"
	"net/http"
	"net/url"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/sso"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"golang.org/x/oauth2"
)

const logoutCookie = "yearning_oidc_logout"
const logoutStateCookie = "yearning_oidc_logout_state"
const logoutTTL = 2 * time.Minute

var logoutFlows = newFlowStore()
var logoutStates = newFlowStore()

func oidcLogout(c yee.Context, key string) error {
	endpoint, hint := sso.BeginOIDCLogout(key)
	if endpoint == "" {
		// A paired browser may outlive the in-memory session. Let the IdP confirm logout.
		var err error
		endpoint, err = sso.OIDCLogoutEndpoint(c.Request().Context())
		if err != nil {
			return c.String(http.StatusServiceUnavailable, "")
		}
	}
	ticket, err := logoutFlows.save(loginFlow{expires: time.Now().Add(logoutTTL), logoutEndpoint: endpoint, logoutHint: hint})
	if err != nil {
		return c.String(503, "")
	}
	ssoCookie(c, logoutCookie, ticket, logoutTTL)
	return c.JSON(200, common.SuccessPayload(map[string]string{"navigate": "/sso/end-session"}))
}

var logoutForm = template.Must(template.New("logout").Parse(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>退出企业统一登录</title>
<form method="post" action="{{.Endpoint}}" id="logout">
{{if .Hint}}<input type="hidden" name="id_token_hint" value="{{.Hint}}">{{end}}
<input type="hidden" name="client_id" value="{{.ClientID}}">
<input type="hidden" name="post_logout_redirect_uri" value="{{.ReturnTo}}">
<input type="hidden" name="state" value="{{.State}}">
<button type="submit">继续退出企业统一登录</button>
</form><script nonce="{{.Nonce}}">document.getElementById('logout').submit()</script></html>`))

func OIDCEndSession(c yee.Context) error {
	h := c.Response().Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	cookie, err := c.Cookie(logoutCookie)
	if err != nil {
		return c.Redirect(303, "/#/login")
	}
	ssoCookie(c, logoutCookie, "", 0)
	flow, ok := logoutFlows.take(cookie.Value)
	if !ok {
		return c.Redirect(303, "/#/login")
	}
	state, err := logoutStates.save(loginFlow{expires: time.Now().Add(logoutTTL)})
	if err != nil {
		return c.String(503, "")
	}
	ssoCookie(c, logoutStateCookie, state, logoutTTL)
	nonce := oauth2.GenerateVerifier()
	upstream, err := url.Parse(flow.logoutEndpoint)
	if err != nil {
		return c.String(500, "")
	}
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; form-action 'self' "+upstream.Scheme+"://"+upstream.Host+"; frame-ancestors 'none'; base-uri 'none'")
	var b bytes.Buffer
	err = logoutForm.Execute(&b, struct{ Endpoint, Hint, ClientID, ReturnTo, State, Nonce string }{flow.logoutEndpoint, flow.logoutHint, model.C.OIDC.ClientID, model.C.OIDC.SignedOutURI(), state, nonce})
	if err != nil {
		return c.String(500, "")
	}
	return c.HTML(200, b.String())
}

func OIDCSignedOut(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	c.Response().Header().Set("Referrer-Policy", "no-referrer")
	cookie, err := c.Cookie(logoutStateCookie)
	ssoCookie(c, logoutStateCookie, "", 0)
	q := c.Request().URL.Query()
	if err != nil || len(q["state"]) != 1 || cookie.Value != q.Get("state") {
		return c.String(http.StatusBadRequest, "退出状态无效")
	}
	if _, ok := logoutStates.take(cookie.Value); !ok {
		return c.String(http.StatusBadRequest, "退出状态已过期")
	}
	return c.Redirect(303, "/#/login")
}

func OIDCBackchannel(c yee.Context) error { return c.String(sso.BackchannelOIDC(c.Request()), "") }
