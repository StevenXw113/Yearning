package assistant

import (
	"Yearning-go/src/lib/dbengine"
	"strings"
	"testing"
)

func TestOptimizationInsertTargetAndClock(t *testing.T) {
	meta := []tableMetadata{{Name: "sys_menu", Fields: []dbengine.FieldInfo{{Field: "created_at", Type: "datetime", Null: "NO"}}}}
	for _, value := range []string{"NOW()", "CURRENT_TIMESTAMP", "'2026-12-01 09:00:00'"} {
		stmt, err := parseSQL("INSERT INTO `sys_menu` (created_at) VALUES (" + value + ")")
		if err != nil {
			t.Fatal(err)
		}
		objects, err := discoverSQL(stmt, "app")
		if err != nil || len(objects.tables) != 1 || objects.tables[0] != "sys_menu" || sqlOperation(stmt) != "insert" {
			t.Fatalf("target discovery failed: %v", err)
		}
		err = validateAssignments(stmt, meta)
		if strings.HasPrefix(value, "'") {
			if err != nil {
				t.Fatalf("valid datetime literal rejected: %v", err)
			}
			continue
		}
		if e, ok := err.(*assistantError); !ok || e.code != 6004 || !strings.Contains(e.text, "执行时") {
			t.Fatalf("expected timestamp guidance, got %v", err)
		}
	}
}
