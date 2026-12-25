package model

import (
	"crypto/sha256"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type SSOConfig struct {
	Enable         bool
	DisplayName    string
	BrowserBaseURL string
	ServerBaseURL  string
	RedirectURI    string
	AllowHTTP      bool
	AppCode        string
	ClientID       string
	KeyID          string
	PreviousKeyID  string
	MinACR         int
	Bootstrap      struct{ AdminUserIDs []int64 }
	ClientSecret   string `toml:"-" json:"-"`
	PreviousSecret string `toml:"-" json:"-"`
}

func configureSSO() error {
	cfg := &C.SSO
	for key, dst := range map[string]*bool{
		"SSO_ENABLE":     &cfg.Enable,
		"SSO_ALLOW_HTTP": &cfg.AllowHTTP,
	} {
		if raw := strings.TrimSpace(os.Getenv(key)); raw != "" {
			value, err := strconv.ParseBool(raw)
			if err != nil {
				return fmt.Errorf("%s must be a boolean", key)
			}
			*dst = value
		}
	}
	if !cfg.Enable {
		return nil
	}
	if raw := os.Getenv("SSO_BOOTSTRAP_ADMIN_IDS"); raw != "" {
		cfg.Bootstrap.AdminUserIDs = nil
		for _, v := range strings.Split(raw, ",") {
			n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil {
				return fmt.Errorf("invalid SSO_BOOTSTRAP_ADMIN_IDS")
			}
			cfg.Bootstrap.AdminUserIDs = append(cfg.Bootstrap.AdminUserIDs, n)
		}
	}
	for _, n := range cfg.Bootstrap.AdminUserIDs {
		if n <= 0 {
			return fmt.Errorf("SSO bootstrap IDs must be positive")
		}
	}
	for key, dst := range map[string]*string{
		"SSO_DISPLAY_NAME": &cfg.DisplayName, "SSO_BROWSER_BASE_URL": &cfg.BrowserBaseURL,
		"SSO_SERVER_BASE_URL": &cfg.ServerBaseURL, "SSO_REDIRECT_URI": &cfg.RedirectURI,
		"SSO_APP_CODE": &cfg.AppCode, "SSO_CLIENT_ID": &cfg.ClientID,
		"SSO_KEY_ID": &cfg.KeyID, "SSO_PREVIOUS_KEY_ID": &cfg.PreviousKeyID,
	} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			*dst = v
		}
	}
	cfg.ClientSecret = os.Getenv("SSO_CLIENT_SECRET")
	cfg.PreviousSecret = os.Getenv("SSO_PREVIOUS_SECRET")
	if cfg.ClientID == "" || cfg.KeyID == "" || strings.TrimSpace(cfg.ClientSecret) == "" {
		return fmt.Errorf("SSO requires ClientID, KeyID and SSO_CLIENT_SECRET")
	}
	if (cfg.PreviousKeyID == "") != (cfg.PreviousSecret == "") || cfg.PreviousKeyID == cfg.KeyID {
		return fmt.Errorf("SSO previous secret requires a distinct previous key ID and vice versa")
	}
	if !regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`).MatchString(cfg.AppCode) {
		return fmt.Errorf("invalid SSO AppCode")
	}
	if cfg.MinACR == 0 {
		cfg.MinACR = 1
	}
	if v := os.Getenv("SSO_MIN_ACR"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return fmt.Errorf("SSO_MIN_ACR must be a positive integer")
		}
		cfg.MinACR = n
	}
	if cfg.MinACR < 1 {
		return fmt.Errorf("invalid SSO MinACR")
	}
	cfg.ServerBaseURL = strings.TrimRight(cfg.ServerBaseURL, "/")
	cfg.BrowserBaseURL = strings.TrimRight(cfg.BrowserBaseURL, "/")
	for name, value := range map[string]string{"BrowserBaseURL": cfg.BrowserBaseURL, "ServerBaseURL": cfg.ServerBaseURL, "RedirectURI": cfg.RedirectURI} {
		u, err := url.Parse(value)
		if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(value, "?#") {
			return fmt.Errorf("invalid SSO %s: expected an absolute URL without credentials, query or fragment", name)
		}
		ip := net.ParseIP(u.Hostname())
		loopback := u.Hostname() == "localhost" || ip.IsLoopback()
		// Only the Yearning callback may opt in to HTTP on a private network.
		privateCallback := name == "RedirectURI" && cfg.AllowHTTP && ip.IsPrivate()
		if u.Scheme != "https" && !(u.Scheme == "http" && (loopback || privateCallback)) {
			if name == "RedirectURI" {
				return fmt.Errorf("SSO RedirectURI requires HTTPS; for a private IP in a controlled environment set SSO_ALLOW_HTTP=true")
			}
			return fmt.Errorf("SSO %s requires HTTPS except on loopback", name)
		}
		if name == "RedirectURI" && u.EscapedPath() != "/sso/callback" {
			return fmt.Errorf("SSO RedirectURI path must be /sso/callback")
		}
		if name == "ServerBaseURL" && u.Path != "" {
			return fmt.Errorf("SSO ServerBaseURL must not contain a path")
		}
	}
	return nil
}

// Preserve the exact namespace of the existing HTTP SSO protocol.
func MemberSubject(id int64) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte("sso-http\x00"+C.SSO.ServerBaseURL+"\x00"+C.SSO.AppCode+"\x00"+strconv.FormatInt(id, 10))))
}
