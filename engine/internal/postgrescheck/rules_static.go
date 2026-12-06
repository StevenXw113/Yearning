package postgrescheck

import (
	"engine/api"
	"engine/internal/sqltext"
	"strings"
)

// StaticRules classifies commands explicitly, including operations rejected by
// the ordinary entry. Those operations retain their individual rule IDs.
func StaticRules(t []sqltext.Token, s Statement, cfg api.PostgresRules) []api.Finding {
	var out []api.Finding
	add := func(id, category, action, message string) {
		out = append(out, Finding(id, category, "HIT", action, "", message))
	}
	pass := func(id, category string) {
		out = append(out, Finding(id, category, "PASS", "ALLOW", "", "未发现该语句的静态风险条件"))
	}
	has := func(words ...string) bool {
		for _, w := range words {
			if contains(t, w) {
				return true
			}
		}
		return false
	}
	command := s.Command
	denyIf := func(id, category string, condition bool, message string) {
		if condition {
			add(id, category, "DENY", message)
		} else {
			pass(id, category)
		}
	}
	denyIf("PostgresExternalAccess", "security", command == "COPY" || has("PROGRAM", "LO_IMPORT", "LO_EXPORT", "PG_READ_FILE", "PG_READ_BINARY_FILE", "PG_WRITE_FILE"), "文件、PROGRAM 与 COPY 导入导出需要专门授权及对账，普通入口拒绝")
	denyIf("PostgresSecurityPolicyChange", "security", has("OWNER", "SECURITY", "POLICY", "RLS") || sqltext.Has(t, "ROW", "LEVEL", "SECURITY"), "安全定义、所有权或 RLS 变更必须使用专项安全流程")
	denyIf("PostgresSessionParameterChange", "security", command == "SET" || command == "RESET" || has("SET_CONFIG"), "用户不能改变角色、会话授权或受控 GUC")
	denyIf("PostgresAdministrativeCommand", "security", has("ROLE", "SUBSCRIPTION", "PUBLICATION", "SYSTEM", "REPLICATION"), "管理及复制对象不允许普通工单执行")
	denyIf("PostgresDynamicStatement", "security", command == "DO" || command == "CALL" || command == "EXECUTE" || command == "PREPARE", "动态 SQL、过程与不可静态审查的命令必须使用版本绑定模板")
	secret := false
	for _, tok := range t {
		if tok.Is("PASSWORD") || tok.Is("SECRET") || tok.Is("TOKEN") || tok.Is("ACCESS_KEY") {
			secret = true
		}
		if tok.Literal && (strings.Contains(strings.ToLower(tok.Text), "postgres://") || strings.Contains(strings.ToLower(tok.Text), "password=")) {
			secret = true
		}
	}
	denyIf("PostgresCredentialExposure", "security", secret, "SQL 包含凭据或敏感连接串，拒绝保存及执行该内容")
	denyIf("PostgresReadOnlySemantics", "security", s.Kind == "query" && (has("INTO", "NEXTVAL", "SETVAL") || sqltext.Has(t, "FOR", "UPDATE") || sqltext.Has(t, "FOR", "SHARE")), "只读查询包含写入或行锁副作用")
	denyIf("PostgresTransactionBoundary", "engine", has("BEGIN", "COMMIT", "ROLLBACK", "SAVEPOINT") || command == "START", "事务边界由执行器管理")
	if s.Kind == "ddl" {
		if command == "DROP" || command == "TRUNCATE" {
			add("PostgresDestructiveDDL", "table", "REQUIRE_APPROVAL", "破坏性操作必须绑定恢复来源、负责人、窗口和 DBA 特批")
		} else {
			pass("PostgresDestructiveDDL", "table")
		}
		denyIf("PostgresCascadeDDL", "table", has("CASCADE"), "CASCADE 依赖闭包未批准，普通入口拒绝")
		if command == "ALTER" {
			add("PostgresTableRewrite", "table", "REQUIRE_APPROVAL", "按子命令评估锁和重写；必须确认窗口与恢复方案")
		} else {
			pass("PostgresTableRewrite", "table")
		}
		denyIf("PostgresConcurrentIndexTransaction", "index", has("CONCURRENTLY") && !s.Autocommit, "该并发命令未适配独立非事务执行能力")
		for _, rule := range []struct {
			id      string
			yes     bool
			message string
		}{
			{"PostgresConstraintScan", has("REFERENCES", "CHECK") || sqltext.Has(t, "SET", "NOT", "NULL"), "添加或验证约束可能扫描历史数据，需要审批和锁预算"},
			{"PostgresConstraintValidation", sqltext.Has(t, "NOT", "VALID"), "约束尚未验证历史数据，必须安排独立 VALIDATE 及核验"},
			{"PostgresUniqueConstraint", has("PRIMARY", "UNIQUE", "EXCLUDE"), "核实唯一性、NULL 语义、依赖和索引创建影响"},
			{"PostgresColumnDataLoss", sqltext.Has(t, "DROP", "COLUMN") || has("TYPE", "COLLATE"), "删除列或类型/精度/排序语义变更需业务确认和恢复证明"},
			{"PostgresDefaultValueChange", has("DEFAULT"), "DEFAULT 影响后续写入，不能视为已更新历史数据"},
			{"PostgresAddedColumnRewrite", command == "ALTER" && has("ADD") && has("DEFAULT"), "新增列默认值须按版本及表达式易变性评估重写风险"},
			{"PostgresIndexChange", has("INDEX", "INCLUDE"), "索引变更需核实约束依赖、宽度、重复定义与工作负载；低使用计数不能证明可删除"},
		} {
			if rule.yes {
				action := "REQUIRE_APPROVAL"
				if rule.id == "PostgresDefaultValueChange" {
					action = "WARN"
				}
				add(rule.id, "table", action, rule.message)
			} else {
				pass(rule.id, "table")
			}
		}
		denyIf("PostgresPartitionChange", "table", has("PARTITION", "ATTACH", "DETACH"), "分区边界、约束和父子锁尚无本次专项授权")
		denyIf("PostgresIntegrityProtection", "security", has("DISABLE", "REPLICA", "TRIGGER", "POLICY") || sqltext.Has(t, "ROW", "LEVEL", "SECURITY"), "禁用完整性、RLS 或修改复制行为禁止普通入口")
		denyIf("PostgresStorageChange", "table", has("UNLOGGED", "TABLESPACE", "PERSISTENCE", "STORAGE") || sqltext.Has(t, "SET", "LOGGED"), "持久性、表空间和存储策略必须专项验证")
		denyIf("PostgresDDLReadCost", "query", has("SELECT", "MATERIALIZED", "REFRESH") || sqltext.Has(t, "AS", "TABLE"), "含读取的 DDL 必须叠加查询与目标状态的专项审核")
		denyIf("PostgresMaintenanceOperation", "engine", has("VACUUM", "CLUSTER", "REINDEX", "REPACK"), "维护操作必须走独立能力、空间、事务和进度审核，禁止普通入口")
	}
	if s.Kind == "dml" {
		if command == "INSERT" {
			out = append(out, Finding("PostgresWritePredicate", "write", "NOT_APPLICABLE", "ALLOW", "INSERT_TARGET", "INSERT 范围由显式列、输入与实际行数约束"))
		}
		if (command == "UPDATE" || command == "DELETE") && sqltext.Find(t, "WHERE", 0) >= 0 && boundedPredicate(t[sqltext.Find(t, "WHERE", 0)+1:]) {
			pass("PostgresWritePredicate", "write")
		}
		if command == "INSERT" {
			i := sqltext.Find(t, "INTO", 0)
			_, end := sqltext.TableAt(t, i+1)
			if i >= 0 && end < len(t) && t[end].Is("(") {
				pass("PostgresInsertColumnList", "write")
			}
		} else {
			pass("PostgresInsertColumnList", "write")
		}
		denyIf("PostgresUpdateSourceUniqueness", "write", command == "UPDATE" && contains(t, "FROM") || command == "DELETE" && contains(t, "USING"), "多来源修改需要目录唯一性证明，不接受采样证明")
		denyIf("PostgresConflictWrite", "write", command == "MERGE" || sqltext.Has(t, "ON", "CONFLICT"), "冲突键、重复源行及分支覆盖需专项证明")
		noop := false
		for i := range t {
			if i+2 < len(t) && sqltext.Identifier(t[i]) && t[i+1].Is("=") && sqltext.Name(t[i]) == sqltext.Name(t[i+2]) {
				noop = true
			}
		}
		if command == "UPDATE" && noop {
			add("PostgresRedundantUpdate", "write", "WARN", "检测到自身赋值，可能产生无效写放大；NULL、触发器语义需业务确认")
		} else {
			pass("PostgresRedundantUpdate", "write")
		}
		denyIf("PostgresReturningOutput", "write", has("RETURNING"), "RETURNING 未获结果授权或返回预算，禁止普通变更输出")
		denyIf("PostgresImportQuality", "write", command == "COPY" || has("OVERRIDING"), "批量导入的跳过、错误行和对账策略需专项审批")
		denyIf("PostgresSkipLockedSemantics", "write", has("NOWAIT") || sqltext.Has(t, "SKIP", "LOCKED"), "任务领取语义不能作为完整处理保证，需幂等及遗漏处理方案")
		if command == "UPDATE" || command == "DELETE" {
			add("PostgresBatchRecovery", "write", "WARN", "普通工单为单次受控事务；需拆批时必须提供稳定唯一键及恢复断点，不自动生成 UPDATE LIMIT")
		} else {
			pass("PostgresBatchRecovery", "write")
		}
		denyIf("PostgresPersistentCTID", "write", has("CTID"), "ctid 不能作为跨事务持久断点")
		denyIf("PostgresSequenceSideEffect", "write", has("NEXTVAL", "SETVAL"), "序列不是事务回滚的无间隙资源，需独立恢复及重试语义")
		denyIf("PostgresRepeatedRowWrite", "write", t[0].Is("WITH"), "多个修改 CTE 或重复目标无法证明书写顺序等于执行顺序")
	}
	if s.Kind == "query" || s.Kind == "dml" {
		star := false
		for i, tok := range t {
			if tok.Is("*") && i > 0 && (t[i-1].Is("SELECT") || t[i-1].Is(",") || t[i-1].Is(".")) {
				star = true
			}
		}
		if star {
			add("PostgresSelectStar", "query", "WARN", "普通结果 SELECT * 需明确字段；COUNT(*) 不在此列")
		} else {
			pass("PostgresSelectStar", "query")
		}
		denyIf("PostgresRowLockQuery", "query", sqltext.Has(t, "FOR", "UPDATE") || sqltext.Has(t, "FOR", "SHARE") || sqltext.Has(t, "FOR", "KEY", "SHARE") || sqltext.Has(t, "FOR", "NO", "KEY", "UPDATE"), "行锁查询需要事务任务和锁预算")
		if has("RECURSIVE", "UNNEST", "JSON_ARRAY_ELEMENTS", "JSONB_ARRAY_ELEMENTS", "GENERATE_SERIES") {
			add("PostgresRecursiveExpansion", "query", "DENY", "递归或展开的停止条件、函数可信性和结果膨胀需专项证明")
		} else {
			pass("PostgresRecursiveExpansion", "query")
		}
		placeholders := false
		for _, tok := range t {
			if !tok.Literal && !tok.Quoted && strings.HasPrefix(tok.Text, "$") {
				placeholders = true
			}
		}
		denyIf("PostgresParameterPlan", "query", placeholders, "普通入口只授权本次实际参数，不接受未绑定占位符或泛化参数计划")
		if t[0].Is("WITH") || has("MATERIALIZED") {
			add("PostgresOptimizationBarrier", "query", "DENY", "CTE 物化与作用域未适配原生 AST，禁止普通入口；不自动改写物化策略")
		} else {
			pass("PostgresOptimizationBarrier", "query")
		}
	}
	return out
}
