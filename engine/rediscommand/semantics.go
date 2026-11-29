package rediscommand

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Command contains validated arguments and all key positions. Empty keys are valid.
// SourceKeys includes read inputs; DestinationKeys includes write targets.
// AffectedKeys is the complete set of potentially modified keys in this DB.
type Command struct {
	Name            string
	Args            []string
	Kind            int
	SourceKeys      []string
	DestinationKeys []string
	AffectedKeys    []string
	Options         map[string]bool
}

func (c *Command) HasOption(name string) bool { return c.Options[strings.ToUpper(name)] }

type spec struct {
	kind, min, max int
	keys           string
}

// Fixed forms have exact arity. Variable/option forms are validated below.
var commands = func() map[string]spec {
	m := map[string]spec{}
	add := func(names string, kind, min, max int, keys string) {
		for _, name := range strings.Fields(names) {
			m[name] = spec{kind, min, max, keys}
		}
	}
	add("GET STRLEN TYPE TTL PTTL DUMP HGETALL HKEYS HVALS HLEN LLEN SMEMBERS SCARD ZCARD XLEN", KindQuery, 2, 2, "first")
	add("HGET HEXISTS LINDEX SISMEMBER ZSCORE GETBIT", KindQuery, 3, 3, "first")
	add("GETRANGE SUBSTR LRANGE ZCOUNT", KindQuery, 4, 4, "first")
	add("MGET EXISTS TOUCH SDIFF SINTER SUNION PFCOUNT", KindQuery, 2, 0, "all")
	add("HMGET SMISMEMBER ZMSCORE", KindQuery, 3, 0, "first")
	add("PING", KindQuery, 1, 2, "")
	add("ECHO", KindQuery, 2, 2, "")
	add("TIME DBSIZE RANDOMKEY", KindQuery, 1, 1, "")
	add("INFO", KindQuery, 1, 0, "")
	add("SCAN", KindQuery, 2, 0, "")
	add("HSCAN SSCAN ZSCAN", KindQuery, 3, 0, "first")
	add("ZRANGE ZREVRANGE ZRANGEBYSCORE ZREVRANGEBYSCORE ZRANGEBYLEX ZREVRANGEBYLEX", KindQuery, 4, 0, "first")
	add("ZRANK ZREVRANK", KindQuery, 3, 4, "first")
	add("SRANDMEMBER HRANDFIELD ZRANDMEMBER", KindQuery, 2, 4, "first")
	add("BITCOUNT", KindQuery, 2, 5, "first")
	add("XRANGE XREVRANGE", KindQuery, 4, 6, "first")
	add("XREAD", KindQuery, 4, 0, "")
	add("SINTERCARD", KindQuery, 3, 0, "")
	add("SET", KindDML, 3, 0, "first")
	add("SETNX APPEND GETSET", KindDML, 3, 3, "first")
	add("SETEX PSETEX SETRANGE SETBIT", KindDML, 4, 4, "first")
	add("INCR DECR GETDEL PERSIST", KindDML, 2, 2, "first")
	add("INCRBY DECRBY INCRBYFLOAT", KindDML, 3, 3, "first")
	add("GETEX", KindDML, 2, 4, "first")
	add("EXPIRE PEXPIRE EXPIREAT PEXPIREAT", KindDML, 3, 5, "first")
	add("MSET MSETNX", KindDML, 3, 0, "pairs")
	add("DEL UNLINK", KindDML, 2, 0, "all")
	add("RENAME RENAMENX COPY", KindDML, 3, 0, "pair")
	add("HSET HMSET", KindDML, 4, 0, "first")
	add("HSETNX HINCRBY HINCRBYFLOAT", KindDML, 4, 4, "first")
	add("HDEL LPUSH RPUSH LPUSHX RPUSHX SADD SREM ZREM PFADD", KindDML, 3, 0, "first")
	add("LPOP RPOP SPOP ZPOPMIN ZPOPMAX", KindDML, 2, 3, "first")
	add("LSET LREM LTRIM ZINCRBY ZREMRANGEBYRANK ZREMRANGEBYSCORE ZREMRANGEBYLEX", KindDML, 4, 4, "first")
	add("LINSERT", KindDML, 5, 5, "first")
	add("SMOVE", KindDML, 4, 4, "pair")
	add("RPOPLPUSH", KindDML, 3, 3, "pair")
	add("LMOVE", KindDML, 5, 5, "pair")
	add("SINTERSTORE SUNIONSTORE SDIFFSTORE", KindDML, 3, 0, "store")
	add("PFMERGE", KindDML, 2, 0, "store")
	add("BITOP", KindDML, 4, 0, "")
	add("ZADD", KindDML, 4, 0, "first")
	add("ZUNIONSTORE ZINTERSTORE ZDIFFSTORE", KindDML, 4, 0, "")
	add("ZRANGESTORE", KindDML, 5, 0, "")
	return m
}()

// ParseArgs is the execution boundary. It never guesses key positions for an
// unknown command. It does not promise transaction or concurrency isolation.
func ParseArgs(input []string) (*Command, error) {
	if len(input) == 0 {
		return nil, fmt.Errorf("Redis command is empty")
	}
	args := append([]string(nil), input...)
	name := CommandName(args)
	args[0] = name
	c := &Command{Name: name, Args: args, Options: map[string]bool{}}
	s, ok := commands[name]
	if !ok {
		return parseSubcommand(c)
	}
	c.Kind = s.kind
	if len(args) < s.min || (s.max > 0 && len(args) > s.max) {
		return nil, invalid(name)
	}
	switch s.keys {
	case "first":
		if s.kind == KindQuery {
			c.SourceKeys = args[1:2]
		} else {
			c.DestinationKeys = args[1:2]
		}
	case "all":
		if s.kind == KindQuery {
			c.SourceKeys = args[1:]
		} else {
			c.DestinationKeys = args[1:]
		}
	case "pairs":
		if len(args)%2 != 1 {
			return nil, invalid(name)
		}
		for i := 1; i < len(args); i += 2 {
			c.DestinationKeys = append(c.DestinationKeys, args[i])
		}
	case "pair":
		c.SourceKeys = args[1:2]
		c.DestinationKeys = args[2:3]
		if name != "COPY" {
			c.DestinationKeys = args[1:3]
		}
	case "store":
		c.SourceKeys = args[2:]
		c.DestinationKeys = args[1:2]
	}
	if err := validateForm(c); err != nil {
		return nil, err
	}
	c.SourceKeys = dedup(c.SourceKeys)
	c.DestinationKeys = dedup(c.DestinationKeys)
	c.AffectedKeys = append([]string(nil), c.DestinationKeys...)
	return c, nil
}

func invalid(name string) error {
	return fmt.Errorf("%s: unsupported or invalid arguments/options", name)
}
func integer(s string) bool     { _, err := strconv.ParseInt(s, 10, 64); return err == nil }
func nonnegative(s string) bool { n, e := strconv.ParseInt(s, 10, 64); return e == nil && n >= 0 }
func positive(s string) bool    { n, e := strconv.ParseInt(s, 10, 64); return e == nil && n > 0 }
func number(s string) bool {
	n, e := strconv.ParseFloat(s, 64)
	return e == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
}
func score(s string) bool {
	s = strings.TrimPrefix(s, "(")
	return number(s) || s == "-inf" || s == "+inf"
}

func validateForm(c *Command) error {
	a, n := c.Args, c.Name
	bad := func() error { return invalid(n) }
	switch n {
	case "SET":
		return setOptions(c, 3)
	case "GETEX":
		if len(a) == 2 {
			return nil
		}
		if len(a) == 3 && strings.EqualFold(a[2], "PERSIST") {
			c.Options["PERSIST"] = true
			return nil
		}
		if len(a) == 4 && in(a[2], "EX PX EXAT PXAT") && positive(a[3]) {
			c.Options[strings.ToUpper(a[2])] = true
			return nil
		}
		return bad()
	case "EXPIRE", "PEXPIRE", "EXPIREAT", "PEXPIREAT":
		if !integer(a[2]) {
			return bad()
		}
		for _, v := range a[3:] {
			v = strings.ToUpper(v)
			if !in(v, "NX XX GT LT") || c.Options[v] {
				return bad()
			}
			c.Options[v] = true
		}
		if c.Options["GT"] && c.Options["LT"] || c.Options["NX"] && (c.Options["XX"] || c.Options["GT"] || c.Options["LT"]) {
			return bad()
		}
	case "SETEX", "PSETEX":
		if !positive(a[2]) {
			return bad()
		}
	case "SETRANGE", "GETBIT":
		if !nonnegative(a[2]) {
			return bad()
		}
	case "SETBIT":
		if !nonnegative(a[2]) || !in(a[3], "0 1") {
			return bad()
		}
	case "INCRBY", "DECRBY":
		if !integer(a[2]) {
			return bad()
		}
	case "INCRBYFLOAT":
		if !number(a[2]) {
			return bad()
		}
	case "HINCRBY":
		if !integer(a[3]) {
			return bad()
		}
	case "HINCRBYFLOAT":
		if !number(a[3]) {
			return bad()
		}
	case "HSET", "HMSET":
		if len(a)%2 != 0 {
			return bad()
		}
	case "GETRANGE", "SUBSTR", "LRANGE", "LTRIM", "ZREMRANGEBYRANK":
		if !integer(a[2]) || !integer(a[3]) {
			return bad()
		}
	case "LINDEX", "LSET", "LREM":
		if !integer(a[2]) {
			return bad()
		}
	case "LINSERT":
		if !in(a[2], "BEFORE AFTER") {
			return bad()
		}
	case "LPOP", "RPOP", "SPOP", "ZPOPMIN", "ZPOPMAX":
		if len(a) == 3 && !nonnegative(a[2]) {
			return bad()
		}
	case "LMOVE":
		if !in(a[3], "LEFT RIGHT") || !in(a[4], "LEFT RIGHT") {
			return bad()
		}
	case "RENAME", "RENAMENX":
		if len(a) != 3 {
			return bad()
		}
	case "COPY":
		// Cross-DB COPY cannot be compensated by a snapshot in the current DB.
		if len(a) == 4 && strings.EqualFold(a[3], "REPLACE") {
			c.Options["REPLACE"] = true
		} else if len(a) != 3 {
			return bad()
		}
	case "SCAN", "HSCAN", "SSCAN", "ZSCAN":
		return scanOptions(c)
	case "ZRANGE", "ZREVRANGE", "ZRANGEBYSCORE", "ZREVRANGEBYSCORE", "ZRANGEBYLEX", "ZREVRANGEBYLEX":
		return rangeOptions(c, 2)
	case "ZRANGESTORE":
		c.SourceKeys = a[2:3]
		c.DestinationKeys = a[1:2]
		return rangeOptions(c, 3)
	case "ZRANK", "ZREVRANK":
		if len(a) == 4 {
			if !strings.EqualFold(a[3], "WITHSCORE") {
				return bad()
			}
			c.Options["WITHSCORE"] = true
		}
	case "ZCOUNT", "ZREMRANGEBYSCORE":
		if !score(a[2]) || !score(a[3]) {
			return bad()
		}
	case "ZINCRBY":
		if !number(a[2]) {
			return bad()
		}
	case "ZADD":
		return zaddOptions(c)
	case "SRANDMEMBER", "HRANDFIELD", "ZRANDMEMBER":
		if len(a) > 2 && !integer(a[2]) {
			return bad()
		}
		if len(a) == 4 {
			flag := "WITHVALUES"
			if n == "ZRANDMEMBER" {
				flag = "WITHSCORES"
			}
			if n == "SRANDMEMBER" || !strings.EqualFold(a[3], flag) {
				return bad()
			}
			c.Options[flag] = true
		}
	case "BITCOUNT":
		if len(a) == 3 {
			return bad()
		}
		if len(a) >= 4 && (!integer(a[2]) || !integer(a[3])) {
			return bad()
		}
		if len(a) == 5 && !in(a[4], "BYTE BIT") {
			return bad()
		}
	case "BITOP":
		if !in(a[1], "AND OR XOR NOT") || strings.EqualFold(a[1], "NOT") && len(a) != 4 {
			return bad()
		}
		c.SourceKeys = a[3:]
		c.DestinationKeys = a[2:3]
	case "ZUNIONSTORE", "ZINTERSTORE", "ZDIFFSTORE":
		return zstoreOptions(c)
	case "SINTERCARD":
		count, err := strconv.Atoi(a[1])
		if err != nil || count <= 0 || count > len(a)-2 {
			return bad()
		}
		c.SourceKeys = a[2 : 2+count]
		tail := a[2+count:]
		if len(tail) != 0 && (len(tail) != 2 || !strings.EqualFold(tail[0], "LIMIT") || !nonnegative(tail[1])) {
			return bad()
		}
	case "XRANGE", "XREVRANGE":
		if len(a) != 4 && (len(a) != 6 || !strings.EqualFold(a[4], "COUNT") || !positive(a[5])) {
			return bad()
		}
	case "XREAD":
		return xread(c)
	}
	return nil
}

func in(value, words string) bool {
	for _, w := range strings.Fields(words) {
		if strings.EqualFold(value, w) {
			return true
		}
	}
	return false
}

func setOptions(c *Command, start int) error {
	a := c.Args
	for i := start; i < len(a); i++ {
		opt := strings.ToUpper(a[i])
		if c.Options[opt] {
			return invalid(c.Name)
		}
		switch opt {
		case "NX", "XX", "GET", "KEEPTTL":
		case "EX", "PX", "EXAT", "PXAT":
			if i+1 >= len(a) || !positive(a[i+1]) {
				return invalid(c.Name)
			}
			i++
		default:
			return invalid(c.Name)
		}
		c.Options[opt] = true
	}
	expiry := 0
	for _, v := range []string{"EX", "PX", "EXAT", "PXAT", "KEEPTTL"} {
		if c.Options[v] {
			expiry++
		}
	}
	if expiry > 1 || c.Options["NX"] && c.Options["XX"] {
		return invalid(c.Name)
	}
	return nil
}

func scanOptions(c *Command) error {
	a := c.Args
	start := 2
	if c.Name != "SCAN" {
		start = 3
	}
	if _, err := strconv.ParseUint(a[start-1], 10, 64); err != nil {
		return invalid(c.Name)
	}
	for i := start; i < len(a); i++ {
		opt := strings.ToUpper(a[i])
		if c.Options[opt] {
			return invalid(c.Name)
		}
		c.Options[opt] = true
		switch opt {
		case "MATCH", "COUNT", "TYPE":
			if opt == "TYPE" && c.Name != "SCAN" || i+1 >= len(a) {
				return invalid(c.Name)
			}
			i++
			if opt == "COUNT" && !positive(a[i]) {
				return invalid(c.Name)
			}
		case "NOVALUES":
			if c.Name != "HSCAN" {
				return invalid(c.Name)
			}
		default:
			return invalid(c.Name)
		}
	}
	return nil
}

func rangeOptions(c *Command, start int) error {
	a := c.Args
	for i := start + 2; i < len(a); i++ {
		opt := strings.ToUpper(a[i])
		if c.Options[opt] {
			return invalid(c.Name)
		}
		c.Options[opt] = true
		switch opt {
		case "WITHSCORES":
			if c.Name == "ZRANGESTORE" || in(c.Name, "ZRANGEBYLEX ZREVRANGEBYLEX") {
				return invalid(c.Name)
			}
		case "BYSCORE", "BYLEX", "REV":
			if !in(c.Name, "ZRANGE ZRANGESTORE") {
				return invalid(c.Name)
			}
		case "LIMIT":
			if i+2 >= len(a) || !nonnegative(a[i+1]) || !integer(a[i+2]) {
				return invalid(c.Name)
			}
			i += 2
		default:
			return invalid(c.Name)
		}
	}
	byscore := c.Options["BYSCORE"] || in(c.Name, "ZRANGEBYSCORE ZREVRANGEBYSCORE")
	bylex := c.Options["BYLEX"] || in(c.Name, "ZRANGEBYLEX ZREVRANGEBYLEX")
	if byscore && bylex || c.Options["LIMIT"] && !byscore && !bylex || c.Options["WITHSCORES"] && bylex {
		return invalid(c.Name)
	}
	if byscore {
		if !score(a[start]) || !score(a[start+1]) {
			return invalid(c.Name)
		}
	} else if !bylex {
		if !integer(a[start]) || !integer(a[start+1]) {
			return invalid(c.Name)
		}
	} else {
		for _, v := range a[start : start+2] {
			if v != "-" && v != "+" && !(len(v) > 0 && (v[0] == '[' || v[0] == '(')) {
				return invalid(c.Name)
			}
		}
	}
	return nil
}

func zaddOptions(c *Command) error {
	a := c.Args
	i := 2
	for i < len(a) && in(a[i], "NX XX GT LT CH INCR") {
		o := strings.ToUpper(a[i])
		if c.Options[o] {
			return invalid(c.Name)
		}
		c.Options[o] = true
		i++
	}
	if c.Options["NX"] && (c.Options["XX"] || c.Options["GT"] || c.Options["LT"]) || c.Options["GT"] && c.Options["LT"] || len(a)-i < 2 || (len(a)-i)%2 != 0 || c.Options["INCR"] && len(a)-i != 2 {
		return invalid(c.Name)
	}
	for ; i < len(a); i += 2 {
		if !score(a[i]) || strings.HasPrefix(a[i], "(") {
			return invalid(c.Name)
		}
	}
	return nil
}

func zstoreOptions(c *Command) error {
	a := c.Args
	n, err := strconv.Atoi(a[2])
	if err != nil || n <= 0 || n > len(a)-3 {
		return invalid(c.Name)
	}
	c.DestinationKeys = a[1:2]
	c.SourceKeys = a[3 : 3+n]
	for i := 3 + n; i < len(a); i++ {
		o := strings.ToUpper(a[i])
		if c.Options[o] || c.Name == "ZDIFFSTORE" {
			return invalid(c.Name)
		}
		c.Options[o] = true
		switch o {
		case "WEIGHTS":
			if n > len(a)-i-1 {
				return invalid(c.Name)
			}
			for j := 0; j < n; j++ {
				i++
				if !number(a[i]) {
					return invalid(c.Name)
				}
			}
		case "AGGREGATE":
			if i+1 >= len(a) || !in(a[i+1], "SUM MIN MAX") {
				return invalid(c.Name)
			}
			i++
		default:
			return invalid(c.Name)
		}
	}
	return nil
}

func xread(c *Command) error {
	a := c.Args
	i := 1
	if strings.EqualFold(a[i], "COUNT") {
		if len(a) < 6 || !positive(a[i+1]) {
			return invalid(c.Name)
		}
		c.Options["COUNT"] = true
		i += 2
	}
	if !strings.EqualFold(a[i], "STREAMS") || (len(a)-i-1)%2 != 0 || len(a)-i-1 < 2 {
		return invalid(c.Name)
	}
	n := (len(a) - i - 1) / 2
	c.SourceKeys = a[i+1 : i+1+n]
	return nil
}

func parseSubcommand(c *Command) (*Command, error) {
	a := c.Args
	n := c.Name
	if len(a) < 2 {
		return nil, invalid(n)
	}
	sub := strings.ToUpper(a[1])
	c.Kind = KindQuery
	switch n {
	case "MEMORY":
		switch sub {
		case "USAGE":
			if len(a) != 3 && (len(a) != 5 || !strings.EqualFold(a[3], "SAMPLES") || !nonnegative(a[4])) {
				return nil, invalid(n)
			}
			c.SourceKeys = a[2:3]
		case "STATS":
			if len(a) != 2 {
				return nil, invalid(n)
			}
		default:
			return nil, invalid(n)
		}
	case "OBJECT":
		if !in(sub, "ENCODING IDLETIME FREQ REFCOUNT") || len(a) != 3 {
			return nil, invalid(n)
		}
		c.SourceKeys = a[2:3]
	case "SLOWLOG":
		if sub == "GET" {
			if len(a) > 3 || len(a) == 3 && !nonnegative(a[2]) {
				return nil, invalid(n)
			}
		} else if sub != "LEN" || len(a) != 2 {
			return nil, invalid(n)
		}
	case "LATENCY":
		if sub == "LATEST" {
			if len(a) != 2 {
				return nil, invalid(n)
			}
		} else if sub != "HISTORY" || len(a) != 3 {
			return nil, invalid(n)
		}
	case "XINFO":
		if sub == "STREAM" || sub == "GROUPS" {
			if len(a) != 3 {
				return nil, invalid(n)
			}
		} else if sub != "CONSUMERS" || len(a) != 4 {
			return nil, invalid(n)
		}
		c.SourceKeys = a[2:3]
	default:
		return nil, fmt.Errorf("%s: command is not supported", n)
	}
	return c, nil
}
