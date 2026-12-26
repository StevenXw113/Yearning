package server

import (
	"engine/api"
	"engine/internal/redischeck"
	"engine/ruleset"
	"maps"
	"slices"
)

// Only policy evaluation sites may downgrade findings. Never translate an
// arbitrary error reply: parser, read-only, scope and runtime failures stay fatal.
func advisory(s *api.DataSource) bool {
	return s != nil && s.TestAdvisory && !s.Production && s.SourceID != ""
}
func advisePolicy(s *api.DataSource, r *api.Record) {
	if !advisory(s) || r == nil || r.Level != 1 || slices.Contains(r.RuleIDs, "SQLPolicySyntax") {
		return
	}
	for _, f := range r.DorisFindings {
		if f.Status == "UNKNOWN" && f.Action == "DENY" {
			return
		}
	}
	r.Level, r.Status = 2, "规则提醒"
	for i, f := range r.DorisFindings {
		if f.Action == "DENY" {
			r.DorisFindings[i].Action = "WARN"
		}
	}
}
func adviseBatch(s *api.DataSource, records []*api.Record, before int) {
	for _, r := range records[before:] {
		advisePolicy(s, r)
	}
}
func redisReview(s *api.DataSource, hits []redischeck.Finding) {
	if !advisory(s) {
		return
	}
	for i, f := range hits {
		switch f.Rule {
		case "RedisDbScope", "RedisCommandSyntax":
			continue
		}
		if f.Level == redischeck.LevelError {
			hits[i].Level = redischeck.LevelWarn
		}
	}
}
func mongoPolicy(s *api.DataSource, role *api.AuditRole) (*api.AuditRole, error) {
	if err := api.ValidateRules("mongodb", role); err != nil {
		return nil, err
	}
	if !advisory(s) {
		return role, nil
	}
	def, err := ruleset.FromRole(ruleset.DialectMongoDB, role)
	if err != nil {
		return nil, err
	}
	for i, r := range def.Rules {
		if r.Level == ruleset.LevelError {
			def.Rules[i].Level = ruleset.LevelWarn
		}
	}
	return ruleset.Compile(def)
}
func postgresReviewRules(s *api.DataSource, role *api.AuditRole) api.PostgresRules {
	cfg := postgresConfigRules(role)
	if !advisory(s) {
		return cfg
	}
	cfg.RuleLevel = maps.Clone(cfg.RuleLevel)
	if cfg.RuleLevel == nil {
		cfg.RuleLevel = map[string]string{}
	}
	for _, r := range api.PostgresCatalog() {
		// Read-only, syntax and evidence checks are not configurable style warnings.
		if r.Category == "security" || r.ID == "PostgresSyntaxValidation" || r.ID == "PostgresAuditEvidence" || r.ID == "PostgresConcurrentIndexTransaction" {
			continue
		}
		level := cfg.RuleLevel[r.ID]
		if level == "" {
			level = r.DefaultLevel
		}
		if cfg.RuleEnabled[r.ID] && level == "error" {
			cfg.RuleLevel[r.ID] = "warn"
		}
	}
	return cfg
}
