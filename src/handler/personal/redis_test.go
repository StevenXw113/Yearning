package personal

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/model"

	"github.com/redis/go-redis/v9"
	"github.com/vmihailenco/msgpack/v5"
)

// 结果转换：Redis 的返回值形态比 SQL / Mongo 都杂，逐个形态钉住
func TestRedisQueryShapes(t *testing.T) {
	// 标量字符串（GET）：键名 + 值两列，只看 value 不知道查的是哪个键
	q := redisQuery("GET", []string{"GET", "k"}, "alice", "")
	if len(q.Field) != 2 || q.Field[0]["title"] != "key" || q.Field[1]["title"] != "value" {
		t.Fatalf("GET 应 key/value 两列: %v", q.Field)
	}
	if len(q.Data) != 1 || q.Data[0]["key"] != "k" || q.Data[0]["value"] != "alice" {
		t.Fatalf("标量值不对: %v", q.Data)
	}
	// MySQL 模板对首列做 fixed 处理，Redis 侧保持一致
	if q.Field[0]["fixed"] != "left" {
		t.Errorf("首列应 fixed=left: %v", q.Field[0])
	}
	if q.Field[0]["width"] != 200 {
		t.Errorf("列宽应与 SQL 侧一致(200): %v", q.Field[0]["width"])
	}
	// 无键命令保持单列
	q = redisQuery("DBSIZE", []string{"DBSIZE"}, int64(2), "")
	if len(q.Field) != 1 || q.Field[0]["title"] != "value" {
		t.Errorf("DBSIZE 应只有 value 列: %v", q.Field)
	}

	// 标量整型（DBSIZE）
	q = redisQuery("DBSIZE", []string{"DBSIZE"}, int64(6), "")
	if q.Data[0]["value"] != "6" {
		t.Errorf("整型应转字符串: %v", q.Data[0])
	}

	// nil：键不存在
	q = redisQuery("GET", []string{"GET", "missing"}, nil, "")
	if !strings.Contains(q.Data[0]["value"].(string), "nil") {
		t.Errorf("nil 应有可读展示: %v", q.Data[0])
	}

	// 一维数组（LRANGE）：index / value 两列
	q = redisQuery("LRANGE", []string{"LRANGE", "l", "0", "-1"}, []interface{}{"a", "b"}, "")
	if len(q.Field) != 2 || q.Field[0]["title"] != "index" || q.Field[1]["title"] != "value" {
		t.Fatalf("数组应 index/value 两列: %v", q.Field)
	}
	if len(q.Data) != 2 || q.Data[1]["value"] != "b" {
		t.Fatalf("数组行不对: %v", q.Data)
	}

	// HGETALL：返回的是 field,value 交替，应转成两列（而不是当成普通数组）
	q = redisQuery("HGETALL", []string{"HGETALL", "h"}, []interface{}{"name", "alice", "age", "30"}, "")
	if q.Field[0]["title"] != "field" || q.Field[1]["title"] != "value" {
		t.Fatalf("HGETALL 应 field/value 两列: %v", q.Field)
	}
	if len(q.Data) != 2 || q.Data[0]["field"] != "name" || q.Data[1]["value"] != "30" {
		t.Fatalf("HGETALL 行不对: %v", q.Data)
	}

	// HGETALL 的真实返回形态：go-redis 的 Do 给的是 map[interface{}]interface{}
	q = redisQuery("HGETALL", []string{"HGETALL", "h"},
		map[interface{}]interface{}{"name": "alice", "age": "30"}, "")
	if q.Field[0]["title"] != "field" || q.Field[1]["title"] != "value" {
		t.Fatalf("HGETALL(map[interface{}]) 应 field/value 两列: %v", q.Field)
	}
	if len(q.Data) != 2 || q.Data[0]["field"] != "age" || q.Data[1]["value"] != "alice" {
		t.Fatalf("HGETALL(map[interface{}]) 行不对（应按字段名排序）: %v", q.Data)
	}

	// map[string]string 这条路径也保留
	q = redisQuery("HGETALL", []string{"HGETALL", "h"}, map[string]string{"name": "alice", "age": "30"}, "")
	if q.Field[0]["title"] != "field" || q.Field[1]["title"] != "value" {
		t.Fatalf("HGETALL(map) 应 field/value 两列: %v", q.Field)
	}
	if len(q.Data) != 2 || q.Data[0]["field"] != "age" || q.Data[1]["value"] != "alice" {
		t.Fatalf("HGETALL(map) 行不对（应按字段名排序）: %v", q.Data)
	}

	// SCAN：游标 + 键列表，按键逐行展开（不再是 index/value 两行 + JSON）
	q = redisQuery("SCAN", []string{"SCAN", "0"}, []interface{}{"17", []interface{}{"k1", "k2"}}, "")
	if q.Field[0]["title"] != "cursor" || q.Field[1]["title"] != "key" {
		t.Fatalf("SCAN 应 cursor/key 两列: %v", q.Field)
	}
	if len(q.Data) != 2 || q.Data[0]["key"] != "k1" || q.Data[1]["key"] != "k2" || q.Data[0]["cursor"] != "17" {
		t.Fatalf("SCAN 应按键逐行展开: %v", q.Data)
	}

	// MGET：值与参数里的键一一对应
	q = redisQuery("MGET", []string{"MGET", "a", "b"}, []interface{}{"1", nil}, "")
	if q.Field[0]["title"] != "key" || q.Field[1]["title"] != "value" {
		t.Fatalf("MGET 应 key/value 两列: %v", q.Field)
	}
	if len(q.Data) != 2 || q.Data[0]["key"] != "a" || q.Data[0]["value"] != "1" || q.Data[1]["key"] != "b" {
		t.Fatalf("MGET 行不对: %v", q.Data)
	}
}

// 「查看数据」按类型选命令：Redis 没有一条命令能读所有类型，选错就是 WRONGTYPE
func TestRedisPreviewSQL(t *testing.T) {
	cases := map[string]string{
		"string": "GET k",
		"hash":   "HSCAN k 0 COUNT 100",
		"list":   "LRANGE k 0 99",
		"set":    "SSCAN k 0 COUNT 100",
		"zset":   "ZRANGE k 0 99 WITHSCORES",
		"stream": "XRANGE k - + COUNT 20",
		"none":   "",
	}
	for typ, want := range cases {
		if got := redisPreviewSQL(typ, "k"); got != want {
			t.Errorf("类型 %s 的命令 = %q, want %q", typ, got, want)
		}
	}
}

// 脱敏按**键名**判定：Redis 的值没有「字段名」，只能以键为粒度
func TestRedisQueryInsulate(t *testing.T) {
	q := redisQuery("GET", []string{"GET", "user:email"}, "a@b.com", "email")
	if q.Data[0]["value"] == "a@b.com" {
		t.Error("键名命中脱敏词表时值应被替换")
	}

	// 未命中的键不动
	q = redisQuery("GET", []string{"GET", "user:1"}, "alice", "email")
	if q.Data[0]["value"] != "alice" {
		t.Errorf("未命中不应替换: %v", q.Data[0])
	}

	// 词表大小写不敏感（与 SQL 侧 lowerList 的口径一致）
	q = redisQuery("GET", []string{"GET", "user:EMAIL"}, "a@b.com", "Email")
	if q.Data[0]["value"] == "a@b.com" {
		t.Error("脱敏词表应大小写不敏感")
	}
}

// 超长值不往前端发：与 SQL 侧对 BLOB 的处理一致
func TestRedisDisplayBlobGuard(t *testing.T) {
	big := strings.Repeat("x", BUF+10)
	got := redisDisplay(big)
	if got == big {
		t.Error("超过 BUF 的值应替换为不可展示提示")
	}
	if redisDisplay("short") != "short" {
		t.Error("正常长度不该被替换")
	}
}

// 查询页只能执行只读命令：写命令必须在建连之前就被拒绝
// （getClient 传 nil —— 如果校验没拦住，这里会 panic 而不是断言失败）
func TestRunRedisCommandRejectsWrites(t *testing.T) {
	nilClient := func(int) (model.RedisConn, error) { return nil, nil }
	for _, cmd := range []string{"SET k v", "DEL k", "FLUSHALL", "KEYS *", "HSET h f v"} {
		if _, err := runRedisCommand(nilClient, "db0", cmd, ""); err == nil {
			t.Errorf("runRedisCommand(%q) 应被拒绝", cmd)
		}
	}
	// 空命令同样是用法错误
	if _, err := runRedisCommand(nilClient, "db0", "  ", ""); err == nil {
		t.Error("空命令应报错")
	}
}

func TestRedisQueryRejectsInvalidSchemaAndSubcommandsBeforeConnecting(t *testing.T) {
	connected := false
	getClient := func(int) (model.RedisConn, error) { connected = true; return nil, errors.New("must not connect") }
	for _, schema := range []string{"", "5", "garbage", "db-1", "db1x"} {
		connected = false
		if _, err := runRedisCommand(getClient, schema, "GET k", ""); err == nil || connected {
			t.Errorf("invalid schema %q reached client: %v", schema, err)
		}
	}
	for _, line := range []string{"MEMORY PURGE", "MEMORY DOCTOR", "SLOWLOG RESET", "LATENCY RESET", "GET k extra", "OBJECT mystery k"} {
		connected = false
		if _, err := runRedisCommand(getClient, "db0", line, ""); err == nil || connected {
			t.Errorf("unsafe command %q reached client", line)
		}
	}
}

// 集成测试：需要真实实例，未设置 REDIS_TEST_ADDR 时跳过
func TestRedisQueryIntegration(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("未设置 REDIS_TEST_ADDR，跳过集成测试")
	}
	client := redis.NewClient(&redis.Options{Addr: addr, Password: os.Getenv("REDIS_TEST_PASS")})
	defer func() { _ = client.Close() }()
	ctx := context.Background()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("连接 %s 失败: %v", addr, err)
	}
	// 只读命令走通，且结果能被转成表格
	for _, cmd := range []string{"PING", "DBSIZE", "SCAN 0 MATCH yrn:test:* COUNT 10"} {
		q, err := runRedisCommand(func(int) (model.RedisConn, error) { return client, nil }, "db0", cmd, "")
		if err != nil {
			t.Errorf("runRedisCommand(%q) 失败: %v", cmd, err)
			continue
		}
		if len(q.Field) == 0 {
			t.Errorf("runRedisCommand(%q) 应产出列定义", cmd)
		}
	}
	// 写命令即使能连上也必须被拦
	if _, err := runRedisCommand(func(int) (model.RedisConn, error) { return client, nil }, "db0", "SET yrn:test:x 1", ""); err == nil {
		t.Error("写命令应被拒绝")
	}
}

// Budget failures must precede even acquiring a client.
func TestRedisQueryBudgetRejectsBeforeConnecting(t *testing.T) {
	budget := redisQueryBudget{MaxRows: 3, MaxBytes: 1024, Timeout: time.Second}
	for _, line := range []string{"MGET a b c d", "LRANGE k 0 -1", "LRANGE k 0 3", "ZRANGE k 0 9223372036854775807 WITHSCORES", "HGETALL k", "SMEMBERS k", "ZRANGE k -2 1", "ZRANGEBYSCORE k -inf +inf", "SCAN 0 COUNT 4", "XREAD STREAMS k 0", "XREAD COUNT 2 STREAMS k k 0 0", "ECHO " + strings.Repeat("x", 1025)} {
		t.Run(line, func(t *testing.T) {
			called := false
			_, err := runRedisCommandWithBudget(func(int) (model.RedisConn, error) { called = true; return nil, errors.New("must not connect") }, "db0", line, "", budget)
			if err == nil || called {
				t.Fatalf("budget failed to prevent connection: %v, called=%v", err, called)
			}
		})
	}
}

type redisBudgetClient struct {
	model.RedisConn
	run func(context.Context, ...interface{}) *redis.Cmd
}

func (c redisBudgetClient) Do(ctx context.Context, args ...interface{}) *redis.Cmd {
	return c.run(ctx, args...)
}

func TestRedisQueryBudgetBoundsExecutionAndReply(t *testing.T) {
	b := redisQueryBudget{MaxRows: 2, MaxBytes: 4096, Timeout: 200 * time.Millisecond}
	tests := []struct {
		line    string
		reply   interface{}
		wantErr bool
	}{
		{"LRANGE k 0 1", []interface{}{"a", "b"}, false},
		{"GET k", strings.Repeat("x", 4097), true},
		{"SCAN 0", []interface{}{"9", []interface{}{"a", "b", "c"}}, true},
		{"GET k", "short", false},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			called := false
			client := redisBudgetClient{run: func(ctx context.Context, args ...interface{}) *redis.Cmd {
				called = true
				deadline, ok := ctx.Deadline()
				if !ok || time.Until(deadline) > b.Timeout || time.Until(deadline) <= 0 {
					t.Fatalf("query deadline missing: %v", deadline)
				}
				if tt.line == "SCAN 0" && (len(args) != 4 || args[2] != "COUNT" || args[3] != "2") {
					t.Fatalf("SCAN admission must supply COUNT: %v", args)
				}
				return redis.NewCmdResult(tt.reply, nil)
			}}
			q, err := runRedisCommandWithBudget(func(int) (model.RedisConn, error) { return client, nil }, "db0", tt.line, "", b)
			if !called || (err != nil) != tt.wantErr {
				t.Fatalf("called=%v result=%v error=%v", called, q, err)
			}
		})
	}
}

func TestRedisQueryBudgetConfiguration(t *testing.T) {
	t.Setenv("YEARNING_REDIS_QUERY_MAX_ROWS", "2")
	t.Setenv("YEARNING_REDIS_QUERY_MAX_BYTES", "4096")
	t.Setenv("YEARNING_REDIS_QUERY_TIMEOUT_MS", "150")
	called := false
	_, err := runRedisCommand(func(int) (model.RedisConn, error) { called = true; return nil, errors.New("unexpected") }, "db0", "MGET a b c", "")
	if err == nil || called {
		t.Fatalf("configured row ceiling ignored: %v", err)
	}
	for _, pair := range [][2]string{{"YEARNING_REDIS_QUERY_MAX_ROWS", "0"}, {"YEARNING_REDIS_QUERY_MAX_BYTES", "-1"}, {"YEARNING_REDIS_QUERY_TIMEOUT_MS", "30001"}} {
		old := os.Getenv(pair[0])
		t.Setenv(pair[0], pair[1])
		if _, err := loadRedisQueryBudget(); err == nil {
			t.Errorf("invalid config accepted: %v", pair)
		}
		t.Setenv(pair[0], old)
	}
}

func TestRedisPreviewQuotesAndBoundsKeys(t *testing.T) {
	if got := redisPreviewSQL("hash", "two keys"); got != `HSCAN "two keys" 0 COUNT 100` {
		t.Fatalf("unsafe preview: %s", got)
	}
}

func TestRedisQueryScanPairBudgetBeforeConnecting(t *testing.T) {
	b := redisQueryBudget{MaxRows: 3, MaxBytes: 4096, Timeout: time.Second}
	for _, line := range []string{"HSCAN h 0 COUNT 2", "ZSCAN z 0 COUNT 2"} {
		t.Run(line, func(t *testing.T) {
			connected := false
			_, err := runRedisCommandWithBudget(func(int) (model.RedisConn, error) {
				connected = true
				return nil, errors.New("must not connect")
			}, "db0", line, "", b)
			if err == nil || connected {
				t.Fatalf("paired scan exceeded row budget before connection: err=%v connected=%v", err, connected)
			}
		})
	}
	for _, tc := range []struct{ line, count string }{
		{"HSCAN h 0", "1"},
		{"ZSCAN z 0", "1"},
		{"HSCAN h 0 NOVALUES", "3"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			client := redisBudgetClient{run: func(ctx context.Context, args ...interface{}) *redis.Cmd {
				if args[len(args)-2] != "COUNT" || args[len(args)-1] != tc.count {
					t.Fatalf("scan COUNT not adjusted for reply width: %v", args)
				}
				return redis.NewCmdResult([]interface{}{"0", []interface{}{}}, nil)
			}}
			if _, err := runRedisCommandWithBudget(func(int) (model.RedisConn, error) { return client, nil }, "db0", tc.line, "", b); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRedisQueryHashScanPreservesSensitiveFieldMasking(t *testing.T) {
	q := redisQuery("HSCAN", []string{"HSCAN", "profile", "0", "COUNT", "2"}, []interface{}{"0", []interface{}{"email", "secret@example.com", "name", "alice"}}, "email")
	if len(q.Data) != 4 || q.Data[0]["field"] != "email" || q.Data[1]["field"] == "secret@example.com" || q.Data[3]["field"] != "alice" {
		t.Fatalf("HSCAN must mask sensitive field values and preserve other fields: %v", q.Data)
	}
	q = redisQuery("HSCAN", []string{"HSCAN", "user:email", "0", "COUNT", "1"}, []interface{}{"0", []interface{}{"address", "secret@example.com"}}, "email")
	if len(q.Data) != 2 || q.Data[1]["field"] == "secret@example.com" {
		t.Fatalf("HSCAN must also mask values of sensitive keys: %v", q.Data)
	}
	q = redisQuery("HSCAN", []string{"HSCAN", "profile", "0", "NOVALUES"}, []interface{}{"0", []interface{}{"email", "name"}}, "email")
	if len(q.Data) != 2 || q.Data[0]["field"] != "email" || q.Data[1]["field"] != "name" {
		t.Fatalf("HSCAN NOVALUES contains field names, not alternating values: %v", q.Data)
	}
}

func TestRedisQueryScanDeduplicatesAndRefusesCluster(t *testing.T) {
	b := redisQueryBudget{MaxRows: 2, MaxBytes: 4096, Timeout: time.Second}
	client := redisBudgetClient{run: func(context.Context, ...interface{}) *redis.Cmd {
		return redis.NewCmdResult([]interface{}{"8", []interface{}{"a", "a", "b"}}, nil)
	}}
	q, err := runRedisCommandWithBudget(func(int) (model.RedisConn, error) { return client, nil }, "db0", "SCAN 0", "", b)
	if err != nil || len(q.Data) != 2 || q.Data[0]["key"] != "a" || q.Data[1]["key"] != "b" || q.Data[0]["cursor"] != "8" {
		t.Fatalf("scan page=%v err=%v", q, err)
	}
	cluster := redis.NewClusterClient(&redis.ClusterOptions{Addrs: []string{"unreachable.invalid:6379"}})
	defer cluster.Close()
	_, err = runRedisCommandWithBudget(func(int) (model.RedisConn, error) { return cluster, nil }, "db0", "SCAN 0", "", b)
	if err == nil || !strings.Contains(err.Error(), "Cluster SCAN") {
		t.Fatalf("must refuse cluster before sending commands: %v", err)
	}
}

func TestRedisMetadataTreeAnnotations(t *testing.T) {
	nodes := redisMetadataTree(model.RedisMetadataResult{Names: []string{"key"}, Source: "cluster_scan", Truncated: true, NodesScanned: 2, NodesTotal: 2}, "Table", true)
	if len(nodes) != 1 || nodes[0]["metadata_source"] != "cluster_scan" || nodes[0]["truncated"] != true || nodes[0]["nodes_scanned"] != 2 || nodes[0]["nodes_total"] != 2 {
		t.Fatalf("metadata lost: %v", nodes)
	}
}

func TestRedisQueryConnectionReceivesDeadline(t *testing.T) {
	b := redisQueryBudget{MaxRows: 2, MaxBytes: 4096, Timeout: 100 * time.Millisecond}
	called := false
	client := redisBudgetClient{run: func(context.Context, ...interface{}) *redis.Cmd { return redis.NewCmdResult("value", nil) }}
	_, err := runRedisCommandWithContextBudget(func(ctx context.Context, _ int) (model.RedisConn, error) {
		called = true
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > b.Timeout {
			t.Fatal("connection must share the execution deadline")
		}
		return client, nil
	}, "db0", "GET k", "", b)
	if err != nil || !called {
		t.Fatalf("called=%v err=%v", called, err)
	}
}

func TestRedisQueryScanResponseFlags(t *testing.T) {
	for _, cursor := range []string{"0", "9"} {
		q := redisQuery("SCAN", []string{"SCAN", "0"}, []interface{}{cursor, []interface{}{}}, "")
		response := redisQueryResponse(q, "SCAN 0", true, 3, "")
		data, err := msgpack.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		var decoded map[string]interface{}
		if err := msgpack.Unmarshal(data, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded["cursor"] != cursor || decoded["has_more"] != (cursor != "0") || decoded["truncated"] != false || decoded["scan_page"] != true || decoded["export"] != true || decoded["results"] == nil {
			t.Fatalf("missing scan/compatible response fields: %v", decoded)
		}
	}
}
