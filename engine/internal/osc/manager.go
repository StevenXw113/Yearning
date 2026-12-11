package osc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"engine/api"
	"engine/governance"
	"engine/internal/sourceconn"
	"log/slog"
	"regexp"
	"sync"
	"time"
)

var jobIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,256}$`)

type Manager struct {
	mu      sync.Mutex
	journal *journal
	owner   string
	jobs    map[string]*oscMigration
	closing bool
	stop    context.CancelFunc
	done    chan struct{}
	wg      sync.WaitGroup
}

// Without a configured durable journal only validation is available.
func NewManager() *Manager { return &Manager{jobs: map[string]*oscMigration{}} }
func OpenManager(ctx context.Context, dsn, key string) (*Manager, error) {
	j, err := openJournal(ctx, dsn, key)
	if err != nil {
		return nil, err
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		j.db.Close()
		return nil, errJournal
	}
	m := NewManager()
	m.journal = j
	m.owner = hex.EncodeToString(id[:])
	m.done = make(chan struct{})
	run, cancel := context.WithCancel(context.Background())
	m.stop = cancel
	go func() {
		defer close(m.done)
		m.reconcile(run)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-run.Done():
				return
			case <-ticker.C:
				m.reconcile(run)
			}
		}
	}()
	return m, nil
}

func taskReply(t *task) *api.OSCReply {
	return &api.OSCReply{Ok: true, JobID: t.ID, State: t.State, Progress: t.Progress, Owner: t.Owner, Epoch: t.Epoch, CancelRequested: t.Cancel, Evidence: t.Evidence}
}
func (m *Manager) Handle(ctx context.Context, req *api.OSCRequest) *api.OSCReply {
	rep := &api.OSCReply{State: "unknown"}
	if req == nil || req.Version != api.DataSourceContractVersion || !jobIDPattern.MatchString(req.JobID) {
		rep.Error = "OSC 契约版本或任务标识无效"
		return rep
	}
	rep.JobID = req.JobID
	if req.Operation == "status" || req.Operation == "cancel" {
		if m.journal == nil {
			rep.Error = errJournal.Error()
			return rep
		}
		if req.Operation == "cancel" {
			if err := m.journal.cancel(ctx, req.JobID); err != nil {
				rep.Error = err.Error()
				return rep
			}
		}
		t, err := m.journal.get(ctx, req.JobID)
		if err != nil {
			rep.Error = err.Error()
			return rep
		}
		reply := taskReply(t)
		original, err := m.journal.request(t)
		if err != nil {
			rep.Error = err.Error()
			return rep
		}
		reply.Actor = original.Actor
		if _, _, err := Plan(original); err != nil {
			rep.Error = errJournal.Error()
			return rep
		}
		order := original.Execution.Order
		reply.OrderDigest = api.OSCOrderDigest(original.JobID, order.SourceId, order.DataBase, order.Sql, original.Revision)
		return reply
	}
	if req.Operation != "start" && req.Operation != "validate" {
		rep.Error = "不支持的 OSC 操作"
		return rep
	}
	rep.State = "not_started"
	table, alter, err := Plan(req)
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	src := sourceconn.FromAPI(req.Execution.Source)
	migration, err := newOSCMigration(req.Execution.Order, src, src.Password, table, alter, req.Options)
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	if req.Operation == "validate" {
		migration.close()
		rep.Ok = true
		return rep
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || m.journal == nil || len(m.jobs) >= 32 {
		migration.close()
		rep.Error = "OSC 持久日志未配置、正在关闭或任务容量已满"
		return rep
	}
	r, target, err := openReceipt(ctx, req)
	if err != nil {
		migration.close()
		rep.Error = err.Error()
		return rep
	}
	payload, fp, err := m.journal.seal(req.JobID, req)
	if err != nil {
		r.close()
		migration.close()
		rep.Error = err.Error()
		return rep
	}
	t := &task{ID: req.JobID, Fingerprint: fp, Target: target, Owner: m.owner, Payload: payload}
	// A failed INSERT acknowledgement is ambiguous. Never start without confirmation.
	if err = m.journal.create(ctx, t); err != nil {
		r.close()
		migration.close()
		rep.State = "unknown"
		rep.Error = "OSC 任务已存在、目标被占用或持久化未确认，禁止重放"
		return rep
	}
	m.jobs[t.ID] = migration
	m.wg.Add(1)
	capacity := transferCapacity(ctx)
	go func() {
		defer capacity()
		m.run(t, r, migration)
		checkCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if current, err := m.journal.get(checkCtx, t.ID); err == nil && current.State != "running" && current.State != "unknown" {
			governance.ConfirmChange(ctx)
		}
	}()
	return taskReply(t)
}

func (m *Manager) run(t *task, r *receipt, migration *oscMigration) {
	defer m.wg.Done()
	defer func() { m.mu.Lock(); delete(m.jobs, t.ID); m.mu.Unlock() }()
	defer r.close()
	defer migration.close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	err := r.prepare(ctx, t, migration.context)
	cancel()
	if err != nil {
		m.complete(t, r)
		return
	}
	migration.context.BeforeCutOver = func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := m.journal.renew(ctx, t, migration.progress.latest()); err != nil {
			return err
		}
		current, err := m.journal.get(ctx, t.ID)
		if err != nil || current.Cancel {
			return errJournal
		}
		return r.beforeCutover(ctx, t, migration.context)
	}
	stop := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				err := m.journal.renew(ctx, t, migration.progress.latest())
				var held bool
				if err == nil {
					err = r.lock.QueryRowContext(ctx, `SELECT IS_USED_LOCK(?)=CONNECTION_ID()`, t.Target).Scan(&held)
				}
				current, readErr := m.journal.get(ctx, t.ID)
				committed := false
				if err == nil && readErr == nil && held {
					state, _ := r.inspect(ctx, t)
					committed = state == "succeeded"
				}
				cancel()
				if err != nil || !held || readErr != nil || current.Cancel || committed {
					migration.abort()
					return
				}
			}
		}
	}()
	func() {
		defer func() {
			if recover() != nil {
				migration.abort()
			}
		}()
		_ = migration.migrate()
	}()
	close(stop)
	<-stopped
	m.complete(t, r)
}
func (m *Manager) complete(t *task, r *receipt) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	state, evidence := r.inspect(ctx, t)
	if err := m.journal.finish(ctx, t, state, evidence); err != nil {
		slog.Error("osc_journal_write_failed", "job_id", t.ID, "epoch", t.Epoch)
	}
}
func (m *Manager) reconcile(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	ids, err := m.journal.expired(ctx)
	cancel()
	if err != nil {
		return
	}
	for _, id := range ids {
		if parent.Err() != nil {
			return
		}
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		t, err := m.journal.claim(ctx, id, m.owner)
		if err == nil {
			req, err := m.journal.request(t)
			if err == nil {
				r, target, err := openReceipt(ctx, req)
				if err == nil && target == t.Target {
					state, evidence := r.inspect(ctx, t)
					_ = m.journal.finish(ctx, t, state, evidence)
					r.close()
				}
				if err == nil && target != t.Target {
					r.close()
				}
			}
		}
		cancel()
	}
}

func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	m.closing = true
	for _, migration := range m.jobs {
		migration.abort()
	}
	m.mu.Unlock()
	if m.stop != nil {
		m.stop()
	}
	finished := make(chan struct{})
	go func() {
		m.wg.Wait()
		if m.done != nil {
			<-m.done
		}
		close(finished)
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-finished:
		if m.journal != nil {
			return m.journal.db.Close()
		}
		return nil
	}
}
