package personal

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"Yearning-go/src/engine"
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"engine/mongodb"

	"engine/api"

	"github.com/cookieY/yee"
	"github.com/vmihailenco/msgpack/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"golang.org/x/net/websocket"
	"io"
)

// mongoCommandTimeout 单条 Mongo 命令的超时（聚合可能较慢，比建连宽松）
const mongoCommandTimeout = 60 * time.Second

// FetchMongoDatabaseInfo 列出 Mongo 实例里的业务库（库表树第一层，契约与 MySQL 版一致）
func FetchMongoDatabaseInfo(u *model.CoreDataSource) ([]map[string]interface{}, error) {
	names, err := u.MongoDatabases()
	if err != nil {
		return nil, err
	}
	// 带上 db_type：前端左树按根节点的类型决定右键生成 SQL 还是命令 JSON
	return treeNodes(names, "Schema", false, model.DBTypeMongoDB), nil
}

// FetchMongoCollectionInfo 列出库下的集合（树第二层）。
// key 就是集合名（MySQL 版是 `db`.`table`）：前端按数据源类型生成对应的查询语句。
func FetchMongoCollectionInfo(u *model.CoreDataSource, schema string) ([]map[string]interface{}, error) {
	if !factory.IsValidIdentifier(schema) {
		return nil, errors.New(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE))
	}
	names, err := u.MongoCollections(schema)
	if err != nil {
		return nil, err
	}
	return treeNodes(names, "Table", true, model.DBTypeMongoDB), nil
}

// socketMongoResults 与 SocketQueryResults 同构的 Mongo 版本：
// 权限校验、申请校验、审计落库、消息格式都与 SQL 版保持一致，只有"执行"这步换成 Mongo 命令。
func socketMongoResults(c yee.Context, ws *websocket.Conn, u model.CoreDataSource, user string) {
	client, err := u.ConnectMongo()
	if err != nil {
		c.Logger().Error(err)
		_ = websocket.Message.Send(ws, factory.ToMsg(queryResults{Error: err.Error()}))
		return
	}
	defer func() { _ = client.Disconnect(context.Background()) }()

	var b []byte
	for {
		if err := websocket.Message.Receive(ws, &b); err != nil {
			if err != io.EOF {
				c.Logger().Error(err)
			}
			return
		}
		if string(b) == "ping" {
			_ = websocket.Message.Send(ws, factory.ToMsg(queryResults{HeartBeat: common.Pong, IsOnly: model.GloOther.Load().Query}))
			continue
		}
		msg := new(QueryDeal)
		if err := msgpack.Unmarshal(b, &msg.Ref); err != nil {
			c.Logger().Error(err)
			return
		}
		d, ok := permitSourceQueryOrder(user, u.SourceId)
		if !ok {
			_ = websocket.Message.Send(ws, factory.ToMsg(queryResults{Status: true}))
			continue
		}
		// 查询侧规则审核（引擎，可配置）：拦截级命中就不执行，提示级照常执行但留痕。
		audit, blocked := checkQuerySide(&u, msg.Ref.Schema, msg.Ref.Sql)
		if blocked != nil {
			saveQueryRecord(d, msg.Ref.Sql, u.Source, msg.Ref.Schema, 0, blocked.Error())
			_ = websocket.Message.Send(ws, factory.ToMsg(queryResults{Error: blocked.Error()}))
			continue
		}
		clock := time.Now()
		result, err := runMongoCommand(client, msg.Ref.Schema, msg.Ref.Sql, u.InsulateWordList)
		if err != nil {
			_ = websocket.Message.Send(ws, factory.ToMsg(queryResults{Error: err.Error()}))
			continue
		}
		cost := int(time.Since(clock).Seconds() * 1000)
		saveQueryRecord(d, msg.Ref.Sql, u.Source, msg.Ref.Schema, cost, audit)
		if err := websocket.Message.Send(ws, factory.ToMsg(queryResults{
			Export: d.Export == 1, Results: []*Query{result}, QueryTime: cost, Audit: audit,
		})); err != nil {
			c.Logger().Error(err)
			return
		}
	}
}

// querySideCheckTimeout 查询侧规则审核的超时（与申请页检测一致）
const querySideCheckTimeout = 30 * time.Second

// checkQuerySide 在执行查询前完成规则审核；规则加载和引擎错误均阻断取数。
// 规则集按数据源隔离：命中生产强制审核标签时规则集不可用直接阻断，
// 非生产环境按存量宽松语义在审计记录里留痕。
func checkQuerySide(source *model.CoreDataSource, schema, command string) (string, error) {
	if source == nil {
		return "", errors.New("数据源为空")
	}
	required := model.ProductionAuditRequired(source)
	_, rule, rerr := factory.CheckDataSourceRuleSet(source)
	if rerr != nil {
		return queryAuditUnavailable(required, "规则集加载失败", rerr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), querySideCheckTimeout)
	defer cancel()
	return checkQueryPolicy(ctx, source, schema, command,
		func(int) (*engine.AuditRole, error) { return rule, nil },
		func(ctx context.Context, req *api.CheckRequest) (*api.CheckReply, error) {
			client, err := calls.Client()
			if err != nil {
				return nil, err
			}
			return client.Check(ctx, req)
		})
}

func checkQueryPolicy(ctx context.Context, source *model.CoreDataSource, schema, command string,
	load func(int) (*engine.AuditRole, error), check func(context.Context, *api.CheckRequest) (*api.CheckReply, error)) (string, error) {
	if source == nil {
		return "", errors.New("数据源为空")
	}
	rule, err := load(source.RuleId)
	if err != nil {
		return "", fmt.Errorf("查询规则加载失败: %w", err)
	}
	if rule == nil {
		return "", errors.New("查询规则为空")
	}
	rep, err := check(ctx, &api.CheckRequest{
		Sql: command, Schema: schema, Source: &api.DataSource{Kind: calls.DataSourceKind(source.DBType)},
		Lang: model.C.General.Lang, RuleSet: engine.AuditRoleToAPI(rule), Mode: engine.CheckModeQuery,
	})
	if err != nil {
		return "", fmt.Errorf("查询规则审核不可用: %w", err)
	}
	if rep == nil || !rep.Ok {
		msg := "查询侧审核不通过"
		if rep != nil && rep.GetError() != "" {
			msg = rep.GetError()
		}
		return "", errors.New(msg)
	}
	var notes []string
	for _, r := range rep.Records {
		if r.GetLevel() == 1 {
			return "", errors.New("查询侧规则拦截：" + r.GetError())
		}
		if r.GetError() != "" {
			notes = append(notes, r.GetError())
		}
	}
	return strings.Join(notes, "；"), nil
}

// runMongoCommand 执行一条 MongoDB 命令并转成前端表格契约。
// 命令就是 db.runCommand 的 JSON 体（如 {"find":"users","filter":{},"limit":10}）：
// 透传命令而非自造查询语法，find / aggregate / count / distinct 等原生能力不需要额外解析器。
func runMongoCommand(client *mongo.Client, schema, command, insulateWordList string) (result *Query, runErr error) {
	defer func(start time.Time) { recordQueryExecution(model.DBTypeMongoDB, start, runErr) }(time.Now())
	defer func() {
		if runErr != nil && len(lowerList(strings.Split(insulateWordList, ","))) > 0 {
			runErr = errors.New("受保护数据源查询失败，请检查命令、权限及数据类型")
		}
	}()
	if !factory.IsValidIdentifier(schema) {
		return nil, errors.New(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE))
	}
	cmd, err := mongodb.ParseCommand(command)
	if err != nil {
		return nil, errors.New(`请填写 MongoDB 命令的 JSON，例如 {"find":"users","filter":{},"limit":10}：` + err.Error())
	}
	// 查询页的硬保底：只读命令白名单（含 aggregate 的 $out / $merge 写库阶段）。
	// 不走规则集——能在这里执行写命令，等于绕过整个工单审批链路。
	if err := mongodb.ValidateQuery(cmd); err != nil {
		return nil, err
	}
	limit := model.GloOther.Load().Limit
	if limit == 0 || limit > 1000 {
		limit = 1000
	}
	cmd = boundedMongoQuery(cmd, int64(limit))
	budget := mongoBudgetValue(mongoField(cmd, "maxTimeMS"), int64(mongoCommandTimeout/time.Millisecond))
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(budget)*time.Millisecond)
	defer cancel()
	// The driver adds maxTimeMS from the deadline; retain the user budget in
	// the context and omit the explicit field to avoid duplicate BSON fields.
	for i, field := range cmd {
		if field.Key == "maxTimeMS" {
			cmd = append(cmd[:i], cmd[i+1:]...)
			break
		}
	}
	var wire bson.Raw
	if err := client.Database(schema).RunCommand(ctx, cmd).Decode(&wire); err != nil {
		return nil, err
	}
	var raw bson.M
	if err := bson.Unmarshal(wire, &raw); err != nil {
		return nil, err
	}
	closeMongoQueryCursor(client, schema, raw)
	if len(wire) > maxMongoQueryBytes {
		return nil, errors.New("MongoDB 查询响应超过字节预算")
	}

	return mongoQueryResult(raw, limit, insulateWordList), nil
}

func mongoQueryResult(raw bson.M, limit uint64, insulateWordList string) *Query {
	// Aggregation and views can move sensitive values into arbitrary values or keys.
	// Without provenance a configured policy returns a fixed placeholder column.
	if len(lowerList(strings.Split(insulateWordList, ","))) > 0 {
		query := &Query{Field: []map[string]interface{}{{"title": "result", "dataIndex": "result", "width": 200, "fixed": "left"}}}
		for range mongoRows(raw) {
			if uint64(len(query.Data)) >= limit {
				break
			}
			query.Data = append(query.Data, map[string]interface{}{"result": i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD)})
		}
		return query
	}

	query := new(Query)
	fields := make(map[string]struct{})
	for _, row := range mongoRows(raw) {
		if uint64(len(query.Data)) >= limit {
			break
		}
		out := make(map[string]interface{}, len(row))
		for k, v := range row {
			if _, ok := fields[k]; !ok {
				fields[k] = struct{}{}
				query.Field = append(query.Field, map[string]interface{}{
					"title": k, "dataIndex": k, "width": 200, "resizable": true, "ellipsis": true,
				})
			}
			out[k] = mongoDisplay(v)
		}
		query.Data = append(query.Data, out)
	}
	// Mongo 文档没有固定 schema，map 迭代顺序随机；按字段名排序让每次列序稳定
	sort.Slice(query.Field, func(i, j int) bool {
		return query.Field[i]["title"].(string) < query.Field[j]["title"].(string)
	})
	if len(query.Field) > 0 {
		query.Field[0]["fixed"] = "left"
	}
	return query
}

// mongoRows 取命令响应里的行集：cursor.firstBatch 是 find / aggregate 的结果，
// 其余命令（count、distinct、listCollections 等）把整个响应当作一行展示。
func mongoRows(raw bson.M) []bson.M {
	if cur, ok := asMap(raw["cursor"]); ok {
		if batch, ok := asSlice(cur["firstBatch"]); ok {
			rows := make([]bson.M, 0, len(batch))
			for _, item := range batch {
				if m, ok := asMap(item); ok {
					rows = append(rows, m)
				}
			}
			return rows
		}
	}
	return []bson.M{raw}
}

// asMap 兼容驱动可能给出的几种文档表示（bson.M / map / bson.D）
func asMap(v interface{}) (bson.M, bool) {
	switch x := v.(type) {
	case bson.M:
		return x, true
	case map[string]interface{}:
		return bson.M(x), true
	case bson.D:
		m := bson.M{}
		for _, e := range x {
			m[e.Key] = e.Value
		}
		return m, true
	}
	return nil, false
}

func asSlice(v interface{}) ([]interface{}, bool) {
	switch x := v.(type) {
	case bson.A:
		return x, true
	case []interface{}:
		return x, true
	}
	return nil, false
}

// mongoDisplay 把 bson 值转成前端表格能直接渲染的形式：
// 标量原样返回，ObjectID / 时间给出可读字符串，嵌套文档与数组转成扩展 JSON 文本。
func mongoDisplay(v interface{}) interface{} {
	switch x := v.(type) {
	case nil, string, bool, int32, int64, float64:
		return x
	case bson.ObjectID:
		return x.Hex()
	case bson.DateTime:
		return x.Time().Format("2006-01-02 15:04:05")
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	case []byte:
		return string(x)
	default:
		b, err := bson.MarshalExtJSON(v, false, false)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
}

func queryAuditUnavailable(required bool, stage string, err error) (string, error) {
	if err == nil {
		return "", nil
	}
	if required {
		return "", fmt.Errorf("生产数据源%s，已阻断查询：%w", stage, err)
	}
	return stage + "，未做查询侧规则审核：" + err.Error(), nil
}
