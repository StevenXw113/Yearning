package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"engine/internal/sqltext"

	mysql "github.com/go-sql-driver/mysql"
)

// The fake accepts only the session read; any attempted DDL fails the test.
type timestampConnector struct {
	value bool
	err   error
	reads int
}

func (c *timestampConnector) Connect(context.Context) (driver.Conn, error) {
	return timestampConn{c}, nil
}
func (c *timestampConnector) Driver() driver.Driver { return timestampDriver{c} }

type timestampDriver struct{ c *timestampConnector }

func (d timestampDriver) Open(string) (driver.Conn, error) { return timestampConn{d.c}, nil }

type timestampConn struct{ c *timestampConnector }

func (timestampConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (timestampConn) Close() error              { return nil }
func (timestampConn) Begin() (driver.Tx, error) { return nil, errors.New("unexpected transaction") }
func (c timestampConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if query != "SELECT @@SESSION.explicit_defaults_for_timestamp" {
		return nil, fmt.Errorf("unexpected SQL: %s", query)
	}
	c.c.reads++
	if c.c.err != nil {
		return nil, c.c.err
	}
	return &timestampRows{value: c.c.value}, nil
}

type timestampRows struct {
	value bool
	done  bool
}

func (*timestampRows) Columns() []string { return []string{"explicit_defaults_for_timestamp"} }
func (*timestampRows) Close() error      { return nil }
func (r *timestampRows) Next(values []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	values[0] = r.value
	return nil
}

func TestMySQLTimestampDefaults(t *testing.T) {
	for _, on := range []bool{false, true} {
		for _, tc := range []struct {
			name, text    string
			blocked, read bool
		}{
			{"implicit", "CREATE TEMPORARY TABLE t (modified_time TIMESTAMP DEFAULT NULL)", !on, true},
			{"nullable", "CREATE TABLE t (modified_time TIMESTAMP NULL DEFAULT NULL)", false, false},
			{"not-null", "CREATE TABLE t (modified_time TIMESTAMP NOT NULL DEFAULT NULL)", true, false},
			{"inline-primary", "CREATE TABLE t (modified_time TIMESTAMP PRIMARY KEY DEFAULT NULL)", true, false},
			{"precision", "create table `t` (`modified_time` timestamp(6) /* c */ default null)", !on, true},
			{"add", "ALTER TABLE t ADD COLUMN modified_time TIMESTAMP DEFAULT NULL", !on, true},
			{"modify", "ALTER TABLE t MODIFY COLUMN modified_time TIMESTAMP DEFAULT NULL", !on, true},
			{"change", "ALTER TABLE t CHANGE COLUMN old_time modified_time TIMESTAMP DEFAULT NULL", !on, true},
			{"multiple", "CREATE TABLE t (a TIMESTAMP DEFAULT NULL,b TIMESTAMP DEFAULT NULL)", !on, true},
			{"expression", "CREATE TABLE t (a TIMESTAMP DEFAULT (NULL + 0))", false, false},
			{"datetime", "CREATE TABLE t (a DATETIME DEFAULT NULL)", false, false},
			{"quoted-keywords", "CREATE TABLE t (`TIMESTAMP` VARCHAR(32) DEFAULT 'DEFAULT NULL')", false, false},
			{"select", "SELECT 'TIMESTAMP DEFAULT NULL'", false, false},
		} {
			t.Run(fmt.Sprintf("on=%v/%s", on, tc.name), func(t *testing.T) {
				connector := &timestampConnector{value: on}
				db := sql.OpenDB(connector)
				defer db.Close()
				conn, err := db.Conn(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				err = validateMySQLTimestampDefaults(t.Context(), conn, tc.text, sqltext.Options{Dialect: sqltext.MySQL})
				if (err != nil) != tc.blocked {
					t.Fatalf("blocked=%v error=%v", tc.blocked, err)
				}
				if tc.blocked {
					var native *mysql.MySQLError
					if !errors.As(err, &native) || native.Number != 1067 {
						t.Fatalf("lost MySQL error: %v", err)
					}
				}
				want := 0
				if tc.read {
					want = 1
				}
				if connector.reads != want {
					t.Fatalf("session reads=%d want=%d", connector.reads, want)
				}
			})
		}
	}
	t.Run("session-read-failure", func(t *testing.T) {
		cause := errors.New("session unavailable")
		connector := &timestampConnector{err: cause}
		db := sql.OpenDB(connector)
		defer db.Close()
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		err = validateMySQLTimestampDefaults(t.Context(), conn, "CREATE TABLE t (a TIMESTAMP DEFAULT NULL)", sqltext.Options{Dialect: sqltext.MySQL})
		if !errors.Is(err, cause) || !strings.Contains(err.Error(), "explicit_defaults_for_timestamp") {
			t.Fatalf("session failure not blocked: %v", err)
		}
	})
}

func TestMySQLTimestampDefaultsLive(t *testing.T) {
	source := nativeTestSource(t, "mysql")
	db, err := mysqlPool(source, "native_audit")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var old bool
	var version string
	if err = conn.QueryRowContext(ctx, "SELECT @@SESSION.explicit_defaults_for_timestamp, VERSION()").Scan(&old, &version); err != nil {
		t.Fatal(err)
	}
	t.Log("MySQL", version)
	defer conn.ExecContext(context.Background(), fmt.Sprintf("SET SESSION explicit_defaults_for_timestamp=%v", old))
	name := fmt.Sprintf("pv_timestamp_%d", time.Now().UnixNano())
	session := &nativeSQLSession{conn: conn, options: sqltext.Options{Dialect: sqltext.MySQL}}
	for _, on := range []bool{false, true} {
		if _, err = conn.ExecContext(ctx, fmt.Sprintf("SET SESSION explicit_defaults_for_timestamp=%v", on)); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ name, definition string }{
			{"implicit", "modified_time TIMESTAMP DEFAULT NULL"},
			{"nullable", "modified_time TIMESTAMP NULL DEFAULT NULL"},
			{"not-null", "modified_time TIMESTAMP NOT NULL DEFAULT NULL"},
			{"precision", "`modified_time` timestamp(6) /* comment */ default null"},
			{"parenthesized-null", "modified_time TIMESTAMP DEFAULT (NULL)"},
			{"primary", "modified_time TIMESTAMP PRIMARY KEY DEFAULT NULL"},
			{"table-primary", "modified_time TIMESTAMP DEFAULT NULL, PRIMARY KEY(modified_time)"},
			{"nullable-primary", "modified_time TIMESTAMP NULL DEFAULT NULL, PRIMARY KEY(modified_time)"},
		} {
			for _, operation := range []string{"create", "temporary", "add", "modify", "change"} {
				if strings.Contains(tc.name, "primary") && operation != "create" && operation != "temporary" {
					continue
				}
				t.Run(fmt.Sprintf("on=%v/%s/%s", on, tc.name, operation), func(t *testing.T) {
					defer conn.ExecContext(ctx, "DROP TABLE IF EXISTS "+name)
					defer conn.ExecContext(ctx, "DROP TEMPORARY TABLE IF EXISTS "+name)
					text := "CREATE TABLE " + name + " (" + tc.definition + ")"
					switch operation {
					case "temporary":
						text = "CREATE TEMPORARY TABLE " + name + " (" + tc.definition + ")"
					case "add", "modify", "change":
						column := "modified_time"
						if operation == "change" {
							column = "old_time"
						}
						if _, err := conn.ExecContext(ctx, "CREATE TEMPORARY TABLE "+name+" (id INT, "+column+" TIMESTAMP NULL DEFAULT NULL)"); err != nil {
							t.Fatal(err)
						}
						text = "ALTER TABLE " + name + " MODIFY COLUMN " + tc.definition
						if operation == "add" {
							text = "ALTER TABLE " + name + " ADD COLUMN " + strings.Replace(tc.definition, "modified_time", "added_time", 1)
						}
						if operation == "change" {
							text = "ALTER TABLE " + name + " CHANGE COLUMN old_time " + tc.definition
						}
					}
					auditErr := session.validate(ctx, text)
					// A SELECT confirms the preflight did not create or alter the object.
					probe := "SELECT * FROM " + name
					if operation == "add" {
						probe = "SELECT added_time FROM " + name
					}
					if operation == "modify" {
						probe = "SELECT id FROM " + name
					}
					if operation == "change" {
						probe = "SELECT modified_time FROM " + name
					}
					rows, probeErr := conn.QueryContext(ctx, probe)
					if rows != nil {
						rows.Close()
					}
					if operation != "modify" && probeErr == nil {
						t.Fatal("audit executed pending DDL")
					}
					_, nativeErr := conn.ExecContext(ctx, text)
					if (auditErr != nil) != (nativeErr != nil) {
						t.Fatalf("audit=%v native=%v SQL=%s", auditErr, nativeErr, text)
					}
					if nativeErr != nil {
						var e *mysql.MySQLError
						if !errors.As(nativeErr, &e) {
							t.Fatal(nativeErr)
						}
						t.Logf("native=%d audit=%v", e.Number, auditErr)
					}
				})
			}
		}
	}
}
