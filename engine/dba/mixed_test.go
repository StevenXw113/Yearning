package dba

import (
	"errors"
	"strings"
	"testing"
)

func TestSplitMixedSQL(t *testing.T) {
	for _, kind := range []string{"mysql", "postgres", "doris"} {
		text := "ALTER TABLE t ADD x INT; /* ; */ UPDATE t SET v='a;b' WHERE id=1;CREATE INDEX ix ON t(x);"
		if _, _, err := ClassifySQLChange(kind, text); !errors.Is(err, ErrMixedChange) {
			t.Fatalf("%s mixed accepted", kind)
		}
		if parts, err := SplitMixedSQL(kind, text); err != nil || len(parts) != 3 || !strings.Contains(parts[1], "a;b") {
			t.Fatalf("%s: %v %v", kind, parts, err)
		}
	}
	if parts, err := SplitMixedSQL("postgres", "ALTER TABLE t ADD x text; UPDATE t SET x=$tag$a;b$tag$ WHERE id=1;"); err != nil || len(parts) != 2 {
		t.Fatal(parts, err)
	}
	for _, text := range []string{"DROP TABLE a;UPDATE t SET v=1; SELECT 1", "DROP TABLE a; UPDATE t SET v='a;", "CREATE TEMPORARY TABLE t(id INT); INSERT INTO t VALUES(1)", "DROP TABLE a;UPDATE t SET v=@x", "DROP TABLE a;" + strings.Repeat("UPDATE t SET v=1;", 50), "DROP TABLE a;DROP TABLE b;"} {
		if _, err := SplitMixedSQL("mysql", text); err == nil {
			t.Fatal(text)
		}
	}
}
