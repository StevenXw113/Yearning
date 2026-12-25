package server

import (
	"engine/api"
	"engine/internal/sqlcheck"
	"engine/internal/sqltext"
)

// Only policies whose meaning is shared with Doris enter this plan. MySQL
// primary keys, charset, AUTO_INCREMENT and B-tree rules do not describe Doris.
func dorisSharedSQLRules(role *api.AuditRole) reviewPlan {
	plan := reviewRules(role, sqltext.MySQL)
	keep := map[string]bool{
		"DDLCheckTableComment": true, "DDlCheckColumnComment": true,
		"DDLCheckColumnDefault": true, "DDLCheckFloatDouble": true,
		"DDLTablePrefix": true, "MaxTableNameLen": true,
		"DDLMaxCharLength": true, "MustHaveColumns": true,
		"DMLWhere": true, "DMLWhereExprValueIsNull": true,
		"DMLInsertColumns": true, "DMLInsertMustExplicitly": true,
		"DMLMaxInsertRows": true,
	}
	filter := func(rules []*sqlcheck.Rule) []*sqlcheck.Rule {
		out := make([]*sqlcheck.Rule, 0, len(rules))
		for _, rule := range rules {
			if keep[rule.Key] {
				out = append(out, rule)
			}
		}
		return out
	}
	plan.error, plan.warning, plan.observe = filter(plan.error), filter(plan.warning), filter(plan.observe)
	if role != nil && role.DdlCheckColumnNullable {
		rule := &sqlcheck.Rule{Key: "DDLCheckColumnNullable", Type: "COLUMN_REQUIRE_NOT_NULL"}
		switch ruleLevel(role, rule.Key) {
		case ruleLevelWarn:
			plan.warning = append(plan.warning, rule)
		case ruleLevelObserve:
			plan.observe = append(plan.observe, rule)
		default:
			plan.error = append(plan.error, rule)
		}
	}
	return plan
}

func checkDorisSharedPolicies(rec *api.Record, role *api.AuditRole, tokens []sqltext.Token, plan reviewPlan) {
	applyCustomRules(rec, role, tokens, true)
	for _, rule := range plan.all() {
		if finding := sqlcheck.Check(rule, tokens, sqltext.MySQL); finding != nil {
			addSQLPolicyFinding(rec, role, rule.Key, finding.Content, true)
		}
	}
}
