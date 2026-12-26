package audit

import (
	wireapi "Yearning-go/src/lib/calls"
	"context"
	"database/sql"
	"encoding/json"
	"engine/api"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	hostengine "Yearning-go/src/engine"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"github.com/go-sql-driver/mysql"
	driver "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPersistentExecutionQueueLive(t *testing.T) {
	dsn := os.Getenv("YEARNING_OSC_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated MySQL metadata fixture required")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid private DSN")
	}
	cfg.DBName = ""
	cfg.MultiStatements = false
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := fmt.Sprintf("pv008_queue_%d", time.Now().UnixNano())
	if _, err = admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE " + name)
	cfg.DBName = name
	db, err := gorm.Open(driver.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err = db.AutoMigrate(&model.CoreRules{}, &model.CoreSqlOrder{}, &model.CoreSqlRecord{}, &model.CoreWorkflowDetail{}, &model.CoreGlobalConfiguration{}, &model.CoreDataSource{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.CoreGlobalConfiguration{}).Error; err != nil {
		t.Fatal(err)
	}
	for _, dialect := range []string{"mysql", "mongodb", "redis", "postgres", "doris"} {
		row := executionPolicy(t, dialect, &api.AuditRole{})
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	src := model.CoreDataSource{SourceId: "queue-source", Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "127.0.0.1", Port: 6379, Mode: "standalone"}}, DBType: 3}
	if err = db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	i18n.MakeBuild(i18n.CN)
	oldDB, oldClient, oldPermission := workOrderDB, workOrderClient, workOrderPermission
	defer func() {
		workOrderDB, workOrderClient, workOrderPermission = oldDB, oldClient, oldPermission
	}()
	workOrderDB = func() *gorm.DB { return db }
	workOrderPermission = func(string, string) bool { return true }
	var calls atomic.Int32
	workOrderClient = func() (workOrderExecutor, error) {
		return executionRPC(func(ctx context.Context, r *api.ExecRequest) (*api.ExecReply, error) {
			calls.Add(1)
			return &api.ExecReply{Ok: true, ExecutionState: "succeeded", AffectedKnown: true, Records: []*api.Record{{Sql: r.Order.Sql, ExecutionState: "succeeded", AffectedKnown: true}}}, nil
		}), nil
	}
	create := func(t *testing.T, label string) model.CoreSqlOrder {
		t.Helper()
		o := model.CoreSqlOrder{WorkId: label, SourceId: src.SourceId, Username: "queue-user-" + label, Status: model.OrderStatusWaiting, Type: 1, SQL: "SET pv008:" + label + " value"}
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
		return o
	}
	load := func(t *testing.T, o model.CoreSqlOrder) model.CoreSqlOrder {
		t.Helper()
		if err := db.First(&o, o.ID).Error; err != nil {
			t.Fatal(err)
		}
		return o
	}
	queue := func(t *testing.T, o *model.CoreSqlOrder) {
		t.Helper()
		if err := QueueOrder(o, "operator", 0, "", model.OrderStatusWaiting); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("test submission queues once under the applicant and runs without manual execution", func(t *testing.T) {
		if err := db.Model(&src).Update("environment_tag", "test").Error; err != nil {
			t.Fatal(err)
		}
		defer db.Model(&src).Update("environment_tag", "")
		desc, _ := api.EngineByDBType(src.DBType)
		before := calls.Load()
		o := model.CoreSqlOrder{WorkId: "direct", SourceId: src.SourceId, Username: "applicant", Status: model.OrderStatusWaiting, Delay: "none", Type: 1, SQL: "SET pv008:direct value"}
		o.ChangeEngine, o.TestExempt = desc.Name, true
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&o).Error; err != nil {
				return err
			}
			return FinalizeTestSubmission(tx, &o)
		}); err != nil {
			t.Fatal(err)
		}
		if current := load(t, o); current.QueueState != "queued" || current.QueueActor != "applicant" || calls.Load() != before {
			t.Fatal("wrong execution intent")
		}
		ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
		done := make(chan struct{})
		go func() { defer close(done); orders.Run(ctx, dispatchOrder) }()
		defer func() { stop(); <-done }()
		for ctx.Err() == nil && load(t, o).Status != model.OrderStatusFinished {
			time.Sleep(50 * time.Millisecond)
		}
		if current := load(t, o); current.Status != model.OrderStatusFinished || current.QueueState != "done" || calls.Load() != before+1 {
			t.Fatal("direct order did not complete exactly once")
		}
	})
	t.Run("duplicate request and worker competition", func(t *testing.T) {
		o := create(t, "competition")
		var accepted atomic.Int32
		var wg sync.WaitGroup
		for range 12 {
			wg.Go(func() {
				if QueueOrder(&o, "operator", 0, "", model.OrderStatusWaiting) == nil {
					accepted.Add(1)
				}
			})
		}
		wg.Wait()
		if accepted.Load() != 1 {
			t.Fatalf("accepted=%d", accepted.Load())
		}
		before := calls.Load()
		for range 12 {
			wg.Go(func() { orders.RunOne(t.Context(), o.ID, dispatchOrder) })
		}
		wg.Wait()
		current := load(t, o)
		if calls.Load() != before+1 || current.Status != model.OrderStatusFinished || current.QueueState != "done" {
			t.Fatalf("duplicate dispatch/state mismatch: calls=%d state=%s status=%d", calls.Load()-before, current.QueueState, current.Status)
		}
	})
	t.Run("cancel before dispatch", func(t *testing.T) {
		o := create(t, "cancel")
		queue(t, &o)
		before := calls.Load()
		if ok, err := orders.CancelQueued(o.WorkId, "operator"); err != nil || !ok {
			t.Fatal(err)
		}
		orders.RunOne(t.Context(), o.ID, dispatchOrder)
		current := load(t, o)
		if calls.Load() != before || current.QueueState != "cancelled" {
			t.Fatal("cancelled task dispatched")
		}
	})
	t.Run("audit failure rolls intent back", func(t *testing.T) {
		o := create(t, "audit-failure")
		if err := db.Callback().Create().Before("gorm:create").Register("pv008:audit_fail", func(tx *gorm.DB) {
			if _, ok := tx.Statement.Dest.(*model.CoreWorkflowDetail); ok {
				tx.AddError(errors.New("injected audit persistence failure"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		err := QueueOrder(&o, "operator", 0, "", model.OrderStatusWaiting)
		db.Callback().Create().Remove("pv008:audit_fail")
		if err == nil || load(t, o).QueueState != "" {
			t.Fatal("unlogged intent committed")
		}
	})
	t.Run("restart resumes only undispatched", func(t *testing.T) {
		o := create(t, "restart-waiting")
		queue(t, &o)
		if err := db.Model(&o).Updates(map[string]any{"queue_state": "claimed", "queue_owner": "dead-instance"}).Error; err != nil {
			t.Fatal(err)
		}
		u := create(t, "restart-unknown")
		queue(t, &u)
		if err := db.Model(&u).Updates(map[string]any{"queue_state": "running", "queue_owner": "dead-instance", "status": model.OrderStatusExecuting}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.CoreSqlRecord{WorkId: u.WorkId, SQL: u.SQL, ExecutionState: "unknown", AttemptState: "unknown"}).Error; err != nil {
			t.Fatal(err)
		}
		if err := RecoverExecutionQueue(t.Context()); err != nil {
			t.Fatal(err)
		}
		if load(t, o).QueueState != "queued" || load(t, u).QueueState != "unknown" {
			t.Fatal("unsafe startup recovery")
		}
		before := calls.Load()
		orders.RunOne(t.Context(), o.ID, dispatchOrder)
		orders.RunOne(t.Context(), u.ID, dispatchOrder)
		if calls.Load() != before+1 {
			t.Fatal("unknown write replayed")
		}
	})
	t.Run("permission revoked while queued", func(t *testing.T) {
		o := create(t, "revoked")
		queue(t, &o)
		before := calls.Load()
		workOrderPermission = func(string, string) bool { return false }
		orders.RunOne(t.Context(), o.ID, dispatchOrder)
		workOrderPermission = func(string, string) bool { return true }
		if calls.Load() != before || load(t, o).QueueState != "blocked" {
			t.Fatal("revoked actor dispatched")
		}
	})
	t.Run("content changed while queued", func(t *testing.T) {
		o := create(t, "revision")
		queue(t, &o)
		if err := db.Model(&o).Update("sql", "SET pv008:changed value").Error; err != nil {
			t.Fatal(err)
		}
		before := calls.Load()
		orders.RunOne(t.Context(), o.ID, dispatchOrder)
		if calls.Load() != before || load(t, o).QueueState != "blocked" {
			t.Fatal("unapproved content dispatched")
		}
	})
	t.Run("batch unknown predecessor blocks following source", func(t *testing.T) {
		first := create(t, "batch-first")
		second := create(t, "batch-second")
		if err := db.Model(&model.CoreSqlOrder{}).Where("id IN ?", []uint{first.ID, second.ID}).Update("batch_id", "fixture-batch").Error; err != nil {
			t.Fatal(err)
		}
		second = load(t, second)
		if err := QueueOrder(&second, "operator", 0, "", model.OrderStatusWaiting); err == nil {
			t.Fatal("individual request bypassed predecessor")
		}
		// Legacy queued children must also be guarded by the worker.
		if err := db.Model(&second).Update("queue_state", "queued").Error; err != nil {
			t.Fatal(err)
		}
		before := calls.Load()
		orders.RunOne(t.Context(), second.ID, dispatchOrder)
		if calls.Load() != before || load(t, second).QueueState != "queued" {
			t.Fatal("batch crossed unfinished predecessor")
		}
		_, _ = orders.CancelQueued(second.WorkId, "operator")
	})
	t.Run("project promotes only the next approved child beyond queue limits", func(t *testing.T) {
		var items []model.CoreSqlOrder
		targets := []model.CoreDataSource{
			{SourceId: "chain-mysql", IP: "mysql.invalid", Port: 3306},
			{SourceId: "chain-mongo", DBType: model.DBTypeMongoDB, Connection: &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: "mongo.invalid", Port: 27017, AuthDB: "admin"}}},
			{SourceId: "chain-redis", DBType: model.DBTypeRedis, Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "cluster.invalid", Port: 6379, Mode: "cluster"}}},
			{SourceId: "chain-postgres", DBType: model.DBTypePostgreSQL, Connection: &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: "postgres.invalid", Port: 5432, Database: "inventory", SSLMode: "disable"}}},
			{SourceId: "chain-doris", DBType: model.DBTypeDoris, IP: "doris.invalid", Port: 9030},
		}
		for i := range targets {
			targets[i].EnvironmentTag = "production"
			targets[i].IsProduction = true
			if err := db.Create(&targets[i]).Error; err != nil {
				t.Fatal(err)
			}
		}
		commands := []string{"ALTER TABLE t ADD x INT", `{"insert":"t","documents":[{"value":1}]}`, "SET t val EX 60", "UPDATE t SET x=1 WHERE id=1", "CREATE TABLE t (id INT) DISTRIBUTED BY HASH(id) BUCKETS 1", "UPDATE t SET x=1 WHERE id=2"}
		for i, command := range commands {
			target := &targets[i%len(targets)]
			o := create(t, fmt.Sprintf("chain-%d", i))
			o.BatchId = "chain"
			o.Username = "chain-applicant"
			o.SQL = command
			o.SourceId = target.SourceId
			o.DataBase = "fixture"
			o.Type = []int{0, 1, 1, 1, 0, 1}[i]
			desc, _ := api.EngineByDBType(target.DBType)
			o.ChangeEngine = desc.Name
			if target.DBType == model.DBTypePostgreSQL {
				wire, err := wireapi.DataSourceToAPI(target)
				if err != nil {
					t.Fatal(err)
				}
				now := time.Now().UTC()
				_, policy, err := factory.LoadDataSourceRuleSet(db, target)
				if err != nil {
					t.Fatal(err)
				}
				o.ExecutionAuthorization, err = json.Marshal(api.ExecutionAuthorization{ApprovedBy: "reviewer", ApprovedAt: now, ExpiresAt: now.Add(time.Hour), ObjectsHash: "fixture", Digest: api.ApprovalDigest(wireapi.OrderToAPI(&o), wire, hostengine.AuditRoleToAPI(policy))})
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Save(&o).Error; err != nil {
				t.Fatal(err)
			}
			items = append(items, o)
		}
		previous := workOrderClient
		defer func() { workOrderClient = previous }()
		var next int
		workOrderClient = func() (workOrderExecutor, error) {
			return executionRPC(func(ctx context.Context, r *api.ExecRequest) (*api.ExecReply, error) {
				want := items[next]
				if r.Source.SourceID != want.SourceId || r.Order.Sql != want.SQL || r.Order.WorkId != want.WorkId {
					return nil, errors.New("wrong project dispatch")
				}
				next++
				client, _ := previous()
				return client.Exec(ctx, r)
			}), nil
		}
		items[4].Status = model.OrderStatusAuditing
		if results, err := queueProject(items, "operator", ""); err != nil || len(results) != 1 || results[0].Ok || results[0].WorkId != items[4].WorkId || load(t, items[0]).QueueState != "" {
			t.Fatalf("partial admission or wrong rejection: %v %v", results, err)
		}
		items[4].Status = model.OrderStatusWaiting
		if _, err := queueProject(items, "operator", ""); err != nil {
			t.Fatal(err)
		}
		before := calls.Load()
		for i, o := range items {
			if err := orders.PromoteReady(t.Context()); err != nil {
				t.Fatal(err)
			}
			if load(t, o).QueueState != "queued" || i+1 < len(items) && load(t, items[i+1]).QueueState != "sequenced" {
				t.Fatalf("invalid order %d", i)
			}
			orders.RunOne(t.Context(), o.ID, dispatchOrder)
			got := load(t, o)
			if got.Status != model.OrderStatusFinished || calls.Load() != before+int32(i)+1 {
				t.Fatalf("child %d: status %d, reason %s", i, got.Status, got.QueueReason)
			}
		}
	})
	t.Run("failed predecessor keeps next child cancellable and undispatched", func(t *testing.T) {
		a, b := create(t, "stop-first"), create(t, "stop-second")
		a.BatchId = "stop"
		b.BatchId = "stop"
		if err := db.Save(&a).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Save(&b).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := queueProject([]model.CoreSqlOrder{a, b}, "operator", ""); err != nil {
			t.Fatal(err)
		}
		previous := workOrderClient
		defer func() { workOrderClient = previous }()
		workOrderClient = func() (workOrderExecutor, error) {
			return executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
				return &api.ExecReply{Ok: false, Error: "fixture failure", ExecutionState: "failed"}, nil
			}), nil
		}
		orders.RunOne(t.Context(), a.ID, dispatchOrder)
		if load(t, a).Status != model.OrderStatusFailed {
			t.Fatal("expected failed predecessor")
		}
		if err := orders.PromoteReady(t.Context()); err != nil {
			t.Fatal(err)
		}
		if load(t, b).QueueState != "sequenced" {
			t.Fatal("ran past failed predecessor")
		}
		var count int64
		if err := db.Model(&a).Where("id=?", a.ID).Where(model.NoActiveBatch).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("predecessor archivable: %d %v", count, err)
		}
		if ok, err := orders.CancelQueued(b.WorkId, "operator"); !ok || err != nil {
			t.Fatal(err)
		}
	})
	t.Run("future schedule stays durable", func(t *testing.T) {
		o := create(t, "future")
		if err := QueueOrder(&o, "operator", 0, time.Now().Add(time.Hour).Format("2006-01-02 15:04"), model.OrderStatusWaiting); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		before := calls.Load()
		RunExecutionQueue(ctx)
		if calls.Load() != before || load(t, o).QueueState != "queued" {
			t.Fatal("future task dispatched early")
		}
		_, _ = orders.CancelQueued(o.WorkId, "operator")
	})
	t.Run("final status persistence failure remains unknown", func(t *testing.T) {
		o := create(t, "final-status-failure")
		queue(t, &o)
		if err := db.Callback().Update().Before("gorm:update").Register("pv008:finalize_fail", func(tx *gorm.DB) {
			if fields, ok := tx.Statement.Dest.(map[string]interface{}); ok && fields["status"] == model.OrderStatusFinished {
				tx.AddError(errors.New("injected final status persistence failure"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		before := calls.Load()
		orders.RunOne(t.Context(), o.ID, dispatchOrder)
		db.Callback().Update().Remove("pv008:finalize_fail")
		current := load(t, o)
		if current.Status != model.OrderStatusExecuting || current.QueueState != "unknown" {
			t.Fatalf("uncommitted final status confirmed: status=%d queue=%s", current.Status, current.QueueState)
		}
		if err := RecoverExecutionQueue(t.Context()); err != nil {
			t.Fatal(err)
		}
		orders.RunOne(t.Context(), o.ID, dispatchOrder)
		if calls.Load() != before+1 {
			t.Fatal("uncommitted final status replayed")
		}
	})
	t.Run("response loss remains unknown", func(t *testing.T) {
		o := create(t, "lost-reply")
		queue(t, &o)
		saved := workOrderClient
		defer func() { workOrderClient = saved }()
		workOrderClient = func() (workOrderExecutor, error) {
			return executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
				calls.Add(1)
				return nil, errors.New("response lost")
			}), nil
		}
		before := calls.Load()
		orders.RunOne(t.Context(), o.ID, dispatchOrder)
		if load(t, o).QueueState != "unknown" {
			t.Fatal("lost response was confirmed")
		}
		if err := RecoverExecutionQueue(t.Context()); err != nil {
			t.Fatal(err)
		}
		orders.RunOne(t.Context(), o.ID, dispatchOrder)
		if calls.Load() != before+1 {
			t.Fatal("lost response replayed")
		}
	})
}
