package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"engine/api"
	"engine/internal/postgrescheck"
	"engine/internal/sqltext"
	"engine/postgresconn"
	"fmt"
	"testing"
	"time"
)

func pgFind(t *testing.T, rep *api.CheckReply, id, status string) api.Finding {
	t.Helper()
	if rep == nil || !rep.Ok {
		t.Fatalf("review unavailable: %+v", rep)
	}
	for _, r := range rep.Records {
		for _, f := range r.Findings {
			if f.RuleID == id && f.Status == status {
				t.Logf("RULE %s %s %s %s", id, f.Status, f.Action, f.Reason)
				return f
			}
		}
	}
	for _, r := range rep.Records {
		t.Logf("review: %s", r.Error)
	}
	t.Fatalf("missing %s %s", id, status)
	return api.Finding{}
}

func pgRefreshCapability(t *testing.T, src *api.DataSource, rules *api.AuditRole) {
	t.Helper()
	s, err := openNativeSQL(t.Context(), src, "app", sqltext.Postgres)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tx, err := s.conn.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := setPostgresBudget(t.Context(), tx, rules.PostgresRules, true); err != nil {
		t.Fatal(err)
	}
	tokens, _ := sqltext.Scan("SELECT 1", sqltext.Options{Dialect: sqltext.Postgres})
	inst, _, err := postgresEvidence(t.Context(), tx, tokens, "app", false)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(api.PostgresCapability{Version: inst.Version, Product: inst.Product, SystemID: inst.SystemID, Role: inst.Role, SettingsHash: inst.SettingsHash, ValidUntil: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), Cancellation: true, TempLimit: true, Monitoring: true})
	rules.PostgresCapabilityJSON = string(b)
}

func pgRegular(t *testing.T, src *api.DataSource) *sql.DB {
	t.Helper()
	p := src.Connection.Postgres
	db, err := postgresconn.Open(t.Context(), postgresconn.Config{Address: p.Address, Port: p.Port, Database: p.Database, SSLMode: p.SSLMode, Username: src.Username, Password: src.Password})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestPostgresRulesLive(t *testing.T) {
	db, src, rules := pgFixture(t)
	name := fmt.Sprintf("rules_%d", time.Now().UnixNano())
	table := "app." + name
	pgExecSQL(t, db, "CREATE TABLE "+table+"(id integer PRIMARY KEY,v integer,note text);ALTER TABLE "+table+" OWNER TO yearning_change;INSERT INTO "+table+" VALUES(1,10,'a'),(2,20,'b');ANALYZE "+table)
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS " + table + " CASCADE") })
	g := map[string]api.ObjectGovernance{table: {Owner: "acceptance", Purpose: "isolated", Classification: "test", Retention: "7d", RecoveryReference: "fixture"}}
	b, _ := json.Marshal(g)
	rules.PostgresGovernanceJSON = string(b)
	check := func(text, mode string, cfg *api.AuditRole) *api.CheckReply {
		rep, err := NewEngine().Check(t.Context(), &api.CheckRequest{Sql: text, Schema: "app", Mode: mode, Source: src, RuleSet: cfg})
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	cases := []struct{ id, sql, mode, status string }{
		{"PostgresSyntaxValidation", "SELECT id FRO " + table, "query", "UNKNOWN"},
		{"PostgresObjectResolution", "SELECT id FROM app.missing_" + name, "query", "UNKNOWN"},
		{"PostgresExternalAccess", "COPY " + table + " TO PROGRAM 'id'", "write", "HIT"},
		{"PostgresSecurityPolicyChange", "ALTER TABLE " + table + " OWNER TO postgres", "write", "HIT"},
		{"PostgresSessionParameterChange", "SET ROLE postgres", "write", "HIT"},
		{"PostgresAdministrativeCommand", "CREATE ROLE forbidden_" + name, "write", "HIT"},
		{"PostgresDynamicStatement", "DO $$BEGIN NULL; END$$", "write", "HIT"},
		{"PostgresReadOnlySemantics", "SELECT id INTO app.forbidden_copy FROM " + table, "query", "HIT"},
		{"PostgresCredentialExposure", "ALTER ROLE yearning_change PASSWORD 'canary_not_a_credential'", "write", "HIT"},
		{"PostgresDestructiveDDL", "DROP TABLE " + table, "write", "HIT"},
		{"PostgresCascadeDDL", "DROP TABLE " + table + " CASCADE", "write", "HIT"},
		{"PostgresTableRewrite", "ALTER TABLE " + table + " ADD COLUMN testcol integer", "write", "HIT"},
		{"PostgresDDLLockBudget", "ALTER TABLE " + table + " ADD COLUMN testcol integer", "write", "PASS"},
		{"PostgresConcurrentIndexTransaction", "CREATE INDEX CONCURRENTLY " + name + "_mix ON " + table + "(v);UPDATE " + table + " SET v=1 WHERE id=1", "write", "HIT"},
		{"PostgresConstraintScan", "ALTER TABLE " + table + " ADD CONSTRAINT " + name + "_check CHECK(v>0)", "write", "HIT"},
		{"PostgresConstraintValidation", "ALTER TABLE " + table + " ADD CONSTRAINT " + name + "_check CHECK(v>0) NOT VALID", "write", "HIT"},
		{"PostgresUniqueConstraint", "ALTER TABLE " + table + " ADD CONSTRAINT " + name + "_unique UNIQUE(note)", "write", "HIT"},
		{"PostgresColumnDataLoss", "ALTER TABLE " + table + " DROP COLUMN note", "write", "HIT"},
		{"PostgresDefaultValueChange", "ALTER TABLE " + table + " ALTER COLUMN v SET DEFAULT 9", "write", "HIT"},
		{"PostgresAddedColumnRewrite", "ALTER TABLE " + table + " ADD COLUMN d integer DEFAULT 9", "write", "HIT"},
		{"PostgresPartitionChange", "ALTER TABLE " + table + " ATTACH PARTITION app.child FOR VALUES FROM(0) TO(10)", "write", "HIT"},
		{"PostgresIndexChange", "CREATE INDEX " + name + "_wide ON " + table + "(v) INCLUDE(note)", "write", "HIT"},
		{"PostgresIntegrityProtection", "ALTER TABLE " + table + " DISABLE TRIGGER ALL", "write", "HIT"},
		{"PostgresStorageChange", "ALTER TABLE " + table + " SET UNLOGGED", "write", "HIT"},
		{"PostgresDDLReadCost", "CREATE TABLE app.forbidden_copy AS SELECT id FROM " + table, "write", "HIT"},
		{"PostgresMaintenanceOperation", "VACUUM FULL " + table, "write", "HIT"},
		{"PostgresWritePredicate", "UPDATE " + table + " SET v=9 WHERE TRUE", "write", "HIT"},
		{"PostgresUpdateSourceUniqueness", "UPDATE " + table + " t SET v=s.v FROM " + table + " s WHERE t.id=1", "write", "HIT"},
		{"PostgresConflictWrite", "INSERT INTO " + table + "(id,v) VALUES(1,3) ON CONFLICT(id) DO NOTHING", "write", "HIT"},
		{"PostgresInsertColumnList", "INSERT INTO " + table + " VALUES(4,4,'d')", "write", "HIT"},
		{"PostgresKeyColumnChange", "UPDATE " + table + " SET id=9 WHERE id=1", "write", "HIT"},
		{"PostgresWriteTransactionBudget", "UPDATE " + table + " SET v=9 WHERE id=1", "write", "PASS"},
		{"PostgresRedundantUpdate", "UPDATE " + table + " SET v=v WHERE id=1", "write", "HIT"},
		{"PostgresReturningOutput", "DELETE FROM " + table + " WHERE id=1 RETURNING note", "write", "HIT"},
		{"PostgresImportQuality", "COPY " + table + " FROM STDIN", "write", "HIT"},
		{"PostgresSkipLockedSemantics", "UPDATE " + table + " SET v=9 WHERE id IN(SELECT id FROM " + table + " FOR UPDATE SKIP LOCKED)", "write", "HIT"},
		{"PostgresBatchRecovery", "UPDATE " + table + " SET v=9 WHERE id=1", "write", "HIT"},
		{"PostgresPersistentCTID", "UPDATE " + table + " SET v=9 WHERE ctid='(0,1)'", "write", "HIT"},
		{"PostgresSequenceSideEffect", "INSERT INTO " + table + "(id) VALUES(nextval('app.no_sequence'))", "write", "HIT"},
		{"PostgresRepeatedRowWrite", "WITH x AS (DELETE FROM " + table + " WHERE id=1 RETURNING id) UPDATE " + table + " SET v=9 WHERE id=2", "write", "HIT"},
		{"PostgresSelectStar", "SELECT * FROM " + table, "query", "HIT"},
		{"PostgresRowLockQuery", "SELECT id FROM " + table + " FOR SHARE", "query", "HIT"},
		{"PostgresRecursiveExpansion", "SELECT generate_series(1,100)", "query", "HIT"},
		{"PostgresParameterPlan", "SELECT id FROM " + table + " WHERE id=$1", "query", "HIT"},
		{"PostgresOptimizationBarrier", "WITH x AS MATERIALIZED(SELECT id FROM " + table + ") SELECT id FROM x", "query", "HIT"},
		{"PostgresSessionTimeout", "SELECT id FROM " + table, "query", "PASS"},
		{"PostgresTransactionBoundary", "BEGIN;UPDATE " + table + " SET v=9 WHERE id=1;COMMIT", "write", "HIT"},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) { pgFind(t, check(tc.sql, tc.mode, rules), tc.id, tc.status) })
	}
	t.Run("PostgresBlockingIndex_size", func(t *testing.T) {
		cfg := *rules
		cfg.PostgresMaxRelationBytes = 1
		pgFind(t, check("CREATE INDEX "+name+"_size ON "+table+"(v)", "write", &cfg), "PostgresBlockingIndex", "HIT")
	})
	t.Run("PostgresWriteEstimate_estimated", func(t *testing.T) {
		cfg := *rules
		cfg.PostgresMaxAffectRows = 1
		pgFind(t, check("UPDATE "+table+" SET v=9 WHERE id>=1", "write", &cfg), "PostgresWriteEstimate", "HIT")
	})
	t.Run("PostgresObjectPermission_permissions", func(t *testing.T) {
		pgExecSQL(t, db, "ALTER TABLE "+table+" OWNER TO postgres;REVOKE ALL ON "+table+" FROM yearning_change")
		defer pgExecSQL(t, db, "ALTER TABLE "+table+" OWNER TO yearning_change")
		pgFind(t, check("UPDATE "+table+" SET v=9 WHERE id=1", "write", rules), "PostgresObjectPermission", "HIT")
	})
	t.Run("PostgresExtensionAuthorization_RLS", func(t *testing.T) {
		pgExecSQL(t, db, "ALTER TABLE "+table+" ENABLE ROW LEVEL SECURITY")
		defer pgExecSQL(t, db, "ALTER TABLE "+table+" DISABLE ROW LEVEL SECURITY")
		pgFind(t, check("SELECT id FROM "+table, "query", rules), "PostgresExtensionAuthorization", "HIT")
	})
	t.Run("PostgresStatisticsFreshness_missing_statistics", func(t *testing.T) {
		other := table + "_nostats"
		pgExecSQL(t, db, "CREATE TABLE "+other+"(id integer);ALTER TABLE "+other+" OWNER TO yearning_change")
		defer db.Exec("DROP TABLE " + other)
		pgFind(t, check("SELECT id FROM "+other, "query", rules), "PostgresStatisticsFreshness", "UNKNOWN")
	})
	t.Run("PostgresQueryResourceBudget_settings_drift", func(t *testing.T) {
		cfg := *rules
		cfg.PostgresMaxTempFileKB = 1
		pgFind(t, check("SELECT id FROM "+table, "query", &cfg), "PostgresQueryResourceBudget", "HIT")
	})
	t.Run("PostgresConcurrentIndexConflict_long_transaction", func(t *testing.T) {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.Exec("SELECT 1"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2100 * time.Millisecond)
		pgFind(t, check("CREATE INDEX CONCURRENTLY "+name+"_long ON "+table+"(v)", "write", rules), "PostgresConcurrentIndexConflict", "HIT")
		cfg := *rules
		cfg.PostgresMaxSnapshotAgeMS = 100
		pgFind(t, check("SELECT id FROM "+table, "query", &cfg), "PostgresTransactionAge", "HIT")
	})
	t.Run("PostgresWriteSideEffect_trigger", func(t *testing.T) {
		fn := table + "_fn"
		pgExecSQL(t, db, "CREATE FUNCTION "+fn+"() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'must not execute'; END $$;CREATE TRIGGER canary BEFORE UPDATE ON "+table+" FOR EACH ROW EXECUTE FUNCTION "+fn+"()")
		defer db.Exec("DROP TRIGGER canary ON " + table + ";DROP FUNCTION " + fn + "()")
		pgFind(t, check("UPDATE "+table+" SET v=9 WHERE id=1", "write", rules), "PostgresWriteSideEffect", "HIT")
	})
	t.Run("PostgresExtensionAuthorization_immutable_function_canary", func(t *testing.T) {
		fn := table + "_udf"
		pgExecSQL(t, db, "CREATE FUNCTION "+fn+"() RETURNS integer LANGUAGE plpgsql IMMUTABLE AS $$ BEGIN RAISE EXCEPTION 'must not plan'; END $$")
		defer db.Exec("DROP FUNCTION " + fn + "()")
		rep := check("SELECT "+fn+"()", "query", rules)
		pgFind(t, rep, "PostgresObjectResolution", "UNKNOWN")
		if len(rep.Records[0].Plan) > 0 {
			t.Fatal("untrusted function was planned")
		}
	})
	t.Run("PostgresPartitionConcurrentIndex_partition", func(t *testing.T) {
		part := table + "_part"
		pgExecSQL(t, db, "CREATE TABLE "+part+"(id integer) PARTITION BY RANGE(id);ALTER TABLE "+part+" OWNER TO yearning_change")
		defer db.Exec("DROP TABLE " + part)
		pgFind(t, check("CREATE INDEX CONCURRENTLY "+name+"_part_idx ON "+part+"(id)", "write", rules), "PostgresPartitionConcurrentIndex", "HIT")
	})
	t.Run("real_native_plans", func(t *testing.T) {
		planTable := table + "_plan"
		pgExecSQL(t, db, "CREATE TABLE "+planTable+" AS SELECT g AS id,g%10 AS v,repeat(md5(g::text),8) AS note FROM generate_series(1,3000) g;ANALYZE "+planTable)
		defer db.Exec("DROP TABLE " + planTable)
		plans := []struct {
			sql string
			ids []string
		}{
			{"SELECT note FROM " + planTable + " WHERE lower(note)='x'", []string{"PostgresScanCost", "PostgresIndexPredicate"}},
			{"SELECT a.id FROM " + planTable + " a CROSS JOIN " + planTable + " b", []string{"PostgresJoinExpansion", "PostgresRepeatedPlanWork"}},
			{"SELECT note FROM " + planTable + " ORDER BY note LIMIT 1", []string{"PostgresIntermediateResult", "PostgresUpstreamCost"}},
			{"SELECT note FROM " + planTable, []string{"PostgresPagination"}},
			{"SELECT id FROM " + planTable + " UNION ALL SELECT id FROM " + planTable, []string{"PostgresPartitionPruning"}},
		}
		for _, tc := range plans {
			var raw []byte
			if err := db.QueryRow("EXPLAIN(FORMAT JSON,VERBOSE TRUE,ANALYZE FALSE) " + tc.sql).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			p, err := postgrescheck.ParsePlan(raw)
			if err != nil {
				t.Fatal(err)
			}
			fs := p.Findings(api.PostgresRules{RuleEnabled: rules.RuleEnabled, PostgresMaxPlanCost: 1, PostgresMaxPlanRows: 1, PostgresMaxJoinExpansion: 2, PostgresMaxIntermediateBytes: 1, PostgresMaxResultBytes: 1})
			for _, id := range tc.ids {
				found := false
				for _, f := range fs {
					if f.RuleID == id && f.Status == "HIT" {
						found = true
						t.Logf("RULE %s HIT actual native EXPLAIN", id)
					}
				}
				if !found {
					t.Errorf("native plan missing %s: %s", id, raw)
				}
			}
		}
	})
	t.Run("PostgresRemoteRead_foreign_table", func(t *testing.T) {
		var existed bool
		if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_extension WHERE extname='postgres_fdw')").Scan(&existed); err != nil {
			t.Fatal(err)
		}
		pgExecSQL(t, db, "CREATE EXTENSION IF NOT EXISTS postgres_fdw")
		if !existed {
			defer db.Exec("DROP EXTENSION postgres_fdw")
		}
		server := name + "_fdw"
		foreign := table + "_foreign"
		pgExecSQL(t, db, "CREATE SERVER "+server+" FOREIGN DATA WRAPPER postgres_fdw OPTIONS(host '127.0.0.1',port '1',dbname 'unreachable');CREATE FOREIGN TABLE "+foreign+"(id integer) SERVER "+server+";GRANT SELECT ON "+foreign+" TO yearning_change")
		defer db.Exec("DROP SERVER " + server + " CASCADE")
		pgFind(t, check("SELECT id FROM "+foreign, "query", rules), "PostgresRemoteRead", "HIT")
	})
	t.Run("PostgresBatchWritePressure_dead_tuples", func(t *testing.T) {
		pgExecSQL(t, db, "UPDATE "+table+" SET v=v+1;SELECT pg_stat_force_next_flush()")
		deadline := time.Now().Add(3 * time.Second)
		for {
			var n int
			if err := db.QueryRow("SELECT n_dead_tup FROM pg_stat_all_tables WHERE relid=$1::regclass", table).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("dead tuple statistics not visible")
			}
			time.Sleep(50 * time.Millisecond)
		}
		pgFind(t, check("UPDATE "+table+" SET v=9 WHERE id=1", "write", rules), "PostgresBatchWritePressure", "HIT")
		pgExecSQL(t, db, "UPDATE "+table+" SET v=v-1")
	})
	t.Run("common_level_and_action", func(t *testing.T) {
		for _, tc := range []struct{ level, action string }{{"error", "DENY"}, {"warn", "WARN"}, {"observe", "OBSERVE"}} {
			cfg := *rules
			cfg.RuleLevel = map[string]string{"PostgresSelectStar": tc.level}
			f := pgFind(t, check("SELECT * FROM "+table, "query", &cfg), "PostgresSelectStar", "HIT")
			if f.Level != tc.level || f.Action != tc.action {
				t.Fatalf("policy ignored %+v", f)
			}
		}
		cfg := *rules
		cfg.RuleEnabled = map[string]bool{"PostgresSelectStar": false}
		f := pgFind(t, check("SELECT * FROM "+table, "query", &cfg), "PostgresSelectStar", "NOT_APPLICABLE")
		if f.Reason != "RULE_DISABLED" {
			t.Fatalf("disabled rule still active %+v", f)
		}
	})
	var untouched int
	if err := db.QueryRowContext(context.Background(), "SELECT count(*) FROM "+table+" WHERE v IN(10,20)").Scan(&untouched); err != nil || untouched != 2 {
		t.Fatalf("preview changed rows: %d %v", untouched, err)
	}
}
