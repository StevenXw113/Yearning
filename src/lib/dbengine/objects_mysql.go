package dbengine

import (
	"Yearning-go/src/model"
	"context"
	"engine/api"
)

func (sqlEngine) ObjectTabs() []string {
	return []string{"fields", "indexes", "definition", "constraints", "overview"}
}
func (dorisEngine) ObjectTabs() []string {
	return []string{"fields", "indexes", "definition", "partitions", "properties"}
}

func (e sqlEngine) InspectObject(ctx context.Context, src *model.CoreDataSource, request ObjectRequest) (*ObjectDetail, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceInspect, Inspect: request}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Detail, nil
}

func (e dorisEngine) InspectObject(ctx context.Context, src *model.CoreDataSource, request ObjectRequest) (*ObjectDetail, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceInspect, Inspect: request}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Detail, nil
}
