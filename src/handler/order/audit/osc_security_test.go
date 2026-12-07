package audit

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"Yearning-go/src/lib/metrics"
	"Yearning-go/src/model"

	"gorm.io/gorm"
)

// A real child process exercises argv, config lifecycle and untrusted output.
func TestMain(m *testing.M) {
	if mode := os.Getenv("YEARNING_OSC_TEST_CHILD"); mode != "" {
		var configPath string
		for i, arg := range os.Args {
			if arg == "--conf" && i+1 < len(os.Args) {
				configPath = os.Args[i+1]
			}
			if strings.Contains(arg, "OSC_CANARY") || arg == "--password" {
				os.Exit(20)
			}
		}
		data, err := os.ReadFile(configPath)
		if err != nil || !bytes.Contains(data, []byte("OSC_CANARY")) {
			os.Exit(21)
		}
		_ = os.WriteFile(os.Getenv("YEARNING_OSC_TEST_CONFIG_PATH"), []byte(configPath), 0600)
		fmt.Println("password=OSC_CANARY token=OSC_CANARY sql=OSC_CANARY")
		fmt.Println("Copy: 1/2 50.0%; Applied: 3; Backlog: 0/1000; OSC_CANARY")
		fmt.Println("Copy: 2/2 100.0%; Applied: 4; Backlog: 0/1000; Time: 1s; streamer: OSC_CANARY")
		if mode == "oversize" {
			fmt.Println(strings.Repeat("OSC_CANARY", 120000))
		}
		if mode == "fail" {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestOSCArgumentsDoNotExposeOrOverrideCredentials(t *testing.T) {
	source := &model.CoreDataSource{IP: "127.0.0.1", Port: 3306, Username: "tester"}
	order := &model.CoreSqlOrder{DataBase: "fixture"}
	for _, extra := range []string{"--password=OSC_CANARY", "--conf=/tmp/other", "--host attacker", "--hooks-path=/tmp/hook", "--serve-tcp-port=4444", "--execute=false", "--tls-allow-insecure", "--throttle-query=select"} {
		if _, err := ghostArguments(order, source, "private.ini", "fixture", "ADD COLUMN safe int", extra); err == nil {
			t.Errorf("accepted unsafe extra option %q", extra)
		}
	}
	args, err := ghostArguments(order, source, "private.ini", "fixture", "ADD COLUMN safe int", "--chunk-size=100 --max-load=Threads_running=20 --skip-foreign-key-checks --skip-port-validation")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "--password") || !strings.Contains(joined, "--conf private.ini") {
		t.Fatal("credentials must be provided only by the private config")
	}
	if !strings.Contains(joined, "--skip-port-validation") {
		t.Fatal("explicit mapped-port option was lost")
	}
}

func TestOSCConfigValidatesAndCleansPrivateCredentials(t *testing.T) {
	for _, password := range []string{"value\n[osc]\nmax_load=bad", "\x00bad", "value\rsecret", "${PATH}", "prefix${PATH}suffix"} {
		if path, cleanup, err := createGhostConfig("user", password); err == nil {
			cleanup()
			t.Errorf("unsafe INI credential accepted at %s", filepath.Base(path))
		}
	}
	path, cleanup, err := createGhostConfig("user", ` spaces;#"""quotes\tail `)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("config absent before child execution")
	}
	cleanup()
	cleanup()
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("credential directory survived cleanup")
	}
}

func TestOSCConfigsAreIsolatedUnderConcurrency(t *testing.T) {
	var wg sync.WaitGroup
	var paths sync.Map
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			password := fmt.Sprintf("OSC_CANARY_%d", i)
			path, cleanup, err := createGhostConfig("tester", password)
			if err != nil {
				t.Error("private config creation failed")
				return
			}
			defer cleanup()
			if _, duplicate := paths.LoadOrStore(path, true); duplicate {
				t.Error("concurrent migrations shared credentials")
			}
			body, err := os.ReadFile(path)
			if err != nil || !bytes.Contains(body, []byte(`"""`+password+`"""`)) {
				t.Error("private config content did not match this migration")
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

func TestOSCTLSFilesArePrivateAndInvalidConfigurationsFailClosed(t *testing.T) {
	path, cleanup, err := createGhostConfig("tester", "canary")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	dir := filepath.Dir(path)
	for _, source := range []*model.CoreDataSource{{Cert: "cert"}, {KeyFile: "key"}, {CAFile: "invalid"}, {Cert: "invalid", KeyFile: "invalid"}} {
		if err := writeGhostTLS(dir, source); err == nil {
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
	if err := writeGhostTLS(dir, source); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"ca.pem", "cert.pem", "key.pem"} {
		if data, err := os.ReadFile(filepath.Join(dir, filename)); err != nil || len(data) == 0 {
			t.Fatal("private TLS file missing")
		}
	}
	args, err := ghostArguments(&model.CoreSqlOrder{DataBase: "fixture"}, source, path, "fixture", "ADD COLUMN safe INT", "")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--ssl ") || strings.Contains(joined, "BEGIN ") || !strings.Contains(joined, filepath.Join(dir, "key.pem")) {
		t.Fatal("OSC TLS flags exposed PEM or omitted strict TLS")
	}
}

func TestOSCChildOutputAndPersistenceAreSafe(t *testing.T) {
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
			mode := "success"
			if scenario == "fail" || scenario == "oversize" {
				mode = scenario
			}
			t.Setenv("YEARNING_OSC_TEST_CHILD", mode)
			marker := filepath.Join(t.TempDir(), "config-path")
			t.Setenv("YEARNING_OSC_TEST_CONFIG_PATH", marker)
			path, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			before := metrics.AuditPersistenceFailuresTotal.Value()
			err = runOSCGhost(&store.order, &store.source, "OSC_CANARY", "tester", path, "fixture", "ADD COLUMN safe int")
			if (err == nil) != (scenario == "success") {
				t.Fatalf("unexpected result: %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "OSC_CANARY") {
				t.Fatal("child error leaked")
			}
			if strings.Contains(logs.String()+strings.Join(progress, "\n"), "OSC_CANARY") {
				t.Fatal("child output leaked to logs or panel")
			}
			if configPath, readErr := os.ReadFile(marker); readErr == nil {
				if _, statErr := os.Stat(string(configPath)); !os.IsNotExist(statErr) {
					t.Fatal("credentials survived process exit")
				}
			}
			if strings.Contains(scenario, "persistence failure") && metrics.AuditPersistenceFailuresTotal.Value() <= before {
				t.Fatal("persistence failure was not counted")
			}
			if len(store.records) != 1 {
				t.Fatal("OSC pre-dispatch guard missing")
			}
			want := "unknown"
			if scenario == "success" {
				want = "succeeded"
			}
			if store.records[0].AttemptState != want {
				t.Fatal("OSC outcome did not preserve execution certainty")
			}
			if err := runOSCGhost(&store.order, &store.source, "OSC_CANARY", "tester", path, "fixture", "ADD COLUMN safe int"); err == nil {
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

func TestOSCChildCleansCredentialsAndWaitsAfterPanic(t *testing.T) {
	store := executionHarness(t, 0, nil)
	updates := 0
	_ = workOrderDB().Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
		updates++
		if updates > 1 {
			panic("OSC_CANARY")
		}
		tx.RowsAffected = 1
	})
	t.Setenv("YEARNING_OSC_TEST_CHILD", "success")
	marker := filepath.Join(t.TempDir(), "config-path")
	t.Setenv("YEARNING_OSC_TEST_CONFIG_PATH", marker)
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	panicked := false
	func() {
		defer func() { panicked = recover() != nil }()
		_ = runOSCGhost(&store.order, &store.source, "OSC_CANARY", "tester", path, "fixture", "ADD COLUMN safe int")
	}()
	if !panicked {
		t.Fatal("test did not inject its persistence panic")
	}
	if IsOSCRunning(store.order.WorkId) {
		t.Fatal("child process survived panic cleanup")
	}
	configPath, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal("child did not read private config before panic")
	}
	if _, err := os.Stat(string(configPath)); !os.IsNotExist(err) {
		t.Fatal("private config survived panic")
	}
}
