package server

import (
	"strings"

	"engine/api"
	"engine/internal/redischeck"
	"engine/rediscommand"
)

// isRedisSource 判断审核目标是否为 Redis 数据源（kind 由主程序按 db_type 映射）。
func isRedisSource(src *api.DataSource) bool {
	return src != nil && strings.EqualFold(src.GetKind(), "redis")
}

// checkRedis 审核 Redis 命令。
//
// 上游 bytebase 有 SQL 方言规则但没有 Redis 规则
// （common.EngineSupportSQLReview(REDIS) 返回 false，advisor 目录里也没有 redis 方言），
// 所以走 internal/redischeck：按 RESP 参数规则切词后用「命令名 + 参数形态」判定。
// req.Mode 决定审哪一种：空/write = 变更命令，query = 只读命令（写命令直接拒绝）。
// 记录字段与 SQL 侧对齐：Level 1 拦截 / 2 警告 / 3 观察，前端只拦 1。
func checkRedis(req *api.CheckRequest) *api.CheckReply {
	_, findings, err := redischeck.CheckInDB(req.Sql, req.Schema, redischeck.ConfigFromAPI(req.RuleSet, redischeck.Mode(req.GetMode())))
	if err != nil {
		return &api.CheckReply{Ok: false, Error: err.Error()}
	}
	rec := findingsRecord(strings.TrimSpace(req.Sql), req.Schema,
		redischeck.Messages(findings), redischeck.Severity(findings), redischeck.Blocked(findings) != nil)
	// Static audit knows potential write targets, but cannot confirm actual changes.
	if cmd, perr := rediscommand.Parse(req.Sql); perr == nil {
		rec.Affected = uint64(len(cmd.AffectedKeys))
		rec.AffectedKnown = false
		rec.AffectUnit = "key"
	}
	return &api.CheckReply{Ok: true, Records: []*api.Record{rec}}
}
