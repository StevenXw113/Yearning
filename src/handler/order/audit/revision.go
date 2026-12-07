package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"Yearning-go/src/engine"
	"Yearning-go/src/handler/common"
	"Yearning-go/src/handler/manage/flow"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"

	"engine/api"
	"engine/dba"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type sqlRevisionRequest struct {
	WorkId       string `json:"work_id"`
	BaseRevision uint   `json:"base_revision"`
	SQL          string `json:"sql"`
	Reason       string `json:"reason"`
}

func canPrepareSQL(db *gorm.DB, order *model.CoreSqlOrder, user string) bool {
	service := permission.NewPermissionService(db)
	return service.CanApproveDBA(user) && service.Equal(&permission.Control{
		User: user, Kind: order.Type, SourceId: order.SourceId,
	})
}

func sqlRevisionAllowed(order *model.CoreSqlOrder) bool {
	return order.NeedsDBAInput && (order.Status == model.OrderStatusWaiting ||
		order.Status == model.OrderStatusAuditing && order.SQLReady)
}

// Revision history stays keyed by work_id after the order itself is archived.
func canViewArchivedSQL(order *model.CoreSqlOrder, user string) bool {
	if permission.IsSuperUser(user) || order.Username == user || isAuditor(strings.Split(order.Assigned, ","), user) {
		return true
	}
	var relevant []string
	if order.Relevant != nil {
		_ = order.Relevant.UnmarshalToJSON(&relevant)
	}
	return isAuditor(relevant, user) || order.NeedsDBAInput && canPrepareSQL(model.DB(), order, user)
}

func FetchSQLRevisions(c yee.Context) error {
	workID := strings.TrimSpace(c.QueryParam("work_id"))
	user := new(factory.Token).JwtParse(c).Username
	var order model.CoreSqlOrder
	err := model.DB().Where("work_id = ?", workID).First(&order).Error
	archived := errors.Is(err, gorm.ErrRecordNotFound)
	if archived {
		var stored model.CoreSqlOrderArchive
		err = model.DB().Where("work_id = ?", workID).First(&stored).Error
		order = stored.CoreSqlOrder
	}
	if err != nil || !archived && !common.CanViewOrder(workID, user) || archived && !canViewArchivedSQL(&order, user) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("无权查看该工单的 SQL 修订记录"))
	}
	revisions := make([]model.CoreSqlRevision, 0)
	if err := model.DB().Where("work_id = ?", workID).Order("version asc").Find(&revisions).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	canRevise := !archived && sqlRevisionAllowed(&order) && canPrepareSQL(model.DB(), &order, user)
	if canRevise {
		var records int64
		err := model.DB().Model(&model.CoreSqlRecord{}).Where("work_id = ?", workID).Count(&records).Error
		canRevise = err == nil && records == 0
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{
		"revisions": revisions, "can_revise": canRevise, "revision": order.SQLRevision,
		"needs_dba_input": order.NeedsDBAInput, "sql_ready": order.SQLReady,
		"sql_prepared_by": order.SQLPreparedBy, "sql_approved_revision": order.SQLApprovedRevision,
	}))
}

func SaveSQLRevision(c yee.Context) error {
	req := new(sqlRevisionRequest)
	if err := c.Bind(req); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("SQL 修订请求非法"))
	}
	req.WorkId, req.Reason = strings.TrimSpace(req.WorkId), strings.TrimSpace(req.Reason)
	if req.WorkId == "" || strings.TrimSpace(req.SQL) == "" || req.Reason == "" {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("工单号、真实 SQL 和修订说明不能为空"))
	}
	user := new(factory.Token).JwtParse(c).Username
	var order model.CoreSqlOrder
	if err := model.DB().Where("work_id = ?", req.WorkId).First(&order).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("工单不存在"))
	}
	if !common.CanViewOrder(order.WorkId, user) || !canPrepareSQL(model.DB(), &order, user) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("修订 SQL 需要 DBA 权限及该数据源的变更权限"))
	}
	if !sqlRevisionAllowed(&order) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("仅待补充或尚未执行的已补充示例工单允许修订 SQL"))
	}
	if order.SQLRevision != req.BaseRevision {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("SQL 版本已变化，请刷新后重新修订"))
	}
	if strings.TrimSpace(order.SQL) == strings.TrimSpace(req.SQL) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("请将示例数据替换为真实数据后再保存"))
	}
	var source model.CoreDataSource
	if err := model.DB().Where("source_id = ?", order.SourceId).First(&source).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	switch dbengine.For(source.DBType).Kind() {
	case "mysql", "postgres", "doris":
	default:
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("该数据源不支持 SQL 示例工单修订"))
	}
	revised := order
	revised.SQL = req.SQL
	if err := ValidateDDLMethod(&revised, &source); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if err := checkSQLRevision(&revised, &source); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	required, err := dbengine.For(source.DBType).RequiresDBAApproval(req.SQL)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	err = saveSQLRevision(model.DB(), &order, req, user, required)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage("真实 SQL 已保存，原审批已失效，请重新完成审批后人工执行"))
}

func checkSQLRevision(order *model.CoreSqlOrder, source *model.CoreDataSource) error {
	if err := dba.ValidateSQLOrderType(dbengine.For(source.DBType).Kind(), order.SQL, order.Type); err != nil {
		return err
	}
	if err := dbengine.For(source.DBType).ValidateChange(source, order.SQL); err != nil {
		return err
	}
	_, role, err := factory.CheckDataSourceRuleSet(source)
	if err != nil {
		return err
	}
	if role == nil {
		return errors.New("数据源规则不存在")
	}
	wire, err := calls.DataSourceToAPI(source)
	if err != nil {
		return err
	}
	client, err := calls.Client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	reply, err := client.Check(ctx, &api.CheckRequest{
		Sql: order.SQL, Schema: order.DataBase, Source: wire,
		RuleSet: engine.AuditRoleToAPI(withTxMode(role, order.TxMode)), Mode: "write",
	})
	if err != nil {
		return err
	}
	if reply == nil || !reply.Ok {
		return errors.New("真实 SQL 检测失败，请检查语法、权限和审核规则")
	}
	for _, rec := range reply.Records {
		if rec != nil && rec.Level == 1 && !rec.RequiresDBAApproval {
			return fmt.Errorf("真实 SQL 检测未通过：%s", rec.Error)
		}
	}
	return nil
}

func saveSQLRevision(db *gorm.DB, before *model.CoreSqlOrder, req *sqlRevisionRequest, user string, required bool) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var order model.CoreSqlOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("work_id = ?", req.WorkId).First(&order).Error; err != nil {
			return err
		}
		if !canPrepareSQL(tx, &order, user) {
			return errors.New("DBA 或数据源变更权限已变化，请刷新后重试")
		}
		if !sqlRevisionAllowed(&order) || order.SQLRevision != req.BaseRevision || order.Status != before.Status ||
			order.SQL != before.SQL || order.SourceId != before.SourceId || order.DataBase != before.DataBase ||
			order.Type != before.Type || order.TxMode != before.TxMode || order.DDLMethod != before.DDLMethod {
			return errors.New("工单内容、版本或状态已变化，请刷新后重新检测")
		}
		var count int64
		if err := tx.Model(&model.CoreSqlRecord{}).Where("work_id = ?", order.WorkId).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return errors.New("工单已有执行记录，禁止修改 SQL，请核对执行结果后另建工单")
		}
		var source model.CoreDataSource
		if err := tx.Where("source_id = ?", order.SourceId).First(&source).Error; err != nil {
			return err
		}
		var template model.CoreWorkflowTpl
		if err := tx.Where("id = ?", source.FlowID).First(&template).Error; err != nil {
			return err
		}
		var steps []flow.Tpl
		if err := json.Unmarshal(template.Steps, &steps); err != nil || len(steps) < 2 {
			return errors.New("数据源审批流程不完整，无法重新发起审批")
		}
		for _, step := range steps[1:] {
			hasAuditor := false
			for _, auditor := range step.Auditor {
				hasAuditor = hasAuditor || strings.TrimSpace(auditor) != ""
			}
			if !hasAuditor {
				return errors.New("数据源审批流程存在空审批人，请先调整流程后再保存")
			}
		}
		independentAuditor := false
		for _, auditor := range steps[len(steps)-1].Auditor {
			auditor = strings.TrimSpace(auditor)
			if auditor != "" && auditor != user && (!dbengine.For(source.DBType).Policy().ApprovalBinding || auditor != order.Username) {
				independentAuditor = true
				break
			}
		}
		if !independentAuditor {
			return errors.New("最终审批人不能是 SQL 修订人，PostgreSQL 工单还须排除申请人；请先调整数据源审批流程后再保存")
		}
		relevant, associations, err := revisionParticipants(tx, &order, steps, user)
		if err != nil {
			return err
		}
		status := "none"
		if required {
			status = "pending"
		}
		version := order.SQLRevision + 1
		result := tx.Model(&model.CoreSqlOrder{}).
			Where("work_id = ? AND status = ? AND sql_revision = ? AND `sql` = ?", order.WorkId, order.Status, req.BaseRevision, order.SQL).
			Updates(map[string]interface{}{
				"sql": req.SQL, "sql_ready": true, "sql_revision": version, "sql_prepared_by": user, "sql_approved_revision": 0,
				"status": model.OrderStatusAuditing, "current_step": 1, "assigned": strings.Join(steps[1].Auditor, ","),
				"relevant": relevant,
				"delay":    "manual", "execution_authorization": nil,
				"requires_dba_approval": required, "dba_approval_status": status,
				"dba_approver": "", "dba_approval_reason": "", "dba_approval_time": "",
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("SQL 版本已变化，请刷新后重试")
		}
		if len(associations) > 0 {
			if err := tx.Create(&associations).Error; err != nil {
				return err
			}
		}
		now := time.Now().Format("2006-01-02 15:04:05")
		if err := tx.Create(&model.CoreSqlRevision{
			WorkId: order.WorkId, Version: version, SQL: req.SQL, Username: user, Reason: req.Reason, Time: now,
		}).Error; err != nil {
			return err
		}
		return tx.Create(&model.CoreWorkflowDetail{
			WorkId: order.WorkId, Username: user, Time: now,
			Action: fmt.Sprintf("DBA 修订 SQL 至版本 %d，原审批失效并重新送审", version),
		}).Error
	})
}

// Preserve previous participants while making the new flow and preparer visible in both read paths.
func revisionParticipants(tx *gorm.DB, order *model.CoreSqlOrder, steps []flow.Tpl, user string) (model.JSON, []model.CoreOrderRelevant, error) {
	var previous []string
	if order.Relevant != nil {
		if err := order.Relevant.UnmarshalToJSON(&previous); err != nil {
			return nil, nil, fmt.Errorf("读取原工单相关人失败: %w", err)
		}
	}
	var stored []string
	if err := tx.Model(&model.CoreOrderRelevant{}).Where("work_id = ?", order.WorkId).Pluck("username", &stored).Error; err != nil {
		return nil, nil, err
	}
	candidates := append(previous, stored...)
	candidates = append(candidates, order.Username, order.SQLPreparedBy, user)
	candidates = append(candidates, strings.Split(order.Assigned, ",")...)
	for _, step := range steps {
		candidates = append(candidates, step.Auditor...)
	}
	existing := make(map[string]bool, len(stored))
	for _, name := range stored {
		existing[name] = true
	}
	names := make([]string, 0, len(candidates))
	seen := make(map[string]bool, len(candidates))
	rows := make([]model.CoreOrderRelevant, 0)
	for _, name := range candidates {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
		if !existing[name] {
			rows = append(rows, model.CoreOrderRelevant{WorkId: order.WorkId, Username: name})
		}
	}
	encoded, err := json.Marshal(names)
	return model.JSON(encoded), rows, err
}
