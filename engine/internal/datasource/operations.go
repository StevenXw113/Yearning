package datasource

import (
	"context"
	"engine/api"
	"engine/internal/sourceconn"
	"engine/rediscommand"
	"fmt"
)

// Source dispatches every catalog operation through the same registered adapter.
func Source(ctx context.Context, req *api.SourceRequest) *api.SourceReply {
	rep := &api.SourceReply{}
	if err := ctx.Err(); err != nil {
		rep.Error = err.Error()
		return rep
	}
	if req == nil || req.Version != api.DataSourceContractVersion || req.Source == nil {
		rep.Error = "无效的数据源操作契约版本或缺少数据源"
		return rep
	}
	d, ok := api.EngineByKind(req.Source.Kind)
	if !ok {
		rep.Error = "未注册的数据源类型"
		return rep
	}
	e := For(d.DBType)
	src := sourceconn.FromAPI(req.Source)
	src.Context = ctx
	var err error
	if err = e.ValidateConnection(src); err != nil {
		rep.Error = err.Error()
		return rep
	}
	switch req.Operation {
	case api.SourceKeyDetail:
		if e.Kind() != "redis" {
			err = fmt.Errorf("该引擎不支持键详情")
			break
		}
		var db int
		db, err = rediscommand.ParseDB(req.Database)
		if err == nil {
			rep.KeyDetail, err = RedisKeyDetail(ctx, src, db, req.Object)
		}
	case api.SourceValidate:
	case api.SourceTest:
		err = e.TestConnection(ctx, src, src.Password)
	case api.SourceDatabases:
		rep.Names, err = e.ListDatabases(ctx, src, req.HideExcluded)
	case api.SourceCollections:
		rep.Names, err = e.ListCollections(ctx, src, req.Database)
	case api.SourceTreeDatabases:
		rep.Nodes, err = e.QueryTreeDatabases(ctx, src)
	case api.SourceTreeCollections:
		rep.Nodes, err = e.QueryTreeCollections(ctx, src, req.Database)
	case api.SourceCatalogFields:
		if catalog, ok := e.(interface {
			CatalogFields(context.Context, *sourceconn.CoreDataSource, string, string) ([]FieldInfo, error)
		}); ok {
			rep.Fields, err = catalog.CatalogFields(ctx, src, req.Database, req.Object)
		} else {
			rep.Fields, err = e.TableFields(ctx, src, req.Database, req.Object)
		}
	case api.SourceFields:
		rep.Fields, err = e.TableFields(ctx, src, req.Database, req.Object)
	case api.SourceIndexes:
		rep.Indexes, err = e.TableIndexes(ctx, src, req.Database, req.Object)
	case api.SourceAdvisor:
		rep.Names, err = e.AdvisorTables(ctx, src, req.Database, req.Tables)
	case api.SourceHighlight:
		rep.Suggestions = e.Highlight(src, req.IsField, req.Database)
	case api.SourceInspect:
		rep.Detail, err = e.InspectObject(ctx, src, req.Inspect)
	default:
		err = fmt.Errorf("不支持的数据源操作: %s", req.Operation)
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	rep.Ok = true
	return rep
}
