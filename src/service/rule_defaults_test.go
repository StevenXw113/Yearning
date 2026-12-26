package service

import (
	"encoding/json"
	"strings"
	"testing"

	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"engine/api"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestDialectDefaults(t *testing.T) {
	for _, e := range api.Engines() {
		t.Run(e.Kind, func(t *testing.T) {
			row, err := newRuleDefault(e)
			if err != nil {
				t.Fatal(err)
			}
			if row.DefaultKey == nil || *row.DefaultKey != e.Kind || row.Dialect != e.Kind || row.Scope != "data_source" || row.Version != 1 {
				t.Fatal("invalid default", row)
			}
			def, role, err := dbengine.ResolveDefinition(e.DBType, row)
			if err != nil || def == nil || role == nil {
				t.Fatalf("cannot use default: %v", err)
			}
			wire, _ := json.Marshal(row)
			if strings.Contains(string(wire), `"audit_role"`) {
				t.Fatal("published runtime state")
			}
			if role.AllowPut || role.AllowDropTable {
				t.Fatal("granted a mutation")
			}
			if e.Kind == "hbase" && role.MaxScanRows != 100 {
				t.Fatal("missing HBase baseline")
			}
			if (e.Kind == "mysql" || e.Kind == "doris") && role.MaxAffectRows != 1000 {
				t.Fatal("lost DML baseline")
			}
		})
	}
}
func TestSeedDoesNotResetPolicies(t *testing.T) {
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: &archiveSQLStore{}, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	var rows []model.CoreRules
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) { *tx.Statement.Dest.(*[]model.CoreRules) = rows; tx.RowsAffected = int64(len(rows)) }); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Create().Replace("gorm:create", func(tx *gorm.DB) { rows = append(rows, *tx.Statement.Dest.(*model.CoreRules)); tx.RowsAffected = 1 }); err != nil {
		t.Fatal(err)
	}
	if err := seedRuleDefaults(db); err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(api.Engines()) {
		t.Fatal("missing defaults")
	}
	rows[0].Version = 17
	if err := seedRuleDefaults(db); err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(api.Engines()) || rows[0].Version != 17 {
		t.Fatal("overwrote edited rules or duplicated defaults")
	}
}
