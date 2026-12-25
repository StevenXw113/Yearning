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

package db

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"encoding/json"
	"errors"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log/slog"
	"net/http"
)

func SuperFetchSource(c yee.Context) (err error) {
	req := new(common.PageList[[]model.CoreDataSource])
	if err = c.Bind(req); err != nil {
		c.Logger().Error(err.Error())
		return
	}
	// 显式限定返回字段：不得把数据源口令与 TLS 私钥下发到前端
	req.Paging().Select("id,id_c,ip,port,username,source,is_query,flow_id,source_id,exclude_db_list,insulate_word_list,principal,db_type,rule_id,connection,auth_database,is_production,environment_tag").Query(
		common.AccordingToOrderIDC(req.Expr.IDC),
		accordingToSourceAddress(req.Expr.IP),
		common.AccordingToOrderType(req.Expr.IsQuery),
		common.AccordingToOrderSource(req.Expr.Source))
	return c.JSON(http.StatusOK, req.ToMessage())
}

func SuperDeleteSource(c yee.Context) (err error) {
	user := new(factory.Token).JwtParse(c).Username
	var saved model.CoreDataSource
	if err := model.DB().Where("source_id = ?", c.QueryParam("source_id")).Take(&saved).Error; err != nil || !canManageSource(user, &saved, &saved) {
		return c.JSON(200, common.ERR_COMMON_TEXT_MESSAGE("没有该数据源的维护权限"))
	}

	sourceId := c.QueryParam("source_id")

	tx := model.DB().Begin()
	if res := tx.Where("id = ? AND source_id = ? AND is_production = ? AND environment_tag = ?", saved.ID, sourceId, saved.IsProduction, saved.EnvironmentTag).Delete(&model.CoreDataSource{}); res.Error != nil || res.RowsAffected != 1 {
		tx.Rollback()
		c.Logger().Error("数据源删除失败或状态已变化")
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	if err := tx.Commit().Error; err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	slog.Info("datasource_changed", "actor", user, "action", "delete", "source_id", saved.SourceId, "production", model.ProtectedSource(&saved))
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_DATA_IS_DELETE)))
}

func ManageDBCreateOrEdit(c yee.Context) error {
	return manageDBCreateOrEdit(c, ConnTest)
}

func manageDBCreateOrEdit(c yee.Context, connect func(*model.CoreDataSource) error) (err error) {
	u := new(sourceMutation)
	if err = c.Bind(u); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	if err := validateConnection(&u.DB); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(err.Error()))
	}
	user := new(factory.Token).JwtParse(c).Username
	var saved *model.CoreDataSource
	if u.Tp == "edit" || u.Tp == "test" && u.DB.SourceId != "" {
		saved = &model.CoreDataSource{}
		if u.DB.SourceId == "" || model.DB().Where("source_id = ?", u.DB.SourceId).Take(saved).Error != nil {
			return c.JSON(200, common.ERR_COMMON_TEXT_MESSAGE("数据源不存在或已变化"))
		}
	}
	if !canManageSource(user, saved, &u.DB) {
		return c.JSON(200, common.ERR_COMMON_TEXT_MESSAGE("仅系统管理员可维护数据源"))
	}
	if err := validateTarget(saved, &u.DB, u); err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	if model.ConflictingTestSource(&u.DB) {
		return c.JSON(200, common.ERR_COMMON_TEXT_MESSAGE("test 标签与生产保护冲突"))
	}
	switch u.Tp {
	case "edit":
		resp := SuperEditSource(&u.DB, u.tls, saved)
		logSourceChange(resp, user, "edit", &u.DB)
		return c.JSON(http.StatusOK, resp)
	case "create":
		resp := SuperCreateSource(&u.DB)
		logSourceChange(resp, user, "create", &u.DB)
		return c.JSON(http.StatusOK, resp)
	case "test":
		if err := prepareConnectionTest(u); err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(err.Error()))
		}
		if err := connect(&u.DB); err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(connectionTestError(err, &u.DB)))
		}
		return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.CONN_TEST_SUCCESS)))
	}
	return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
}

func logSourceChange(resp common.Resp, user, action string, s *model.CoreDataSource) {
	if resp.Code == 1200 {
		slog.Info("datasource_changed", "actor", user, "action", action, "source_id", s.SourceId, "production", model.ProtectedSource(s), "flow", s.FlowID, "purpose", s.IsQuery)
	}
}
func canManageSource(user string, old, next *model.CoreDataSource) bool {
	if user == "" || next == nil {
		return false
	}
	return permission.IsSuperUser(user) && (old == nil || model.ProtectedSource(old) || !model.ProtectedSource(next))
}

// Lock the template until the binding commits, serializing edits and deletion.
func validateEnvironment(tx *gorm.DB, s *model.CoreDataSource) error {
	if model.ConflictingTestSource(s) {
		return errors.New("test 标签与生产保护冲突")
	}
	if model.TestChangeExempt(s) || s.FlowID <= 0 && (!model.ProtectedSource(s) || s.IsQuery == 1) {
		return nil
	}
	var tpl model.CoreWorkflowTpl
	if s.FlowID <= 0 || tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id,steps,production,draft").Where("id = ?", s.FlowID).First(&tpl).Error != nil {
		return errors.New("请选择有效的审批流程")
	}
	if tpl.Draft {
		return errors.New("流程尚未配置处理人，请先完成流程配置")
	}
	if !model.ProtectedSource(s) {
		if tpl.Production {
			return errors.New("生产专用流程不能绑定非生产源")
		}
		return nil
	}
	if s.IsQuery == 1 {
		return nil
	}
	if !tpl.Production {
		return errors.New("生产变更请选择生产审批模板")
	}
	var steps []json.RawMessage
	if json.Unmarshal(tpl.Steps, &steps) != nil || len(steps) != 2 {
		return errors.New("生产源仅允许绑定提交和审批角色审批两步模板")
	}
	return nil
}
