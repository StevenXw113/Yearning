package osc

import (
	"context"
	"sync"
)

type capacityKey struct{}

// Capacity moves admission ownership from a start request to the OSC worker.
type Capacity struct {
	mu          sync.Mutex
	transferred bool
	release     func()
}

func NewCapacity(release func()) *Capacity { return &Capacity{release: release} }
func WithCapacity(ctx context.Context, c *Capacity) context.Context {
	return context.WithValue(ctx, capacityKey{}, c)
}
func (c *Capacity) ReleaseUnlessTransferred() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.transferred {
		c.release()
	}
}
func transferCapacity(ctx context.Context) func() {
	c, ok := ctx.Value(capacityKey{}).(*Capacity)
	if !ok {
		return func() {}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.transferred = true
	return c.release
}
