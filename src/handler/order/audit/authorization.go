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
		return errors.New("PostgresApprovalIntegrity：申请人不能批准自己的变更")
	}
	_, role, err := factory.CheckDataSourceRuleSet(&source)
	if err != nil {
		return err
	}
	rules := engine.AuditRoleToAPI(withTxMode(role, order.TxMode))
	wire, err := calls.DataSourceToAPI(&source)
	if err != nil {
		return err
	}
	client, err := calls.Client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	reply, err := client.Check(ctx, &api.CheckRequest{Actor: order.Username, Sql: order.SQL, Schema: order.DataBase, Source: wire, RuleSet: rules, Mode: "write"})
	if err != nil || reply == nil || !reply.Ok {
		return errors.New("PostgresApprovalIntegrity：审批前审核证据不可用")
	}
	for _, rec := range reply.Records {
		if rec.Level == 1 && !rec.RequiresDBAApproval {
			return errors.New("PostgresApprovalIntegrity：存在阻断规则，审批不能覆盖")
		}
	}
	hash := api.PostgresReviewHash(reply.Records)
	if hash == "" {
		return errors.New("PostgresApprovalIntegrity：缺少对象摘要")
	}
	now := time.Now().UTC()
	auth := api.ExecutionAuthorization{Digest: api.ApprovalDigest(calls.OrderToAPI(order), wire, rules), ApprovedBy: approver, ApprovedAt: now, ExpiresAt: now.Add(24 * time.Hour), ObjectsHash: hash}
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
