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

package settings

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/pusher"
	"Yearning-go/src/model"
	"encoding/json"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/http"
)

type set struct {
	Message model.Message `json:"message"`
	Other   model.Other   `json:"other"`
	Brand   model.Brand   `json:"brand"`
}

type delOrder struct {
	Date []string `json:"date"`
	Tp   bool     `json:"tp"`
}

// maskSensitive 清空设置里的凭据字段，避免明文口令出现在响应体中
func maskSensitive(u *set) {
	u.Message.Password = ""
	u.Message.Key = ""
}

func SuperFetchSetting(c yee.Context) (err error) {

	var k model.CoreGlobalConfiguration

	if err := model.DB().Select("message,other,brand").First(&k).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}

	s := set{Message: model.Message{}, Other: model.Other{}}
	_ = k.Message.UnmarshalToJSON(&s.Message)
	_ = k.Other.UnmarshalToJSON(&s.Other)
	s.Brand = model.Brand{ProductName: model.DefaultProductName}
	if k.Brand != nil {
		if err := k.Brand.UnmarshalToJSON(&s.Brand); err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
	}
	if s.Brand.ProductName == "" {
		s.Brand.ProductName = model.DefaultProductName
	}
	s.Other.RiskPolicy = s.Other.RiskPolicy.Defaults()
	maskSensitive(&s)

	return c.JSON(http.StatusOK, common.SuccessPayload(s))
}

func SuperSaveSetting(c yee.Context) (err error) {

	// A section omitted by the editor must not be written or trigger its side effects.
	var u struct {
		Message *model.Message `json:"message"`
		Other   *model.Other   `json:"other"`
	}
	if err = c.Bind(&u); err != nil || (u.Message == nil && u.Other == nil) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	var changes model.CoreGlobalConfiguration
	if u.Message != nil {
		previous := model.GloMessage.Load()
		if u.Message.Password == "" {
			u.Message.Password = previous.Password
		}
		if u.Message.Key == "" {
			u.Message.Key = previous.Key
		}
		changes.Message, _ = json.Marshal(u.Message)
	}
	if u.Other != nil {
		u.Other.RiskPolicy = u.Other.RiskPolicy.Defaults()
		if !u.Other.RiskPolicy.Valid() {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("风险策略无效：高风险阈值应小于极高风险阈值"))
		}
		changes.Other, _ = json.Marshal(u.Other)
	}
	db := model.DB().WithContext(c.Request().Context())
	err = db.Transaction(func(tx *gorm.DB) error {
		if u.Other != nil && !u.Other.Query && model.GloOther.Load().Query {
			if err := tx.Model(model.CoreQueryOrder{}).Where("`status` in (?)", []int{1, 2}).Updates(&model.CoreQueryOrder{Status: 3}).Error; err != nil {
				return err
			}
		}
		return tx.Model(model.CoreGlobalConfiguration{}).Where("1=1").Updates(&changes).Error
	})
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if u.Other != nil {
		model.GloOther.Store(u.Other)
	}
	if u.Message != nil {
		model.GloMessage.Store(u.Message)
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_DATA_IS_EDIT)))
}

func SuperTestSetting(c yee.Context) (err error) {

	el := c.QueryParam("test")
	u := new(set)
	if err = c.Bind(u); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}

	switch el {
	case "mail":
		go pusher.SendMail(u.Message.ToUser, u.Message, pusher.TemoplateTestMail)
		return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.MAIL_TEST)))
	case "ding":
		go pusher.PusherMessages(u.Message, pusher.Commontext)
		return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.WEBHOOK_TEST)))
	}
	return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
}

func SuperDelOrder(c yee.Context) (err error) {
	u := new(delOrder)
	if err := c.Bind(u); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}

	if len(u.Date) != 2 {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}
	// Keep maintenance writes inside the tracked HTTP request. Never report
	// success before commit or leave an untracked writer after primary handoff.
	err = model.DB().WithContext(c.Request().Context()).Transaction(func(tx *gorm.DB) error {
		var parent any = &model.CoreSqlOrder{}
		children := []any{&model.CoreRollback{}, &model.CoreSqlRecord{}}
		if u.Tp {
			parent = &model.CoreQueryOrder{}
			children = []any{&model.CoreQueryRecord{}}
		}
		rows := tx.Model(parent).Clauses(clause.Locking{Strength: "UPDATE"}).Where("`date` >= ? and `date` <= ?", u.Date[0], u.Date[1])
		if !u.Tp {
			rows = rows.Where(model.NoActiveBatch).Where("status IN ? AND queue_state NOT IN ?", model.OrderTerminalStatuses, []string{"queued", "claimed", "running", "cancelling", "unknown"})
		}
		var selected []struct {
			ID     uint
			WorkId string
		}
		if err := rows.Select("id", "work_id").Find(&selected).Error; err != nil {
			return err
		}
		for len(selected) > 0 {
			n := min(500, len(selected))
			ids, workIDs := make([]uint, n), make([]string, n)
			for i, row := range selected[:n] {
				ids[i], workIDs[i] = row.ID, row.WorkId
			}
			for _, table := range children {
				if err := tx.Where("work_id IN ?", workIDs).Delete(table).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("id IN ?", ids).Delete(parent).Error; err != nil {
				return err
			}
			selected = selected[n:]
		}
		return nil
	})
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_DATABASE_CONNECTION_FAILED)))
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_ORDER_IS_DELETE)))
}
