package dbengine

import (
	"context"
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
type mongoEngine struct{}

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

// TestConnection 用明文口令探活连接。
func (e mongoEngine) TestConnection(ctx context.Context, src *model.CoreDataSource, password string) error {
	_, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTest}, &password)
	return err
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

// ListDatabases 列出业务库（系统库与排除库列表已由 model 层过滤）。
func (e mongoEngine) ListDatabases(ctx context.Context, src *model.CoreDataSource, hideExcluded bool) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceDatabases, HideExcluded: hideExcluded}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// ListCollections 列出库下的集合。
func (e mongoEngine) ListCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceCollections, Database: db}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// QueryTreeDatabases 查询页左树的「库」层节点。
func (e mongoEngine) QueryTreeDatabases(ctx context.Context, src *model.CoreDataSource) ([]map[string]any, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTreeDatabases}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Nodes, nil
}

// QueryTreeCollections 查询页左树的「表」层节点：key 是集合名，
// 前端据此生成 MongoDB 命令（见 front/src/views/query/tree.vue）。
func (e mongoEngine) QueryTreeCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]map[string]any, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTreeCollections, Database: db}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Nodes, nil
}

// TableFields 列出集合字段：抽样文档汇总「字段 → 出现过的 BSON 类型」。
func (e mongoEngine) TableFields(ctx context.Context, src *model.CoreDataSource, db, table string) ([]FieldInfo, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceFields, Database: db, Object: table}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Fields, nil
}

// TableIndexes 列出索引行：listIndexes 的复合索引按键顺序摊成多行
// （与 MySQL SHOW INDEX 一个索引多行的形态对齐）。
func (e mongoEngine) TableIndexes(ctx context.Context, src *model.CoreDataSource, db, table string) ([]IndexInfo, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceIndexes, Database: db, Object: table}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Indexes, nil
}

// AdvisorTables 列出供 AI 审阅的集合结构（只取字段名不取字段值）。
func (e mongoEngine) AdvisorTables(ctx context.Context, src *model.CoreDataSource, db string, tables []string) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceAdvisor, Database: db, Tables: tables}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// Highlight 补全：库名、集合名与集合字段。
func (e mongoEngine) Highlight(src *model.CoreDataSource, isField bool, db string) []map[string]string {
	ctx := context.Background()
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceHighlight, Database: db, IsField: isField}, nil)
	if err != nil {
		return nil
	}
	return rep.Suggestions
}

// ValidateChange 提交硬保底：命令必须是合法 JSON 且通过 MongoDB 命令校验。
func (mongoEngine) ValidateChange(_ *model.CoreDataSource, sql string, orderType int) error {
	cmd, err := mongodb.ParseCommand(sql)
	if err != nil {
		return errors.New("请填写 MongoDB 命令的 JSON，例如 {\"update\":\"users\",\"updates\":[...]}：" + err.Error())
	}
	kind, err := mongodb.Validate(cmd)
	if err != nil {
		return err
	}
	if kind != orderType {
		return errors.New("MongoDB 命令与工单 DDL/DML 类型不一致，请按实际类型另建工单")
	}
	return nil
}

// RequiresDBAApproval MongoDB 的高危命令需要 DBA 特批。
func (mongoEngine) RequiresDBAApproval(command string) (bool, error) {
	requirement, err := dba.Check("mongodb", command)
	return requirement.Required, err
}

// SchemaSwitchSQL MongoDB 的「库」是命令参数，不存在切库语句。

// SQLDriver MongoDB 不走 database/sql。
