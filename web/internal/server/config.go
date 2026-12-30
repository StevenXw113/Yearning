package server

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Server struct{ Listen, PublicURL, StaticDir string }
	HTTPS  struct {
		CertFile, KeyFile string
		SelfSignedYears   int
	}
	Backend struct {
		URL                                                string
		ConnectTimeout, ResponseHeaderTimeout, IdleTimeout int
	}
	Static struct {
		EnableCache, EnableGzip bool
		AssetMaxAge             int
	}
	Security struct{ MaxBodyMiB int }
	Log      struct{ AccessLog bool }
}

func Load(path string) (Config, error) {
	var c Config
	c.Server.Listen = ":8443"
	c.Backend.ConnectTimeout, c.Backend.ResponseHeaderTimeout, c.Backend.IdleTimeout = 10, 300, 90
	c.Static.EnableCache, c.Static.EnableGzip, c.Static.AssetMaxAge = true, true, 31536000
	c.Security.MaxBodyMiB, c.Log.AccessLog = 50, true
	meta, err := toml.DecodeFile(path, &c)
	if err != nil {
		return c, err
	}
	if keys := meta.Undecoded(); len(keys) > 0 {
		return c, fmt.Errorf("unrecognized web configuration: %s", keys[0])
	}
	if v := os.Getenv("WEB_PUBLIC_URL"); v != "" {
		c.Server.PublicURL = v
	}
	if c.Server.PublicURL == "" {
		host, _, err := net.SplitHostPort(c.Server.Listen)
		ip := net.ParseIP(host)
		if err != nil || ip == nil || ip.IsUnspecified() {
			return c, errors.New("set PublicURL when Listen is not a specific IP:port")
		}
		c.Server.PublicURL = "https://" + httpsHost(c.Server.Listen)
	}
	if v := os.Getenv("WEB_SELF_SIGNED_YEARS"); v != "" {
		c.HTTPS.SelfSignedYears, err = strconv.Atoi(v)
		if err != nil {
			return c, errors.New("WEB_SELF_SIGNED_YEARS must be an integer from 0 to 10")
		}
	}
	return c, c.validate()
}

func origin(raw string, allowHTTP bool) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && !(allowHTTP && u.Scheme == "http")) || raw != u.Scheme+"://"+u.Host || strings.HasSuffix(u.Host, ":") {
		return ""
	}
	if strings.Contains(u.Hostname(), ":") && !strings.HasPrefix(u.Host, "[") {
		return ""
	}
	if u.Port() != "" {
		p, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || p == 0 {
			return ""
		}
	}
	if u.Scheme == "https" {
		return "https://" + httpsHost(u.Host)
	}
	return raw
}

// Browsers omit :443 in HTTPS requests. Only normalize a valid host:port pair.
func httpsHost(authority string) string {
	if !strings.HasSuffix(authority, ":443") {
		return authority
	}
	if _, _, err := net.SplitHostPort(authority); err == nil {
		return strings.TrimSuffix(authority, ":443")
	}
	return authority
}

func (c Config) validate() error {
	public, backend := origin(c.Server.PublicURL, false), origin(c.Backend.URL, true)
	if public == "" || backend == "" || strings.EqualFold(public, backend) {
		return errors.New("expected distinct HTTPS PublicURL and HTTP(S) Backend.URL origins without paths")
	}
	host, port, err := net.SplitHostPort(c.Server.Listen)
	p, e := strconv.ParseUint(port, 10, 16)
	if err != nil || e != nil || p == 0 || host != "" && net.ParseIP(host) == nil {
		return errors.New("Listen must be IP:port or :port")
	}
	if c.Server.StaticDir == "" || c.HTTPS.CertFile == "" || c.HTTPS.KeyFile == "" {
		return errors.New("StaticDir, CertFile and KeyFile required")
	}
	if c.HTTPS.SelfSignedYears < 0 || c.HTTPS.SelfSignedYears > 10 {
		return errors.New("SelfSignedYears must be 0 (external certificate) or 1..10")
	}
	if c.HTTPS.SelfSignedYears > 0 {
		u, _ := url.Parse(public)
		if ip := net.ParseIP(u.Hostname()); ip == nil || ip.IsUnspecified() {
			return errors.New("self-signed HTTPS requires a specific public IP address")
		}
	}
	if c.Security.MaxBodyMiB < 1 || c.Security.MaxBodyMiB > 1024 || c.Static.AssetMaxAge < 0 || c.Static.AssetMaxAge > 31536000 {
		return errors.New("invalid body size or cache lifetime")
	}
	for _, s := range []int{c.Backend.ConnectTimeout, c.Backend.ResponseHeaderTimeout, c.Backend.IdleTimeout} {
		if s < 1 || s > 86400 {
			return errors.New("backend timeouts must be 1..86400 seconds")
		}
	}
	return nil
}
