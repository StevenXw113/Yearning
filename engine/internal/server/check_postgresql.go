package server

import (
	"context"
	"engine/api"
	"engine/internal/sqltext"
	"strings"
)

func isPostgreSQLSource(src *api.DataSource) bool {
	return src != nil && strings.EqualFold(src.GetKind(), "postgres")
}
func checkPostgreSQL(ctx context.Context, req *api.CheckRequest) *api.CheckReply {
	return checkNativeSQL(ctx, req, sqltext.Postgres)
}
