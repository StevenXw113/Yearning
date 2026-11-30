package personal

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/metrics"
	"Yearning-go/src/model"
	"context"
	"database/sql"
	"encoding/hex"
	"engine/api"
	"errors"
	"fmt"
	"github.com/cookieY/sqlx"
	"github.com/cookieY/yee/logger"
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
	Ref struct {
		Type     int    `msgpack:"type"` //0 conn 1 close
		Sql      string `msgpack:"sql"`
		Schema   string `msgpack:"schema"`
		SourceId string `json:"source_id"`
	}
	MultiSQLRunner []MultiSQLRunner
}

type MultiSQLRunner struct {
	SQL              string
	InsulateWordList map[string]struct{}
}

type Query struct {
	Field []map[string]interface{} `msgpack:"field"`
	Data  []map[string]interface{} `msgpack:"data"`
}

func (q *QueryDeal) PreCheck(insulateWordList string, source *model.CoreDataSource) error {
	client, err := calls.Client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rep, err := client.Query(ctx, &api.QueryRequest{
		Sql:              q.Ref.Sql,
		Limit:            model.GloOther.Load().Limit,
		InsulateWordList: insulateWordList,
		// 方言：PostgreSQL 走 PostgreSQL 解析器，mysql/mongo/redis 由引擎按 kind 分流（此处主要修正 PostgreSQL 预检）
		Kind:   calls.DataSourceKind(source.DBType),
		Schema: q.Ref.Schema,
		Source: &api.DataSource{SourceID: source.SourceId, Connection: source.Connection, Kind: calls.DataSourceKind(source.DBType), Ip: source.IP, Port: int32(source.Port), Username: source.Username, Password: enc.Decrypt(model.C.General.SecretKey, source.Password), Ca: source.CAFile, Cert: source.Cert, Key: source.KeyFile},
	})
	if rep == nil || !rep.Ok {
		return calls.CombineReplyErr(rep, err)
	}
	for _, i := range rep.Records {
		rec := engine.RecordFromAPI(i)
		if rec.Error != "" {
			return errors.New(rec.Error)
		}
		q.MultiSQLRunner = append(q.MultiSQLRunner, MultiSQLRunner{SQL: rec.SQL, InsulateWordList: factory.MapOn(lowerList(rec.InsulateWordList))})
	}
	return nil
}

func (m *MultiSQLRunner) Run(db *sqlx.DB, schema string, dbType int) (*Query, error) {
	query := new(Query)
	if db == nil {
		return nil, errors.New(i18n.DefaultLang.Load(i18n.ER_DATABASE_CONNECTION_FAILED))
	}
	// schema 来自 websocket 客户端，必须先校验再拼进 SQL
	if !factory.IsValidIdentifier(schema) {
		return nil, errors.New(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE))
	}
	// 切库：MySQL 用 use，PostgreSQL 用 SET search_path（PostgreSQL 的「库」映射为 schema）。
	// 两者都是会话状态，必须与查询落在同一条连接上：database/sql 池上直接 Exec
	// 只影响当时那条连接，断线重连/换连接后会话状态丢失，查询会落到错误的库。
	// 这里用事务把「切库 + 查询」钉在同一条连接上，查询结束随 Rollback 释放。
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var tx *sqlx.Tx
	var err error
	if dbType == model.DBTypePostgreSQL {
		tx, err = db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})
	} else {
		tx, err = db.BeginTxx(ctx, nil)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if dbType == model.DBTypePostgreSQL {
		_, err = tx.ExecContext(ctx, fmt.Sprintf(`SET LOCAL search_path TO "%s"`, factory.EscapePostgreSQLIdentifier(schema)))
	} else {
		_, err = tx.Exec(fmt.Sprintf("use `%s`", factory.EscapeIdentifier(schema)))
	}
	if err != nil {
		// 切库失败继续查会查到默认库的数据，必须中止（schema 已通过标识符校验，非空）
		logger.LogCreator().Error(err)
		return nil, err
	}
	rows, err := tx.QueryxContext(ctx, m.SQL)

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
	for rows.Next() {
		if uint64(len(query.Data)) >= limit {
			break
		}
		results := make(map[string]interface{})
		if err := rows.MapScan(results); err != nil {
			return nil, err
		}
		for key := range results {
			// 脱敏优先于类型处理：命中脱敏字段就直接替换，不再看它是什么类型。
			// 逐个类型分支判断会漏掉 float / 时间 / 布尔 / NULL 等类型（原实现只覆盖了
			// []uint8、int64、uint64），那等于把敏感值原样发给前端。
			if m.excludeFieldContext(key) {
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
