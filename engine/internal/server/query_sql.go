package server

import (
	"context"
	"database/sql"
	"engine/api"
	"engine/internal/postgrescheck"
	"engine/internal/sqltext"
	"engine/queryguard"
	"fmt"
	"strings"
	"time"
)

func queryDialect(ctx context.Context, d sqltext.Dialect, req *api.QueryRequest) *api.QueryReply {
	// Reject writes before connecting. The caller still enforces read-only execution.
	raw, err := sqltext.Split(req.Sql, sqltext.Options{Dialect: d})
	if err != nil {
		return &api.QueryReply{Error: err.Error()}
	}
	for _, text := range raw {
		if !isReadOnlyQuery(text) || queryguard.Check(text, normalizeKind(req.Kind)) != nil {
			return &api.QueryReply{Ok: true, Records: []*api.Record{{Sql: text, Level: 1, Error: "查询页仅允许只读语句，变更请走工单申请"}}}
		}
	}
	if req.Source == nil || normalizeKind(req.Source.Kind) != normalizeKind(req.Kind) {
		return &api.QueryReply{Error: "查询原生校验需要匹配的数据源"}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s, err := openNativeSQL(ctx, req.Source, req.Schema, d)
	if err != nil {
		return &api.QueryReply{Error: "连接原生审核数据源失败: " + err.Error()}
	}
	defer s.Close()
	txOptions := &sql.TxOptions{ReadOnly: true}
	if normalizeKind(req.Kind) == "doris" {
		txOptions = nil
	}
	tx, err := s.conn.BeginTx(ctx, txOptions)
	if err != nil {
		return &api.QueryReply{Error: "无法建立只读审核事务"}
	}
	defer tx.Rollback()
	if d == sqltext.Postgres {
		if _, err := tx.ExecContext(ctx, "SET LOCAL search_path TO pg_catalog"); err != nil {
			return &api.QueryReply{Error: "无法隔离查询名称解析环境"}
		}
	}
	stmts, err := sqltext.Split(req.Sql, s.options)
	if err != nil {
		return &api.QueryReply{Error: err.Error()}
	}
	recs := make([]*api.Record, 0, len(stmts))
	for _, text := range stmts {
		rec := &api.Record{Sql: text, InsulateWordList: splitList(req.InsulateWordList)}
		tokens, scanErr := sqltext.Scan(text, s.options)
		if scanErr != nil {
			rec.Level, rec.Error = 1, scanErr.Error()
		} else if !nativeReadOnly(tokens) {
			rec.Level, rec.Error = 1, "查询页仅允许只读语句"
		} else if safeSQL, err := queryguard.Prepare(ctx, tx, text, req.Schema, normalizeKind(req.Kind)); err != nil {
			rec.Level, rec.Error = 1, err.Error()
		} else if prepared, err := tx.PrepareContext(ctx, safeSQL); err != nil {
			rec.Level, rec.Error = 1, fmt.Sprintf("数据库原生语法/语义校验失败: %v", err)
		} else {
			_ = prepared.Close()
			if advisory(req.Source) {
				review := auditTokens(tokens, d, text, req.Schema, req.RuleSet, reviewRules(req.RuleSet, d))
				advisePolicy(req.Source, review)
				rec.Level, rec.Status, rec.Error = review.Level, review.Status, review.Error
			}
		}
		recs = append(recs, rec)
	}
	return &api.QueryReply{Ok: true, Records: recs}
}

func nativeReadOnly(t []sqltext.Token) bool {
	if len(t) == 0 || !queryReadOnlyPrefixes[strings.ToLower(t[0].Text)] {
		return false
	}
	if t[0].Is("SHOW") || t[0].Is("DESC") || t[0].Is("DESCRIBE") {
		return true
	}
	for i, v := range t {
		if v.Is("INTO") || v.Is("ANALYZE") || v.Is("ANALYSE") {
			return false
		}
		if v.Is("FOR") && i+1 < len(t) && (t[i+1].Is("UPDATE") || t[i+1].Is("SHARE") || t[i+1].Is("NO") || t[i+1].Is("KEY")) {
			return false
		}
		for _, word := range queryWriteKeywords {
			if v.Is(word) {
				return false
			}
		}
	}
	return true
}
func querySQL(ctx context.Context, r *api.QueryRequest) *api.QueryReply {
	return queryDialect(ctx, sqltext.MySQL, r)
}
func queryPostgreSQL(ctx context.Context, r *api.QueryRequest) *api.QueryReply {
	if texts, err := sqltext.Split(r.Sql, sqltext.Options{Dialect: sqltext.Postgres}); err == nil {
		for _, text := range texts {
			if queryguard.Check(text, "postgres") != nil {
				return &api.QueryReply{Ok: true, Records: []*api.Record{{Sql: text, Level: 1, Error: "查询页仅允许只读语句，变更请走工单申请"}}}
			}
			tokens, _ := sqltext.Scan(text, sqltext.Options{Dialect: sqltext.Postgres})
			rec := &api.Record{Sql: text}
			for _, f := range postgrescheck.Review(tokens, postgresReviewRules(r.Source, r.RuleSet), true).Findings {
				addPostgresFinding(rec, f)
			}
			if rec.Level == 1 {
				return &api.QueryReply{Ok: true, Records: []*api.Record{rec}}
			}
		}
	}
	if r.Source == nil || normalizeKind(r.Source.Kind) != "postgres" || normalizeKind(r.Kind) != "postgres" {
		return &api.QueryReply{Error: "PostgreSQL 查询需要匹配的数据源"}
	}
	if r.RuleSet != nil {
		if err := api.ValidateRules("postgres", r.RuleSet); err != nil {
			return &api.QueryReply{Error: err.Error()}
		}
	}
	reply := checkPostgreSQL(ctx, &api.CheckRequest{Sql: r.Sql, Schema: r.Schema, Source: r.Source, RuleSet: r.RuleSet, Mode: "query"})
	for _, rec := range reply.Records {
		rec.InsulateWordList = splitList(r.InsulateWordList)
	}
	return &api.QueryReply{Ok: reply.Ok, Error: reply.Error, Records: reply.Records}
}
func queryDoris(ctx context.Context, r *api.QueryRequest) *api.QueryReply {
	if r.Source == nil || normalizeKind(r.Source.Kind) != "doris" || normalizeKind(r.Kind) != "doris" {
		return &api.QueryReply{Error: "Doris 查询需要匹配的数据源"}
	}
	reply := checkDoris(ctx, &api.CheckRequest{Sql: r.Sql, Schema: r.Schema, Source: r.Source, RuleSet: r.RuleSet, Mode: "query"})
	for _, record := range reply.Records {
		record.InsulateWordList = splitList(r.InsulateWordList)
	}
	return &api.QueryReply{Ok: reply.Ok, Error: reply.Error, Records: reply.Records}
}
