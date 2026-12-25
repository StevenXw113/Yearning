package dbengine

import (
	"errors"

	"Yearning-go/src/model"

	"engine/api"
	"engine/dba"
	"engine/mongodb"
	"engine/ruleset"
)

func init() { register(model.DBTypeMongoDB, mongoEngine{}) }

// mongoEngine 是 MongoDB 的引擎实现。
// MongoDB 没有「库→表」的固定结构：库是 database，表是 collection，
// 字段来自文档抽样，索引来自 listIndexes。
type mongoEngine struct{ remoteSource }

func (mongoEngine) Kind() string { return "mongodb" }

func (mongoEngine) DBType() int { return model.DBTypeMongoDB }

func (mongoEngine) Policy() Policy {
	return Policy{
		SupportsDDL:   true,
		DocumentModel: true,
		Retry:         RetryByEvidence,
		Query:         FlavorMongo,
	}
}

// ValidateConnection MongoDB 的地址在 connection 命名空间里，不回退读旧 ip/port。
func (mongoEngine) ValidateConnection(src *model.CoreDataSource) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	return src.Connection.Validate("mongodb")
}

func (mongoEngine) RuleDialect() ruleset.Dialect { return ruleset.DialectMongoDB }

// SupportsRuleDefinition MongoDB 的规则集以 Definition 为权威形态。
func (mongoEngine) SupportsRuleDefinition() bool { return true }

// ValidateRuleDefinition 校验 MongoDB 规则集 Definition。
func (mongoEngine) ValidateRuleDefinition(def ruleset.Definition) error {
	return ruleset.ValidateMongoDefinition(def)
}

// DefinitionToRole 把 MongoDB 规则集 Definition 转成引擎请求规则。
func (mongoEngine) DefinitionToRole(def ruleset.Definition) (*api.AuditRole, error) {
	role := ruleset.MongoDefinitionToAPI(def)
	if role == nil {
		return nil, errors.New("MongoDB 规则集转换失败")
	}
	return role, nil
}

// RoleToDefinition 把引擎请求规则转回 MongoDB 规则集 Definition。
func (mongoEngine) RoleToDefinition(role *api.AuditRole) (*ruleset.Definition, error) {
	if role == nil {
		return nil, errors.New("规则集为空")
	}
	def := ruleset.MongoDefinitionFromAPI(role)
	return &def, nil
}

func (mongoEngine) classifyChange(_ *model.CoreDataSource, text string) (Change, error) {
	cmd, err := mongodb.ParseCommand(text)
	if err != nil {
		return Change{}, errors.New("请填写 MongoDB 命令 JSON：" + err.Error())
	}
	kind, err := mongodb.Validate(cmd)
	if err != nil {
		return Change{}, err
	}
	change := Change{Type: kind}
	change.ChangeOperation = cmd[0].Key
	if mongodb.IsAdmin(cmd) {
		change.ChangeCategory = "ADMIN"
	}
	return change, nil
}

func (e mongoEngine) ValidateChange(src *model.CoreDataSource, text string, orderType int) error {
	return validateChangeType(e, src, text, orderType)
}

// RequiresDBAApproval MongoDB 的高危命令需要 DBA 特批。
func (mongoEngine) RequiresDBAApproval(command string) (bool, error) {
	requirement, err := dba.Check("mongodb", command)
	return requirement.Required, err
}
