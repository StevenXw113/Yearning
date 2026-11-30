package sqlcheck

import (
	"engine/internal/sqltext"
	"testing"
)

func TestPolicyMatrix(t *testing.T) {
	for _, c := range []struct {
		rule      Rule
		bad, good string
		dialect   sqltext.Dialect
	}{
		{Rule{Type: "STATEMENT_WHERE_REQUIRE_UPDATE_DELETE"}, "UPDATE t SET a=1", "UPDATE t SET a=1 WHERE id=1", sqltext.MySQL},
		{Rule{Type: "STATEMENT_DISALLOW_ORDER_BY"}, "DELETE FROM t ORDER BY id", "DELETE FROM t WHERE id=1", sqltext.MySQL},
		{Rule{Type: "STATEMENT_WHERE_NO_EQUAL_NULL"}, "SELECT * FROM t WHERE a=NULL", "SELECT * FROM t WHERE a IS NULL", sqltext.MySQL},
		{Rule{Type: "STATEMENT_WHERE_NO_EQUAL_NULL"}, "UPDATE t SET a=1 WHERE NULL=a", "UPDATE t SET a=NULL WHERE id=1", sqltext.MySQL},
		{Rule{Type: "STATEMENT_INSERT_MUST_SPECIFY_COLUMN"}, "INSERT INTO t VALUES(1)", "INSERT INTO t(id) VALUES(1)", sqltext.MySQL},
		{Rule{Type: "STATEMENT_INSERT_ROW_LIMIT", Number: 1}, "INSERT INTO t VALUES(1),(2)", "INSERT INTO t VALUES(1)", sqltext.MySQL},
		{Rule{Type: "STATEMENT_DISALLOW_LIMIT"}, "UPDATE t SET a=1 LIMIT 1", "UPDATE t SET a=1 WHERE id=1", sqltext.MySQL},
		{Rule{Type: "TABLE_REQUIRE_PK"}, "CREATE TABLE t(id INT)", "CREATE TABLE t(id INT PRIMARY KEY)", sqltext.MySQL},
		{Rule{Type: "TABLE_COMMENT"}, "CREATE TABLE t(id INT)", "CREATE TABLE t(id INT) COMMENT='表'", sqltext.MySQL},
		{Rule{Type: "COLUMN_COMMENT"}, "CREATE TABLE t(id INT)", "CREATE TABLE t(id INT COMMENT '编号')", sqltext.MySQL},
		{Rule{Type: "COLUMN_REQUIRE_DEFAULT"}, "CREATE TABLE t(a INT)", "CREATE TABLE t(a INT DEFAULT 1)", sqltext.MySQL},
		{Rule{Type: "COLUMN_AUTO_INCREMENT_INITIAL_VALUE", Number: 1}, "CREATE TABLE t(id INT) AUTO_INCREMENT=2", "CREATE TABLE t(id INT) AUTO_INCREMENT=1", sqltext.MySQL},
		{Rule{Type: "COLUMN_AUTO_INCREMENT_MUST_UNSIGNED"}, "CREATE TABLE t(id INT AUTO_INCREMENT)", "CREATE TABLE t(id INT UNSIGNED AUTO_INCREMENT)", sqltext.MySQL},
		{Rule{Type: "NAMING_INDEX_IDX", Format: "^idx_"}, "CREATE TABLE t(a INT, KEY bad(a))", "CREATE TABLE t(a INT, KEY idx_a(a))", sqltext.MySQL},
		{Rule{Type: "NAMING_IDENTIFIER_NO_KEYWORD", Keywords: map[string]bool{"SELECT": true}}, "CREATE TABLE t(`select` INT)", "CREATE TABLE t(id INT)", sqltext.MySQL},
		{Rule{Type: "INDEX_KEY_NUMBER_LIMIT", Number: 1}, "CREATE TABLE t(a INT,b INT, KEY idx_ab(a,b))", "CREATE TABLE t(a INT,KEY idx_a(a))", sqltext.MySQL},
		{Rule{Type: "COLUMN_MAXIMUM_CHARACTER_LENGTH", Number: 10}, "CREATE TABLE t(a VARCHAR(20))", "CREATE TABLE t(a VARCHAR(10))", sqltext.MySQL},
		{Rule{Type: "NAMING_TABLE", Format: "^app_", MaxLength: 12}, "CREATE TABLE bad(a INT)", "CREATE TABLE app_t(a INT)", sqltext.MySQL},
		{Rule{Type: "SYSTEM_CHARSET_ALLOWLIST", List: []string{"utf8mb4"}}, "CREATE TABLE t(a INT) CHARSET=latin1", "CREATE TABLE t(a INT) CHARSET=utf8mb4", sqltext.MySQL},
		{Rule{Type: "SYSTEM_COLLATION_ALLOWLIST", List: []string{"utf8mb4_bin"}}, "CREATE TABLE t(a INT) COLLATE=utf8mb4_general_ci", "CREATE TABLE t(a INT) COLLATE=utf8mb4_bin", sqltext.MySQL},
		{Rule{Type: "COLUMN_REQUIRED", List: []string{"id"}}, "CREATE TABLE t(a INT)", "CREATE TABLE t(id INT)", sqltext.MySQL},
		{Rule{Type: "COLUMN_TYPE_DISALLOW_LIST", List: []string{"float"}}, "CREATE TABLE t(a FLOAT)", "CREATE TABLE t(a DECIMAL(10,2))", sqltext.MySQL},
		{Rule{Type: "COLUMN_TYPE_DISALLOW_LIST", List: []string{"enum"}}, "ALTER TABLE t CHANGE old_col new_col ENUM('a','b')", "ALTER TABLE t CHANGE old_col new_col INT", sqltext.MySQL},
		{Rule{Type: "COLUMN_TYPE_DISALLOW_LIST", List: []string{"float"}}, "ALTER TABLE t ADD (a FLOAT,b INT)", "ALTER TABLE t ADD (a INT,b INT)", sqltext.MySQL},
		{Rule{Type: "COLUMN_TYPE_DISALLOW_LIST", List: []string{"float"}}, "CREATE TABLE t(a REAL)", "CREATE TABLE t(a NUMERIC)", sqltext.Postgres},
		{Rule{Type: "COLUMN_MAXIMUM_CHARACTER_LENGTH", Number: 10}, "CREATE TABLE t(a CHARACTER VARYING(20))", "CREATE TABLE t(a CHARACTER VARYING(10))", sqltext.Postgres},
		{Rule{Type: "INDEX_KEY_NUMBER_LIMIT", Number: 1}, "CREATE TABLE t(a INT,b INT,UNIQUE(a,b))", "CREATE TABLE t(a INT,UNIQUE(a))", sqltext.Postgres},
		{Rule{Type: "TABLE_NO_FOREIGN_KEY"}, "CREATE TABLE t(a INT REFERENCES u(id))", "CREATE TABLE t(a INT)", sqltext.MySQL},
		{Rule{Type: "TABLE_DISALLOW_PARTITION"}, "CREATE TABLE t(a INT) PARTITION BY HASH(a)", "CREATE TABLE t(a INT)", sqltext.MySQL},
		{Rule{Type: "SYSTEM_VIEW_DISALLOW_CREATE"}, "CREATE VIEW v AS SELECT 1", "SELECT 1", sqltext.MySQL},
		{Rule{Type: "COLUMN_DISALLOW_CHANGE_TYPE"}, "ALTER TABLE t MODIFY a BIGINT", "ALTER TABLE t ADD b INT", sqltext.MySQL},
		{Rule{Type: "COLUMN_DISALLOW_CHANGING_ORDER"}, "ALTER TABLE t ADD a INT FIRST", "ALTER TABLE t ADD a INT", sqltext.MySQL},
		{Rule{Type: "INDEX_PK_TYPE_LIMIT"}, "CREATE TABLE t(a VARCHAR(10) PRIMARY KEY)", "CREATE TABLE t(a INT PRIMARY KEY)", sqltext.MySQL},
		{Rule{Type: "STATEMENT_WHERE_REQUIRE_UPDATE_DELETE"}, "WITH x AS (DELETE FROM t RETURNING *) SELECT * FROM x", "WITH x AS (DELETE FROM t WHERE id=1 RETURNING *) SELECT * FROM x", sqltext.Postgres},
		{Rule{Type: "COLUMN_DISALLOW_CHANGE_TYPE"}, "ALTER TABLE t ALTER COLUMN a TYPE BIGINT", "ALTER TABLE t ADD COLUMN b INT", sqltext.Postgres},
		{Rule{Type: "TABLE_COMMENT", Schema: "public", Comments: map[string]bool{"public.good": true}}, "CREATE TABLE bad(id INT)", "CREATE TABLE good(id INT)", sqltext.Postgres},
		{Rule{Type: "COLUMN_COMMENT", Schema: "public", Comments: map[string]bool{"public.good.id": true}}, "CREATE TABLE bad(id INT)", "CREATE TABLE good(id INT)", sqltext.Postgres},
	} {
		t.Run(c.rule.Type+"/"+string(c.dialect), func(t *testing.T) {
			for _, s := range []struct {
				text    string
				blocked bool
			}{{c.bad, true}, {c.good, false}} {
				tokens, err := sqltext.Scan(s.text, sqltext.Options{Dialect: c.dialect})
				if err != nil {
					t.Fatal(err)
				}
				if got := Check(&c.rule, tokens, c.dialect) != nil; got != s.blocked {
					t.Errorf("%q blocked=%v want=%v", s.text, got, s.blocked)
				}
			}
		})
	}
}

func TestQuotedPolicyTextDoesNotBecomeSQL(t *testing.T) {
	for _, q := range []string{"SELECT 'UPDATE t SET a=1'", "SELECT 1 /* UPDATE t SET a=1 */", "SELECT * FROM t FOR UPDATE", "CREATE TABLE t(a INT REFERENCES u(id) ON DELETE CASCADE)"} {
		tokens, err := sqltext.Scan(q, sqltext.Options{Dialect: sqltext.MySQL})
		if err != nil {
			t.Fatal(err)
		}
		if f := Check(&Rule{Type: "STATEMENT_WHERE_REQUIRE_UPDATE_DELETE"}, tokens, sqltext.MySQL); f != nil {
			t.Errorf("false write detection: %s", q)
		}
	}
}
