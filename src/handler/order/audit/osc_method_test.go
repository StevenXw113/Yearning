package audit

import (
	"os"
	"path/filepath"
	"testing"

	"Yearning-go/src/model"
)

func TestOSCMethodValidation(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	previous := model.C.General.GhOstPath
	model.C.General.GhOstPath = binary
	t.Cleanup(func() { model.C.General.GhOstPath = previous })
	for _, tc := range []struct {
		name, method, sql string
		engine, kind      int
		allowed           bool
	}{
		{"default native", "", "CREATE TABLE t(id INT)", 0, 0, true},
		{"explicit native", "native", "CREATE TABLE t(id INT)", 0, 0, true},
		{"explicit ghost", "gh-ost", "ALTER TABLE t ADD COLUMN added INT", 0, 0, true},
		{"terminal semicolon", "gh-ost", "ALTER TABLE `t` ADD INDEX idx_added (added);", 0, 0, true},
		{"unknown method", "other", "ALTER TABLE t ADD COLUMN added INT", 0, 0, false},
		{"dml", "gh-ost", "ALTER TABLE t ADD COLUMN added INT", 0, 1, false},
		{"postgres", "gh-ost", "ALTER TABLE t ADD COLUMN added INT", 1, 0, false},
		{"mongodb", "gh-ost", "ALTER TABLE t ADD COLUMN added INT", 2, 0, false},
		{"redis", "gh-ost", "ALTER TABLE t ADD COLUMN added INT", 3, 0, false},
		{"doris", "gh-ost", "ALTER TABLE t ADD COLUMN added INT", 4, 0, false},
		{"multiple statements", "gh-ost", "ALTER TABLE t ADD a INT; ALTER TABLE t ADD b INT", 0, 0, false},
		{"repeated semicolon", "gh-ost", "ALTER TABLE t ADD a INT;;", 0, 0, false},
		{"literal", "gh-ost", "ALTER TABLE t ADD a INT DEFAULT 1", 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			order := &model.CoreSqlOrder{DDLMethod: tc.method, SQL: tc.sql, Type: tc.kind}
			if err := ValidateDDLMethod(order, &model.CoreDataSource{DBType: tc.engine}); (err == nil) != tc.allowed {
				t.Fatalf("selection allowed=%t, want %t: %v", err == nil, tc.allowed, err)
			}
		})
	}
	model.C.General.GhOstPath = filepath.Join(t.TempDir(), "missing-gh-ost")
	if err := ValidateDDLMethod(&model.CoreSqlOrder{DDLMethod: "gh-ost", SQL: "ALTER TABLE t ADD a INT"}, &model.CoreDataSource{}); err == nil {
		t.Fatal("missing executable was accepted")
	}
}
