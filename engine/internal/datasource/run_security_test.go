package datasource

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"engine/api"
	model "engine/internal/sourceconn"
	"errors"
	"github.com/cookieY/sqlx"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type runFixture struct {
	stage     string
	readOnly  atomic.Bool
	rollbacks atomic.Int64
}
type runConnector struct{ fixture *runFixture }

func (c runConnector) Connect(context.Context) (driver.Conn, error) {
	return &runConn{fixture: c.fixture}, nil
}
func (c runConnector) Driver() driver.Driver { return runDriver{} }

type runDriver struct{}

func (runDriver) Open(string) (driver.Conn, error) { return nil, errors.New("use connector") }

type runConn struct{ fixture *runFixture }

func (*runConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unexpected prepare") }
func (*runConn) Close() error                        { return nil }
func (*runConn) Begin() (driver.Tx, error)           { return nil, errors.New("use BeginTx") }
func (c *runConn) BeginTx(_ context.Context, opts driver.TxOptions) (driver.Tx, error) {
	c.fixture.readOnly.Store(opts.ReadOnly)
	if c.fixture.stage == "begin" {
		return nil, errors.New("begin failed")
	}
	return runTx{fixture: c.fixture}, nil
}
func (c *runConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	if c.fixture.stage == "schema" {
		return nil, errors.New("schema failed")
	}
	return driver.RowsAffected(0), nil
}
func (c *runConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(query, "pg_stat_activity") {
		return nil, errors.New("monitoring evidence unavailable")
	}
	if c.fixture.stage == "query" {
		return nil, errors.New("query failed")
	}
	return &runRows{stage: c.fixture.stage}, nil
}

type runTx struct{ fixture *runFixture }

func (runTx) Commit() error     { return errors.New("query must never commit") }
func (t runTx) Rollback() error { t.fixture.rollbacks.Add(1); return nil }

type runRows struct {
	stage string
	read  bool
	count int
}

func (*runRows) Columns() []string { return []string{"id"} }
func (*runRows) Close() error      { return nil }
func (r *runRows) Next(values []driver.Value) error {
	if r.stage == "many" {
		if r.count == 4 {
			return io.EOF
		}
		r.count++
		values[0] = int64(r.count)
		return nil
	}
	if r.stage == "rows" {
		return errors.New("rows failed")
	}
	if r.read {
		return io.EOF
	}
	r.read = true
	values[0] = int64(1)
	return nil
}

func TestPostgresQueryDisplayLimitAndRuleBudget(t *testing.T) {
	for _, tc := range []struct {
		name     string
		display  uint64
		budget   int
		rows     int
		rejected bool
	}{
		{"display", 1, 10, 1, false}, {"rule", 10, 1, 0, true}, {"equal", 1, 1, 0, true}, {"exact", 10, 4, 4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := runTestDB(&runFixture{stage: "many"})
			defer db.Close()
			result, err := (&MultiSQLRunner{Limit: tc.display, SQL: "SELECT 1", Rules: &api.AuditRole{PostgresRules: api.PostgresRules{PostgresMaxResultRows: tc.budget}}}).Run(db, "public", model.DBTypePostgreSQL)
			if tc.rejected {
				if err == nil || result != nil || !strings.Contains(err.Error(), "PostgresQueryRuntimeLimit") {
					t.Fatalf("hard budget ignored: result=%v err=%v", result, err)
				}
			} else if err != nil || result == nil || len(result.Data) != tc.rows || result.Truncated != (tc.rows < 4) {
				t.Fatalf("display result=%v err=%v", result, err)
			}
		})
	}
}
func runTestDB(f *runFixture) *sqlx.DB {
	return sqlx.NewDb(sql.OpenDB(runConnector{fixture: f}), "mysql")
}

func TestQueryReadOnlyAndFailures(t *testing.T) {
	for _, dbType := range []int{0} {
		for _, stage := range []string{"ok", "begin", "schema", "query", "rows"} {
			f := &runFixture{stage: stage}
			db := runTestDB(f)
			result, err := (&MultiSQLRunner{SQL: "SELECT 1"}).Run(db, "public", dbType)
			_ = db.Close()
			if (err == nil) != (stage == "ok") {
				t.Fatalf("stage=%s result=%v err=%v", stage, result, err)
			}
			if !f.readOnly.Load() {
				t.Fatalf("dbType=%d query used a read/write transaction", dbType)
			}
			if stage != "begin" && f.rollbacks.Load() != 1 {
				t.Fatalf("stage=%s transaction not released", stage)
			}
		}
	}
}

func TestPostgresQueryRequiresMonitoringBeforeExecution(t *testing.T) {
	f := &runFixture{stage: "ok"}
	db := runTestDB(f)
	defer db.Close()
	rules := &api.AuditRole{PostgresRules: api.PostgresRules{RuleEnabled: map[string]bool{"PostgresInstanceHealth": true}}}
	_, err := (&MultiSQLRunner{SQL: "SELECT 1", Rules: rules}).Run(db, "public", model.DBTypePostgreSQL)
	if err == nil || !strings.Contains(err.Error(), "monitoring evidence unavailable") || f.readOnly.Load() {
		t.Fatalf("query started without monitoring: err=%v started=%v", err, f.readOnly.Load())
	}
}

func TestPostgresQueryMonitoringFollowsRuleLevel(t *testing.T) {
	for _, level := range []string{"warn", "observe"} {
		f := &runFixture{stage: "ok"}
		db := runTestDB(f)
		rules := &api.AuditRole{PostgresRules: api.PostgresRules{RuleEnabled: map[string]bool{"PostgresInstanceHealth": true}, RuleLevel: map[string]string{"PostgresInstanceHealth": level}}}
		_, err := (&MultiSQLRunner{SQL: "SELECT 1", Rules: rules}).Run(db, "public", model.DBTypePostgreSQL)
		_ = db.Close()
		if err != nil || !f.readOnly.Load() {
			t.Fatalf("nonblocking monitoring level %s prevented query: %v", level, err)
		}
	}
}

func TestQueryRejectsInvalidSchemaBeforeConnecting(t *testing.T) {
	for _, schema := range []string{"", "db;DROP TABLE t", "db` UNION SELECT 1", "db\x00"} {
		db := runTestDB(&runFixture{})
		_, err := (&MultiSQLRunner{SQL: "SELECT 1"}).Run(db, schema, 0)
		if err == nil || db.Stats().OpenConnections != 0 {
			t.Errorf("invalid schema accepted: %q", schema)
		}
		_ = db.Close()
	}
	if _, err := (&MultiSQLRunner{}).Run(nil, "public", 0); err == nil {
		t.Fatal("nil database accepted")
	}
}

func TestConcurrentQueriesReleaseReadOnlyTransactions(t *testing.T) {
	f := &runFixture{stage: "ok"}
	db := runTestDB(f)
	defer db.Close()
	runner := &MultiSQLRunner{SQL: "SELECT 1"}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Go(func() {
			if _, err := runner.Run(db, "public", 0); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if !f.readOnly.Load() || f.rollbacks.Load() != 32 || db.Stats().InUse != 0 {
		t.Fatalf("transactions leaked or read/write: %d %+v", f.rollbacks.Load(), db.Stats())
	}
}

func TestSQLDisplayLimitRequiresExtraRow(t *testing.T) {
	var reply api.ReadReply
	for _, limit := range []uint64{5, 3, 4} {
		db := runTestDB(&runFixture{stage: "many"})
		result, err := (&MultiSQLRunner{SQL: "SELECT 1", Limit: limit}).Run(db, "public", 0)
		db.Close()
		if err != nil || result == nil || len(result.Data) != min(4, int(limit)) || result.Truncated != (limit < 4) {
			t.Fatalf("limit %d: result=%+v err=%v", limit, result, err)
		}
		reply.AddResult(result)
	}
	if !reply.Truncated || reply.HasMore || len(reply.Results) != 3 {
		t.Fatalf("wrong summary: %+v", reply)
	}
}
