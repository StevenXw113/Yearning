package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"engine/api"
	"engine/internal/sqltext"
	"engine/postgresconn"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

type pgLive struct {
	Host, Database, Admin, Change, Query string
	Port                                 int
	StandbyPort                          int `json:"standby_port"`
}

func pgFixture(t *testing.T) (*sql.DB, *api.DataSource, *api.AuditRole) {
	t.Helper()
	path := os.Getenv("YEARNING_POSTGRES_VALIDATION")
	if path == "" {
		t.Skip("set YEARNING_POSTGRES_VALIDATION to protected isolated instance config")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config pgLive
	if err := json.Unmarshal(b, &config); err != nil {
		t.Fatal(err)
	}
	db, err := postgresconn.Open(context.Background(), postgresconn.Config{Address: config.Host, Port: config.Port, Database: config.Database, SSLMode: "disable", Username: "postgres", Password: config.Admin})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	src := &api.DataSource{Kind: "postgres", SourceID: "isolated-pg-validation", Username: "yearning_change", Password: config.Change, Connection: &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: config.Host, Port: config.Port, Database: config.Database, SSLMode: "disable"}}}
	cfg := api.PostgresRules{PostgresMaxPlanRows: 100000, PostgresMaxPlanCost: 100000, PostgresMaxIntermediateBytes: 10 << 20, PostgresMaxResultBytes: 20 << 20, PostgresMaxResultRows: 10000, PostgresMaxJoinExpansion: 10, PostgresMaxReplicationLagBytes: 16 << 20}
	cfg.RuleEnabled = map[string]bool{}
	for _, rule := range api.PostgresCatalog() {
		cfg.RuleEnabled[rule.ID] = true
	}
	session, err := openNativeSQL(context.Background(), src, "app", sqltext.Postgres)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tx, err := session.conn.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := setPostgresBudget(context.Background(), tx, cfg, true); err != nil {
		t.Fatal(err)
	}
	tokens, _ := sqltext.Scan("SELECT 1", sqltext.Options{Dialect: sqltext.Postgres})
	inst, _, err := postgresEvidence(context.Background(), tx, tokens, "app", false)
	if err != nil {
		t.Fatalf("instance evidence: %v", err)
	}
	cap := api.PostgresCapability{Version: inst.Version, SystemID: inst.SystemID, Role: inst.Role, SettingsHash: inst.SettingsHash, ValidUntil: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), Product: inst.Product, Cancellation: true, TempLimit: true, Monitoring: true}
	encoded, _ := json.Marshal(cap)
	cfg.PostgresCapabilityJSON = string(encoded)
	return db, src, &api.AuditRole{PostgresRules: cfg}
}

func requirePGReview(t *testing.T, text, mode string, src *api.DataSource, rules *api.AuditRole) *api.CheckReply {
	t.Helper()
	rep, err := NewEngine().Check(context.Background(), &api.CheckRequest{Source: src, RuleSet: rules, Schema: "app", Sql: text, Mode: mode})
	if err != nil || rep == nil || !rep.Ok {
		t.Fatalf("review unavailable: %+v %v", rep, err)
	}
	for _, r := range rep.Records {
		if r.Level == 1 && !r.RequiresDBAApproval {
			t.Fatalf("unexpected denial: %s", r.Error)
		}
	}
	return rep
}
func pgRequest(t *testing.T, text string, kind int32, src *api.DataSource, rules *api.AuditRole) *api.ExecRequest {
	t.Helper()
	rep := requirePGReview(t, text, "write", src, rules)
	now := time.Now().UTC()
	req := &api.ExecRequest{Order: &api.Order{WorkId: fmt.Sprintf("pg-%d", now.UnixNano()), Sql: text, DataBase: "app", Username: "requester", Type: kind}, Source: src, RuleSet: rules, DBAApproval: &api.DBAApproval{Approved: true, Approver: "independent_dba", Reason: "isolated validation"}}
	req.Authorization = &api.ExecutionAuthorization{Digest: api.ApprovalDigest(req.Order, src, rules), ApprovedBy: "independent_reviewer", ApprovedAt: now, ExpiresAt: now.Add(time.Hour), ObjectsHash: api.PostgresReviewHash(rep.Records)}
	return req
}
func pgExecSQL(t *testing.T, db *sql.DB, text string) {
	t.Helper()
	if _, err := db.Exec(text); err != nil {
		t.Fatalf("fixture SQL failed: %v", err)
	}
}

func TestPostgresFullLive(t *testing.T) {
	db, src, rules := pgFixture(t)
	name := fmt.Sprintf("validation_%d", time.Now().UnixNano())
	qualified := "app." + name
	pgExecSQL(t, db, "CREATE TABLE "+qualified+"(id integer PRIMARY KEY,v integer,note text); ALTER TABLE "+qualified+" OWNER TO yearning_change; INSERT INTO "+qualified+" VALUES (1,10,'same'),(2,20,'same'),(3,30,'other'); ANALYZE "+qualified)
	t.Cleanup(func() { _, _ = db.Exec("DROP TABLE IF EXISTS " + qualified + " CASCADE") })
	governance := map[string]api.ObjectGovernance{qualified: {Owner: "validation owner", Purpose: "isolated rule acceptance", Classification: "test", Retention: "7d", RecoveryReference: "isolated canary fixture"}}
	encoded, _ := json.Marshal(governance)
	rules.PostgresGovernanceJSON = string(encoded)
	t.Run("all_84_decisions", func(t *testing.T) {
		rep := requirePGReview(t, "SELECT id,note FROM "+qualified+" WHERE id=1", "query", src, rules)
		seen := map[string]bool{}
		for _, f := range rep.Records[0].Findings {
			seen[f.RuleID] = true
		}
		if len(seen) != 84 {
			t.Fatalf("decisions=%d", len(seen))
		}
	})
	t.Run("PostgresAuditEvidence_capability_required", func(t *testing.T) {
		copy := *rules
		copy.PostgresCapabilityJSON = ""
		rep := checkPostgreSQL(context.Background(), &api.CheckRequest{Source: src, RuleSet: &copy, Schema: "app", Sql: "SELECT 1", Mode: "query"})
		if rep.Records[0].Level != 1 {
			t.Fatal("unverified capability accepted")
		}
	})
	t.Run("safe_write_commit", func(t *testing.T) {
		req := pgRequest(t, "UPDATE "+qualified+" SET v=11 WHERE id=1", 1, src, rules)
		rep, err := NewEngine().Exec(context.Background(), req)
		if err != nil || !rep.Ok || rep.ExecutionState != "succeeded" || rep.Affected != 1 {
			t.Fatalf("execution %+v %v", rep, err)
		}
	})
	t.Run("PostgresPreCommitValidation_over_budget_rollback", func(t *testing.T) {
		copy := *rules
		copy.PostgresMaxAffectRows = 1
		req := pgRequest(t, "UPDATE "+qualified+" SET v=99 WHERE id>=1", 1, src, &copy)
		rep, err := NewEngine().Exec(context.Background(), req)
		if err != nil || rep.Ok || rep.ExecutionState != "rolled_back" || !rep.AffectedKnown || rep.Affected != 0 {
			t.Fatalf("rollback %+v %v", rep, err)
		}
		var n int
		if err := db.QueryRow("SELECT count(*) FROM " + qualified + " WHERE v=99").Scan(&n); err != nil || n != 0 {
			t.Fatalf("rollback did not preserve data %d %v", n, err)
		}
	})
	t.Run("PostgresApprovalIntegrity_changed_SQL", func(t *testing.T) {
		req := pgRequest(t, "UPDATE "+qualified+" SET v=12 WHERE id=1", 1, src, rules)
		req.Order.Sql = "UPDATE " + qualified + " SET v=999 WHERE id=1"
		rep, _ := NewEngine().Exec(context.Background(), req)
		if rep.Ok || rep.ExecutionState != "not_started" || !strings.Contains(rep.Error, "PostgresApprovalIntegrity") {
			t.Fatalf("changed approval accepted %+v", rep)
		}
	})
	t.Run("PostgresApprovalIntegrity_changed_object", func(t *testing.T) {
		req := pgRequest(t, "UPDATE "+qualified+" SET v=12 WHERE id=1", 1, src, rules)
		pgExecSQL(t, db, "ALTER TABLE "+qualified+" ADD COLUMN extra integer")
		rep, _ := NewEngine().Exec(context.Background(), req)
		if rep.Ok || rep.ExecutionState != "not_started" {
			t.Fatalf("changed object accepted %+v", rep)
		}
	})
	t.Run("PostgresProtectedObjectWrite_protected", func(t *testing.T) {
		copy := *rules
		copy.PostgresProtectedObjects = qualified
		rep := checkPostgreSQL(context.Background(), &api.CheckRequest{Source: src, RuleSet: &copy, Schema: "app", Sql: "UPDATE " + qualified + " SET v=1 WHERE id=1"})
		if rep.Records[0].Level != 1 {
			t.Fatal("protected write accepted")
		}
	})
	t.Run("PostgresSensitiveDataAccess_sensitive_alias", func(t *testing.T) {
		copy := *rules
		copy.PostgresSensitiveColumns = qualified + ".note"
		rep := checkPostgreSQL(context.Background(), &api.CheckRequest{Source: src, RuleSet: &copy, Schema: "app", Sql: "SELECT lower(note) AS public_value FROM " + qualified, Mode: "query"})
		if rep.Records[0].Level != 1 {
			t.Fatal("sensitive expression accepted")
		}
	})
	t.Run("PostgresObjectGovernance_governance", func(t *testing.T) {
		copy := *rules
		copy.PostgresGovernanceJSON = ""
		copy.RuleLevel = map[string]string{"PostgresObjectGovernance": "error"}
		rep := checkPostgreSQL(context.Background(), &api.CheckRequest{Source: src, RuleSet: &copy, Schema: "app", Sql: "ALTER TABLE " + qualified + " ADD COLUMN absent integer"})
		if rep.Records[0].Level != 1 {
			t.Fatal("missing governance accepted")
		}
	})
	t.Run("PostgresConcurrentIndexTransaction_concurrent_index", func(t *testing.T) {
		idx := name + "_idx"
		req := pgRequest(t, "CREATE INDEX CONCURRENTLY "+idx+" ON "+qualified+"(v)", 0, src, rules)
		rep, err := NewEngine().Exec(context.Background(), req)
		if err != nil || !rep.Ok {
			t.Fatalf("concurrent index %+v %v", rep, err)
		}
	})
	t.Run("PostgresIndexValidity_invalid_unique_residual", func(t *testing.T) {
		idx := name + "_bad_idx"
		req := pgRequest(t, "CREATE UNIQUE INDEX CONCURRENTLY "+idx+" ON "+qualified+"(note)", 0, src, rules)
		rep, err := NewEngine().Exec(context.Background(), req)
		if err != nil || rep.Ok || rep.ExecutionState != "unknown" {
			t.Fatalf("invalid index outcome %+v %v", rep, err)
		}
		var valid bool
		if err := db.QueryRow("SELECT indisvalid FROM pg_index WHERE indexrelid=$1::regclass", "app."+idx).Scan(&valid); err != nil || valid {
			t.Fatalf("missing invalid residual %v %v", valid, err)
		}
		pgExecSQL(t, db, "DROP INDEX app."+idx)
	})
	t.Run("PostgresLockWait_lock_timeout", func(t *testing.T) {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.Exec("LOCK TABLE " + qualified + " IN ACCESS EXCLUSIVE MODE"); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		rep := checkPostgreSQL(context.Background(), &api.CheckRequest{Source: src, RuleSet: rules, Schema: "app", Sql: "UPDATE " + qualified + " SET v=1 WHERE id=1"})
		if time.Since(start) > 5*time.Second {
			t.Fatal("lock budget not effective")
		}
		if rep.Ok && rep.Records[0].Level != 1 {
			t.Fatal("blocked native validation accepted")
		}
	})
	t.Logf("real instance %s; 84-rule catalog and native executor validated", src.Connection.Postgres.Database)
}
