package personal

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"

	"Yearning-go/src/model"
	"engine/api"
	"fmt"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/http"
	"time"
)

type batchItem struct {
	Type          *int   `json:"type"`
	NeedsDBAInput bool   `json:"needs_dba_input"`
	DDLMethod     string `json:"ddl_method"`
	SourceId      string `json:"source_id"`
	DataBase      string `json:"data_base"`
	File          string `json:"file"`
	SQL           string `json:"sql"`
	// Table 目标表/集合：SQL 侧按需填写；MongoDB 由前端从命令里提取集合名，
	// 落进子工单的 table 字段，便于详情页与审计日志辨识（此前所有引擎都留空）。
	Table string `json:"table"`
}

type batchOrderReq struct {
	Type int `json:"type"`
	// 旧客户端只传整批 type；新版逐条传 type，事务和备份按引擎适配。
	TxMode uint        `json:"tx_mode"`
	Backup uint        `json:"backup"`
	Delay  string      `json:"delay"`
	Text   string      `json:"text"`
	Items  []batchItem `json:"items"`
}

// BatchOrderPost 项目级工单（批量提交）：一次提交多条明细（每个数据源/库一条），
// 每条明细生成一个独立子工单，共享同一 batch_id；各子工单沿用其数据源已有的审批流。
func BatchOrderPost(c yee.Context) (err error) {
	req := new(batchOrderReq)
	user := new(factory.Token).JwtParse(c).Username
	if err = c.Bind(req); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	if len(req.Items) == 0 {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(fmt.Errorf("工单明细不能为空")))
	}
	if len(req.Items) > maxBatchItems {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(fmt.Errorf("项目级工单最多 %d 条明细，请拆分为多个项目", maxBatchItems)))
	}
	// 先整批预检（权限 + 审批流），全部通过才落库，避免提交一半
	sourceIDs := make(map[string]string)
	orders := make([]*model.CoreSqlOrder, 0, len(req.Items))
	perItem := req.Items[0].Type != nil
	for i, item := range req.Items {
		if item.SourceId == "" || item.DataBase == "" || item.SQL == "" {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(fmt.Errorf("第 %d 条明细缺少数据源 / 目标库 / SQL", i+1)))
		}
		if (item.Type != nil) != perItem {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("请为每条明细指定变更类型"))
		}
		typ := req.Type
		if perItem {
			typ = *item.Type
		}
		if typ != 0 && typ != 1 {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("变更工单类型必须为 DDL 或 DML"))
		}
		if !permission.NewPermissionService(model.DB()).Equal(&permission.Control{User: user, Kind: typ, SourceId: item.SourceId}) {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(fmt.Errorf(i18n.DefaultLang.Load(i18n.ER_USER_NO_PERMISSION), user, item.SourceId)))
		}
		order := &model.CoreSqlOrder{
			NeedsDBAInput: item.NeedsDBAInput,
			DDLMethod:     item.DDLMethod,
			Type:          typ,
			Backup:        req.Backup,
			TxMode:        req.TxMode,
			Delay:         "manual",
			Text:          req.Text,
			SourceId:      item.SourceId,
			DataBase:      item.DataBase,
			Table:         item.Table,
			File:          item.File,
			SQL:           item.SQL,
		}

		_, werr := prepareChange(model.DB(), order, c, true)
		if werr != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(fmt.Errorf("第 %d 条明细: %v", i+1, werr)))
		}
		if !perItem && len(orders) > 0 && orders[0].ChangeCategory != order.ChangeCategory {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("项目工单的明细类型不一致，请分开提交"))
		}
		if name, ok := sourceIDs[order.SourceId]; ok && name != order.ChangeEngine {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("项目数据源已变化，请重新选择"))
		}
		sourceIDs[order.SourceId] = order.ChangeEngine
		orders = append(orders, order)
	}
	// 整批落库放同一事务：先批量 Create 拿到自增 id（此时编号留空），第一条子工单的 id 即
	// 项目工单号，各子工单编号为「项目号-序号」（如 123-1、123-2），编号/批次号回填与
	// 流水写入也进事务——循环中途失败不会留下一半有编号一半没有的批次
	var projectNo string
	err = model.DB().Transaction(func(tx *gorm.DB) error {
		// The environment can change while the other items are being checked.
		ids := make([]string, 0, len(sourceIDs))
		for id := range sourceIDs {
			ids = append(ids, id)
		}
		var sources []model.CoreDataSource
		if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Select("source_id,environment_tag,is_production,is_query,db_type").Where("source_id IN ?", ids).Find(&sources).Error; err != nil {
			return err
		}
		if len(sources) != len(ids) {
			return fmt.Errorf("项目数据源已变化，请重新选择")
		}
		for i := range sources {
			desc, ok := api.EngineByDBType(sources[i].DBType)
			if !ok || sourceIDs[sources[i].SourceId] != desc.Name {
				return fmt.Errorf("项目数据源已变化，请重新选择")
			}
			if sources[i].IsQuery == 1 || model.IsTestEnvironment(&sources[i]) {
				return fmt.Errorf("项目包含只读或仅支持单库工单的数据源，请重新选择")
			}
		}
		for _, order := range orders {
			if err := tx.Create(order).Error; err != nil {
				return err
			}
		}
		projectNo = factory.OrderNo(orders[0].ID, 0)
		for i, order := range orders {
			order.BatchId = projectNo
			order.WorkId = factory.OrderNo(orders[0].ID, i+1)
			if err := tx.Model(order).Updates(map[string]interface{}{
				"work_id":   order.WorkId,
				"batch_id":  projectNo,
				"group_key": projectNo,
			}).Error; err != nil {
				return err
			}
			if err := tx.Create(&model.CoreWorkflowDetail{
				WorkId:   order.WorkId,
				Username: user,
				Action:   i18n.DefaultLang.Load(i18n.INFO_SUBMITTED),
				Time:     time.Now().Format("2006-01-02 15:04"),
			}).Error; err != nil {
				return err
			}
			if err := insertExampleSQLRevision(tx, order); err != nil {
				return err
			}
			if err := insertOrderRelevants(tx, order.WorkId, order.Relevant); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	// 项目由审批人逐项审核，不能通过自动任务跳过审批。
	for _, order := range orders {
		notifySubmission(order)
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(projectNo))
}

// maxBatchItems 项目级工单的明细数量上限：一个事务里整批落库（每条还有编号回填与流水
// 写入），不设上限的话一次请求就能制造任意大的事务；项目发布的规模也用不到更多
const maxBatchItems = 50

// BatchOrders 查询一个项目级工单（批次）下的所有子工单状态。
// 批次号是连续编号，不设权限校验等于任何登录用户都能枚举读到全公司的变更计划
// （提交人/数据源/目标库/状态）。跨数据源批次只有部分子工单与查询人相关，
// 这里按「任一子工单的相关人（提交人/审批链）或超管」放行——与审核列表对
// 批次的可见口径一致。
func BatchOrders(c yee.Context) (err error) {
	batchId := c.QueryParam("batch_id")
	if batchId == "" {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}
	user := new(factory.Token).JwtParse(c).Username
	var orders []model.CoreSqlOrder
	if err := model.DB().
		Select("production_approver,approved_until,queue_state,queue_reason,queue_after,queue_actor,work_id, username, real_name, text, assigned, current_step, `status`, `type`, `source`, `source_id`, `data_base`, `date`, `execute_time`, `delay`, batch_id, tx_mode,ddl_method,needs_dba_input,sql_ready,sql_revision,sql_prepared_by,sql_approved_revision,change_engine,change_category,change_operation,risk_level,test_exempt").
		Where("batch_id =?", batchId).Order("id").Find(&orders).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if len(orders) == 0 {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH)))
	}
	if !permission.IsSuperUser(user) {
		related := false
		for i := range orders {
			if common.IsOrderRelated(orders[i].WorkId, user) {
				related = true
				continue
			}
			// Keep sequence and progress visible without disclosing another team's targets.
			orders[i] = model.CoreSqlOrder{WorkId: orders[i].WorkId, Status: orders[i].Status}
		}
		if !related {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_NOT_RELATED)))
		}
	}
	type progress struct {
		model.CoreSqlOrder
		CanOperate bool `json:"can_operate_order"`
	}
	rows := make([]progress, len(orders))
	for i, o := range orders {
		rows[i].CoreSqlOrder = o
		if o.Status == model.OrderStatusWaiting && o.ProductionApprover != "" && o.QueueState == "" {
			rows[i].CanOperate = audit.CanExecuteOrder(o.WorkId, user)
		}
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(rows))
}
