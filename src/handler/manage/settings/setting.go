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
	"Yearning-go/src/model"
	"encoding/json"
	"errors"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/http"
	"time"
)

type set struct {
	Message model.Message `json:"message"`
	Other   model.Other   `json:"other"`
	Brand   model.Brand   `json:"brand"`
}

type delOrder struct {
	Date []string `json:"date"`
	Tp   *bool    `json:"tp"`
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
		if problem := resolveNotificationSecrets(u.Message, *model.GloMessage.Load(), ""); problem != 0 {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(problem)))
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

type cleanupCounts struct {
	Matched int64 `json:"matched"`
	Skipped int64 `json:"skipped"`
}

type cleanupOrder struct {
	ID     uint
	WorkId string
}

func PreviewOrderCleanup(c yee.Context) error { return orderCleanup(c, true) }
func SuperDelOrder(c yee.Context) error       { return orderCleanup(c, false) }

func (u delOrder) valid() bool {
	if u.Tp == nil || len(u.Date) != 2 || u.Date[0] > u.Date[1] {
		return false
	}
	for _, date := range u.Date {
		const format = "2006-01-02 15:04"
		if parsed, err := time.Parse(format, date); err != nil || parsed.Format(format) != date {
			return false
		}
	}
	return true
}

func orderCleanup(c yee.Context, preview bool) error {
	u := new(delOrder)
	if err := c.Bind(u); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}

	if !u.valid() {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}
	var counts cleanupCounts
	err := model.DB().WithContext(c.Request().Context()).Transaction(func(tx *gorm.DB) error {
		return cleanupOrders(tx, *u, preview, &counts)
	})
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_DATABASE_CONNECTION_FAILED)))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(counts))
}

// Preview is advisory. Select again under lock before deleting any live data;
// archive tables have their own retention policy and are never touched here.
func cleanupOrders(tx *gorm.DB, u delOrder, preview bool, counts *cleanupCounts) error {
	var parent any = &model.CoreSqlOrder{}
	children := []any{&model.CoreRollback{}, &model.CoreSqlRecord{}, &model.CoreOrderComment{}, &model.CoreWorkflowDetail{}, &model.CoreOrderRelevant{}, &model.CoreSqlRevision{}}
	if *u.Tp {
		parent = &model.CoreQueryOrder{}
		children = []any{&model.CoreQueryRecord{}}
	}
	rows := tx.Model(parent).Where("`date` >= ? AND `date` <= ?", u.Date[0], u.Date[1])
	var total int64
	if err := rows.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return err
	}
	rows = rows.Where("TRIM(work_id) <> ''")
	if *u.Tp {
		// Closed or rejected only; applications and active query sessions must survive.
		rows = rows.Where("status IN ?", []int{3, 4})
	} else {
		rows = rows.Where(model.NoActiveBatch).Where("status IN ? AND queue_state NOT IN ?", model.OrderTerminalStatuses, model.OrderProtectedQueueStates)
	}
	if preview {
		if err := rows.Count(&counts.Matched).Error; err != nil {
			return err
		}
		counts.Skipped = total - counts.Matched
		return nil
	}
	var selected []cleanupOrder
	if err := rows.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "work_id").Find(&selected).Error; err != nil {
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
		result := tx.Where("id IN ?", ids).Delete(parent)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(n) {
			return errors.New("工单清理数量不一致")
		}
		counts.Matched += result.RowsAffected
		selected = selected[n:]
	}
	counts.Skipped = max(0, total-counts.Matched)
	return nil
}
