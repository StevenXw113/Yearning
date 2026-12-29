package login

import (
	"crypto/subtle"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/localadmin"
	"Yearning-go/src/lib/sso"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"golang.org/x/oauth2"
)

const flowCookie = "yearning_sso_flow"

var ssoFlows = newFlowStore()

func ssoCookie(c yee.Context, name, value string, ttl time.Duration) {
	path := "/sso"
	if name == sso.CookieName {
		path = "/"
	}
	setLoginCookie(c, model.EnterpriseCallback(), name, path, value, ttl)
}

func SSOState(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]any{
		"enabled": model.EnterpriseEnabled(), "displayName": enterpriseDisplayName(),
		"localAdminEnabled": localadmin.Allowed(c.Request()),
		"autoLogin":         model.C.OIDC.Enable && model.C.OIDC.AutoLogin,
	}))
}

func enterpriseDisplayName() string {
	if model.C.OIDC.Enable {
		return model.C.OIDC.DisplayName
	}
	return model.C.SSO.DisplayName
}

func returnPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || !strings.HasPrefix(raw, "/") || u.Host != "" || strings.HasPrefix(u.Path, "//") || strings.ContainsAny(u.Path, "\\\r\n\t") || u.Path == "/login" {
		return "/home"
	}
	return raw
}

func ssoFailure(c yee.Context, reason string) error {
	ssoCookie(c, flowCookie, "", 0)
	return c.Redirect(http.StatusFound, "/#/login?ssoError="+reason)
}

func SSOLogin(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	c.Response().Header().Set("Referrer-Policy", "no-referrer")
	cfg := &model.C.SSO
	const ttl = 10 * time.Minute
	flow := loginFlow{
		expires: time.Now().Add(ttl), state: oauth2.GenerateVerifier(), nonce: oauth2.GenerateVerifier(),
		verifier: oauth2.GenerateVerifier(), returnTo: returnPath(c.QueryParam("returnTo")),
	}
	key, err := ssoFlows.save(flow)
	if err != nil {
		return ssoFailure(c, "unavailable")
	}
	ssoCookie(c, flowCookie, key, ttl)
	if model.C.OIDC.Enable {
		destination, err := sso.AuthorizationURL(c.Request().Context(), flow.state, flow.nonce, flow.verifier)
		if err != nil {
			ssoFlows.take(key)
			return ssoFailure(c, "unavailable")
		}
		return c.Redirect(http.StatusFound, destination)
	}
	q := url.Values{
		"appCode": {cfg.AppCode}, "redirectUri": {cfg.RedirectURI}, "state": {flow.state},
		"code_challenge":        {oauth2.S256ChallengeFromVerifier(flow.verifier)},
		"code_challenge_method": {"S256"},
	}
	return c.Redirect(http.StatusFound, cfg.BrowserBaseURL+"/?"+q.Encode())
}

func SSOCallback(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	c.Response().Header().Set("Referrer-Policy", "no-referrer")
	cookie, err := c.Cookie(flowCookie)
	if err != nil {
		return ssoFailure(c, "expired")
	}
	flow, ok := ssoFlows.take(cookie.Value)
	q := c.Request().URL.Query()
	if !ok || flow.verifier == "" || len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(flow.state), []byte(q.Get("state"))) != 1 {
		return ssoFailure(c, "expired")
	}
	if q.Has("error") || len(q["code"]) != 1 || q.Get("code") == "" {
		return ssoFailure(c, "denied")
	}
	// Do not accept a mix-up response from another issuer.
	if model.C.OIDC.Enable && q.Has("iss") && (len(q["iss"]) != 1 || q.Get("iss") != model.C.OIDC.Issuer) {
		return ssoFailure(c, "denied")
	}
	var session *sso.Session
	var id sso.Identity
	if model.C.OIDC.Enable {
		session, id, err = sso.ExchangeOIDC(c.Request().Context(), q.Get("code"), flow.verifier, flow.nonce)
	} else {
		session, id, err = sso.Exchange(c.Request().Context(), q.Get("code"), flow.verifier)
	}
	if err == sso.ErrUnavailable {
		return ssoFailure(c, "unavailable")
	}
	if err != nil {
		return ssoFailure(c, "denied")
	}
	sessionKey, err := session.Register()
	if err != nil {
		return ssoFailure(c, "unavailable")
	}
	key, err := ssoFlows.save(loginFlow{expires: time.Now().Add(time.Minute), identity: id, sessionKey: sessionKey, returnTo: flow.returnTo})
	if err != nil {
		sso.Discard(sessionKey)
		return ssoFailure(c, "unavailable")
	}
	ssoCookie(c, flowCookie, key, time.Minute)
	return c.Redirect(http.StatusFound, "/#/login?ssoLogin=1")
}

// The SPA and callback share one public origin, including behind a reverse proxy.
func sameSSOOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	u, _ := url.Parse(model.EnterpriseCallback())
	// Browser Origin omits an explicit default port in the registered callback.
	host := u.Host
	if (u.Scheme == "http" && u.Port() == "80") || (u.Scheme == "https" && u.Port() == "443") {
		host = strings.TrimSuffix(host, ":"+u.Port())
	}
	return origin == "" || strings.EqualFold(origin, u.Scheme+"://"+host)
}

func SSOSession(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	if !sameSSOOrigin(c.Request()) {
		return c.String(http.StatusForbidden, "")
	}
	media, _, err := mime.ParseMediaType(c.Request().Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return c.String(http.StatusUnsupportedMediaType, "")
	}
	cookie, err := c.Cookie(flowCookie)
	if err != nil {
		return c.String(http.StatusBadRequest, "")
	}
	ssoCookie(c, flowCookie, "", 0)
	flow, ok := ssoFlows.take(cookie.Value)
	if !ok || !flow.identity.Active || flow.sessionKey == "" {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("SSO session expired"))
	}
	if err := sso.Activate(c.Request().Context(), flow.sessionKey); err != nil {
		return c.String(http.StatusForbidden, "")
	}
	account, err := provisionMember(model.DB(), flow.identity)
	if err != nil {
		sso.Discard(flow.sessionKey)
		return c.String(http.StatusForbidden, "")
	}
	token, err := signLogin(account, flow.sessionKey)
	if err != nil || !sso.BindMember(flow.sessionKey, account.Username) {
		sso.Discard(flow.sessionKey)
		return c.String(http.StatusForbidden, "")
	}
	ssoCookie(c, sso.CookieName, token, sso.Lifetime)
	// 浏览器脚本只持有配对值，签名令牌仅通过 HttpOnly Cookie 发送。
	payload := loginPayload(account, "sso."+flow.sessionKey)
	payload["returnTo"] = flow.returnTo
	return c.JSON(http.StatusOK, common.SuccessPayload(payload))
}

func SSOLogout(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	if !sameSSOOrigin(c.Request()) {
		return c.String(http.StatusForbidden, "")
	}
	key, err := factory.LogoutKey(c.Request(), "sso")
	if err != nil {
		return c.String(http.StatusForbidden, "")
	}
	ssoCookie(c, sso.CookieName, "", 0)
	if model.C.OIDC.Enable {
		return oidcLogout(c, key)
	}
	if err := sso.Logout(key); err != nil {
		return c.String(http.StatusBadGateway, "")
	}
	return c.String(http.StatusOK, "")
}

func SSOBackchannel(c yee.Context) error {
	if !sso.Backchannel(c.Request()) {
		return c.String(http.StatusForbidden, "")
	}
	return c.String(http.StatusOK, "")
}
