package datasource

import (
	"fmt"
	"strings"

	model "engine/internal/sourceconn"
)

// excludeDbList 解析数据源的排除库列表（逗号分隔，容忍空白）。
// 语义：这些库在「隐藏排除库」开启时不出现在库/表列表里。
func excludeDbList(src *model.CoreDataSource) []string {
	if src == nil {
		return nil
	}
	out := make([]string, 0, 4)
	for _, v := range strings.Split(src.ExcludeDbList, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// excludedSchemas 返回需要从库列表里剔除的名字：系统库 + （按需）用户排除库。
func excludedSchemas(sysSchemas []string, src *model.CoreDataSource, hideExcluded bool) []string {
	out := append([]string(nil), sysSchemas...)
	if hideExcluded {
		out = append(out, excludeDbList(src)...)
	}
	return out
}

// treeNodes 生成前端左树节点：meta/isLeaf/db_type 决定层级语义。
// key 与 title 同名（集合/表名本身），供前端右键生成对应语句。
func treeNodes(names []string, meta string, isLeaf bool, dbType int) []map[string]any {
	out := make([]map[string]any, 0, len(names))
	for _, n := range names {
		out = append(out, map[string]any{
			"title": n, "key": n, "meta": meta, "isLeaf": isLeaf, "db_type": dbType,
		})
	}
	return out
}

// sqlTreeNodes 生成 SQL 家族（MySQL / Doris）的左树节点。
// 表节点的 key 带库名前缀（`db`.`table`），前端右键据此生成
// `select * from `db`.`table“（见 front/src/views/query/tree.vue）。
func sqlTreeNodes(names []string, db, meta string, isLeaf bool, dbType int) []map[string]any {
	out := make([]map[string]any, 0, len(names))
	for _, n := range names {
		key := n
		if meta == "Table" {
			key = fmt.Sprintf("`%s`.`%s`", db, n)
		}
		out = append(out, map[string]any{
			"title": n, "key": key, "meta": meta, "isLeaf": isLeaf, "db_type": dbType,
		})
	}
	return out
}

// joinComma 把名字列表拼成逗号分隔的摘要（AI 审阅用的结构描述）。
func joinComma(names []string) string { return strings.Join(names, ", ") }
