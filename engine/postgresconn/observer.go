package postgresconn

import (
	"context"
	"database/sql"
	"engine/api"
	"fmt"
	"time"
)

// Observe cancels only the captured PID and backend_start pair. Monitoring
// never terminates unrelated blockers or pretends CPU is a per-query GUC.
func Observe(ctx context.Context, pool interface {
	Conn(context.Context) (*sql.Conn, error)
}, executing *sql.Conn, cfg api.PostgresRules, cancel context.CancelCauseFunc) (func(), error) {
	checkHealth := api.PostgresRuleBlocks(cfg, "PostgresInstanceHealth")
	checkAge := api.PostgresRuleBlocks(cfg, "PostgresTransactionAge")
	if !checkHealth && !checkAge {
		return func() {}, nil
	}
	var pid int
	var started time.Time
	if err := executing.QueryRowContext(ctx, `SELECT pid,backend_start FROM pg_catalog.pg_stat_activity WHERE pid=pg_backend_pid()`).Scan(&pid, &started); err != nil {
		return nil, err
	}
	conn, err := pool.Conn(ctx)
	if err != nil {
		return nil, err
	}
	watch, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer conn.Close()
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-watch.Done():
				return
			case <-tick.C:
				check, finish := context.WithTimeout(watch, time.Second)
				var age float64
				var active, archive int
				var lag sql.NullFloat64
				err := conn.QueryRowContext(check, `SELECT coalesce(extract(epoch FROM(clock_timestamp()-a.xact_start))*1000,0),
 (SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE state='active' AND pid<>pg_backend_pid()),
 (SELECT CASE WHEN last_failed_time>coalesce(last_archived_time,'epoch') THEN failed_count ELSE 0 END FROM pg_catalog.pg_stat_archiver),
 CASE WHEN pg_catalog.pg_is_in_recovery() THEN pg_catalog.pg_wal_lsn_diff(pg_catalog.pg_last_wal_receive_lsn(),pg_catalog.pg_last_wal_replay_lsn()) ELSE (SELECT max(pg_catalog.pg_wal_lsn_diff(pg_catalog.pg_current_wal_lsn(),replay_lsn)) FROM pg_catalog.pg_stat_replication) END
 FROM pg_catalog.pg_stat_activity a WHERE pid=$1 AND backend_start=$2`, pid, started).Scan(&age, &active, &archive, &lag)
				finish()
				if err == sql.ErrNoRows || watch.Err() != nil {
					return
				}
				reason := ""
				if err != nil && checkHealth {
					reason = "PostgresInstanceHealth：执行监控证据丢失"
				} else if err != nil && checkAge {
					reason = "PostgresTransactionAge：无法核实事务年龄"
				} else if checkAge && age > float64(positive(cfg.PostgresMaxSnapshotAgeMS, 60000)) {
					reason = "PostgresTransactionAge：事务或快照年龄超过预算"
				} else if checkHealth && (active > positive(cfg.PostgresMaxActiveSessions, 20) || archive > 0 || cfg.PostgresMaxReplicationLagBytes > 0 && (!lag.Valid || lag.Float64 > float64(cfg.PostgresMaxReplicationLagBytes))) {
					reason = "PostgresInstanceHealth：实例活动、归档或复制超过预算"
				}
				if reason != "" {
					signal, finish := context.WithTimeout(context.Background(), time.Second)
					var canceled bool
					_ = conn.QueryRowContext(signal, `SELECT pg_catalog.pg_cancel_backend(pid) FROM pg_catalog.pg_stat_activity WHERE pid=$1 AND backend_start=$2`, pid, started).Scan(&canceled)
					finish()
					cancel(fmt.Errorf("%s", reason))
					return
				}
			}
		}
	}()
	return func() { stop(); <-done }, nil
}
