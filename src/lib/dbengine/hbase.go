package dbengine

import (
	"encoding/json"
	"errors"

	"Yearning-go/src/lib/vars"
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

// The gateway still checks the entire JSON, target confirmation and rules.
func (hbaseEngine) classifyChange(src *model.CoreDataSource, text string) (Change, error) {
	var change Change
	if err := src.ValidateHBase(); err != nil {
		return Change{}, err
	}
	var cmd struct {
		Op string `json:"op"`
	}
	if json.Unmarshal([]byte(text), &cmd) != nil {
		return Change{}, errors.New("请填写 HBase JSON 变更命令")
	}
	access := src.Connection.HBase.Access
	switch cmd.Op {
	case "put", "delete_version":
		change.Type = vars.DML
	case "create_table", "add_family":
		change.Type = vars.DDL
	case "drop_table", "truncate_table", "drop_family", "modify_family", "grant", "revoke", "create_namespace", "modify_namespace", "drop_namespace", "set_balancer", "set_normalizer":
		change.Type, change.ChangeCategory = vars.DDL, "ADMIN"
	default:
		return Change{}, errors.New("不支持的 HBase 变更操作")
	}
	if !src.Connection.HBase.Accepts(int32(change.Type)) || (access == "admin") != (change.ChangeCategory == "ADMIN") {
		return Change{}, errors.New("HBase 数据源用途与变更操作不匹配")
	}
	change.ChangeOperation = cmd.Op
	return change, nil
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
