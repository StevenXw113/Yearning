package dbengine

import (
	"Yearning-go/src/model"
	"context"
	"engine/api"
)

func (redisEngine) ObjectTabs() []string { return []string{"key", "preview"} }

func (e redisEngine) InspectObject(ctx context.Context, src *model.CoreDataSource, request ObjectRequest) (*ObjectDetail, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceInspect, Inspect: request}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Detail, nil
}
