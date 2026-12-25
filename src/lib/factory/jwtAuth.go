// Copyright 2019 HenryYee.
//
// Licensed under the AGPL, Version 3.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//    https://www.gnu.org/licenses/agpl-3.0.en.html
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// See the License for the specific language governing permissions and
// limitations under the License.

package factory

import (
	"Yearning-go/src/lib/localadmin"
	"Yearning-go/src/lib/sso"
	"Yearning-go/src/model"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/cookieY/yee"
	jwt "github.com/golang-jwt/jwt/v5"
)

type Token struct {
	MemberID       uint
	Username       string
	RealName       string
	SSOSession     string
	LocalSession   string
	SessionVersion uint
}

// JwtAuth 签发登录令牌（HS256，8 小时）。
func JwtAuth(h Token) (t string, err error) {
	claims := jwt.MapClaims{
		"name":            h.Username,
		"member_id":       h.MemberID,
		"session_version": h.SessionVersion,
		"real_name":       h.RealName,
		"iat":             time.Now().Unix(),
		"exp":             time.Now().Add(time.Hour * 8).Unix(),
	}
	if h.LocalSession != "" {
		claims["local"] = h.LocalSession
		claims["exp"] = time.Now().Add(localadmin.Lifetime).Unix()
	} else if h.SSOSession != "" {
		claims["sso"] = h.SSOSession
	}
	t, err = jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(model.JwtSigningKey())
	if err != nil {
		return "", errors.New("JWT Generate Failure")
	}
	return t, nil
}

// JwtParse 从中间件已验证的会话中读取身份。
func (h *Token) JwtParse(c yee.Context) *Token {
	user, ok := c.Get(authContextKey).(*jwt.Token)
	if !ok || user == nil || !user.Valid {
		return h
	}
	claims, ok := user.Claims.(jwt.MapClaims)
	if !ok {
		return h
	}
	if v, ok := claims["name"].(string); ok {
		h.Username = v
	}
	if v, ok := claims["real_name"].(string); ok {
		h.RealName = v
	}
	return h
}

func parseSessionToken(raw string, signingKey interface{}, r *http.Request) (*jwt.Token, error) {
	kind, session, paired := strings.Cut(raw, ".")
	if !paired || session == "" || r == nil {
		return nil, sso.ErrInvalid
	}
	cookieName := sso.CookieName
	switch kind {
	case "sso":
		if !model.EnterpriseEnabled() {
			return nil, sso.ErrInvalid
		}
	case "local":
		if !localadmin.Allowed(r) {
			return nil, sso.ErrInvalid
		}
		cookieName = localadmin.CookieName
	default:
		return nil, sso.ErrInvalid
	}
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return nil, sso.ErrInvalid
	}
	raw = cookie.Value
	token, err := jwt.Parse(raw, func(token *jwt.Token) (interface{}, error) {
		return signingKey, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	if token == nil || !token.Valid {
		return nil, errors.New("invalid session jwt")
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errors.New("invalid session jwt claims")
	}
	username, ok := claims["name"].(string)
	if !ok || username == "" {
		return nil, errors.New("missing session jwt username")
	}
	if claims[kind] != session || (kind == "local") != (username == model.LocalAdminUsername) {
		return nil, sso.ErrInvalid
	}
	return token, nil
}

func requestToken(raw string, signingKey interface{}, r *http.Request) (*jwt.Token, error) {
	token, err := parseSessionToken(raw, signingKey, r)
	if err != nil {
		return nil, err
	}
	claims := token.Claims.(jwt.MapClaims)
	uid, _ := claims["member_id"].(float64)
	version, ok := claims["session_version"].(float64)
	name, _ := claims["name"].(string)
	db := model.DB()
	if !ok || db == nil || uid <= 0 || name == "" {
		return nil, sso.ErrInvalid
	}
	var member model.CoreMember
	if err := db.WithContext(r.Context()).Select("id,username,disabled,session_version,subject,sso_user_id").Where("username=?", name).Take(&member).Error; err != nil || member.Disabled || member.Username != name || float64(member.ID) != uid || float64(member.SessionVersion) != version {
		return nil, sso.ErrInvalid
	}
	if name == model.LocalAdminUsername {
		key, _ := claims["local"].(string)
		if !member.IsLocalAdmin() || !localadmin.Valid(key) {
			return nil, sso.ErrInvalid
		}
		return token, nil
	}
	session := claims["sso"].(string)
	if err := sso.Check(r.Context(), session, r.Header.Get("X-Yearning-Activity") == "1"); err != nil {
		return nil, err
	}
	return token, nil
}

// Logout must also work when the platform check endpoint is unavailable.
func LogoutKey(r *http.Request, kind string) (string, error) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return "", sso.ErrInvalid
	}
	token, err := parseSessionToken(raw, model.JwtSigningKey(), r)
	if err != nil {
		return "", err
	}
	key, ok := token.Claims.(jwt.MapClaims)[kind].(string)
	if !ok {
		return "", sso.ErrInvalid
	}
	return key, nil
}

func WsRequestToken(r *http.Request) (*jwt.Token, error) {
	return requestToken(r.Header.Get(yee.HeaderSecWebSocketProtocol), model.JwtSigningKey(), r)
}
