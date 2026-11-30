package sqltext

import "testing"

func TestRollbackFacts(t *testing.T) {
	for _, c := range []struct {
		sql            string
		single, unsafe bool
		rows, columns  int
	}{
		{"UPDATE t AS a SET name='x' WHERE a.id=1", true, false, 0, 0},
		{"UPDATE t,u SET t.name='x' WHERE t.id=u.id", false, false, 0, 0},
		{"UPDATE t JOIN u ON t.id=u.id SET t.name='x' WHERE t.id=1", false, false, 0, 0},
		{"WITH x AS (SELECT 1) UPDATE t SET name='x' WHERE id=1", false, true, 0, 0},
		{"DELETE FROM t WHERE id=1", true, false, 0, 0},
		{"DELETE t FROM t,u WHERE t.id=u.id", false, false, 0, 0},
		{"INSERT INTO t(id,name) VALUES(1,'a'),(2,'b')", false, false, 2, 2},
		{"INSERT INTO t(id,name) VALUES(1,concat('a','b'))", false, true, 1, 2},
		{"INSERT INTO t(id) VALUES(1) ON DUPLICATE KEY UPDATE id=2", false, true, 1, 1},
		{"REPLACE INTO t(id) VALUES(1)", false, true, 1, 1},
	} {
		tokens, err := Scan(c.sql, Options{Dialect: MySQL})
		if err != nil {
			t.Fatal(err)
		}
		n := InspectDML(tokens)
		if n.Single != c.single || n.UnsafeInsert != c.unsafe || len(n.Values) != c.rows || len(n.Columns) != c.columns {
			t.Errorf("%s: %+v", c.sql, n)
		}
	}
}

func TestTargetTablesExcludesInsertSource(t *testing.T) {
	for _, sql := range []string{"INSERT INTO target_t(id) SELECT id FROM source_t", "INSERT INTO target_t(id) VALUES(1) ON DUPLICATE KEY UPDATE id=2"} {
		tokens, err := Scan(sql, Options{Dialect: MySQL})
		if err != nil {
			t.Fatal(err)
		}
		got := TargetTables(tokens)
		if len(got) != 1 || got[0].Name != "target_t" {
			t.Errorf("%s: %+v", sql, got)
		}
	}
	tokens, _ := Scan("UPDATE a AS x, b AS y SET x.id=2 WHERE x.id=y.id", Options{Dialect: MySQL})
	got := TargetTables(tokens)
	if len(got) != 2 || got[0].Name != "a" || got[1].Name != "b" {
		t.Fatalf("multi-table targets: %+v", got)
	}
}
