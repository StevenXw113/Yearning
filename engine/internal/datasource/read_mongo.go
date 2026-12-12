package datasource

import (
	"context"
	model "engine/internal/sourceconn"
	"engine/mongodb"
	"errors"
	"fmt"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"sort"
	"strconv"
	"strings"
	"time"
)

func runMongoCommand(parent context.Context, limit uint64, client *mongo.Client, schema, command, insulateWordList string) (result *Query, runErr error) {
	defer func(start time.Time) { recordQueryExecution(model.DBTypeMongoDB, start, runErr) }(time.Now())
	defer func() {
		if runErr != nil && len(lowerList(strings.Split(insulateWordList, ","))) > 0 {
			runErr = errors.New("受保护数据源查询失败，请检查命令、权限及数据类型")
		}
	}()
	if !IsValidIdentifier(schema) {
		return nil, errors.New("无效的数据库名")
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
	if limit == 0 || limit > 1000 {
		limit = 1000
	}
	cmd = boundedMongoQuery(cmd, int64(limit))
	budget := mongoBudgetValue(mongoField(cmd, "maxTimeMS"), int64(mongoCommandTimeout/time.Millisecond))
	ctx, cancel := context.WithTimeout(parent, time.Duration(budget)*time.Millisecond)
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
			query.Data = append(query.Data, map[string]interface{}{"result": "******"})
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
// int64 转成字符串以保留精度，ObjectID / 时间与嵌套文档也返回可读字符串。
func mongoDisplay(v interface{}) interface{} {
	switch x := v.(type) {
	case nil, string, bool, int32, float64:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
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
