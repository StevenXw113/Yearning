package datasource

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRedisQueryMasksSensitiveValuesAcrossReadShapes(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		args      []string
		reply     any
	}{
		{"HGET", "profile", []string{"email"}, "secret@example.test"},
		{"HMGET", "profile", []string{"email", "name"}, []any{"secret@example.test", "alice"}},
		{"HMGET", "user:email", []string{"address", "name"}, []any{"secret@example.test", "alice"}},
		{"HGETALL", "user:email", nil, map[any]any{"address": "secret@example.test"}},
		{"HGETALL", "user:email", nil, []any{"address", "secret@example.test"}},
		{"LRANGE", "user:email", []string{"0", "0"}, []any{"secret@example.test"}},
		{"SSCAN", "user:email", []string{"0"}, []any{"0", []any{"secret@example.test"}}},
		{"ZSCAN", "user:email", []string{"0"}, []any{"0", []any{"secret@example.test", "1"}}},
	} {
		t.Run(tc.name+"/"+tc.key, func(t *testing.T) {
			args := append([]string{tc.name, tc.key}, tc.args...)
			q := redisQueryWithLimit(tc.name, args, tc.reply, "email", 100)
			encoded, err := json.Marshal(q.Data)
			if err != nil {
				t.Fatal(err)
			}
			if len(q.Data) == 0 || strings.Contains(string(encoded), "secret@example.test") {
				t.Fatalf("sensitive Redis value escaped masking: %s", encoded)
			}
			if tc.key == "profile" && tc.name == "HMGET" && !strings.Contains(string(encoded), "alice") {
				t.Fatalf("ordinary hash field must remain readable: %s", encoded)
			}
		})
	}
}
