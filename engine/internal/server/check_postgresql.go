package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"engine/api"
	"engine/internal/postgrescheck"
	"engine/internal/sqltext"
	"engine/postgresconn"
	"engine/queryguard"
	"errors"
	"strings"
	"time"
)

func isPostgreSQLSource(src *api.DataSource) bool {
	return src != nil && strings.EqualFold(src.GetKind(), "postgres")
}

type postgresStatement struct {
	original, sql string
	fingerprint   string
	policy        postgrescheck.Statement
}

func checkPostgreSQL(ctx context.Context, req *api.CheckRequest) (reply *api.CheckReply) {
	if req.Source == nil || req.Source.Connection.Validate("postgres") != nil {
		return &api.CheckReply{Error: "PostgreSQL 原生审核需要完整数据源连接配置"}
	}
	cfg := postgresConfigRules(req.RuleSet)
	defer func() {
		if reply != nil {
			for _, rec := range reply.Records {
				tokens, _ := sqltext.Scan(rec.Sql, sqltext.Options{Dialect: sqltext.Postgres})
				kind := postgrescheck.Review(tokens, postgresConfigRules(req.RuleSet), req.Mode == "query").Kind
				completePostgresRecord(rec, kind, false, cfg)
			}
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	texts, err := sqltext.Split(req.Sql, sqltext.Options{Dialect: sqltext.Postgres})
	if err != nil || len(texts) == 0 {
		return &api.CheckReply{Ok: true, Records: []*api.Record{postgresUnknown(req.Sql, req.Schema, "PostgresSyntaxValidation", "PARSER_UNSUPPORTED", "无法完整拆分 PostgreSQL SQL")}}
	}
	var static []*api.Record
	for _, text := range texts {
		t, err := sqltext.Scan(text, sqltext.Options{Dialect: sqltext.Postgres})
		if err != nil {
			return &api.CheckReply{Ok: true, Records: []*api.Record{postgresUnknown(text, req.Schema, "PostgresSyntaxValidation", "PARSER_UNSUPPORTED", "词法边界无法核实")}}
		}
		rec := &api.Record{Sql: text, Schema: req.Schema, Status: "审核通过"}
		for _, f := range postgrescheck.Review(t, cfg, req.Mode == "query").Findings {
			addConfiguredPostgresFinding(rec, cfg, f)
		}
		static = append(static, rec)
	}
	for _, rec := range static {
		if rec.Level == 1 {
			for _, pending := range static {
				if pending.Level != 1 {
					addConfiguredPostgresFinding(pending, cfg, postgrescheck.Finding("PostgresAuditEvidence", "security", "UNKNOWN", "DENY", "NOT_CHECKED", "整单静态校验失败，未进行该语句的原生校验"))
				}
			}
			return &api.CheckReply{Ok: true, Records: static}
		}
	}
	s, err := openNativeSQL(ctx, req.Source, req.Schema, sqltext.Postgres)
	if err != nil {
		return &api.CheckReply{Ok: true, Records: []*api.Record{postgresUnknown(req.Sql, req.Schema, "PostgresAuditEvidence", "CONNECTION_UNAVAILABLE", "PostgreSQL 连接不可用，请检查连接、权限及 TLS")}}
	}
	defer s.Close()
	reply, _ = reviewPostgresSession(ctx, req, s.conn, s.options)
	return reply
}

func postgresConfigRules(role *api.AuditRole) api.PostgresRules {
	if role == nil {
		return api.PostgresRules{}
	}
	return role.PostgresRules
}

func setPostgresBudget(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, cfg api.PostgresRules, local bool) error {
	return postgresconn.Configure(ctx, q, cfg, local)
}

// Classify trusted objects before Parse/Describe and EXPLAIN. The submitted
// statement is never executed during preview, including DDL and DML.
func reviewPostgresSession(ctx context.Context, req *api.CheckRequest, conn *sql.Conn, options sqltext.Options) (*api.CheckReply, []postgresStatement) {
	cfg := postgresConfigRules(req.RuleSet)
	texts, err := sqltext.Split(req.Sql, options)
	if err != nil || len(texts) == 0 {
		return &api.CheckReply{Ok: true, Records: []*api.Record{postgresUnknown(req.Sql, req.Schema, "PostgresSyntaxValidation", "PARSER_UNSUPPORTED", "SQL 与实际会话词法不兼容")}}, nil
	}
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return &api.CheckReply{Error: "无法建立 PostgreSQL 只读审核事务"}, nil
	}
	defer tx.Rollback()
	if err := setPostgresBudget(ctx, tx, cfg, true); err != nil {
		return &api.CheckReply{Error: "PostgresSessionTimeout：无法设置审核超时和名称解析环境"}, nil
	}
	var version int
	if err := tx.QueryRowContext(ctx, "SELECT current_setting('server_version_num')::integer").Scan(&version); err != nil || version < 150000 || version >= 200000 {
		return &api.CheckReply{Ok: true, Records: []*api.Record{postgresUnknown(req.Sql, req.Schema, "PostgresAuditEvidence", "CAPABILITY_UNVERIFIED", "当前版本未适配，本实现要求 PostgreSQL 15—19；兼容内核需独立验收")}}, nil
	}
	reply := &api.CheckReply{Ok: true}
	prepared := make([]postgresStatement, 0, len(texts))
	for _, text := range texts {
		rec := &api.Record{Sql: text, Schema: req.Schema, Status: "审核通过"}
		tokens, err := sqltext.Scan(text, options)
		if err != nil {
			rec = postgresUnknown(text, req.Schema, "PostgresSyntaxValidation", "PARSER_UNSUPPORTED", "无法确定词法边界")
			reply.Records = append(reply.Records, rec)
			continue
		}
		policy := postgrescheck.Review(tokens, cfg, req.Mode == "query")
		for _, f := range policy.Findings {
			addConfiguredPostgresFinding(rec, cfg, f)
		}
		if policy.Autocommit && len(texts) != 1 {
			addConfiguredPostgresFinding(rec, cfg, postgrescheck.Finding("PostgresConcurrentIndexTransaction", "index", "HIT", "DENY", "", "CREATE INDEX CONCURRENTLY 必须单独提交，不能与事务步骤混合"))
		}
		if rec.Level == 1 {
			reply.Records = append(reply.Records, rec)
			continue
		}
		if _, err := tx.ExecContext(ctx, "SAVEPOINT yearning_review"); err != nil {
			return &api.CheckReply{Error: "审核事务已不可用"}, nil
		}
		inst, relations, evidenceErr := postgresEvidence(ctx, tx, tokens, req.Schema, req.Mode != "query")
		if evidenceErr != nil {
			addConfiguredPostgresFinding(rec, cfg, postgrescheck.Finding("PostgresAuditEvidence", "security", "UNKNOWN", "DENY", "METADATA_UNAVAILABLE", "实例或对象运行证据读取失败"))
		} else {
			for _, f := range postgrescheck.EvidenceRules(tokens, policy, cfg, inst, relations) {
				addConfiguredPostgresFinding(rec, cfg, f)
			}
		}
		// Evidence errors abort the savepoint. Do not continue native planning on it.
		if evidenceErr != nil || rec.Level == 1 {
			reply.Records = append(reply.Records, rec)
			if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT yearning_review"); err != nil {
				return &api.CheckReply{Error: "审核证据事务清理失败"}, nil
			}
			if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT yearning_review"); err != nil {
				return &api.CheckReply{Error: "审核证据事务清理失败"}, nil
			}
			continue
		}
		safeSQL, objects, fingerprint, guardErr := queryguard.PostgresSnapshot(ctx, tx, text, req.Schema, req.Mode != "query")
		if guardErr != nil {
			reason, message := "UNTRUSTED_OBJECT", "无法证明对象、类型、函数、触发器或依赖可信，普通入口拒绝"
			if errors.Is(guardErr, queryguard.ErrRelationUnavailable) {
				reason, message = "OBJECT_UNAVAILABLE", "目标对象不存在或当前角色不可见"
			}
			if errors.Is(guardErr, queryguard.ErrMetadataUnavailable) {
				reason, message = "METADATA_UNAVAILABLE", "目标目录证据读取失败"
			}
			addConfiguredPostgresFinding(rec, cfg, postgrescheck.Finding("PostgresObjectResolution", "security", "UNKNOWN", "DENY", reason, message))
		} else if p, err := tx.PrepareContext(ctx, safeSQL); err != nil {
			addConfiguredPostgresFinding(rec, cfg, postgrescheck.Finding("PostgresSyntaxValidation", "security", "UNKNOWN", "DENY", "NATIVE_VALIDATION_FAILED", "PostgreSQL 原生语法或语义校验失败，请检查目标对象、列和权限"))
		} else {
			_ = p.Close()
			addConfiguredPostgresFinding(rec, cfg, postgrescheck.Finding("PostgresSyntaxValidation", "security", "PASS", "ALLOW", "", "原生解析及语义校验已通过；执行时仍受实际权限与约束检查"))
			evidence, _ := json.Marshal(objects)
			finding := postgrescheck.Finding("PostgresObjectResolution", "security", "PASS", "ALLOW", "", "目标对象及可信定义已绑定；预检不消除并发 DDL 竞态")
			finding.Evidence, finding.EvidenceTime, finding.Source = evidence, time.Now().UTC().Format(time.RFC3339Nano), "pg_catalog"
			addConfiguredPostgresFinding(rec, cfg, finding)
			if policy.Kind == "dml" || policy.Kind == "query" && policy.Command != "SHOW" {
				planCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				var raw []byte
				err := tx.QueryRowContext(planCtx, "EXPLAIN (FORMAT JSON, VERBOSE TRUE, COSTS TRUE, ANALYZE FALSE) "+safeSQL).Scan(&raw)
				cancel()
				if err != nil {
					addConfiguredPostgresFinding(rec, cfg, postgrescheck.Finding("PostgresAuditEvidence", "query", "UNKNOWN", "DENY", "PLAN_UNAVAILABLE", "执行计划不可用或规划超时，不能按零成本放行"))
				} else if plan, err := postgrescheck.ParsePlan(raw); err != nil {
					addConfiguredPostgresFinding(rec, cfg, postgrescheck.Finding("PostgresAuditEvidence", "query", "UNKNOWN", "DENY", "PLAN_UNSUPPORTED", "执行计划缺少必要字段或超过预算"))
				} else {
					rec.Plan = raw
					for _, f := range plan.Findings(cfg) {
						addConfiguredPostgresFinding(rec, cfg, f)
					}
					if policy.Kind == "dml" {
						limit := cfg.PostgresMaxAffectRows
						if limit == 0 {
							limit = 1000
						}
						f := postgrescheck.Finding("PostgresWriteEstimate", "write", "PASS", "ALLOW", "", "已采集修改输入估算；提交前仍核对实际 command tag 行数")
						if plan.MaxNodeRows > float64(limit) {
							f.Status = "HIT"
							f.Action = "REQUIRE_APPROVAL"
							f.Message = "修改输入估算超过预算，需要数据/业务负责人审批；估算不是修改硬上限"
						}
						actual, threshold := plan.MaxNodeRows, float64(limit)
						f.Actual = &actual
						f.Threshold = &threshold
						f.Estimated = true
						f.Source = "EXPLAIN JSON"
						f = postgrescheck.ApplyPolicy([]api.Finding{f}, cfg)[0]
						addConfiguredPostgresFinding(rec, cfg, f)
					}
				}
			}
			prepared = append(prepared, postgresStatement{original: text, sql: safeSQL, fingerprint: fingerprint, policy: policy})
		}
		reply.Records = append(reply.Records, rec)
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT yearning_review"); err != nil {
			return &api.CheckReply{Error: "审核事务清理失败"}, nil
		}
		if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT yearning_review"); err != nil {
			return &api.CheckReply{Error: "审核事务清理失败"}, nil
		}
	}
	for _, rec := range reply.Records {
		tokens, _ := sqltext.Scan(rec.Sql, options)
		completePostgresRecord(rec, postgrescheck.Review(tokens, cfg, req.Mode == "query").Kind, true, cfg)
	}
	return reply, prepared
}

func completePostgresRecord(rec *api.Record, kind string, checked bool, cfg api.PostgresRules) {
	findings := postgrescheck.ApplyPolicy(postgrescheck.Complete(rec.Findings, kind, checked), cfg)
	rec.Findings, rec.RuleIDs = nil, nil
	rec.RuleID, rec.Error, rec.Status, rec.Level = "", "", "审核通过", 0
	for _, finding := range findings {
		addPostgresFinding(rec, finding)
	}
}

func addConfiguredPostgresFinding(rec *api.Record, cfg api.PostgresRules, finding api.Finding) {
	addPostgresFinding(rec, postgrescheck.ApplyPolicy([]api.Finding{finding}, cfg)[0])
}

func postgresUnknown(text, schema, id, reason, message string) *api.Record {
	rec := &api.Record{Sql: text, Schema: schema}
	addPostgresFinding(rec, postgrescheck.Finding(id, "security", "UNKNOWN", "DENY", reason, message))
	return rec
}
func addPostgresFinding(rec *api.Record, f api.Finding) {
	rec.Findings = append(rec.Findings, f)
	if f.Status == "PASS" || f.Status == "NOT_APPLICABLE" {
		return
	}
	rec.RuleIDs = append(rec.RuleIDs, f.RuleID)
	if rec.RuleID == "" {
		rec.RuleID = f.RuleID
	}
	if rec.Error != "" {
		rec.Error += "；"
	}
	rec.Error += "[" + f.RuleID + " " + f.Status + "] " + f.Message
	if f.Action == "REQUIRE_APPROVAL" {
		if rec.Level != 1 {
			rec.Level, rec.Status = 2, "需要审批"
		}
	} else if f.Action == "DENY" {
		rec.Level, rec.Status = 1, "审核不通过"
	} else if rec.Level != 1 {
		if f.Action == "OBSERVE" && rec.Level != 2 {
			rec.Level, rec.Status = 3, "观察"
		} else {
			rec.Level, rec.Status = 2, "警告"
		}
	}
}
