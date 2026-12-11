package datasource

import (
	"errors"
	"sync"
)

var querySlots = struct {
	sync.Mutex
	active map[string]int
}{active: map[string]int{}}

func acquireQuerySlot(user string, limit int) (func(), error) {
	if limit <= 0 {
		limit = 2
	}
	querySlots.Lock()
	defer querySlots.Unlock()
	if querySlots.active[user] >= limit {
		return nil, errors.New("PostgresQueryRuntimeLimit：用户查询并发超过规则预算")
	}
	querySlots.active[user]++
	return func() {
		querySlots.Lock()
		defer querySlots.Unlock()
		querySlots.active[user]--
		if querySlots.active[user] == 0 {
			delete(querySlots.active, user)
		}
	}, nil
}
