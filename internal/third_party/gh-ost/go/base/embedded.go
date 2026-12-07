package base

import (
	"context"
	"errors"
)

// Go owns migration workers so an embedding caller can await their shutdown.
func (mctx *MigrationContext) Go(fn func()) {
	mctx.workers.Add(1)
	go func() {
		defer mctx.workers.Done()
		defer func() {
			if recover() != nil {

				mctx.SetAbortError(errors.New("gh-ost worker panicked"))
				mctx.CancelContext()
			}
		}()
		fn()
	}()
}

// Wait must be called after Migrate returns and its context has been cancelled.
func (mctx *MigrationContext) Wait() { mctx.workers.Wait() }

func ReceiveWithContext[T any](ctx context.Context, ch <-chan T) (T, error) {
	select {
	case v := <-ch:
		return v, nil
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}
