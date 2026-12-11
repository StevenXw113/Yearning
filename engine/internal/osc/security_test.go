package osc

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"

	"engine/api"
	model "engine/internal/sourceconn"
)

// Existing subprocess fixtures now exercise the in-process migration boundary.

func TestOSCOptionsDoNotOverrideCredentials(t *testing.T) {
	source := &model.CoreDataSource{IP: "127.0.0.1", Port: 3306, Username: "tester"}
	order := &api.Order{DataBase: "fixture"}
	for _, extra := range []string{"--password=OSC_CANARY", "--conf=/tmp/other", "--host attacker", "--hooks-path=/tmp/hook", "--serve-tcp-port=4444", "--execute=false", "--tls-allow-insecure", "--throttle-query=select"} {
		if migration, err := newOSCMigration(order, source, "OSC_CANARY", "fixture", "ADD COLUMN safe int", extra); err == nil {
			migration.close()
			t.Errorf("accepted unsafe extra option %q", extra)
		}
	}
	migration, err := newOSCMigration(order, source, "OSC_CANARY", "fixture", "ADD COLUMN safe int", "--chunk-size=100 --max-load=Threads_running=20 --skip-foreign-key-checks --skip-port-validation")
	if err != nil {
		t.Fatal(err)
	}
	defer migration.close()
	ctx := migration.context
	if ctx.AlterStatementOptions != "ADD COLUMN safe int" || ctx.ThrottleHTTPIntervalMillis != 100 || ctx.ThrottleHTTPTimeoutMillis != 1000 || ctx.HooksStatusIntervalSec != 60 || ctx.ExponentialBackoffMaxInterval < 2 || !ctx.ConcurrentCountTableRows {
		t.Fatal("embedded migration omitted required upstream CLI initialization")
	}
	if ctx.InspectorConnectionConfig.Password != "OSC_CANARY" || ctx.ChunkSize != 100 || !ctx.SkipPortValidation || ctx.ServeSocketFile != "" || ctx.ServeTCPPort != 0 {
		t.Fatal("embedded configuration lost credentials, options, or exposed a control listener")
	}
}

func TestOSCCredentialsStayInMigrationContext(t *testing.T) {
	for _, password := range []string{"value\n[osc]\nmax_load=bad", "${PATH}", ` spaces;#"""quotes\tail `} {
		migration, err := newOSCMigration(&api.Order{}, &model.CoreDataSource{Username: "tester"}, password, "fixture", "ADD safe INT", "")
		if err != nil {
			t.Fatal(err)
		}
		if migration.context.InspectorConnectionConfig.Password != password {
			t.Fatal("in-memory credentials changed")
		}
		migration.close()
	}
}

func TestOSCContextsAreIsolatedUnderConcurrency(t *testing.T) {
	var wg sync.WaitGroup
	var contexts sync.Map
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			password := fmt.Sprintf("OSC_CANARY_%d", i)
			migration, err := newOSCMigration(&api.Order{}, &model.CoreDataSource{}, password, "fixture", "ADD safe INT", "")
			if err != nil {
				t.Error(err)
				return
			}
			defer migration.close()
			if _, duplicate := contexts.LoadOrStore(migration.context.Uuid, true); duplicate {
				t.Error("shared migration context")
			}
			if migration.context.InspectorConnectionConfig.Password != password {
				t.Error("shared credentials")
			}
		}(i)
	}
	wg.Wait()
}

func TestOSCProgressAllowsOnlyValidatedNumericFields(t *testing.T) {
	for _, line := range []string{"Copy: secret", "Copy: 2/1 100.0%; Applied: 0; Backlog: 0/1;", "Copy: 1/1 101.0%; Applied: 0; Backlog: 0/1;", "Copy: 1/1 NaN%; Applied: 0; Backlog: 0/1;", "Copy: 1/1 100.0%; Applied: OSC_CANARY; Backlog: 0/1;"} {
		if got := safeOSCProgress(line); got != "" {
			t.Errorf("invalid progress accepted: %q", got)
		}
	}
	got := safeOSCProgress("Copy: 1/2 50.0%; Applied: 3; Backlog: 0/1000; Time: 1s; password=OSC_CANARY")
	if got != "Copy: 1/2 50.0%; Applied: 3; Backlog: 0/1000" {
		t.Fatalf("unexpected sanitized progress: %q", got)
	}
}

func TestOSCTLSRemainsStrictAndInvalidConfigurationsFailClosed(t *testing.T) {
	for _, source := range []*model.CoreDataSource{{Cert: "cert"}, {KeyFile: "key"}, {CAFile: "invalid"}, {Cert: "invalid", KeyFile: "invalid"}} {
		if _, err := ghostTLSConfig(source); err == nil {
			t.Fatal("invalid OSC TLS configuration accepted")
		}
	}
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	certificate := server.TLS.Certificates[0]
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Certificate[0]})
	keyDER, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	source := &model.CoreDataSource{IP: "127.0.0.1", Port: 3306, CAFile: string(certPEM), Cert: string(certPEM), KeyFile: string(keyPEM)}
	migration, err := newOSCMigration(&api.Order{DataBase: "fixture"}, source, "canary", "fixture", "ADD safe INT", "")
	if err != nil {
		t.Fatal(err)
	}
	defer migration.close()
	config := migration.context.InspectorConnectionConfig.TLSConfig()
	if config == nil || config.InsecureSkipVerify || config.MinVersion < tls.VersionTLS12 || config.ServerName != source.IP || len(config.Certificates) != 1 {
		t.Fatal("embedded TLS is incomplete or insecure")
	}
}

func TestOSCReplicaIDsAreUniqueWhileConcurrentMigrationsRun(t *testing.T) {
	var wg sync.WaitGroup
	var ids sync.Map
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, release, err := reserveOSCReplicaID()
			if err != nil {
				t.Error("replica ID allocation failed")
				return
			}
			defer release()
			if _, dup := ids.LoadOrStore(id, true); dup {
				t.Error("duplicate replica ID")
			}
		}()
	}
	wg.Wait()
}
