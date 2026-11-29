package engine

import (
	"encoding/json"
	"engine/api"
)

const RulesVersion = api.RulesVersion

// UnmarshalJSON validates MongoDB/Redis while preserving legacy SQL fields.
func (r *AuditRole) UnmarshalJSON(data []byte) error {
	type plain AuditRole
	var next plain
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if err := api.DecodeRuleNamespaces(data, &next.MongoRules, &next.RedisRules); err != nil {
		return err
	}
	*r = AuditRole(next)
	return nil
}
