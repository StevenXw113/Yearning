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

package handler

import (
	"net/http"
	"slices"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
)

type groupBy struct {
	Source string `json:"source"`
	C      int    `json:"count"`
	Time   string `json:"time"`
	Type   string `json:"type"`
}

type bannerCount struct {
	User           int64                    `json:"user"`
	TotalOrder     []model.CoreTotalTickets `json:"total_order"`
	Order          int64                    `json:"order"`
	Query          int64                    `json:"query"`
	Source         int64                    `json:"source"`
	SelfDDL        int64                    `json:"self_ddl"`
	SelfDML        int64                    `json:"self_dml"`
	SelfAudit      int64                    `json:"self_audit"`
	SelfQuery      int64                    `json:"self_query"`
	WindowDays     int                      `json:"window_days"`
	Roles          []string                 `json:"roles"`
	PendingReviews []dashboardOrder         `json:"pending_reviews"`
	RecentChanges  []dashboardOrder         `json:"recent_changes"`
	RecentQueries  []dashboardOrder         `json:"recent_queries"`
}

// Only expose the fields used in the work list. Do not preload SQL or approval history.
type dashboardOrder struct {
	WorkID        string `json:"work_id"`
	Date          string `json:"date"`
	Text          string `json:"text"`
	Status        int    `json:"status"`
	Source        string `json:"source,omitempty"`
	RealName      string `json:"real_name,omitempty"`
	QueueState    string `json:"queue_state,omitempty"`
	NeedsDBAInput bool   `json:"needs_dba_input,omitempty"`
	SQLReady      bool   `json:"sql_ready,omitempty"`
}

const bannerWindowDays = 30
const dashboardFields = "work_id, date, status, IF(CHAR_LENGTH(`text`) > 160, CONCAT(LEFT(`text`, 160), '…'), `text`) AS `text`"
const changeFields = dashboardFields + ", source, real_name, queue_state, needs_dba_input, sql_ready"

func recentOrders(db *gorm.DB, fields string, rows *[]dashboardOrder) error {
	return db.Select(fields).Order("date DESC, id DESC").Limit(5).Find(rows).Error
}

func (b *bannerCount) loadWork(db *gorm.DB, username, since string) error {
	// Reuse the exact same scope for each count and its preview, including on case-insensitive databases.
	changes := db.Model(&model.CoreSqlOrder{}).Where("date >= ? AND username = ? AND BINARY username = ?", since, username, username).Session(&gorm.Session{})
	var counts struct{ SelfDDL, SelfDML int64 }
	if err := changes.Select("COUNT(IF(`type` = 0, 1, NULL)) AS self_ddl, COUNT(IF(`type` = 1, 1, NULL)) AS self_dml").Take(&counts).Error; err != nil {
		return err
	}
	b.SelfDDL, b.SelfDML = counts.SelfDDL, counts.SelfDML
	if err := recentOrders(changes, changeFields, &b.RecentChanges); err != nil {
		return err
	}
	queries := db.Model(&model.CoreQueryOrder{}).Where("date >= ? AND username = ? AND BINARY username = ?", since, username, username).Session(&gorm.Session{})
	if err := queries.Count(&b.SelfQuery).Error; err != nil {
		return err
	}
	if err := recentOrders(queries, dashboardFields, &b.RecentQueries); err != nil {
		return err
	}
	if !slices.Contains(b.Roles, permission.Approver) && !slices.Contains(b.Roles, permission.SystemAdmin) {
		return nil
	}
	pending := db.Model(&model.CoreSqlOrder{}).Where("date >= ? AND status = ? AND BINARY username <> ? AND FIND_IN_SET(BINARY ?, BINARY assigned) > 0", since, model.OrderStatusAuditing, username, username).Session(&gorm.Session{})
	if err := pending.Count(&b.SelfAudit).Error; err != nil {
		return err
	}
	return recentOrders(pending, changeFields, &b.PendingReviews)
}

func DashBanner(c yee.Context) error {
	db := model.DB()
	user := new(factory.Token).JwtParse(c)
	b := bannerCount{WindowDays: bannerWindowDays, Roles: permission.NewPermissionService(db).Roles(user.Username)}
	since := time.Now().AddDate(0, 0, 1-bannerWindowDays).Format("2006-01-02")
	if len(b.Roles) == 0 || b.loadWork(db, user.Username, since) != nil ||
		db.Model(model.CoreMember{}).Count(&b.User).Error != nil ||
		db.Model(model.CoreDataSource{}).Count(&b.Source).Error != nil ||
		db.Model(model.CoreTotalTickets{}).Where("id IN (?)", db.Model(model.CoreTotalTickets{}).Select("MAX(id)").Group("date")).Order("date desc").Limit(7).Find(&b.TotalOrder).Error != nil ||
		db.Model(model.CoreSqlOrder{}).Count(&b.Order).Error != nil ||
		db.Model(model.CoreQueryOrder{}).Count(&b.Query).Error != nil {
		return c.JSON(http.StatusInternalServerError, common.Resp{Code: 1500})
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(b))
}

func DashTop(c yee.Context) (err error) {
	var source []groupBy
	if err := model.DB().Model(model.CoreSqlOrder{}).Select("source, count(*) as c").Group("source").Order("c desc, source").Limit(10).Scan(&source).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, common.Resp{Code: 1500})
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(source))
}
