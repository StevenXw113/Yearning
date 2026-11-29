// Package mongocheck 实现 MongoDB 命令的静态审核。
//
// 上游 bytebase 不提供 Mongo 审核规则（common.EngineSupportSQLReview(MONGODB)
// 返回 false，advisor 目录里也没有 mongodb 方言），所以这里自研。
//
// 与 SQL 侧的根本差别：SQL 审核建立在语法树之上，而 Mongo 命令就是一段
// extended JSON，没有可审核的 AST。这里退一步，用「命令名 + 若干关键字段 +
// 操作符形态」做约束——够挡住最常见也最危险的操作（全集合改删、服务端脚本、
// 删库、无索引形态的查询）。
//
// 结构：规则注册表（rule.go）+ 共享解析层（command.go）+ 规则开关（config.go），
// 一条规则一个文件、在 init() 里注册。新增规则见 README。
//
// 分类、解析与查询安全底线复用公开 engine/mongodb；写审核保留规则开关。
// DBA 审批是不可被规则开关关闭的硬底线，审核与执行共用同一套判定。
package mongocheck

import (
	"errors"
	"fmt"

	"engine/mongodb"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Check 审核一条 MongoDB 命令（extended JSON 文本）。
//
// 返回变更类型与命中的规则；第三个返回值非 nil 表示命令本身不可用：
// 不是合法 JSON、不是变更命令（变更审核下），或是查询审核下出现的写命令。
func Check(cmdJSON string, cfg Config) (int, []Finding, error) {
	if cfg.Version != RulesVersion {
		return KindQuery, nil, fmt.Errorf("MongoDB rules version %d required", RulesVersion)
	}
	for name := range cfg.Levels {
		if _, ok := names[name]; !ok {
			return KindQuery, nil, fmt.Errorf("unknown rule level key %q", name)
		}
	}
	cmd, err := Parse(cmdJSON)
	if err != nil {
		return KindQuery, nil, err
	}

	if cfg.queryMode() {
		// explain 包着一条只读命令时，规则必须审内嵌命令，否则查询规则可被绕过。
		var query bson.D
		query, err = mongodb.QueryDocument(cmd.bson)
		if err == nil {
			cmd = FromDocument(query)
		}
	} else if cmd.Kind == KindQuery {
		err = errors.New("不是变更命令（insert / update / delete / createIndexes 等），无需提交工单")
	}
	if err != nil {
		return cmd.Kind, nil, err
	}

	// 写审核保留规则开关与级别；提交/执行仍必须经过 mongodb.Validate。
	var out []Finding
	dbaRuleID, dbaMessage, dbaRequired := DBAApprovalRequirement(cmd)
	for _, r := range All() {
		if !applies(r, cfg.mode()) {
			continue
		}
		if dbaRequired && dbaBaselineRuleSuppressed(cmd, r.Name()) {
			continue
		}
		out = append(out, r.Check(cfg, cmd)...)
	}
	if dbaRequired {
		out = append(out, Finding{
			Rule:                dbaLegacyRule(cmd.Name),
			RuleID:              dbaRuleID,
			Level:               LevelError,
			Message:             dbaMessage,
			RequiresDBAApproval: true,
		})
	}
	for i := range out {
		if out[i].RuleID == "" {
			out[i].RuleID = RuleID(out[i].Rule)
		}
	}
	return cmd.Kind, out, nil
}

// dbaLegacyRule 返回硬底线对应的旧规则名，便于存量前端按 Rule 字段分组展示。
func dbaLegacyRule(command string) string {
	if _, ok := adminCommands[command]; ok {
		return RuleAdminCommand
	}
	return RuleDropCollection
}
