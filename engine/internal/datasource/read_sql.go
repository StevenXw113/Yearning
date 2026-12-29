package datasource

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"engine/api"
	"engine/queryguard"
	"errors"
	"fmt"
	"github.com/cookieY/sqlx"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

const BUF = 1<<20 - 1
const mongoCommandTimeout = 60 * time.Second

type Query = api.QueryResult
type MultiSQLRunner struct {
	Context          context.Context
	Limit            uint64
	Actor            string
	Rules            *api.AuditRole
	SQL              string
	InsulateWordList map[string]struct{}
}

func wordMap(words []string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, w := range words {
		out[w] = struct{}{}
	}
	return out
}
func recordQueryExecution(dbType int, start time.Time, err error) {
	d, _ := api.EngineByDBType(dbType)
	slog.Info("query_execution_completed", "engine", d.Kind, "failed", err != nil, "duration_ms", time.Since(start).Milliseconds())
}
func (m *MultiSQLRunner) Run(db *sqlx.DB, schema string, dbType int) (result *Query, runErr error) {
	run := *m
	m = &run
	if m.Context == nil {
		m.Context = context.Background()
	}
	if m.Limit == 0 {
		m.Limit = 1000
	}
	controls := SQLQueryLimits(dbType, m.Rules)
	budgets := controls.Concurrency > 0
	if budgets {
		release, err := acquireQuerySlot(m.Actor, controls.Concurrency)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	defer func(start time.Time) { recordQueryExecution(dbType, start, runErr) }(time.Now())
	defer func() {
		if runErr != nil && len(m.InsulateWordList) > 0 {
			// Driver errors can include data values, e.g. a failed CAST of a secret.
			runErr = errors.New("受保护数据源查询失败，请检查语法、权限及数据类型")
		}
	}()
	query := new(Query)
	if db == nil {
		return nil, errors.New("数据源连接失败")
	}
	// schema 来自 websocket 客户端，必须先校验再拼进 SQL
	if !IsValidIdentifier(schema) {
		return nil, errors.New("无效的数据库或模式名")
	}
	// 会话准备与查询固定在同一连接，事务能力由对应引擎决定。
	ctx, cancelCause := context.WithCancelCause(m.Context)
	defer cancelCause(nil)
	ctx, cancel := context.WithTimeout(ctx, controls.Duration)
	defer cancel()
	descriptor, _ := api.EngineByDBType(dbType)
	kind := descriptor.Kind
	if err := queryguard.Check(m.SQL, kind); err != nil {
		return nil, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stopObserver, err := ObserveSQLQuery(ctx, dbType, db.DB, conn, m.Rules, cancelCause)
	if err != nil {
		return nil, err
	}
	defer stopObserver()
	// Rollback does not release session locks or all state changed by a view.
	// Never return a query connection with unknown session state to the pool.
	defer func() { _ = conn.Raw(func(any) error { return driver.ErrBadConn }) }()
	tx, err := For(dbType).BeginSQLQuery(ctx, conn, schema, m.Rules)
	if err != nil {
		return nil, err
	}
	var session interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	} = conn
	if tx != nil {
		defer tx.Rollback()
		session = tx
	}
	safeSQL, err := queryguard.Prepare(ctx, session, m.SQL, schema, kind)
	if err != nil {
		return nil, err
	}
	// Cancel the result stream on a budget violation, not the transaction.
	// Let the deferred rollback finish before discarding the pinned connection.
	resultCtx, stopRows := context.WithCancel(ctx)
	defer stopRows()
	rows, err := session.QueryContext(resultCtx, safeSQL)

	if err != nil {
		return nil, err
	}

	defer rows.Close()
	cols, err := rows.Columns()

	if err != nil {
		return nil, err
	}
	// 结果集必须有本地上限，远端 LIMIT 缺失时不能把整表打进内存
	limit := m.Limit
	if limit == 0 {
		limit = 1000
	}
	byteLimit := 20 << 20
	if budgets {
		rowLimit := controls.Rows
		if rowLimit == 0 {
			rowLimit = 10000
		}
		if uint64(rowLimit) < limit {
			limit = uint64(rowLimit)
		}
		byteLimit = controls.Bytes
		if byteLimit == 0 {
			byteLimit = 20 << 20
		}
	}
	resultBytes := 0
	for rows.Next() {
		if uint64(len(query.Data)) >= limit {
			if budgets && limit == uint64(controls.Rows) {
				stopRows()
				return nil, errors.New("PostgresQueryRuntimeLimit：返回行数超过规则预算，已取消本次查询")
			}
			query.Truncated = true
			break
		}
		results := make(map[string]interface{})
		if err := sqlx.MapScan(rows, results); err != nil {
			return nil, err
		}
		for key := range results {
			// Aliases, expressions and views do not carry trustworthy column provenance.
			// A configured policy therefore masks every value, regardless of its name.
			if len(m.InsulateWordList) > 0 {
				results[key] = "******"
				continue
			}
			switch r := results[key].(type) {
			case []uint8:
				if len(r) > BUF {
					results[key] = "BLOB 字段超出显示预算"
				} else {
					switch hex.EncodeToString(r) {
					case "01":
						results[key] = "true"
					case "00":
						results[key] = "false"
					default:
						results[key] = string(r)
					}
				}
			case int64:
				results[key] = strconv.FormatInt(r, 10)
			case uint64:
				results[key] = strconv.FormatUint(r, 10)
			}
		}
		if byteLimit > 0 {
			b, err := json.Marshal(results)
			if err != nil {
				return nil, err
			}
			resultBytes += len(b)
			if resultBytes > byteLimit {
				stopRows()
				return nil, errors.New("PostgresQueryRuntimeLimit：返回字节数超过规则预算，已取消本次查询")
			}
		}
		query.Data = append(query.Data, results)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}
	ele := removeDuplicateElement(cols)

	for cv := range ele {
		query.Field = append(query.Field, map[string]interface{}{"title": ele[cv], "dataIndex": ele[cv], "width": 200, "resizable": true, "ellipsis": true})
	}
	// 无结果集时 cols 为空，直接索引会 panic
	if len(query.Field) > 0 {
		query.Field[0]["fixed"] = "left"
	}
	return query, nil
}

func (m *MultiSQLRunner) excludeFieldContext(field string) bool {
	_, ok := m.InsulateWordList[strings.ToLower(field)]
	return ok
}

// lowerList 把词表统一小写并去掉空白项。
// 字段名比较统一走 strings.ToLower，词表不规范化的话，配置里写成 Phone / Email
// 就会静默不脱敏（数据源页面的「脱敏字段」是自由输入，很容易带大写）。
func lowerList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, strings.ToLower(t))
		}
	}
	return out
}

func removeDuplicateElement(addrs []string) []string {
	result := make([]string, 0, len(addrs))
	temp := map[string]struct{}{}
	idx := 0
	for _, item := range addrs {
		if _, ok := temp[item]; !ok {
			temp[item] = struct{}{}
			result = append(result, item)
		} else {
			idx++
			item += fmt.Sprintf("(%v)", idx)
			result = append(result, item)
		}
	}
	return result
}
