package postgresconn

import (
	"context"
	"database/sql"
	"engine/api"
	"fmt"
)

// Configure isolates name resolution and bounds server-side work on the same
// pinned connection or transaction that will execute the approved statement.
func Configure(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, cfg api.PostgresRules, local bool) error {
	if err := api.ValidatePostgresRules(cfg); err != nil {
		return err
	}
	statement, lock, idle := cfg.PostgresStatementTimeoutMS, cfg.PostgresLockTimeoutMS, cfg.PostgresIdleTransactionTimeoutMS
	if statement <= 0 {
		statement = 30000
	}
	if lock <= 0 {
		lock = 2000
	}
	if idle <= 0 {
		idle = 30000
	}
	for _, s := range []struct{ name, value string }{
		{"search_path", "pg_catalog"}, {"statement_timeout", fmt.Sprint(statement)}, {"lock_timeout", fmt.Sprint(lock)}, {"idle_in_transaction_session_timeout", fmt.Sprint(idle)},
		{"work_mem", fmt.Sprintf("%dkB", positive(cfg.PostgresMaxWorkMemKB, 4096))}, {"max_parallel_workers_per_gather", fmt.Sprint(cfg.PostgresMaxParallelWorkers)},
	} {
		if _, err := q.ExecContext(ctx, "SELECT pg_catalog.set_config($1,$2,$3)", s.name, s.value, local); err != nil {
			return err
		}
	}
	return nil
}

func positive(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}
