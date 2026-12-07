package audit

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"github.com/github/gh-ost/go/base"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"Yearning-go/src/lib/metrics"
	"Yearning-go/src/model"

	"gorm.io/gorm"
)

// Existing subprocess fixtures now exercise the in-process migration boundary.
func runOSCGhostFixture(order *model.CoreSqlOrder, source *model.CoreDataSource, password, actor, table, alter string) error {
	migration, err := newOSCMigration(order, source, password, table, alter, model.C.General.GhOstArgs)
	if err != nil {
		return err
	}
	if _, loaded := oscRunning.LoadOrStore(order.WorkId, migration); loaded {
		migration.close()
		return fmt.Errorf("already running")
	}
	return runOSCGhost(order, actor, migration)
}

func TestOSCOptionsDoNotOverrideCredentials(t *testing.T) {
	source := &model.CoreDataSource{IP: "127.0.0.1", Port: 3306, Username: "tester"}
	order := &model.CoreSqlOrder{DataBase: "fixture"}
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
		migration, err := newOSCMigration(&model.CoreSqlOrder{}, &model.CoreDataSource{Username: "tester"}, password, "fixture", "ADD safe INT", "")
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
			migration, err := newOSCMigration(&model.CoreSqlOrder{}, &model.CoreDataSource{}, password, "fixture", "ADD safe INT", "")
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
	migration, err := newOSCMigration(&model.CoreSqlOrder{DataBase: "fixture"}, source, "canary", "fixture", "ADD safe INT", "")
	if err != nil {
		t.Fatal(err)
	}
	defer migration.close()
	config := migration.context.InspectorConnectionConfig.TLSConfig()
	if config == nil || config.InsecureSkipVerify || config.MinVersion < tls.VersionTLS12 || config.ServerName != source.IP || len(config.Certificates) != 1 {
		t.Fatal("embedded TLS is incomplete or insecure")
	}
}

func TestOSCEmbeddedOutputAndPersistenceAreSafe(t *testing.T) {
	for _, scenario := range []string{"success", "fail", "oversize", "progress persistence failure", "progress persistence failure after start", "result persistence failure"} {
		t.Run(scenario, func(t *testing.T) {
			store := executionHarness(t, 0, nil)
			db := workOrderDB()
			var progress []string
			updates := 0
			_ = db.Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
				updates++
				if scenario == "progress persistence failure" || scenario == "progress persistence failure after start" && updates > 1 {
					tx.AddError(fmt.Errorf("OSC_CANARY"))
					return
				}
				if fields, ok := tx.Statement.Dest.(map[string]interface{}); ok {
					if text, ok := fields["osc_info"].(string); ok {
						progress = append(progress, text)
					}
				}
				if record, ok := tx.Statement.Dest.(*model.CoreSqlRecord); ok {
					for i := range store.records {
						if store.records[i].ID == record.ID {
							store.records[i] = *record
						}
					}
				}
				tx.RowsAffected = 1
			})
			store.failHistory = scenario == "result persistence failure"
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			previousMigration := migrateGhost
			migrateGhost = func(ctx *base.MigrationContext, writer io.Writer) error {
				fmt.Fprintln(writer, "password=OSC_CANARY token=OSC_CANARY sql=OSC_CANARY")
				fmt.Fprintln(writer, "Copy: 1/2 50.0%; Applied: 3; Backlog: 0/1000; OSC_CANARY")
				if scenario == "oversize" {
					fmt.Fprintln(writer, strings.Repeat("OSC_CANARY", 120000))
				}
				if scenario == "fail" {
					return fmt.Errorf("OSC_CANARY")
				}
				atomic.StoreInt64(&ctx.CutOverCompleteFlag, 1)
				return nil
			}
			t.Cleanup(func() { migrateGhost = previousMigration })
			before := metrics.AuditPersistenceFailuresTotal.Value()
			err := runOSCGhostFixture(&store.order, &store.source, "OSC_CANARY", "tester", "fixture", "ADD COLUMN safe int")
			if (err == nil) != (scenario == "success" || scenario == "oversize") {
				t.Fatalf("unexpected result: %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "OSC_CANARY") {
				t.Fatal("child error leaked")
			}
			if strings.Contains(logs.String()+strings.Join(progress, "\n"), "OSC_CANARY") {
				t.Fatal("child output leaked to logs or panel")
			}
			if strings.Contains(scenario, "persistence failure") && metrics.AuditPersistenceFailuresTotal.Value() <= before {
				t.Fatal("persistence failure was not counted")
			}
			if len(store.records) != 1 {
				t.Fatal("OSC pre-dispatch guard missing")
			}
			want := "unknown"
			if scenario == "success" || scenario == "oversize" {
				want = "succeeded"
			}
			if store.records[0].AttemptState != want {
				t.Fatal("OSC outcome did not preserve execution certainty")
			}
			if err := runOSCGhostFixture(&store.order, &store.source, "OSC_CANARY", "tester", "fixture", "ADD COLUMN safe int"); err == nil {
				t.Fatal("OSC replay was not blocked")
			}
		})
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

func TestOSCEmbeddedWaitsAfterPersistencePanic(t *testing.T) {
	store := executionHarness(t, 0, nil)
	updates := 0
	_ = workOrderDB().Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
		updates++
		if updates > 1 {
			panic("OSC_CANARY")
		}
		tx.RowsAffected = 1
	})
	stopped := make(chan struct{})
	previousMigration := migrateGhost
	migrateGhost = func(ctx *base.MigrationContext, writer io.Writer) error {
		defer close(stopped)
		fmt.Fprintln(writer, "Copy: 1/2 50.0%; Applied: 3; Backlog: 0/1000;")
		<-ctx.GetContext().Done()
		return ctx.GetContext().Err()
	}
	t.Cleanup(func() { migrateGhost = previousMigration })
	panicked := false
	func() {
		defer func() { panicked = recover() != nil }()
		_ = runOSCGhostFixture(&store.order, &store.source, "OSC_CANARY", "tester", "fixture", "ADD safe INT")
	}()
	if !panicked {
		t.Fatal("fixture did not inject persistence panic")
	}
	select {
	case <-stopped:
	default:
		t.Fatal("migration survived persistence panic")
	}
	if IsOSCRunning(store.order.WorkId) {
		t.Fatal("migration remained registered")
	}
}
