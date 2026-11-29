package api

import (
	"encoding/json"
	"testing"
)

func TestMongoRulesNamespacedJSON(t *testing.T) {
	var role AuditRole
	if err := json.Unmarshal([]byte(`{"dml_where":true,"max_affect_rows":23,"rule_levels":{"DMLWhere":"warn"},"mongodb":{"version":1,"mongo_forbid_empty_filter":true,"mongo_max_affect_rows":17,"rule_levels":{"MongoForbidEmptyFilter":"observe"}}}`), &role); err != nil {
		t.Fatal(err)
	}
	if !role.DmlWhere || role.MaxAffectRows != 23 || role.RuleLevels["DMLWhere"] != "warn" {
		t.Fatalf("MySQL flat rules changed: %+v", role)
	}
	if !role.MongoForbidEmptyFilter || role.MongoMaxAffectRows != 17 {
		t.Fatalf("nested Mongo values not read: %+v", role)
	}
	data, err := json.Marshal(role)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	if _, ok := wire["mongo_forbid_empty_filter"]; ok {
		t.Fatal("Mongo switch leaked into MySQL namespace")
	}
	var mongo map[string]json.RawMessage
	if err := json.Unmarshal(wire["mongodb"], &mongo); err != nil {
		t.Fatal(err)
	}
	if string(mongo["mongo_max_affect_rows"]) != "17" || string(mongo["rule_levels"]) != `{"MongoForbidEmptyFilter":"observe"}` {
		t.Fatalf("Mongo namespace lost values: %s", data)
	}
	var old AuditRole
	if err := json.Unmarshal([]byte(`{"mongo_forbid_empty_filter":true,"mongo_max_affect_rows":99}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.MongoForbidEmptyFilter || old.MongoMaxAffectRows != 0 {
		t.Fatal("obsolete flat Mongo configuration was accepted")
	}
}

func TestRedisRulesNamespacedJSON(t *testing.T) {
	var role AuditRole
	if err := json.Unmarshal([]byte(`{"redis":{"version":1,"redis_forbid_dangerous":true,"redis_max_write_keys":12,"redis_key_prefix":"app:","redis_require_ttl":true,"rule_levels":{"RedisForbidDangerous":"warn"}}}`), &role); err != nil {
		t.Fatal(err)
	}
	if !role.RedisForbidDangerous || role.RedisMaxWriteKeys != 12 || role.RedisKeyPrefix != "app:" || !role.RedisRequireTtl {
		t.Fatalf("nested Redis values not read: %+v", role)
	}
	data, err := json.Marshal(role)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	if _, ok := wire["redis_forbid_dangerous"]; ok {
		t.Fatal("Redis field leaked into MySQL namespace")
	}
	var redis map[string]json.RawMessage
	if err := json.Unmarshal(wire["redis"], &redis); err != nil {
		t.Fatal(err)
	}
	if string(redis["redis_max_write_keys"]) != "12" || string(redis["rule_levels"]) != `{"RedisForbidDangerous":"warn"}` {
		t.Fatalf("Redis values lost: %s", data)
	}
	var old AuditRole
	if err := json.Unmarshal([]byte(`{"redis_forbid_dangerous":true,"redis_max_write_keys":99}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.RedisForbidDangerous || old.RedisMaxWriteKeys != 0 {
		t.Fatal("obsolete flat Redis configuration was accepted")
	}
}
