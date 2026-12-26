package mongocheck

import "engine/ruleset"

// The manifest owns the public IDs. Each runtime check has one independent
// switch and severity, so two findings can never silently share a setting.
var ruleIDs = func() map[string]string {
	m, err := ruleset.ManifestFor(ruleset.DialectMongoDB)
	if err != nil {
		panic(err)
	}
	ids := make(map[string]string, len(m.Rules))
	for _, r := range m.Rules {
		if _, ok := ids[r.AuditRoleField]; ok {
			panic("duplicate MongoDB rule binding: " + r.ID)
		}
		ids[r.AuditRoleField] = r.ID
	}
	return ids
}()

func RuleID(name string) string { return ruleIDs[name] }
