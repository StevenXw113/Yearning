package api

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestRuleNamespaceBoundary(t *testing.T) {
	for _, tc := range []struct {
		data string
		ok   bool
	}{
		{`{"dml_where":true,"legacy_mysql":true}`, true},
		{`{"mongodb":{},"redis":null}`, true},
		{`{"mongodb":{"version":0,"mongo_forbid_where":false,"rule_levels":{}}}`, true},
		{`{"mongodb":{"version":1,"mongo_forbid_where":true,"rule_levels":{"MongoForbidWhere":"warn"}}}`, true},
		{`{"redis":{"version":1,"redis_require_ttl":true,"rule_levels":{"RedisRequireTtl":"warn"}}}`, true},
		{`{"mongodb":{"mongo_forbid_where":true}}`, false},
		{`{"redis":{"redis_require_ttl":true}}`, false},
		{`{"mongodb":{"version":2}}`, false},
		{`{"redis":{"version":-1}}`, false},
		{`{"mongodb":{"version":1,"typo":true}}`, false},
		{`{"redis":{"version":1,"RedisRequireTtl":true}}`, false},
		{`{"mongodb":{"version":1,"rule_levels":{"MongoMaxAffectRows":"warn"}}}`, false},
		{`{"redis":{"version":1,"rule_levels":{"RedisRequireTTL":"warn"}}}`, false},
		{`{"mongodb":{"version":1,"rule_levels":{"RedisRequireTtl":"warn"}}}`, false},
		{`{"mongodb":{"version":1,"mongo_forbid_where":false,"Mongo_Forbid_Where":true}}`, false},
		{`{"mongodb":{"version":1,"version":0}}`, false},
		{`{"mongodb":{},"MongoDB":{"version":1}}`, false},
		{`{"redis":{},"redis":{}}`, false},
	} {
		t.Run(tc.data, func(t *testing.T) {
			var r AuditRole
			err := json.Unmarshal([]byte(tc.data), &r)
			if (err == nil) != tc.ok {
				t.Fatalf("accepted=%v, want %v; err=%v", err == nil, tc.ok, err)
			}
		})
	}
}

func TestRuleNamespaceValues(t *testing.T) {
	for _, kind := range []string{"mongodb", "redis"} {
		name := "MongoForbidWhere"
		if kind == "redis" {
			name = "RedisRequireTtl"
		}
		for _, level := range []string{"error", "warn", "observe", "", "warning", "WARN", "off"} {
			r := AuditRole{MongoRules: MongoRules{Version: RulesVersion}, RedisRules: RedisRules{Version: RulesVersion}}
			levels := map[string]string{name: level}
			if kind == "mongodb" {
				r.MongoRules.RuleLevels = levels
			} else {
				r.RedisRules.RuleLevels = levels
			}
			valid := level == "error" || level == "warn" || level == "observe"
			if err := ValidateRules(kind, &r); (err == nil) != valid {
				t.Errorf("%s operational level %q: %v", kind, level, err)
			}
			data, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			var decoded AuditRole
			if err := json.Unmarshal(data, &decoded); (err == nil) != valid {
				t.Errorf("%s decoded level %q: %v", kind, level, err)
			}
		}
		for _, invalid := range []string{"null", "1", "false"} {
			data := `{"` + kind + `":{"version":1,"rule_levels":{"` + name + `":` + invalid + `}}}`
			var decoded AuditRole
			if err := json.Unmarshal([]byte(data), &decoded); err == nil {
				t.Errorf("invalid level accepted: %s", data)
			}
		}
		for _, value := range []int64{-1, 0, 1} {
			r := AuditRole{MongoRules: MongoRules{Version: RulesVersion}, RedisRules: RedisRules{Version: RulesVersion}}
			namespace := reflect.ValueOf(&r.MongoRules).Elem()
			if kind == "redis" {
				namespace = reflect.ValueOf(&r.RedisRules).Elem()
			}
			for i := 0; i < namespace.NumField(); i++ {
				field := namespace.Field(i)
				if namespace.Type().Field(i).Name == "Version" || field.Kind() != reflect.Int32 {
					continue
				}
				field.SetInt(value)
				if err := ValidateRules(kind, &r); (err == nil) != (value >= 0) {
					t.Errorf("%s %s=%d operational: %v", kind, namespace.Type().Field(i).Name, value, err)
				}
				data, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				var decoded AuditRole
				if err := json.Unmarshal(data, &decoded); (err == nil) != (value >= 0) {
					t.Errorf("%s %s=%d decoded: %v", kind, namespace.Type().Field(i).Name, value, err)
				}
				field.SetInt(0)
			}
		}
	}
}
