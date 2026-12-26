package ruleset

import (
	"encoding/json"
	"math"
)

// ParamType describes how a rule parameter is represented in Definition.Rule.Params.
// Parameters are always encoded as a JSON object; scalar params are rejected by validators.
type ParamType string

const (
	ParamTypeNone   ParamType = "none"
	ParamTypeInt    ParamType = "int"
	ParamTypeString ParamType = "string"
)

// ManifestRule is the externally exportable metadata for one stable rule ID.
type ManifestRule struct {
	// DefaultEnabled describes the initial template, not an implicit override
	// of a stored Definition. Inverted checks require an explicit false to grant.
	DefaultEnabled        bool            `json:"default_enabled,omitempty"`
	Inverted              bool            `json:"inverted,omitempty"`
	Effect                string          `json:"effect,omitempty"`
	AllowedLevels         []string        `json:"allowed_levels,omitempty"`
	Requires              []string        `json:"requires,omitempty"`
	Min                   int             `json:"min,omitempty"`
	Max                   int             `json:"max,omitempty"`
	Unit                  string          `json:"unit,omitempty"`
	ID                    string          `json:"id"`
	AuditRoleField        string          `json:"-"`
	Name                  string          `json:"name"`
	Desc                  string          `json:"desc"`
	Category              string          `json:"category"`
	Modes                 []string        `json:"modes"`
	ParamType             ParamType       `json:"param_type"`
	ParamKey              string          `json:"param_key,omitempty"`
	DefaultParams         json.RawMessage `json:"default_params,omitempty"`
	DefaultLevel          Level           `json:"default_level"`
	SafetyBaseline        bool            `json:"safety_baseline"`
	ProductionRecommended bool            `json:"production_recommended"`
}

// SettingSpec describes an execution limit outside the finding/level model.
type SettingSpec struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	I18n string `json:"i18n"`
	Min  int    `json:"min"`
	Max  int    `json:"max"`
}

// Manifest is the rule catalog used by rule-set import, export and UI rendering.
type Manifest struct {
	Settings       []SettingSpec  `json:"settings,omitempty"`
	RequireEnabled bool           `json:"require_enabled"`
	Dialect        Dialect        `json:"dialect"`
	Scope          Scope          `json:"scope"`
	Rules          []ManifestRule `json:"rules"`
}

var mongoMaxAffectRows = SettingSpec{
	Key: "max_affect_rows", Name: "最大影响文档数", I18n: "MongoMaxAffectRows.name", Max: math.MaxInt32,
}

// mongoManifest returns the complete MongoDB data-source rule catalog.
// IDs are stable public identifiers (`mongo.*`); AuditRoleField names the matching AuditRole switch.
func mongoManifest() Manifest {
	return Manifest{
		Dialect:  DialectMongoDB,
		Settings: []SettingSpec{mongoMaxAffectRows},
		Scope:    ScopeDataSource,
		Rules: []ManifestRule{
			{ID: "mongo.runtime.writable", AuditRoleField: "MongoRequireWritable", Name: "节点可写检查", Desc: "运行时 hello 确认可写；探测失败保留 UNKNOWN。", Category: "security", Modes: []string{"write"}, ParamType: ParamTypeNone, DefaultLevel: LevelError},
			{ID: "mongo.collection.exists", AuditRoleField: "MongoRequireCollection", Name: "目标集合存在", Desc: "读取真实集合元数据；权限不足不能视为集合不存在。", Category: "structure", Modes: []string{"write", "query"}, ParamType: ParamTypeNone, DefaultLevel: LevelWarn},
			{ID: "mongo.collection.validator", AuditRoleField: "MongoRequireValidator", Name: "集合验证器", Desc: "预计最终集合必须配置 strict/error 验证器；无法推导时保留 UNKNOWN。", Category: "structure", Modes: []string{"write"}, ParamType: ParamTypeNone, DefaultLevel: LevelWarn},
			{ID: "mongo.collection.capped", AuditRoleField: "MongoForbidCappedCollection", Name: "固定大小集合限制", Desc: "当前及预计最终状态不得为 capped 集合。", Category: "structure", Modes: []string{"write"}, ParamType: ParamTypeNone, DefaultLevel: LevelWarn},
			{ID: "mongo.index_count_limit", AuditRoleField: "MongoIndexCountLimit", Name: "最终索引数量", Desc: "真实索引与本次变更合并后的数量上限，停用时不限制；无法推导时保留 UNKNOWN。", Category: "structure", Modes: []string{"write"}, ParamType: ParamTypeInt, ParamKey: "max_indexes", DefaultLevel: LevelWarn},
			{ID: "mongo.plan.collection_scan", AuditRoleField: "MongoForbidCollectionScan", Name: "全集合扫描", Desc: "仅根据真实 queryPlanner 的获胜计划识别 COLLSCAN；未知计划按配置级别处理。", Category: "performance", Modes: []string{"write", "query"}, ParamType: ParamTypeNone, DefaultLevel: LevelWarn},
			{ID: "mongo.plan.blocking_sort", AuditRoleField: "MongoForbidBlockingSort", Name: "阻塞排序", Desc: "仅根据真实获胜计划识别阻塞 SORT，排除被拒绝的候选计划。", Category: "performance", Modes: []string{"write", "query"}, ParamType: ParamTypeNone, DefaultLevel: LevelWarn},
			{
				ID: "mongo.empty_filter", AuditRoleField: "MongoForbidEmptyFilter", Name: "写入过滤条件检查",
				Desc: "检查 update、delete 是否使用非空 filter，避免无条件更新或删除文档。", Category: "security", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelError, SafetyBaseline: true, ProductionRecommended: true,
			},
			{
				ID: "mongo.dangerous_command", AuditRoleField: "MongoForbidDangerous", Name: "高危命令检查",
				Desc: "检查 dropDatabase、eval、mapReduce 等高危命令；未适配命令仍由执行能力检查拒绝。", Category: "security", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelError, SafetyBaseline: true, ProductionRecommended: true,
			},
			{
				ID: "mongo.where", AuditRoleField: "MongoForbidWhere", Name: "服务端脚本条件检查",
				Desc: "检查 $where 条件，避免在数据库服务端执行 JavaScript。", Category: "security", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelError, SafetyBaseline: true, ProductionRecommended: true,
			},
			{
				ID: "mongo.collection.drop", AuditRoleField: "MongoForbidDropCollection", Name: "集合删除",
				Desc: "检查删除集合的操作。", Category: "security", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelError, SafetyBaseline: true, ProductionRecommended: true,
			},
			{
				ID: "mongo.collection.rename", AuditRoleField: "MongoForbidRenameCollection", Name: "集合重命名",
				Desc: "检查重命名集合的操作。", Category: "security", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelError, SafetyBaseline: true, ProductionRecommended: true,
			},
			{
				ID: "mongo.system_collection", AuditRoleField: "MongoForbidSystemCollection", Name: "系统集合保护",
				Desc: "保护 system.* 系统集合，检查对其结构及文档的变更。", Category: "security", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelError, SafetyBaseline: true, ProductionRecommended: true,
			},
			{
				ID: "mongo.account.privilege", AuditRoleField: "MongoForbidAdminCommand", Name: "账号与权限变更",
				Desc: "检查账号创建、删除及权限变更；未适配命令仍不可执行。", Category: "security", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelError, SafetyBaseline: true, ProductionRecommended: true,
			},
			{
				ID: "mongo.immutable_id", AuditRoleField: "MongoForbidImmutableId", Name: "文档标识保护",
				Desc: "检查更新是否修改不可变的 _id 字段。", Category: "security", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelError, SafetyBaseline: true, ProductionRecommended: true,
			},
			{
				ID: "mongo.upsert", AuditRoleField: "MongoForbidUpsert", Name: "未命中插入检查",
				Desc: "检查 upsert 写入，更新未匹配时可能新增文档。", Category: "security", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelError, SafetyBaseline: true,
			},
			{
				ID: "mongo.multi_write", AuditRoleField: "MongoForbidMultiWrite", Name: "多文档写入检查",
				Desc: "检查单个 update、delete 子句是否可能修改多条文档。", Category: "security", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelError, SafetyBaseline: true, ProductionRecommended: true,
			},
			{
				ID: "mongo.capped_convert", AuditRoleField: "MongoForbidCappedConvert", Name: "固定容量集合转换检查",
				Desc: "检查 convertToCapped 转换，评估集合重建、数据保留和不可逆影响。", Category: "structure", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelError, SafetyBaseline: true, ProductionRecommended: true,
			},
			{
				ID: "mongo.coll_mod", AuditRoleField: "MongoForbidCollMod", Name: "集合属性变更检查",
				Desc: "检查 collMod 对集合校验、TTL 和索引属性的修改。", Category: "structure", Modes: []string{"write"},
				ParamType: ParamTypeNone, DefaultLevel: LevelWarn,
			},
			{
				ID: "mongo.index_key_limit", AuditRoleField: "MongoIndexKeyLimit", Name: "索引键数上限",
				Desc: "单个索引的键数上限；停用时不检查。", Category: "structure", Modes: []string{"write"},
				ParamType: ParamTypeInt, ParamKey: "max_keys", DefaultLevel: LevelWarn,
			},
			{
				ID: "mongo.index_name_spec", AuditRoleField: "MongoIndexNameSpec", Name: "索引命名正则",
				Desc: "索引名称必须匹配此正则表达式，例如 ^idx_；停用时不检查。", Category: "structure", Modes: []string{"write"},
				ParamType: ParamTypeString, ParamKey: "pattern", DefaultLevel: LevelWarn,
			},
			{
				ID: "mongo.collection_prefix", AuditRoleField: "MongoCollectionPrefix", Name: "集合名前缀",
				Desc: "集合名必须使用指定前缀；停用时不检查。", Category: "structure", Modes: []string{"write"},
				ParamType: ParamTypeString, ParamKey: "prefix", DefaultLevel: LevelWarn,
			},
			{
				ID: "mongo.max_collection_name_len", AuditRoleField: "MongoMaxCollectionNameLen", Name: "集合名长度上限",
				Desc: "集合名长度上限；停用时不检查。", Category: "structure", Modes: []string{"write"},
				ParamType: ParamTypeInt, ParamKey: "max_length", DefaultLevel: LevelWarn,
			},
			{
				ID: "mongo.regex_unanchored", AuditRoleField: "MongoRegexUnanchored", Name: "正则前缀锚定检查",
				Desc: "检查未以 ^ 锚定的 $regex；这类匹配可能增加扫描量，是否利用索引需结合实际计划判断。", Category: "performance", Modes: []string{"write", "query"},
				ParamType: ParamTypeNone, DefaultLevel: LevelWarn,
			},
			{
				ID: "mongo.negation_operator", AuditRoleField: "MongoNegationOperator", Name: "否定操作符检查",
				Desc: "检查 $ne、$nin、$not、$nor 等否定条件，评估选择性和扫描成本。", Category: "performance", Modes: []string{"write", "query"},
				ParamType: ParamTypeNone, DefaultLevel: LevelWarn,
			},
			{
				ID: "mongo.or_clause", AuditRoleField: "MongoOrClause", Name: "或条件检查",
				Desc: "检查 $or 条件的各分支，评估索引覆盖及全集合扫描风险。", Category: "performance", Modes: []string{"write", "query"},
				ParamType: ParamTypeNone, DefaultLevel: LevelWarn,
			},
			{
				ID: "mongo.large_in_list", AuditRoleField: "MongoLargeInList", Name: "IN 列表长度上限",
				Desc: "$in 列表元素个数上限；停用时不检查。", Category: "performance", Modes: []string{"write", "query"},
				ParamType: ParamTypeInt, ParamKey: "max_items", DefaultLevel: LevelWarn,
			},
			{
				ID: "mongo.query.no_filter", AuditRoleField: "MongoQueryForbidNoFilter", Name: "查询过滤条件检查",
				Desc: "检查 find 的 filter，以及 aggregate 首阶段是否包含非空 $match。", Category: "performance", Modes: []string{"query"},
				ParamType: ParamTypeNone, DefaultLevel: LevelWarn,
			},
			{
				ID: "mongo.query.no_lookup", AuditRoleField: "MongoQueryForbidLookup", Name: "关联查询检查",
				Desc: "检查 $lookup、$graphLookup 等关联阶段的读取成本。", Category: "performance", Modes: []string{"query"},
				ParamType: ParamTypeNone, DefaultLevel: LevelWarn,
			},
			{
				ID: "mongo.query.no_limit", AuditRoleField: "MongoQueryForbidNoLimit", Name: "排序查询行数限制",
				Desc: "检查带 sort 的 find 是否设置正整数 limit；返回行数限制不等于扫描量限制。", Category: "performance", Modes: []string{"query"},
				ParamType: ParamTypeNone, DefaultLevel: LevelWarn,
			},
		},
	}
}
