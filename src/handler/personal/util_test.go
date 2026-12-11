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
		task:   model.CoreAutoTask{Affectrow: 7, Status: 1},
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
		case *model.CoreGlobalConfiguration:
			dest.ID = 1
		case *[]model.CoreSqlOrder:
			*dest = nil
			if s.order.QueueState == "queued" {
				*dest = []model.CoreSqlOrder{s.order}
			}
		case *int64:
			*dest = 0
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
			if _, queued := dest["queue_state"]; queued {
				for key, value := range dest {
					if field := tx.Statement.Schema.LookUpField(key); field != nil {
						_ = field.Set(context.Background(), reflect.ValueOf(&s.order), value)
					}
				}
				tx.RowsAffected = 1
				return
			}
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
		if r.URL.Path == "/v1/check" {
			serveSubmissionCheck(w, r)
			return
		}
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
func TestAutoTaskQueuesDurableIntent(t *testing.T) {
	i18n.MakeBuild(i18n.CN)
	oldGeneral, oldRules, oldLogger := model.C.General, model.GloRole.Load(), model.DefaultLogger
	model.C.General.SecretKey = "offline-auto-task-test"
	model.DefaultLogger = yeelogger.DefaultLogger
	model.GloRole.Store(&engine.AuditRole{})
	t.Cleanup(func() { model.C.General = oldGeneral; model.GloRole.Store(oldRules); model.DefaultLogger = oldLogger })
	for _, kind := range []int{0, 1, 2, 3} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			s := newAutoTaskStore(t, kind)
			if err := queueAutoTask(model.DB(), &s.order, 3); err != nil {
				t.Fatal(err)
			}
			if s.order.QueueState != "queued" || s.order.Status != model.OrderStatusWaiting || s.order.QueueLimit != 7 || s.order.QueueStep != 3 || len(s.history) != 1 || len(s.records) != 0 {
				t.Fatalf("automatic intent not persisted atomically: state=%s status=%d history=%d", s.order.QueueState, s.order.Status, len(s.history))
			}
			if err := queueAutoTask(model.DB(), &s.order, 3); err == nil {
				t.Fatal("duplicate automatic intent accepted")
			}
			if len(s.history) != 1 || len(autoTaskDispatches) != 0 {
				t.Fatal("submission dispatched or duplicated an automatic intent")
			}
		})
	}
	for _, tc := range []struct {
		kind int
		sql  string
	}{
		{0, "DROP TABLE fixture"}, {1, "TRUNCATE TABLE fixture"}, {4, "UPDATE fixture SET value=1 WHERE id=1"}, {2, `{"drop":"fixture"}`}, {3, "RENAME fixture target"},
	} {
		t.Run("high-risk/"+fmt.Sprint(tc.kind), func(t *testing.T) {
			s := newAutoTaskStore(t, tc.kind)
			s.order.SQL = tc.sql
			_ = queueAutoTask(model.DB(), &s.order, 3)
			if s.order.QueueState != "" || s.order.Status != model.OrderStatusAuditing {
				t.Fatal("high risk task bypassed approval")
			}
		})
	}
	t.Run("existing unknown", func(t *testing.T) {
		s := newAutoTaskStore(t, 3)
		s.records = []model.CoreSqlRecord{{ExecutionState: "unknown", AttemptState: "unknown"}}
		if err := queueAutoTask(model.DB(), &s.order, 3); err == nil {
			t.Fatal("unknown automatic intent accepted")
		}
		if s.order.QueueState != "" || len(s.history) != 0 {
			t.Fatal("uncertain task was queued again")
		}
	})
	t.Run("disabled configuration", func(t *testing.T) {
		s := newAutoTaskStore(t, 3)
		s.task.Status = 0
		if err := queueAutoTask(model.DB(), &s.order, 3); err != nil {
			t.Fatal(err)
		}
		if s.order.QueueState != "" {
			t.Fatal("disabled automatic task bypassed approval")
		}
	})
}
