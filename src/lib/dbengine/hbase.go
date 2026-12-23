package dbengine

import (
	"errors"

	"Yearning-go/src/model"
	"engine/api"
	"engine/ruleset"
)

func init() { register(model.DBTypeHBase, hbaseEngine{}) }

type hbaseEngine struct{ remoteSource }

func (hbaseEngine) Kind() string { return "hbase" }
func (hbaseEngine) DBType() int  { return model.DBTypeHBase }
func (hbaseEngine) Policy() Policy {
	return Policy{Query: FlavorHBase, Retry: RetryByEvidence, ApprovalBinding: true, SupportsDDL: true}
}
func (hbaseEngine) RuleDialect() ruleset.Dialect { return ruleset.DialectHBase }
func (hbaseEngine) SupportsRuleDefinition() bool { return false }
func (hbaseEngine) ValidateRuleDefinition(ruleset.Definition) error {
	return errors.New("HBase 不支持 Definition 规则")
}
func (hbaseEngine) DefinitionToRole(ruleset.Definition) (*api.AuditRole, error) {
	return nil, errors.New("HBase 不支持 Definition 规则")
}
func (hbaseEngine) RoleToDefinition(*api.AuditRole) (*ruleset.Definition, error) {
	return nil, errors.New("HBase 不支持 Definition 规则")
}
func (hbaseEngine) ValidateConnection(s *model.CoreDataSource) error {
	return s.ValidateHBase()
}
func (hbaseEngine) ValidateChange(s *model.CoreDataSource, _ string, kind int) error {
	if err := s.ValidateHBase(); err != nil {
		return err
	}
	if (kind != 0 && kind != 1) || !s.Connection.HBase.Accepts(int32(kind)) {
		return errors.New("HBase 数据源用途与变更类型不匹配")
	}
	return nil
}
func (hbaseEngine) RequiresDBAApproval(string) (bool, error) {
	return true, nil
}
