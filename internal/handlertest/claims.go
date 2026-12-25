// Package handlertest provides fixture identities for handler unit tests only.
// Real middleware is covered separately by the end-to-end SSO tests.
package handlertest

import (
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"github.com/golang-jwt/jwt/v5"
	"strings"
)

func Claims(c yee.Context) error {
	raw := strings.TrimPrefix(c.Request().Header.Get("Authorization"), "Bearer ")
	token, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return model.JwtSigningKey(), nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil {
		return c.String(401, "invalid test fixture")
	}
	c.Put("auth", token)
	return nil
}
