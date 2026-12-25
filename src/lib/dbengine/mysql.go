package dbengine

import (
	"errors"

	"Yearning-go/src/model"

	"engine/api"
	"engine/dba"
	"engine/ruleset"
)

// dbTypeMySQL MySQL 的数据源类型编号（0 是历史默认值）。
const dbTypeMySQL = 0

func init() {
	register(dbTypeMySQL, sqlEngine{
		kind:    "mysql",
		dbType:  dbTypeMySQL,
		dialect: ruleset.DialectMySQL,
		policy: Policy{
			SupportsDDL:        true,
			OnlineSchemaChange: true,
			GlobalRowLimit:     true,
			Retry:              RetryByEvidence,
			Query:              FlavorSQL,
		},
	})
}

// sqlEngine 共享 MySQL 与 Doris 的连接校验和变更策略入口。
type sqlEngine struct {
	remoteSource
	kind    string
	dbType  int
	dialect ruleset.Dialect
	policy  Policy
}

func (e sqlEngine) Kind() string { return e.kind }

func (e sqlEngine) DBType() int { return e.dbType }

func (e sqlEngine) Policy() Policy { return e.policy }

// ValidateConnection SQL 系数据源不使用 connection 命名空间：地址只来自 ip/port。
func (e sqlEngine) ValidateConnection(src *model.CoreDataSource) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	if src.Connection != nil {
		return errors.New("该数据源类型不支持 connection 配置")
	}
	return nil
}

func (e sqlEngine) RuleDialect() ruleset.Dialect { return e.dialect }

func (e sqlEngine) SupportsRuleDefinition() bool { return false }

func (e sqlEngine) ValidateRuleDefinition(ruleset.Definition) error {
	return errors.New("该数据源类型不支持规则集定义")
}

func (e sqlEngine) DefinitionToRole(ruleset.Definition) (*api.AuditRole, error) {
	return nil, errors.New("该数据源类型不支持规则集定义")
}

func (e sqlEngine) RoleToDefinition(*api.AuditRole) (*ruleset.Definition, error) {
	return nil, errors.New("该数据源类型不支持规则集定义")
}

func (e sqlEngine) classifyChange(_ *model.CoreDataSource, text string) (Change, error) {
	var change Change
	var err error
	change.Type, change.ChangeOperation, err = dba.ClassifySQLChange(e.Kind(), text)
	return change, err
}

// ValidateChange 只校验 SQL 类型边界，原生语义和规则由引擎审核。
func (e sqlEngine) ValidateChange(_ *model.CoreDataSource, text string, orderType int) error {
	return dba.ValidateSQLOrderType(e.Kind(), text, orderType)
}

func (e sqlEngine) RequiresDBAApproval(command string) (bool, error) {
	requirement, err := dba.Check(e.Kind(), command)
	return requirement.Required, err
}
