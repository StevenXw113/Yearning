package server

import (
	"context"
	"engine/api"
	"engine/internal/redischeck"
	"engine/internal/rediscmd"
	"engine/rediscommand"
	"engine/redisconn"
	"fmt"
	"github.com/redis/go-redis/v9"
)

func connectRedisDB(ctx context.Context, ds *api.DataSource, db int) (redis.UniversalClient, error) {
	if ds == nil {
		return nil, fmt.Errorf("数据源为空")
	}
	if err := ds.Connection.Validate("redis"); err != nil {
		return nil, err
	}
	c := ds.Connection.Redis
	return redisconn.Open(ctx, redisconn.Config{Address: c.Address, Port: c.Port, Mode: c.Mode, DB: db, Username: ds.Username, Password: ds.Password, CA: ds.Ca, Cert: ds.Cert, Key: ds.Key})
}

// execRedis validates the selected DB and current policy before opening a connection.
func (e *Engine) execRedis(ctx context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
	if _, _, err := rediscommand.Validate(req.Order.Sql); err != nil {
		return &api.ExecReply{Error: err.Error()}, nil
	}
	db, err := rediscommand.ParseDB(req.Order.DataBase)
	if err != nil {
		return &api.ExecReply{Error: err.Error()}, nil
	}
	_, findings, err := redischeck.CheckInDB(req.Order.Sql, req.Order.DataBase, redischeck.ConfigFromAPI(req.RuleSet, redischeck.ModeWrite))
	if err != nil {
		return &api.ExecReply{Error: err.Error()}, nil
	}
	redisReview(req.Source, findings)
	if redischeck.Blocked(findings) != nil {
		return &api.ExecReply{Error: redischeck.Messages(findings)}, nil
	}
	if req.Source != nil && req.Source.Connection != nil && req.Source.Connection.Redis != nil && req.Source.Connection.Redis.Mode == "proxy" {
		return &api.ExecReply{Error: "proxy 写入尚未验证 WATCH/MULTI/EXEC 语义；当前仅支持连接测试、元数据和只读查询"}, nil
	}
	client, err := connectRedisDB(ctx, req.Source, db)
	if err != nil {
		return &api.ExecReply{Error: "连接 Redis 失败: " + err.Error()}, nil
	}
	defer func() { _ = client.Close() }()
	out, err := rediscmd.Execute(ctx, client, req.Order.Sql)
	return redisExecutionReply(req.Order.Sql, out, err), nil
}

func redisExecutionReply(command string, out rediscmd.Outcome, err error) *api.ExecReply {
	rep := &api.ExecReply{Ok: err == nil && out.State == rediscmd.StateSucceeded, ExecutionState: string(out.State), AffectedKnown: out.AffectedKnown, AffectUnit: "key", RecoveryPlan: out.RecoveryPlan}
	if out.Affected >= 0 {
		rep.Affected = uint64(out.Affected)
	} else {
		rep.AffectedKnown = false
	}
	status := "执行失败"
	switch out.State {
	case rediscmd.StateSucceeded:
		status = "已执行"
	case rediscmd.StatePartial:
		status = "部分执行"
	case rediscmd.StateUnknown:
		status = "结果未知"
	}
	rec := &api.Record{Sql: command, Status: status, ExecutionState: rep.ExecutionState, Affected: rep.Affected, AffectedKnown: rep.AffectedKnown, AffectUnit: rep.AffectUnit, Error: out.Warning}
	if err != nil {
		rep.Error = err.Error()
		rec.Error = err.Error()
		if out.Warning != "" {
			rec.Error += "; " + out.Warning
		}
		rec.Level = 1
	}
	rep.Records = []*api.Record{rec}
	return rep
}
