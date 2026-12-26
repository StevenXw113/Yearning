package ruleset

import (
	"fmt"

	"engine/api"
)

// HBase public IDs match the runtime JSON fields and Finding IDs. Limits,
// dependencies and supported levels come from the engine's executable policy.
func hbaseManifest() Manifest {
	m := Manifest{Dialect: DialectHBase, Scope: ScopeDataSource, RequireEnabled: true}
	for _, s := range []struct{ id, name, desc, category, effect, key, unit string }{
		{"HBaseForbidScan", "禁止 Scan", "只允许单行 Get。", "query", "prohibition", "", ""},
		{"HBaseRequireLimit", "要求显式 Limit", "Scan 必须指定 limit。", "query", "constraint", "", ""},
		{"HBaseMaxScanRows", "最大扫描行数", "按申请行数审核，未指定 limit 按 100 行计算。", "query", "constraint", "max_rows", "rows"},
		{"HBaseMinPrefixBytes", "最短扫描前缀", "按解码后字节数审核；启用后区间扫描也会命中。", "query", "constraint", "min_bytes", "bytes"},
		{"HBaseMaxColumns", "最大投影列数", "限制 Get 和 Scan 的显式投影列数。", "query", "constraint", "max_columns", "columns"},
		{"HBaseMaxScanCells", "最大申请单元格数", "Scan 申请行数乘以投影列数，不以实际返回量计算。", "query", "constraint", "max_cells", "cells"},
		{"HBaseAllowPut", "允许写入单元格", "允许写入指定行、列及时间戳的单个值。", "dml", "permission", "", ""},
		{"HBaseAllowDeleteVersion", "允许精确版本删除", "仅允许删除指定时间戳的单元格版本。", "dml", "permission", "", ""},
		{"HBaseMaxPutValueBytes", "最大写入值长度", "限制 put 解码后单元格值的字节数。", "dml", "constraint", "max_bytes", "bytes"},
		{"HBaseAllowCreateTable", "允许建表", "允许创建包含指定初始列族的表。", "schema", "permission", "", ""},
		{"HBaseAllowDropTable", "允许删除表", "所有现有列族均须在白名单内。", "schema", "permission", "", ""},
		{"HBaseAllowTruncateTable", "允许清空表", "允许清空白名单表的全部数据，须覆盖所有列族。", "schema", "permission", "", ""},
		{"HBaseAllowAddFamily", "允许新增列族", "允许在指定表上添加列族。", "schema", "permission", "", ""},
		{"HBaseAllowModifyFamily", "允许修改列族", "允许修改指定列族的版本数和 TTL。", "schema", "permission", "", ""},
		{"HBaseAllowDropFamily", "允许删除列族", "禁止删除表中最后一个列族。", "schema", "permission", "", ""},
		{"HBaseMaxFamilyVersions", "列族最大版本数", "限制建表、新增及修改列族的 max_versions。", "schema", "constraint", "max_versions", "versions"},
		{"HBaseMaxFamilyTTLSeconds", "列族最大 TTL", "限制建表、新增及修改列族的 ttl_seconds。", "schema", "constraint", "max_ttl_seconds", "seconds"},
		{"HBaseAllowCreateNamespace", "允许创建命名空间", "仅允许创建数据源指定的命名空间。", "namespace", "permission", "", ""},
		{"HBaseAllowModifyNamespace", "允许修改命名空间", "仅允许修改指定命名空间的说明。", "namespace", "permission", "", ""},
		{"HBaseAllowDropNamespace", "允许删除命名空间", "仅允许删除指定的非系统命名空间。", "namespace", "permission", "", ""},
		{"HBaseAllowGrant", "允许授予权限", "为指定用户授予表级 READ 或 WRITE 权限。", "admin", "permission", "", ""},
		{"HBaseAllowRevoke", "允许撤销权限", "撤销指定用户的表级 READ 或 WRITE 权限。", "admin", "permission", "", ""},
		{"HBaseAllowSetBalancer", "允许切换负载均衡", "调整指定集群的 Balancer 开关。", "admin", "permission", "", ""},
		{"HBaseAllowSetNormalizer", "允许切换区域归一化", "调整指定集群的 Normalizer 开关。", "admin", "permission", "", ""},
		{"HBaseAllowedTables", "表白名单", "表名不含命名空间，限制查询及表级变更。", "security", "allowlist", "tables", ""},
		{"HBaseAllowedFamilies", "列族白名单", "所有投影列或变更目标的列族均须匹配。", "security", "allowlist", "families", ""},
		{"HBaseAllowedPrincipals", "用户白名单", "限制可授予或撤销权限的用户。", "security", "allowlist", "principals", ""},
		{"HBaseAllowedNamespaces", "命名空间白名单", "限制可管理的非系统命名空间。", "security", "allowlist", "namespaces", ""},
		{"HBaseAllowedClusters", "集群白名单", "限制可调整管理开关的集群 ID。", "security", "allowlist", "clusters", ""},
		{"HBaseForceMask", "强制脱敏", "查询与导出遮蔽行键、限定符和值；不解除数据源脱敏。", "security", "enforcement", "", ""},
	} {
		r := ManifestRule{
			ID: s.id, AuditRoleField: s.id, Name: s.name, Desc: s.desc,
			Category: s.category, Effect: s.effect, Modes: []string{"write"},
			ParamKey: s.key, Unit: s.unit, ParamType: ParamTypeNone,
			DefaultLevel: LevelError, AllowedLevels: api.HBaseRuleLevels(s.id),
			Requires: api.HBaseRuleRequires(s.id),
		}
		if s.category == "query" || s.effect == "enforcement" {
			r.Modes = []string{"query"}
		}
		if s.key == "tables" || s.key == "families" {
			r.Modes = []string{"query", "write"}
		}
		if s.effect == "allowlist" {
			r.ParamType = ParamTypeString
		} else if s.key != "" {
			r.ParamType = ParamTypeInt
			r.Min, r.Max = api.HBaseRuleRange(s.id)
		}
		if s.id == "HBaseMaxScanRows" {
			r.DefaultEnabled = true
			r.DefaultParams = []byte(fmt.Sprintf(`{"max_rows":%d}`, r.Max))
		}
		r.ProductionRecommended = s.id == "HBaseRequireLimit" || s.id == "HBaseMaxScanRows" || s.id == "HBaseForceMask" || s.key == "tables" || s.key == "families"
		m.Rules = append(m.Rules, r)
	}
	return m
}
