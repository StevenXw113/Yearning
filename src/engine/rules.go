package engine

import (
	"encoding/json"
	"engine/api"
)

// UnmarshalJSON validates MongoDB/Redis rule namespaces while preserving SQL fields.
func (r *AuditRole) UnmarshalJSON(data []byte) error {
	type plain AuditRole
	var next plain
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if err := api.DecodeRuleNamespaces(data, &next.MongoRules, &next.RedisRules, &next.PostgresRules); err != nil {
		return err
	}
	*r = AuditRole(next)
	return nil
}
