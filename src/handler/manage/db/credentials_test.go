package db

import (
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/model"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestEditSourceTLSFieldPresence(t *testing.T) {
	for _, tc := range []struct{ name, fields, ca, cert, key string }{
		{"omitted", "", "saved-ca", "saved-cert", "saved-private-key"},
		{"explicit-clear", `,"ca_file":"","key_file":""`, "", "saved-cert", ""},
		{"replace-cert", `,"cert":"replacement-cert"`, "saved-ca", "replacement-cert", "saved-private-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := sourceHarness(t, model.CoreDataSource{SourceId: "saved", DBType: model.DBTypeRedis, CAFile: "saved-ca", Cert: "saved-cert", KeyFile: "saved-private-key"})
			body := `{"tp":"edit","db":{"source_id":"saved","source":"renamed","db_type":3,"connection":{"kind":"redis","redis":{"address":"new-host","port":6379,"mode":"standalone"}}` + tc.fields + "}}"
			response := sourceRequest(t, http.MethodPost, body)
			if responseCode(t, response) != 1200 {
				t.Fatalf("edit failed: %s", response.Body)
			}
			if store.source.CAFile != tc.ca || store.source.Cert != tc.cert || store.source.KeyFile != tc.key {
				t.Fatalf("TLS edit lost field presence: ca=%q cert=%q key-preserved=%v", store.source.CAFile, store.source.Cert, store.source.KeyFile == tc.key)
			}
			if strings.Contains(response.Body.String(), "private-key") || strings.Contains(response.Body.String(), "saved-ca") {
				t.Fatal("response exposed TLS material")
			}
		})
	}
}

func TestEditConnectionTestReusesStoredCredentials(t *testing.T) {
	storedPassword := enc.Encrypt(model.C.General.SecretKey, "saved-password")
	store := sourceHarness(t, model.CoreDataSource{SourceId: "saved", Password: storedPassword, CAFile: "saved-ca", Cert: "saved-cert", KeyFile: "saved-private-key", Connection: redisConfig("standalone")})
	body := `{"tp":"test","db":{"source_id":"saved","db_type":3,"password":"","connection":{"kind":"redis","redis":{"address":"new-host","port":6379,"mode":"cluster"}}}}`
	called := false
	response := sourceRequestWithConnector(t, http.MethodPost, body, func(source *model.CoreDataSource) error {
		called = true
		if source.Password != "saved-password" {
			t.Error("test did not reuse decrypted stored password")
		}
		if source.CAFile != "saved-ca" || source.Cert != "saved-cert" || source.KeyFile != "saved-private-key" {
			t.Error("test did not preserve omitted TLS material")
		}
		if source.Connection.Redis.Address != "new-host" || source.Connection.Redis.Mode != "cluster" {
			t.Error("test fell back to stored connection")
		}
		return nil
	})
	if !called || responseCode(t, response) != 1200 {
		t.Fatalf("test failed: %s", response.Body)
	}
	if store.writes != 0 || store.source.Password != storedPassword {
		t.Fatal("connection test mutated stored credentials")
	}
	for _, secret := range []string{"saved-password", storedPassword, "saved-ca", "saved-cert", "saved-private-key"} {
		if strings.Contains(response.Body.String(), secret) {
			t.Fatal("test response leaked secret")
		}
	}
}

func TestConnectionTestCredentialOverridesAndFailures(t *testing.T) {
	for _, tc := range []struct {
		name, sourceID, storedPassword, password, fields, wantPassword, wantCA string
		failRead, wantCall                                                     bool
	}{
		{name: "saved-no-auth", sourceID: "saved", wantCA: "saved-ca", wantCall: true},
		{name: "new-no-auth", wantCall: true},
		{name: "replace-password-and-clear-ca", sourceID: "saved", storedPassword: "broken", password: "replacement", fields: `,"ca_file":""`, wantPassword: "replacement", wantCall: true},
		{name: "ciphertext-looking-plaintext", sourceID: "saved", password: "v1$literal-password", wantPassword: "v1$literal-password", wantCA: "saved-ca", wantCall: true},
		{name: "corrupt-password", sourceID: "saved", storedPassword: "broken"},
		{name: "unknown-source", sourceID: "missing"},
		{name: "injected-source", sourceID: "saved' OR 1=1 --"},
		{name: "storage-failure", sourceID: "saved", failRead: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := sourceHarness(t, model.CoreDataSource{SourceId: "saved", Password: tc.storedPassword, CAFile: "saved-ca"})
			store.failRead = tc.failRead
			db := model.CoreDataSource{SourceId: tc.sourceID, DBType: model.DBTypeRedis, Password: tc.password, Connection: redisConfig("standalone")}
			// A safe list row omits TLS fields; explicitly supplied keys are patches.
			payload := map[string]interface{}{"source_id": db.SourceId, "db_type": db.DBType, "password": db.Password, "connection": db.Connection}
			raw, _ := json.Marshal(payload)
			body := `{"tp":"test","db":` + strings.TrimSuffix(string(raw), "}") + tc.fields + "}}"
			called := false
			response := sourceRequestWithConnector(t, http.MethodPost, body, func(source *model.CoreDataSource) error {
				called = true
				if source.Password != tc.wantPassword || source.CAFile != tc.wantCA {
					t.Error("incorrect transient test credentials")
				}
				return nil
			})
			if called != tc.wantCall || (responseCode(t, response) == 1200) != tc.wantCall {
				t.Fatalf("test result: called=%v response=%s", called, response.Body)
			}
			if store.writes != 0 {
				t.Fatal("test mutated saved datasource")
			}
			if strings.Contains(response.Body.String(), "broken") {
				t.Fatal("response leaked stored password")
			}
		})
	}
}

func TestConnectionTestRedactsCredentialErrors(t *testing.T) {
	sourceHarness(t, model.CoreDataSource{SourceId: "saved", Password: enc.Encrypt(model.C.General.SecretKey, "saved-password"), CAFile: "saved-ca", Cert: "saved-cert", KeyFile: "saved-private-key"})
	body := `{"tp":"test","db":{"source_id":"saved","db_type":3,"connection":{"kind":"redis","redis":{"address":"r1","port":6379,"mode":"standalone"}}}}`
	response := sourceRequestWithConnector(t, http.MethodPost, body, func(source *model.CoreDataSource) error {
		return errors.New("dial failed: " + source.Password + " " + source.CAFile + " " + source.Cert + " " + source.KeyFile)
	})
	if responseCode(t, response) == 1200 {
		t.Fatal("connector error accepted")
	}
	for _, secret := range []string{"saved-password", "saved-ca", "saved-cert", "saved-private-key"} {
		if strings.Contains(response.Body.String(), secret) {
			t.Error("connector error exposed credential")
		}
	}
	if !strings.Contains(response.Body.String(), "dial failed") {
		t.Error("safe error context lost")
	}
}

func TestEditSourcePasswordPreserveAndReplace(t *testing.T) {
	for _, password := range []string{"", "replacement", "v1$literal-password"} {
		t.Run(password, func(t *testing.T) {
			encrypted := enc.Encrypt(model.C.General.SecretKey, "original-password")
			store := sourceHarness(t, model.CoreDataSource{SourceId: "saved", DBType: model.DBTypeRedis, Password: encrypted})
			response := sourceRequest(t, http.MethodPost, sourceBody(t, "edit", model.CoreDataSource{SourceId: "saved", DBType: model.DBTypeRedis, Connection: redisConfig("standalone"), Password: password}))
			if responseCode(t, response) != 1200 {
				t.Fatalf("edit failed: %s", response.Body)
			}
			if password == "" {
				if store.source.Password != encrypted {
					t.Fatal("empty password replaced saved password")
				}
			} else if enc.Decrypt(model.C.General.SecretKey, store.source.Password) != password {
				t.Fatal("replacement password was not encrypted as plaintext")
			}
			if password != "" && strings.Contains(response.Body.String(), password) {
				t.Fatal("edit exposed password")
			}
		})
	}
}

func TestTLSNullDoesNotSilentlyClear(t *testing.T) {
	for _, field := range []string{"ca_file", "cert", "key_file"} {
		store := sourceHarness(t, model.CoreDataSource{SourceId: "saved", KeyFile: "private-key"})
		body := `{"tp":"edit","db":{"source_id":"saved","db_type":0,"` + field + `":null}}`
		response := sourceRequest(t, http.MethodPost, body)
		if responseCode(t, response) == 1200 || store.writes != 0 {
			t.Fatal("null TLS patch accepted")
		}
	}
}
