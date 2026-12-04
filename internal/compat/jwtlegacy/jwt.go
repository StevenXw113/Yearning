// Package jwt provides the legacy Yee middleware's API using the patched v4
// implementation. Application authentication uses jwt/v5 directly.
package jwt

import maintained "github.com/golang-jwt/jwt/v4"

type Claims = maintained.Claims
type Keyfunc = maintained.Keyfunc
type Token = maintained.Token
type MapClaims = maintained.MapClaims

var Parse = maintained.Parse
var ParseWithClaims = maintained.ParseWithClaims
