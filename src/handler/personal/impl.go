package personal

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/metrics"
	"Yearning-go/src/model"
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
	"unsafe"
)

const (
	BUF = 1<<20 - 1
)

func bytesToString(b []byte) string {
	return *(*string)(unsafe.Pointer(&b))
}

type QueryDeal struct {
	Actor string
	Ref   struct {
		Type     int    `msgpack:"type"` //0 conn 1 close
		Sql      string `msgpack:"sql"`
		Schema   string `msgpack:"schema"`
		SourceId string `json:"source_id"`
	}
	MultiSQLRunner []MultiSQLRunner
	Audit          string
}

type MultiSQLRunner struct {
	Actor            string
	Rules            *api.AuditRole
	SQL              string
	InsulateWordList map[string]struct{}
}

type Query struct {
	Field      []map[string]interface{} `msgpack:"field"`
	Data       []map[string]interface{} `msgpack:"data"`
	NextCursor string                   `msgpack:"-" json:"-"`
}

func (q *QueryDeal) PreCheck(insulateWordList string, source *model.CoreDataSource) error {
	q.Audit = ""
	q.MultiSQLRunner = nil
	wireSource, err := calls.DataSourceToAPI(source)
	if err != nil {
		return err
	}
	client, err := calls.Client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, rules, err := factory.CheckDataSourceRuleSet(source)
	if err != nil {
		return err
	}
	rep, err := client.Query(ctx, &api.QueryRequest{
		RuleSet:          engine.AuditRoleToAPI(rules),
		Sql:              q.Ref.Sql,
		Limit:            model.GloOther.Load().Limit,
		InsulateWordList: insulateWordList,
		Kind:             wireSource.Kind,
		Schema:           q.Ref.Schema,
		Source:           wireSource,
	})
	if rep == nil || !rep.Ok {
		return calls.CombineReplyErr(rep, err)
	}
	for _, i := range rep.Records {
		for _, finding := range i.Findings {
			if finding.Action == "REQUIRE_APPROVAL" {
				return errors.New("查询需专项审批，请从受控任务入口提交")
			}
		}
		rec := engine.RecordFromAPI(i)
		if rec.Error != "" && rec.Level <= 1 {
			return errors.New(rec.Error)
		}
		if rec.Error != "" {
			if q.Audit != "" {
				q.Audit += "；"
			}
			q.Audit += rec.Error
		}
		q.MultiSQLRunner = append(q.MultiSQLRunner, MultiSQLRunner{Actor: q.Actor, SQL: rec.SQL, Rules: engine.AuditRoleToAPI(rules), InsulateWordList: factory.MapOn(lowerList(rec.InsulateWordList))})
	}
	return nil
}

func (m *MultiSQLRunner) Run(db *sqlx.DB, schema string, dbType int) (result *Query, runErr error) {
	controls := dbengine.SQLQueryLimits(dbType, m.Rules)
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
		return nil, errors.New(i18n.DefaultLang.Load(i18n.ER_DATABASE_CONNECTION_FAILED))
	}
	// schema 来自 websocket 客户端，必须先校验再拼进 SQL
	if !factory.IsValidIdentifier(schema) {
		return nil, errors.New(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE))
	}
	// 会话准备与查询固定在同一连接，事务能力由对应引擎决定。
	ctx, cancelCause := context.WithCancelCause(context.Background())
	defer cancelCause(nil)
	ctx, cancel := context.WithTimeout(ctx, controls.Duration)
	defer cancel()
	kind := calls.DataSourceKind(dbType)
	if err := queryguard.Check(m.SQL, kind); err != nil {
		return nil, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stopObserver, err := dbengine.ObserveSQLQuery(ctx, dbType, db.DB, conn, m.Rules, cancelCause)
	if err != nil {
		return nil, err
	}
	defer stopObserver()
	// Rollback does not release session locks or all state changed by a view.
	// Never return a query connection with unknown session state to the pool.
	defer func() { _ = conn.Raw(func(any) error { return driver.ErrBadConn }) }()
	tx, err := dbengine.For(dbType).BeginSQLQuery(ctx, conn, schema, m.Rules)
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
	rows, err := session.QueryContext(ctx, safeSQL)

	if err != nil {
		return nil, err
	}
	metrics.QueryStatementsTotal.Inc()

	cols, err := rows.Columns()

	if err != nil {
		return nil, err
	}
	defer rows.Close()
	// 结果集必须有本地上限，远端 LIMIT 缺失时不能把整表打进内存
	limit := model.GloOther.Load().Limit
	if limit == 0 {
		limit = 1000
	}
	byteLimit := 0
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
			if budgets {
				cancel()
				return nil, errors.New("PostgresQueryRuntimeLimit：返回行数超过规则预算，已取消本次查询")
			}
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
				results[key] = i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD)
				continue
			}
			switch r := results[key].(type) {
			case []uint8:
				if len(r) > BUF {
					results[key] = i18n.DefaultLang.Load(i18n.ER_BLOB_FIELD_NOT_DISPLAYABLE)
				} else {
					switch hex.EncodeToString(r) {
					case "01":
						results[key] = "true"
					case "00":
						results[key] = "false"
					default:
						results[key] = bytesToString(r)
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
				cancel()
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

func recordQueryExecution(dbType int, start time.Time, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	}
	kind := calls.DataSourceKind(dbType)
	elapsed := time.Since(start)
	metrics.QueryExecutionsTotal.With(kind, result).Inc()
	metrics.QueryExecutionDuration.Observe(elapsed)
	if err != nil {
		slog.Warn("query_execution_completed", "engine", kind, "result", result, "duration_ms", elapsed.Milliseconds())
	} else {
		slog.Info("query_execution_completed", "engine", kind, "result", result, "duration_ms", elapsed.Milliseconds())
	}
}

// excludeFieldContext 判断结果列是否命中脱敏词表（大小写不敏感）。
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
