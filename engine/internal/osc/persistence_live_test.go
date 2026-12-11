package osc

import (
	"context"
	"database/sql"
	"engine/api"
	"engine/internal/sourceconn"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Every test owns a fresh database; no platform orders or existing audit is touched.
func liveJournal(t *testing.T) (*journal, *api.OSCRequest, string) {
	t.Helper()
	dsn := os.Getenv("YEARNING_OSC_TEST_DSN")
	if dsn == "" {
		t.Skip("set YEARNING_OSC_TEST_DSN for dedicated MySQL 8.x fault tests")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid test DSN")
	}
	cfg.DBName = ""
	cfg.MultiStatements = false
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal("open test MySQL")
	}
	name := fmt.Sprintf("pv009_%d", time.Now().UnixNano())
	if _, err = db.Exec("CREATE DATABASE " + quote(name)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := db.Exec("DROP DATABASE " + quote(name))
		if err != nil {
			t.Error(err)
		}
		db.Close()
	})
	cfg.DBName = name
	cfg.ClientFoundRows = true
	key := strings.Repeat("ab", 32)
	j, err := openJournal(context.Background(), cfg.FormatDSN(), key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { j.db.Close() })
	if _, err = j.db.Exec("CREATE TABLE fixture(id bigint PRIMARY KEY,value int NOT NULL) ENGINE=InnoDB"); err != nil {
		t.Fatal(err)
	}
	if _, err = j.db.Exec("INSERT INTO fixture VALUES(1,11),(2,22)"); err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(cfg.Addr)
	p, _ := strconv.Atoi(port)
	req := &api.OSCRequest{Version: 1, Operation: "start", JobID: name, Options: "--skip-port-validation", Execution: &api.ExecRequest{Source: &api.DataSource{Kind: "mysql", SourceID: "fixture", Ip: host, Port: int32(p), Username: cfg.User, Password: cfg.Passwd}, Order: &api.Order{WorkId: name, SourceId: "fixture", DataBase: name, Sql: "ALTER TABLE fixture ADD COLUMN added int NULL", Type: 0}}}
	return j, req, cfg.FormatDSN()
}
func liveManager(t *testing.T, j *journal, owner string) *Manager {
	m := NewManager()
	m.journal = j
	m.owner = owner
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := m.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	return m
}
func awaitLocal(t *testing.T, m *Manager, id string) {
	t.Helper()
	deadline := time.Now().Add(75 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		_, running := m.jobs[id]
		m.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("migration did not stop within budget")
}
func storedTask(t *testing.T, j *journal, req *api.OSCRequest) *task {
	t.Helper()
	r, target, err := openReceipt(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	r.close()
	sealed, fp, err := j.seal(req.JobID, req)
	if err != nil {
		t.Fatal(err)
	}
	task := &task{ID: req.JobID, Target: target, Owner: "former", Payload: sealed, Fingerprint: fp}
	if err = j.create(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestOSCDurableRealMigrationLive(t *testing.T) {
	j, req, _ := liveJournal(t)
	m := liveManager(t, j, "first")
	if rep := m.Handle(context.Background(), req); !rep.Ok {
		t.Fatal(rep.Error)
	}
	awaitLocal(t, m, req.JobID)
	other := liveManager(t, j, "second")
	rep := other.Handle(context.Background(), &api.OSCRequest{Version: 1, JobID: req.JobID, Operation: "status"})
	if !rep.Ok || rep.State != "succeeded" || rep.Evidence == "" {
		t.Fatalf("cutover not confirmed: %+v", rep)
	}
	var count, sum int
	if err := j.db.QueryRow("SELECT count(*),sum(value) FROM fixture WHERE added IS NULL").Scan(&count, &sum); err != nil || count != 2 || sum != 33 {
		t.Fatalf("target data mismatch: %d/%d %v", count, sum, err)
	}
	if dup := other.Handle(context.Background(), req); dup.Ok {
		t.Fatal("replayed completed job")
	}
	if cancel := other.Handle(context.Background(), &api.OSCRequest{Version: 1, JobID: req.JobID, Operation: "cancel"}); !cancel.Ok || cancel.State != "succeeded" || !cancel.CancelRequested {
		t.Fatal("terminal cancellation changed outcome")
	}
	row, err := j.get(context.Background(), req.JobID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(row.Payload), req.Execution.Source.Password) {
		t.Fatal("credential stored in plaintext")
	}
	plain, err := j.request(row)
	if err != nil || plain.JobID != req.JobID {
		t.Fatal("encrypted recovery payload lost")
	}
	var events int
	if err = j.db.QueryRow("SELECT count(*) FROM osc_task_events WHERE job_id=?", req.JobID).Scan(&events); err != nil || events < 3 {
		t.Fatal("task control audit missing")
	}
}

func TestOSCClaimCompetitionAndFencingLive(t *testing.T) {
	j, req, dsn := liveJournal(t)
	task := storedTask(t, j, req)
	if _, err := j.claim(context.Background(), task.ID, "premature"); err == nil {
		t.Fatal("live ownership was stolen before lease expiry")
	}
	if _, err := j.db.Exec("UPDATE osc_tasks SET lease_until=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE job_id=?", task.ID); err != nil {
		t.Fatal(err)
	}
	var winners atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := j.claim(context.Background(), task.ID, fmt.Sprint("candidate", i)); err == nil {
				winners.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("ownership winners=%d", winners.Load())
	}
	if j.renew(context.Background(), task, "") == nil || j.finish(context.Background(), task, "succeeded", "fake") == nil {
		t.Fatal("stale owner wrote outcome")
	}
	if err := j.cancel(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	current, err := j.get(context.Background(), task.ID)
	if err != nil || !current.Cancel || current.Epoch != 2 {
		t.Fatal("cross-instance cancellation or epoch lost")
	}
	other := *task
	other.ID += "other"
	if j.create(context.Background(), &other) == nil {
		t.Fatal("unknown target reservation released")
	}
	if bad, err := openJournal(context.Background(), dsn, strings.Repeat("cd", 32)); err == nil {
		bad.db.Close()
		t.Fatal("wrong recovery key accepted")
	}
}

func TestOSCReceiptProofAndAmbiguityLive(t *testing.T) {
	j, req, _ := liveJournal(t)
	task := storedTask(t, j, req)
	r, _, err := openReceipt(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	mig, err := newOSCMigration(req.Execution.Order, sourceconn.FromAPI(req.Execution.Source), req.Execution.Source.Password, "fixture", "ADD COLUMN added int NULL", req.Options)
	if err != nil {
		t.Fatal(err)
	}
	defer mig.close()
	ctx := context.Background()
	if err = r.prepare(ctx, task, mig.context); err != nil {
		t.Fatal(err)
	}
	ghost := mig.context.GetGhostTableName()
	old := mig.context.GetOldTableName()
	for _, q := range []string{"CREATE TABLE " + r.name(ghost) + " LIKE " + r.name("fixture"), "INSERT INTO " + r.name(ghost) + " SELECT * FROM " + r.name("fixture"), "ALTER TABLE " + r.name(ghost) + " ADD added int NULL"} {
		if _, err = j.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err = r.beforeCutover(ctx, task, mig.context); err != nil {
		t.Fatal(err)
	}
	// Missing receipt makes the entire multi-table rename fail atomically.
	q := "RENAME TABLE " + r.name("fixture") + " TO " + r.name(old) + ", " + r.name(ghost) + " TO " + r.name("fixture") + ", " + r.name("missing_receipt") + " TO " + r.name(r.committed)
	if _, err = j.db.Exec(q); err == nil {
		t.Fatal("missing receipt allowed cutover")
	}
	if state, _ := r.inspect(ctx, task); state != "unknown" {
		t.Fatal("uncommitted copy reported success")
	}
	q = strings.Replace(q, r.name("missing_receipt"), r.name(r.pending), 1)
	if _, err = j.db.Exec(q); err != nil {
		t.Fatal(err)
	}
	if state, _ := r.inspect(ctx, task); state != "succeeded" {
		t.Fatal("committed rename not recovered")
	}
	if _, err = j.db.Exec("ALTER TABLE fixture ADD unexpected int NULL"); err != nil {
		t.Fatal(err)
	}
	if state, _ := r.inspect(ctx, task); state != "unknown" {
		t.Fatal("divergent target reported success")
	}
}

func TestOSCResultPersistenceFailureLive(t *testing.T) {
	j, req, _ := liveJournal(t)
	m := liveManager(t, j, "first")
	// The task update and its audit event must roll back together.
	if _, err := j.db.Exec(`CREATE TRIGGER block_result BEFORE INSERT ON osc_task_events FOR EACH ROW BEGIN IF NEW.state='succeeded' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='PV009 injected result audit failure'; END IF; END`); err != nil {
		t.Fatal(err)
	}
	if rep := m.Handle(context.Background(), req); !rep.Ok {
		t.Fatal(rep.Error)
	}
	awaitLocal(t, m, req.JobID)
	row, err := j.get(context.Background(), req.JobID)
	if err != nil || row.State == "succeeded" {
		t.Fatal("state escaped failed audit transaction")
	}
	if _, err = j.db.Exec("DROP TRIGGER block_result"); err != nil {
		t.Fatal(err)
	}
	if _, err = j.db.Exec("UPDATE osc_tasks SET lease_until=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE job_id=?", req.JobID); err != nil {
		t.Fatal(err)
	}
	recovered := liveManager(t, j, "recovered")
	recovered.reconcile(context.Background())
	row, err = j.get(context.Background(), req.JobID)
	if err != nil || row.State != "succeeded" || row.Epoch != 2 {
		t.Fatalf("failed result not reconciled: %+v %v", row, err)
	}
}

func TestOSCInitialPersistenceFailureNeverDispatchesLive(t *testing.T) {
	j, req, _ := liveJournal(t)
	m := liveManager(t, j, "blocked")
	if _, err := j.db.Exec(`CREATE TRIGGER block_creation BEFORE INSERT ON osc_task_events FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='PV009 injected creation failure'`); err != nil {
		t.Fatal(err)
	}
	rep := m.Handle(context.Background(), req)
	if rep.Ok || rep.State != "unknown" {
		t.Fatal("uncommitted task was accepted")
	}
	var count int
	if err := j.db.QueryRow("SELECT count(*) FROM osc_tasks").Scan(&count); err != nil || count != 0 {
		t.Fatal("failed creation left an unaudited task")
	}
	if err := j.db.QueryRow(`SELECT count(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name<>'fixture' AND table_name NOT LIKE 'osc_%'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("source operation preceded confirmed journal")
	}
}
