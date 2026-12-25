package fetch_test

import (
	"Yearning-go/internal/handlertest"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"Yearning-go/src/router"

	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
	"gorm.io/gorm/logger"
)

func TestFetchOrderDetailRollSQLReturnsSQLAndRecoveryPlans(t *testing.T) {
	oldGeneral, oldLogger, oldDB := model.C.General, model.DefaultLogger, model.DB()
	t.Cleanup(func() {
		model.C.General, model.DefaultLogger = oldGeneral, oldLogger
		model.UseDB(oldDB)
	})
	model.C.General.SecretKey = "offline-recovery-regression-secret"
	model.DefaultLogger = yeelogger.DefaultLogger

	const workID = "recovery-order"
	const mongoPlan = `{"kind":"mongodb","steps":[{"command":"restore document"}]}`
	const redisPlan = `{"kind":"redis","steps":[{"command":"restore key"}]}`
	for _, tc := range []struct {
		name string
		rows []model.CoreRollback
	}{
		{"plan only", []model.CoreRollback{{RecoveryPlan: mongoPlan}}},
		{"legacy MySQL SQL", []model.CoreRollback{{SQL: "DELETE FROM items WHERE id=2;"}, {SQL: "UPDATE items SET price=1 WHERE id=1;"}}},
		{"mixed SQL and plans", []model.CoreRollback{{SQL: "DELETE FROM items WHERE id=2;"}, {RecoveryPlan: mongoPlan}, {RecoveryPlan: redisPlan}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := gorm.Open(mysql.New(mysql.Config{Conn: checkNoSQL{t}, SkipInitializeWithVersion: true}), &gorm.Config{
				DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent),
			})
			if err != nil {
				t.Fatal(err)
			}
			var countReads, rollbackReads int
			if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
				callbacks.BuildQuerySQL(tx)
				switch dest := tx.Statement.Dest.(type) {
				case *[]model.CoreMemberRole:
					*dest = []model.CoreMemberRole{{Role: "system_admin"}}
					tx.RowsAffected = 1
				case *model.CoreMember:
					*dest = model.CoreMember{ID: 1, Username: "admin"}
					tx.RowsAffected = 1
				case *model.CoreSqlOrder:
					*dest = model.CoreSqlOrder{WorkId: workID, Username: "admin"}
					tx.RowsAffected = 1
				case *int64:
					countReads++
					if tx.Statement.Table != "core_rollbacks" || !reflect.DeepEqual(tx.Statement.Vars, []any{workID}) {
						t.Errorf("count must use this order's rollback rows: %s %v", tx.Statement.SQL.String(), tx.Statement.Vars)
					}
					*dest = int64(len(tc.rows))
					tx.RowsAffected = 1
				case *[]model.CoreRollback:
					rollbackReads++
					query := tx.Statement.SQL.String()
					wantQuery := "SELECT `sql`, `recovery_plan` FROM `core_rollbacks` WHERE work_id =? ORDER BY id asc"
					if query != wantQuery || !reflect.DeepEqual(tx.Statement.Vars, []any{workID}) {
						t.Errorf("rollback DB contract: got %s %v, want %s [%s]", query, tx.Statement.Vars, wantQuery, workID)
					}
					// Respect the projection so a SQL-only query reproduces the lost plan.
					*dest = make([]model.CoreRollback, len(tc.rows))
					for i, row := range tc.rows {
						if strings.Contains(query, "`sql`") {
							(*dest)[i].SQL = row.SQL
						}
						if strings.Contains(query, "`recovery_plan`") {
							(*dest)[i].RecoveryPlan = row.RecoveryPlan
						}
					}
					tx.RowsAffected = int64(len(tc.rows))
				default:
					t.Fatalf("unexpected GORM query destination %T", dest)
				}
			}); err != nil {
				t.Fatal(err)
			}
			model.UseDB(db)
			token, err := factory.JwtAuth(factory.Token{Username: "admin"})
			if err != nil {
				t.Fatal(err)
			}
			app := yee.New()
			router.MountBusinessAPI(app, handlertest.Claims)
			req := httptest.NewRequest(http.MethodGet, "/api/v2/fetch/roll?work_id="+workID, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			var response struct {
				Code    int `json:"code"`
				Payload struct {
					SQL   []model.CoreRollback `json:"sql"`
					Count int64                `json:"count"`
				} `json:"payload"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Code != 1200 || response.Payload.Count != int64(len(tc.rows)) {
				t.Errorf("rollback response code/count changed: %s", rec.Body.String())
			}
			if !reflect.DeepEqual(response.Payload.SQL, tc.rows) {
				t.Errorf("rollback SQL/recovery_plan lost or reordered: got %+v, want %+v", response.Payload.SQL, tc.rows)
			}
			if countReads != 1 || rollbackReads != 1 {
				t.Errorf("count reads=%d rollback reads=%d, want one each", countReads, rollbackReads)
			}
		})
	}
}
