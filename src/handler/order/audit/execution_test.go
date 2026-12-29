package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"engine/api"
	"engine/ruleset"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"Yearning-go/src/engine"
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"

	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// Unit fixtures invoke the executor directly; production code must go through the queue.
func ExecuteWorkOrder(order *model.CoreSqlOrder, actor string) (bool, error) {
	return executeWorkOrderContext(context.Background(), order, actor, 0)
}

// A GORM boundary double: no SQL driver, network or database writes are used.
// Transactions snapshot the durable rows so a failed result write retains the guard.
type executionStore struct {
	fixtureRead                                                     func(*gorm.DB) bool
	rule                                                            model.CoreRules
	mu                                                              sync.Mutex
	source                                                          model.CoreDataSource
	order                                                           model.CoreSqlOrder
	snapshotOrder                                                   model.CoreSqlOrder
	records                                                         []model.CoreSqlRecord
	rollbacks                                                       []model.CoreRollback
	snapshotRecords                                                 []model.CoreSqlRecord
	snapshotRollbacks                                               []model.CoreRollback
	nextID                                                          uint
	failGuard, failResults, failHistory, failRead, failRecordInsert bool
	missingSummary                                                  bool
}

func (*executionStore) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, errors.New("unexpected SQL")
}
func (*executionStore) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, errors.New("unexpected SQL")
}
func (*executionStore) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("unexpected SQL")
}
func (*executionStore) QueryRowContext(context.Context, string, ...any) *sql.Row {
	panic("unexpected SQL")
}
func (s *executionStore) BeginTx(context.Context, *sql.TxOptions) (gorm.ConnPool, error) {
	s.mu.Lock()
	s.snapshotOrder = s.order
	s.snapshotRecords = append([]model.CoreSqlRecord(nil), s.records...)
	s.snapshotRollbacks = append([]model.CoreRollback(nil), s.rollbacks...)
	return &executionTx{executionStore: s}, nil
}

type executionTx struct {
	*executionStore
	finished sync.Once
}

func (s *executionTx) Commit() error { s.finished.Do(s.mu.Unlock); return nil }
func (s *executionTx) Rollback() error {
	s.finished.Do(func() {
		s.order = s.snapshotOrder
		s.records = s.snapshotRecords
		s.rollbacks = s.snapshotRollbacks
		s.mu.Unlock()
	})
	return nil
}

func executionPolicy(t *testing.T, dialect string, role *api.AuditRole) model.CoreRules {
	t.Helper()
	def, err := ruleset.FromRole(ruleset.Dialect(dialect), role)
	if err != nil {
		t.Fatal(err)
	}
	data, err := jsonv2.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	return model.CoreRules{Desc: "execution " + dialect, DefaultKey: &dialect, Version: 1, Scope: "data_source", Dialect: dialect, Definition: data}
}

func executionHarness(t *testing.T, kind int, rpc workOrderExecutor) *executionStore {
	t.Helper()
	i18n.MakeBuild(i18n.CN)
	oldLogger := model.DefaultLogger
	model.DefaultLogger = yeelogger.DefaultLogger
	t.Cleanup(func() { model.DefaultLogger = oldLogger })
	desc, _ := api.EngineByDBType(kind)
	s := &executionStore{
		rule:   executionPolicy(t, desc.Kind, &api.AuditRole{}),
		source: model.CoreDataSource{SourceId: "source", DBType: kind},
		order:  model.CoreSqlOrder{ID: 1, WorkId: "order", SourceId: "source", Status: model.OrderStatusWaiting, Type: 1, SQL: "command one; command two;"},
	}
	switch kind {
	case model.DBTypeHBase:
		s.source.ID, s.source.RuleId, s.source.EnvironmentTag = 1, 1, "test"
		s.source.Connection = &api.ConnectionConfig{Kind: "hbase", HBase: &api.HBaseConnectionConfig{Access: "dml", Address: "127.0.0.1", Port: 9090, Namespace: "demo", ProbeTable: "events", Transport: "buffered", Protocol: "binary", AuthMode: "simple"}}
		s.order.Status, s.order.Delay, s.order.Username = model.OrderStatusExecuting, "none", "developer"
		s.order.TestExempt, s.order.SourceRevision = true, model.SourceRevision(&s.source)
		s.order.SQL = `{"op":"put","table":"events","family":"cf","row":{"encoding":"utf8","value":"row"},"qualifier":{"encoding":"hex","value":"71"},"timestamp":123,"value":{"encoding":"base64","value":"AP8="}}`
		s.rule = executionPolicy(t, "hbase", &api.AuditRole{HBaseRules: api.HBaseRules{AllowPut: true, AllowedTables: "events", AllowedFamilies: "cf"}})
		s.rule.ID, s.rule.DefaultKey = 1, nil
	case model.DBTypePostgreSQL:
		s.order.SQL = "UPDATE app.fixture SET value=1 WHERE id=1"
		s.source.Connection = &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: "localhost", Port: 5432, Database: "fixture", SSLMode: "disable"}}
	case model.DBTypeDoris:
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
	err = db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		if s.failRead {
			tx.AddError(errors.New("read unavailable"))
			return
		}
		if s.fixtureRead != nil && s.fixtureRead(tx) {
			tx.RowsAffected = 1
			return
		}
		switch dest := tx.Statement.Dest.(type) {
		case *model.CoreRules:
			*dest = s.rule
		case *model.CoreGlobalConfiguration:
			dest.ID = 1
		case *[]model.CoreSqlOrder:
			*dest = nil
			if s.order.QueueState == "queued" || s.order.QueueState == "claimed" || s.order.QueueState == "running" {
				*dest = []model.CoreSqlOrder{s.order}
			}
		case *int64:
			*dest = 0
			if _, ok := tx.Statement.Model.(*model.CoreSqlRecord); ok {
				for _, r := range s.records {
					if r.ExecutionState == "unknown" || r.AttemptState == "unknown" {
						*dest++
					}
				}
			}
		case *model.CoreDataSource:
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
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.Callback().Create().Replace("gorm:create", func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *model.CoreSqlRecord:
			if s.failGuard {
				tx.AddError(errors.New("guard unavailable"))
				return
			}
			s.nextID++
			dest.ID = s.nextID
			s.records = append(s.records, *dest)
		case *[]model.CoreSqlRecord:
			if s.failResults || s.failRecordInsert {
				tx.AddError(errors.New("results unavailable"))
				return
			}
			for _, r := range *dest {
				s.nextID++
				r.ID = s.nextID
				s.records = append(s.records, r)
			}
		case *[]model.CoreRollback:
			if s.failResults {
				tx.AddError(errors.New("recovery unavailable"))
				return
			}
			s.rollbacks = append(s.rollbacks, (*dest)...)
		case *model.CoreWorkflowDetail:
			if s.failHistory {
				tx.AddError(errors.New("history unavailable"))
				return
			}
		default:
			tx.AddError(fmt.Errorf("unexpected create %T", dest))
			return
		}
		tx.RowsAffected = 1
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
		if r, ok := tx.Statement.Dest.(*model.CoreSqlRecord); ok {
			if s.missingSummary {
				return
			}
			if s.failResults {
				tx.AddError(errors.New("results unavailable"))
				return
			}
			for i := range s.records {
				if s.records[i].ID == r.ID {
					s.records[i] = *r
					tx.RowsAffected = 1
					return
				}
			}
			return
		}
		if values, ok := tx.Statement.Dest.(map[string]interface{}); ok {
			for key, value := range values {
				if field := tx.Statement.Schema.LookUpField(key); field != nil {
					_ = field.Set(context.Background(), reflect.ValueOf(&s.order), value)
				}
			}
			if status, ok := values["status"].(int); ok {
				s.order.Status = uint(status)
			}
			tx.RowsAffected = 1
			return
		}
		tx.AddError(fmt.Errorf("unexpected update %T", tx.Statement.Dest))
	})
	if err != nil {
		t.Fatal(err)
	}
	oldDB, oldClient := workOrderDB, workOrderClient
	oldPermission := workOrderPermission
	workOrderPermission = func(string, string) bool { return true }
	workOrderDB = func() *gorm.DB { return db }
	workOrderClient = func() (workOrderExecutor, error) { return rpc, nil }
	t.Cleanup(func() { workOrderDB, workOrderClient = oldDB, oldClient; workOrderPermission = oldPermission })
	authorizeExecutionFixture(t, s)
	return s
}

func authorizeExecutionFixture(t *testing.T, s *executionStore) {
	t.Helper()
	if s.source.DBType != model.DBTypePostgreSQL && s.source.DBType != model.DBTypeHBase {
		return
	}
	wire, err := calls.DataSourceToAPI(&s.source)
	if err != nil {
		t.Fatal(err)
	}
	_, role, err := factory.LoadDataSourceRuleSet(workOrderDB(), &s.source)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	auth := api.ExecutionAuthorization{Digest: api.ApprovalDigest(calls.OrderToAPI(&s.order), wire, engine.AuditRoleToAPI(withTxMode(role, s.order.TxMode))), ApprovedBy: "independent-reviewer", ApprovedAt: now, ExpiresAt: now.Add(time.Hour), ObjectsHash: "fixture-objects"}
	s.order.ExecutionAuthorization, err = json.Marshal(auth)
	if err != nil {
		t.Fatal(err)
	}
}

type executionRPC func(context.Context, *api.ExecRequest) (*api.ExecReply, error)

func (f executionRPC) Exec(ctx context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
	return f(ctx, req)
}

func TestExecuteWorkOrderUnknownPreventsRedispatch(t *testing.T) {
	for _, tt := range []struct {
		name  string
		reply *api.ExecReply
		err   error
	}{
		{name: "transport failure", err: errors.New("connection lost")},
		{name: "nil reply without error"},
		{name: "reply and transport failure", reply: &api.ExecReply{Ok: true, Records: []*api.Record{{Sql: "command one", Status: "已执行"}}}, err: errors.New("connection lost")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			var store *executionStore
			store = executionHarness(t, model.DBTypeMongoDB, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
				calls++
				if len(store.records) != 1 || store.records[0].ExecutionState != "unknown" {
					t.Fatal("dispatch without durable unknown marker")
				}
				return tt.reply, tt.err
			}))
			for attempt := 0; attempt < 2; attempt++ {
				if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil {
					t.Fatal("uncertain execution reported success")
				}
			}
			if calls != 1 {
				t.Fatalf("unsafe redispatch: %d RPCs", calls)
			}
			for _, record := range store.records {
				if record.ExecutionState != "unknown" || record.AffectedKnown {
					t.Fatalf("uncertain result became certain: %+v", record)
				}
			}
		})
	}
}

func TestExecuteWorkOrderResponseLossAllEngines(t *testing.T) {
	for _, kind := range []int{0, model.DBTypePostgreSQL, model.DBTypeMongoDB, model.DBTypeRedis, model.DBTypeDoris} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			dispatches := 0
			store := executionHarness(t, kind, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
				dispatches++
				return nil, errors.New("response lost after real engine dispatch")
			}))
			for range 2 {
				if _, err := ExecuteWorkOrder(&store.order, "fault_test"); err == nil {
					t.Fatal("lost response reported success")
				}
			}
			if dispatches != 1 {
				t.Fatalf("lost response allowed duplicate execution: dispatches=%d", dispatches)
			}
			if len(store.records) != 1 || store.records[0].ExecutionState != "unknown" || store.records[0].AttemptState != "unknown" {
				t.Fatal("lost response did not retain durable unknown guard")
			}
		})
	}
}

func TestExecuteWorkOrderResultPersistenceFailureBlocksRetry(t *testing.T) {
	calls := 0
	store := executionHarness(t, model.DBTypeRedis, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
		calls++
		return &api.ExecReply{ExecutionState: "not_started", AffectedKnown: true,
			Records: []*api.Record{
				{Sql: "command one", ExecutionState: "not_started", AffectedKnown: true},
				{Sql: "command two", ExecutionState: "not_started", AffectedKnown: true},
			}}, nil
	}))
	store.failRecordInsert = true
	if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil || !strings.Contains(err.Error(), "落库失败") {
		t.Fatalf("lost results must return a persistence error: %v", err)
	}
	store.failRecordInsert = false
	if len(store.records) != 1 || store.records[0].ExecutionState != "unknown" || store.records[0].AttemptState != "unknown" || store.records[0].SQL != store.order.SQL {
		t.Fatalf("guard was lost on rollback: %+v", store.records)
	}
	if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil || calls != 1 {
		t.Fatalf("persistence failure allowed redispatch: calls=%d err=%v", calls, err)
	}
}

func TestRetryAndSkipEvidencePolicy(t *testing.T) {
	for _, action := range []struct {
		name string
		run  func(*Confirm, string) common.Resp
	}{{"retry", RetryOrder}, {"skip", SkipAndContinue}} {
		for _, state := range []string{"missing", "", "unknown", "partial", "failed", "succeeded", "not_started"} {
			t.Run(action.name+"/"+state, func(t *testing.T) {
				calls := 0
				store := executionHarness(t, model.DBTypeMongoDB, executionRPC(func(_ context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
					calls++
					if req.Order.Sql != `{"insert":"fixture","documents":[{"value":1}]}` {
						t.Fatalf("non-MySQL command was sliced: %q", req.Order.Sql)
					}
					return nil, errors.New("connection lost")
				}))
				store.order.Status = model.OrderStatusFailed
				if state != "missing" {
					store.records = []model.CoreSqlRecord{{ID: 1, SQL: "command one", ExecutionState: state}}
					store.nextID = 1
				}
				response := action.run(&Confirm{WorkId: store.order.WorkId}, "tester")
				if store.order.QueueState == "queued" {
					orders.RunOne(context.Background(), store.order.ID, dispatchOrder)
				}
				want := 0
				if state == "not_started" {
					want = 1
				}
				if calls != want {
					t.Fatalf("RPC calls = %d, want %d; response = %+v", calls, want, response)
				}
			})
		}
	}
}

func TestExecuteWorkOrderGuardsAllAutomaticEntrypoints(t *testing.T) {
	for _, state := range []string{"", "unknown", "partial", "failed", "succeeded"} {
		t.Run(state, func(t *testing.T) {
			calls := 0
			store := executionHarness(t, model.DBTypeRedis, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) { calls++; return nil, nil }))
			store.records = []model.CoreSqlRecord{{ExecutionState: state}}
			if _, err := ExecuteWorkOrder(&store.order, "AutoTask Robot"); err == nil || calls != 0 {
				t.Fatalf("unsafe automatic dispatch: calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestExecuteWorkOrderPersistsExecutionMetadata(t *testing.T) {
	for _, tt := range []struct {
		state    string
		affected uint64
		known    bool
		ok       bool
	}{
		{"succeeded", 1<<40 + 7, true, true},
		{"succeeded", 0, true, true},
		{"partial", 17, true, false},
		{"failed", 0, false, false},
		{"not_started", 0, true, false},
		{"unknown", 0, false, false},
	} {
		t.Run(fmt.Sprintf("%s/%d", tt.state, tt.affected), func(t *testing.T) {
			store := executionHarness(t, model.DBTypeRedis, executionRPC(func(_ context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
				return &api.ExecReply{
					Ok: tt.ok, ExecutionState: tt.state, Affected: tt.affected, AffectedKnown: tt.known, AffectUnit: "keys",
					RecoveryPlan: "manual recovery plan",
					Records: []*api.Record{{Sql: "command one", Status: "legacy status", AffectRows: 9,
						ExecutionState: tt.state, Affected: tt.affected, AffectedKnown: tt.known, AffectUnit: "keys"}},
				}, nil
			}))
			_, err := ExecuteWorkOrder(&store.order, "tester")
			if (err == nil) != tt.ok {
				t.Fatalf("error=%v ok=%v", err, tt.ok)
			}
			if len(store.records) != 1 {
				t.Fatalf("guard must become the sole command record: %+v", store.records)
			}
			for _, r := range store.records {
				if r.ExecutionState != tt.state || r.Affected != tt.affected || r.AffectedKnown != tt.known || r.AffectUnit != "keys" {
					t.Fatalf("metadata lost: %+v", r)
				}
			}
			command := store.records[0]
			if command.State != "legacy status" || command.Affectrow != 9 {
				t.Fatalf("legacy fields changed: %+v", command)
			}
			if len(store.rollbacks) != 1 || store.rollbacks[0].RecoveryPlan != "manual recovery plan" || store.rollbacks[0].SQL != "" {
				t.Fatalf("recovery plan not stored separately: %+v", store.rollbacks)
			}
		})
	}
}

func TestExecuteWorkOrderTransportFailureRetainsRecoveryPlan(t *testing.T) {
	store := executionHarness(t, model.DBTypeMongoDB, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
		return &api.ExecReply{ExecutionState: "not_started", AffectedKnown: true, RecoveryPlan: "manual recovery plan",
			Records: []*api.Record{{ExecutionState: "not_started", AffectedKnown: true}}}, errors.New("connection lost")
	}))
	if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil {
		t.Fatal("transport error ignored")
	}
	for _, r := range store.records {
		if r.ExecutionState != "unknown" || r.AffectedKnown {
			t.Fatalf("transport error trusted metadata: %+v", r)
		}
	}
	if len(store.rollbacks) != 1 || store.rollbacks[0].RecoveryPlan != "manual recovery plan" {
		t.Fatalf("recovery plan dropped: %+v", store.rollbacks)
	}
}

func TestMySQLLegacyEvidenceCannotReplay(t *testing.T) {
	for _, action := range []struct {
		name string
		run  func(*Confirm, string) common.Resp
	}{{"retry", RetryOrder}, {"skip", SkipAndContinue}} {
		t.Run(action.name, func(t *testing.T) {
			dispatches := 0
			store := executionHarness(t, 0, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) { dispatches++; return nil, nil }))
			store.order.Status = model.OrderStatusFailed
			store.records = []model.CoreSqlRecord{{ID: 1, SQL: "command one", State: "已执行"}}
			action.run(&Confirm{WorkId: store.order.WorkId}, "tester")
			if dispatches != 0 {
				t.Fatal("legacy SQL text evidence allowed replay")
			}
		})
	}
}

func TestExecuteWorkOrderStorageFailures(t *testing.T) {
	for _, tt := range []struct {
		name      string
		configure func(*executionStore)
		wantCalls int
	}{
		{"read", func(s *executionStore) { s.failRead = true }, 0},
		{"guard", func(s *executionStore) { s.failGuard = true }, 0},
		{"history", func(s *executionStore) { s.failHistory = true }, 1},
		{"missing summary", func(s *executionStore) { s.missingSummary = true }, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			store := executionHarness(t, model.DBTypeRedis, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
				calls++
				return &api.ExecReply{Ok: true, ExecutionState: "succeeded", AffectedKnown: true}, nil
			}))
			tt.configure(store)
			if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil {
				t.Fatal("storage error ignored")
			}
			if calls != tt.wantCalls {
				t.Fatalf("RPC calls = %d, want %d", calls, tt.wantCalls)
			}
			if calls > 0 {
				store.failHistory = false
				if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil || calls != 1 {
					t.Fatalf("history failure allowed redispatch: calls=%d err=%v", calls, err)
				}
			}
		})
	}
}

func TestExecuteWorkOrderMissingEvidenceOnFailedOrder(t *testing.T) {
	calls := 0
	store := executionHarness(t, model.DBTypePostgreSQL, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) { calls++; return nil, nil }))
	store.order.Status = model.OrderStatusFailed
	if _, err := ExecuteWorkOrder(&store.order, "automatic retry"); err == nil || calls != 0 {
		t.Fatalf("missing evidence allowed automatic retry: calls=%d err=%v", calls, err)
	}
}

func TestExecuteWorkOrderMySQLPersistenceFailureReturnsError(t *testing.T) {
	store := executionHarness(t, 0, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
		return &api.ExecReply{Ok: true, Records: []*api.Record{{Sql: "command one", Status: "已执行"}}}, nil
	}))
	store.failResults = true
	if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil || !strings.Contains(err.Error(), "落库失败") {
		t.Fatalf("persistence failure ignored: %v", err)
	}
}

// Replies that omit execution states must remain uncertain even for SQL engines.
// Ok=true and 已执行 cannot replace explicit execution-state evidence.
func TestExecuteWorkOrderLegacySQLReplyIsUnknown(t *testing.T) {
	for _, kind := range []struct {
		name  string
		value int
	}{{"postgres", model.DBTypePostgreSQL}, {"doris", model.DBTypeDoris}} {
		t.Run(kind.name, func(t *testing.T) {
			calls := 0
			store := executionHarness(t, kind.value, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
				calls++
				return &api.ExecReply{Ok: true, Records: []*api.Record{{Sql: "command one", Status: "已执行", AffectRows: 8}}}, nil
			}))
			if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil {
				t.Fatal("missing execution state was reported as confirmed success")
			}
			if len(store.records) != 1 {
				t.Fatalf("guard must become the sole command record: %+v", store.records)
			}
			for _, record := range store.records {
				if record.ExecutionState != "unknown" || record.AffectedKnown {
					t.Fatalf("legacy reply was treated as new execution evidence: %+v", record)
				}
			}
			if store.records[0].State != "已执行" || store.records[0].Affectrow != 8 {
				t.Fatalf("legacy result lost: %+v", store.records[0])
			}
			if _, err := ExecuteWorkOrder(&store.order, "AutoTask Robot"); err == nil {
				t.Fatal("automatic dispatch accepted unknown execution")
			}
			store.order.Status = model.OrderStatusFailed
			for _, action := range []func(*Confirm, string) common.Resp{RetryOrder, SkipAndContinue} {
				if response := action(&Confirm{WorkId: store.order.WorkId}, "tester"); response.Code != 5555 {
					t.Fatalf("manual continuation accepted unknown execution: %+v", response)
				}
			}
			if calls != 1 {
				t.Fatalf("legacy execution was redispatched: %d RPCs", calls)
			}
		})
	}
}

func TestExecuteWorkOrderReusesGuardAsFirstRecord(t *testing.T) {
	for _, kind := range []int{0, model.DBTypeMongoDB, model.DBTypeRedis, model.DBTypePostgreSQL, model.DBTypeDoris} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			var store *executionStore
			var guardID uint
			store = executionHarness(t, kind, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
				if len(store.records) != 1 || store.records[0].ExecutionState != "unknown" {
					t.Fatalf("missing committed dispatch guard: %+v", store.records)
				}
				guardID = store.records[0].ID
				return &api.ExecReply{Ok: true, ExecutionState: "succeeded", Affected: 5, AffectedKnown: true, AffectUnit: "row",
					Records: []*api.Record{
						{Sql: "command one", Status: "已执行", AffectRows: 2, ExecutionState: "succeeded", Affected: 2, AffectedKnown: true, AffectUnit: "row"},
						{Sql: "command two", Status: "已执行", AffectRows: 3, ExecutionState: "succeeded", Affected: 3, AffectedKnown: true, AffectUnit: "row"},
					}}, nil
			}))
			if _, err := ExecuteWorkOrder(&store.order, "tester"); err != nil {
				t.Fatal(err)
			}
			if len(store.records) != 2 {
				t.Fatalf("summary duplicates execution details: %+v", store.records)
			}
			if store.records[0].ID != guardID || store.records[0].SQL != "command one" || store.records[1].SQL != "command two" {
				t.Fatalf("dispatch guard was not reused as the first command: %+v", store.records)
			}
			if store.records[0].Affected != 2 || store.records[1].Affected != 3 || store.records[0].Affectrow != 2 || store.records[1].Affectrow != 3 {
				t.Fatalf("summary counts leaked into execution details: %+v", store.records)
			}
			if store.records[0].AttemptState != "succeeded" || store.records[1].AttemptState != "" {
				t.Fatalf("attempt evidence was not kept on the reused guard: %+v", store.records)
			}
			payload, err := json.Marshal(store.records)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(payload), "attempt_state") || strings.Contains(string(payload), "AttemptState") {
				t.Fatalf("internal attempt evidence leaked into display JSON: %s", payload)
			}
		})
	}
}

func TestExecuteWorkOrderPreservesAttemptRetryEvidence(t *testing.T) {
	for _, state := range []string{"", "unknown", "partial", "failed", "succeeded", "not_started"} {
		for _, entry := range []string{"automatic", "retry", "skip"} {
			t.Run(state+"/"+entry, func(t *testing.T) {
				calls := 0
				store := executionHarness(t, model.DBTypeRedis, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
					calls++
					if calls > 1 {
						return nil, errors.New("second dispatch failed")
					}
					return &api.ExecReply{Ok: state == "succeeded", ExecutionState: state,
						Records: []*api.Record{{Sql: "command one", ExecutionState: "not_started", AffectedKnown: true}}}, nil
				}))
				_, _ = ExecuteWorkOrder(&store.order, "tester")
				store.order.Status = model.OrderStatusFailed
				switch entry {
				case "automatic":
					_, _ = ExecuteWorkOrder(&store.order, "AutoTask Robot")
				case "retry":
					RetryOrder(&Confirm{WorkId: store.order.WorkId}, "tester")
				case "skip":
					SkipAndContinue(&Confirm{WorkId: store.order.WorkId}, "tester")
				}
				if entry != "automatic" && store.order.QueueState == "queued" {
					orders.RunOne(context.Background(), store.order.ID, dispatchOrder)
				}
				want := 1
				if state == "not_started" {
					want = 2
				}
				if calls != want {
					t.Fatalf("attempt state %q lost after storing not_started details: calls=%d want=%d", state, calls, want)
				}
			})
		}
	}
}

func TestExecuteWorkOrderPartialPreservesIndividualStates(t *testing.T) {
	calls := 0
	store := executionHarness(t, model.DBTypeMongoDB, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
		calls++
		return &api.ExecReply{ExecutionState: "partial", Affected: 3, AffectedKnown: false, AffectUnit: "document",
			Records: []*api.Record{
				{Sql: "command one", ExecutionState: "succeeded", Affected: 3, AffectedKnown: true, AffectUnit: "document"},
				{Sql: "command two", ExecutionState: "failed", AffectedKnown: false, AffectUnit: "document"},
			}}, nil
	}))
	if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil {
		t.Fatal("partial execution reported success")
	}
	if len(store.records) != 2 {
		t.Fatalf("summary duplicated execution records: %+v", store.records)
	}
	first, second := store.records[0], store.records[1]
	if first.ExecutionState != "succeeded" || first.Affected != 3 || !first.AffectedKnown || first.AttemptState != "partial" || second.ExecutionState != "failed" || second.AffectedKnown {
		t.Fatalf("aggregate state overwrote individual results: %+v", store.records)
	}
	if _, err := ExecuteWorkOrder(&store.order, "AutoTask Robot"); err == nil || calls != 1 {
		t.Fatalf("partial attempt was redispatched: calls=%d err=%v", calls, err)
	}
}

func TestExecuteWorkOrderReplyWithoutRecordsUsesSingleOutcome(t *testing.T) {
	store := executionHarness(t, model.DBTypeRedis, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
		return &api.ExecReply{Ok: true, ExecutionState: "succeeded", Affected: 7, AffectedKnown: true, AffectUnit: "key"}, nil
	}))
	if _, err := ExecuteWorkOrder(&store.order, "tester"); err != nil {
		t.Fatal(err)
	}
	if len(store.records) != 1 {
		t.Fatalf("recordless reply created duplicate outcomes: %+v", store.records)
	}
	outcome := store.records[0]
	if outcome.SQL != store.order.SQL || outcome.ExecutionState != "succeeded" || outcome.AttemptState != "succeeded" || outcome.Affected != 7 || !outcome.AffectedKnown || outcome.AffectUnit != "key" {
		t.Fatalf("recordless outcome lost aggregate metadata: %+v", outcome)
	}
}

func TestExecuteWorkOrderForwardsTypedConnection(t *testing.T) {
	for _, tt := range []struct {
		name       string
		kind       int
		connection *api.ConnectionConfig
	}{
		{"mongo", model.DBTypeMongoDB, &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: "mongodb://seed-a:27018,seed-b:27019/?replicaSet=rs0", Port: 27018, AuthDB: "audit"}}},
		{"redis", model.DBTypeRedis, &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "redis-a:6380,redis-b:6381", Port: 6380, Mode: "cluster"}}},
		{"mongo missing connection", model.DBTypeMongoDB, nil},
		{"redis missing connection", model.DBTypeRedis, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			store := executionHarness(t, tt.kind, executionRPC(func(_ context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
				calls++
				if req.Source.Connection != tt.connection {
					t.Fatalf("typed connection changed or synthesized from legacy fields: got %+v want %+v", req.Source.Connection, tt.connection)
				}
				return &api.ExecReply{Ok: true, ExecutionState: "succeeded", AffectedKnown: true}, nil
			}))
			store.source.Connection = tt.connection
			store.source.IP = "legacy-unused.example"
			store.source.Port = 1234
			_, err := ExecuteWorkOrder(&store.order, "tester")
			if tt.connection == nil {
				if err == nil || calls != 0 {
					t.Fatalf("missing typed connection dispatched: calls=%d err=%v", calls, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("RPC calls = %d", calls)
			}
		})
	}
}

func TestExecuteWorkOrderForwardsSourceID(t *testing.T) {
	for _, kind := range []int{0, model.DBTypeMongoDB, model.DBTypeRedis, model.DBTypePostgreSQL, model.DBTypeDoris} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			store := executionHarness(t, kind, executionRPC(func(_ context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
				payload, err := json.Marshal(req.Source)
				if err != nil {
					t.Fatal(err)
				}
				var source struct {
					SourceID string `json:"source_id"`
				}
				if err := json.Unmarshal(payload, &source); err != nil {
					t.Fatal(err)
				}
				if source.SourceID != "recovery-bound-source" {
					t.Fatalf("source_id = %q, want configured datasource ID", source.SourceID)
				}
				return &api.ExecReply{Ok: true, ExecutionState: "succeeded", AffectedKnown: true}, nil
			}))
			store.source.SourceId = "recovery-bound-source"
			store.order.SourceId = store.source.SourceId
			authorizeExecutionFixture(t, store)
			if _, err := ExecuteWorkOrder(&store.order, "tester"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestExecuteWorkOrderBindsRulesBeforeDispatch(t *testing.T) {
	for _, kind := range []int{0, model.DBTypeDoris, model.DBTypePostgreSQL, model.DBTypeMongoDB, model.DBTypeRedis} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			var expected string
			checkSnapshot := func(record model.CoreSqlRecord) {
				t.Helper()
				payload, err := json.Marshal(record)
				if err != nil {
					t.Fatal(err)
				}
				var saved struct {
					RuleVersion   int             `json:"rule_version"`
					RulesSnapshot json.RawMessage `json:"rules_snapshot"`
				}
				if err := json.Unmarshal(payload, &saved); err != nil {
					t.Fatal(err)
				}
				if saved.RuleVersion != 7 || string(saved.RulesSnapshot) != expected {
					t.Fatalf("rule binding missing or changed: version=%d snapshot=%s want=%s", saved.RuleVersion, saved.RulesSnapshot, expected)
				}
			}
			var store *executionStore
			store = executionHarness(t, kind, executionRPC(func(_ context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
				if kind == model.DBTypeMongoDB && req.RuleSet.MongoMaxAffectRows != 37 || kind == model.DBTypeRedis && (req.RuleSet.RedisMaxWriteKeys != 23 || req.RuleSet.RedisKeyPrefix != "orders:") {
					t.Fatal("compiled binding not dispatched")
				}
				def, err := ruleset.FromRole(ruleset.Dialect(store.rule.Dialect), req.RuleSet)
				if err != nil {
					t.Fatal(err)
				}
				encoded, err := json.Marshal(struct {
					ID         uint               `json:"rule_id"`
					Definition ruleset.Definition `json:"definition"`
				}{42, def})
				if err != nil {
					t.Fatal(err)
				}
				expected = string(encoded)
				if len(store.records) != 1 {
					t.Fatalf("dispatch guard missing: %+v", store.records)
				}
				checkSnapshot(store.records[0])
				// A later rule edit must not change the committed attempt's evidence.
				store.rule = executionPolicy(t, store.rule.Dialect, &api.AuditRole{})
				return &api.ExecReply{Ok: true, ExecutionState: "succeeded", Records: []*api.Record{
					{Sql: "command one", ExecutionState: "succeeded"},
					{Sql: "command two", ExecutionState: "succeeded"},
				}}, nil
			}))
			role := &api.AuditRole{MongoRules: api.MongoRules{MongoMaxAffectRows: 37}}
			if kind == model.DBTypeRedis {
				role = &api.AuditRole{RedisRules: api.RedisRules{RedisKeyPrefix: "orders:", RedisMaxWriteKeys: 23, RuleLevels: map[string]string{"RedisMaxWriteKeys": "observe"}}}
			}
			store.rule = executionPolicy(t, store.rule.Dialect, role)
			store.rule.ID, store.rule.Version = 42, 7
			authorizeExecutionFixture(t, store)
			if _, err := ExecuteWorkOrder(&store.order, "tester"); err != nil {
				t.Fatal(err)
			}
			if len(store.records) != 2 {
				t.Fatalf("extra rule audit row: %+v", store.records)
			}
			checkSnapshot(store.records[0])
			payload, err := json.Marshal(store.records[1])
			if err != nil {
				t.Fatal(err)
			}
			var detail map[string]json.RawMessage
			if err := json.Unmarshal(payload, &detail); err != nil {
				t.Fatal(err)
			}
			if _, exists := detail["rules_snapshot"]; exists {
				t.Fatalf("snapshot duplicated on later detail: %s", payload)
			}
		})
	}
}

func TestExecuteWorkOrderRetainsRuleBindingOnUncertainResult(t *testing.T) {
	for _, kind := range []int{model.DBTypeMongoDB, model.DBTypeRedis} {
		for _, failPersistence := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/persistence%t", kind, failPersistence), func(t *testing.T) {
				var before model.CoreSqlRecord
				var store *executionStore
				store = executionHarness(t, kind, executionRPC(func(_ context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
					before = store.records[0]
					if before.RuleVersion == 0 || len(before.RulesSnapshot) == 0 {
						t.Fatalf("dispatch rule binding or snapshot missing: %+v", before)
					}
					if failPersistence {
						return &api.ExecReply{Ok: true, ExecutionState: "succeeded", Records: []*api.Record{{Sql: "command one", ExecutionState: "succeeded"}}}, nil
					}
					return nil, errors.New("transport unavailable")
				}))
				store.failResults = failPersistence
				if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil {
					t.Fatal("uncertain result reported success")
				}
				if len(store.records) != 1 {
					t.Fatalf("guard missing: %+v", store.records)
				}
				after := store.records[0]
				if after.ExecutionState != "unknown" || after.RuleVersion != before.RuleVersion || string(after.RulesSnapshot) != string(before.RulesSnapshot) {
					t.Fatalf("uncertainty lost original rule evidence: before=%+v after=%+v", before, after)
				}
			})
		}
	}
}

func TestExecutionKeepsSQLPolicyAndStricterPlatformLimit(t *testing.T) {
	for _, tc := range []struct{ configured, platform, want uint32 }{{50, 7, 7}, {3, 7, 3}, {0, 7, 7}, {50, 0, 50}} {
		t.Run(fmt.Sprintf("%d/%d", tc.configured, tc.platform), func(t *testing.T) {
			dispatched := false
			store := executionHarness(t, 0, executionRPC(func(_ context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
				dispatched = true
				if req.RuleSet == nil || req.RuleSet.MaxAffectRows != tc.want || req.MaxAffectRows != tc.platform || !req.RuleSet.DmlWhere || !req.RuleSet.DmlTransaction {
					t.Fatal("submitted rule or hard cap lost")
				}
				return &api.ExecReply{Ok: true, ExecutionState: "succeeded", AffectedKnown: true}, nil
			}))
			store.order.TxMode = 1
			store.source.RuleId = 8
			store.rule = executionPolicy(t, "mysql", &api.AuditRole{DmlWhere: true, MaxAffectRows: tc.configured})
			store.rule.ID, store.rule.DefaultKey = 8, nil
			if _, err := executeWorkOrderContext(t.Context(), &store.order, "tester", tc.platform); err != nil || !dispatched {
				t.Fatalf("dispatch failed: %v", err)
			}
			var evidence struct {
				ID         uint               `json:"rule_id"`
				Definition ruleset.Definition `json:"definition"`
			}
			if err := json.Unmarshal(store.records[0].RulesSnapshot, &evidence); err != nil {
				t.Fatal(err)
			}
			actual, err := ruleset.Compile(evidence.Definition)
			if err != nil || evidence.ID != 8 || !actual.DmlTransaction || !actual.DmlWhere || actual.MaxAffectRows != tc.want {
				t.Fatalf("snapshot differs from dispatch: %v", err)
			}
		})
	}
}

func TestExecutionRejectsInvalidRuleBeforeDispatch(t *testing.T) {
	store := executionHarness(t, model.DBTypeRedis, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
		t.Fatal("dispatched invalid policy")
		return nil, nil
	}))
	store.rule.Definition = model.JSON(`null`)
	if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil || len(store.records) != 0 {
		t.Fatal("execution started without compiled policy")
	}
}

// No SSO or local browser sessions exist in this fixture. Dispatch must use
// the persisted approval and the current role directory, including after restart.
func TestProductionDispatchUsesPlatformMembership(t *testing.T) {
	calls := 0
	s := executionHarness(t, model.DBTypeRedis, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
		calls++
		return &api.ExecReply{Ok: true, ExecutionState: "succeeded", AffectedKnown: true}, nil
	}))
	s.source.EnvironmentTag = "production"
	s.source.FlowID = 1
	o := &s.order
	o.Username = "author"
	o.ProductionApprover = "reviewer"
	o.Assigned = "ops"
	o.Delay = "manual"
	o.QueueAfter = time.Now().Add(-time.Minute).Format(queueMinute)
	o.SourceRevision = model.SourceRevision(&s.source)
	o.ApprovedUntil = time.Now().Add(time.Hour).Unix()
	o.ApprovedDigest = approvedDigest(o)
	revoked := true
	s.fixtureRead = func(tx *gorm.DB) bool {
		switch d := tx.Statement.Dest.(type) {
		case *model.CoreWorkflowTpl:
			d.Production = true
			d.Steps = model.JSON(`[{},{}]`)
		case *model.CoreMember:
			name := tx.Statement.Clauses["WHERE"].Expression.(clause.Where).Exprs[0].(clause.Expr).Vars[0].(string)
			d.Username = name
			d.ID = map[string]uint{"author": 1, "ops": 2}[name]
		case *[]model.CoreMemberRole:
			id := tx.Statement.Clauses["WHERE"].Expression.(clause.Where).Exprs[0].(clause.Expr).Vars[0].(uint)
			*d = []model.CoreMemberRole{{MemberID: id, Role: map[uint]string{1: permission.Developer, 2: permission.SystemAdmin}[id]}}
		case *[]string:
			*d = []string{"ops"}
			if !revoked {
				*d = append(*d, "reviewer")
			}
		default:
			return false
		}
		return true
	}
	if _, err := ExecuteWorkOrder(o, "ops"); err == nil || calls != 0 {
		t.Fatal("revoked approval dispatched")
	}
	revoked = false
	if _, err := ExecuteWorkOrder(o, "ops"); err != nil || calls != 1 {
		t.Fatalf("offline dispatch calls=%d err=%v", calls, err)
	}
}

func TestHBaseTextChecksRetainSourcePolicy(t *testing.T) {
	dispatched := false
	s := executionHarness(t, model.DBTypeHBase, executionRPC(func(_ context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
		dispatched = true
		if !req.Source.AdvisoryOnly() {
			t.Fatal("lost test policy")
		}
		return &api.ExecReply{Ok: true, ExecutionState: "succeeded", AffectedKnown: true}, nil
	}))
	s.fixtureRead = func(tx *gorm.DB) bool {
		switch d := tx.Statement.Dest.(type) {
		case *[]model.CoreCustomRule:
			*d = []model.CoreCustomRule{{ID: 1, Enabled: 1, Pattern: "put", Level: "error"}}
		case *model.CoreMember:
			d.Username = s.order.Username
			d.ID = 1
		case *[]model.CoreMemberRole:
			*d = []model.CoreMemberRole{{MemberID: 1, Role: permission.Developer}}
		case *[]model.CoreDataSource:
			*d = []model.CoreDataSource{s.source}
		default:
			return false
		}
		return true
	}
	_, hits, err := reviewChangeText(t.Context(), s.order.SQL, &s.source)
	if err != nil || len(hits) != 1 || hits[0].Level != 2 {
		t.Fatalf("preflight hits=%v err=%v", hits, err)
	}
	if _, err := ExecuteWorkOrder(&s.order, s.order.Username); err != nil || !dispatched {
		t.Fatalf("not dispatched: %v", err)
	}
	prod := s.source
	prod.EnvironmentTag = "production"
	prod.IsProduction = true
	if _, _, err := reviewChangeText(t.Context(), s.order.SQL, &prod); err == nil {
		t.Fatal("production allowed blocking rule")
	}
}

func TestExpandedSSOCandidatesSurviveApproval(t *testing.T) {
	for _, n := range []int{19, 20, 100} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			s := executionHarness(t, model.DBTypeRedis, nil)
			s.source.EnvironmentTag, s.source.FlowID = "production", 1
			members := make([]string, n)
			for i := range members {
				members[i] = fmt.Sprintf("sso_%024x", i+1)
			}
			s.fixtureRead = func(tx *gorm.DB) bool {
				switch d := tx.Statement.Dest.(type) {
				case *model.CoreWorkflowTpl:
					d.Production = true
					d.Steps = model.JSON(`[{},{}]`)
				case *model.CoreMember:
					d.Username = "author"
					d.ID = 1
				case *[]model.CoreMemberRole:
					*d = []model.CoreMemberRole{{MemberID: 1, Role: permission.Developer}}
				case *[]string:
					*d = append([]string(nil), members...)
				default:
					return false
				}
				return true
			}
			o := &s.order
			o.Username, o.Delay, o.CurrentStep, o.Status = "author", "manual", 1, model.OrderStatusAuditing
			o.SourceRevision = model.SourceRevision(&s.source)
			o.Assigned = strings.Join(members, ",")
			// The last member must still be eligible even beyond the old column limit.
			if res := approveProduction(o, &s.source, members[n-1], 1); res.Code != 1200 {
				t.Fatalf("approval: %v", res.Text)
			}
			if o.Status != model.OrderStatusWaiting || o.Assigned != strings.Join(members[:n-1], ",") {
				t.Fatal("incomplete execution candidate snapshot")
			}
		})
	}
}
