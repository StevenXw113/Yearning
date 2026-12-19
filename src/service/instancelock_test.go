package service

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// openPool 建立独立于 gorm 的原生连接池（锁探测需要异于持锁连接的连接）。
func openPool(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	pool, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := pool.Ping(); err != nil {
		t.Fatalf("ping: %v", err)
	}
	return pool
}

// TestAcquireInstanceLock 需要真实 MySQL（GET_LOCK 是 MySQL 会话级特性）：
// YEARNING_TEST_META_DSN 指向可写的元库，未设置时跳过保证 CI 无外部依赖。
// 验证核心语义：首次获取成功 → 异连接二次获取被拒 → 释放后可再抢。
func TestAcquireInstanceLock(t *testing.T) {
	dsn := os.Getenv("YEARNING_TEST_META_DSN")
	if dsn == "" {
		dsn = os.Getenv("YEARING_TEST_META_DSN")
	}
	if dsn == "" {
		t.Skip("未设置 YEARNING_TEST_META_DSN，跳过集成用例")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	first, second := openPool(t, dsn), openPool(t, dsn)
	defer first.Close()
	defer second.Close()
	lock, err := grabLock(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.verify(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := grabLock(ctx, second); !errors.Is(err, errPrimaryBusy) {
		t.Fatalf("second acquire: %v", err)
	}
	if err := lock.release(ctx); err != nil {
		t.Fatal(err)
	}
	next, err := grabLock(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.release(ctx); err != nil {
		t.Fatal(err)
	}
}
