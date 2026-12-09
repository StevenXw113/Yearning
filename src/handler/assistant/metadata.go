package assistant

import (
	"context"
	"errors"
	"slices"
	"strings"

	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
)

// This interface deliberately has no query, explain or execution method.
type metadataReader interface {
	ListDatabases(context.Context, *model.CoreDataSource, bool) ([]string, error)
	ListCollections(context.Context, *model.CoreDataSource, string) ([]string, error)
	TableFields(context.Context, *model.CoreDataSource, string, string) ([]dbengine.FieldInfo, error)
	TableIndexes(context.Context, *model.CoreDataSource, string, string) ([]dbengine.IndexInfo, error)
}

type tableMetadata struct {
	Name    string
	Fields  []dbengine.FieldInfo
	Indexes []dbengine.IndexInfo
}

func allowedSource(user, id, operation string) (*model.CoreDataSource, error) {
	p := permission.NewPermissionService(model.DB()).CreatePermissionList(user)
	allowed := slices.Contains(p.QuerySource, id) || slices.Contains(p.DMLSource, id) || slices.Contains(p.DDLSource, id)
	if operation == "select" {
		allowed = slices.Contains(p.QuerySource, id) || slices.Contains(p.DMLSource, id) || slices.Contains(p.DDLSource, id)
	}
	if operation == "insert" || operation == "update" || operation == "delete" {
		allowed = slices.Contains(p.DMLSource, id)
	}
	if operation == "ddl" {
		allowed = slices.Contains(p.DDLSource, id)
	}
	if !allowed || user == "" || id == "" {
		return nil, fail(6002)
	}
	var source model.CoreDataSource
	if model.DB().Where("source_id = ?", id).First(&source).Error != nil {
		return nil, fail(6002)
	}
	return &source, nil
}

func Sources(c yee.Context) error {
	user := username(c)
	p := permission.NewPermissionService(model.DB()).CreatePermissionList(user)
	ids := append(append(append([]string{}, p.QuerySource...), p.DMLSource...), p.DDLSource...)
	rows := []model.CoreDataSource{}
	if len(ids) > 0 {
		if err := model.DB().Select("source_id,source,db_type").Where("source_id IN ?", ids).Find(&rows).Error; err != nil {
			return respond(c, nil, fail(6002))
		}
	}
	out := []map[string]any{}
	for _, s := range rows {
		out = append(out, map[string]any{"source_id": s.SourceId, "source": s.Source, "db_type": s.DBType, "kind": dbengine.For(s.DBType).Kind(), "can_query": slices.Contains(p.QuerySource, s.SourceId) || slices.Contains(p.DMLSource, s.SourceId) || slices.Contains(p.DDLSource, s.SourceId), "can_dml": slices.Contains(p.DMLSource, s.SourceId), "can_ddl": slices.Contains(p.DDLSource, s.SourceId) && dbengine.For(s.DBType).Policy().SupportsDDL, "supported": s.DBType >= 0 && s.DBType <= 4})
	}
	return respond(c, map[string]any{"sources": out, "dialects": []string{"mysql", "postgres", "mongodb", "redis", "doris"}, "is_admin": permission.IsSuperUser(user)}, nil)
}

func Metadata(c yee.Context) error {
	s, err := allowedSource(username(c), c.QueryParam("source_id"), "")
	if err != nil {
		return respond(c, nil, err)
	}
	var reader metadataReader = dbengine.For(s.DBType)
	ctx := c.Request().Context()
	dbs, err := reader.ListDatabases(ctx, s, true)
	if err != nil {
		return respond(c, nil, errors.New("元数据读取失败，请检查数据源连接与目录读取权限"))
	}
	out := map[string]any{"databases": dbs, "tables": []string{}, "fields": []dbengine.FieldInfo{}, "indexes": []dbengine.IndexInfo{}, "flow_id": s.FlowID}
	database, table := c.QueryParam("data_base"), c.QueryParam("table")
	if database == "" {
		return respond(c, out, nil)
	}
	if !slices.Contains(dbs, database) {
		return respond(c, nil, fail(6002))
	}
	tables := []string{}
	if s.DBType != model.DBTypeRedis {
		tables, err = reader.ListCollections(ctx, s, database)
	}
	if err != nil {
		return respond(c, nil, errors.New("表目录读取失败"))
	}
	out["tables"] = tables
	if table != "" {
		meta, err := readTables(ctx, s, database, []string{table})
		if err != nil {
			return respond(c, nil, err)
		}
		out["fields"], out["indexes"] = meta[0].Fields, meta[0].Indexes
	}
	return respond(c, out, nil)
}

func readTables(ctx context.Context, s *model.CoreDataSource, database string, names []string) ([]tableMetadata, error) {
	if len(names) == 0 || len(names) > 12 || database == "" {
		return nil, fail(6004)
	}
	var reader metadataReader = dbengine.For(s.DBType)
	dbs, err := reader.ListDatabases(ctx, s, true)
	if err != nil {
		return nil, errors.New("数据库目录读取失败")
	}
	if !slices.Contains(dbs, database) {
		return nil, fail(6002)
	}
	if s.DBType == model.DBTypeRedis {
		out := []tableMetadata{}
		for _, name := range names {
			if name == "" || len(name) > 512 {
				return nil, fail(6004)
			}
			out = append(out, tableMetadata{Name: name})
		}
		return out, nil
	}
	listed, err := reader.ListCollections(ctx, s, database)
	if err != nil {
		return nil, errors.New("表目录读取失败")
	}
	out := []tableMetadata{}
	for _, name := range names {
		if !slices.Contains(listed, name) || s.DBType != model.DBTypeMongoDB && !dbengine.IsValidIdentifier(name) {
			return nil, fail(6002)
		}
		if s.DBType == model.DBTypeMongoDB {
			meta, err := mongoCatalog(ctx, s, database, name)
			if err != nil {
				return nil, err
			}
			out = append(out, meta)
			continue
		}
		f, err := reader.TableFields(ctx, s, database, name)
		if err != nil || len(f) == 0 || len(f) > 500 {
			return nil, errors.New("字段元数据不完整，已停止生成")
		}
		if s.DBType == model.DBTypeDoris {
			for j := range f {
				f[j].Collation = "utf8mb4_bin"
				t := strings.ToLower(f[j].Type)
				t = strings.ReplaceAll(t, "datetimev2", "datetime")
				t = strings.ReplaceAll(t, "datev2", "date")
				t = strings.ReplaceAll(t, "decimalv3", "decimal")
				t = strings.ReplaceAll(t, "decimalv2", "decimal")
				if t == "string" {
					t = "longtext"
				}
				f[j].Type = t
			}
		}
		i, err := reader.TableIndexes(ctx, s, database, name)
		if err != nil {
			return nil, errors.New("索引元数据读取失败，已停止生成")
		}
		out = append(out, tableMetadata{Name: name, Fields: f, Indexes: i})
	}
	return out, nil
}

func orderKind(operation string) int {
	if operation == "ddl" {
		return vars.DDL
	}
	return vars.DML
}
func mandatory(f dbengine.FieldInfo) bool {
	return strings.EqualFold(f.Null, "NO") && f.Default == nil && !strings.Contains(strings.ToLower(f.Extra), "auto_increment") && !strings.Contains(strings.ToLower(f.Extra), "generated")
}
