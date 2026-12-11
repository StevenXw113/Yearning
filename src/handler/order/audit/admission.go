package audit

import (
	"context"
	"engine/governance"
	"errors"
	"sync"

	"Yearning-go/src/lib/calls"
	"Yearning-go/src/model"
)

// The application has one primary enforced by its metadata instance lock.
// These are application admission limits; the engine separately bounds sockets.
var orderAdmission = governance.New(governance.Defaults())
var orderCapacity sync.Map // work ID -> *orderReservation

type orderReservation struct {
	once    sync.Once
	release func()
}

func admitOrder(order *model.CoreSqlOrder, actor string) (func(), error) {
	return admitOrderContext(context.Background(), order, actor)
}

func admitOrderContext(ctx context.Context, order *model.CoreSqlOrder, actor string) (func(), error) {
	if order == nil || order.WorkId == "" {
		return nil, errors.New("工单为空")
	}
	var source model.CoreDataSource
	if err := workOrderDB().Where("source_id = ?", order.SourceId).First(&source).Error; err != nil {
		return nil, errors.New("读取工单数据源失败")
	}
	wire, err := calls.DataSourceToAPI(&source)
	if err != nil {
		return nil, err
	}
	_, release, err := orderAdmission.Acquire(ctx, wire, actor, governance.Change)
	if err != nil {
		return nil, err
	}
	r := &orderReservation{release: release}
	if _, loaded := orderCapacity.LoadOrStore(order.WorkId, r); loaded {
		release()
		return nil, errors.New("该工单已有执行请求")
	}
	return func() {
		r.once.Do(func() { orderCapacity.CompareAndDelete(order.WorkId, r); r.release() })
	}, nil
}

func releaseOrderCapacity(workID string) {
	if value, ok := orderCapacity.LoadAndDelete(workID); ok {
		r := value.(*orderReservation)
		r.once.Do(r.release)
	}
}

func ConfigureAdmission(path string) error {
	c, err := governance.Load(path)
	if err != nil {
		return err
	}
	orderAdmission = governance.New(c)
	queueConfig = c
	return nil
}
