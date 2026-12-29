package handler

import (
	"database/sql"
	"strings"
	"testing"

	"Yearning-go/src/lib/permission"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestWorkPreviewScope(t *testing.T) {
	for _, role := range []string{permission.Tester, permission.Developer, permission.Auditor, permission.Approver, permission.SystemAdmin} {
		t.Run(role, func(t *testing.T) {
			db, err := gorm.Open(mysql.New(mysql.Config{Conn: new(sql.DB), SkipInitializeWithVersion: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
			if err != nil {
				t.Fatal(err)
			}
			var statements []string
			if err := db.Callback().Query().After("gorm:query").Register("test:dashboard", func(tx *gorm.DB) {
				statements = append(statements, tx.Dialector.Explain(tx.Statement.SQL.String(), tx.Statement.Vars...))
			}); err != nil {
				t.Fatal(err)
			}
			b := bannerCount{Roles: []string{role}}
			if err := b.loadWork(db, "ann_1", "2026-12-01"); err != nil {
				t.Fatal(err)
			}
			expected := 4
			if role == permission.Approver || role == permission.SystemAdmin {
				expected = 6
			}
			if len(statements) != expected {
				t.Fatalf("wrong role scope: %v", statements)
			}
			for i, q := range statements {
				if !strings.Contains(q, "date >= '2026-12-01'") || strings.Contains(q, " LIKE ") {
					t.Fatal(q)
				}
				if i < 4 && !strings.Contains(q, "BINARY username = 'ann_1'") {
					t.Fatal(q)
				}
				if i >= 4 && !strings.Contains(q, "status = 2 AND BINARY username <> 'ann_1' AND FIND_IN_SET(BINARY 'ann_1', BINARY assigned) > 0") {
					t.Fatal(q)
				}
				if i%2 == 1 && (!strings.Contains(q, "ORDER BY date DESC, id DESC LIMIT 5") || !strings.HasPrefix(q, "SELECT work_id, date, status,") || strings.Contains(q, "`sql`") || strings.Contains(q, "SELECT *")) {
					t.Fatal(q)
				}
			}
		})
	}
}
