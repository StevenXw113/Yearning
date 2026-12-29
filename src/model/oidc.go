package model

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

type OIDCConfig struct {
	Enable, AutoLogin                                              bool
	Issuer, ClientID, RedirectURI, DisplayName, AuthMethod, Scopes string
	ClientSecret                                                   string `toml:"-" json:"-"`
	AdminSubjects                                                  []string
	fromPlatform                                                   bool
}

func EnterpriseEnabled() bool { return C.SSO.Enable || C.OIDC.Enable }
func EnterpriseCallback() string {
	if C.OIDC.Enable {
		return C.OIDC.RedirectURI
	}
	return C.SSO.RedirectURI
}
func (c OIDCConfig) SignedOutURI() string {
	return strings.TrimSuffix(c.RedirectURI, "/sso/callback") + "/sso/signed-out"
}
func OIDCSubject(sub string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte("oidc\x00"+C.OIDC.Issuer+"\x00"+sub)))
}
func configureOIDC() error {
	c := &C.OIDC
	if raw := os.Getenv("OIDC_ENABLE"); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("invalid OIDC_ENABLE")
		}
		c.Enable = b
	}
	if !c.Enable {
		return nil
	}
	if raw := os.Getenv("OIDC_AUTO_LOGIN"); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("invalid OIDC_AUTO_LOGIN")
		}
		c.AutoLogin = b
	}
	if C.SSO.Enable {
		return fmt.Errorf("choose OIDC_ENABLE or SSO_ENABLE, not both")
	}
	for key, dst := range map[string]*string{"OIDC_ISSUER": &c.Issuer, "OIDC_CLIENT_ID": &c.ClientID, "OIDC_REDIRECT_URI": &c.RedirectURI, "OIDC_DISPLAY_NAME": &c.DisplayName, "OIDC_AUTH_METHOD": &c.AuthMethod, "OIDC_SCOPES": &c.Scopes} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			*dst = value
		}
	}
	c.ClientSecret = os.Getenv("OIDC_CLIENT_SECRET")
	if strings.TrimSpace(c.ClientSecret) == "" || strings.TrimSpace(c.ClientID) == "" {
		return fmt.Errorf("OIDC requires ClientID and OIDC_CLIENT_SECRET")
	}
	if err := c.validateProvider(); err != nil {
		return err
	}
	if raw := os.Getenv("OIDC_ADMIN_SUBJECTS"); raw != "" {
		c.AdminSubjects = strings.Split(raw, ",")
	}
	for _, sub := range c.AdminSubjects {
		if !ValidOIDCSubject(sub) {
			return fmt.Errorf("invalid OIDC administrator subject")
		}
	}
	return nil
}
func ValidOIDCSubject(sub string) bool {
	if len(sub) == 0 || len(sub) > 255 {
		return false
	}
	for _, r := range sub {
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}

// Both deployment settings and the platform editor enforce the same OIDC contract.
func (c *OIDCConfig) validateProvider() error {
	if c.DisplayName == "" {
		c.DisplayName = "企业统一登录"
	}
	if c.AuthMethod == "" {
		c.AuthMethod = "client_secret_basic"
	}
	if c.AuthMethod != "client_secret_basic" && c.AuthMethod != "client_secret_post" {
		return fmt.Errorf("invalid OIDC AuthMethod")
	}
	if c.Scopes == "" {
		c.Scopes = "openid profile email"
	}
	scopes := strings.Fields(c.Scopes)
	if !slices.Contains(scopes, "openid") {
		return fmt.Errorf("OIDC requires openid scope")
	}
	for i, s := range scopes {
		if !slices.Contains([]string{"openid", "profile", "email"}, s) || slices.Contains(scopes[:i], s) {
			return fmt.Errorf("unsupported or duplicate OIDC scope")
		}
	}
	for label, raw := range map[string]string{"Issuer": c.Issuer, "RedirectURI": c.RedirectURI} {
		if label == "Issuer" && (strings.HasSuffix(raw, "/") || strings.Contains(raw, "/.well-known/") || strings.HasSuffix(raw, "/api/sso/v1")) {
			return fmt.Errorf("use the exact OIDC issuer without a trailing slash, discovery path or SDK prefix")
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#") || (label == "RedirectURI" && u.EscapedPath() != "/sso/callback") {
			return fmt.Errorf("invalid OIDC %s: require HTTPS issuer and exact /sso/callback", label)
		}
	}
	return nil
}
