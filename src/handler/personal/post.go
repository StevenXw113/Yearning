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

package personal

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/handler/manage/flow"
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/pusher"
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"

	"errors"
	"fmt"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"time"
)

func Post(c yee.Context) (err error) {
	switch c.Params("tp") {
	case "post":
		return sqlOrderPost(c)
	case "batch":
		// 项目级工单（批量提交）
		return BatchOrderPost(c)
	default:
		return c.String(http.StatusNotFound, "")
	}
}

func sqlOrderPost(c yee.Context) (err error) {
	order := new(model.CoreSqlOrder)
	user := new(factory.Token).JwtParse(c).Username
	if err = c.Bind(order); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}

	if !permission.NewPermissionService(model.DB()).Equal(&permission.Control{User: user, Kind: order.Type, SourceId: order.SourceId, WorkId: order.WorkId}) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(fmt.Errorf(i18n.DefaultLang.Load(i18n.ER_USER_NO_PERMISSION), user, order.SourceId)))
	}
	_, err = prepareSQLOrder(model.DB(), order, c)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	err = model.DB().Transaction(func(tx *gorm.DB) error {
		return persistSQLOrder(tx, order, user)
	})
	if err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	// 提交通知在持久工单与自动执行意图提交后发送。
	notifySubmission(order)

	message := i18n.ORDER_POST_SUCCESS
	if order.TestExempt {
		message = i18n.ORDER_POST_QUEUED
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(message)))
}

// persistSQLOrder keeps the order, display number and workflow evidence atomic.
func persistSQLOrder(tx *gorm.DB, order *model.CoreSqlOrder, user string) error {
	order.ID = 0
	// Only BatchOrderPost can assign project membership.
	order.BatchId = ""
	if err := tx.Create(order).Error; err != nil {
		return err
	}
	order.WorkId = factory.OrderNo(order.ID, 0)
	order.GroupKey = order.WorkId
	if err := tx.Model(order).Updates(map[string]interface{}{
		"work_id": order.WorkId, "group_key": order.GroupKey,
	}).Error; err != nil {
		return err
	}
	if err := insertExampleSQLRevision(tx, order); err != nil {
		return err
	}
	if err := tx.Create(&model.CoreWorkflowDetail{
		WorkId: order.WorkId, Username: user,
		Action: i18n.DefaultLang.Load(i18n.INFO_SUBMITTED),
		Time:   time.Now().Format("2006-01-02 15:04"),
	}).Error; err != nil {
		return err
	}
	if err := insertOrderRelevants(tx, order.WorkId, order.Relevant); err != nil {
		return err
	}
	return queueAutoTask(tx, order, order.QueueStep)
}

func prepareSQLOrder(db *gorm.DB, order *model.CoreSqlOrder, y yee.Context) (int, error) {
	return prepareChange(db, order, y, false)
}

func prepareChange(db *gorm.DB, order *model.CoreSqlOrder, y yee.Context, project bool) (length int, err error) {
	order.QueueState, order.QueueReason, order.QueueActor, order.QueueOwner, order.QueueHash, order.QueueAfter = "", "", "", "", "", ""
	order.QueueAt, order.QueueLimit, order.QueueStep = 0, 0, 0
	if order.Type != vars.DDL && order.Type != vars.DML {
		return 0, errors.New("变更工单类型必须为 DDL 或 DML")
	}
	user := new(factory.Token).JwtParse(y)
	order.Username = user.Username
	order.ChangeReview = model.ChangeReview{}
	order.ProductionApprover, order.ApprovedDigest, order.SourceRevision, order.ApprovedUntil = "", "", "", 0
	order.ExecutionAuthorization = nil
	var flowId model.CoreDataSource
	if err := db.Where("source_id = ?", order.SourceId).First(&flowId).Error; err != nil {
		return 0, errors.New("工单数据源不存在或读取失败")
	}
	if model.ConflictingTestSource(&flowId) {
		return 0, errors.New("测试环境与生产保护冲突，请修正数据源配置")
	}
	production := model.ProtectedSource(&flowId)
	if production {
		if !permission.NewPermissionService(db).CanSubmitProduction(order.Username, &flowId) {
			return 0, errors.New("当前账号或数据源不支持生产提单")
		}
		if order.NeedsDBAInput {
			return 0, errors.New("生产变更须由开发提交完整可执行内容")
		}
		order.Delay = "manual"
	}
	order.SourceRevision = model.SourceRevision(&flowId)
	if flowId.IsQuery == 1 {
		return 0, errors.New("只读数据源不支持提交变更")
	}
	if project {
		if flowId.DBType != 0 {
			order.Backup = 0
		}
		if order.Type != vars.DML || (flowId.DBType != 0 && flowId.DBType != model.DBTypePostgreSQL) {
			order.TxMode = 0
		}
	}
	if project && model.IsTestEnvironment(&flowId) {
		return 0, errors.New("该数据源仅支持单库工单")
	}
	if model.TestChangeExempt(&flowId) && order.NeedsDBAInput {
		return 0, errors.New("测试数据源不接受待补充工单，请填写完整 SQL 后提交并执行")
	}
	if err := initializeSQLPreparation(order, &flowId); err != nil {
		return 0, err
	}
	if err := audit.ValidateDDLMethod(order, &flowId); err != nil {
		return 0, err
	}
	if order.NeedsDBAInput {
		if err := markDBAApproval(order, flowId.DBType); err != nil {
			return 0, err
		}
		if err := dbengine.BindChange(order, &flowId); err != nil {
			return 0, err
		}
	} else {
		resetDBAApproval(order)
		if err := audit.CheckChange(y.Request().Context(), order, &flowId); err != nil {
			return 0, err
		}
	}
	if production && order.RequiresDBAApproval {
		return 0, errors.New("此操作仍受引擎强制保护，当前生产流程不支持该操作")
	}
	if order.RequiresDBAApproval {
		order.DBAApprovalStatus = "pending"
	}
	if order.DDLMethod == "" {
		order.DDLMethod = model.DDLMethodNative
	}
	order.OSCInfo = ""
	order.Source, order.IDC = flowId.Source, flowId.IDC
	// 工单编号由自增 id 生成，见 factory.OrderNo；这里先留空，落库后回填
	order.WorkId = ""
	order.RealName = user.RealName
	order.Date = time.Now().Format("2006-01-02 15:04")
	order.Status = model.OrderStatusAuditing
	order.CurrentStep = 1
	// 「人工处理」执行方式已并入「人工执行」：平台外自行处理的场景 =
	// 人工执行 + 完成后「标记完成」（必填说明留痕），不再单独设模式。
	// 提交侧归一化旧值，存量 handled 工单的读路径（审批分支/cron 排除/展示）保留兼容。
	if order.Delay == "handled" {
		order.Delay = "manual"
	}
	order.File = sanitizeFileName(order.File)
	if order.TestExempt {
		order.Status = model.OrderStatusWaiting
		order.Delay = "none"
		order.Assigned = user.Username
		order.Relevant = factory.JsonStringify([]string{user.Username})
		return 0, nil
	}
	step, candidates, err := flow.ResolveSteps(db, &flowId, order.Username)
	if err != nil {
		return 0, err
	}
	var relevant []string
	if production {
		relevant = append(relevant, candidates...)
		relevant = append(relevant, order.Username)
	}
	order.Assigned = strings.Join(step[1].Auditor, ",")
	for _, item := range step {
		relevant = append(relevant, item.Auditor...)
	}
	order.Relevant = factory.JsonStringify(relevant)

	order.QueueStep = len(step)
	return len(step), nil
}

func notifySubmission(order *model.CoreSqlOrder) {
	if !order.TestExempt {
		pusher.NewMessagePusher(order.WorkId).Order().OrderBuild(pusher.SummitStatus).Push()
	}
}

// sanitizeFileName 收敛客户端提交的文件名：只保留文件名本体（去掉路径），
// 清理控制字符并按 rune 截断到 file 列长度(varchar 200)。
// 单工单与项目工单两条创建链路都经过这里。
func sanitizeFileName(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 200 {
		name = string(r[:200])
	}
	return name
}

// insertOrderRelevants 把工单相关人写进关联表(与 JSON 列双写,同事务)。
// JSON 列仍是详情读路径的权威,关联表只服务列表过滤。
func insertOrderRelevants(tx *gorm.DB, workId string, relevant model.JSON) error {
	var names []string
	if relevant != nil {
		_ = relevant.UnmarshalToJSON(&names)
	}
	seen := make(map[string]bool)
	rows := make([]model.CoreOrderRelevant, 0, len(names))
	for _, n := range names {
		if n != "" && !seen[n] {
			seen[n] = true
			rows = append(rows, model.CoreOrderRelevant{WorkId: workId, Username: n})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Create(&rows).Error
}

// Submission never accepts approval evidence supplied by the client.
func resetDBAApproval(order *model.CoreSqlOrder) {
	order.RequiresDBAApproval = false
	order.DBAApprovalStatus, order.DBAApprover, order.DBAApprovalReason, order.DBAApprovalTime = "", "", "", ""
}

func markDBAApproval(order *model.CoreSqlOrder, dbType int) error {
	if order == nil {
		return nil
	}
	resetDBAApproval(order)
	required, err := dbengine.For(dbType).RequiresDBAApproval(order.SQL)
	if err != nil {
		return fmt.Errorf("DBA 特批预检失败: %w", err)
	}
	if required {
		order.RequiresDBAApproval = true
		order.DBAApprovalStatus = "pending"
	}
	return nil
}
