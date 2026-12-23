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
	setLoginCookie(c, model.C.SSO.RedirectURI, name, path, value, ttl)
}

func SSOState(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]any{"enabled": model.C.SSO.Enable, "displayName": model.C.SSO.DisplayName}))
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
		expires: time.Now().Add(ttl), nonce: oauth2.GenerateVerifier(),
		verifier: oauth2.GenerateVerifier(), returnTo: returnPath(c.QueryParam("returnTo")),
	}
	key, err := ssoFlows.save(flow)
	if err != nil {
		return ssoFailure(c, "unavailable")
	}
	ssoCookie(c, flowCookie, key, ttl)
	q := url.Values{
		"appCode": {cfg.AppCode}, "redirectUri": {cfg.RedirectURI}, "state": {flow.nonce},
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
	if !ok || flow.verifier == "" || len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(flow.nonce), []byte(q.Get("state"))) != 1 {
		return ssoFailure(c, "expired")
	}
	if q.Has("error") || len(q["code"]) != 1 || q.Get("code") == "" {
		return ssoFailure(c, "denied")
	}
	session, id, err := sso.Exchange(c.Request().Context(), q.Get("code"), flow.verifier)
	if err == sso.ErrUnavailable {
		return ssoFailure(c, "unavailable")
	}
	if err != nil {
		return ssoFailure(c, "denied")
	}
	cfg := &model.C.SSO
	subject := "sso-http\x00" + cfg.ServerBaseURL + "\x00" + cfg.AppCode + "\x00" + id.UserID.String()
	account, err := enterpriseAccount(subject, id.Username, id.RealName, "", cfg.DisableAutoCreate)
	if err != nil {
		return ssoFailure(c, "denied")
	}
	sessionKey, err := session.Register()
	if err != nil {
		return ssoFailure(c, "unavailable")
	}
	key, err := ssoFlows.save(loginFlow{expires: time.Now().Add(time.Minute), account: account, sessionKey: sessionKey, returnTo: flow.returnTo})
	if err != nil {
		return ssoFailure(c, "unavailable")
	}
	ssoCookie(c, flowCookie, key, time.Minute)
	return c.Redirect(http.StatusFound, "/#/login?ssoLogin=1")
}

// The SPA and callback share one public origin, including behind a reverse proxy.
func sameSSOOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	u, _ := url.Parse(model.C.SSO.RedirectURI)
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
	if !ok || flow.account == nil || flow.sessionKey == "" {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("SSO session expired"))
	}
	account, err := flow.currentAccount()
	if err != nil {
		return c.String(http.StatusForbidden, "")
	}
	token, err := signLogin(account, flow.sessionKey)
	if err != nil || sso.Activate(c.Request().Context(), flow.sessionKey) != nil {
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
	key, err := factory.SSOLogoutKey(c.Request())
	if err != nil {
		return c.String(http.StatusForbidden, "")
	}
	ssoCookie(c, sso.CookieName, "", 0)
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
