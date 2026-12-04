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
	"github.com/cookieY/yee"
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
	if !new(factory.Token).JwtParse(c).IsAdmin() {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}

	var k []model.CoreRoleGroup

	sourceId := c.QueryParam("source_id")

	model.DB().Find(&k)

	tx := model.DB().Begin()
	if er := tx.Where("source_id =?", sourceId).Delete(&model.CoreDataSource{}).Error; er != nil {
		tx.Rollback()
		c.Logger().Error(er.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	for i := range k {
		b, err := factory.MultiArrayRemove(k[i].Permissions, []string{"ddl_source", "dml_source", "query_source"}, sourceId)
		if err != nil {
			return c.JSON(http.StatusOK, err)
		}
		if e := tx.Model(&model.CoreRoleGroup{}).Where("id =?", k[i].ID).Updates(model.CoreRoleGroup{Permissions: b}).Error; e != nil {
			tx.Rollback()
			c.Logger().Error(e.Error())
		}
	}

	tx.Commit()
	permission.InvalidateAll()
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
	switch u.Tp {
	case "edit":
		resp := SuperEditSource(&u.DB, u.tls)
		permission.InvalidateAll() // 数据源增删影响超管的全量权限列表（缓存）
		return c.JSON(http.StatusOK, resp)
	case "create":
		resp := SuperCreateSource(&u.DB)
		permission.InvalidateAll()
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
