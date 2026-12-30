package server

import (
	"context"
	"engine/internal/osc"
	"sync"
)

// Engine 负责审核、执行和查询。
type Engine struct {
	registry *engineRegistry
	osc      *osc.Manager
	oscOnce  sync.Once
}

func NewEngine() *Engine {
	return &Engine{osc: osc.NewManager()}
}

// ConfigureOSC is called before serving requests; all replicas use the same store/key.
func (e *Engine) ConfigureOSC(ctx context.Context, dsn, key string) error {
	m, err := osc.OpenManager(ctx, dsn, key)
	if err != nil {
		return err
	}
	e.osc = m
	return nil
}

// Shutdown cancels engine-owned background migrations within the caller's budget.
func (e *Engine) Shutdown(ctx context.Context) error {
	e.oscOnce.Do(func() {
		if e.osc == nil {
			e.osc = osc.NewManager()
		}
	})
	return e.osc.Shutdown(ctx)
}
