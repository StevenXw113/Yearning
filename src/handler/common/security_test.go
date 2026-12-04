package common

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"Yearning-go/src/model"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestListOrderCannotBeBoundFromClientJSON(t *testing.T) {
	var page PageList[[]model.CoreAccount]
	if err := json.Unmarshal([]byte(`{"Order":"(SELECT SLEEP(10))","current":1,"pageSize":15}`), &page); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "SLEEP") {
		t.Fatalf("client SQL order was retained: %s", encoded)
	}
}

func TestApprovalListMatchesExactAssignedUser(t *testing.T) {
	db, err := gorm.Open(mysql.New(mysql.Config{DSN: "unused:unused@tcp(127.0.0.1:1)/unused", SkipInitializeWithVersion: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	t.Cleanup(func() { _ = pool.Close() })
	for _, user := range []string{"dev1", "a_%'"} {
		stmt := db.Model(&model.CoreQueryOrder{}).Scopes(AccordingQueryToAssigned(false, user)).Find(&[]model.CoreQueryOrder{}).Statement
		if !strings.Contains(stmt.SQL.String(), "`assigned` = ?") || !reflect.DeepEqual(stmt.Vars, []any{user}) {
			t.Fatalf("authorization must match exact user: %s %#v", stmt.SQL.String(), stmt.Vars)
		}
	}
}
