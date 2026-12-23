package roles

import (
	"encoding/json"
	"errors"
	"fmt"

	"Yearning-go/src/engine"
	"Yearning-go/src/model"

	"engine/ruleset"
)

// normalizeMongoRuleSet 校验并规范化 MongoDB 规则集。
//
// Definition 是唯一权威数据：强制 DBA 审批硬底线规则并校验后回写；
// 再转换成 AuditRole，供「按数据源绑定规则集」的调用方使用。
func normalizeMongoRuleSet(rule *model.CoreRules) error {
	if rule == nil {
		return errors.New("规则集为空")
	}
	if len(rule.Definition) > 0 && rule.Dialect == "" {
		rule.Dialect = string(ruleset.DialectMongoDB)
	}
	if len(rule.Definition) > 0 && rule.Dialect != string(ruleset.DialectMongoDB) {
		return fmt.Errorf("仅 MongoDB 支持规则集定义，当前 dialect=%q", rule.Dialect)
	}
	if rule.Dialect != string(ruleset.DialectMongoDB) {
		return nil
	}
	rule.Dialect = string(ruleset.DialectMongoDB)
	rule.Scope = string(ruleset.ScopeDataSource)

	if len(rule.Definition) == 0 {
		return errors.New("MongoDB 规则集不能为空")
	}
	def, err := ruleset.Decode(rule.Definition)
	if err != nil {
		return fmt.Errorf("解析 MongoDB 规则集失败: %w", err)
	}
	ruleset.EnforceMongoDBAApprovalRules(&def)
	if err := ruleset.ValidateMongoDefinition(def); err != nil {
		return fmt.Errorf("MongoDB 规则集非法: %w", err)
	}
	data, err := json.Marshal(def)
	if err != nil {
		return fmt.Errorf("生成 MongoDB 规则集失败: %w", err)
	}
	rule.Definition = data

	old, err := json.Marshal(engine.AuditRoleFromAPI(ruleset.MongoDefinitionToAPI(def)))
	if err != nil {
		return fmt.Errorf("生成规则集 AuditRole 失败: %w", err)
	}
	rule.AuditRole = old
	return nil
}

func normalizeDataSourceRuleSet(rule *model.CoreRules) error {
	if rule.Dialect == string(ruleset.DialectHBase) {
		if _, err := rule.HBaseRole(); err != nil {
			return err
		}
		rule.Scope = string(ruleset.ScopeDataSource)
		return nil
	}
	return normalizeMongoRuleSet(rule)
}
