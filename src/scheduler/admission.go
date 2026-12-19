package scheduler

import (
	"context"
	"engine/governance"
	"errors"
	"sync"

	"Yearning-go/src/lib/calls"
	"Yearning-go/src/model"
)

type orderReservation struct {
	once    sync.Once
	release func()
}

func (q *Queue) Admit(ctx context.Context, order *model.CoreSqlOrder, actor string) (func(), error) {
	if order == nil || order.WorkId == "" {
		return nil, errors.New("工单为空")
	}
	var source model.CoreDataSource
	if err := q.db().WithContext(ctx).Where("source_id = ?", order.SourceId).First(&source).Error; err != nil {
		return nil, errors.New("读取工单数据源失败")
	}
	wire, err := calls.DataSourceToAPI(&source)
	if err != nil {
		return nil, err
	}
	_, release, err := q.admission.Acquire(ctx, wire, actor, governance.Change)
	if err != nil {
		return nil, err
	}
	r := &orderReservation{release: release}
	if _, loaded := q.capacity.LoadOrStore(order.WorkId, r); loaded {
		release()
		return nil, errors.New("该工单已有执行请求")
	}
	return func() {
		r.once.Do(func() { q.capacity.CompareAndDelete(order.WorkId, r); r.release() })
	}, nil
}

func (q *Queue) Release(workID string) {
	if value, ok := q.capacity.LoadAndDelete(workID); ok {
		r := value.(*orderReservation)
		r.once.Do(r.release)
	}
}
