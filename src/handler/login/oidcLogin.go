// Copyright 2019 HenryYee.
//
// Licensed under the AGPL, Version 3.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//    https://www.gnu.org/licenses/agpl-3.0.en.html
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package login

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cookieY/yee"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
)

const (
	oidcStateTTL    = 5 * time.Minute
	oidcSessionTTL  = time.Minute
	oidcHTTPTimeout = 10 * time.Second
	oidcCookieName  = "yearning_oidc"
)

type oidcFlow struct {
	expires  time.Time
	nonce    string
	verifier string
	account  *model.CoreAccount
}

var (
	stateMu    sync.Mutex
	oidcStates = make(map[string]oidcFlow)
	providerMu sync.Mutex
	provider   *oidc.Provider
	oidcClient = &http.Client{
		Timeout:       oidcHTTPTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

func oidcContext(ctx context.Context) context.Context {
	return oidc.ClientContext(ctx, oidcClient)
}

func oidcProvider(ctx context.Context) (*oidc.Provider, error) {
	providerMu.Lock()
	defer providerMu.Unlock()
	if provider == nil {
		p, err := oidc.NewProvider(oidcContext(ctx), model.C.Oidc.Issuer)
		if err != nil {
			return nil, err
		}
		var discovery struct {
			AuthURL  string `json:"authorization_endpoint"`
			TokenURL string `json:"token_endpoint"`
			UserURL  string `json:"userinfo_endpoint"`
			JWKSURL  string `json:"jwks_uri"`
		}
		if err := p.Claims(&discovery); err != nil {
			return nil, err
		}
		for name, endpoint := range map[string]string{
			"authorization_endpoint": discovery.AuthURL, "token_endpoint": discovery.TokenURL,
			"jwks_uri": discovery.JWKSURL, "userinfo_endpoint": discovery.UserURL,
		} {
			if name == "userinfo_endpoint" && endpoint == "" {
				continue
			}
			if err := model.ValidateOIDCURL(name, endpoint); err != nil {
				return nil, err
			}
		}
		provider = p
	}
	return provider, nil
}

func oidcConfig(p *oidc.Provider) *oauth2.Config {
	endpoint := p.Endpoint()
	if model.C.Oidc.AuthUrl != "" {
		endpoint.AuthURL = model.C.Oidc.AuthUrl
	}
	if model.C.Oidc.TokenUrl != "" {
		endpoint.TokenURL = model.C.Oidc.TokenUrl
	}
	scopes := strings.Fields(model.C.Oidc.Scope)
	found := false
	for _, scope := range scopes {
		found = found || scope == oidc.ScopeOpenID
	}
	if !found {
		scopes = append(scopes, oidc.ScopeOpenID)
	}
	return &oauth2.Config{
		ClientID: model.C.Oidc.ClientId, ClientSecret: model.C.Oidc.ClientSecret,
		Endpoint: endpoint, RedirectURL: model.C.Oidc.RedirectUrL, Scopes: scopes,
	}
}

func saveOidcFlow(flow oidcFlow) (string, error) {
	stateMu.Lock()
	defer stateMu.Unlock()
	for key, existing := range oidcStates {
		if time.Now().After(existing.expires) {
			delete(oidcStates, key)
		}
	}
	if len(oidcStates) >= 4096 {
		return "", errors.New("too many pending OIDC logins")
	}
	key := oauth2.GenerateVerifier()
	oidcStates[key] = flow
	return key, nil
}

func takeOidcFlow(key string) (oidcFlow, bool) {
	stateMu.Lock()
	defer stateMu.Unlock()
	flow, ok := oidcStates[key]
	delete(oidcStates, key)
	return flow, ok && time.Now().Before(flow.expires)
}

func oidcCookie(c yee.Context, value string, ttl time.Duration) {
	u, _ := url.Parse(model.C.Oidc.RedirectUrL)
	maxAge := int(ttl.Seconds())
	if value == "" {
		maxAge = -1
	}
	c.SetCookie(&http.Cookie{
		Name: oidcCookieName, Value: value, Path: "/oidc", MaxAge: maxAge,
		HttpOnly: true, Secure: u != nil && u.Scheme == "https", SameSite: http.SameSiteLaxMode,
	})
}

func oidcFailure(c yee.Context, reason string) error {
	oidcCookie(c, "", 0)
	return c.Redirect(http.StatusFound, "/#/login?oidcError="+reason)
}

// OidcState only advertises the entry point; a fresh flow starts on each click.
func OidcState(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{
		"enabled": model.C.Oidc.Enable, "authUrl": "/oidc/_token-login",
		"displayName": model.C.Oidc.DisplayName,
	}))
}

func OidcLogin(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	c.Response().Header().Set("Referrer-Policy", "no-referrer")
	if !model.C.Oidc.Enable {
		return c.String(http.StatusNotFound, "")
	}
	query := c.Request().URL.Query()
	code := query.Get("code")
	if code == "" && !query.Has("error") && !query.Has("state") {
		p, err := oidcProvider(c.Request().Context())
		if err != nil {
			c.Logger().Error("OIDC discovery failed")
			return oidcFailure(c, "unavailable")
		}
		flow := oidcFlow{
			expires: time.Now().Add(oidcStateTTL),
			nonce:   oauth2.GenerateVerifier(), verifier: oauth2.GenerateVerifier(),
		}
		key, err := saveOidcFlow(flow)
		if err != nil {
			return oidcFailure(c, "unavailable")
		}
		oidcCookie(c, key, oidcStateTTL)
		return c.Redirect(http.StatusFound, oidcConfig(p).AuthCodeURL(key,
			oidc.Nonce(flow.nonce), oauth2.S256ChallengeOption(flow.verifier)))
	}

	cookie, err := c.Cookie(oidcCookieName)
	state := query.Get("state")
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		return oidcFailure(c, "expired")
	}
	flow, ok := takeOidcFlow(state)
	if !ok || flow.account != nil {
		return oidcFailure(c, "expired")
	}
	if query.Has("error") || code == "" {
		return oidcFailure(c, "denied")
	}
	account, err := getAccount(c.Request().Context(), code, flow)
	if err != nil {
		// Provider errors may contain token response bodies, so do not log them.
		c.Logger().Error("OIDC authentication or account provisioning failed")
		return oidcFailure(c, "failed")
	}
	key, err := saveOidcFlow(oidcFlow{expires: time.Now().Add(oidcSessionTTL), account: account})
	if err != nil {
		return oidcFailure(c, "unavailable")
	}
	oidcCookie(c, key, oidcSessionTTL)
	return c.Redirect(http.StatusFound, "/#/login?oidcLogin=1")
}

// OidcSession exchanges a short-lived, HttpOnly cookie exactly once for a JWT.
func OidcSession(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	if !model.C.Oidc.Enable {
		return c.String(http.StatusNotFound, "")
	}
	// Require a JSON request so cross-site forms cannot consume the session cookie.
	if !strings.HasPrefix(c.Request().Header.Get("Content-Type"), "application/json") {
		return c.String(http.StatusUnsupportedMediaType, "")
	}
	cookie, err := c.Cookie(oidcCookieName)
	oidcCookie(c, "", 0)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("SSO session expired"))
	}
	flow, ok := takeOidcFlow(cookie.Value)
	if !ok || flow.account == nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("SSO session expired"))
	}
	// Re-read the account so deletion and permission changes take effect immediately.
	var account model.CoreAccount
	if err := model.DB().Where("id = ? AND oidc_identity = ?", flow.account.ID, flow.account.OidcIdentity).First(&account).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("SSO account unavailable"))
	}
	token, err := factory.JwtAuth(factory.Token{
		Username: account.Username, RealName: account.RealName, IsRecord: account.IsRecorder == 1,
	})
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("SSO login failed"))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{
		"token": token, "user": account.Username, "real_name": account.RealName, "is_record": account.IsRecorder,
	}))
}

func getAccount(ctx context.Context, code string, flow oidcFlow) (*model.CoreAccount, error) {
	p, err := oidcProvider(ctx)
	if err != nil {
		return nil, err
	}
	ctx = oidcContext(ctx)
	token, err := oidcConfig(p).Exchange(ctx, code, oauth2.VerifierOption(flow.verifier))
	if err != nil {
		return nil, err
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || raw == "" || token.AccessToken == "" {
		return nil, errors.New("OIDC token response is incomplete")
	}
	idToken, err := p.Verifier(&oidc.Config{ClientID: model.C.Oidc.ClientId}).Verify(ctx, raw)
	if err != nil {
		return nil, err
	}
	if idToken.Subject == "" || subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(flow.nonce)) != 1 {
		return nil, errors.New("OIDC subject or nonce is invalid")
	}
	if idToken.AccessTokenHash != "" {
		if err := idToken.VerifyAccessToken(token.AccessToken); err != nil {
			return nil, err
		}
	}
	claims := make(map[string]interface{})
	if err := idToken.Claims(&claims); err != nil {
		return nil, err
	}
	if party, present := claims["azp"]; present || len(idToken.Audience) > 1 {
		if party != model.C.Oidc.ClientId {
			return nil, errors.New("OIDC authorized party mismatch")
		}
	}
	userURL := model.C.Oidc.UserUrl
	if userURL == "" {
		userURL = p.UserInfoEndpoint()
	}
	if userURL != "" {
		info, err := getOidcUser(ctx, userURL, token.AccessToken)
		if err != nil {
			return nil, err
		}
		if sub, _ := info["sub"].(string); sub != idToken.Subject {
			return nil, errors.New("OIDC UserInfo subject mismatch")
		}
		for key, value := range info {
			claims[key] = value
		}
	}
	identityHash := sha256.Sum256([]byte(idToken.Issuer + "\x00" + idToken.Subject))
	identity := hex.EncodeToString(identityHash[:])
	var account model.CoreAccount
	lookupErr := model.DB().Where("oidc_identity = ?", identity).First(&account).Error
	if lookupErr == nil {
		return &account, nil
	}
	if !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		return nil, lookupErr
	}
	if model.C.Oidc.DisableAutoCreate {
		return nil, errors.New("OIDC automatic account creation is disabled")
	}
	username, _ := claims[model.C.Oidc.UserNameKey].(string)
	username = strings.TrimSpace(username)
	if username == "" || utf8.RuneCountInString(username) > 50 {
		return nil, errors.New("OIDC username is missing or exceeds 50 characters")
	}
	for _, reserved := range strings.Split("admin,"+model.C.General.SuperUsers, ",") {
		if strings.EqualFold(username, strings.TrimSpace(reserved)) {
			return nil, errors.New("OIDC cannot automatically provision a superuser")
		}
	}
	realname, _ := claims[model.C.Oidc.RealNameKey].(string)
	email, _ := claims[model.C.Oidc.EmailKey].(string)
	if utf8.RuneCountInString(realname) > 50 || utf8.RuneCountInString(email) > 50 {
		return nil, errors.New("OIDC profile exceeds account field limits")
	}
	account = model.CoreAccount{
		Username: username, RealName: realname, Email: email, IsRecorder: 2, OidcIdentity: &identity,
		Password: factory.DjangoEncrypt(oauth2.GenerateVerifier(), string(factory.GetRandom())),
	}
	// A username collision must never link an enterprise identity to a local account.
	if err := model.CreateAccount(&account); err != nil {
		var existing model.CoreAccount
		if lookupErr := model.DB().Where("oidc_identity = ?", identity).First(&existing).Error; lookupErr == nil {
			return &existing, nil
		}
		return nil, err
	}
	return &account, nil
}

func getOidcUser(ctx context.Context, endpoint, accessToken string) (map[string]interface{}, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := oidcClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OIDC UserInfo returned HTTP %d", resp.StatusCode)
	}
	var claims map[string]interface{}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&claims); err != nil {
		return nil, err
	}
	return claims, nil
}
