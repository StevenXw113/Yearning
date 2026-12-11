package server

import (
	"context"
	"engine/governance"
	"engine/sqlpool"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestExecPoolLiveConcurrentReuseDuringRotation(t *testing.T) {
	source := nativeTestSource(t, "mysql")
	shared, err := mysqlPool(source, "")
	if err != nil {
		t.Fatal("live MySQL pool creation failed")
	}
	defer shared.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var probe int
	if err := shared.QueryRowContext(ctx, "SELECT 1").Scan(&probe); err != nil {
		t.Fatal("live connection probe failed")
	}
	var charset string
	if err := shared.QueryRowContext(ctx, "SELECT @@character_set_connection").Scan(&charset); err != nil || charset != "utf8mb4" {
		t.Fatal("direct MySQL connector did not preserve utf8mb4 charset")
	}
	var workers sync.WaitGroup
	for worker := range 8 {
		workers.Go(func() {
			for i := range 12 {
				_, release, err := governance.Default.Acquire(ctx, source, fmt.Sprint(worker), governance.Read)
				if err != nil {
					t.Error("bounded pool test admission failed")
					return
				}
				func() {
					defer release()
					lease, err := mysqlPool(source, "")
					if err != nil {
						t.Error("live shared lease failed")
						return
					}
					var value int
					err = lease.QueryRowContext(ctx, "SELECT 1").Scan(&value)
					if lease.DB != shared.DB || err != nil || value != 1 {
						t.Error("live active pool was evicted or returned incorrect data")
					}
					lease.Close()
					rotatedSource := *source
					rotatedSource.SourceID = fmt.Sprintf("security-pool-%d-%d", worker, i)
					rotated, err := mysqlPool(&rotatedSource, "")
					if err != nil {
						t.Error("live rotated lease failed")
						return
					}
					err = rotated.QueryRowContext(ctx, "SELECT 1").Scan(&value)
					rotated.Close()
					if err != nil || value != 1 {
						t.Error("live rotated pool query failed")
					}
				}()
			}
		})
	}
	workers.Wait()
}

func TestPostgreSQLPoolLiveConcurrentReuseDuringRotation(t *testing.T) {
	source := nativeTestSource(t, "postgres")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	shared, err := connectPostgreSQL(ctx, source, "")
	if err != nil {
		t.Fatal("live PostgreSQL pool creation failed")
	}
	defer shared.Close()
	var workers sync.WaitGroup
	for worker := range 8 {
		workers.Go(func() {
			for i := range 12 {
				_, release, err := governance.Default.Acquire(ctx, source, fmt.Sprint(worker), governance.Read)
				if err != nil {
					t.Error("bounded pool test admission failed")
					return
				}
				func() {
					defer release()
					lease, err := connectPostgreSQL(ctx, source, "")
					if err != nil {
						t.Error("live shared PostgreSQL lease failed")
						return
					}
					var value int
					err = lease.QueryRowContext(ctx, "SELECT 1").Scan(&value)
					if lease.DB != shared.DB || err != nil || value != 1 {
						t.Error("live PostgreSQL active pool was evicted or returned incorrect data")
					}
					lease.Close()
					// A non-existent search_path is valid; no database/schema is changed.
					rotated, err := connectPostgreSQL(ctx, source, fmt.Sprintf("security_pool_%d_%d", worker, i))
					if err != nil {
						t.Error("live rotated PostgreSQL lease failed")
						return
					}
					err = rotated.QueryRowContext(ctx, "SELECT 1").Scan(&value)
					rotated.Close()
					if err != nil || value != 1 {
						t.Error("live rotated PostgreSQL query failed")
					}
				}()
			}
		})
	}
	workers.Wait()
	count := sqlpool.Count()
	if count > 64 {
		t.Fatal("live PostgreSQL rotation exceeded pool bound")
	}
}
