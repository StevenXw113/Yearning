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
	"gorm.io/gorm"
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
	err = model.DB().Where("username = ?", u.Username).First(&account).Error
	if err != nil || account.Username != u.Username || !factory.DjangoCheckPassword(&account, u.Password) {
		recordFailure(key)
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(errors.New(i18n.DefaultLang.Load(i18n.ER_LOGIN))))
	}
	token, err := signLogin(&account, "")
	if err != nil {
		c.Logger().Error(err.Error())
		return err
	}
	resetAttempts(key)
	return c.JSON(http.StatusOK, common.SuccessPayload(loginPayload(&account, token)))
}

func signLogin(account *model.CoreAccount, sessionKey string) (string, error) {
	return factory.JwtAuth(factory.Token{
		Username: account.Username, RealName: account.RealName,
		IsRecord: account.IsRecorder == 1, SSOSession: sessionKey,
	})
}

func loginPayload(account *model.CoreAccount, token string) map[string]any {
	return map[string]any{
		"token": token, "user": account.Username, "real_name": account.RealName, "is_record": account.IsRecorder,
	}
}

func UserRegister(c yee.Context) (err error) {
	if !model.GloOther.Load().Register {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(errors.New(i18n.DefaultLang.Load(i18n.ER_REGISTER))))
	}
	u := new(model.CoreAccount)
	if err = c.Bind(u); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	var unique model.CoreAccount
	lookupErr := model.DB().Where("username = ?", u.Username).Select("username").First(&unique).Error
	if lookupErr == nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_USER_ALREADY_EXISTS)))
	}
	if !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(lookupErr))
	}
	if u.Password == "" {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("密码不能为空"))
	}
	account := model.CoreAccount{
		Username: u.Username, RealName: u.RealName,
		Password:   factory.DjangoEncrypt(u.Password, string(factory.GetRandom())),
		Department: u.Department, Email: u.Email, IsRecorder: 2,
	}
	if err := model.CreateAccount(&account); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_REGISTRATION_SUCCESS)))
}
