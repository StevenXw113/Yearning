package datasource

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	model "engine/internal/sourceconn"
	"github.com/go-sql-driver/mysql"
)

func TestMySQLObjectWorkspaceLive(t *testing.T) {
	dsn := os.Getenv("YEARNING_NATIVE_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set a disposable MySQL validation DSN")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid private DSN")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	name := fmt.Sprintf("pv003_obj_%d", time.Now().UnixNano())
	parent, child := name+"_p", name+"_c"
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE " + parent + "(a INT,b INT,PRIMARY KEY(a,b))")
	defer db.Exec("DROP TABLE " + parent)
	exec("CREATE TABLE " + child + "(id INT,a INT,b INT,v INT,PRIMARY KEY(id),CONSTRAINT uq_" + name + " UNIQUE(id,a),CONSTRAINT fk_" + name + " FOREIGN KEY(a,b) REFERENCES " + parent + "(a,b) ON UPDATE CASCADE ON DELETE RESTRICT,CONSTRAINT ck_" + name + " CHECK(v>=0))")
	defer db.Exec("DROP TABLE " + child)
	var port int
	var host string
	if _, err = fmt.Sscanf(cfg.Addr, "127.0.0.1:%d", &port); err != nil {
		t.Fatal("literal loopback fixture required")
	}
	host = "127.0.0.1"
	src := &model.CoreDataSource{IP: host, Port: port, Username: cfg.User, Password: cfg.Passwd}
	adapter := For(0)
	inspect := func(ctx context.Context, source *model.CoreDataSource, tab, text string) (*ObjectDetail, error) {
		return adapter.InspectObject(ctx, source, ObjectRequest{Database: cfg.DBName, Object: child, Tab: tab, SQL: text})
	}
	t.Run("complete_constraints", func(t *testing.T) {
		detail, err := inspect(t.Context(), src, "constraints", "")
		if err != nil {
			t.Fatal(err)
		}
		counts := map[string]int{}
		for _, row := range detail.Rows {
			kind := fmt.Sprint(row["type"])
			counts[kind]++
			if kind == "FOREIGN KEY" && (row["referenced_schema"] != cfg.DBName || row["referenced_table"] != parent || row["column_name"] != row["referenced_column"] || row["on_update"] != "CASCADE" || row["on_delete"] != "RESTRICT") {
				t.Fatalf("incomplete FK: %v", row)
			}
			if kind == "CHECK" && !strings.Contains(fmt.Sprint(row["expression"]), "v") {
				t.Fatal("missing CHECK expression")
			}
		}
		if counts["PRIMARY KEY"] != 1 || counts["UNIQUE"] != 2 || counts["FOREIGN KEY"] != 2 || counts["CHECK"] != 1 {
			t.Fatalf("constraint rows: %v", counts)
		}
	})
	t.Run("restricted_native_identity", func(t *testing.T) {
		user := "pv003_" + fmt.Sprint(time.Now().UnixNano())
		password := name + "_password"
		exec("CREATE USER '" + user + "'@'%' IDENTIFIED BY '" + password + "'")
		defer db.Exec("DROP USER '" + user + "'@'%'")
		exec("GRANT SELECT ON `" + cfg.DBName + "`." + child + " TO '" + user + "'@'%'")
		limited := *src
		limited.Username = user
		limited.Password = password
		for _, tab := range []string{"fields", "indexes", "definition", "constraints", "overview", "plan"} {
			detail, err := inspect(t.Context(), &limited, tab, "SELECT id FROM "+child+" WHERE id=1")
			if err != nil || detail == nil {
				t.Fatalf("allowed %s failed: %v", tab, err)
			}
		}
		if _, err := adapter.InspectObject(t.Context(), &limited, ObjectRequest{Database: cfg.DBName, Object: parent, Tab: "fields"}); err == nil {
			t.Fatal("restricted identity read unauthorized table")
		}
		for _, text := range []string{"UPDATE " + child + " SET v=1 WHERE id=1", "SELECT 1;SELECT 2", "EXPLAIN ANALYZE SELECT 1"} {
			if _, err := inspect(t.Context(), &limited, "plan", text); err == nil {
				t.Fatal("unsafe plan accepted")
			}
		}
	})
	t.Run("metadata_row_boundary", func(t *testing.T) {
		for _, n := range []int{499, 500, 501} {
			rows, err := db.Query(fmt.Sprintf("WITH RECURSIVE n AS (SELECT 1 AS i UNION ALL SELECT i+1 FROM n WHERE i<%d) SELECT i FROM n", n))
			if err != nil {
				t.Fatal(err)
			}
			detail, err := scanObjectRows(rows)
			if err != nil || len(detail.Rows) != min(n, 500) || detail.More != (n > 500) {
				t.Fatalf("metadata boundary %d: %v", n, err)
			}
		}
	})
	t.Run("cancel_inflight_plan", func(t *testing.T) {
		lock, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		if _, err = lock.ExecContext(t.Context(), "LOCK TABLES "+child+" WRITE"); err != nil {
			t.Fatal(err)
		}
		defer lock.ExecContext(context.Background(), "UNLOCK TABLES")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { _, err := inspect(ctx, src, "plan", "SELECT id FROM "+child+" WHERE id=1"); done <- err }()
		deadline := time.Now().Add(10 * time.Second)
		for {
			var n int
			if err := db.QueryRow("SELECT COUNT(*) FROM information_schema.PROCESSLIST WHERE ID<>CONNECTION_ID() AND STATE='Waiting for table metadata lock' AND INFO LIKE ?", "%"+child+"%").Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("plan never reached real metadata lock")
			}
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("canceled plan succeeded")
			}
		case <-time.After(time.Second):
			t.Fatal("native plan ignored cancellation")
		}
	})
}
