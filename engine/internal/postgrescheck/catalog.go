package postgrescheck

import "engine/api"

type RuleDefinition = api.PostgresRuleDefinition

func Catalog() []RuleDefinition {
	return api.PostgresCatalog()
}

// PostgreSQL uses the same explicit switches and error/warn/observe levels as other engines.
func ApplyPolicy(findings []api.Finding, cfg api.PostgresRules) []api.Finding {
	defs := map[string]RuleDefinition{}
	for _, r := range Catalog() {
		defs[r.ID] = r
	}
	for i := range findings {
		f := &findings[i]
		def, ok := defs[f.RuleID]
		if !ok {
			continue
		}
		if def.RequiresDBAApproval {
			f.Level = "error"
			if f.Status == "HIT" || f.Status == "UNKNOWN" {
				f.Action = "REQUIRE_APPROVAL"
			}
			continue
		}
		level := def.DefaultLevel
		if !def.RequiresDBAApproval {
			if !cfg.RuleEnabled[f.RuleID] {
				f.Status = "NOT_APPLICABLE"
				f.Action = "ALLOW"
				f.Reason = "RULE_DISABLED"
				f.Level = level
				f.Risk = "LOW"
				continue
			}
			if v := cfg.RuleLevel[f.RuleID]; v != "" {
				level = v
			}
		}
		f.Level = level
		if f.Status != "HIT" && f.Status != "UNKNOWN" {
			continue
		}
		switch level {
		case "error":
			f.Action = "DENY"
			f.Risk = "HIGH"
		case "observe":
			f.Action = "OBSERVE"
			f.Risk = "LOW"
		default:
			f.Action = "WARN"
			f.Risk = "MEDIUM"
		}
	}
	return findings
}

// Complete reports every rule, retaining unavailable evidence as UNKNOWN.
// Runtime checks are not misrepresented as preview PASS.
func Complete(existing []api.Finding, kind string, checked bool) []api.Finding {
	byID := map[string][]api.Finding{}
	for _, f := range existing {
		byID[f.RuleID] = append(byID[f.RuleID], f)
	}
	out := make([]api.Finding, 0, 84)
	for _, def := range Catalog() {
		if fs := byID[def.ID]; len(fs) > 0 {
			out = append(out, fs...)
			continue
		}
		category := def.Category
		applicable := category == "security" || category == "engine" || kind == "ddl" && category == "table" || kind == "ddl" && category == "index" || kind == "dml" && category == "write" || kind == "query" && category == "query"
		if !applicable {
			out = append(out, Finding(def.ID, category, "NOT_APPLICABLE", "ALLOW", "SCENARIO_NOT_APPLICABLE", "不属于该语句场景"))
			continue
		}
		reason := "EVIDENCE_UNAVAILABLE"
		message := "未完成该项证据采集，不能视为已通过"
		if !checked {
			reason = "NOT_CHECKED"
			message = "前置校验失败，未执行后续证据采集"
		}
		out = append(out, Finding(def.ID, category, "UNKNOWN", "DENY", reason, message))
	}
	return out
}
