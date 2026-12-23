package audit

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"context"
	"encoding/json"
	"engine/api"
	"errors"
	"time"
)

func bindOrderApproval(order *model.CoreSqlOrder, approver string, step int) error {
	var source model.CoreDataSource
	if err := model.DB().Where("source_id = ?", order.SourceId).First(&source).Error; err != nil {
		return err
	}
	if !dbengine.For(source.DBType).Policy().ApprovalBinding {
		return nil
	}
	if approver == order.Username {
		return errors.New("申请人不能批准自己的变更")
	}
	auth, err := reviewApproval(order, &source, approver)
	if err != nil {
		return err
	}
	if source.DBType == model.DBTypeHBase {
		var previous api.ExecutionAuthorization
		if !order.RequiresDBAApproval || !dbaApprovalSatisfied(order) ||
			json.Unmarshal(order.ExecutionAuthorization, &previous) != nil ||
			previous.Digest != auth.Digest || previous.ObjectsHash != auth.ObjectsHash || !previous.ExpiresAt.After(time.Now()) {
			return errors.New("HBase 请先完成当前内容、目标和规则的 DBA 特批；已变化或过期需重新提单")
		}
		auth.ExpiresAt = previous.ExpiresAt
	}
	b, err := json.Marshal(auth)
	if err != nil {
		return err
	}
	saved := model.DB().Model(&model.CoreSqlOrder{}).
		Where("work_id = ? AND status = ? AND current_step = ? AND `sql` = ? AND source_id = ? AND sql_revision = ?", order.WorkId, model.OrderStatusAuditing, step, order.SQL, order.SourceId, order.SQLRevision).
		Update("execution_authorization", model.JSON(b))
	if saved.Error != nil {
		return saved.Error
	}
	if saved.RowsAffected != 1 {
		return errors.New("审批内容或状态已改变")
	}
	order.ExecutionAuthorization = b
	return nil
}

// The initial DBA snapshot deliberately has no final approver and cannot authorize execution.
func reviewApproval(order *model.CoreSqlOrder, source *model.CoreDataSource, approver string) (*api.ExecutionAuthorization, error) {
	_, role, err := factory.CheckDataSourceRuleSet(source)
	if err != nil {
		return nil, err
	}
	rules := engine.AuditRoleToAPI(withTxMode(role, order.TxMode))
	wire, err := calls.DataSourceToAPI(source)
	if err != nil {
		return nil, err
	}
	client, err := calls.Client()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	reply, err := client.Check(ctx, &api.CheckRequest{Actor: order.Username, Sql: order.SQL, Schema: order.DataBase, Source: wire, RuleSet: rules, Mode: "write"})
	if err != nil || reply == nil || !reply.Ok {
		return nil, errors.New("审批前审核证据不可用")
	}
	for _, rec := range reply.Records {
		if rec == nil || rec.Level == 1 && !rec.RequiresDBAApproval {
			return nil, errors.New("存在阻断规则，审批不能覆盖")
		}
	}
	hash := api.PostgresReviewHash(reply.Records)
	if source.DBType == model.DBTypeHBase {
		hash = api.HBaseReviewHash(reply.Records)
	}
	if hash == "" {
		return nil, errors.New("缺少对象摘要")
	}
	now := time.Now().UTC()
	return &api.ExecutionAuthorization{Digest: api.ApprovalDigest(calls.OrderToAPI(order), wire, rules), ApprovedBy: approver, ApprovedAt: now, ExpiresAt: now.Add(24 * time.Hour), ObjectsHash: hash}, nil
}

// Compare the locked row with the approved work sent to the worker. MySQL
// normalizes JSON whitespace and key order, so compare decoded evidence.
func sameHBaseApproval(a, b *model.CoreSqlOrder) bool {
	if a.Status != model.OrderStatusExecuting || !a.RequiresDBAApproval || !dbaApprovalSatisfied(a) ||
		a.DBAApprover != b.DBAApprover || a.DBAApprovalReason != b.DBAApprovalReason ||
		a.SQL != b.SQL || a.SourceId != b.SourceId || a.Type != b.Type || a.Username != b.Username ||
		a.DataBase != b.DataBase || a.Table != b.Table || a.Text != b.Text || a.Delay != b.Delay ||
		a.Backup != 0 || b.Backup != 0 || a.TxMode != 0 || b.TxMode != 0 {
		return false
	}

	var first, second api.ExecutionAuthorization
	return json.Unmarshal(a.ExecutionAuthorization, &first) == nil && json.Unmarshal(b.ExecutionAuthorization, &second) == nil && first == second && first.ApprovedBy != ""
}
