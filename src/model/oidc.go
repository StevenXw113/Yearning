package model

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

func configureOIDC() error {
	for name, target := range map[string]*string{
		"OIDC_ISSUER":        &C.Oidc.Issuer,
		"OIDC_DISPLAY_NAME":  &C.Oidc.DisplayName,
		"OIDC_CLIENT_ID":     &C.Oidc.ClientId,
		"OIDC_CLIENT_SECRET": &C.Oidc.ClientSecret,
		"OIDC_REDIRECT_URL":  &C.Oidc.RedirectUrL,
		"OIDC_SCOPE":         &C.Oidc.Scope,
		"OIDC_AUTH_URL":      &C.Oidc.AuthUrl,
		"OIDC_TOKEN_URL":     &C.Oidc.TokenUrl,
		"OIDC_USER_URL":      &C.Oidc.UserUrl,
		"OIDC_USERNAME_KEY":  &C.Oidc.UserNameKey,
		"OIDC_REALNAME_KEY":  &C.Oidc.RealNameKey,
		"OIDC_EMAIL_KEY":     &C.Oidc.EmailKey,
	} {
		if value, ok := os.LookupEnv(name); ok {
			*target = strings.TrimSpace(value)
		}
	}
	for name, target := range map[string]*bool{
		"OIDC_ENABLE":              &C.Oidc.Enable,
		"OIDC_DISABLE_AUTO_CREATE": &C.Oidc.DisableAutoCreate,
	} {
		if value, ok := os.LookupEnv(name); ok {
			parsed, err := strconv.ParseBool(strings.TrimSpace(value))
			if err != nil {
				return fmt.Errorf("%s must be a boolean", name)
			}
			*target = parsed
		}
	}
	if C.Oidc.Scope == "" {
		C.Oidc.Scope = "openid profile email"
	}
	if C.Oidc.UserNameKey == "" {
		C.Oidc.UserNameKey = "preferred_username"
	}
	if C.Oidc.RealNameKey == "" {
		C.Oidc.RealNameKey = "name"
	}
	if C.Oidc.EmailKey == "" {
		C.Oidc.EmailKey = "email"
	}
	if !C.Oidc.Enable {
		return nil
	}
	if C.Oidc.ClientId == "" || C.Oidc.ClientSecret == "" {
		return fmt.Errorf("OIDC requires ClientId and ClientSecret")
	}
	for name, value := range map[string]string{
		"Issuer": C.Oidc.Issuer, "RedirectUrL": C.Oidc.RedirectUrL,
		"AuthUrl": C.Oidc.AuthUrl, "TokenUrl": C.Oidc.TokenUrl, "UserUrl": C.Oidc.UserUrl,
	} {
		if value == "" && name != "Issuer" && name != "RedirectUrL" {
			continue
		}
		if err := ValidateOIDCURL(name, value); err != nil {
			return err
		}
	}
	return nil
}

// ValidateOIDCURL checks both configured and discovered OIDC endpoints.
func ValidateOIDCURL(name, value string) error {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("OIDC %s must be an absolute URL without credentials or fragment", name)
	}
	ip := net.ParseIP(u.Hostname())
	loopback := u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return fmt.Errorf("OIDC %s requires HTTPS (HTTP is allowed for loopback development)", name)
	}
	if (name == "Issuer" || name == "RedirectUrL") && u.RawQuery != "" {
		return fmt.Errorf("OIDC %s must not contain a query string", name)
	}
	return nil
}
