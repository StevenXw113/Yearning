package personal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"engine/rediscommand"

	"github.com/cookieY/yee"
	"github.com/redis/go-redis/v9"
	"github.com/vmihailenco/msgpack/v5"
	"golang.org/x/net/websocket"
)

// redisCommandTimeout 单条 Redis 命令的超时。
// 正常命令是毫秒级的，30 秒已相当宽裕；需要长时间执行的命令
// （KEYS 全量遍历之类）本来就被只读白名单与审核规则挡在外面。
const redisCommandTimeout = 30 * time.Second

func redisMetadataPermitted(c yee.Context, sourceID string) bool {
	user := new(factory.Token).JwtParse(c).Username
	return user != "" && sourceID != "" && permission.NewPermissionService(model.DB()).Equal(&permission.Control{
		User: user, Kind: vars.QUERY, SourceId: sourceID,
	})
}

// FetchRedisDatabaseInfo 列出 Redis 的逻辑库（db0..dbN，树的第一层）。
// 契约与 MySQL / Mongo 版一致：带上 db_type，前端据此决定右键生成什么语句。
func FetchRedisDatabaseInfo(u *model.CoreDataSource) ([]map[string]interface{}, error) {
	result, err := u.RedisDatabasesResult(context.Background())
	if err != nil {
		return nil, err
	}
	return redisMetadataTree(result, "Schema", false), nil
}

// FetchRedisKeyInfo 列出某个逻辑库里的键（树的第二层）。
//
// ⚠️ Redis 没有「表」这个概念：这一层就是**键名**，而且只取前 RedisScanLimit 条——
// 键空间可能上百万，SCAN 全量遍历既慢也没意义。前端把它当「表名」用
// （选中后生成 GET / TYPE / TTL 这类命令，工单的 table 字段存的也是键名）。
func FetchRedisKeyInfo(u *model.CoreDataSource, schema string) ([]map[string]interface{}, error) {
	db, err := rediscommand.ParseDB(schema)
	if err != nil {
		return nil, err
	}
	result, err := u.RedisScanKeysResult(context.Background(), db, "", model.RedisScanLimit)
	if err != nil {
		return nil, err
	}
	return redisMetadataTree(result, "Table", true), nil
}

func redisMetadataTree(result model.RedisMetadataResult, meta string, leaf bool) []map[string]interface{} {
	nodes := treeNodes(result.Names, meta, leaf, model.DBTypeRedis)
	for _, node := range nodes {
		node["metadata_source"] = result.Source
		node["truncated"] = result.Truncated
		node["nodes_total"] = result.NodesTotal
		node["nodes_scanned"] = result.NodesScanned
	}
	return nodes
}

// RedisKeyDetail 查询页「查看数据」的前置：键类型、TTL、大小与应执行的那条只读命令。
//
// Redis 没有表，也没有「一条命令看所有类型」的读法（GET 对 hash 直接 WRONGTYPE），
// 所以把「看这个键」翻译成一条按类型选择的命令；执行仍走查询页 WS
// （只读白名单 + 查询侧规则审核 + 审计落库），不另开结果通道。
func RedisKeyDetail(u *model.CoreDataSource, db int, key string) (map[string]interface{}, error) {
	client, err := u.ConnectRedisDB(db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = client.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), redisCommandTimeout)
	defer cancel()

	typ, err := client.Type(ctx, key).Result()
	if err != nil {
		return nil, err
	}
	detail := map[string]interface{}{
		"key":  key,
		"type": typ,
		"sql":  redisPreviewSQL(typ, key),
	}
	// 下面三项是锦上添花：托管实例可能禁用 TTL 之外的对象命令，取不到就省略
	if ttl, terr := client.TTL(ctx, key).Result(); terr == nil {
		// go-redis 用负值表示「无过期(-1) / 键不存在(-2)」，直接除会变成 0
		sec := int64(ttl / time.Second)
		if ttl < 0 {
			sec = int64(ttl)
		}
		detail["ttl"] = sec
	}
	if size, serr := client.Do(ctx, "MEMORY", "USAGE", key).Int64(); serr == nil {
		detail["size"] = size
	}
	if enc, eerr := client.ObjectEncoding(ctx, key).Result(); eerr == nil {
		detail["encoding"] = enc
	}
	return detail, nil
}

// redisPreviewSQL 按值类型选一条只读命令；none（键不存在）不生成命令。
// 集合类都带上限：查询页是同步等结果的，全量读取会拖垮连接，翻页交给用户自己写。
func redisPreviewSQL(typ, key string) string {
	key = rediscommand.Quote(key)
	switch strings.ToLower(typ) {
	case "string":
		return "GET " + key
	case "hash":
		return "HSCAN " + key + " 0 COUNT 100"
	case "list":
		return fmt.Sprintf("LRANGE %s 0 99", key)
	case "set":
		return fmt.Sprintf("SSCAN %s 0 COUNT 100", key)
	case "zset":
		return fmt.Sprintf("ZRANGE %s 0 99 WITHSCORES", key)
	case "stream":
		return fmt.Sprintf("XRANGE %s - + COUNT 20", key)
	}
	return ""
}

// socketRedisResults 与 SocketQueryResults 同构的 Redis 版本：
// 权限校验、申请校验、查询侧审核、审计落库、消息格式都与 SQL 版保持一致，
// 只有「执行」这步换成 Redis 命令，且按目标逻辑库建连。
//
// 客户端按库缓存：go-redis 是在建连时发 SELECT 的，换库必须换客户端，
// 但同一个库在一条 WS 会话里复用即可，不必每次命令都新建连接池。
func socketRedisResults(c yee.Context, ws *websocket.Conn, u model.CoreDataSource, user string) {
	clients := map[int]model.RedisConn{}
	defer func() {
		for _, cl := range clients {
			_ = cl.Close()
		}
	}()
	getClient := func(ctx context.Context, db int) (model.RedisConn, error) {
		if cl, ok := clients[db]; ok {
			return cl, nil
		}
		cl, err := u.ConnectRedisContext(ctx, db)
		if err != nil {
			return nil, err
		}
		clients[db] = cl
		return cl, nil
	}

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
		d, ok := permitQueryOrder(user)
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
		budget, err := loadRedisQueryBudget()
		if err != nil {
			_ = websocket.Message.Send(ws, factory.ToMsg(queryResults{Error: err.Error()}))
			continue
		}
		result, err := runRedisCommandWithContextBudget(getClient, msg.Ref.Schema, msg.Ref.Sql, u.InsulateWordList, budget)
		if err != nil {
			_ = websocket.Message.Send(ws, factory.ToMsg(queryResults{Error: err.Error()}))
			continue
		}
		cost := int(time.Since(clock).Seconds() * 1000)
		saveQueryRecord(d, msg.Ref.Sql, u.Source, msg.Ref.Schema, cost, audit)
		if err := websocket.Message.Send(ws, factory.ToMsg(redisQueryResponse(result, msg.Ref.Sql, d.Export == 1, cost, audit))); err != nil {
			c.Logger().Error(err)
			return
		}
	}
}

// SCAN replies expose continuation separately from truncation: successful query
// replies are never trimmed; exceeding a budget returns an error instead.
type redisQueryResults struct {
	queryResults `msgpack:",inline"`
	ScanPage     bool   `msgpack:"scan_page"`
	Cursor       string `msgpack:"cursor"`
	HasMore      bool   `msgpack:"has_more"`
	Truncated    bool   `msgpack:"truncated"`
}

func redisQueryResponse(q *Query, line string, export bool, cost int, audit string) redisQueryResults {
	response := redisQueryResults{queryResults: queryResults{Export: export, Results: []*Query{q}, QueryTime: cost, Audit: audit}}
	c, err := rediscommand.Parse(line)
	if err == nil && isScanCommand(c.Name) {
		response.ScanPage = true
		if len(q.Data) > 0 {
			response.Cursor, _ = q.Data[0]["cursor"].(string)
		}
		response.HasMore = response.Cursor != "0" && response.Cursor != ""
	}
	return response
}

// redisQueryBudget bounds admitted requests and displayed results. MaxBytes is
// checked on the received reply, not inside the driver's network decoder.
type redisQueryBudget struct {
	MaxRows  uint64
	MaxBytes int64
	Timeout  time.Duration
}

// Deployment limits are independent of the user's frontend row preference.
// Invalid configuration fails closed instead of silently disabling a limit.
func loadRedisQueryBudget() (redisQueryBudget, error) {
	b := redisQueryBudget{MaxRows: 1000, MaxBytes: 4 << 20, Timeout: redisCommandTimeout}
	if v, ok := os.LookupEnv("YEARNING_REDIS_QUERY_MAX_ROWS"); ok {
		n, err := strconv.ParseUint(v, 10, 31)
		if err != nil || n == 0 {
			return b, errors.New("invalid YEARNING_REDIS_QUERY_MAX_ROWS")
		}
		b.MaxRows = n
	}
	if v, ok := os.LookupEnv("YEARNING_REDIS_QUERY_MAX_BYTES"); ok {
		n, err := strconv.ParseInt(v, 10, 63)
		if err != nil || n <= 0 {
			return b, errors.New("invalid YEARNING_REDIS_QUERY_MAX_BYTES")
		}
		b.MaxBytes = n
	}
	if v, ok := os.LookupEnv("YEARNING_REDIS_QUERY_TIMEOUT_MS"); ok {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n <= 0 || n > 30000 {
			return b, errors.New("YEARNING_REDIS_QUERY_TIMEOUT_MS must be 1..30000")
		}
		b.Timeout = time.Duration(n) * time.Millisecond
	}
	if preferred := model.GloOther.Load().Limit; preferred > 0 && preferred < b.MaxRows {
		b.MaxRows = preferred
	}
	return b, nil
}

// runRedisCommand validates and budgets a single read before acquiring a client.
func runRedisCommand(getClient func(int) (model.RedisConn, error), schema, command, insulateWordList string) (*Query, error) {
	b, err := loadRedisQueryBudget()
	if err != nil {
		return nil, err
	}
	return runRedisCommandWithBudget(getClient, schema, command, insulateWordList, b)
}

func runRedisCommandWithBudget(getClient func(int) (model.RedisConn, error), schema, command, insulateWordList string, b redisQueryBudget) (*Query, error) {
	return runRedisCommandWithContextBudget(func(_ context.Context, db int) (model.RedisConn, error) { return getClient(db) }, schema, command, insulateWordList, b)
}

func runRedisCommandWithContextBudget(getClient func(context.Context, int) (model.RedisConn, error), schema, command, insulateWordList string, b redisQueryBudget) (*Query, error) {
	if b.MaxRows == 0 || b.MaxRows > 1<<31-1 || b.MaxBytes <= 0 || b.Timeout <= 0 || b.Timeout > redisCommandTimeout {
		return nil, errors.New("invalid Redis query budget")
	}
	if int64(len(command)) > b.MaxBytes {
		return nil, errors.New("Redis query request exceeds byte budget")
	}
	c, err := rediscommand.Parse(command)
	if err != nil {
		return nil, err
	}
	if c.Kind != rediscommand.KindQuery {
		return nil, errors.New("查询页只能执行只读命令，变更请到工单申请页提交")
	}
	db, err := rediscommand.ParseDB(schema)
	if err != nil {
		return nil, err
	}
	args, err := budgetRedisRead(c, b)
	if err != nil {
		return nil, err
	}
	// Include RESP argument framing in the request-byte admission check.
	bytes := int64(32)
	for _, a := range args {
		if int64(len(a))+32 > b.MaxBytes-bytes {
			return nil, errors.New("Redis query request exceeds byte budget")
		}
		bytes += int64(len(a)) + 32
	}
	ctx, cancel := context.WithTimeout(context.Background(), b.Timeout)
	defer cancel()
	client, err := getClient(ctx, db)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.Name == "SCAN" && model.IsRedisCluster(client) {
		return nil, errors.New("Cluster SCAN requires per-master cursors; use the bounded metadata key tree")
	}
	iface := make([]interface{}, len(args))
	for i, a := range args {
		iface[i] = a
	}
	res, err := client.Do(ctx, iface...).Result()
	if errors.Is(err, redis.Nil) {
		res, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	remaining := b.MaxBytes
	if !redisReplyFits(reflect.ValueOf(res), &remaining, 0) {
		return nil, errors.New("Redis query reply exceeds byte/depth budget")
	}
	res, err = redisDeduplicateScan(c, res)
	if err != nil {
		return nil, err
	}
	q := redisQueryWithLimit(c.Name, args, res, insulateWordList, b.MaxRows+1)
	if uint64(len(q.Data)) > b.MaxRows {
		return nil, errors.New("Redis query reply exceeds row budget")
	}
	encoded, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	if int64(len(encoded)) > b.MaxBytes {
		return nil, errors.New("Redis query display exceeds byte budget")
	}
	return q, nil
}

// Deduplication is limited to one reply; cursors do not provide a snapshot.
func redisDeduplicateScan(c *rediscommand.Command, reply interface{}) (interface{}, error) {
	if !isScanCommand(c.Name) {
		return reply, nil
	}
	page, ok := reply.([]interface{})
	if !ok || len(page) != 2 {
		return nil, errors.New("invalid Redis SCAN reply")
	}
	items, ok := page[1].([]interface{})
	if !ok {
		return nil, errors.New("invalid Redis SCAN items")
	}
	width := 1
	if c.Name == "ZSCAN" || (c.Name == "HSCAN" && !c.HasOption("NOVALUES")) {
		width = 2
	}
	if len(items)%width != 0 {
		return nil, errors.New("invalid Redis SCAN pairs")
	}
	seen := make(map[string]bool)
	unique := make([]interface{}, 0, len(items))
	for i := 0; i < len(items); i += width {
		key, ok := items[i].(string)
		if !ok {
			return nil, errors.New("invalid Redis SCAN identity")
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, items[i:i+width]...)
	}
	return []interface{}{page[0], unique}, nil
}

// Reads with unknown cardinality require a bounded alternative. SCAN COUNT is
// only a hint; replies exceeding the budget are rejected without losing cursor
// elements through silent truncation. A single value can still be large on wire.
func budgetRedisRead(c *rediscommand.Command, b redisQueryBudget) ([]string, error) {
	a := append([]string(nil), c.Args...)
	rows := uint64(1)
	refuse := func() ([]string, error) {
		return nil, errors.New("Redis query requires an explicit bounded read within row budget")
	}
	count := func(v string) (uint64, bool) { n, e := strconv.ParseUint(v, 10, 63); return n, e == nil && n > 0 }
	rankRange := func(start, end string) (uint64, bool) {
		lo, e1 := strconv.ParseInt(start, 10, 64)
		hi, e2 := strconv.ParseInt(end, 10, 64)
		if e1 != nil || e2 != nil || (lo < 0) != (hi < 0) {
			return 0, false
		}
		if hi < lo {
			return 0, true
		}
		// Same-sign endpoints make subtraction safe; +1 is performed unsigned.
		return uint64(hi-lo) + 1, true
	}
	switch c.Name {
	case "HGETALL", "HKEYS", "HVALS", "SMEMBERS", "SDIFF", "SINTER", "SUNION", "XINFO", "LATENCY":
		return refuse()
	case "MGET":
		rows = uint64(len(a) - 1)
	case "HMGET", "SMISMEMBER", "ZMSCORE":
		rows = uint64(len(a) - 2)
	case "TIME":
		rows = 2
	case "MEMORY":
		if !strings.EqualFold(a[1], "USAGE") {
			return refuse()
		}
	case "SLOWLOG":
		if strings.EqualFold(a[1], "GET") {
			if len(a) != 3 {
				return refuse()
			}
			var ok bool
			rows, ok = count(a[2])
			if !ok {
				return refuse()
			}
		}
	case "LRANGE":
		var ok bool
		rows, ok = rankRange(a[2], a[3])
		if !ok {
			return refuse()
		}
	case "ZRANGE", "ZREVRANGE", "ZRANGEBYSCORE", "ZREVRANGEBYSCORE", "ZRANGEBYLEX", "ZREVRANGEBYLEX":
		if c.HasOption("BYSCORE") || c.HasOption("BYLEX") || strings.Contains(c.Name, "BY") {
			if !c.HasOption("LIMIT") {
				return refuse()
			}
			for i := 4; i < len(a); i++ {
				if strings.EqualFold(a[i], "LIMIT") {
					var ok bool
					rows, ok = count(a[i+2])
					if !ok {
						return refuse()
					}
					break
				}
			}
		} else {
			var ok bool
			rows, ok = rankRange(a[2], a[3])
			if !ok {
				return refuse()
			}
		}
		if c.HasOption("WITHSCORES") {
			if rows > b.MaxRows/2 {
				return refuse()
			}
			rows *= 2
		}
	case "SRANDMEMBER", "HRANDFIELD", "ZRANDMEMBER":
		if len(a) > 2 {
			n, e := strconv.ParseInt(a[2], 10, 64)
			if e != nil || n == -1<<63 {
				return refuse()
			}
			if n < 0 {
				n = -n
			}
			rows = uint64(n)
		}
		if c.HasOption("WITHSCORES") || c.HasOption("WITHVALUES") {
			if rows > b.MaxRows/2 {
				return refuse()
			}
			rows *= 2
		}
	case "ZRANK", "ZREVRANK":
		if c.HasOption("WITHSCORE") {
			rows = 2
		}
	case "XRANGE", "XREVRANGE":
		if len(a) != 6 {
			return refuse()
		}
		var ok bool
		rows, ok = count(a[5])
		if !ok {
			return refuse()
		}
	case "XREAD":
		if len(a) < 3 || !strings.EqualFold(a[1], "COUNT") {
			return refuse()
		}
		n, ok := count(a[2])
		streams := uint64((len(a) - 4) / 2) // Preserve duplicate stream inputs for the budget.
		if !ok || streams == 0 || n > b.MaxRows/streams {
			return refuse()
		}
		rows = n * streams
	case "SCAN", "HSCAN", "SSCAN", "ZSCAN":
		start := 2
		if c.Name != "SCAN" {
			start = 3
		}
		found := false
		for i := start; i < len(a); i++ {
			opt := strings.ToUpper(a[i])
			if opt == "COUNT" {
				found = true
				var ok bool
				rows, ok = count(a[i+1])
				if !ok {
					return refuse()
				}
			}
			if opt != "NOVALUES" {
				i++
			}
		}
		width := uint64(1)
		if c.Name == "ZSCAN" || c.Name == "HSCAN" && !c.HasOption("NOVALUES") {
			width = 2
		}
		if !found {
			rows = b.MaxRows / width
			if rows == 0 {
				return refuse()
			}
			a = append(a, "COUNT", strconv.FormatUint(rows, 10))
		}
		if rows > b.MaxRows/width {
			return refuse()
		}
		rows *= width
	}
	if rows > b.MaxRows {
		return refuse()
	}
	return a, nil
}

// Traverse without marshaling another complete copy of a potentially huge reply.
func redisReplyFits(v reflect.Value, left *int64, depth int) bool {
	if depth > 64 || *left < 8 {
		return false
	}
	*left -= 8
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return true
		}
		return redisReplyFits(v.Elem(), left, depth+1)
	case reflect.String:
		n := int64(v.Len())
		if n > *left {
			return false
		}
		*left -= n
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			n := int64(v.Len())
			if n > *left {
				return false
			}
			*left -= n
			return true
		}
		if int64(v.Len()) > *left/8 {
			return false
		}
		for i := 0; i < v.Len(); i++ {
			if !redisReplyFits(v.Index(i), left, depth+1) {
				return false
			}
		}
	case reflect.Map:
		if int64(v.Len()) > *left/16 {
			return false
		}
		iter := v.MapRange()
		for iter.Next() {
			if !redisReplyFits(iter.Key(), left, depth+1) || !redisReplyFits(iter.Value(), left, depth+1) {
				return false
			}
		}
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
	default:
		return false
	}
	return true
}

// redisQuery 把 Redis 的返回值转成前端表格契约。
//
// Redis 的返回形态比 SQL / Mongo 都杂：标量（string / int64 / nil）、
// 一维数组（LRANGE / SMEMBERS / MGET）、二维数组（SCAN 的 [游标, 键列表]）。
// 统一成几类：
//   - nil            → 一行 "(nil)"
//   - HGETALL        → field / value 两列（返回值本来就是 field,value 交替）
//   - 一维数组       → index / value 两列
//   - 二维数组(SCAN) → index / value 两列，内部数组用 JSON 展示
//   - 标量           → 一行一列 value
//
// 脱敏按**键名**判定（与 SQL / Mongo 按字段名的口径一致）：Redis 的值是
// 任意字节串或结构化数据，没有"字段名"可用，只能以键为粒度。
func redisQuery(name string, args []string, res interface{}, insulateWordList string) *Query {
	limit := model.GloOther.Load().Limit
	if limit == 0 || limit > 1000 {
		limit = 1000
	}
	return redisQueryWithLimit(name, args, res, insulateWordList, limit)
}

func redisQueryWithLimit(name string, args []string, res interface{}, insulateWordList string, limit uint64) *Query {
	spec := MultiSQLRunner{InsulateWordList: factory.MapOn(lowerList(strings.Split(insulateWordList, ",")))}
	// sensitive 判断键名是否命中脱敏词表。
	//
	// 与 SQL 侧的差别在命名习惯：SQL 按字段名精确匹配（excludeFieldContext），
	// 而 Redis 的键名常写成 `业务:标识`（user:email、order:phone），
	// 只做精确匹配的话配了词表也几乎不会生效。所以这里在精确匹配之外，
	// 再把键名按 `:` 分段逐段比对——两者是包含关系：键名本身或任一段命中即脱敏。
	// 匹配函数仍复用 SQL 侧那一套（大小写不敏感），没有另起一套规则。
	sensitive := func(key string) bool {
		if key == "" {
			return false
		}
		if spec.excludeFieldContext(key) {
			return true
		}
		for _, seg := range strings.Split(key, ":") {
			if seg != "" && spec.excludeFieldContext(seg) {
				return true
			}
		}
		return false
	}

	query := new(Query)
	column := func(title string, first bool) map[string]interface{} {
		col := map[string]interface{}{"title": title, "dataIndex": title, "width": 200, "resizable": true, "ellipsis": true}
		if first {
			col["fixed"] = "left"
		}
		return col
	}
	// 命令作用的键：第一个参数（GET user:1 → user:1）。
	// Redis 的值没有"字段名"，脱敏只能以键为粒度。
	key := ""
	if len(args) > 1 {
		key = args[1]
	}

	// 单键命令把键名单独成一列：只看到 value 不知道查的是哪个键
	showKey := scalarKeyCommands[strings.ToUpper(name)] && key != ""
	scalar := func(v interface{}) *Query {
		val := redisDisplay(v)
		if sensitive(key) || (strings.EqualFold(name, "HGET") && len(args) > 2 && sensitive(args[2])) {
			val = i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD)
		}
		q := new(Query)
		if showKey {
			q.Field = []map[string]interface{}{column("key", true), column("value", false)}
			q.Data = []map[string]interface{}{{"key": key, "value": val}}
			return q
		}
		q.Field = []map[string]interface{}{column("value", true)}
		q.Data = []map[string]interface{}{{"value": val}}
		return q
	}

	// mapQuery 把 field/value 对转成两列表格（map 无序，按字段名排序保证展示稳定）
	mapQuery := func(pairs [][2]string) *Query {
		sort.Slice(pairs, func(i, j int) bool { return pairs[i][0] < pairs[j][0] })
		query.Field = []map[string]interface{}{column("field", true), column("value", false)}
		for _, p := range pairs {
			if uint64(len(query.Data)) >= limit {
				break
			}
			val := p[1]
			if sensitive(key) || sensitive(p[0]) {
				val = i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD)
			}
			query.Data = append(query.Data, map[string]interface{}{"field": p[0], "value": val})
		}
		return query
	}

	if res == nil {
		return scalar("(nil)")
	}

	switch v := res.(type) {
	case string, int64, float64, bool:
		return scalar(v)
	case map[interface{}]interface{}:
		// HGETALL 等的真实返回形态：go-redis 的 Do（Cmd）对 map 型 reply 用的是
		// map[interface{}]interface{}，不是 map[string]string，也不是 field,value 交替数组
		// ——这点是实测出来的（见 redis_test.go 的用例）。
		pairs := make([][2]string, 0, len(v))
		for k, val := range v {
			pairs = append(pairs, [2]string{fmt.Sprintf("%v", k), fmt.Sprintf("%v", val)})
		}
		return mapQuery(pairs)
	case map[string]string:
		// 另一条路径上的 map（例如未来换成类型化 API）同样按两列展示
		pairs := make([][2]string, 0, len(v))
		for k, val := range v {
			pairs = append(pairs, [2]string{k, val})
		}
		return mapQuery(pairs)
	case []interface{}:
		// MGET：返回值与参数里的键一一对应，按 key/value 两列展示
		if strings.EqualFold(name, "MGET") {
			keys := args[1:]
			query.Field = []map[string]interface{}{column("key", true), column("value", false)}
			for i, item := range v {
				if uint64(len(query.Data)) >= limit {
					break
				}
				k := ""
				if i < len(keys) {
					k = keys[i]
				}
				val := redisDisplay(item)
				if sensitive(k) {
					val = i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD)
				}
				query.Data = append(query.Data, map[string]interface{}{"key": k, "value": val})
			}
			return query
		}
		// SCAN 家族返回 [游标, 元素列表]：展开成「游标 + 元素」逐行，
		// 别把整段数组塞进一个格子里（原来显示成 index/value 两行，游标和键都看不懂）
		if isScanCommand(name) && len(v) == 2 {
			cursor := redisDisplay(v[0])
			items, _ := v[1].([]interface{})
			title := scanItemTitle(name)
			query.Field = []map[string]interface{}{column("cursor", true), column(title, false)}
			if len(items) == 0 {
				query.Data = []map[string]interface{}{{"cursor": cursor, title: "(nil)"}}
				return query
			}
			hashValues := false
			if strings.EqualFold(name, "HSCAN") {
				parsed, err := rediscommand.ParseArgs(args)
				hashValues = err == nil && !parsed.HasOption("NOVALUES")
			}
			for i, item := range items {
				if uint64(len(query.Data)) >= limit {
					break
				}
				val := redisDisplay(item)
				if hashValues && i%2 == 1 && (sensitive(key) || sensitive(redisDisplayRaw(items[i-1]))) {
					val = i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD)
				}
				if (strings.EqualFold(name, "SSCAN") || strings.EqualFold(name, "ZSCAN")) && sensitive(key) {
					val = i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD)
				}
				query.Data = append(query.Data, map[string]interface{}{"cursor": cursor, title: val})
			}
			return query
		}
		// HGETALL：返回值是 field, value 交替，转成两列更贴近使用习惯
		if strings.EqualFold(name, "HGETALL") && len(v)%2 == 0 {
			query.Field = []map[string]interface{}{column("field", true), column("value", false)}
			for i := 0; i+1 < len(v) && uint64(len(query.Data)) < limit; i += 2 {
				f := redisDisplay(v[i])
				val := redisDisplay(v[i+1])
				if sensitive(key) || sensitive(f) {
					val = i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD)
				}
				query.Data = append(query.Data, map[string]interface{}{"field": f, "value": val})
			}
			return query
		}
		query.Field = []map[string]interface{}{column("index", true), column("value", false)}
		for i, item := range v {
			if uint64(len(query.Data)) >= limit {
				break
			}
			val := redisDisplay(item)
			if sensitive(key) || (strings.EqualFold(name, "HMGET") && i+2 < len(args) && sensitive(args[i+2])) {
				val = i18n.DefaultLang.Load(i18n.INFO_SENSITIVE_FIELD)
			}
			query.Data = append(query.Data, map[string]interface{}{
				"index": i,
				"value": val,
			})
		}
		return query
	default:
		return scalar(fmt.Sprintf("%v", res))
	}
}

// scalarKeyCommands 只作用于单个键、返回标量的命令：展示时把键名单独成一列
var scalarKeyCommands = map[string]bool{
	"GET": true, "GETDEL": true, "GETSET": true, "GETEX": true, "STRLEN": true,
	"GETRANGE": true, "TYPE": true, "TTL": true, "PTTL": true,
	"HGET": true, "HLEN": true, "HEXISTS": true,
	"LLEN": true, "LINDEX": true, "LPOS": true,
	"SCARD": true, "SISMEMBER": true,
	"ZCARD": true, "ZSCORE": true, "ZRANK": true, "ZREVRANK": true,
	"XLEN": true, "GETBIT": true, "BITCOUNT": true, "BITPOS": true,
}

// isScanCommand 游标遍历类命令：返回 [游标, 元素列表]
func isScanCommand(name string) bool {
	switch strings.ToUpper(name) {
	case "SCAN", "HSCAN", "SSCAN", "ZSCAN":
		return true
	}
	return false
}

// scanItemTitle SCAN 家族里「元素」的列名
func scanItemTitle(name string) string {
	switch strings.ToUpper(name) {
	case "SCAN":
		return "key"
	case "HSCAN":
		return "field"
	}
	return "member"
}

// redisDisplay 把 Redis 返回的单个元素转成可展示的字符串。
// 嵌套数组（SCAN 的键列表）用 JSON 展示，其余直接字符串化。
//
// 超长值不往前端发：与 SQL 侧对 BLOB 的处理一致（BUF 上限），
// 否则一个几十兆的 value 会把 WS 消息与浏览器一起拖死。
func redisDisplay(v interface{}) string {
	s := redisDisplayRaw(v)
	if len(s) > BUF {
		return i18n.DefaultLang.Load(i18n.ER_BLOB_FIELD_NOT_DISPLAYABLE)
	}
	return s
}

func redisDisplayRaw(v interface{}) string {
	switch t := v.(type) {
	case nil:
		return "(nil)"
	case string:
		return t
	case []byte:
		return string(t)
	case []interface{}, []string, map[string]interface{}:
		if b, err := json.Marshal(t); err == nil {
			return string(b)
		}
		return fmt.Sprintf("%v", t)
	default:
		return fmt.Sprintf("%v", t)
	}
}
