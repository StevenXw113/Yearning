// Package api 是主服务(Yearning)与审核引擎(engine)之间的线缆契约，
// 本包即契约的唯一权威定义(手写 struct)。MySQL 规则保持顶层字段；
// MongoDB / Redis 规则采用各自命名空间；规则统一由 RuleSet 承载。
package api

import "encoding/json"

// DataSource 数据源连接信息。密码仅用于建立到目标库的连接,绝不落日志。
type DataSource struct {
	// Set only by the host from the persisted datasource, never an order field.
	TestAdvisory     bool              `json:"test_advisory,omitempty"`
	ExcludeDbList    string            `json:"exclude_db_list,omitempty"`
	InsulateWordList string            `json:"insulate_word_list,omitempty"`
	Production       bool              `json:"production"`
	SourceID         string            `json:"source_id,omitempty"`
	Connection       *ConnectionConfig `json:"connection,omitempty"`
	Ip               string            `json:"ip"`
	Port             int32             `json:"port"`
	Username         string            `json:"username"`
	Password         string            `json:"password"`
	Ca               string            `json:"ca"`
	Cert             string            `json:"cert"`
	Key              string            `json:"key"`
	Kind             string            `json:"kind"` // "mysql" / "mongodb" / "redis" / "postgres" / "doris" / "hbase"
	// AuthDb MongoDB 认证库(连接串 authSource)。空 = 默认 admin;
	// 账号建在业务库上的部署(authSource=业务库名)必须显式指定,否则连不上。
	AuthDb string `json:"auth_db"`
}

// AuditRole 审核规则,与 Yearning engine.AuditRole 对齐。
// MySQL 字段保持顶层；MongoDB / Redis 配置分别存入 mongodb / redis 命名空间。
// rule_levels 为每条规则的级别覆盖(key=字段名,value=error/warn/observe,缺省 error)。
type AuditRole struct {
	DdlCheckColumnNullable         bool   `json:"ddl_check_column_nullable"`
	DdlPrimaryKeyMust              bool   `json:"ddl_primary_key_must"`
	DdlEnableAutoIncrement         bool   `json:"ddl_enable_auto_increment"`
	DdlEnableAcrossDbRename        bool   `json:"ddl_enable_across_db_rename"`
	DdlEnableNullIndexName         bool   `json:"ddl_enable_null_index_name"`
	DdlMaxKey                      uint32 `json:"ddl_max_key"`
	DmlAllowInsertNull             bool   `json:"dml_allow_insert_null"`
	DdlImplicitTypeConversion      bool   `json:"ddl_implicit_type_conversion"`
	DmlSelect                      bool   `json:"dml_select"`
	DmlTransaction                 bool   `json:"dml_transaction"`
	DmlAllowLimitStmt              bool   `json:"dml_allow_limit_stmt"`
	DmlInsertColumns               bool   `json:"dml_insert_columns"`
	DmlMaxInsertRows               int32  `json:"dml_max_insert_rows"`
	DmlWhere                       bool   `json:"dml_where"`
	DmlWhereExprValueIsNull        bool   `json:"dml_where_expr_value_is_null"`
	DmlOrder                       bool   `json:"dml_order"`
	DmlInsertMustExplicitly        bool   `json:"dml_insert_must_explicitly"`
	DdlEnablePrimaryKey            bool   `json:"ddl_enable_primary_key"`
	DdlCheckTableComment           bool   `json:"ddl_check_table_comment"`
	DdlCheckColumnComment          bool   `json:"ddl_check_column_comment"`
	DdlCheckColumnDefault          bool   `json:"ddl_check_column_default"`
	DdlEnableAutoincrementInit     bool   `json:"ddl_enable_autoincrement_init"`
	DdlEnableAutoincrementUnsigned bool   `json:"ddl_enable_autoincrement_unsigned"`
	DdlEnableDropTable             bool   `json:"ddl_enable_drop_table"`
	DdlEnableDropDatabase          bool   `json:"ddl_enable_drop_database"`
	DdlIndexNameSpec               bool   `json:"ddl_index_name_spec"`
	DdlMaxKeyParts                 uint32 `json:"ddl_max_key_parts"`
	DdlMaxCharLength               uint32 `json:"ddl_max_char_length"`
	MaxTableNameLen                int32  `json:"max_table_name_len"`
	MaxAffectRows                  uint32 `json:"max_affect_rows"`
	MaxDdlAffectRows               uint32 `json:"max_ddl_affect_rows"`
	SupportCharset                 string `json:"support_charset"`
	SupportCollation               string `json:"support_collation"`
	CheckIdentifier                bool   `json:"check_identifier"`
	MustHaveColumns                string `json:"must_have_columns"`
	DdlMultiToCommit               bool   `json:"ddl_multi_to_commit"`
	DdlAllowColumnType             bool   `json:"ddl_allow_column_type"`
	DdlAllowPriNotInt              bool   `json:"ddl_allow_pri_not_int"`
	DdlAllowMultiAlter             bool   `json:"ddl_allow_multi_alter"`
	DdlEnableForeignKey            bool   `json:"ddl_enable_foreign_key"`
	DdlTablePrefix                 string `json:"ddl_table_prefix"`
	DdlColumnsMustHaveIndex        string `json:"ddl_columns_must_have_index"`
	DdlAllowChangeColumnPosition   bool   `json:"ddl_allow_change_column_position"`
	DdlCheckFloatDouble            bool   `json:"ddl_check_float_double"`
	AllowCreateView                bool   `json:"allow_create_view"`
	AllowCreateViewWithSelectStar  bool   `json:"allow_create_view_with_select_star"`
	AllowCreatePartition           bool   `json:"allow_create_partition"`
	AllowSpecialType               bool   `json:"allow_special_type"`
	PriRollBack                    bool   `json:"pri_roll_back"`
	// RuleLevels 规则级别:key 为规则集里的字段名(与前端规则开关同名),
	// value 取 error/warn/observe。缺省 error(命中即拦截);warn 提示不拦、
	// observe 只记录不拦,用于新规则灰度上线。
	RuleLevels map[string]string `json:"rule_levels"`
	// DdlForbidTruncate 自研规则开关(internal/customrules):true = 禁止 TRUNCATE。
	DdlForbidTruncate bool `json:"ddl_forbid_truncate"`

	MongoRules `json:"mongodb"`

	HBaseRules    `json:"hbase,omitzero"`
	RedisRules    `json:"redis"`
	PostgresRules `json:"postgres"`

	// ------- Doris 建表审核规则(internal/dorischeck,自研)-------
	// Doris 兼容 MySQL 协议与查询/DML 语法,但建表 DDL 是自有语法
	// (DISTRIBUTED BY / PROPERTIES / KEY 模型),MySQL 解析器解析不了。
	// DorisRequireDistribution 建表必须有 DISTRIBUTED BY(否则默认随机分桶,不可控),默认拦截。
	DorisRequireDistribution bool `json:"doris_require_distribution"`
	// DorisBucketLimit BUCKETS 数量上限,0 = 不限制。
	DorisBucketLimit int32 `json:"doris_bucket_limit"`
	// DorisReplicationNum 期望副本数,0 = 不校验。
	DorisReplicationNum int32 `json:"doris_replication_num"`
	// DorisKeyModel 是否提示 KEY 数据模型(聚合模型写入有约束)。
	DorisKeyModel bool `json:"doris_key_model"`
}

// MongoRules contains MongoDB switches, execution limits and level overrides.
type MongoRules struct {
	MongoRequireWritable        bool  `json:"mongo_require_writable"`
	MongoRequireCollection      bool  `json:"mongo_require_collection"`
	MongoRequireValidator       bool  `json:"mongo_require_validator"`
	MongoForbidCappedCollection bool  `json:"mongo_forbid_capped_collection"`
	MongoIndexCountLimit        int32 `json:"mongo_index_count_limit"`
	MongoForbidCollectionScan   bool  `json:"mongo_forbid_collection_scan"`
	MongoForbidBlockingSort     bool  `json:"mongo_forbid_blocking_sort"`
	// ------- MongoDB 审核规则(internal/mongocheck,自研)-------
	// 语义与 SQL 侧一致:开关可关,级别走 RuleLevels(key=字段名)。
	MongoForbidEmptyFilter    bool `json:"mongo_forbid_empty_filter"`
	MongoForbidDangerous      bool `json:"mongo_forbid_dangerous"`
	MongoForbidWhere          bool `json:"mongo_forbid_where"`
	MongoForbidDropCollection bool `json:"mongo_forbid_drop_collection"`
	// MongoMaxAffectRows 单次 update/delete 允许命中的文档数上限,0 = 不限制。
	// 注意:这是**执行期**限制(静态审核拿不到命中数),引擎侧只透传配置,
	// 真正的判定在主程序抓取前镜像时进行。
	MongoMaxAffectRows          int32 `json:"mongo_max_affect_rows"`
	MongoForbidSystemCollection bool  `json:"mongo_forbid_system_collection"`
	MongoForbidAdminCommand     bool  `json:"mongo_forbid_admin_command"`
	// MongoForbidImmutableId 禁止修改 _id(不可变字段:$set/$unset/$rename/替换文档)。
	MongoForbidImmutableId bool `json:"mongo_forbid_immutable_id"`
	MongoForbidUpsert      bool `json:"mongo_forbid_upsert"`
	MongoForbidMultiWrite  bool `json:"mongo_forbid_multi_write"`

	// ------- MongoDB 结构类规则(默认 warn,避免误报影响提交)-------
	// MongoForbidCappedConvert:convertToCapped 会重建集合(不可逆),默认拦截。
	MongoForbidCappedConvert bool `json:"mongo_forbid_capped_convert"`
	MongoForbidCollMod       bool `json:"mongo_forbid_coll_mod"`
	// MongoIndexKeyLimit 单索引键数上限,0 = 不限制(Mongo 自身上限 32)。
	MongoIndexKeyLimit int32 `json:"mongo_index_key_limit"`
	// MongoIndexNameSpec 索引命名规范(正则,空 = 规则不生效)。
	MongoIndexNameSpec string `json:"mongo_index_name_spec"`
	// MongoCollectionPrefix 集合名前缀规范(空 = 规则不生效)。
	MongoCollectionPrefix string `json:"mongo_collection_prefix"`
	// MongoMaxCollectionNameLen 集合名长度上限,0 = 不限制。
	MongoMaxCollectionNameLen int32 `json:"mongo_max_collection_name_len"`

	// ------- MongoDB 性能类规则(默认 warn,只提示不拦;前 4 条变更与查询两模式通用)-------
	MongoRegexUnanchored  bool `json:"mongo_regex_unanchored"`
	MongoNegationOperator bool `json:"mongo_negation_operator"`
	MongoOrClause         bool `json:"mongo_or_clause"`
	// MongoLargeInList $in 元素个数上限,0 = 不限制。
	MongoLargeInList int32 `json:"mongo_large_in_list"`
	// 以下 3 条只适用于查询模式。
	MongoQueryForbidNoFilter bool `json:"mongo_query_forbid_no_filter"`
	MongoQueryForbidLookup   bool `json:"mongo_query_forbid_lookup"`
	MongoQueryForbidNoLimit  bool `json:"mongo_query_forbid_no_limit"`

	RuleLevels map[string]string `json:"rule_levels"`
}

// RedisRules contains Redis switches, limits and level overrides.
type RedisRules struct {
	// ------- Redis 审核规则(internal/redischeck,自研)-------
	// 每个开关与一条规则一一对应(名称一致),由 archguard 核对。
	// --- 基础校验与权限 ---
	RedisCommandSyntax           bool   `json:"redis_command_syntax"`
	RedisUnknownCommand          bool   `json:"redis_unknown_command"`
	RedisKeyExtraction           bool   `json:"redis_key_extraction"`
	RedisKeyPrefix               string `json:"redis_key_prefix"`
	RedisMaxKeyLen               int32  `json:"redis_max_key_len"`
	RedisForbiddenKeyPattern     string `json:"redis_forbidden_key_pattern"`
	RedisSensitiveKeyAccess      string `json:"redis_sensitive_key_access"`
	RedisDbScope                 string `json:"redis_db_scope"`
	RedisForbidConnectionControl bool   `json:"redis_forbid_connection_control"`
	// --- 危险命令与管理命令 ---
	RedisForbidDangerous     bool `json:"redis_forbid_dangerous"`
	RedisForbidAdmin         bool `json:"redis_forbid_admin"`
	RedisForbidDebug         bool `json:"redis_forbid_debug"`
	RedisForbidMonitor       bool `json:"redis_forbid_monitor"`
	RedisForbidAclChange     bool `json:"redis_forbid_acl_change"`
	RedisForbidModuleChange  bool `json:"redis_forbid_module_change"`
	RedisForbidReplica       bool `json:"redis_forbid_replica"`
	RedisForbidClusterChange bool `json:"redis_forbid_cluster_change"`
	RedisForbidPersistence   bool `json:"redis_forbid_persistence"`
	RedisForbidMigration     bool `json:"redis_forbid_migration"`
	RedisForbidMove          bool `json:"redis_forbid_move"`
	// --- 读取与扫描 ---
	RedisForbidKeysCommand  bool  `json:"redis_forbid_keys_command"`
	RedisForbidRandomKey    bool  `json:"redis_forbid_random_key"`
	RedisScanMatchRequired  bool  `json:"redis_scan_match_required"`
	RedisMaxScanCount       int32 `json:"redis_max_scan_count"`
	RedisFullCollectionRead bool  `json:"redis_full_collection_read"`
	RedisMaxReadElements    int32 `json:"redis_max_read_elements"`
	RedisMaxReadKeys        int32 `json:"redis_max_read_keys"`
	RedisExpensiveRead      bool  `json:"redis_expensive_read"`
	// --- 写入与数据变更 ---
	RedisMaxValueSize       int32 `json:"redis_max_value_size"`
	RedisMaxCommandPayload  int32 `json:"redis_max_command_payload"`
	RedisMaxWriteKeys       int32 `json:"redis_max_write_keys"`
	RedisMaxWriteElements   int32 `json:"redis_max_write_elements"`
	RedisNonIdempotentWrite bool  `json:"redis_non_idempotent_write"`
	RedisLargeOffsetWrite   int32 `json:"redis_large_offset_write"`
	RedisForbidRename       bool  `json:"redis_forbid_rename"`
	RedisCopyOverwrite      bool  `json:"redis_copy_overwrite"`
	RedisStoreOperation     bool  `json:"redis_store_operation"`
	// --- TTL 与缓存规范 ---
	RedisRequireTtl         bool  `json:"redis_require_ttl"`
	RedisTtlLossOnOverwrite bool  `json:"redis_ttl_loss_on_overwrite"`
	RedisForbidPersist      bool  `json:"redis_forbid_persist"`
	RedisMinTtl             int32 `json:"redis_min_ttl"`
	RedisMaxTtl             int32 `json:"redis_max_ttl"`
	RedisImmediateExpire    bool  `json:"redis_immediate_expire"`
	// --- 删除与大 Key ---
	RedisDeleteKey          bool   `json:"redis_delete_key"`
	RedisMaxDeleteKeys      int32  `json:"redis_max_delete_keys"`
	RedisProtectedKeyDelete string `json:"redis_protected_key_delete"`
	RedisLargeRangeDelete   bool   `json:"redis_large_range_delete"`
	// --- 事务、脚本与特殊操作 ---
	RedisForbidScript           bool `json:"redis_forbid_script"`
	RedisForbidScriptManagement bool `json:"redis_forbid_script_management"`
	RedisForbidWatch            bool `json:"redis_forbid_watch"`
	RedisForbidBlockingCommand  bool `json:"redis_forbid_blocking_command"`
	RedisForbidSubscription     bool `json:"redis_forbid_subscription"`
	RedisStreamStateChange      bool `json:"redis_stream_state_change"`

	RuleLevels map[string]string `json:"rule_levels"`
}

// Order 工单(用于 Exec),字段与 Yearning CoreSqlOrder 对齐。
type Order struct {
	WorkId      string `json:"work_id"`
	Username    string `json:"username"`
	Status      uint32 `json:"status"`
	Type        int32  `json:"type"` // 1 dml, 0 ddl
	Backup      uint32 `json:"backup"`
	Idc         string `json:"idc"`
	Source      string `json:"source"`
	SourceId    string `json:"source_id"`
	DataBase    string `json:"data_base"`
	Table       string `json:"table"`
	Date        string `json:"date"`
	Sql         string `json:"sql"`
	Text        string `json:"text"`
	Assigned    string `json:"assigned"`
	Delay       string `json:"delay"`
	RealName    string `json:"real_name"`
	ExecuteTime string `json:"execute_time"`
	CurrentStep int32  `json:"current_step"`
	OscInfo     string `json:"osc_info"`
	File        string `json:"file"`
}

// Record 单条语句审核/执行记录,与 Yearning engine.Record 对齐。
type Record struct {
	Plan             json.RawMessage `json:"plan,omitempty"`
	Findings         []Finding       `json:"findings,omitempty"`
	DorisFindings    []DorisFinding  `json:"doris_findings,omitempty"`
	ExecutionState   string          `json:"execution_state,omitempty"`
	Affected         uint64          `json:"affected"`
	AffectedKnown    bool            `json:"affected_known"`
	AffectUnit       string          `json:"affect_unit,omitempty"`
	Sql              string          `json:"sql"`
	AffectRows       uint32          `json:"affect_rows"`
	Status           string          `json:"status"`
	Error            string          `json:"error"`
	Level            uint32          `json:"level"` // critical=0 error=1 warning=2 info=3 debug=4
	ExecTime         string          `json:"exec_time"`
	Table            string          `json:"table"`
	Schema           string          `json:"schema"`
	IsOsc            bool            `json:"is_osc"`
	InsulateWordList []string        `json:"insulate_word_list"`
	// Rollback 该语句的回滚语句(执行前抓取前镜像生成,可能为空)。
	Rollback string `json:"rollback"`
	// RuleID / RuleIDs 稳定规则 ID。RuleID 为单命中主 ID，RuleIDs 汇总全部命中。
	RuleID              string   `json:"rule_id,omitempty"`
	RuleIDs             []string `json:"rule_ids,omitempty"`
	RequiresDBAApproval bool     `json:"requires_dba_approval,omitempty"`
}

// DorisFinding preserves unavailable evidence instead of treating it as PASS.
type DorisFinding struct {
	RuleID  string `json:"rule_id"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Risk    string `json:"risk,omitempty"`
	Action  string `json:"action,omitempty"`
	Message string `json:"message"`
}

// KeyState 键状态快照（Redis）：由调用方探测后传入，引擎不连库。
// 缺键 = 未探测到，规则按未知处理、不据此拦截。
type KeyState struct {
	Type string `json:"type"` // none / string / hash / list / set / zset / stream
	Size int64  `json:"size"` // 字节数（MEMORY USAGE），取不到为 0
	Len  int64  `json:"len"`  // 元素数（HLEN/LLEN/SCARD/ZCARD/XLEN），取不到为 0
}

type CheckRequest struct {
	Actor  string      `json:"actor,omitempty"`
	Sql    string      `json:"sql"`
	Schema string      `json:"schema"`
	Source *DataSource `json:"source"`
	Lang   string      `json:"lang"`
	// RuleSet 本次审核使用的规则集，是唯一的规则契约。
	RuleSet *AuditRole `json:"rule_set,omitempty"`
	// KeySnapshot 由调用方探测后传入的键状态；缺键 = 未探测，规则不得判「不存在」。
	// 当前 Redis 引擎在连接前自行完成元数据探测。
	KeySnapshot map[string]KeyState `json:"key_snapshot,omitempty"`
	// CommandCount 本次提交包含的命令数（单命令入口为 1），供事务上限规则判定。
	CommandCount int `json:"command_count,omitempty"`
	// Mode 审核模式:空 / "write" = 变更命令审核(申请页检测、工单执行前复检),
	// "query" = 只读命令审核(查询页)。
	// 空值按 write 处理;不靠命令名自动推断模式——
	// 申请页里填 find 必须报「不是变更命令」,而不是悄悄按查询规则放行。
	Mode string `json:"mode"`
}

// DBAApproval 各引擎高危操作特批凭据。Approved、Approver、Reason 缺一不可；
// 引擎在连接数据源前校验，失败即阻断。
type DBAApproval struct {
	Approved bool   `json:"approved"`
	Approver string `json:"approver"`
	Reason   string `json:"reason"`
}

type CheckReply struct {
	Ok      bool      `json:"ok"`
	Error   string    `json:"error"`
	Records []*Record `json:"records"`
}

type MergeAlterTablesRequest struct {
	Sqls string `json:"sqls"`
}

type MergeAlterTablesReply struct {
	Ok    bool   `json:"ok"`
	Error string `json:"error"`
	Sql   string `json:"sql"`
}

type ExecRequest struct {
	Actor         string                  `json:"actor,omitempty"`
	Authorization *ExecutionAuthorization `json:"authorization,omitempty"`
	Order         *Order                  `json:"order"`
	// RuleSet 本次执行使用的规则集，是唯一的规则契约。
	RuleSet       *AuditRole  `json:"rule_set,omitempty"`
	Source        *DataSource `json:"source"`
	MaxAffectRows uint32      `json:"max_affect_rows"`
	// DBAApproval 高危操作特批。缺失或不完整时在连接前阻断。
	DBAApproval *DBAApproval `json:"dba_approval,omitempty"`
}

type ExecReply struct {
	RecoveryPlan   string    `json:"recovery_plan,omitempty"`
	ExecutionState string    `json:"execution_state,omitempty"`
	Affected       uint64    `json:"affected"`
	AffectedKnown  bool      `json:"affected_known"`
	AffectUnit     string    `json:"affect_unit,omitempty"`
	Ok             bool      `json:"ok"`
	Error          string    `json:"error"`
	Records        []*Record `json:"records"` // 逐条执行明细(影响行/错误/回滚)。
	// Rollback 整单回滚语句(binlog 抓取,按事件逆序,每条语句一个元素)。
	Rollback []string `json:"rollback"`
}

type QueryRequest struct {
	Actor            string     `json:"actor,omitempty"`
	RuleSet          *AuditRole `json:"rule_set,omitempty"`
	Sql              string     `json:"sql"`
	Limit            uint64     `json:"limit"`
	InsulateWordList string     `json:"insulate_word_list"`
	// Kind 数据源方言(mysql / postgres / mongodb / redis)。查询预检据此选原生数据库;
	// 必须显式指定。
	Kind   string      `json:"kind"`
	Source *DataSource `json:"source,omitempty"`
	Schema string      `json:"schema,omitempty"`
}

type QueryReply struct {
	Ok      bool      `json:"ok"`
	Error   string    `json:"error"`
	Records []*Record `json:"records"`
}
