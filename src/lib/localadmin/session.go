// Package localadmin owns only the resident administrator's session. Roles remain database-backed.
package localadmin

import (
	"Yearning-go/src/model"
	"golang.org/x/oauth2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const CookieName = "yearning_local_admin"
const Lifetime = 8 * time.Hour
const Cost = 12

func ValidPassword(value string) bool {
	return len(value) <= 72 && utf8.RuneCountInString(strings.TrimSpace(value)) >= 15 && utf8.ValidString(value)
}
func ValidOrigin(raw string) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && raw == "https://"+u.Host
}

// A configured TLS endpoint must preserve Host. Never derive the trust boundary from forwarded headers.
func Allowed(r *http.Request) bool {
	if !model.C.LocalAdmin.Enable || r == nil {
		return false
	}
	if public := model.C.LocalAdmin.Origin; public != "" {
		origin := r.Header.Get("Origin")
		// Browsers omit the default HTTPS port in Host and Origin.
		canonical := strings.TrimSuffix(public, ":443")
		return ("https://"+r.Host == public || "https://"+r.Host == canonical) &&
			(origin == public || origin == canonical || (origin == "" && r.Method == http.MethodGet))
	}
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() {
		return false
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil || host != "127.0.0.1" {
		return false
	}
	for name := range r.Header {
		lower := strings.ToLower(name)
		if lower == "forwarded" || lower == "x-real-ip" || strings.HasPrefix(lower, "x-forwarded-") {
			return false
		}
	}
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	origin := r.Header.Get("Origin")
	return origin == scheme+r.Host || (origin == "" && r.Method == http.MethodGet)
}

// A new login replaces the previous session; no sessions survive a restart or rotation.
var current struct {
	sync.Mutex
	key     string
	expires time.Time
}

func Start() string {
	current.Lock()
	defer current.Unlock()
	current.key = oauth2.GenerateVerifier()

	current.expires = time.Now().Add(Lifetime)
	return current.key
}
func active() bool {
	return model.C.LocalAdmin.Enable && current.key != "" && time.Now().Before(current.expires)
}
func Valid(key string) bool {
	current.Lock()
	defer current.Unlock()
	return active() && key == current.key
}
func Active() bool {
	current.Lock()
	defer current.Unlock()
	return active()
}
func End(key string) {
	current.Lock()
	defer current.Unlock()
	if key == current.key {
		current.key = ""
	}
}
