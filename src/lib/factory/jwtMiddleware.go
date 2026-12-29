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
	"Yearning-go/src/lib/sso"
	"net/http"

	"github.com/cookieY/yee"
)

const authContextKey = "auth"
const bearerScheme = "Bearer"

// JwtMiddleware 校验 HTTP 或 WebSocket 会话。平台不可用时返回 503，避免前端按 401 登出。
func JwtMiddleware(signingKey interface{}) yee.HandlerFunc {
	return func(c yee.Context) (err error) {
		auth := c.Request().Header.Get(yee.HeaderAuthorization)
		if len(auth) > len(bearerScheme) && auth[:len(bearerScheme)] == bearerScheme {
			auth = auth[len(bearerScheme)+1:]
		} else if wsProto := c.Request().Header.Get(yee.HeaderSecWebSocketProtocol); wsProto != "" {
			auth = wsProto
		} else {
			return c.JSON(http.StatusBadRequest, "missing or malformed jwt")
		}
		token, perr := requestToken(auth, signingKey, c.Request())
		if perr == sso.ErrActivityRequired {
			return c.JSON(http.StatusUnauthorized, map[string]string{"error": "activity_required"})
		}
		if perr == sso.ErrUnavailable {
			return c.JSON(http.StatusServiceUnavailable, "SSO unavailable")
		}
		if perr != nil || token == nil || !token.Valid {
			return c.JSON(http.StatusUnauthorized, "invalid or expired jwt")
		}
		c.Put(authContextKey, token)
		return
	}
}
