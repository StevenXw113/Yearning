package api

import (
	"encoding/json"
	"testing"
)

func TestConnectionConfigIsolation(t *testing.T) {
	valid := &ConnectionConfig{Version: 1, Kind: "redis", Redis: &RedisConnectionConfig{Address: "localhost", Port: 6379, Mode: "standalone"}}
	if err := valid.Validate("redis"); err != nil {
		t.Fatal(err)
	}
	cases := []*ConnectionConfig{nil, {}, {Version: 2, Kind: "redis", Redis: valid.Redis}, {Version: 1, Kind: "mongodb", Redis: valid.Redis}, {Version: 1, Kind: "redis", Redis: valid.Redis, MongoDB: &MongoConnectionConfig{Address: "localhost"}}, {Version: 1, Kind: "redis", Redis: &RedisConnectionConfig{Address: "redis://user:secret@localhost", Mode: "standalone"}}}
	for i, c := range cases {
		if c.Validate("redis") == nil {
			t.Errorf("invalid connection %d accepted", i)
		}
	}
}

func TestConnectionConfigRejectsAddressSecrets(t *testing.T) {
	for _, address := range []string{"user:secret@localhost", "mongodb://localhost/?tlsCertificateKeyFilePassword=secret", "mongodb://localhost/?authMechanismProperties=AWS_SESSION_TOKEN:secret"} {
		c := &ConnectionConfig{Version: 1, Kind: "mongodb", MongoDB: &MongoConnectionConfig{Address: address}}
		if c.Validate("mongodb") == nil {
			t.Fatalf("secret address accepted %q", address)
		}
	}
}

func TestConnectionConfigStrictJSON(t *testing.T) {
	for _, raw := range []string{
		`{"version":1,"kind":"redis","unknown":true}`,
		`{"Version":1,"kind":"redis"}`,
		`{"version":1,"version":1,"kind":"redis"}`,
		`{"version":1,"kind":"redis","redis":{"address":"localhost","mode":"standalone","unknown":true}}`,
		`{"version":1,"kind":"redis","redis":{"address":"localhost","Address":"other","mode":"standalone"}}`,
		`{"version":1,"kind":"mongodb","mongodb":{"address":"localhost","address":"other"}}`,
		`{"version":1,"kind":"mongodb","mongodb":{"auth_db":"admin","auth_DB":"test"}}`,
	} {
		var c ConnectionConfig
		if err := json.Unmarshal([]byte(raw), &c); err == nil {
			t.Errorf("ambiguous/unknown configuration accepted: %s", raw)
		}
	}
	for _, raw := range []string{
		`{"version":1,"kind":"redis","redis":{"address":"localhost","port":6379,"mode":"standalone"}}`,
		`{"version":1,"kind":"mongodb","mongodb":{"address":"localhost","port":27017,"auth_db":"admin"}}`,
	} {
		var c ConnectionConfig
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			t.Fatal(err)
		}
		if err := c.Validate(c.Kind); err != nil {
			t.Fatal(err)
		}
	}
}
