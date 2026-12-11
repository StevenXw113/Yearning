package governance

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Shared is an engine control journal. Held reservations never expire: loss of
// an owner or its control connection cannot prove that a source stopped work.
type Shared struct {
	db          *sql.DB
	config      Config
	hash, owner string
	pending     sync.Map
}

type resourceLease struct {
	ID     string `json:"id"`
	Owner  string `json:"owner"`
	Kind   string `json:"kind"`
	Group  string `json:"group"`
	Source string `json:"source"`
	Actor  string `json:"actor"`
	Class  Class  `json:"class"`
	State  string `json:"state"`
}

func randomID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func OpenShared(ctx context.Context, dsn string, c Config) (*Shared, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName == "" || cfg.MultiStatements {
		return nil, errors.New("共享资源日志必须指定控制库并禁止 multiStatements")
	}
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 3*time.Second, 3*time.Second, 3*time.Second
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, errors.New("共享资源日志配置无效")
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(1)
	db.SetConnMaxIdleTime(time.Minute)
	raw, _ := json.Marshal(c)
	digest := sha256.Sum256(raw)
	s := &Shared{db: db, config: c, hash: hex.EncodeToString(digest[:]), owner: randomID()}
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS engine_resource_settings(id int PRIMARY KEY, config_hash char(64) NOT NULL) ENGINE=InnoDB`,
		`CREATE TABLE IF NOT EXISTS engine_resource_leases(id char(32) CHARACTER SET ascii PRIMARY KEY, owner char(32) NOT NULL, kind varchar(16) NOT NULL, group_id varchar(255) NOT NULL, source_id varchar(255) NOT NULL, actor varchar(255) NOT NULL, class varchar(16) NOT NULL, state varchar(16) NOT NULL, created_at datetime(6) NOT NULL, INDEX resource_state(state,created_at)) ENGINE=InnoDB`,
		`CREATE TABLE IF NOT EXISTS engine_resource_events(id bigint AUTO_INCREMENT PRIMARY KEY, lease_id char(32) NOT NULL, owner char(32) NOT NULL, event varchar(32) NOT NULL, evidence text NOT NULL, created_at datetime(6) NOT NULL, INDEX resource_event_lease(lease_id)) ENGINE=InnoDB`,
	} {
		if _, err = db.ExecContext(ctx, ddl); err != nil {
			db.Close()
			return nil, errors.New("共享资源日志初始化失败")
		}
	}
	if _, err = db.ExecContext(ctx, `INSERT IGNORE INTO engine_resource_settings VALUES(1,?)`, s.hash); err != nil {
		db.Close()
		return nil, err
	}
	var hash string
	if err = db.QueryRowContext(ctx, `SELECT config_hash FROM engine_resource_settings WHERE id=1`).Scan(&hash); err != nil || hash != s.hash {
		db.Close()
		return nil, errors.New("跨实例资源预算或分组配置不一致，拒绝启动")
	}
	return s, nil
}

func (s *Shared) Close() error { return s.db.Close() }
func UseShared(s *Shared)      { Default.shared = s; Sockets.shared = s }

func (s *Shared) transaction(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var hash string
	if err = tx.QueryRowContext(ctx, `SELECT config_hash FROM engine_resource_settings WHERE id=1 FOR UPDATE`).Scan(&hash); err != nil {
		return err
	}
	if hash != s.hash {
		return errors.New("共享资源配置发生变化，停止准入")
	}
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func listLeases(ctx context.Context, tx *sql.Tx) ([]resourceLease, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,owner,kind,group_id,source_id,actor,class,state FROM engine_resource_leases ORDER BY created_at,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var leases []resourceLease
	for rows.Next() {
		var l resourceLease
		if err = rows.Scan(&l.ID, &l.Owner, &l.Kind, &l.Group, &l.Source, &l.Actor, &l.Class, &l.State); err != nil {
			return nil, err
		}
		leases = append(leases, l)
	}
	return leases, rows.Err()
}

func (s *Shared) insert(ctx context.Context, tx *sql.Tx, l resourceLease) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO engine_resource_leases VALUES(?,?,?,?,?,?,?,?,NOW(6))`, l.ID, l.Owner, l.Kind, l.Group, l.Source, l.Actor, l.Class, l.State)
	return err
}

func fitsShared(c Config, l resourceLease, leases []resourceLease) bool {
	var total, group, source, user, class int
	change := false
	for _, v := range leases {
		if v.ID == l.ID || v.Kind != l.Kind || v.State == "waiting" {
			continue
		}
		total++
		if v.Group == l.Group {
			group++
		}
		if v.Source == l.Source {
			source++
		}
		if v.Actor == l.Actor {
			user++
		}
		if v.Class == l.Class {
			class++
		}
		if v.Class == Change && (v.Group == l.Group || v.Source == l.Source) {
			change = true
		}
	}
	if l.Kind == "socket" {
		return total < c.Connections && group < c.GroupConnections
	}
	limit := map[Class]int{Read: c.Reads, Review: c.Reviews, Change: c.Changes}[l.Class]
	groupLimit := c.PerGroup
	if l.Class == Read {
		groupLimit -= 2
	} else if l.Class == Review {
		groupLimit--
	}
	return total < c.Global && group < groupLimit && source < c.PerSource && user < c.PerUser && class < limit && (l.Class != Change || !change)
}

func (s *Shared) acquire(ctx context.Context, r *request) (*sharedHeld, error) {
	l := resourceLease{ID: randomID(), Owner: s.owner, Kind: "request", Group: r.group, Source: r.source, Actor: r.actor, Class: r.class, State: "waiting"}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		// Waiting tasks have no right to dispatch; stale waiters can be removed safely.
		if _, err := tx.ExecContext(ctx, `DELETE FROM engine_resource_leases WHERE state='waiting' AND created_at < NOW(6)-INTERVAL 60 SECOND`); err != nil {
			return err
		}
		leases, err := listLeases(ctx, tx)
		if err != nil {
			return err
		}
		total, user := 0, 0
		for _, v := range leases {
			if v.Kind == "request" && v.State == "waiting" {
				total++
				if v.Actor == l.Actor {
					user++
				}
			}
		}
		if total >= s.config.Queue || user >= s.config.QueuePerUser {
			return ErrBusy
		}
		return s.insert(ctx, tx, l)
	})
	if err != nil {
		s.release(l.ID)
		return nil, err
	}
	timer := time.NewTimer(time.Duration(s.config.WaitMillis) * time.Millisecond)
	defer timer.Stop()
	for {
		granted := false
		err = s.transaction(ctx, func(tx *sql.Tx) error {
			leases, err := listLeases(ctx, tx)
			if err != nil {
				return err
			}
			found, predecessor := false, false
			for _, v := range leases {
				if v.ID == l.ID {
					found = true
					break
				}
				if v.Kind == "request" && v.State == "waiting" && v.Actor == l.Actor {
					predecessor = true
				}
			}
			if !found {
				return errors.New("共享排队记录已失效")
			}
			if predecessor || !fitsShared(s.config, l, leases) {
				return nil
			}
			res, err := tx.ExecContext(ctx, `UPDATE engine_resource_leases SET state='held' WHERE id=? AND state='waiting'`, l.ID)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			granted = n == 1
			return nil
		})
		if err != nil {
			s.release(l.ID)
			return nil, err
		}
		if granted {
			if err = ctx.Err(); err != nil {
				s.release(l.ID)
				return nil, err
			}
			return &sharedHeld{store: s, id: l.ID}, nil
		}
		select {
		case <-ctx.Done():
			s.release(l.ID)
			return nil, ctx.Err()
		case <-timer.C:
			s.release(l.ID)
			return nil, ErrBusy
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (s *Shared) socket(ctx context.Context, group string) (func(), error) {
	l := resourceLease{ID: randomID(), Owner: s.owner, Kind: "socket", Group: group, State: "held"}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		leases, err := listLeases(ctx, tx)
		if err != nil {
			return err
		}
		if !fitsShared(s.config, l, leases) {
			return ErrBusy
		}
		return s.insert(ctx, tx, l)
	})
	if err != nil {
		s.release(l.ID)
		return nil, err
	}
	var once sync.Once
	return func() { once.Do(func() { s.release(l.ID) }) }, nil
}

// A failed release is retried only by the owner that observed completion/Close.
// Other instances must never infer completion from an expired heartbeat.
func (s *Shared) release(id string) {
	s.pending.Store(id, true)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM engine_resource_leases WHERE id=? AND owner=?`, id, s.owner); err == nil {
		s.pending.Delete(id)
	}
}
func (s *Shared) Maintain(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.pending.Range(func(k, v any) bool { s.release(k.(string)); return ctx.Err() == nil })
		}
	}
}

type sharedKey struct{}
type sharedHeld struct {
	store   *Shared
	id      string
	unknown atomic.Bool
}

func BeginChange(ctx context.Context) {
	if h, ok := ctx.Value(sharedKey{}).(*sharedHeld); ok {
		h.unknown.Store(true)
	}
}
func ConfirmChange(ctx context.Context) {
	if h, ok := ctx.Value(sharedKey{}).(*sharedHeld); ok {
		h.unknown.Store(false)
	}
}
func (h *sharedHeld) release() {
	if !h.unknown.Load() {
		h.store.release(h.id)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = h.store.db.ExecContext(ctx, `UPDATE engine_resource_leases SET state='unknown' WHERE id=? AND owner=?`, h.id, h.store.owner)
}

func (s *Shared) Snapshot(ctx context.Context) ([]resourceLease, error) {
	var leases []resourceLease
	err := s.transaction(ctx, func(tx *sql.Tx) error { var err error; leases, err = listLeases(ctx, tx); return err })
	return leases, err
}

// Resolve is an explicit operator decision after source sessions and target,
// temporary tables and audit have been checked. Its evidence is never discarded.
func (s *Shared) Resolve(ctx context.Context, id, evidence string) error {
	if len(evidence) < 20 {
		return errors.New("必须记录实例已停止、源端会话及目标/临时表/审计的核对证据")
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var owner, state string
		if err := tx.QueryRowContext(ctx, `SELECT owner,state FROM engine_resource_leases WHERE id=?`, id).Scan(&owner, &state); err != nil {
			return err
		}
		if state == "waiting" {
			return errors.New("等待任务不能通过人工对账释放")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO engine_resource_events(lease_id,owner,event,evidence,created_at) VALUES(?,?,'operator_resolved',?,NOW(6))`, id, owner, evidence); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM engine_resource_leases WHERE id=?`, id)
		return err
	})
}

func (s *Shared) Render() string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	leases, err := s.Snapshot(ctx)
	if err != nil {
		return "engine_shared_resource_available 0\n"
	}
	requests, sockets, waiting, unknown := 0, 0, 0, 0
	for _, l := range leases {
		if l.State == "waiting" {
			waiting++
			continue
		}
		if l.Kind == "socket" {
			sockets++
		} else {
			requests++
		}
		if l.State == "unknown" {
			unknown++
		}
	}
	return fmt.Sprintf("engine_shared_resource_available 1\nengine_shared_requests %d\nengine_shared_sockets %d\nengine_shared_waiting %d\nengine_shared_unknown %d\n", requests, sockets, waiting, unknown)
}
