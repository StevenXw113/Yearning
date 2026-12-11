package osc

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"engine/api"
	"github.com/go-sql-driver/mysql"
)

var errJournal = errors.New("OSC 持久日志不可用或所有权已变更，结果保持 unknown")

const leaseSeconds = 30

type task struct {
	ID, Fingerprint, Target, Owner, State, Progress, Evidence string
	Epoch                                                     int64
	Cancel                                                    bool
	Payload                                                   []byte
}

// The journal is an engine control database, separate from platform metadata.
// Task IDs and unresolved target reservations are never expired or deleted.
type journal struct {
	db  *sql.DB
	key cipher.AEAD
}

func openJournal(ctx context.Context, dsn, key string) (*journal, error) {
	raw, err := hex.DecodeString(key)
	if err != nil || len(raw) != 32 {
		return nil, errors.New("ENGINE_OSC_KEY 必须为 64 位十六进制 AES-256 密钥")
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, errJournal
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errJournal
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName == "" || cfg.MultiStatements {
		return nil, errors.New("ENGINE_OSC_DSN 必须指定独立控制库且禁止 multiStatements")
	}
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 5*time.Second, 5*time.Second, 5*time.Second
	cfg.ClientFoundRows = true
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, errJournal
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(time.Minute)
	j := &journal{db: db, key: aead}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS osc_tasks (
	 job_id varchar(256) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
	 fingerprint char(64) NOT NULL, target_id char(64) NOT NULL, active_target char(64) NULL UNIQUE,
	 owner varchar(64) NOT NULL, epoch bigint NOT NULL, lease_until datetime(6) NOT NULL,
	 state varchar(20) NOT NULL, cancel_requested boolean NOT NULL DEFAULT false,
	 progress varchar(256) NOT NULL DEFAULT '', evidence text NOT NULL,
	 payload mediumblob NOT NULL, updated_at datetime(6) NOT NULL,
	 INDEX osc_reconcile (lease_until)
	) ENGINE=InnoDB`); err != nil {
		db.Close()
		return nil, errJournal
	}
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS osc_settings (id int PRIMARY KEY, key_hash char(64) NOT NULL) ENGINE=InnoDB`,
		`CREATE TABLE IF NOT EXISTS osc_task_events (id bigint AUTO_INCREMENT PRIMARY KEY,job_id varchar(256) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,owner varchar(64) NOT NULL,epoch bigint NOT NULL,event varchar(32) NOT NULL,state varchar(20) NOT NULL,evidence text NOT NULL,created_at datetime(6) NOT NULL,INDEX osc_event_job(job_id)) ENGINE=InnoDB`,
	} {
		if _, err = db.ExecContext(ctx, ddl); err != nil {
			db.Close()
			return nil, errJournal
		}
	}
	if _, err = db.ExecContext(ctx, `INSERT IGNORE INTO osc_settings VALUES(1,?)`, digest(raw)); err != nil {
		db.Close()
		return nil, errJournal
	}
	var saved string
	if db.QueryRowContext(ctx, `SELECT key_hash FROM osc_settings WHERE id=1`).Scan(&saved) != nil || saved != digest(raw) {
		db.Close()
		return nil, errors.New("OSC 控制库密钥与已有日志不匹配")
	}
	return j, nil
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func (j *journal) seal(id string, req *api.OSCRequest) ([]byte, string, error) {
	plain, err := json.Marshal(req)
	if err != nil {
		return nil, "", errJournal
	}
	nonce := make([]byte, j.key.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, "", errJournal
	}
	return j.key.Seal(nonce, nonce, plain, []byte(id)), digest(plain), nil
}
func (j *journal) request(t *task) (*api.OSCRequest, error) {
	n := j.key.NonceSize()
	if len(t.Payload) < n {
		return nil, errJournal
	}
	plain, err := j.key.Open(nil, t.Payload[:n], t.Payload[n:], []byte(t.ID))
	if err != nil || digest(plain) != t.Fingerprint {
		return nil, errJournal
	}
	var req api.OSCRequest
	if json.Unmarshal(plain, &req) != nil {
		return nil, errJournal
	}
	return &req, nil
}

func (j *journal) create(ctx context.Context, t *task) error {
	err := j.change(ctx, t.ID, "created", `INSERT INTO osc_tasks
	(job_id,fingerprint,target_id,active_target,owner,epoch,lease_until,state,evidence,payload,updated_at)
	VALUES (?,?,?,?,?,1,TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(6)),'running','',?,UTC_TIMESTAMP(6))`, t.ID, t.Fingerprint, t.Target, t.Target, t.Owner, leaseSeconds, t.Payload)
	if err != nil {
		return errJournal
	}
	t.Epoch = 1
	t.State = "running"
	return nil
}

const taskColumns = `job_id,fingerprint,target_id,owner,epoch,CASE WHEN state='running' AND lease_until<=UTC_TIMESTAMP(6) THEN 'unknown' ELSE state END,cancel_requested,progress,evidence,payload`

func scanTask(row interface{ Scan(...any) error }) (*task, error) {
	t := &task{}
	err := row.Scan(&t.ID, &t.Fingerprint, &t.Target, &t.Owner, &t.Epoch, &t.State, &t.Cancel, &t.Progress, &t.Evidence, &t.Payload)
	if err != nil {
		return nil, errJournal
	}
	return t, nil
}
func (j *journal) get(ctx context.Context, id string) (*task, error) {
	return scanTask(j.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM osc_tasks WHERE job_id=?`, id))
}
func (j *journal) cancel(ctx context.Context, id string) error {
	return j.change(ctx, id, "cancel_requested", `UPDATE osc_tasks SET cancel_requested=true,updated_at=UTC_TIMESTAMP(6) WHERE job_id=?`, id)
}

// Every control transition and its audit event commit together.
func (j *journal) change(ctx context.Context, id, event, query string, args ...any) error {
	tx, err := j.db.BeginTx(ctx, nil)
	if err != nil {
		return errJournal
	}
	defer tx.Rollback()
	r, err := tx.ExecContext(ctx, query, args...)
	if oneRow(r, err) != nil {
		return errJournal
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO osc_task_events(job_id,owner,epoch,event,state,evidence,created_at) SELECT job_id,owner,epoch,?,state,evidence,UTC_TIMESTAMP(6) FROM osc_tasks WHERE job_id=?`, event, id)
	if err != nil {
		return errJournal
	}
	if tx.Commit() != nil {
		return errJournal
	}
	return nil
}
func oneRow(r sql.Result, err error) error {
	if err != nil {
		return errJournal
	}
	n, err := r.RowsAffected()
	if err != nil || n != 1 {
		return errJournal
	}
	return nil
}
func (j *journal) renew(ctx context.Context, t *task, progress string) error {
	r, err := j.db.ExecContext(ctx, `UPDATE osc_tasks SET lease_until=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(6)),progress=?,updated_at=UTC_TIMESTAMP(6)
	 WHERE job_id=? AND owner=? AND epoch=? AND lease_until>UTC_TIMESTAMP(6) AND state IN ('running','unknown')`, leaseSeconds, progress, t.ID, t.Owner, t.Epoch)
	return oneRow(r, err)
}
func (j *journal) finish(ctx context.Context, t *task, state, evidence string) error {
	return j.change(ctx, t.ID, "reconciled", `UPDATE osc_tasks SET state=?,evidence=?,active_target=IF(?='succeeded',NULL,active_target),
	 lease_until=IF(?='succeeded',UTC_TIMESTAMP(6),TIMESTAMPADD(SECOND,60,UTC_TIMESTAMP(6))),updated_at=UTC_TIMESTAMP(6) WHERE job_id=? AND owner=? AND epoch=? AND lease_until>UTC_TIMESTAMP(6)`, state, evidence, state, state, t.ID, t.Owner, t.Epoch)
}
func (j *journal) expired(ctx context.Context) ([]string, error) {
	rows, err := j.db.QueryContext(ctx, `SELECT job_id FROM osc_tasks WHERE state IN ('running','unknown') AND lease_until<=UTC_TIMESTAMP(6) ORDER BY updated_at LIMIT 128`)
	if err != nil {
		return nil, errJournal
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) != nil {
			return nil, errJournal
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Taking ownership authorizes reconciliation only, never a second migration.
func (j *journal) claim(ctx context.Context, id, owner string) (*task, error) {
	err := j.change(ctx, id, "claimed", `UPDATE osc_tasks SET owner=?,epoch=epoch+1,state='unknown',lease_until=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(6)),updated_at=UTC_TIMESTAMP(6)
	 WHERE job_id=? AND state IN ('running','unknown') AND lease_until<=UTC_TIMESTAMP(6)`, owner, leaseSeconds, id)
	if err != nil {
		return nil, errJournal
	}
	return j.get(ctx, id)
}
