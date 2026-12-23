// Package dba classifies mandatory high-risk approvals without database access.
// Ordinary audit rule levels cannot disable these execution gates.
package dba

import (
	"engine/api"
	"engine/internal/sqltext"
	"engine/mongo"
	"engine/rediscommand"
	"fmt"
	"strings"
)

type Requirement struct {
	Required bool
	RuleID   string
	Message  string
}

func required(id, message string) Requirement {
	return Requirement{Required: true, RuleID: id, Message: message + "，必须完成 DBA 特批"}
}

func Valid(a *api.DBAApproval) bool {
	return a != nil && a.Approved && strings.TrimSpace(a.Approver) != "" && strings.TrimSpace(a.Reason) != ""
}

func Check(kind, command string) (Requirement, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "hbase":
		return required("HBaseChangeApproval", "HBase 数据或结构变更"), nil
	case "mongodb":
		yes, id, message, err := mongo.RequiresDBAApproval(command)
		return Requirement{Required: yes, RuleID: id, Message: message}, err
	case "redis":
		args, err := rediscommand.Split(command)
		if err != nil {
			return Requirement{}, err
		}
		if len(args) == 0 {
			return Requirement{}, fmt.Errorf("Redis 命令不能为空")
		}
		return redisRequirement(args), nil
	case "mysql", "postgres", "doris":
		d := sqltext.MySQL
		if strings.EqualFold(strings.TrimSpace(kind), "postgres") {
			d = sqltext.Postgres
		}
		stmts, err := sqltext.Split(command, sqltext.Options{Dialect: d})
		if err != nil {
			return Requirement{}, err
		}
		var result Requirement
		for _, stmt := range stmts {
			tokens, err := sqltext.Scan(stmt, sqltext.Options{Dialect: d})
			if err != nil {
				return Requirement{}, err
			}
			if r := sqlRequirementForKind(kind, tokens); r.Required && !result.Required {
				result = r
			}
			if strings.EqualFold(strings.TrimSpace(kind), "doris") && !result.Required {
				switch sqltext.Command(tokens) {
				case "INSERT", "UPDATE", "DELETE":
					result = required("doris.write.model", "Doris 写入需确认表模型、修改范围、UPSERT 覆盖、重复聚合及幂等语义")
				}
			}
		}
		// Before a connection exists the SQL mode is unknown. Detect high-risk
		// statements under either string-escape mode; native validation still
		// uses the real session settings and refuses invalid syntax.
		alternate := sqltext.Options{Dialect: d, NoBackslashEscapes: true, ANSIQuotes: true, EscapeStrings: true}
		if statements, err := sqltext.Split(command, alternate); err == nil {
			for _, stmt := range statements {
				if tokens, err := sqltext.Scan(stmt, alternate); err == nil {
					if r := sqlRequirementForKind(kind, tokens); r.Required && !result.Required {
						result = r
					}
					if strings.EqualFold(strings.TrimSpace(kind), "doris") && !result.Required {
						switch sqltext.Command(tokens) {
						case "INSERT", "UPDATE", "DELETE":
							result = required("doris.write.model", "Doris 写入需确认表模型、修改范围、UPSERT 覆盖、重复聚合及幂等语义")
						}
					}
				}
			}
		}
		return result, nil
	default:
		return Requirement{}, fmt.Errorf("不支持的数据源类型: %s", kind)
	}
}

// SQLRequirement also accepts tokens scanned with the actual database session's
// lexical settings, so execution can recheck the exact statement boundaries.
func sqlRequirementForKind(kind string, tokens []sqltext.Token) Requirement {
	if strings.EqualFold(strings.TrimSpace(kind), "postgres") {
		switch sqltext.Command(tokens) {
		case "CREATE", "ALTER", "DROP", "TRUNCATE", "COMMENT":
			return required("PostgresTableRewrite", "PostgreSQL 结构变更需确认锁、依赖、窗口及恢复方案")
		}
	}
	return SQLRequirement(tokens)
}

func SQLRequirement(tokens []sqltext.Token) Requirement {
	if len(tokens) == 0 {
		return Requirement{}
	}
	is := func(i int, words ...string) bool {
		if i >= len(tokens) {
			return false
		}
		for _, word := range words {
			if tokens[i].Is(word) {
				return true
			}
		}
		return false
	}
	if is(0, "TRUNCATE") {
		return required("sql.data.truncate", "清空表数据")
	}
	if is(0, "GRANT", "REVOKE") || is(0, "RENAME") && is(1, "USER") {
		return required("sql.account.privilege", "修改账号或访问权限")
	}
	if is(0, "CREATE", "ALTER", "DROP") && is(1, "USER", "ROLE", "GROUP") || is(0, "SET") && (is(1, "PASSWORD", "ROLE") || is(1, "SESSION", "LOCAL") && is(2, "ROLE", "AUTHORIZATION")) || is(0, "DROP", "REASSIGN") && is(1, "OWNED") {
		return required("sql.account.privilege", "修改账号或访问权限")
	}
	if is(0, "ALTER") && is(1, "DEFAULT") && is(2, "PRIVILEGES") {
		return required("sql.account.privilege", "修改默认访问权限")
	}
	if is(0, "CREATE", "ALTER", "DROP") && is(1, "POLICY") || is(0, "SET") && is(1, "DEFAULT") && is(2, "ROLE") {
		return required("sql.account.privilege", "修改访问控制策略")
	}
	if is(0, "ALTER") {
		for i := 2; i < len(tokens); i++ {
			if tokens[i].Depth != 0 {
				continue
			}
			if is(i, "OWNER") && is(i+1, "TO") || is(i, "ENABLE", "DISABLE", "FORCE", "NO") && (sqltext.Match(tokens, i+1, "ROW", "LEVEL", "SECURITY") || is(i+1, "FORCE") && sqltext.Match(tokens, i+2, "ROW", "LEVEL", "SECURITY") || is(i+1, "TRIGGER")) {
				return required("sql.account.privilege", "修改对象所有权或访问控制")
			}
		}
	}
	if is(0, "ALTER") && is(1, "SYSTEM") || is(0, "SET", "RESET") && is(1, "GLOBAL", "PERSIST", "PERSIST_ONLY") || is(0, "SET") && sqltext.Find(tokens, "GLOBAL", 0) >= 0 {
		return required("sql.instance.config", "修改数据库实例配置")
	}
	if is(0, "DO", "CALL", "EXECUTE", "PREPARE") {
		return required("sql.dynamic.execute", "执行动态 SQL 或存储过程")
	}
	if is(0, "DROP") {
		i := 1
		if is(i, "TEMPORARY", "TEMP") {
			i++
		}
		if is(i, "DATABASE", "SCHEMA", "TABLE", "VIEW", "SEQUENCE") || is(i, "MATERIALIZED") && is(i+1, "VIEW") {
			return required("sql.object.drop", "删除数据库、表或数据对象")
		}
	}
	if is(0, "RENAME") && is(1, "TABLE") {
		return required("sql.object.rename", "重命名表")
	}
	if is(0, "ALTER") && is(1, "TABLE", "DATABASE", "SCHEMA", "VIEW", "MATERIALIZED") {
		for i := 2; i < len(tokens); i++ {
			if tokens[i].Depth != 0 {
				continue
			}
			if is(i, "TRUNCATE", "DISCARD") || is(i, "EXCHANGE") && is(i+1, "PARTITION") || is(i, "REPLACE") && is(i+1, "WITH") {
				return required("sql.data.truncate", "清空或替换表及分区数据")
			}
			if is(i, "RENAME") && is(i+1, "TO", "AS") {
				return required("sql.object.rename", "重命名数据对象")
			}
			if is(i, "DROP") && !is(i+1, "INDEX", "KEY", "CONSTRAINT", "FOREIGN", "PRIMARY", "CHECK", "DEFAULT", "NOT") {
				return required("sql.structure.drop", "删除字段、分区或数据对象")
			}
		}
	}
	return Requirement{}
}

func redisRequirement(args []string) Requirement {
	name := strings.ToUpper(args[0])
	sub := ""
	if len(args) > 1 {
		sub = strings.ToUpper(args[1])
	}
	switch name {
	case "FLUSHALL", "FLUSHDB", "SHUTDOWN", "SWAPDB":
		return required("redis.instance.dangerous", "清库、关闭实例或交换数据库")
	case "RENAME", "RENAMENX":
		return required("redis.key.rename", "重命名或覆盖业务键")
	case "COPY":
		// Options start after the two key names; key values are never keywords.
		for _, option := range args[min(3, len(args)):] {
			if strings.EqualFold(option, "REPLACE") {
				return required("redis.key.overwrite", "覆盖目标业务键")
			}
		}
	case "EVAL", "EVALSHA", "EVAL_RO", "EVALSHA_RO", "FCALL", "FCALL_RO":
		return required("redis.script.execute", "执行服务端脚本或函数")
	case "REPLICAOF", "SLAVEOF":
		return required("redis.instance.replication", "修改实例主从关系")
	case "CONFIG":
		if sub == "SET" || sub == "REWRITE" || sub == "RESETSTAT" {
			return required("redis.instance.config", "修改实例配置")
		}
	case "CLIENT":
		if sub == "KILL" || sub == "PAUSE" || sub == "UNPAUSE" {
			return required("redis.instance.client", "修改实例连接状态")
		}
	case "ACL":
		if sub == "SETUSER" || sub == "DELUSER" || sub == "LOAD" || sub == "SAVE" {
			return required("redis.account.privilege", "修改用户和访问权限")
		}
	case "MODULE":
		if sub == "LOAD" || sub == "LOADEX" || sub == "UNLOAD" {
			return required("redis.module.change", "修改实例模块")
		}
	case "CLUSTER":
		switch sub {
		case "ADDSLOTS", "ADDSLOTSRANGE", "DELSLOTS", "DELSLOTSRANGE", "FAILOVER", "FORGET", "MEET", "REPLICATE", "RESET", "SET-CONFIG-EPOCH", "SETSLOT", "BUMPEPOCH", "SAVECONFIG":
			return required("redis.cluster.change", "修改集群拓扑或槽位")
		}
	case "SCRIPT", "FUNCTION":
		switch sub {
		case "LOAD", "FLUSH", "RESTORE", "CREATE", "DELETE", "KILL":
			return required("redis.script.change", "修改服务端脚本或函数")
		}
	case "MIGRATE", "RESTORE":
		return required("redis.data.migration", "跨实例迁移或恢复数据")
	}
	return Requirement{}
}
