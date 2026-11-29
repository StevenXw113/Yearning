// Package mongodb 提供 MongoDB 变更命令的识别、安全校验与执行（含回滚前镜像快照）。
//
// 与 SQL 侧的根本差别：SQL 审核建立在语法树（引擎内的 Bytebase 解析器）之上，
// 而 Mongo 命令就是一段 JSON，没有可审核的 AST。这里退一步，用
// 「命令名 + 若干关键字段」做约束——够挡住最常见也最危险的操作（全集合改删、
// 服务端脚本、删库），且不需要引入一个 Mongo 语法解析器。
package mongodb

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// 变更类型，取值与工单的 Type 对齐（vars.DDL=0 / vars.DML=1）
const (
	KindQuery = -1 // 只读命令，不走工单
	KindDDL   = 0  // 改集合/索引结构
	KindDML   = 1  // 改数据
)

// dmlCommands 改数据的命令
//
// bulkWrite 不在当前支持的变更范围内。
var dmlCommands = map[string]struct{}{
	"insert": {}, "update": {}, "delete": {}, "findAndModify": {}, "findandmodify": {},
}

// adminCommands 账号与权限管理命令：归结构变更，否则会被当成只读命令
// （查询页的只读白名单另有一道门，见 query.go）。
var adminCommands = map[string]struct{}{
	"createUser": {}, "updateUser": {}, "dropUser": {}, "dropAllUsersFromDatabase": {},
	"createRole": {}, "updateRole": {}, "dropRole": {}, "dropAllRolesFromDatabase": {},
	"grantRolesToUser": {}, "revokeRolesFromUser": {},
	"grantPrivilegesToRole": {}, "revokePrivilegesFromRole": {},
	"invalidateUserCache": {},
}

// ddlCommands 改集合/索引结构的命令
var ddlCommands = map[string]struct{}{
	"create": {}, "drop": {}, "createIndexes": {}, "dropIndexes": {},
	"collMod": {}, "renameCollection": {}, "convertToCapped": {},
}

// forbiddenCommands 一律拒绝的命令
var forbiddenCommands = map[string]string{
	"dropDatabase": "禁止 dropDatabase（删除数据库）",
	"eval":         "禁止 eval（执行服务端脚本）",
	"mapReduce":    "禁止使用 mapReduce（可在服务端执行脚本）",
	"mapreduce":    "禁止使用 mapReduce（可在服务端执行脚本）",
}

// CommandName 返回已知命令的内部小写名称，兼容执行与审核规则的分支。
// 服务器按首字段的准确拼写及显式别名识别命令，不能用此返回值验证拼写。
func CommandName(cmd bson.D) string {
	if len(cmd) == 0 {
		return ""
	}
	name := cmd[0].Key
	if Classify(cmd) != KindQuery {
		return strings.ToLower(name)
	}
	if _, known := readOnlyCommands[name]; known {
		return strings.ToLower(name)
	}
	return name
}

// CommandCollection 取命令作用的集合。
// Mongo 变更命令的形态是 {<命令名>: "<集合名>", ...}——集合名在第一个字段的值上。
func CommandCollection(cmd bson.D) string {
	if len(cmd) == 0 {
		return ""
	}
	if name, ok := cmd[0].Value.(string); ok {
		return name
	}
	return ""
}

// Classify 按服务器准确拼写分类；KindQuery 也包括未知命令，不能作为只读凭据。
// 查询是否可执行必须调用 ValidateQuery。
func Classify(cmd bson.D) int {
	if len(cmd) == 0 {
		return KindQuery
	}
	name := cmd[0].Key
	if _, ok := dmlCommands[name]; ok {
		return KindDML
	}
	if _, ok := ddlCommands[name]; ok {
		return KindDDL
	}
	if IsAdmin(cmd) {
		return KindDDL
	}
	if _, bad := DangerousReason(cmd); bad {
		return KindDDL
	}
	return KindQuery
}

// Validate 提交 / 执行前的硬保底校验：空 filter、删库与服务端脚本、$where 一律拦下。
//
// 这一层**不读规则集**，也不受配置影响——它是执行底线（与抓前镜像的条数上限同类）。
// 可配置的审核（开关 + error/warn/observe 级别）统一由引擎完成，见
// engine/internal/mongocheck；写审核可调级别，提交和执行仍以此硬底为准。
func Validate(cmd bson.D) (int, error) {
	name := CommandName(cmd)
	kind := Classify(cmd)

	if err := validateDocument(cmd); err != nil {
		return kind, err
	}
	if msg, bad := DangerousReason(cmd); bad {
		return KindDDL, errors.New(msg)
	}
	if kind == KindQuery {
		return kind, errors.New("不是变更命令（insert / update / delete / createIndexes 等），无需提交工单")
	}
	switch name {
	case "update", "delete", "findandmodify":
		// 全集合改删是 Mongo 最容易造成事故的操作：filter 必须显式且非空
		if emptyFilter(cmd) {
			return kind, errors.New("update / delete / findAndModify 必须带非空 filter，否则会作用于整个集合")
		}
	}
	if err := validateScript(cmd); err != nil {
		return kind, err
	}
	return kind, nil
}

// emptyFilter 判断 update / delete / findAndModify 的条件是否为空
func emptyFilter(cmd bson.D) bool {
	name := CommandName(cmd)

	checkClauses := func(field string) (checked bool, empty bool) {
		v, ok := lookup(cmd, field)
		if !ok {
			return false, false
		}
		arr, ok := toArray(v)
		if !ok || len(arr) == 0 {
			return true, true
		}
		for _, item := range arr {
			clause, ok := toDoc(item)
			if !ok {
				return true, true
			}
			q, ok := lookup(clause, "q")
			if !ok || isEmptyDoc(q) {
				return true, true // 任一子句条件为空即拒绝
			}
		}
		return true, false
	}

	switch name {
	case "update":
		if checked, empty := checkClauses("updates"); checked {
			return empty
		}
		// 旧式写法：条件直接在顶层 q
		q, ok := lookup(cmd, "q")
		return !ok || isEmptyDoc(q)
	case "delete":
		if checked, empty := checkClauses("deletes"); checked {
			return empty
		}
		q, ok := lookup(cmd, "q")
		return !ok || isEmptyDoc(q)
	case "findandmodify":
		q, ok := lookup(cmd, "query")
		return !ok || isEmptyDoc(q)
	}
	return false
}

// filtersOf 取出一条改删命令里所有的查询条件（用于抓前镜像）
func filtersOf(cmd bson.D) []bson.D {
	name := CommandName(cmd)
	var out []bson.D

	collect := func(field string) bool {
		v, ok := lookup(cmd, field)
		if !ok {
			return false
		}
		arr, ok := toArray(v)
		if !ok {
			return false
		}
		for _, item := range arr {
			clause, ok := toDoc(item)
			if !ok {
				continue
			}
			if q, ok := lookup(clause, "q"); ok {
				if d, ok := toDoc(q); ok {
					out = append(out, d)
				}
			}
		}
		return true
	}

	switch name {
	case "update":
		if !collect("updates") {
			if q, ok := lookup(cmd, "q"); ok {
				if d, ok := toDoc(q); ok {
					out = append(out, d)
				}
			}
		}
	case "delete":
		if !collect("deletes") {
			if q, ok := lookup(cmd, "q"); ok {
				if d, ok := toDoc(q); ok {
					out = append(out, d)
				}
			}
		}
	case "findandmodify":
		if q, ok := lookup(cmd, "query"); ok {
			if d, ok := toDoc(q); ok {
				out = append(out, d)
			}
		}
	}
	return out
}

// ---------- bson 小工具 ----------

func lookup(d bson.D, key string) (interface{}, bool) {
	for _, e := range d {
		if e.Key == key {
			return e.Value, true
		}
	}
	return nil, false
}

// toDoc 把驱动给出的几种文档表示统一成 bson.D
func toDoc(v interface{}) (bson.D, bool) {
	switch x := v.(type) {
	case bson.D:
		return x, true
	case bson.M:
		return mapToDoc(x), true // 顺序丢失，但此处只做字段查找
	case map[string]interface{}:
		return mapToDoc(x), true
	}
	return nil, false
}

func toArray(v interface{}) ([]interface{}, bool) {
	switch x := v.(type) {
	case bson.A:
		return x, true
	case []interface{}:
		return x, true
	}
	return nil, false
}

func mapToDoc(m map[string]interface{}) bson.D {
	d := make(bson.D, 0, len(m))
	for k, v := range m {
		d = append(d, bson.E{Key: k, Value: v})
	}
	return d
}

// isEmptyDoc reports whether the filter lacks a nonempty document.
// 未知形态按空处理，保持 fail-closed 语义。
func isEmptyDoc(v interface{}) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bson.D:
		return len(x) == 0
	case bson.M:
		return len(x) == 0
	case map[string]interface{}:
		return len(x) == 0
	}
	return true
}

// hasKeyRecursive 递归查找某个键（用于拦 $where 这类出现在任意层级的操作符）
func hasKeyRecursive(v interface{}, key string) bool {
	switch x := v.(type) {
	case bson.D:
		for _, e := range x {
			if e.Key == key || hasKeyRecursive(e.Value, key) {
				return true
			}
		}
	case bson.M:
		for k, val := range x {
			if k == key || hasKeyRecursive(val, key) {
				return true
			}
		}
	case map[string]interface{}:
		for k, val := range x {
			if k == key || hasKeyRecursive(val, key) {
				return true
			}
		}
	case bson.A:
		for _, item := range x {
			if hasKeyRecursive(item, key) {
				return true
			}
		}
	case []interface{}:
		for _, item := range x {
			if hasKeyRecursive(item, key) {
				return true
			}
		}
	}
	return false
}

func validateScript(cmd bson.D) error {
	for _, key := range []string{"$where", "$function", "$accumulator"} {
		if hasKeyRecursive(cmd, key) {
			return errors.New("禁止使用 " + key + "（在服务端执行脚本）")
		}
	}
	return nil
}

// EmptyFilter 返回改删命令是否缺少非空条件，供审核与执行共用。
func EmptyFilter(cmd bson.D) bool { return emptyFilter(cmd) }

// IsAdmin 识别账号与权限管理命令。
func IsAdmin(cmd bson.D) bool {
	if len(cmd) == 0 {
		return false
	}
	_, ok := adminCommands[cmd[0].Key]
	return ok
}

// DangerousReason 返回不可执行的危险命令的原因。
func DangerousReason(cmd bson.D) (string, bool) {
	if len(cmd) == 0 {
		return "", false
	}
	reason, bad := forbiddenCommands[cmd[0].Key]
	return reason, bad
}

// ParseCommand 只接受一个完整 JSON 文档，并在 Extended JSON 转 BSON 前检查重复键。
// mongo-driver 的解码器会接受尾随文档，且类型转换可能折叠 Extended JSON 字段。
func ParseCommand(text string) (bson.D, error) {
	body := strings.TrimSpace(text)
	if body == "" {
		return nil, errors.New("MongoDB 命令不能为空")
	}
	if !json.Valid([]byte(body)) || body[0] != '{' {
		return nil, errors.New("命令必须是单个完整的 JSON 文档")
	}
	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()
	if err := validateJSONKeys(dec); err != nil {
		return nil, err
	}
	var cmd bson.D
	if err := bson.UnmarshalExtJSON([]byte(body), false, &cmd); err != nil {
		return nil, err
	}
	if len(cmd) == 0 {
		return nil, errors.New("MongoDB 命令不能为空")
	}
	return cmd, nil
}

// 大小写混淆的键也保守拒绝；这不表示服务器按大小写无关读取字段。
func checkKey(seen map[string]bool, key string) error {
	folded := strings.ToLower(key)
	if seen[folded] {
		return fmt.Errorf("重复或大小写混淆的字段 %s", key)
	}
	seen[folded] = true
	return nil
}

func validateJSONKeys(dec *json.Decoder) error {
	token, err := dec.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		seen := make(map[string]bool)
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			if err := checkKey(seen, key.(string)); err != nil {
				return err
			}
			if err := validateJSONKeys(dec); err != nil {
				return err
			}
		}
	case json.Delim('['):
		for dec.More() {
			if err := validateJSONKeys(dec); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	_, err = dec.Token()
	return err
}

func validateDocument(value interface{}) error {
	if doc, ok := toDoc(value); ok {
		seen := make(map[string]bool, len(doc))
		for _, e := range doc {
			if err := checkKey(seen, e.Key); err != nil {
				return err
			}
			if err := validateDocument(e.Value); err != nil {
				return err
			}
		}
	} else if array, ok := toArray(value); ok {
		for _, item := range array {
			if err := validateDocument(item); err != nil {
				return err
			}
		}
	}
	return nil
}
