package dbengine

import (
	"Yearning-go/src/model"
	"context"
	"engine/api"
	"errors"
)

type ObjectRequest = api.ObjectRequest
type ObjectDetail = api.ObjectDetail

func (rejected) ObjectTabs() []string { return []string{} }
func (rejected) InspectObject(context.Context, *model.CoreDataSource, ObjectRequest) (*ObjectDetail, error) {
	return nil, errors.New("未注册的数据源类型")
}
