package factory

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"

	legacy "github.com/golang-jwt/jwt"
)

func TestLegacyFrameworkJWTUsesPatchedParser(t *testing.T) {
	key := []byte("isolated-compatibility-test-key")
	encode := base64.RawURLEncoding.EncodeToString
	unsigned := encode([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + encode([]byte(`{"sub":"compat"}`))
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(unsigned))
	token := unsigned + "." + encode(mac.Sum(nil))
	keyfunc := func(*legacy.Token) (any, error) { return key, nil }
	parsed, err := legacy.Parse(token, keyfunc)
	if err != nil || !parsed.Valid || parsed.Claims.(legacy.MapClaims)["sub"] != "compat" {
		t.Fatal("legacy framework dependency must remain compatible")
	}
	for _, invalid := range []string{"", strings.Repeat(".", 1<<20), token + ".extra", token[:len(token)-4]} {
		if parsed, err := legacy.Parse(invalid, keyfunc); err == nil || (parsed != nil && parsed.Valid) {
			t.Fatal("invalid legacy token accepted")
		}
	}
}
