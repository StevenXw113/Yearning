package server

import (
	"context"
	"engine/api"
	"engine/postgresconn"
)

func observePostgres(ctx context.Context, s *nativeSQLSession, cfg api.PostgresRules, cancel context.CancelCauseFunc) (func(), error) {
	return postgresconn.Observe(ctx, s.pool, s.conn, cfg, cancel)
}
