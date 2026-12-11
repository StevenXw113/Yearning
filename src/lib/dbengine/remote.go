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
	if password != nil {
		wire = &api.DataSource{Kind: calls.DataSourceKind(src.DBType), SourceID: src.SourceId, Connection: src.Connection, Ip: src.IP, Port: int32(src.Port), Username: src.Username, Password: *password, Ca: src.CAFile, Cert: src.Cert, Key: src.KeyFile, AuthDb: src.AuthDatabase}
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
