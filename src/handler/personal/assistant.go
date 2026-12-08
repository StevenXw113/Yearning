package personal

import (
	"errors"
	"strings"
	"unicode/utf8"

	"Yearning-go/src/lib/assistantcrypto"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/pusher"
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"engine/dba"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrAssistantOrderForbidden = errors.New("助手工单操作权限不足")
	ErrAssistantOrderFlowStale = errors.New("数据源审批流程已变化，请重新确认草稿")
)

// AssistantOrderRequest contains only values verified against the saved draft.
type AssistantOrderRequest struct {
	SourceID      string
	Database      string
	Table         string
	SQL           string
	Title         string
	FlowID        uint
	FlowHMAC      string
	NeedsDBAInput bool
}

// CreateAssistantOrder participates in the caller's draft/idempotency transaction.
// Notification and execution side effects are deliberately outside this function.
func CreateAssistantOrder(c yee.Context, tx *gorm.DB, req AssistantOrderRequest) (*model.CoreSqlOrder, error) {
	if tx == nil || c == nil {
		return nil, errors.New("无法创建助手工单")
	}
	user := new(factory.Token).JwtParse(c).Username
	if user == "" || req.SourceID == "" || strings.TrimSpace(req.SQL) == "" || req.Database == "" ||
		utf8.RuneCountInString(req.Database) > 50 || utf8.RuneCountInString(req.Table) > 50 {
		return nil, errors.New("请核对工单目标和 SQL")
	}
	grants := permission.NewPermissionService(tx)
	canDML := grants.Equal(&permission.Control{User: user, Kind: vars.DML, SourceId: req.SourceID})
	canDDL := grants.Equal(&permission.Control{User: user, Kind: vars.DDL, SourceId: req.SourceID})
	if !canDML && !canDDL {
		return nil, ErrAssistantOrderForbidden
	}
	var source model.CoreDataSource
	if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("source_id = ?", req.SourceID).First(&source).Error; err != nil {
		return nil, ErrAssistantOrderForbidden
	}
	if source.FlowID <= 0 || uint(source.FlowID) != req.FlowID {
		return nil, ErrAssistantOrderFlowStale
	}
	kind := dbengine.For(source.DBType).Kind()
	orderType := vars.DML
	if dba.ValidateSQLOrderType(kind, req.SQL, orderType) != nil {
		orderType = vars.DDL
		if dba.ValidateSQLOrderType(kind, req.SQL, orderType) != nil {
			return nil, errors.New("仅支持提交同一类型的 DML 或 DDL 变更 SQL")
		}
	}
	if orderType == vars.DML && !canDML || orderType == vars.DDL && !canDDL {
		return nil, ErrAssistantOrderForbidden
	}
	if err := dbengine.For(source.DBType).ValidateChange(&source, req.SQL); err != nil {
		return nil, errors.New("SQL 未通过现有工单提交校验")
	}
	// Hold the bound flow while the order and related people are persisted.
	var workflow model.CoreWorkflowTpl
	if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("id = ?", source.FlowID).First(&workflow).Error; err != nil {
		return nil, ErrAssistantOrderFlowStale
	}
	if assistantcrypto.MAC("flow-snapshot", workflow.Steps) != req.FlowHMAC {
		return nil, ErrAssistantOrderFlowStale
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "数据库助手变更"
	}
	if utf8.RuneCountInString(title) > 200 {
		return nil, errors.New("工单说明不能超过 200 字")
	}
	order := &model.CoreSqlOrder{
		AssistantOrigin: true,
		SourceId:        req.SourceID, Source: source.Source, IDC: source.IDC,
		DataBase: req.Database, Table: req.Table, SQL: req.SQL, Text: title,
		Type: orderType, Delay: "manual", TxMode: 1,
		NeedsDBAInput: req.NeedsDBAInput,
	}
	if err := markDBAApproval(order, source.DBType); err != nil {
		return nil, errors.New("SQL 高危操作校验未通过")
	}
	if _, err := prepareSQLOrder(tx, order, c); err != nil {
		return nil, errors.New("工单审批流程或执行配置不可用")
	}
	if strings.TrimSpace(order.Assigned) == "" {
		return nil, errors.New("工单审批流程缺少审批人")
	}
	order.Delay = "manual"
	if err := persistSQLOrder(tx, order, user); err != nil {
		return nil, err
	}
	return order, nil
}

// NotifyAssistantOrder must be called only after the outer transaction commits.
func NotifyAssistantOrder(workID string) {
	pusher.NewMessagePusher(workID).Order().OrderBuild(pusher.SummitStatus).Push()
}
