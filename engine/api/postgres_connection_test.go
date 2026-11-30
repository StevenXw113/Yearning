package api

import (
	"encoding/json"
	"testing"
)

func TestPostgresConnectionNamespace(t *testing.T) {
	for _, raw := range []string{
		`{"kind":"postgres","postgres":{"address":"localhost","port":5432,"database":"business","ssl_mode":"disable"}}`,
		`{"kind":"postgres","postgres":{"address":"::1","port":5432,"database":"business db","ssl_mode":"verify-full"}}`,
	} {
		var c ConnectionConfig
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			t.Fatal(err)
		}
		if err := c.Validate("postgres"); err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range []string{
		`{"kind":"postgres"}`,
		`{"kind":"postgres","postgres":{"address":"localhost","port":5432,"ssl_mode":"disable"}}`,
		`{"kind":"postgres","postgres":{"address":"localhost","port":5432,"database":"business","ssl_mode":"prefer"}}`,
		`{"kind":"postgres","postgres":{"address":"localhost user=other","port":5432,"database":"business","ssl_mode":"disable"}}`,
		`{"kind":"postgres","postgres":{"address":"postgres://user:secret@localhost","port":5432,"database":"business","ssl_mode":"disable"}}`,
		`{"kind":"postgres","postgres":{"address":"localhost","port":0,"database":"business","ssl_mode":"disable"}}`,
		`{"kind":"postgres","postgres":{"address":"localhost","port":5432,"database":"business","ssl_mode":"disable"},"redis":{"address":"localhost","port":6379,"mode":"standalone"}}`,
		`{"kind":"postgres","postgres":{"address":"localhost","port":5432,"database":"business","ssl_mode":"disable","password":"secret"}}`,
		`{"kind":"postgres","postgres":{"address":"localhost","port":5432,"database":"business","database":"other","ssl_mode":"disable"}}`,
	} {
		var c ConnectionConfig
		if err := json.Unmarshal([]byte(raw), &c); err == nil && c.Validate("postgres") == nil {
			t.Errorf("invalid postgres configuration accepted: %s", raw)
		}
	}
}
