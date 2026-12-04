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

package login

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"

	"errors"
	"github.com/cookieY/yee"
	"net/http"
)

type loginForm struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func UserGeneralLogin(c yee.Context) (err error) {
	u := new(loginForm)
	if err = c.Bind(u); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	key := clientKey(c, u.Username)
	if isLocked(key) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_LOGIN_TOO_MANY_ATTEMPTS)))
	}
	var account model.CoreAccount
	if err := model.DB().Where("username = ?", u.Username).First(&account).Error; err == nil {
		if account.Username != u.Username {
			recordFailure(key)
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(errors.New(i18n.DefaultLang.Load(i18n.ER_LOGIN))))
		}
		if factory.DjangoCheckPassword(&account, u.Password) {
			resetAttempts(key)
			// MFA 启用：第一步到此为止，只发 5 分钟的 mfa ticket，
			// 前端带动态码调 /api/v4/auth/mfa 换正式 JWT（两步验证）
			if account.MfaEnabled == 1 {
				ticket, terr := mfaTicket(u.Username)
				if terr != nil {
					c.Logger().Error(terr.Error())
					return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(terr))
				}
				return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{
					"mfa_required": true,
					"ticket":       ticket,
					"user":         u.Username,
				}))
			}
			token, tokenErr := factory.JwtAuth(factory.Token{
				Username: u.Username,
				RealName: account.RealName,
				IsRecord: account.IsRecorder == 1,
			})

			if tokenErr != nil {
				c.Logger().Error(tokenErr.Error())
				return tokenErr
			}
			dataStore := map[string]interface{}{
				"token":     token,
				"real_name": account.RealName,
				"user":      account.Username,
				"is_record": account.IsRecorder,
			}
			return c.JSON(http.StatusOK, common.SuccessPayload(dataStore))
		}

	}
	recordFailure(key)
	return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(errors.New(i18n.DefaultLang.Load(i18n.ER_LOGIN))))

}
