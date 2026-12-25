package dbengine

import (
	"Yearning-go/src/model"
	"errors"

	"engine/api"
	"engine/dba"
	"engine/ruleset"
)

func init() {
	register(model.DBTypePostgreSQL, postgresqlEngine{})
}

// postgresqlEngine 是 PostgreSQL 的引擎实现。
// 与 MySQL 系的差异：元数据走 information_schema（无 SHOW 语句）、
// 切库用 SET search_path、驱动是 pgx、规则集方言是 postgres。
type postgresqlEngine struct{ remoteSource }

func (postgresqlEngine) Kind() string { return "postgres" }

func (postgresqlEngine) DBType() int { return model.DBTypePostgreSQL }

func (postgresqlEngine) Policy() Policy {
	return Policy{
		ApprovalBinding: true,
		SupportsDDL:     true,
		GlobalRowLimit:  true,
		Retry:           RetryByEvidence,
		Query:           FlavorSQL,
	}
}

// ValidateConnection PostgreSQL 只接受独立的连接配置。
func (postgresqlEngine) ValidateConnection(src *model.CoreDataSource) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	return src.Connection.Validate("postgres")
}

func (postgresqlEngine) RuleDialect() ruleset.Dialect { return ruleset.DialectPostgres }

func (postgresqlEngine) SupportsRuleDefinition() bool { return false }

func (postgresqlEngine) ValidateRuleDefinition(ruleset.Definition) error {
	return errors.New("该数据源类型不支持规则集定义")
}

func (postgresqlEngine) DefinitionToRole(ruleset.Definition) (*api.AuditRole, error) {
	return nil, errors.New("该数据源类型不支持规则集定义")
}

func (postgresqlEngine) RoleToDefinition(*api.AuditRole) (*ruleset.Definition, error) {
	return nil, errors.New("该数据源类型不支持规则集定义")
}

func (e postgresqlEngine) classifyChange(_ *model.CoreDataSource, text string) (Change, error) {
	var change Change
	var err error
	change.Type, change.ChangeOperation, err = dba.ClassifySQLChange(e.Kind(), text)
	if err == nil {
		err = dba.CheckPostgresSubmission(text)
	}
	return change, err
}

func (e postgresqlEngine) ValidateChange(src *model.CoreDataSource, text string, orderType int) error {
	return validateChangeType(e, src, text, orderType)
}

func (postgresqlEngine) RequiresDBAApproval(command string) (bool, error) {
	requirement, err := dba.Check("postgres", command)
	return requirement.Required, err
}
