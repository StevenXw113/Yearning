package model

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

// OIDCProviderSettings is the complete allowlist for storage and the admin API.
// Client secrets and administrator bootstrap subjects must never cross this boundary.
type OIDCProviderSettings struct {
	AutoLogin   bool   `json:"auto_login"`
	Enable      bool   `json:"enable"`
	DisplayName string `json:"display_name"`
	Issuer      string `json:"issuer"`
	ClientID    string `json:"client_id"`
	RedirectURI string `json:"redirect_uri"`
	AuthMethod  string `json:"auth_method"`
	Scopes      string `json:"scopes"`
}

func (c OIDCConfig) PublicSettings() OIDCProviderSettings {
	return OIDCProviderSettings{Enable: c.Enable, AutoLogin: c.AutoLogin, DisplayName: c.DisplayName, Issuer: c.Issuer, ClientID: c.ClientID, RedirectURI: c.RedirectURI, AuthMethod: c.AuthMethod, Scopes: c.Scopes}
}

func OIDCManagementLock() string {
	switch {
	case C.SSO.Enable:
		return "sso"
	case !C.LocalAdmin.Enable:
		return "no_local_admin"
	case os.Getenv("OIDC_ENABLE") != "" || C.OIDC.Enable && !C.OIDC.fromPlatform:
		return "deployment"
	default:
		return ""
	}
}

func OIDCSecretConfigured() bool { return strings.TrimSpace(os.Getenv("OIDC_CLIENT_SECRET")) != "" }

// Require an operator-approved issuer before an editable provider can use the
// service's credential. Changing a DB record must never redirect that secret.
func TrustedOIDCIssuer() string { return strings.TrimSpace(os.Getenv("OIDC_ISSUER")) }

func (p OIDCProviderSettings) Config() (OIDCConfig, error) {
	c := OIDCConfig{Enable: p.Enable, AutoLogin: p.AutoLogin, DisplayName: strings.TrimSpace(p.DisplayName), Issuer: strings.TrimSpace(p.Issuer),
		ClientID: strings.TrimSpace(p.ClientID), RedirectURI: strings.TrimSpace(p.RedirectURI), AuthMethod: p.AuthMethod, Scopes: strings.Join(strings.Fields(p.Scopes), " "), fromPlatform: true}
	if utf8.RuneCountInString(c.DisplayName) > 64 || strings.ContainsFunc(c.DisplayName, unicode.IsControl) || len(c.ClientID) > 256 || strings.ContainsFunc(c.ClientID, unicode.IsControl) || len(c.Issuer) > 2048 || len(c.RedirectURI) > 2048 {
		return OIDCConfig{}, errors.New("名称、Client ID 或地址格式无效")
	}
	if c.ClientID == "" {
		return OIDCConfig{}, errors.New("请填写 Client ID")
	}
	if err := c.validateProvider(); err != nil {
		return OIDCConfig{}, err
	}
	if c.Enable {
		if c.Issuer != TrustedOIDCIssuer() {
			return OIDCConfig{}, errors.New("请先在 API 服务设置与 Issuer 一致的 OIDC_ISSUER")
		}
		if !OIDCSecretConfigured() {
			return OIDCConfig{}, errors.New("请先在 API 服务注入 OIDC_CLIENT_SECRET")
		}
		// Compare browser origins without rewriting the registered redirect URI.
		callbackOrigin := strings.TrimSuffix(c.RedirectURI, "/sso/callback")
		if origin := C.LocalAdmin.Origin; origin != "" && strings.TrimSuffix(callbackOrigin, ":443") != strings.TrimSuffix(origin, ":443") {
			return OIDCConfig{}, errors.New("登录回调地址必须与平台 HTTPS 入口一致")
		}
		c.ClientSecret = os.Getenv("OIDC_CLIENT_SECRET")
	}
	return c, nil
}

// Called only at primary startup or in an offline maintenance process.
func ApplyPlatformOIDC(data JSON) error {
	if len(data) == 0 || OIDCManagementLock() != "" {
		return nil
	}
	var p OIDCProviderSettings
	if err := json.Unmarshal(data, &p); err != nil {
		return errors.New("invalid stored OIDC provider")
	}
	c, err := p.Config()
	if err != nil {
		return err
	}
	C.OIDC = c
	return nil
}
