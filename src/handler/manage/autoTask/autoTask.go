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

package autoTask

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"net/http"
)

// Only send selection metadata. The same policy applies again at save and dispatch.
func SuperAutoTaskSources(c yee.Context) error {
	var rows []model.CoreDataSource
	if err := model.DB().Select("source_id,source,id_c,db_type,is_query,environment_tag,is_production").Order("id_c,source,source_id").Find(&rows).Error; err != nil {
		return taskError(c, err)
	}
	choices := make([]map[string]any, 0, len(rows))
	for i := range rows {
		s := &rows[i]
		if dbengine.AutoTaskSource(s) && s.IDC != "" {
			choices = append(choices, map[string]any{"source_id": s.SourceId, "source": s.Source, "idc": s.IDC, "db_type": s.DBType})
		}
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(choices))
}

func SuperFetchAutoTaskList(c yee.Context) error {
	var input taskSearch
	if c.Bind(&input) != nil || !input.valid() {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	result, err := input.list(model.DB())
	if err != nil {
		return taskError(c, err)
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]any{"page": result.Page, "data": result.Data, "operations": dbengine.TaskOperations()}))
}

func taskError(c yee.Context, err error) error {
	c.Logger().Error(err.Error())
	return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("自动化任务操作失败，请刷新后重试"))
}

func SuperDeleteAutoTask(c yee.Context) error {
	id := c.QueryParam("task_id")
	if id == "" {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	res := model.DB().Where("task_id = ?", id).Delete(&model.CoreAutoTask{})
	if res.Error != nil {
		return taskError(c, res.Error)
	}
	if res.RowsAffected == 0 {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("任务不存在，请刷新列表"))
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_DATA_IS_DELETE)))
}

func SuperAutoTaskCreateOrEdit(c yee.Context) error {
	input := newTaskInput()
	if c.Bind(&input) != nil || !input.valid() {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	supported, err := input.supported(model.DB())
	if err != nil {
		return taskError(c, err)
	}
	if !supported {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("该数据源不支持此自动化操作，请核对环境、连接用途和操作类型"))
	}
	created := input.Tp == "curd" && input.Task.TaskId == ""
	if err := input.save(model.DB()); err != nil {
		return taskError(c, err)
	}
	msg := i18n.EDIT_MESSAGE_SUCCESS
	if created {
		msg = i18n.CREATE_MESSAGE_SUCCESS
	} else if input.Tp == "active" {
		msg = i18n.EDIT_MESSAGE_ACTIVE
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(msg)))
}
