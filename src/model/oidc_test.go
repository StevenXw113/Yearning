package model

import "testing"

func TestConfigureOIDC(t *testing.T) {
	old := C
	defer func() { C = old }()
	for _, v := range []string{"ENABLE", "AUTO_LOGIN", "CLIENT_ID", "ISSUER", "REDIRECT_URI", "AUTH_METHOD", "SCOPES", "ADMIN_SUBJECTS", "DISPLAY_NAME", "CLIENT_SECRET"} {
		t.Setenv("OIDC_"+v, "")
	}
	cfg := OIDCConfig{Enable: true, Issuer: "https://identity.example.invalid", ClientID: "fixture", RedirectURI: "https://yearning.example.invalid/sso/callback"}
	C = Config{OIDC: cfg}
	if configureOIDC() == nil {
		t.Fatal("accepted missing secret")
	}
	t.Setenv("OIDC_CLIENT_SECRET", "fixture-only")
	cases := []struct {
		name  string
		alter func(*OIDCConfig)
	}{
		{"HTTP callback", func(c *OIDCConfig) { c.RedirectURI = "http://localhost:8000/sso/callback" }},
		{"hash callback", func(c *OIDCConfig) { c.RedirectURI += "#login" }},
		{"discovery as issuer", func(c *OIDCConfig) { c.Issuer += "/.well-known/openid-configuration" }},
		{"trailing slash", func(c *OIDCConfig) { c.Issuer += "/" }},
		{"SDK URL", func(c *OIDCConfig) { c.Issuer += "/api/sso/v1" }},
		{"no openid", func(c *OIDCConfig) { c.Scopes = "profile" }},
		{"unsupported scope", func(c *OIDCConfig) { c.Scopes = "openid offline_access" }},
		{"invalid method", func(c *OIDCConfig) { c.AuthMethod = "auto" }},
	}
	for _, tt := range cases {
		C.OIDC = cfg
		tt.alter(&C.OIDC)
		if configureOIDC() == nil {
			t.Fatalf("accepted %s", tt.name)
		}
	}
	C.OIDC = cfg
	C.SSO.Enable = true
	if configureOIDC() == nil {
		t.Fatal("accepted both protocols")
	}
	C.SSO.Enable = false
	t.Setenv("OIDC_AUTO_LOGIN", "invalid")
	if configureOIDC() == nil {
		t.Fatal("accepted invalid auto login")
	}
	t.Setenv("OIDC_AUTO_LOGIN", "true")
	t.Setenv("OIDC_AUTH_METHOD", "client_secret_post")
	t.Setenv("OIDC_ADMIN_SUBJECTS", "001x,90071992547409931234567890")
	if err := configureOIDC(); err != nil {
		t.Fatal(err)
	}
	if !C.OIDC.AutoLogin || C.OIDC.SignedOutURI() != "https://yearning.example.invalid/sso/signed-out" || C.OIDC.AuthMethod != "client_secret_post" || C.OIDC.AdminSubjects[0] != "001x" {
		t.Fatal("invalid effective configuration")
	}
	a := OIDCSubject("001x")
	C.OIDC.Issuer += "/another"
	if a == OIDCSubject("001x") || OIDCSubject("001x") == OIDCSubject("1x") {
		t.Fatal("collapsed subject namespace")
	}
}
