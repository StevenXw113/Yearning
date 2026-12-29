package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func platformFixture(t *testing.T) OIDCProviderSettings {
	t.Helper()
	old := C
	t.Cleanup(func() { C = old })
	C = Config{}
	C.LocalAdmin.Enable = true
	C.LocalAdmin.Origin = "https://127.0.0.1:8443"
	const issuer = "https://identity.example.invalid"
	t.Setenv("OIDC_ENABLE", "")
	t.Setenv("OIDC_ISSUER", issuer)
	t.Setenv("OIDC_CLIENT_SECRET", "fixture-only")
	return OIDCProviderSettings{Enable: true, Issuer: issuer, ClientID: "  app  ", RedirectURI: C.LocalAdmin.Origin + "/sso/callback"}
}

func TestPlatformProviderStartup(t *testing.T) {
	p := platformFixture(t)
	t.Setenv("OIDC_ADMIN_SUBJECTS", "not-a-platform-grant")
	raw, _ := json.Marshal(p)
	if err := ApplyPlatformOIDC(raw); err != nil {
		t.Fatal(err)
	}
	if !EnterpriseEnabled() || C.OIDC.ClientSecret != "fixture-only" || C.OIDC.ClientID != "app" || len(C.OIDC.AdminSubjects) != 0 || OIDCManagementLock() != "" {
		t.Fatal("unexpected platform provider")
	}
	stored, _ := json.Marshal(C.OIDC.PublicSettings())
	if strings.Contains(string(stored), "fixture-only") || strings.Contains(string(stored), "admin_subjects") {
		t.Fatal("private settings in public representation")
	}
	p.Enable = false
	t.Setenv("OIDC_CLIENT_SECRET", "")
	raw, _ = json.Marshal(p)
	if err := ApplyPlatformOIDC(raw); err != nil || EnterpriseEnabled() || C.OIDC.ClientSecret != "" {
		t.Fatal("could not disable provider without secret")
	}
}

func TestPlatformProviderValidation(t *testing.T) {
	t.Run("secret missing", func(t *testing.T) {
		p := platformFixture(t)
		t.Setenv("OIDC_CLIENT_SECRET", "")
		if _, err := p.Config(); err == nil {
			t.Fatal("enabled without secret")
		}
	})
	for name, change := range map[string]func(*OIDCProviderSettings){
		"untrusted issuer": func(p *OIDCProviderSettings) { p.Issuer += "/other" },
		"origin":           func(p *OIDCProviderSettings) { p.RedirectURI = "https://other.invalid/sso/callback" },
		"scope":            func(p *OIDCProviderSettings) { p.Scopes = "openid offline_access" },
		"client":           func(p *OIDCProviderSettings) { p.ClientID = " " },
	} {
		t.Run(name, func(t *testing.T) {
			p := platformFixture(t)
			change(&p)
			raw, _ := json.Marshal(p)
			if ApplyPlatformOIDC(raw) == nil || EnterpriseEnabled() {
				t.Fatal("invalid provider accepted")
			}
		})
	}
}

func TestDeploymentPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, lock string
		setup      func(*testing.T)
	}{
		{"no local admin", "no_local_admin", func(*testing.T) { C.LocalAdmin.Enable = false }},
		{"other login", "sso", func(*testing.T) { C.SSO.Enable = true }},
		{"enabled in file", "deployment", func(*testing.T) { C.OIDC.Enable = true }},
		{"disabled in env", "deployment", func(t *testing.T) { t.Setenv("OIDC_ENABLE", "false") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := platformFixture(t)
			tc.setup(t)
			raw, _ := json.Marshal(p)
			if OIDCManagementLock() != tc.lock || ApplyPlatformOIDC(raw) != nil || C.OIDC.ClientID != "" {
				t.Fatal("deployment precedence not respected")
			}
		})
	}
}

func TestProviderExplicitHTTPSPort(t *testing.T) {
	p := platformFixture(t)
	C.LocalAdmin.Origin = "https://127.0.0.1"
	p.RedirectURI = "https://127.0.0.1:443/sso/callback"
	c, err := p.Config()
	if err != nil || c.RedirectURI != p.RedirectURI || c.SignedOutURI() != "https://127.0.0.1:443/sso/signed-out" {
		t.Fatal("registration must retain explicit port")
	}
	p.RedirectURI = "https://127.0.0.1:8443/sso/callback"
	if _, err := p.Config(); err == nil {
		t.Fatal("accepted different origin")
	}
}
