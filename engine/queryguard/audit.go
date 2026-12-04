package queryguard

import "context"

// PrepareAudit guards native Parse/Prepare and EXPLAIN too: PostgreSQL may run
// IMMUTABLE routines while planning, even without ANALYZE or statement execution.
// PostgreSQL callers must isolate search_path to pg_catalog inside a read-only transaction.
func PrepareAudit(ctx context.Context, db Queryer, text, schema, kind string) (string, error) {
	return prepare(ctx, db, text, schema, kind, true)
}
