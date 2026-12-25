package server

import (
	"strings"

	"engine/api"
	"engine/internal/redischeck"
	"engine/rediscommand"
)

// checkRedis 审核 Redis 命令。
//
// （common.EngineSupportSQLReview(REDIS) 返回 false，advisor 目录里也没有 redis 方言），
// 所以走 internal/redischeck：按 RESP 参数规则切词后用「命令名 + 参数形态」判定。
// req.Mode 决定审哪一种：空/write = 变更命令，query = 只读命令（写命令直接拒绝）。
// 记录字段与 SQL 侧对齐：Level 1 拦截 / 2 警告 / 3 观察，前端只拦 1。
func checkRedis(req *api.CheckRequest) *api.CheckReply {
	_, findings, err := redischeck.CheckInDB(req.Sql, req.Schema, redischeck.ConfigFromAPI(req.RuleSet, redischeck.Mode(req.GetMode())))
	if err != nil {
		return &api.CheckReply{Ok: false, Error: err.Error()}
	}
	if advisory(req.Source) {
		if _, _, err := rediscommand.Validate(req.Sql); err != nil {
			return &api.CheckReply{Ok: false, Error: err.Error()}
		}
	}
	redisReview(req.Source, findings)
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
