package dbengine

import (
	"errors"

	"Yearning-go/src/model"
	"engine/api"
	"engine/ruleset"
)

func init() { register(model.DBTypeHBase, hbaseEngine{}) }

type hbaseEngine struct{ remoteSource }

func (hbaseEngine) Kind() string                 { return "hbase" }
func (hbaseEngine) DBType() int                  { return model.DBTypeHBase }
func (hbaseEngine) Policy() Policy               { return Policy{Query: FlavorHBase, Retry: RetryUnsupported} }
func (hbaseEngine) RuleDialect() ruleset.Dialect { return ruleset.DialectHBase }
func (hbaseEngine) SupportsRuleDefinition() bool { return false }
func (hbaseEngine) ValidateRuleDefinition(ruleset.Definition) error {
	return errors.New(api.HBaseReadOnly)
}
func (hbaseEngine) DefinitionToRole(ruleset.Definition) (*api.AuditRole, error) {
	return nil, errors.New(api.HBaseReadOnly)
}
func (hbaseEngine) RoleToDefinition(*api.AuditRole) (*ruleset.Definition, error) {
	return nil, errors.New(api.HBaseReadOnly)
}
func (hbaseEngine) ValidateConnection(s *model.CoreDataSource) error {
	return s.ValidateHBase()
}
func (hbaseEngine) ValidateChange(*model.CoreDataSource, string, int) error {
	return errors.New(api.HBaseReadOnly)
}
func (hbaseEngine) RequiresDBAApproval(string) (bool, error) {
	return false, errors.New(api.HBaseReadOnly)
}
