package server

import (
	"context"
	"engine/api"
	"engine/internal/sqltext"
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
		if !isReadOnlyQuery(text) {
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
	defer s.conn.Close()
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
		} else if err := s.validate(ctx, text); err != nil {
			rec.Level, rec.Error = 1, fmt.Sprintf("数据库原生语法/语义校验失败: %v", err)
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
		for _, word := range queryWriteKeywords {
			if v.Is(word) {
				if v.Is("UPDATE") && i > 0 && (t[i-1].Is("FOR") || t[i-1].Is("KEY")) {
					continue
				}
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
	return queryDialect(ctx, sqltext.Postgres, r)
}
func queryDoris(ctx context.Context, r *api.QueryRequest) *api.QueryReply {
	return queryDialect(ctx, sqltext.MySQL, r)
}
