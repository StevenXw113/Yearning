package mongocheck

import (
	"encoding/json"

	"engine/mongodb"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// 变更类型与公开命令语义保持一致。
const (
	KindQuery = mongodb.KindQuery
	KindDDL   = mongodb.KindDDL
	KindDML   = mongodb.KindDML
)

// adminCommands 账号与权限管理命令（小写），DBA 审批硬底线用。
// 与公开 engine/mongodb 的管理命令表保持一致；审核层以小写名字匹配。
var adminCommands = map[string]struct{}{
	"createuser": {}, "updateuser": {}, "dropuser": {}, "dropallusersfromdatabase": {},
	"createrole": {}, "updaterole": {}, "droprole": {}, "dropallrolesfromdatabase": {},
	"grantrolestouser": {}, "revokerolesfromuser": {},
	"grantprivilegestorole": {}, "revokeprivilegesfromrole": {},
	"invalidateusercache": {},
}

// Command 一条解析后的 MongoDB 命令
type Command struct {
	bson bson.D
	// Name 命令名：JSON 里的第一个键（Mongo 按第一个字段识别命令），已转小写
	Name string
	// Doc 整个命令文档
	Doc map[string]interface{}
	// Coll 目标集合：命令名的取值（若是字符串），如 {"update":"users"} → users
	Coll string
	// Kind 变更类型（KindQuery / KindDDL / KindDML）
	Kind int
}

// Parse 从公开解析器取得有序 BSON，规则文档由同一份 BSON 转换，避免审核和执行分歧。
func Parse(cmdJSON string) (*Command, error) {
	ordered, err := mongodb.ParseCommand(cmdJSON)
	if err != nil {
		return nil, err
	}
	return FromDocument(ordered), nil
}

// FromDocument 从已解析的 BSON 构造审核命令（查询模式下 explain 会审核其内嵌命令）。
func FromDocument(ordered bson.D) *Command {
	return &Command{
		Name: mongodb.CommandName(ordered), Doc: reviewValue(ordered).(map[string]interface{}),
		Coll: mongodb.CommandCollection(ordered), Kind: mongodb.Classify(ordered), bson: ordered,
	}
}

func reviewValue(value interface{}) interface{} {
	switch v := value.(type) {
	case bson.D:
		doc := make(map[string]interface{}, len(v))
		for _, e := range v {
			doc[e.Key] = reviewValue(e.Value)
		}
		return doc
	case bson.A:
		array := make([]interface{}, len(v))
		for i, item := range v {
			array[i] = reviewValue(item)
		}
		return array
	default:
		return value
	}
}

// Lookup 与服务器一样按准确的字段名读取；只有命令名由 Yearning 归一化。
func Lookup(doc map[string]interface{}, key string) (interface{}, bool) {
	value, ok := doc[key]
	return value, ok
}

// Lookup 成员方法版本，等价于 Lookup(cmd.Doc, key)
func (c *Command) Lookup(key string) (interface{}, bool) {
	if c == nil {
		return nil, false
	}
	return Lookup(c.Doc, key)
}

// Has 递归查找某个字段：用于 $where / $function 这类可出现在任意层级的操作符
func (c *Command) Has(key string) bool {
	if c == nil {
		return false
	}
	return hasKey(c.Doc, key)
}

// ClauseDocs 取改删命令的子句数组（updates[] / deletes[]）。
// 第二个返回值为 false 表示命令里没有该字段（旧式写法：条件直接在顶层 q）。
func (c *Command) ClauseDocs(field string) ([]map[string]interface{}, bool) {
	v, ok := c.Lookup(field)
	if !ok {
		return nil, false
	}
	arr, ok := v.([]interface{})
	if !ok {
		// 字段存在但不是数组（写法错误）：返回空列表让调用方按「条件为空」处理
		return nil, true
	}
	out := make([]map[string]interface{}, 0, len(arr))
	for _, item := range arr {
		clause, ok := item.(map[string]interface{})
		if !ok {
			out = append(out, nil)
			continue
		}
		out = append(out, clause)
	}
	return out, true
}

// EmptyFilter 判定改删命令的条件是否为空。
//
// 这是 Mongo 最容易造成事故的一类操作（不带条件就等于作用于整个集合），
// 空 filter 规则、硬保底校验、抓前镜像三处都需要同一套语义，所以放在解析层。
func (c *Command) EmptyFilter() bool {
	return mongodb.EmptyFilter(c.bson)
}

// IsEmptyDoc reports whether a filter lacks a nonempty BSON document.
func IsEmptyDoc(v interface{}) bool {
	doc, _ := v.(map[string]interface{})
	return len(doc) == 0
}

// AsInt accepts BSON numbers and extended-JSON numbers with an exact integer value.
func AsInt(v interface{}) (int64, bool) {
	switch n := v.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, true
		}
		if f, err := n.Float64(); err == nil && f >= -1<<63 && f < 1<<63 && float64(int64(f)) == f {
			return int64(f), true
		}
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		if n >= -1<<63 && n < 1<<63 && float64(int64(n)) == n {
			return int64(n), true
		}
	}
	return 0, false
}

// KeyCount 文档的键数（用于索引键数上限这类判定）
func KeyCount(v interface{}) int {
	if m, ok := v.(map[string]interface{}); ok {
		return len(m)
	}
	return 0
}

// Indexes 取 createIndexes 的索引定义列表
func (c *Command) Indexes() []map[string]interface{} {
	v, ok := c.Lookup("indexes")
	if !ok {
		return nil
	}
	arr, ok := v.([]interface{})
	if !ok {
		return nil
	}
	out := make([]map[string]interface{}, 0, len(arr))
	for _, item := range arr {
		if m, ok := item.(map[string]interface{}); ok {
			out = append(out, m)
		}
	}
	return out
}

// Walk 递归遍历文档里的所有键值（含数组元素），fn 返回 true 时停止并返回 true。
// 只判键名用 Has 就够；要按「值」判定的规则（$regex 的值、$in 的数组长度）用这个。
func (c *Command) Walk(fn func(key string, val interface{}) bool) bool {
	return walk(c.Doc, fn)
}

func walk(v interface{}, fn func(string, interface{}) bool) bool {
	switch t := v.(type) {
	case map[string]interface{}:
		for k, val := range t {
			if fn(k, val) || walk(val, fn) {
				return true
			}
		}
	case []interface{}:
		for _, item := range t {
			if walk(item, fn) {
				return true
			}
		}
	}
	return false
}

// hasKey 递归查找某个字段
func hasKey(v interface{}, key string) bool {
	switch t := v.(type) {
	case map[string]interface{}:
		for k, val := range t {
			if k == key || hasKey(val, key) {
				return true
			}
		}
	case []interface{}:
		for _, item := range t {
			if hasKey(item, key) {
				return true
			}
		}
	}
	return false
}
