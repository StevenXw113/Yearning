package audit

import (
	"context"
	"errors"
	"fmt"
	"time"

	"Yearning-go/src/engine"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/customrule"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"

	"engine/api"
)

// CheckChange reviews executable changes before submission or revision is persisted.
func CheckChange(ctx context.Context, order *model.CoreSqlOrder, source *model.CoreDataSource) error {
	if order == nil || source == nil {
		return errors.New("工单或数据源为空，无法审核变更")
	}
	if source.DBType == model.DBTypeHBase && (order.Backup != 0 || order.TxMode != 0) {
		return errors.New("HBase 变更不支持备份或 SQL 事务模式")
	}
	if err := dbengine.BindChange(order, source); err != nil {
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
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	rules := engine.AuditRoleToAPI(withTxMode(role, order.TxMode))
	reply, err := client.Check(ctx, &api.CheckRequest{Actor: order.Username,
		Sql: order.SQL, Schema: order.DataBase, Source: wire, Lang: model.C.General.Lang,
		RuleSet: rules, Mode: "write",
	})
	if err != nil {
		return err
	}
	if reply == nil {
		return errors.New("变更审核未返回结果，禁止提交")
	}
	if !reply.Ok || reply.Error != "" {
		if reply.Error != "" {
			return fmt.Errorf("变更审核失败：%s", reply.Error)
		}
		return errors.New("变更审核失败，请检查语法、权限和审核规则")
	}
	if len(reply.Records) == 0 {
		return errors.New("变更审核记录为空，禁止提交")
	}
	for _, rec := range reply.Records {
		if rec == nil {
			return errors.New("变更审核记录不完整，禁止提交")
		}
		if (rec.Level == 1 || rec.Level == 0 && rec.Error != "") && !rec.RequiresDBAApproval {
			return fmt.Errorf("变更审核未通过：%s", rec.Error)
		}
	}
	if source.DBType == model.DBTypeHBase {
		table := reply.Records[0].Table
		scoped := source.Connection.HBase.Access == "admin" && (table == "@namespace" || table == "@cluster")
		if (!scoped && !api.ValidHBaseTable(table)) || len(table) > 50 || len(order.DataBase) > 50 {
			return errors.New("HBase 工单必须包含有效目标，表名和命名空间不能超过 50 字符")
		}
		// The reviewed JSON, not the browser's optional display field, names the target.
		order.Table = table
	}
	custom, hits, err := reviewChangeText(ctx, order.SQL, source)
	if err != nil {
		return err
	}
	if err := dbengine.AssessChange(order, source, rules, custom, reply.Records, hits); err != nil {
		return err
	}
	if order.TestExempt && order.RequiresDBAApproval {
		return dbengine.ErrTestApprovalOnly
	}
	if order.TestExempt && source.DBType == model.DBTypePostgreSQL {
		// Bind the checked objects now, before the insert. No second engine round
		// trip while holding database locks, even on a multi-source batch.
		hash := api.PostgresReviewHash(reply.Records)
		if hash == "" {
			return errors.New("缺少 PostgreSQL 对象审核摘要")
		}
		reviewed := calls.OrderToAPI(order)
		reviewed.WorkId, reviewed.Delay = "", "none"
		now := time.Now().UTC()
		order.PendingBinding = &api.ExecutionAuthorization{Digest: api.ApprovalDigest(reviewed, wire, rules), ApprovedBy: "system:test-policy", ApprovedAt: now, ExpiresAt: now.Add(24 * time.Hour), ObjectsHash: hash}
	}
	return nil
}

func checkChangeText(ctx context.Context, text string) error {
	_, _, err := reviewChangeText(ctx, text, nil)
	return err
}

func reviewChangeText(ctx context.Context, text string, source *model.CoreDataSource) ([]model.CoreCustomRule, []*api.Record, error) {
	var customRules []model.CoreCustomRule
	if err := model.DB().WithContext(ctx).Where("enabled = 1").Order("id").Find(&customRules).Error; err != nil {
		return nil, nil, fmt.Errorf("读取自定义审核规则失败：%w", err)
	}
	hits := customrule.Review(text, customRules, source)
	for _, rec := range hits {
		if rec.Level <= 1 {
			return nil, nil, fmt.Errorf("变更审核未通过：%s", rec.Error)
		}
	}
	return customRules, hits, nil
}
