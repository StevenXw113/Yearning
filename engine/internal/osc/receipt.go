package osc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"engine/api"
	"engine/internal/sourceconn"
	"github.com/github/gh-ost/go/base"
)

type receipt struct {
	db                                                  *sql.DB
	lock                                                *sql.Conn
	schema, table, prefix, pending, committed, original string
}

func quote(s string) string                 { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }
func (r *receipt) name(table string) string { return quote(r.schema) + "." + quote(table) }

func openReceipt(ctx context.Context, req *api.OSCRequest) (*receipt, string, error) {
	table, _, err := Plan(req)
	if err != nil {
		return nil, "", err
	}
	src := sourceconn.FromAPI(req.Execution.Source)
	c, err := sourceconn.MySQLConnector(sourceconn.DSN{Username: src.Username, Password: src.Password, Host: src.IP, Port: src.Port, DBName: req.Execution.Order.DataBase, CA: src.CAFile, Cert: src.Cert, Key: src.KeyFile})
	if err != nil {
		return nil, "", errJournal
	}
	db := sql.OpenDB(c)
	db.SetMaxOpenConns(3)
	db.SetMaxIdleConns(1)
	r := &receipt{db: db, schema: req.Execution.Order.DataBase, table: table, prefix: "yosc_" + digest([]byte(req.JobID))[:32]}
	r.pending = "_" + r.prefix + "_pending"
	r.committed = "_" + r.prefix + "_committed"
	var uuid, version string
	var lower int
	if err = db.QueryRowContext(ctx, `SELECT @@server_uuid,@@version,@@lower_case_table_names`).Scan(&uuid, &version, &lower); err != nil || !strings.HasPrefix(version, "8.") {
		db.Close()
		return nil, "", errors.New("持久 OSC 要求 MySQL 8.x 原子 DDL")
	}
	identity := r.schema + "/" + table
	if lower != 0 {
		identity = strings.ToLower(identity)
	}
	return r, digest([]byte(uuid + "/" + identity)), nil
}

func (r *receipt) close() {
	if r.lock != nil {
		r.lock.Close()
	}
	r.db.Close()
}
func (r *receipt) acquire(ctx context.Context, target string) error {
	c, err := r.db.Conn(ctx)
	if err != nil {
		return errJournal
	}
	var acquired sql.NullInt64
	if err = c.QueryRowContext(ctx, `SELECT GET_LOCK(?,0)`, target).Scan(&acquired); err != nil || !acquired.Valid || acquired.Int64 != 1 {
		c.Close()
		return errJournal
	}
	r.lock = c
	return nil
}

var autoIncrement = regexp.MustCompile(` AUTO_INCREMENT=[0-9]+`)

func (r *receipt) schemaHash(ctx context.Context, table string) (string, error) {
	var name, ddl string
	if err := r.db.QueryRowContext(ctx, "SHOW CREATE TABLE "+r.name(table)).Scan(&name, &ddl); err != nil {
		return "", errJournal
	}
	i := strings.Index(ddl, " (")
	if i < 0 || !strings.Contains(ddl, "ENGINE=InnoDB") {
		return "", errJournal
	}
	return digest([]byte(autoIncrement.ReplaceAllString(ddl[i:], ""))), nil
}

func (r *receipt) prepare(ctx context.Context, t *task, mc *base.MigrationContext) error {
	if err := r.acquire(ctx, t.Target); err != nil {
		return err
	}
	before, err := r.schemaHash(ctx, r.table)
	if err != nil {
		return err
	}
	r.original = before
	// A task-specific namespace leaves abandoned gh-ost tables intact for inspection.
	mc.ForceTmpTableName = r.prefix
	_, err = r.db.ExecContext(ctx, "CREATE TABLE "+r.name(r.pending)+` (job_hash char(64) PRIMARY KEY, fingerprint char(64) NOT NULL, original_hash char(64) NOT NULL, expected_hash char(64) NOT NULL) ENGINE=InnoDB`)
	if err != nil {
		return errJournal
	}
	_, err = r.db.ExecContext(ctx, "INSERT INTO "+r.name(r.pending)+" VALUES (?,?,?,'')", digest([]byte(t.ID)), t.Fingerprint, before)
	if err != nil {
		return errJournal
	}
	mc.CutOverReceiptPending = r.pending
	mc.CutOverReceiptCommitted = r.committed
	return nil
}
func (r *receipt) beforeCutover(ctx context.Context, t *task, mc *base.MigrationContext) error {
	expected, err := r.schemaHash(ctx, mc.GetGhostTableName())
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, "UPDATE "+r.name(r.pending)+" SET expected_hash=? WHERE job_hash=? AND fingerprint=?", expected, digest([]byte(t.ID)), t.Fingerprint)
	if err != nil {
		return errJournal
	}
	n, err := res.RowsAffected()
	if err != nil || n > 1 {
		return errJournal
	}
	return nil
}

type targetEvidence struct {
	Committed  bool     `json:"committed"`
	TargetHash string   `json:"target_hash"`
	OldHash    string   `json:"old_hash"`
	Artifacts  []string `json:"artifacts"`
}

// A matching schema alone cannot prove that this task performed the cutover.
func (r *receipt) inspect(ctx context.Context, t *task) (string, string) {
	e := targetEvidence{}
	rows, err := r.db.QueryContext(ctx, `SELECT TABLE_NAME FROM information_schema.TABLES WHERE TABLE_SCHEMA=? AND TABLE_NAME IN (?,?,?,?,?)`, r.schema, r.pending, r.committed, "_"+r.prefix+"_gho", "_"+r.prefix+"_del", "_"+r.prefix+"_ghc")
	if err != nil {
		return "unknown", ""
	}
	seen := map[string]bool{}
	for rows.Next() {
		var n string
		if rows.Scan(&n) != nil {
			rows.Close()
			return "unknown", ""
		}
		seen[n] = true
		e.Artifacts = append(e.Artifacts, n)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return "unknown", ""
	}
	encode := func() (string, string) { b, _ := json.Marshal(e); return "unknown", string(b) }
	if seen[r.pending] || !seen[r.committed] || seen["_"+r.prefix+"_gho"] || !seen["_"+r.prefix+"_del"] {
		return encode()
	}
	var hash, fp, original, expected string
	if r.db.QueryRowContext(ctx, "SELECT job_hash,fingerprint,original_hash,expected_hash FROM "+r.name(r.committed)).Scan(&hash, &fp, &original, &expected) != nil || hash != digest([]byte(t.ID)) || fp != t.Fingerprint || expected == "" {
		return encode()
	}
	e.Committed = true
	e.TargetHash, err = r.schemaHash(ctx, r.table)
	if err != nil {
		return encode()
	}
	e.OldHash, err = r.schemaHash(ctx, "_"+r.prefix+"_del")
	if err != nil {
		return encode()
	}
	if e.TargetHash != expected || e.OldHash != original {
		return encode()
	}
	b, _ := json.Marshal(e)
	return "succeeded", string(b)
}
