package db

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"Yearning-go/src/model"
	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
)

// Verify SQL at the list API boundary; the harness rejects actual SQL/network I/O.
func TestFetchSourceFiltersTypedAddresses(t *testing.T) {
	for _, needle := range []string{"m2:27017", "r2:6380", "mysql.internal", "host' OR 1=1 --", ""} {
		t.Run(needle, func(t *testing.T) {
			sourceHarness(t, model.CoreDataSource{})
			type query struct {
				sql  string
				args []interface{}
			}
			var queries []query
			if err := model.DB().Callback().Query().Before("gorm:query").Register("test:capture_address_filter", func(tx *gorm.DB) {
				callbacks.BuildQuerySQL(tx)
				queries = append(queries, query{strings.Join(strings.Fields(tx.Statement.SQL.String()), " "), append([]interface{}(nil), tx.Statement.Vars...)})
			}); err != nil {
				t.Fatal(err)
			}

			encoded, err := json.Marshal(map[string]interface{}{"current": 1, "pageSize": 10, "expr": map[string]interface{}{"ip": needle, "is_query": -1}})
			if err != nil {
				t.Fatal(err)
			}
			response := sourceRequest(t, http.MethodPut, string(encoded))
			if responseCode(t, response) != 1200 {
				t.Fatalf("list failed: %s", response.Body)
			}
			if len(queries) != 2 {
				t.Fatalf("want count and paginated find, got %d", len(queries))
			}
			for _, q := range queries {
				if needle == "" {
					if strings.Contains(q.sql, " LIKE ") {
						t.Fatalf("empty address should not filter: %s", q.sql)
					}
					continue
				}
				// 只按匹配的 kind 命名空间读取地址；SQL 仍使用 ip。
				for _, fragment := range []string{
					"CASE db_type WHEN ? THEN CASE WHEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.kind')) = 'mongodb' THEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.mongodb.address')) END",
					"WHEN ? THEN CASE WHEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.kind')) = 'redis' THEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.redis.address')) END",
					"WHEN ? THEN CASE WHEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.kind')) = 'postgres' THEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.postgres.address')) END",
					"WHEN ? THEN CASE WHEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.kind')) = 'hbase' THEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.hbase.address')) END",
					"ELSE ip END LIKE ?",
				} {
					if !strings.Contains(q.sql, fragment) {
						t.Errorf("address filter missing %q: %s", fragment, q.sql)
					}
				}
				want := []interface{}{model.DBTypeMongoDB, model.DBTypeRedis, model.DBTypePostgreSQL, model.DBTypeHBase, "%" + needle + "%"}
				if len(q.args) < len(want) || !reflect.DeepEqual(q.args[:len(want)], want) {
					t.Errorf("address must be bound for count and find: got %#v, want prefix %#v", q.args, want)
				}
			}
		})
	}
}
