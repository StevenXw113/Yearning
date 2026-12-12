package datasource

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestMongoRows(t *testing.T) {
	// find / aggregate：取 cursor.firstBatch
	raw := bson.M{"cursor": bson.M{"firstBatch": bson.A{
		bson.M{"_id": 1, "name": "a"},
		bson.M{"_id": 2, "name": "b"},
	}}, "ok": 1}
	rows := mongoRows(raw)
	if len(rows) != 2 || rows[1]["name"] != "b" {
		t.Fatalf("firstBatch 解析失败: %v", rows)
	}

	// count / distinct 等非游标命令：整个响应当一行
	rows = mongoRows(bson.M{"n": 5, "ok": 1})
	if len(rows) != 1 || rows[0]["n"] != 5 {
		t.Fatalf("标量响应应作为单行: %v", rows)
	}

	// 驱动也可能给 bson.D 形态
	rows = mongoRows(bson.M{"cursor": bson.D{{Key: "firstBatch", Value: bson.A{bson.D{{Key: "x", Value: 1}}}}}})
	if len(rows) != 1 || rows[0]["x"] != 1 {
		t.Fatalf("bson.D 形态解析失败: %v", rows)
	}
}

func TestMongoDisplay(t *testing.T) {
	id := bson.NewObjectID()
	if got := mongoDisplay(id); got != id.Hex() {
		t.Errorf("ObjectID 应转 hex, got %v", got)
	}
	if got, ok := mongoDisplay(bson.M{"a": 1}).(string); !ok || !strings.Contains(got, `"a"`) {
		t.Errorf("嵌套文档应转 JSON 文本, got %v", got)
	}
	if got := mongoDisplay(int64(7)); got != "7" {
		t.Errorf("int64 应转为十进制字符串, got %v", got)
	}
	// Mongo 的 Date 以 UTC 存储，展示按本地时区（东八区下同一时刻是 11:04:05）
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got, want := mongoDisplay(bson.NewDateTimeFromTime(ts)), ts.Local().Format("2006-01-02 15:04:05"); got != want {
		t.Errorf("时间应按本地时区格式化, got %v want %v", got, want)
	}
}

// TestRunMongoCommandRejectsWrites 查询页的执行入口必须挡住写命令。
// 这条测试走的是**真正被调用的那个函数**，且不需要连库：
// ValidateQuery 在解析之后、用上 client 之前就返回，所以传 nil client 是安全的。
func TestRunMongoCommandRejectsWrites(t *testing.T) {
	deny := map[string]string{
		`{"delete":"users","deletes":[{"q":{"age":1},"limit":0}]}`:            "只读",
		`{"update":"users","updates":[{"q":{"_id":1},"u":{"$set":{"a":2}}}]}`: "只读",
		`{"dropDatabase":1}`: "只读",
		`{"aggregate":"users","pipeline":[{"$out":"backup"}],"cursor":{}}`:               "$out",
		`{"explain":{"aggregate":"users","pipeline":[{"$merge":"backup"}],"cursor":{}}}`: "$merge",
		`{"find":"users","filter":{"$where":"true"}}`:                                    "$where",
		`{"find":"users","filter":{"a":1,"a":2}}`:                                        "重复或大小写混淆的字段",
		`{"find":"users"} {"find":"other"}`:                                              "单个完整的 JSON 文档",
	}
	for q, want := range deny {
		_, err := runMongoCommand(context.Background(), 2, nil, "yearning_demo", q, "")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("runMongoCommand(context.Background(), 2, %s) 应报含 %q 的错误, got %v", q, want, err)
		}
	}
	// 非法库名先于一切判定被拦下
	if _, err := runMongoCommand(context.Background(), 2, nil, "bad;name", `{"find":"users"}`, ""); err == nil {
		t.Error("非法库名应报错")
	}
}

// TestMongoCommandIntegration 需要一个真实实例：
//
//	MONGO_TEST_URI='mongodb://user:pwd@host:port/?authSource=admin' MONGO_TEST_DB=admin \
//	  go test ./src/handler/personal/ -run MongoCommandIntegration -v
func TestMongoCommandIntegration(t *testing.T) {
	uri, dbName := os.Getenv("MONGO_TEST_URI"), os.Getenv("MONGO_TEST_DB")
	if uri == "" || dbName == "" {
		t.Skip("未设置 MONGO_TEST_URI / MONGO_TEST_DB，跳过集成测试")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// v2 起 Connect 不再收 ctx
	monitor := &event.CommandMonitor{Started: func(_ context.Context, e *event.CommandStartedEvent) {
		if e.DatabaseName != dbName || (e.CommandName != "find" && e.CommandName != "aggregate" && e.CommandName != "listCollections" && e.CommandName != "listIndexes" && e.CommandName != "count" && e.CommandName != "distinct") {
			return
		}
		fields, err := e.Command.Elements()
		if err != nil {
			t.Errorf("inspect query command: %v", err)
			return
		}
		n := 0
		for _, field := range fields {
			if field.Key() == "maxTimeMS" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s must contain exactly one maxTimeMS, got %d", e.CommandName, n)
		}
		if comment, ok := e.Command.Lookup("comment").StringValueOK(); ok && comment == "yearning-budget-short" {
			value, ok := e.Command.Lookup("maxTimeMS").Int64OK()
			if !ok || value <= 0 || value > 5000 {
				t.Errorf("smaller user budget lost: %d", value)
			}
		}
	}}
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetMonitor(monitor))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = client.Disconnect(cleanup)
	})

	// listCollections 是只读的非游标命令：验证 RunCommand → mongoRows → 表格契约这条链路
	q, err := runMongoCommand(context.Background(), 2, client, dbName, `{"listCollections":1}`, "")
	if err != nil {
		t.Fatalf("执行命令失败: %v", err)
	}
	if len(q.Data) == 0 {
		t.Log("empty database correctly returned an empty collection catalog")
	}
	var titles []string
	for _, f := range q.Field {
		titles = append(titles, f["title"].(string))
	}
	t.Logf("字段=%v 行数=%d", titles, len(q.Data))

	// 非法命令要报出可读原因，而不是 panic
	if _, err := runMongoCommand(context.Background(), 2, client, dbName, `not-json`, ""); err == nil {
		t.Error("非法 JSON 应报错")
	}
	if os.Getenv("YEARNING_MONGO_TEST_WRITES") != "1" {
		return
	}
	collection := "yearning_query_" + bson.NewObjectID().Hex()
	coll := client.Database(dbName).Collection(collection)
	if err := client.Database(dbName).CreateCollection(ctx, collection); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
			t.Logf("retained MongoDB query fixture collection: %s", collection)
			return
		}
		cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if err := coll.Drop(cleanup); err != nil {
			t.Errorf("query fixture cleanup failed: %v", err)
		}
	})
	if _, err := coll.InsertMany(ctx, []any{
		bson.D{{Key: "_id", Value: 1}, {Key: "email", Value: "fixture@example.test"}, {Key: "group", Value: "a"}},
		bson.D{{Key: "_id", Value: 2}, {Key: "email", Value: "fixture@example.test"}, {Key: "group", Value: "a"}},
		bson.D{{Key: "_id", Value: 3}, {Key: "email", Value: "fixture@example.test"}, {Key: "group", Value: "b"}},
	}); err != nil {
		t.Fatal(err)
	}

	t.Run("CollectionCatalogContainsFixture", func(t *testing.T) {
		q, err := runMongoCommand(context.Background(), 2, client, dbName, fmt.Sprintf(`{"listCollections":1,"filter":{"name":%q}}`, collection), "")
		if err != nil || len(q.Data) != 1 || q.Data[0]["name"] != collection {
			t.Fatalf("fixture missing from collection catalog: %v %v", q, err)
		}
	})

	t.Run("FindLimitMaskingAndFields", func(t *testing.T) {
		q, err := runMongoCommand(context.Background(), 2, client, dbName, fmt.Sprintf(`{"find":%q,"filter":{},"sort":{"_id":1},"limit":9999}`, collection), "EMAIL")
		if err != nil || len(q.Data) != 2 || len(q.Field) != 1 {
			t.Fatalf("query contract: rows/fields mismatch: %v %v", q, err)
		}
		for _, row := range q.Data {
			if row["result"] == nil || len(row) != 1 {
				t.Fatal("sensitive field was not masked")
			}
		}
		if q.Field[0]["title"] != "result" || q.Field[0]["fixed"] != "left" {
			t.Fatal("field ordering contract changed")
		}
		q, err = runMongoCommand(context.Background(), 2, client, dbName, fmt.Sprintf(`{"find":%q,"limit":1,"maxTimeMS":5000,"comment":"yearning-budget-short"}`, collection), "")
		if err != nil || len(q.Data) != 1 {
			t.Fatalf("smaller user limit lost: %v", err)
		}
	})
	t.Run("AggregateCountDistinctAndIndexes", func(t *testing.T) {
		for _, command := range []string{
			fmt.Sprintf(`{"aggregate":%q,"pipeline":[{"$sort":{"_id":1}}],"cursor":{}}`, collection),
			fmt.Sprintf(`{"count":%q,"query":{"group":"a"}}`, collection),
			fmt.Sprintf(`{"distinct":%q,"key":"group"}`, collection),
			fmt.Sprintf(`{"listIndexes":%q}`, collection),
		} {
			q, err := runMongoCommand(context.Background(), 2, client, dbName, command, "")
			if err != nil || len(q.Data) == 0 || len(q.Data) > 2 {
				t.Fatalf("read command failed: %s: %v", command, err)
			}
			if strings.Contains(command, `"count"`) && q.Data[0]["n"] != int32(2) && q.Data[0]["n"] != int64(2) {
				t.Fatalf("count result mismatch: %v", q.Data)
			}
		}
	})
	t.Run("AggregationAliasesNestedAndDynamicKeysStayMasked", func(t *testing.T) {
		for _, pipeline := range []string{
			`[{"$project":{"_id":0,"visible":"$email","nested":{"copy":"$email"}}}]`,
			`[{"$replaceWith":{"$arrayToObject":{"$map":{"input":[0],"in":{"k":"$email","v":"$group"}}}}}]`,
		} {
			command := fmt.Sprintf(`{"aggregate":%q,"pipeline":%s,"cursor":{}}`, collection, pipeline)
			q, err := runMongoCommand(context.Background(), 2, client, dbName, command, "email")
			if err != nil {
				t.Fatal("real masking aggregation failed")
			}
			encoded, _ := json.Marshal(q)
			if len(q.Data) == 0 || len(q.Field) != 1 || strings.Contains(string(encoded), "fixture@example.test") || q.Data[0]["result"] == nil {
				t.Fatal("transformed sensitive MongoDB output escaped masking")
			}
		}
	})
	t.Run("WritesAndOutputStagesHaveNoEffects", func(t *testing.T) {
		for _, command := range []string{
			fmt.Sprintf(`{"delete":%q,"deletes":[{"q":{},"limit":0}]}`, collection),
			fmt.Sprintf(`{"update":%q,"updates":[{"q":{},"u":{"$set":{"changed":true}},"multi":true}]}`, collection),
			fmt.Sprintf(`{"aggregate":%q,"pipeline":[{"$out":%q}],"cursor":{}}`, collection, collection),
			fmt.Sprintf(`{"aggregate":%q,"pipeline":[{"$merge":%q}],"cursor":{}}`, collection, collection),
		} {
			if _, err := runMongoCommand(context.Background(), 2, client, dbName, command, ""); err == nil {
				t.Fatalf("query allowed a write: %s", command)
			}
		}
		n, err := coll.CountDocuments(ctx, bson.D{})
		if err != nil || n != 3 {
			t.Fatalf("blocked query changed fixture: count=%d err=%v", n, err)
		}
		n, err = coll.CountDocuments(ctx, bson.D{{Key: "changed", Value: true}})
		if err != nil || n != 0 {
			t.Fatal("blocked update modified fixture")
		}
	})
}
