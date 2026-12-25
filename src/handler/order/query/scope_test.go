package query

import (
	"reflect"
	"strings"
	"testing"

	"Yearning-go/src/model"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestQueryListScope(t *testing.T) {
	db, err := gorm.Open(mysql.New(mysql.Config{DSN: "unused:unused@tcp(127.0.0.1:1)/unused", SkipInitializeWithVersion: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	for _, tc := range []struct {
		name, user, where string
		mine, record      bool
		args              []interface{}
	}{
		{name: "own submitted queries", user: "alice", mine: true, where: "username = ?", args: []interface{}{"alice"}},
		{name: "admin own queries stay restricted", user: "admin", mine: true, where: "username = ?", args: []interface{}{"admin"}},
		{name: "assigned administrator own queries stay restricted", user: "alice", mine: true, record: true, where: "username = ?", args: []interface{}{"alice"}},
		{name: "username is exact and bound", user: "a_%'", mine: true, where: "username = ?", args: []interface{}{"a_%'"}},
		{name: "ordinary approval view", user: "alice", where: "username = ?", args: []interface{}{"alice"}},
		{name: "admin approval view", user: "admin", record: true},
		{name: "assigned administrator approval view", user: "alice", record: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stmt := db.Model(&model.CoreQueryOrder{}).Scopes(queryListScope(tc.mine, tc.record, tc.user)).Find(&[]model.CoreQueryOrder{}).Statement
			sql := stmt.SQL.String()
			if tc.where == "" {
				if strings.Contains(sql, "WHERE") {
					t.Fatalf("unexpected filter: %s", sql)
				}
			} else if !strings.Contains(sql, "WHERE "+tc.where) {
				t.Fatalf("missing scope %q: %s", tc.where, sql)
			}
			if !reflect.DeepEqual(stmt.Vars, tc.args) && !(len(stmt.Vars) == 0 && len(tc.args) == 0) {
				t.Fatalf("unexpected bound values: %#v", stmt.Vars)
			}
		})
	}
}
