package server

import (
	"context"
	"engine/api"
	"engine/internal/sqltext"
)

func checkSQL(ctx context.Context, req *api.CheckRequest) *api.CheckReply {
	return checkNativeSQL(ctx, req, sqltext.MySQL)
}
