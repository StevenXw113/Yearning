package service

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

const (
	instanceLockName = "yearning_primary_instance" // compatible with single-instance deployments
	lockInterval     = 2 * time.Second
	lockTimeout      = 2 * time.Second
)

var errPrimaryBusy = errors.New("另一 Yearning 实例正在运行")

type primaryLock interface {
	verify(context.Context) error
	release(context.Context) error
}

type mysqlLock struct{ conn *sql.Conn }

// Only contention is a standby condition. A failed query is not evidence of a leader.
func elect(ctx context.Context, standby bool, retry time.Duration, acquire func(context.Context) (primaryLock, error)) (primaryLock, error) {
	waiting := false
	for ctx.Err() == nil {
		probe, cancel := context.WithTimeout(ctx, lockTimeout)
		lock, err := acquire(probe)
		cancel()
		if !standby || !errors.Is(err, errPrimaryBusy) {
			return lock, err
		}
		if !waiting {
			slog.Info("waiting for primary lock")
			waiting = true
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(retry):
		}
	}
	return nil, ctx.Err()
}

func grabLock(ctx context.Context, pool *sql.DB) (primaryLock, error) {
	if pool == nil {
		return nil, errors.New("元数据库连接池尚未初始化")
	}
	conn, err := pool.Conn(ctx)
	if err != nil {
		return nil, err
	}
	var got sql.NullInt64
	if err = conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 0)", instanceLockName).Scan(&got); err != nil || !got.Valid {
		// The server may have granted a lock even if the response was lost.
		discard(conn)
		if err != nil {
			return nil, fmt.Errorf("GET_LOCK: %w", err)
		}
		return nil, errors.New("GET_LOCK returned NULL")
	}
	if got.Int64 != 1 {
		_ = conn.Close()
		return nil, errPrimaryBusy
	}
	return &mysqlLock{conn}, nil
}

func discard(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = conn.Close()
}

func (l *mysqlLock) verify(ctx context.Context) error {
	var ok bool
	if err := l.conn.QueryRowContext(ctx, "SELECT IS_USED_LOCK(?) = CONNECTION_ID()", instanceLockName).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return errors.New("primary lock no longer owned")
	}
	return nil
}

func (l *mysqlLock) release(ctx context.Context) error {
	// sql.Conn.Close alone returns a live, potentially still locked session to the pool.
	var ok bool
	if err := l.conn.QueryRowContext(ctx, "SELECT RELEASE_LOCK(?)", instanceLockName).Scan(&ok); err != nil || !ok {
		discard(l.conn)
		if err != nil {
			return fmt.Errorf("RELEASE_LOCK: %w", err)
		}
		return errors.New("primary lock not released")
	}
	return l.conn.Close()
}
