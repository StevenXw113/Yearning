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
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"errors"
)

func signLogin(account *model.CoreMember, sessionKey string) (string, error) {
	if account.Disabled || sessionKey == "" {
		return "", errors.New("平台账号已停用")
	}
	return factory.JwtAuth(factory.Token{
		MemberID: account.ID, Username: account.Username, RealName: account.RealName,
		SSOSession: sessionKey, SessionVersion: account.SessionVersion,
	})
}

func loginPayload(account *model.CoreMember, token string) map[string]any {
	return map[string]any{
		"token": token, "user": account.Username, "real_name": account.RealName,
	}
}
