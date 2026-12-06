package personal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"Yearning-go/src/engine"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/model"
	"engine/api"

	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// The metadata boundary is in memory; the only HTTP server is the local engine double.
type autoTaskStore struct {
	source                                               model.CoreDataSource
	order                                                model.CoreSqlOrder
	task                                                 model.CoreAutoTask
	records                                              []model.CoreSqlRecord
	history                                              []model.CoreWorkflowDetail
	failGuard, failResults, failTaskRead, failSourceRead bool
	guardCommitted                                       atomic.Bool
}

func (*autoTaskStore) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, errors.New("unexpected SQL")
}
func (*autoTaskStore) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, errors.New("unexpected SQL")
}
func (*autoTaskStore) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("unexpected SQL")
}
func (*autoTaskStore) QueryRowContext(context.Context, string, ...any) *sql.Row {
	panic("unexpected SQL")
}
func (s *autoTaskStore) BeginTx(context.Context, *sql.TxOptions) (gorm.ConnPool, error) {
	return &autoTaskTx{s, append([]model.CoreSqlRecord(nil), s.records...), len(s.history), s.order}, nil
}

type autoTaskTx struct {
	*autoTaskStore
	before      []model.CoreSqlRecord
	historyLen  int
	orderBefore model.CoreSqlOrder
}

func (tx *autoTaskTx) Commit() error {
	for _, r := range tx.records {
		if r.AttemptState == "unknown" {
			tx.guardCommitted.Store(true)
		}
	}
	return nil
}
func (tx *autoTaskTx) Rollback() error {
	tx.records = tx.before
	tx.history = tx.history[:tx.historyLen]
	tx.order = tx.orderBefore
	return nil
}

func newAutoTaskStore(t *testing.T, kind int) *autoTaskStore {
	t.Helper()
	s := &autoTaskStore{
		source: model.CoreDataSource{SourceId: "source", DBType: kind, Password: enc.Encrypt(model.C.General.SecretKey, "test-password")},
		order:  model.CoreSqlOrder{ID: 1, WorkId: "auto-order", SourceId: "source", SQL: "command", Type: 1, Status: model.OrderStatusAuditing},
		task:   model.CoreAutoTask{Affectrow: 7},
	}
	switch kind {
	case model.DBTypePostgreSQL:
		s.order.SQL = "UPDATE app.fixture SET value=1 WHERE id=1"
		s.source.Connection = &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: "localhost", Port: 5432, Database: "fixture", SSLMode: "disable"}}
	case model.DBTypeDoris:
		s.order.SQL = "UPDATE fixture SET value=1 WHERE id=1"
		s.source.IP, s.source.Port = "localhost", 9030
		s.source.Username = "fixture"
	case model.DBTypeMongoDB:
		s.order.SQL = `{"insert":"fixture","documents":[{"value":1}]}`
		s.source.Connection = &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: "localhost", Port: 27017, AuthDB: "admin"}}
	case model.DBTypeRedis:
		s.source.Connection = &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "localhost", Port: 6379, Mode: "standalone"}}
	}
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: s, SkipInitializeWithVersion: true}), &gorm.Config{
		DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *model.CoreAutoTask:
			if s.failTaskRead {
				tx.AddError(errors.New("task read unavailable"))
				return
			}
			*dest = s.task
		case *model.CoreDataSource:
			if s.failSourceRead {
				tx.AddError(errors.New("source read unavailable"))
				return
			}
			*dest = s.source
		case *model.CoreSqlOrder:
			*dest = s.order
		case *[]model.CoreSqlRecord:
			*dest = append([]model.CoreSqlRecord(nil), s.records...)
		default:
			tx.AddError(fmt.Errorf("unexpected query %T", dest))
			return
		}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Create().Replace("gorm:create", func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *model.CoreSqlRecord:
			if s.failGuard {
				tx.AddError(errors.New("guard unavailable"))
				return
			}
			dest.ID = uint(len(s.records) + 1)
			s.records = append(s.records, *dest)
		case *[]model.CoreSqlRecord:
			s.records = append(s.records, (*dest)...)
		case *[]model.CoreRollback:
		case *model.CoreWorkflowDetail:
			s.history = append(s.history, *dest)
		default:
			tx.AddError(fmt.Errorf("unexpected create %T", dest))
			return
		}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *model.CoreSqlRecord:
			if s.failResults {
				tx.AddError(errors.New("results unavailable"))
				return
			}
			for i := range s.records {
				if s.records[i].ID == dest.ID {
					s.records[i] = *dest
					tx.RowsAffected = 1
					return
				}
			}
		case *model.CoreSqlOrder:
			s.order.Status, s.order.CurrentStep = dest.Status, dest.CurrentStep
			tx.RowsAffected = 1
		case map[string]interface{}:
			if status, ok := dest["status"].(int); ok {
				if status == model.OrderStatusExecuting && s.order.Status != model.OrderStatusAuditing {
					return
				}
				if status != model.OrderStatusExecuting && s.order.Status != model.OrderStatusExecuting {
					return
				}
				s.order.Status = uint(status)
			}
			if step, ok := dest["current_step"].(int); ok {
				s.order.CurrentStep = step
			}
			tx.RowsAffected = 1
		default:
			tx.AddError(fmt.Errorf("unexpected update %T", dest))
		}
	}); err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB()
	model.UseDB(db)
	t.Cleanup(func() { model.UseDB(oldDB) })
	authorizeAutoTaskFixture(t, s)
	return s
}

func authorizeAutoTaskFixture(t *testing.T, s *autoTaskStore) {
	t.Helper()
	if s.source.DBType != model.DBTypePostgreSQL {
		return
	}
	wire, err := calls.DataSourceToAPI(&s.source)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	auth := api.ExecutionAuthorization{Digest: api.ApprovalDigest(calls.OrderToAPI(&s.order), wire, engine.AuditRoleToAPI(model.GloRole.Load())), ApprovedBy: "independent-reviewer", ApprovedAt: now, ExpiresAt: now.Add(time.Hour), ObjectsHash: "fixture-objects"}
	s.order.ExecutionAuthorization, err = json.Marshal(auth)
	if err != nil {
		t.Fatal(err)
	}
}

type autoTaskExchange struct {
	store *autoTaskStore
	reply *api.ExecReply
}
type autoTaskDispatch struct {
	request api.ExecRequest
	guarded bool
}

var (
	autoTaskEngineURL  string
	activeAutoTask     atomic.Pointer[autoTaskExchange]
	autoTaskDispatches = make(chan autoTaskDispatch, 8)
)

// calls.Client is process-scoped, so the engine double lives for the same lifetime.
func TestMain(m *testing.M) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req api.ExecRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		current := activeAutoTask.Load()
		if current == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		autoTaskDispatches <- autoTaskDispatch{req, current.store.guardCommitted.Load()}
		_ = json.NewEncoder(w).Encode(current.reply)
	}))
	autoTaskEngineURL = srv.URL
	code := m.Run()
	srv.Close()
	os.Exit(code)
}
func TestAutoTaskGuardedExecution(t *testing.T) {
	i18n.MakeBuild(i18n.CN)
	oldGeneral, oldRules, oldLogger := model.C.General, model.GloRole.Load(), model.DefaultLogger
	model.C.General.SecretKey = "offline-auto-task-test"
	model.DefaultLogger = yeelogger.DefaultLogger
	model.GloRole.Store(&engine.AuditRole{MongoRules: engine.MongoRules{}, RedisRules: engine.RedisRules{}})
	t.Cleanup(func() { model.C.General = oldGeneral; model.GloRole.Store(oldRules); model.DefaultLogger = oldLogger })
	model.C.General.RpcAddr = autoTaskEngineURL
	model.C.General.RpcTLSCA, model.C.General.RpcTLSCert, model.C.General.RpcTLSKey = "", "", ""

	for _, kind := range []int{model.DBTypeRedis, model.DBTypePostgreSQL, model.DBTypeMongoDB} {
		for _, outcome := range []string{"success", "nil reply", "guard failure", "result persistence failure", "existing unknown"} {
			t.Run(fmt.Sprintf("kind_%d/%s", kind, outcome), func(t *testing.T) {
				s := newAutoTaskStore(t, kind)
				s.failGuard, s.failResults = outcome == "guard failure", outcome == "result persistence failure"
				if outcome == "existing unknown" {
					s.records = []model.CoreSqlRecord{{ID: 1, WorkId: s.order.WorkId, ExecutionState: "unknown", AttemptState: "unknown"}}
				}
				reply := &api.ExecReply{Ok: true, ExecutionState: "succeeded", Affected: 1, AffectedKnown: true, AffectUnit: "keys",
					Records: []*api.Record{{Sql: "command", Status: "已执行", ExecutionState: "succeeded", Affected: 1, AffectedKnown: true, AffectUnit: "keys"}}}
				if outcome == "nil reply" {
					reply = nil
				}
				activeAutoTask.Store(&autoTaskExchange{s, reply})
				autoTask(&s.order, 3)
				wantDispatch := outcome != "guard failure" && outcome != "existing unknown"
				if !wantDispatch {
					if len(autoTaskDispatches) != 0 {
						<-autoTaskDispatches
						t.Fatal("engine dispatched despite failed guard")
					}
					return
				}
				var got autoTaskDispatch
				select {
				case got = <-autoTaskDispatches:
				default:
					t.Fatal("engine was not called")
				}
				if !got.guarded {
					t.Error("non-MySQL auto task dispatched without a committed unknown guard")
				}
				if got.request.Source.SourceID != s.source.SourceId {
					t.Error("source ID missing from execution request")
				}
				if s.source.Connection != nil {
					if !reflect.DeepEqual(got.request.Source.Connection, s.source.Connection) {
						t.Error("typed connection changed in execution request")
					}
					if err := got.request.Source.Connection.Validate(s.source.Connection.Kind); err != nil {
						t.Errorf("typed connection lost: %v", err)
					}
				}
				if outcome == "success" {
					if len(s.records) != 1 || s.records[0].ExecutionState != "succeeded" || s.records[0].Affected != 1 {
						t.Errorf("execution outcome not persisted: %+v", s.records)
					}
					if s.order.Status != model.OrderStatusFinished || s.order.CurrentStep != 3 || len(s.history) != 1 {
						t.Errorf("successful task not completed once: order=%+v history=%d", s.order, len(s.history))
					}
				} else {
					if len(s.records) != 1 || s.records[0].ExecutionState != "unknown" {
						t.Errorf("uncertain task lost guard: %+v", s.records)
					}
					if s.order.Status == model.OrderStatusFinished {
						t.Error("uncertain task marked finished")
					}
				}
				autoTask(&s.order, 3)
				if len(autoTaskDispatches) != 0 {
					<-autoTaskDispatches
					t.Error("auto task redispatched after execution or uncertainty")
				}
			})
		}
	}
	t.Run("high risk orders cannot use automatic task approval shortcuts", func(t *testing.T) {
		for _, tc := range []struct {
			kind int
			sql  string
		}{
			{0, "DROP TABLE fixture"},
			{model.DBTypePostgreSQL, "TRUNCATE TABLE fixture"},
			{model.DBTypeDoris, "UPDATE fixture SET value=1 WHERE id=1"},
			{model.DBTypeDoris, "ALTER TABLE fixture DROP COLUMN payload"},
			{model.DBTypeMongoDB, `{"drop":"fixture"}`},
			{model.DBTypeRedis, "RENAME fixture target"},
		} {
			t.Run(fmt.Sprint(tc.kind), func(t *testing.T) {
				s := newAutoTaskStore(t, tc.kind)
				s.order.SQL = tc.sql
				activeAutoTask.Store(&autoTaskExchange{s, &api.ExecReply{Ok: true, ExecutionState: "succeeded"}})
				autoTask(&s.order, 3)
				if len(autoTaskDispatches) > 0 {
					<-autoTaskDispatches
					t.Fatal("high risk order reached automatic engine execution")
				}
				if s.order.Status != model.OrderStatusAuditing {
					t.Fatal("high risk order bypassed ordinary approval")
				}
			})
		}
	})
	t.Run("SQL automatic affect limits", func(t *testing.T) {
		for _, kind := range []int{model.DBTypePostgreSQL} {
			for _, limit := range []struct{ task, rule, want uint }{
				{7, 30, 7}, {20, 3, 3}, {0, 9, 9}, {7, 0, 7}, {0, 0, 0},
			} {
				t.Run(fmt.Sprintf("kind_%d/task_%d_rule_%d", kind, limit.task, limit.rule), func(t *testing.T) {
					s := newAutoTaskStore(t, kind)
					s.task.Affectrow = limit.task
					model.GloRole.Store(&engine.AuditRole{MaxAffectRows: limit.rule})
					authorizeAutoTaskFixture(t, s)
					activeAutoTask.Store(&autoTaskExchange{s, &api.ExecReply{Ok: true, ExecutionState: "succeeded"}})
					autoTask(&s.order, 3)
					select {
					case got := <-autoTaskDispatches:
						if got.request.MaxAffectRows != uint32(limit.task) {
							t.Errorf("automatic task limit lost: got %d want %d", got.request.MaxAffectRows, limit.task)
						}
						want := limit.want
						if kind == model.DBTypePostgreSQL {
							want = limit.rule // PostgreSQL keeps the approved rules intact.
						}
						if got.request.RuleSet.MaxAffectRows != uint32(want) {
							t.Errorf("effective SQL limit: got %d want %d", got.request.RuleSet.MaxAffectRows, want)
						}
						if model.GloRole.Load().MaxAffectRows != limit.rule {
							t.Error("automatic limit mutated shared rules")
						}
					default:
						t.Fatal("engine was not called")
					}
				})
			}
		}
	})
	t.Run("metadata read failures reject automatic execution", func(t *testing.T) {
		for _, stage := range []string{"task", "source"} {
			t.Run(stage, func(t *testing.T) {
				s := newAutoTaskStore(t, model.DBTypeRedis)
				s.failTaskRead, s.failSourceRead = stage == "task", stage == "source"
				activeAutoTask.Store(&autoTaskExchange{s, &api.ExecReply{Ok: true}})
				autoTask(&s.order, 3)
				if len(autoTaskDispatches) != 0 {
					<-autoTaskDispatches
					t.Fatal("dispatched after metadata read failure")
				}
				if s.order.Status == model.OrderStatusFinished {
					t.Fatal("metadata read failure marked finished")
				}
			})
		}
	})
	t.Run("Mongo and Redis keep namespace limits and allow empty passwords", func(t *testing.T) {
		for _, kind := range []int{model.DBTypeMongoDB, model.DBTypeRedis} {
			t.Run(fmt.Sprintf("kind_%d", kind), func(t *testing.T) {
				s := newAutoTaskStore(t, kind)
				s.source.Password = ""
				model.GloRole.Store(&engine.AuditRole{MaxAffectRows: 30, MongoRules: engine.MongoRules{MongoMaxAffectRows: 4}, RedisRules: engine.RedisRules{}})
				activeAutoTask.Store(&autoTaskExchange{s, &api.ExecReply{Ok: true, ExecutionState: "succeeded"}})
				autoTask(&s.order, 3)
				select {
				case got := <-autoTaskDispatches:
					if !got.guarded || got.request.Source.Password != "" {
						t.Error("passwordless execution lost unified guard or empty password")
					}
					if got.request.MaxAffectRows != 7 || got.request.RuleSet.MongoMaxAffectRows != 4 || got.request.RuleSet.MaxAffectRows != 30 {
						t.Error("automatic limit changed engine namespace rules")
					}
				default:
					t.Fatal("passwordless engine was not called")
				}
			})
		}
	})

	t.Run("MySQL automatic task compatibility", func(t *testing.T) {
		s := newAutoTaskStore(t, 0)
		activeAutoTask.Store(&autoTaskExchange{s, &api.ExecReply{Ok: true}})
		autoTask(&s.order, 3)
		select {
		case got := <-autoTaskDispatches:
			if got.request.MaxAffectRows != 7 || got.request.Source.SourceID != s.source.SourceId {
				t.Error("MySQL automatic request changed limit or lost source ID")
			}
			if got.guarded || len(s.records) != 0 {
				t.Error("MySQL unexpectedly uses non-MySQL guard")
			}
			if s.order.Status != model.OrderStatusFinished || len(s.history) != 1 {
				t.Error("MySQL completion behavior changed")
			}
		default:
			t.Fatal("MySQL engine was not called")
		}
	})
}
