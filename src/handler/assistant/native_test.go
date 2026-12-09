package assistant

import (
	"strings"
	"testing"

	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"engine/api"
)

func TestNativeRoundTripDoesNotExposeNamesOrValues(t *testing.T) {
	meta := []tableMetadata{{Name: "private_table_xyz", Fields: []dbengine.FieldInfo{{Field: "private_id_xyz", Type: "integer", Null: "NO"}, {Field: "private_note_xyz", Type: "text", Null: "YES"}}}}
	cases := []struct{ kind, sql, op string }{
		{"postgres", "INSERT INTO private_schema_xyz.private_table_xyz (private_id_xyz, private_note_xyz) VALUES (20261208, 'sensitive_value_xyz')", "insert"},
		{"postgres", "SELECT private_id_xyz FROM private_schema_xyz.private_table_xyz WHERE private_id_xyz = 20261208", "select"},
		{"postgres", "UPDATE private_schema_xyz.private_table_xyz SET private_note_xyz = 'sensitive_value_xyz' WHERE private_id_xyz = 20261208", "update"},
		{"postgres", "DELETE FROM private_schema_xyz.private_table_xyz WHERE private_id_xyz = 20261208", "delete"},
		{"postgres", "CREATE INDEX private_index_xyz ON private_schema_xyz.private_table_xyz (private_id_xyz)", "ddl"},
		{"mongodb", `{"insert":"private_table_xyz","documents":[{"private_id_xyz":20261208,"private_note_xyz":"sensitive_value_xyz"}]}`, "insert"},
		{"mongodb", `{"find":"private_table_xyz","filter":{"private_id_xyz":20261208},"projection":{"private_note_xyz":1}}`, "select"},
		{"mongodb", `{"update":"private_table_xyz","updates":[{"q":{"private_id_xyz":20261208},"u":{"$set":{"private_note_xyz":"sensitive_value_xyz"}}}]}`, "update"},
		{"mongodb", `{"delete":"private_table_xyz","deletes":[{"q":{"private_id_xyz":20261208},"limit":1}]}`, "delete"},
		{"mongodb", `{"createIndexes":"private_table_xyz","indexes":[{"key":{"private_id_xyz":1},"name":"private_index_xyz"}]}`, "ddl"},
		{"redis", "SET private_key_xyz sensitive_value_xyz", "insert"},
		{"redis", "GET private_key_xyz", "select"},
		{"redis", "DEL private_key_xyz", "delete"},
	}
	for _, tc := range cases {
		t.Run(tc.kind+"/"+tc.op, func(t *testing.T) {
			metadata := meta
			if tc.kind == "mongodb" {
				metadata = []tableMetadata{{Name: "private_table_xyz"}}
			}
			n, err := parseNative(tc.kind, tc.sql, "private_schema_xyz", metadata)
			if err != nil {
				t.Fatal(err)
			}
			if n.operation != tc.op {
				t.Fatalf("operation %s", n.operation)
			}
			for _, raw := range []string{"private_schema_xyz", "private_table_xyz", "private_id_xyz", "private_note_xyz", "private_index_xyz", "private_key_xyz", "sensitive_value_xyz", "20261208"} {
				if strings.Contains(n.anonymous, raw) {
					t.Errorf("anonymous statement contains %s", raw)
				}
			}
			restored, err := parseNative(tc.kind, n.text, "private_schema_xyz", metadata)
			if err != nil {
				t.Fatal(err)
			}
			if restored.text != n.text || restored.anonymous != n.anonymous {
				t.Fatal("round trip changed statement or anonymous tree")
			}
		})
	}
}

func TestNativeUnsafeStatementsRejected(t *testing.T) {
	cases := []struct{ kind, sql string }{
		{"postgres", "DELETE FROM app.connection_checks"},
		{"postgres", "UPDATE app.connection_checks SET note='x'"},
		{"postgres", "SELECT pg_read_file('/etc/passwd') FROM app.connection_checks"},
		{"postgres", "SELECT id FROM forbidden.connection_checks"},
		{"postgres", "SELECT id FROM app.connection_checks; SELECT id FROM app.connection_checks"},
		{"mongodb", `{"update":"connection_checks","updates":[{"q":{},"u":{"$set":{"note":"x"}}}]}`},
		{"mongodb", `{"find":"connection_checks","filter":{"$where":"return true"}}`},
		{"mongodb", `{"aggregate":"connection_checks","pipeline":[],"cursor":{}}`},
		{"redis", "FLUSHALL"}, {"redis", "EVAL 'return 1' 0"}, {"redis", "SCAN 0"},
	}
	for _, tc := range cases {
		t.Run(tc.kind+"/"+tc.sql, func(t *testing.T) {
			if _, err := parseNative(tc.kind, tc.sql, "app", nil); err == nil {
				t.Fatal("unsafe statement accepted")
			}
		})
	}
}

func TestRedisClusterAssistantBoundary(t *testing.T) {
	source := &model.CoreDataSource{Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Mode: "cluster"}}}
	single, err := parseRedis("SET acceptance:key synthetic")
	if err != nil {
		t.Fatal(err)
	}
	if err := redisSourceBoundary(source, "db0", single); err != nil {
		t.Fatal(err)
	}
	if err := redisSourceBoundary(source, "db1", single); err == nil {
		t.Fatal("cluster db1 accepted")
	}
	multi, err := parseRedis("DEL acceptance:one acceptance:two")
	if err != nil {
		t.Fatal(err)
	}
	if err := redisSourceBoundary(source, "db0", multi); err == nil {
		t.Fatal("cluster multiple key write accepted")
	}
}

func TestNativeModelResultBindsImmutableStatementReference(t *testing.T) {
	good := `{"sql":"statement_1","reasons":["NO_CHANGE"],"risks":["VERIFY_PLAN","NO_MEASURED_BENEFIT"]}`
	if _, _, err := validateNativeModelResult(good); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"sql":"statement_2","reasons":[],"risks":[]}`,
		`{"sql":"SELECT secret FROM table_1","reasons":[],"risks":[]}`,
		`{"sql":["SET","__arg_1__","__arg_2__"],"reasons":[],"risks":[]}`,
		`{"sql":"statement_1","reasons":["FAKE_MEASURED_SPEEDUP"],"risks":[]}`,
		`{"sql":"statement_1","reasons":[],"risks":[],"extra":"ignored"}`,
		good + `{}`,
	} {
		if _, _, err := validateNativeModelResult(bad); err == nil {
			t.Errorf("unsafe model output accepted: %s", bad)
		}
	}
}

func TestDorisIndexSeedPassesSafeSQLParser(t *testing.T) {
	req := &turnRequest{Operation: "ddl", Database: "yearning_doris_dev", SelectColumns: []string{"note"}}
	meta := tableMetadata{Name: "connection_checks", Fields: []dbengine.FieldInfo{{Field: "id", Type: "bigint", Null: "NO"}, {Field: "note", Type: "varchar(128)", Null: "YES"}}}
	sql, missing, err := seedSQL(req, meta)
	if err != nil || len(missing) != 0 {
		t.Fatalf("seed failed: %v, %v", err, missing)
	}
	node, err := parseSQL(sql)
	if err != nil {
		t.Fatalf("safe ordinary index rejected: %v", err)
	}
	if err := validateAssignments(node, []tableMetadata{meta}); err != nil {
		t.Fatal(err)
	}
	d, err := discoverSQL(node, req.Database)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := restoreSQL(node)
	if err != nil {
		t.Fatal(err)
	}
	mapper := newMapper(req.Database, []tableMetadata{meta}, d, true)
	encoded, err := mapper.encode(node)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(encoded, "idx_assistant_note") {
		t.Fatal("index name leaked")
	}
	decoded, err := mapper.decode(encoded, "ddl")
	if err != nil {
		t.Fatal(err)
	}
	if decoded != canonical {
		t.Fatal("index changed after restoration")
	}
}

func TestDorisRestorationUsesPlainTypedStringLiterals(t *testing.T) {
	sql := "INSERT INTO connection_checks (id,note) VALUES (20261208,_utf8mb4'AI_ACCEPT_张''明')"
	node, err := parseSQL(sql)
	if err != nil {
		t.Fatal(err)
	}
	doris, err := restoreSQLDialect(node, "doris")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToUpper(doris), "_UTF8MB4") || !strings.Contains(doris, "'AI_ACCEPT_张''明'") {
		t.Fatalf("nonportable literal or changed value: %s", doris)
	}
	again, err := parseSQL(doris)
	if err != nil {
		t.Fatal(err)
	}
	mysql, err := restoreSQLDialect(again, "mysql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mysql, "AI_ACCEPT_张''明") {
		t.Fatal("string value changed")
	}
}

func TestSQLIndexOptionsRemainFailClosed(t *testing.T) {
	for _, sql := range []string{
		"CREATE UNIQUE INDEX test ON connection_checks (note)",
		"CREATE INDEX test USING HASH ON connection_checks (note)",
		"CREATE INDEX test ON connection_checks (note) COMMENT 'private comment'",
		"CREATE INDEX test ON connection_checks (note) INVISIBLE",
	} {
		if _, err := parseSQL(sql); err == nil {
			t.Fatalf("unsupported index option accepted: %s", sql)
		}
	}
}

func TestDorisSnapshotRendersFreshRestoredSQLAfterMapperValidation(t *testing.T) {
	original := "INSERT INTO real_schema.real_table (id,note) VALUES (20261208,'AI_ACCEPT_REAL')"
	meta := []tableMetadata{{Name: "real_table", Fields: []dbengine.FieldInfo{{Field: "id", Type: "bigint", Null: "NO"}, {Field: "note", Type: "varchar(128)", Null: "YES"}}}}
	node, err := parseSQL(original)
	if err != nil {
		t.Fatal(err)
	}
	d, err := discoverSQL(node, "real_schema")
	if err != nil {
		t.Fatal(err)
	}
	checker := newMapper("real_schema", meta, d, true)
	if _, err := checker.encode(node); err != nil {
		t.Fatal(err)
	}
	sql, err := normalizeSQLDialect(original, "doris")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"real_schema", "real_table", "AI_ACCEPT_REAL", "20261208"} {
		if !strings.Contains(sql, want) {
			t.Fatalf("restored SQL lost %s: %s", want, sql)
		}
	}
	for _, bad := range []string{"schema_1", "table_1", "column_1", "__val_", "_UTF8MB4"} {
		if strings.Contains(sql, bad) {
			t.Fatalf("anonymous/foreign syntax in draft: %s", sql)
		}
	}
}
