package dbengine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"Yearning-go/src/model"

	"engine/api"
	"engine/mongo"
	"engine/mongodb"
	"engine/ruleset"
	"go.mongodb.org/mongo-driver/v2/bson"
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
		SupportsDDL:  true,
		DocumentModel: true,
		Retry:        RetryByEvidence,
		Query:        FlavorMongo,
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
func (mongoEngine) TestConnection(_ context.Context, src *model.CoreDataSource, password string) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	client, err := src.ConnectMongoWith(password)
	if err != nil {
		return err
	}
	return client.Disconnect(context.Background())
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
func (mongoEngine) ListDatabases(ctx context.Context, src *model.CoreDataSource, _ bool) ([]string, error) {
	return src.MongoDatabasesContext(ctx)
}

// ListCollections 列出库下的集合。
func (mongoEngine) ListCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]string, error) {
	return src.MongoCollectionsContext(ctx, db)
}

// QueryTreeDatabases 查询页左树的「库」层节点。
func (e mongoEngine) QueryTreeDatabases(ctx context.Context, src *model.CoreDataSource) ([]map[string]any, error) {
	names, err := e.ListDatabases(ctx, src, true)
	if err != nil {
		return nil, err
	}
	return treeNodes(names, "Schema", false, e.DBType()), nil
}

// QueryTreeCollections 查询页左树的「表」层节点：key 是集合名，
// 前端据此生成 MongoDB 命令（见 front/src/views/query/tree.vue）。
func (e mongoEngine) QueryTreeCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]map[string]any, error) {
	names, err := e.ListCollections(ctx, src, db)
	if err != nil {
		return nil, err
	}
	return treeNodes(names, "Table", true, e.DBType()), nil
}

// TableFields 列出集合字段：抽样文档汇总「字段 → 出现过的 BSON 类型」。
func (mongoEngine) TableFields(ctx context.Context, src *model.CoreDataSource, db, table string) ([]FieldInfo, error) {
	if db == "" || table == "" {
		return nil, errors.New("库名与集合名不能为空")
	}
	client, err := src.ConnectMongo()
	if err != nil {
		return nil, err
	}
	defer func() { _ = client.Disconnect(context.Background()) }()

	ctx, cancel := context.WithTimeout(ctx, model.MongoTimeout*4)
	defer cancel()
	coll := client.Database(db).Collection(table)

	// 空集合也要回空数组而不是 null，前端 rows?.length 才不会炸
	fields := []FieldInfo{}
	// 用 $sample 而不是 find().limit()：文档模型字段不固定，抽样才能覆盖到不同形态的文档
	cur, err := coll.Aggregate(ctx, bson.A{
		bson.D{{Key: "$sample", Value: bson.D{{Key: "size", Value: model.MongoSampleSize}}}},
		bson.D{{Key: "$project", Value: bson.D{{Key: "f", Value: bson.D{{Key: "$objectToArray", Value: "$$ROOT"}}}}}},
		bson.D{{Key: "$unwind", Value: "$f"}},
		bson.D{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: "$f.k"},
			{Key: "types", Value: bson.D{{Key: "$addToSet", Value: bson.D{{Key: "$type", Value: "$f.v"}}}}},
		}}},
		bson.D{{Key: "$sort", Value: bson.D{{Key: "_id", Value: 1}}}},
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	for cur.Next(ctx) {
		var row struct {
			Key   string   `bson:"_id"`
			Types []string `bson:"types"`
		}
		if err := cur.Decode(&row); err != nil {
			continue
		}
		// 同一字段在不同文档里类型可能不同，排序后再拼，保证每次输出的顺序稳定
		sort.Strings(row.Types)
		f := FieldInfo{Field: row.Key, Type: strings.Join(row.Types, " | "), Null: "YES"}
		if row.Key == "_id" {
			f.Key = "PRI"
			f.Null = "NO"
		}
		fields = append(fields, f)
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	return fields, nil
}

// TableIndexes 列出索引行：listIndexes 的复合索引按键顺序摊成多行
// （与 MySQL SHOW INDEX 一个索引多行的形态对齐）。
func (mongoEngine) TableIndexes(ctx context.Context, src *model.CoreDataSource, db, table string) ([]IndexInfo, error) {
	if db == "" || table == "" {
		return nil, errors.New("库名与集合名不能为空")
	}
	client, err := src.ConnectMongo()
	if err != nil {
		return nil, err
	}
	defer func() { _ = client.Disconnect(context.Background()) }()

	ctx, cancel := context.WithTimeout(ctx, model.MongoTimeout*4)
	defer cancel()
	icur, err := client.Database(db).Collection(table).Indexes().List(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = icur.Close(ctx) }()
	idx := []IndexInfo{}
	for icur.Next(ctx) {
		var doc struct {
			Name   string `bson:"name"`
			Unique bool   `bson:"unique"`
			Key    bson.D `bson:"key"`
		}
		if err := icur.Decode(&doc); err != nil {
			continue
		}
		idx = append(idx, mongoIndexRows(table, doc.Name, doc.Unique, doc.Key)...)
	}
	return idx, icur.Err()
}

// AdvisorTables 列出供 AI 审阅的集合结构（只取字段名不取字段值）。
func (mongoEngine) AdvisorTables(ctx context.Context, src *model.CoreDataSource, db string, tables []string) ([]string, error) {
	if db == "" {
		return nil, errors.New("库名不能为空")
	}
	if len(tables) == 0 {
		// 没选集合时按库内集合取样，限制个数避免 prompt 过长
		all, err := src.MongoCollectionsContext(ctx, db)
		if err != nil {
			return nil, err
		}
		if len(all) > model.MongoMaxSampleCollections {
			all = all[:model.MongoMaxSampleCollections]
		}
		tables = all
	}
	return src.MongoCollectionSchemaContext(ctx, db, tables)
}

// Highlight 补全：库名、集合名与集合字段。
func (mongoEngine) Highlight(src *model.CoreDataSource, isField bool, db string) []map[string]string {
	if !isField {
		dbs, err := src.MongoDatabases()
		if err != nil {
			return nil
		}
		out := make([]map[string]string, 0, len(dbs))
		for _, name := range dbs {
			out = append(out, map[string]string{"vl": name, "meta": "Schema"})
		}
		return out
	}
	if db == "" {
		return nil
	}
	colls, err := src.MongoCollections(db)
	if err != nil {
		return nil
	}
	out := make([]map[string]string, 0, len(colls))
	for _, name := range colls {
		out = append(out, map[string]string{"vl": name, "meta": "Table"})
	}
	limit := colls
	if len(limit) > 10 {
		limit = limit[:10]
	}
	fields, err := src.MongoCollectionSchema(db, limit)
	if err != nil {
		return out
	}
	for _, f := range fields {
		out = append(out, map[string]string{"vl": f, "meta": "Fields"})
	}
	return out
}

// ValidateChange 提交硬保底：命令必须是合法 JSON 且通过 MongoDB 命令校验。
func (mongoEngine) ValidateChange(_ *model.CoreDataSource, sql string) error {
	cmd, err := mongodb.ParseCommand(sql)
	if err != nil {
		return errors.New("请填写 MongoDB 命令的 JSON，例如 {\"update\":\"users\",\"updates\":[...]}：" + err.Error())
	}
	_, err = mongodb.Validate(cmd)
	return err
}

// RequiresDBAApproval MongoDB 的高危命令需要 DBA 特批。
func (mongoEngine) RequiresDBAApproval(command string) (bool, error) {
	required, _, _, err := mongo.RequiresDBAApproval(command)
	if err != nil {
		return false, err
	}
	return required, nil
}

// SchemaSwitchSQL MongoDB 的「库」是命令参数，不存在切库语句。
func (mongoEngine) SchemaSwitchSQL(string) (string, error) {
	return "", errors.New("MongoDB 不支持切库语句")
}

// SQLDriver MongoDB 不走 database/sql。
func (mongoEngine) SQLDriver() string { return "" }

// mongoIndexRows 把一个 listIndexes 文档摊平成按 Seq 编号的多行（复合索引一个键一行）。
func mongoIndexRows(collection, name string, unique bool, key bson.D) []IndexInfo {
	// _id 索引不写 unique 字段，但它天然唯一
	nonUnique := 1
	if unique || name == "_id_" {
		nonUnique = 0
	}
	rows := make([]IndexInfo, 0, len(key))
	for i, kv := range key {
		rows = append(rows, IndexInfo{
			Table:      collection,
			NonUnique:  nonUnique,
			IndexName:  name,
			Seq:        i + 1,
			ColumnName: kv.Key,
			IndexType:  mongoIndexType(kv.Value),
		})
	}
	return rows
}

// mongoIndexType 把索引键的方向/类型值翻成 MySQL 风格的索引类型名，便于与 MySQL 工单对照。
func mongoIndexType(v interface{}) string {
	switch x := v.(type) {
	case int32, int64, float64:
		return "BTREE"
	case string:
		switch x {
		case "text":
			return "TEXT"
		case "2dsphere", "2d":
			return "GEO"
		case "hashed":
			return "HASHED"
		default:
			return strings.ToUpper(x)
		}
	}
	return fmt.Sprint(v)
}
