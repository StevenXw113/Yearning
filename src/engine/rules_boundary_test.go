package engine

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestPersistedRuleNamespaceBoundary(t *testing.T) {
	for _, tc := range []struct {
		data string
		ok   bool
	}{
		{`{"DMLWhere":true,"legacy_mysql":true,"RuleLevel":{"old":"warn"}}`, true},
		{`{"mongodb":{},"redis":null}`, true},
		{`{"mongodb":{"MongoForbidWhere":false,"RuleLevel":{}}}`, true},
		{`{"mongodb":{"MongoForbidImmutableId":true,"RuleLevel":{"MongoForbidImmutableId":"warn"}}}`, true},
		{`{"redis":{"RedisRequireTtl":true,"RuleLevel":{"RedisRequireTtl":"warn"}}}`, true},
		{`{"mongodb":{"typo":true}}`, false},
		{`{"redis":{"redis_require_ttl":true}}`, false},
		{`{"mongodb":{"RuleLevel":{"MongoMaxAffectRows":"warn"}}}`, false},
		{`{"redis":{"RuleLevel":{"RedisRequireTTL":"warn"}}}`, false},
		{`{"mongodb":{"rule_levels":{}}}`, false},
		{`{"mongodb":{"MongoForbidWhere":false,"mongoforbidwhere":true}}`, false},
		{`{"mongodb":{"MongoForbidWhere":true,"MongoForbidWhere":false}}`, false},
		{`{"mongodb":{},"MongoDB":{}}`, false},
		{`{"mongodb":{"RuleLevel":{"UnknownRule":"warn"}}}`, false},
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

func TestPersistedRuleLimits(t *testing.T) {
	for _, kind := range []string{"mongodb", "redis"} {
		for _, value := range []int64{-1, 0, 1} {
			r := AuditRole{}
			namespace := reflect.ValueOf(&r.MongoRules).Elem()
			if kind == "redis" {
				namespace = reflect.ValueOf(&r.RedisRules).Elem()
			}
			for i := 0; i < namespace.NumField(); i++ {
				field := namespace.Field(i)
				if field.Kind() != reflect.Int {
					continue
				}
				field.SetInt(value)
				data, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				var decoded AuditRole
				if err := json.Unmarshal(data, &decoded); (err == nil) != (value >= 0) {
					t.Errorf("%s %s=%d: %v", kind, namespace.Type().Field(i).Name, value, err)
				}
				field.SetInt(0)
			}
		}
	}
}
