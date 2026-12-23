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
	if err := dbengine.For(source.DBType).ValidateChange(source, order.SQL, order.Type); err != nil {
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
	reply, err := client.Check(ctx, &api.CheckRequest{Actor: order.Username,
		Sql: order.SQL, Schema: order.DataBase, Source: wire, Lang: model.C.General.Lang,
		RuleSet: engine.AuditRoleToAPI(withTxMode(role, order.TxMode)), Mode: "write",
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
	return checkChangeText(ctx, order.SQL)
}

func checkChangeText(ctx context.Context, text string) error {
	var customRules []model.CoreCustomRule
	if err := model.DB().WithContext(ctx).Where("enabled = 1").Order("id").Find(&customRules).Error; err != nil {
		return fmt.Errorf("读取自定义审核规则失败：%w", err)
	}
	for _, rec := range customrule.Hits(text, customRules) {
		if rec.Level <= 1 {
			return fmt.Errorf("变更审核未通过：%s", rec.Error)
		}
	}
	return nil
}
