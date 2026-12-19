package audit

import (
	"context"
	"database/sql"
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
	if err = db.AutoMigrate(&model.CoreSqlOrder{}, &model.CoreSqlRecord{}, &model.CoreWorkflowDetail{}, &model.CoreGlobalConfiguration{}, &model.CoreDataSource{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.CoreGlobalConfiguration{}).Error; err != nil {
		t.Fatal(err)
	}
	src := model.CoreDataSource{SourceId: "queue-source", Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "127.0.0.1", Port: 6379, Mode: "standalone"}}, DBType: 3}
	if err = db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	i18n.MakeBuild(i18n.CN)
	oldDB, oldClient, oldPermission, oldRules := workOrderDB, workOrderClient, workOrderPermission, model.GloRole.Load()
	defer func() {
		workOrderDB, workOrderClient, workOrderPermission = oldDB, oldClient, oldPermission
		model.GloRole.Store(oldRules)
	}()
	workOrderDB = func() *gorm.DB { return db }
	workOrderPermission = func(string, string) bool { return true }
	model.GloRole.Store(&hostengine.AuditRole{})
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
		queue(t, &second)
		before := calls.Load()
		orders.RunOne(t.Context(), second.ID, dispatchOrder)
		if calls.Load() != before || load(t, second).QueueState != "queued" {
			t.Fatal("batch crossed unfinished predecessor")
		}
		_, _ = orders.CancelQueued(second.WorkId, "operator")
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
