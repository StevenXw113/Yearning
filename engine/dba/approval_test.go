package dba

import (
	"engine/api"
	"testing"
)

func TestRequirement(t *testing.T) {
	for _, tc := range []struct {
		kind, command string
		required      bool
	}{
		{"mysql", "/* DROP INDEX x */ DROP TABLE IF EXISTS `t`", true},
		{"mysql", "SELECT 'DROP TABLE t'; TRUNCATE TABLE t", true},
		{"mysql", "ALTER TABLE t DROP COLUMN secret", true},
		{"mysql", "ALTER TABLE t ADD c int, DROP old_c", true},
		{"mysql", "ALTER TABLE t TRUNCATE PARTITION p", true},
		{"mysql", "ALTER TABLE t DISCARD TABLESPACE", true},
		{"mysql", "SET PASSWORD FOR 'u'@'%'='p'", true},
		{"mysql", "RENAME TABLE t TO u", true},
		{"mysql", "GRANT SELECT ON app.* TO 'u'@'%'", true},
		{"mysql", "CREATE USER 'x' IDENTIFIED BY 'p'", true},
		{"mysql", "SET @@GLOBAL.max_connections=100", true},
		{"postgres", "DROP SCHEMA app CASCADE", true},
		{"postgres", "ALTER TABLE app.t RENAME TO u", true},
		{"postgres", "ALTER ROLE u SUPERUSER", true},
		{"postgres", "SET SESSION ROLE u", true},
		{"postgres", "SET LOCAL ROLE u", true},
		{"postgres", "ALTER TABLE t OWNER TO u", true},
		{"postgres", "ALTER DATABASE app OWNER TO u", true},
		{"postgres", "ALTER SEQUENCE s OWNER TO u", true},
		{"postgres", "ALTER TABLE t DISABLE ROW LEVEL SECURITY", true},
		{"postgres", "CREATE POLICY p ON t USING (true)", true},
		{"postgres", "DROP OWNED BY u", true},
		{"postgres", "REASSIGN OWNED BY u TO v", true},
		{"postgres", "ALTER SYSTEM SET max_connections=100", true},
		{"postgres", "DO $$ BEGIN EXECUTE 'DROP TABLE t'; END $$", true},
		{"doris", "TRUNCATE TABLE t", true},
		{"doris", "ALTER TABLE t DROP PARTITION p", true},
		{"doris", "ALTER TABLE t REPLACE WITH TABLE other", true},
		{"mongodb", `{"drop":"t"}`, true},
		{"mongodb", `{"renameCollection":"a.t","to":"a.u"}`, true},
		{"redis", "flushdb", true},
		{"redis", "ACL SETUSER u on", true},
		{"redis", "CONFIG SET maxmemory 0", true},
		{"redis", "RENAME app:a app:b", true},
		{"redis", "COPY app:a app:b REPLACE", true},
		{"redis", "EVAL 'return redis.call(\"FLUSHDB\")' 0", true},
		{"redis", "CLUSTER SETSLOT 1 NODE n", true},
		{"mysql", "CREATE TABLE t(id int COMMENT 'DROP TABLE x') COMMENT='x'", false},
		{"mysql", "ALTER TABLE t ADD INDEX idx(id)", false},
		{"mysql", "ALTER TABLE t DROP INDEX idx", false},
		{"mysql", "SELECT 'GRANT SELECT; DROP TABLE x'", false},
		{"postgres", "COMMENT ON TABLE t IS 'DROP TABLE x'", false},
		{"postgres", "CREATE INDEX idx ON t(id)", false},
		{"postgres", "ALTER TABLE t RENAME COLUMN a TO b", false},
		{"postgres", "SELECT $$TRUNCATE t$$", false},
		{"mongodb", `{"createIndexes":"t","indexes":[{"name":"x","key":{"id":1}}]}`, false},
		{"redis", "SET app:key 'FLUSHALL' EX 60", false},
		{"redis", "DEL app:key", false},
		{"redis", "COPY app:a app:b", false},
		{"redis", "CONFIG GET maxmemory", false},
		{"redis", "ACL LIST", false},
		{"redis", "CLUSTER INFO", false},
	} {
		t.Run(tc.kind+"/"+tc.command, func(t *testing.T) {
			r, err := Check(tc.kind, tc.command)
			if err != nil || r.Required != tc.required {
				t.Fatalf("got %+v %v, required=%v", r, err, tc.required)
			}
			if r.Required && (r.RuleID == "" || r.Message == "") {
				t.Fatal("missing audit evidence")
			}
		})
	}
}

func TestInvalidInput(t *testing.T) {
	for _, tc := range [][2]string{{"mysql", "SELECT 'unterminated"}, {"mysql", "/*! DROP TABLE t */"}, {"redis", `SET "x`}, {"mongodb", "bad"}, {"unknown", "x"}} {
		if _, err := Check(tc[0], tc[1]); err == nil {
			t.Fatalf("accepted invalid %q", tc)
		}
	}
}

func TestValid(t *testing.T) {
	for _, a := range []*api.DBAApproval{nil, {}, {Approved: true}, {Approved: true, Approver: " ", Reason: "x"}, {Approved: true, Approver: "dba", Reason: "\n"}, {Approver: "dba", Reason: "ok"}} {
		if Valid(a) {
			t.Fatalf("accepted incomplete approval %+v", a)
		}
	}
	if !Valid(&api.DBAApproval{Approved: true, Approver: "dba", Reason: "reviewed"}) {
		t.Fatal("complete approval rejected")
	}
}
