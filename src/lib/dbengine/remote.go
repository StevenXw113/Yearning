package dbengine

import (
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/model"
	"context"
	"engine/api"
	"errors"
	"time"
)

// sourceCall only accepts server-loaded settings; connection identity cannot be supplied by the browser.
func sourceCall(ctx context.Context, src *model.CoreDataSource, req api.SourceRequest, password *string) (*api.SourceReply, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var wire *api.DataSource
	var err error
	if src == nil {
		return nil, errors.New("数据源为空")
	}
	if password != nil && src.DBType == model.DBTypeHBase {
		if err := src.ValidateHBase(); err != nil {
			return nil, err
		}
	}
	if password != nil {
		wire = &api.DataSource{Production: src.IsProduction || src.EnvironmentTag == "production", Kind: calls.DataSourceKind(src.DBType), SourceID: src.SourceId, Connection: src.Connection, Ip: src.IP, Port: int32(src.Port), Username: src.Username, Password: *password, Ca: src.CAFile, Cert: src.Cert, Key: src.KeyFile, AuthDb: src.AuthDatabase}
	} else {
		wire, err = calls.DataSourceToAPI(src)
	}
	if err != nil {
		return nil, err
	}
	wire.ExcludeDbList = src.ExcludeDbList
	wire.InsulateWordList = src.InsulateWordList
	req.Version = api.DataSourceContractVersion
	req.Source = wire
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	client, err := calls.Client()
	if err != nil {
		return nil, err
	}
	rep, err := client.Source(ctx, &req)
	if err != nil {
		return nil, err
	}
	if rep == nil || !rep.Ok {
		return nil, calls.CombineReplyErr(rep, nil)
	}
	return rep, nil
}

func KeyDetail(ctx context.Context, src *model.CoreDataSource, db, key string) (map[string]any, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceKeyDetail, Database: db, Object: key}, nil)
	if err != nil {
		return nil, err
	}
	return rep.KeyDetail, nil
}

func CatalogFields(ctx context.Context, src *model.CoreDataSource, database, object string) ([]FieldInfo, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceCatalogFields, Database: database, Object: object}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Fields, nil
}
func PreviewObject(ctx context.Context, src *model.CoreDataSource, request ObjectRequest, actor string, rules *api.AuditRole) (*api.SourceReply, error) {
	return sourceCall(ctx, src, api.SourceRequest{Operation: api.SourcePreview, Inspect: request, Actor: actor, RuleSet: rules}, nil)
}

// remoteSource 只负责公共 Source RPC 的参数和结果映射。方言差异由引擎处理，
// 未注册的类型不嵌入它，仍由 rejected 在本地拒绝请求。
type remoteSource struct{}

func (remoteSource) TestConnection(ctx context.Context, src *model.CoreDataSource, password string) error {
	_, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTest}, &password)
	return err
}

func (remoteSource) ListDatabases(ctx context.Context, src *model.CoreDataSource, hideExcluded bool) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceDatabases, HideExcluded: hideExcluded}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

func (remoteSource) ListCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceCollections, Database: db}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

func (remoteSource) QueryTreeDatabases(ctx context.Context, src *model.CoreDataSource) ([]map[string]any, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTreeDatabases}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Nodes, nil
}

func (remoteSource) QueryTreeCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]map[string]any, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTreeCollections, Database: db}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Nodes, nil
}

func (remoteSource) TableFields(ctx context.Context, src *model.CoreDataSource, db, table string) ([]FieldInfo, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceFields, Database: db, Object: table}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Fields, nil
}

func (remoteSource) TableIndexes(ctx context.Context, src *model.CoreDataSource, db, table string) ([]IndexInfo, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceIndexes, Database: db, Object: table}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Indexes, nil
}

func (remoteSource) Highlight(src *model.CoreDataSource, isField bool, db string) []map[string]string {
	ctx := context.Background()
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceHighlight, Database: db, IsField: isField}, nil)
	if err != nil {
		return nil
	}
	return rep.Suggestions
}

func (remoteSource) InspectObject(ctx context.Context, src *model.CoreDataSource, request ObjectRequest) (*ObjectDetail, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceInspect, Inspect: request}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Detail, nil
}
