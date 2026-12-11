package datasource

import (
	"context"
	"errors"

	model "engine/internal/sourceconn"

	"engine/api"
	"engine/ruleset"
)

// rejected 未注册数据源类型的占位实现：所有能力都明确报错，
// 而不是静默返回空——让「漏注册」在调用处立刻暴露。
type rejected struct{}

func (rejected) Kind() string { return "" }

func (rejected) DBType() int { return -1 }

func (rejected) Policy() Policy { return Policy{} }

func (rejected) ValidateConnection(*model.CoreDataSource) error {
	return errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) TestConnection(context.Context, *model.CoreDataSource, string) error {
	return errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) RuleDialect() ruleset.Dialect { return ruleset.DialectGlobal }

func (rejected) SupportsRuleDefinition() bool { return false }

func (rejected) ValidateRuleDefinition(ruleset.Definition) error {
	return errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) DefinitionToRole(ruleset.Definition) (*api.AuditRole, error) {
	return nil, errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) RoleToDefinition(*api.AuditRole) (*ruleset.Definition, error) {
	return nil, errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) ListDatabases(context.Context, *model.CoreDataSource, bool) ([]string, error) {
	return nil, errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) ListCollections(context.Context, *model.CoreDataSource, string) ([]string, error) {
	return nil, errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) QueryTreeDatabases(context.Context, *model.CoreDataSource) ([]map[string]any, error) {
	return nil, errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) QueryTreeCollections(context.Context, *model.CoreDataSource, string) ([]map[string]any, error) {
	return nil, errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) TableFields(context.Context, *model.CoreDataSource, string, string) ([]FieldInfo, error) {
	return nil, errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) TableIndexes(context.Context, *model.CoreDataSource, string, string) ([]IndexInfo, error) {
	return nil, errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) AdvisorTables(context.Context, *model.CoreDataSource, string, []string) ([]string, error) {
	return nil, errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) Highlight(*model.CoreDataSource, bool, string) []map[string]string { return nil }

func (rejected) ValidateChange(*model.CoreDataSource, string) error {
	return errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) RequiresDBAApproval(string) (bool, error) {
	return false, errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) SchemaSwitchSQL(string) (string, error) {
	return "", errors.New("dbengine: 未注册的数据源类型")
}

func (rejected) SQLDriver() string { return "" }
