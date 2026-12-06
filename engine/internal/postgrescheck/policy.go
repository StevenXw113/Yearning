// Package postgrescheck owns PostgreSQL statement policy. The lexer extracts
// conservative facts; PostgreSQL Parse/Describe remains the syntax authority.
package postgrescheck

import (
	"engine/api"
	"engine/internal/sqltext"
	"math"
	"strconv"
	"strings"
)

type Statement struct {
	Command    string
	Kind       string
	Autocommit bool
	Findings   []api.Finding
}

func Finding(id, category, status, action, reason, message string) api.Finding {
	risk := "HIGH"
	if status == "PASS" {
		risk = "LOW"
	} else if action == "WARN" || action == "OBSERVE" {
		risk = "MEDIUM"
	}
	return api.Finding{RuleID: id, Version: "1", Category: category, Status: status,
		Risk: risk, Action: action, Reason: reason, Message: message, Source: "statement"}
}

func Review(t []sqltext.Token, cfg api.PostgresRules, query bool) (s Statement) {
	s.Command = sqltext.Command(t)
	defer func() {
		if len(t) > 0 {
			s.Findings = append(s.Findings, StaticRules(t, s, cfg)...)
		}
		s.Findings = ApplyPolicy(s.Findings, cfg)
	}()
	deny := func(id, category, message string) {
		s.Findings = append(s.Findings, Finding(id, category, "HIT", "DENY", "", message))
	}
	unknown := func(message string) {
		s.Findings = append(s.Findings, Finding("PostgresSyntaxValidation", "security", "UNKNOWN", "DENY", "PARSER_UNSUPPORTED", message))
	}
	if len(t) == 0 {
		unknown("SQL 为空或无法分类")
		return s
	}
	switch s.Command {
	case "BEGIN", "START", "COMMIT", "END", "ROLLBACK", "SAVEPOINT", "RELEASE", "ABORT":
		deny("PostgresTransactionBoundary", "engine", "事务边界由执行器管理，不能提交用户事务控制语句")
	case "SELECT", "VALUES", "TABLE", "SHOW":
		s.Kind = "query"
	case "INSERT", "UPDATE", "DELETE", "MERGE", "COPY":
		s.Kind = "dml"
	case "CREATE", "ALTER", "DROP", "TRUNCATE", "COMMENT", "VACUUM", "CLUSTER", "REINDEX", "REPACK", "REFRESH":
		s.Kind = "ddl"
	default:
		deny("PostgresAdministrativeCommand", "security", "普通入口不支持该管理、维护或动态命令，请使用专项流程")
	}
	if sqltext.Find(t, "RETURNING", 0) >= 0 {
		deny("PostgresReturningOutput", "write", "变更入口不接收 RETURNING 输出，请独立申请数据查询")
	}
	for i, tok := range t {
		if tok.Is(";") {
			unknown("语句内存在未拆分的执行片段")
		}
		if tok.Is("$") {
			unknown("普通工单必须提交实际参数，不能留下未绑定占位符")
		}
		if tok.Is("INTO") && s.Kind == "query" {
			deny("PostgresReadOnlySemantics", "security", "SELECT INTO 不能作为普通查询")
		}
		if tok.Depth > 0 && (tok.Is("INSERT") || tok.Is("UPDATE") || tok.Is("DELETE") || tok.Is("MERGE")) {
			deny("PostgresReadOnlySemantics", "security", "嵌套写入或修改 CTE 无法由普通入口完整审核")
		}
		if sqltext.Match(t, i, "FOR", "UPDATE") || sqltext.Match(t, i, "FOR", "SHARE") || sqltext.Match(t, i, "FOR", "NO", "KEY") || sqltext.Match(t, i, "FOR", "KEY", "SHARE") {
			deny("PostgresRowLockQuery", "query", "行锁查询需要独立事务任务及锁预算")
		}
		if tok.Is("NEXTVAL") || tok.Is("SETVAL") {
			deny("PostgresSequenceSideEffect", "write", "序列副作用不按普通事务回滚，需专项流程")
		}
		if tok.Is("CTID") {
			deny("PostgresPersistentCTID", "write", "普通入口不接受 ctid 定位或持久断点")
		}
	}
	if query && s.Kind != "query" {
		deny("PostgresReadOnlySemantics", "security", "查询页只接收可信只读查询")
	}
	if !query && s.Kind == "query" {
		deny("PostgresReadOnlySemantics", "security", "查询应从查询入口提交")
	}
	if t[0].Is("WITH") {
		unknown("CTE 的嵌套作用域及依赖尚未完成原生 AST 适配，请拆分为普通语句")
	}
	if s.Kind == "dml" {
		if s.Command == "UPDATE" || s.Command == "DELETE" {
			w := sqltext.Find(t, "WHERE", 0)
			if w < 0 || w+1 == len(t) || !boundedPredicate(t[w+1:]) {
				deny("PostgresWritePredicate", "write", "UPDATE/DELETE 必须有可验证的有效范围；常量条件和 OR 范围不接受普通放行")
			}
			if sqltext.Find(t, "FROM", 0) >= 0 && s.Command == "UPDATE" || sqltext.Find(t, "USING", 0) >= 0 {
				deny("PostgresUpdateSourceUniqueness", "write", "多来源修改需要唯一性证明，请使用专项流程")
			}
		}
		if s.Command == "INSERT" {
			i := sqltext.Find(t, "INTO", 0)
			_, end := sqltext.TableAt(t, i+1)
			if i < 0 || end >= len(t) || !t[end].Is("(") {
				deny("PostgresInsertColumnList", "write", "INSERT 必须明确列出目标列")
			}
			if sqltext.Has(t, "ON", "CONFLICT") {
				deny("PostgresConflictWrite", "write", "ON CONFLICT 覆盖及冲突语义需专项证明")
			}
		}
	}
	if s.Kind == "ddl" {
		allowed := false
		switch s.Command {
		case "CREATE":
			allowed = sqltext.Match(t, 0, "CREATE", "TABLE") || sqltext.Match(t, 0, "CREATE", "INDEX") || sqltext.Match(t, 0, "CREATE", "UNIQUE", "INDEX")
		case "ALTER":
			allowed = sqltext.Match(t, 0, "ALTER", "TABLE")
		case "DROP":
			allowed = sqltext.Match(t, 0, "DROP", "TABLE")
		case "TRUNCATE":
			allowed = sqltext.Match(t, 0, "TRUNCATE", "TABLE")
		case "COMMENT":
			allowed = sqltext.Match(t, 0, "COMMENT", "ON", "TABLE") || sqltext.Match(t, 0, "COMMENT", "ON", "COLUMN")
		}
		if !allowed {
			unknown("尚未适配该 DDL 的权限、对象或事务能力")
		}
		if (s.Command == "DROP" || s.Command == "TRUNCATE") && sqltext.Find(t, ",", 0) >= 0 {
			unknown("破坏性操作每次只允许一个显式目标")
		}
		for _, word := range strings.Fields("CASCADE OWNER SECURITY POLICY RULE TRIGGER EXTENSION FOREIGN INHERITS PARTITION TABLESPACE UNLOGGED LIKE IDENTITY SERIAL BIGSERIAL SMALLSERIAL GENERATED COLLATE USING ACCESS ATTACH DETACH") {
			if contains(t, word) {
				deny("PostgresExtensionAuthorization", "security", "DDL 包含未批准的依赖、安全、序列或扩展能力: "+word)
			}
		}
		if !trustedDDLTypes(t) {
			deny("PostgresExtensionAuthorization", "security", "DDL 的类型或 ALTER 子命令尚未纳入可信子集，请走专项流程")
		}
		if contains(t, "SELECT") || sqltext.Has(t, "AS", "TABLE") {
			deny("PostgresDDLReadCost", "table", "包含隐含读取的 DDL 需要专项审核")
		}
		if sqltext.Find(t, "CONCURRENTLY", 0) >= 0 {
			if sqltext.Find(t, "INDEX", 0) < 0 || s.Command != "CREATE" {
				unknown("仅适配单条 CREATE INDEX CONCURRENTLY；其他并发操作请走专项流程")
			} else {
				s.Autocommit = true
			}
		}
		if cfg.PostgresRequireConcurrentIndex && s.Command == "CREATE" && sqltext.Find(t, "INDEX", 0) >= 0 && !s.Autocommit {
			deny("PostgresBlockingIndex", "index", "当前规则要求 CREATE INDEX CONCURRENTLY，请独立提交")
		}
		if s.Command == "CREATE" && sqltext.Find(t, "INDEX", 0) >= 0 && sqltext.Has(t, "IF", "NOT", "EXISTS") {
			unknown("建索引不接受 IF NOT EXISTS，不能用同名索引存在代替已批准结构的核验")
		}
		if sqltext.Has(t, "NOT", "VALID") {
			s.Findings = append(s.Findings, Finding("PostgresConstraintValidation", "table", "HIT", "WARN", "", "NOT VALID 不代表历史数据已合规，需另行提交 VALIDATE CONSTRAINT"))
		}
		if s.Command == "ALTER" {
			s.Findings = append(s.Findings, Finding("PostgresTableRewrite", "table", "HIT", "WARN", "", "ALTER TABLE 可能强锁或重写，需确认窗口、依赖与恢复方案；lock_timeout 仅限制每次取锁等待"))
		}
	}
	if cfg.PostgresMaxOffset > 0 {
		if i := sqltext.Find(t, "OFFSET", 0); i >= 0 && i+1 < len(t) {
			if n, err := strconv.Atoi(t[i+1].Text); err == nil && n > cfg.PostgresMaxOffset {
				s.Findings = append(s.Findings, Finding("PostgresPagination", "query", "HIT", "WARN", "", "OFFSET 超过规则预算，建议评审稳定排序与键集分页"))
			}
		}
	}
	return s
}

// A deliberately narrow predicate accepts column comparisons joined by AND.
// Native syntax validation still rejects malformed expressions. OR, subqueries
// and self-comparisons require a separately reviewed repair strategy.
func boundedPredicate(t []sqltext.Token) bool {
	if len(t) == 0 {
		return false
	}
	start := 0
	for i := 0; i <= len(t); i++ {
		if i < len(t) && !t[i].Is("AND") {
			continue
		}
		g := t[start:i]
		start = i + 1
		if len(g) < 3 {
			return false
		}
		j := 0
		if !sqltext.Identifier(g[j]) || g[j].Is("TRUE") || g[j].Is("FALSE") || g[j].Is("NULL") {
			return false
		}
		j++
		if j+1 < len(g) && g[j].Is(".") && sqltext.Identifier(g[j+1]) {
			j += 2
		}
		if j >= len(g) || !(g[j].Is("=") || g[j].Is("<") || g[j].Is(">")) {
			return false
		}
		j++
		if j < len(g) && g[j].Is("=") {
			j++
		}
		if j >= len(g) {
			return false
		}
		if j == len(g)-1 && (g[j].Literal || g[j].Is("TRUE") || g[j].Is("FALSE")) {
			continue
		}
		var number strings.Builder
		for _, tok := range g[j:] {
			number.WriteString(tok.Text)
		}
		if !numeric(number.String()) {
			return false
		}
	}
	return true
}
func numeric(s string) bool {
	n, err := strconv.ParseFloat(s, 64)
	return err == nil && !math.IsInf(n, 0) && !math.IsNaN(n)
}
func trustedDDLTypes(t []sqltext.Token) bool {
	types := map[string]bool{}
	for _, name := range strings.Fields("smallint integer int int2 int4 int8 bigint numeric decimal real float float4 float8 double boolean bool char character varchar text bytea date timestamp time interval json jsonb uuid") {
		types[name] = true
	}
	typeAt := func(i int) bool {
		return i < len(t) && types[strings.ToLower(sqltext.Name(t[i]))] && (i+1 == len(t) || !t[i+1].Is("."))
	}
	if sqltext.Match(t, 0, "CREATE", "TABLE") {
		open := sqltext.Find(t, "(", 0)
		if open < 0 {
			return false
		}
		end := len(t)
		for i := open + 1; i < len(t); i++ {
			if t[i].Is(")") && t[i].Depth == 0 {
				end = i
				break
			}
		}
		for _, g := range sqltext.Groups(t[open+1:end], 1) {
			if len(g) == 0 {
				return false
			}
			if g[0].Is("PRIMARY") || g[0].Is("UNIQUE") || g[0].Is("CHECK") {
				continue
			}
			if len(g) < 2 || !sqltext.Identifier(g[0]) || !types[strings.ToLower(sqltext.Name(g[1]))] || len(g) > 2 && g[2].Is(".") {
				return false
			}
		}
	}
	if sqltext.Match(t, 0, "ALTER", "TABLE") {
		i := 2
		if i < len(t) && t[i].Is("IF") {
			i += 2
		}
		if i < len(t) && t[i].Is("ONLY") {
			i++
		}
		_, i = sqltext.TableAt(t, i)
		if i >= len(t) {
			return false
		}
		for _, g := range sqltext.Groups(t[i:], 0) {
			if len(g) == 0 || !(g[0].Is("ADD") || g[0].Is("DROP") || g[0].Is("ALTER") || g[0].Is("VALIDATE")) {
				return false
			}
			if g[0].Is("ADD") {
				j := 1
				if j < len(g) && g[j].Is("COLUMN") {
					j++
				}
				if j < len(g) && g[j].Is("IF") {
					j += 3
				}
				if j < len(g) && (g[j].Is("CONSTRAINT") || g[j].Is("CHECK") || g[j].Is("PRIMARY") || g[j].Is("UNIQUE")) {
					continue
				}
				if j+1 >= len(g) || !types[strings.ToLower(sqltext.Name(g[j+1]))] || j+2 < len(g) && g[j+2].Is(".") {
					return false
				}
			}
		}
		for j, tok := range t {
			if tok.Is("TYPE") && !typeAt(j+1) {
				return false
			}
		}
	}
	return true
}
func contains(t []sqltext.Token, word string) bool {
	for _, tok := range t {
		if tok.Is(word) {
			return true
		}
	}
	return false
}
