package server

import (
	"context"
	"engine/api"
	"engine/dba"
	"engine/governance"
	"engine/internal/customrules"
	"engine/internal/sqlcheck"
	"engine/internal/sqltext"
	"fmt"
	"strings"
	"time"
)

func (e *Engine) Check(ctx context.Context, req *api.CheckRequest) (*api.CheckReply, error) {
	if req == nil || strings.TrimSpace(req.Sql) == "" {
		return &api.CheckReply{Error: "SQL 不能为空"}, nil
	}
	h, err := e.handler(req.Source.GetKind())
	if err != nil {
		return &api.CheckReply{Error: err.Error()}, nil
	}
	if err := api.ValidateRules(h.kind, req.RuleSet); err != nil {
		return &api.CheckReply{Error: err.Error()}, nil
	}
	ctx, release, err := governance.Default.Acquire(ctx, req.Source, req.Actor, governance.Review)
	if err != nil {
		return &api.CheckReply{Error: err.Error()}, nil
	}
	defer release()
	started := time.Now()
	defer func() { governance.Default.ObserveExecution(governance.Review, time.Since(started)) }()
	if !hasDBAPolicy(h.kind) || req.GetMode() == "query" {
		return h.check(ctx, req)
	}
	requirement, err := dba.Check(h.kind, req.Sql)
	if err != nil {
		return &api.CheckReply{Error: "高危操作识别失败: " + err.Error()}, nil
	}
	copy := *req
	if requirement.Required && req.GetMode() != "query" {
		copy.RuleSet = dbaAuditRules(h.kind, req.RuleSet)
	}
	reply, err := h.check(ctx, &copy)
	if req.GetMode() != "query" {
		appendDBARecords(reply, h.kind, req.Sql, req.Schema)
	}
	return reply, err
}

// customStatus 把自研规则的级别渲染成审核状态文案。
func customStatus(l customrules.Level) string {
	switch l {
	case customrules.LevelWarning:
		return "警告"
	case customrules.LevelInfo:
		return "观察"
	default:
		return "审核不通过"
	}
}

// firstKeyword 返回语句跳过前导空白与注释（-- 行注释 / # 行注释 / /* */ 块注释）
// 后的首个单词（大写）；无法取到时返回空串。拆分器产出的语句是干净的原文切片，
// 首个关键字足以可靠区分语句类别。
func firstKeyword(text string) string {
	i := 0
	for i < len(text) {
		switch c := text[i]; {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '-' && i+1 < len(text) && text[i+1] == '-':
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case c == '#':
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			end := strings.Index(text[i+2:], "*/")
			if end < 0 {
				return ""
			}
			i += end + 4
		default:
			j := i
			for j < len(text) && !isSpaceByte(text[j]) {
				j++
			}
			return strings.ToUpper(text[i:j])
		}
	}
	return ""
}

// isDDLStatement 按首个关键字判断语句是否为 DDL（ALTER/CREATE/DROP/TRUNCATE/RENAME）。
func isDDLStatement(text string) bool {
	switch firstKeyword(text) {
	case "ALTER", "CREATE", "DROP", "TRUNCATE", "RENAME":
		return true
	}
	return false
}

// appendMultiDDLCheck 落实规则集的 DdlMultiToCommit（是否允许一个工单内多条 DDL）。
// 该开关此前只在主程序侧可配置、随规则集下发，但引擎从未校验过（死配置）——
// 项目级工单用于跨数据源编排，与此规则不冲突：单工单内多条 DDL 的一致性管控由
// 这里兜底，想一个工单放多条 DDL 的需在规则集里显式打开开关。
// 违规时追加一条整单级错误记录（Level 1 阻断，检测页据此拦住提交/审批）。
func appendMultiDDLCheck(recs []*api.Record, stmts []string, rules *api.AuditRole) []*api.Record {
	n := 0
	for _, s := range stmts {
		if isDDLStatement(s) {
			n++
		}
	}
	if n <= 1 || rules == nil || rules.GetDdlMultiToCommit() {
		return recs
	}
	return append(recs, &api.Record{
		Sql:    "(整单校验)",
		Status: "审核不通过",
		Level:  1,
		Error: fmt.Sprintf("工单包含 %d 条 DDL 语句，规则集未开启「允许工单内多条 DDL」(DDLMultiToCommit)。"+
			"请拆分为多个工单提交，或使用项目级工单批量管理", n),
	})
}

// auditSQLStatement evaluates local policy facts. Native validation is performed
// separately on the same statement before a successful audit is returned.
func auditSQLStatement(_ context.Context, dialect sqltext.Dialect, text, schema string, role *api.AuditRole, plan reviewPlan) (*api.Record, []sqltext.Token) {
	tokens, err := sqltext.Scan(text, sqltext.Options{Dialect: dialect})
	if err != nil {
		return &api.Record{Sql: text, Schema: schema, Status: "语法错误", Level: 1, Error: "SQL 词法错误: " + err.Error()}, nil
	}
	return auditTokens(tokens, dialect, text, schema, role, plan), tokens
}

func auditTokens(tokens []sqltext.Token, dialect sqltext.Dialect, text, schema string, role *api.AuditRole, plan reviewPlan) *api.Record {
	rec := &api.Record{Sql: text, Schema: schema, Status: "审核通过"}
	if f, ok := runCustomRules(role, text, schema, tokens); ok {
		rec.Error = fmt.Sprintf("[%s] %s", f.Title, f.Content)
		rec.Status, rec.Level = customStatus(f.Level), uint32(f.Level)
		return rec
	}
	for _, g := range []struct {
		rules  []*sqlcheck.Rule
		status string
		level  uint32
	}{{plan.error, "审核不通过", 1}, {plan.warning, "警告", 2}, {plan.observe, "观察", 3}} {
		for _, rule := range g.rules {
			if f := sqlcheck.Check(rule, tokens, dialect); f != nil {
				rec.Error = fmt.Sprintf("[%s] %s", f.Title, f.Content)
				rec.Status, rec.Level = g.status, g.level
				rec.RuleID = rule.Key
				return rec
			}
		}
	}
	return rec
}

func findingsRecord(sql, schema, msgs string, severity int, blocked bool) *api.Record {
	rec := &api.Record{Sql: sql, Schema: schema, Status: "审核通过"}
	if msgs == "" {
		return rec
	}
	rec.Error = msgs
	rec.Level = uint32(severity)
	rec.Status = "审核不通过"
	if !blocked {
		if rec.Level == 2 {
			rec.Status = "警告"
		} else {
			rec.Status = "观察"
		}
	}
	return rec
}

func runCustomRules(role *api.AuditRole, sql, schema string, tokens []sqltext.Token) (customrules.Finding, bool) {
	if role == nil {
		return customrules.Finding{}, false
	}
	cfg := customrules.Config{
		AllowDropDatabase: role.GetDdlEnableDropDatabase(),
		AllowDropTable:    role.GetDdlEnableDropTable(),
		ForbidTruncate:    role.GetDdlForbidTruncate(),
	}
	ctx := customrules.Context{SQL: sql, Schema: schema, Tokens: tokens}

	var hit []customrules.Finding
	for _, r := range customrules.All() {
		hit = append(hit, r.Check(cfg, ctx)...)
	}
	if len(hit) == 0 {
		return customrules.Finding{}, false
	}
	best := hit[0]
	for _, f := range hit[1:] {
		if f.Level < best.Level { // 数值越小越严重
			best = f
		}
	}
	return best, true
}
