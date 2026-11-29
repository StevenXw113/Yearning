package mongodb

import (
	"errors"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// readOnlyCommands 使用服务器的准确拼写；别名必须显式列出。
// 不含 listDatabases，也不含缺少跨请求归属校验的 getMore / killCursors。
var readOnlyCommands = map[string]struct{}{
	"find": {}, "aggregate": {}, "count": {}, "distinct": {}, "explain": {},
	"listCollections": {}, "listIndexes": {}, "collStats": {}, "collstats": {}, "dbStats": {}, "dbstats": {},
	"ping": {}, "hello": {}, "isMaster": {}, "ismaster": {}, "buildInfo": {}, "buildinfo": {},
	"serverStatus": {}, "hostInfo": {}, "connectionStatus": {}, "whatsmyuri": {}, "getParameter": {},
}

// ValidateQuery 是查询页与审核共用的安全底线，不受规则开关影响。
func ValidateQuery(cmd bson.D) error {
	if len(cmd) == 0 {
		return errors.New("MongoDB 命令不能为空")
	}
	if err := validateDocument(cmd); err != nil {
		return err
	}
	name := cmd[0].Key
	if _, ok := readOnlyCommands[name]; !ok {
		return errors.New("查询页只能执行只读命令（find / aggregate / count / distinct / listIndexes 等），不支持命令：" + name)
	}
	if err := validateScript(cmd); err != nil {
		return err
	}
	if name == "aggregate" {
		if stage, bad := writeStage(cmd); bad {
			return errors.New("aggregate 的 $out / $merge 会把结果写回集合（" + stage + "），查询页不允许执行")
		}
	}
	if name == "explain" {
		inner, ok := toDoc(cmd[0].Value)
		if !ok || len(inner) == 0 {
			return errors.New("explain 必须包含只读命令文档")
		}
		// 保守限制 explain 的内部命令，避免写命令或未知命令绕过白名单。
		return ValidateQuery(inner)
	}
	return nil
}

// QueryDocument 先做只读底线校验，再返回真正要审核的命令文档。
// explain 包着一条只读命令时，规则必须审那条内嵌命令，否则查询侧规则会被绕过。
func QueryDocument(cmd bson.D) (bson.D, error) {
	if err := ValidateQuery(cmd); err != nil {
		return nil, err
	}
	if len(cmd) > 0 && strings.EqualFold(cmd[0].Key, "explain") {
		inner, ok := toDoc(cmd[0].Value)
		if !ok {
			return nil, errors.New("explain 必须包含只读命令文档")
		}
		return inner, nil
	}
	return cmd, nil
}

// writeStage 递归检查，覆盖 $lookup / $facet / $unionWith 内的 pipeline。
func writeStage(cmd bson.D) (string, bool) {
	for _, stage := range []string{"$out", "$merge"} {
		if hasKeyRecursive(cmd, stage) {
			return stage, true
		}
	}
	return "", false
}
