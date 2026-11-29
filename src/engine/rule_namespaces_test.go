package engine

import (
	"encoding/json"
	"testing"
)

func TestAuditRoleMongoPersistenceNamespace(t *testing.T) {
	var role AuditRole
	data := []byte(`{"DMLWhere":true,"MaxAffectRows":23,"RuleLevel":{"DMLWhere":"warn"},"mongodb":{"version":1,"MongoForbidEmptyFilter":true,"MongoMaxAffectRows":17,"MongoForbidImmutableId":true,"RuleLevel":{"MongoForbidEmptyFilter":"observe"}}}`)
	if err := json.Unmarshal(data, &role); err != nil {
		t.Fatal(err)
	}
	if !role.DMLWhere || role.MaxAffectRows != 23 || role.RuleLevel["DMLWhere"] != "warn" {
		t.Fatalf("MySQL semantics changed: %+v", role)
	}
	if !role.MongoForbidEmptyFilter || role.MongoMaxAffectRows != 17 || !role.MongoForbidImmutableID {
		t.Fatalf("Mongo persistence values lost: %+v", role)
	}
	out, err := json.Marshal(role)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(out, &wire); err != nil {
		t.Fatal(err)
	}
	if _, ok := wire["MongoForbidEmptyFilter"]; ok {
		t.Fatal("Mongo field persisted flat")
	}
	var mongo map[string]json.RawMessage
	if err := json.Unmarshal(wire["mongodb"], &mongo); err != nil {
		t.Fatal(err)
	}
	if string(mongo["MongoMaxAffectRows"]) != "17" || string(mongo["RuleLevel"]) != `{"MongoForbidEmptyFilter":"observe"}` {
		t.Fatalf("nested Mongo values lost: %s", out)
	}
	var old AuditRole
	if err := json.Unmarshal([]byte(`{"MongoForbidEmptyFilter":true,"MongoMaxAffectRows":99}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.MongoForbidEmptyFilter || old.MongoMaxAffectRows != 0 {
		t.Fatal("obsolete flat Mongo persistence accepted")
	}
}

func TestAuditRoleRedisPersistenceNamespace(t *testing.T) {
	var role AuditRole
	if err := json.Unmarshal([]byte(`{"redis":{"version":1,"RedisForbidDangerous":true,"RedisMaxWriteKeys":12,"RedisRequireTtl":true,"RuleLevel":{"RedisForbidDangerous":"warn"}}}`), &role); err != nil {
		t.Fatal(err)
	}
	if !role.RedisForbidDangerous || role.RedisMaxWriteKeys != 12 || !role.RedisRequireTTL {
		t.Fatalf("Redis persistence values lost: %+v", role)
	}
	out, err := json.Marshal(role)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(out, &wire); err != nil {
		t.Fatal(err)
	}
	if _, ok := wire["RedisForbidDangerous"]; ok {
		t.Fatal("Redis field persisted flat")
	}
	var redis map[string]json.RawMessage
	if err := json.Unmarshal(wire["redis"], &redis); err != nil {
		t.Fatal(err)
	}
	if string(redis["RedisMaxWriteKeys"]) != "12" || string(redis["RuleLevel"]) != `{"RedisForbidDangerous":"warn"}` {
		t.Fatalf("nested Redis values lost: %s", out)
	}
	var old AuditRole
	if err := json.Unmarshal([]byte(`{"RedisForbidDangerous":true,"RedisMaxWriteKeys":99}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.RedisForbidDangerous || old.RedisMaxWriteKeys != 0 {
		t.Fatal("obsolete flat Redis persistence accepted")
	}
}
