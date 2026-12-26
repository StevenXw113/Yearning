export default {
  ruleShowSources: '查看数据源',
  ruleType: '规则类型',
  rulePolicy: '规则集',
  rulePolicyName: '规则集名称',
  ruleVersion: '版本 {version}',
  ruleMoreSources: '另有 {count} 个',
  ruleLessSources: '收起',
  ruleAllCategories: '全部分类',
  ruleAllStates: '全部状态',
  ruleOn: '已启用',
  ruleOff: '未启用',
  ruleChanged: '已修改',
  ruleMatches: '匹配 {count} / {total} 条',
  ruleEnabledCount: '已启用 {count} 条',
  ruleClearFilters: '清空筛选',
  ruleNoMatches: '没有符合筛选条件的规则',
  ruleReview: '查看修改 ({count})',
  ruleBefore: '修改前',
  ruleAfter: '修改后',
  ruleUndo: '撤销',
  ruleSaved: '规则集已保存',
  ruleLocate: '定位规则',
  ruleImpact: '保存后影响 {count} 个数据源',
  ruleDiscardTitle: '放弃未保存的修改？',
  ruleDiscardBody: '离开后，这些修改将无法恢复。',
  ruleDiscard: '放弃修改',
  ruleKeepEditing: '继续编辑',
  rulePending: '请等待当前操作完成。',
  ruleFinishFirst: '请先保存或撤销修改。',
  ruleDescription: '规则说明',
  ruleTextSearch: '搜索规则名称、表达式或描述',
  ruleTextEmpty: '还没有文本规则',
  ruleLoadFailed: '规则加载失败，请重试。',
  HBaseAllowDropTable: { name: '允许删除表', desc: '管理源专用，须明确确认目标并匹配白名单。' },
  HBaseAllowTruncateTable: { name: '允许截断表（保留分区）', desc: '管理源专用，须明确确认目标并匹配白名单。' },
  HBaseAllowDropFamily: { name: '允许删除列族', desc: '管理源专用，须明确确认目标并匹配白名单。' },
  HBaseAllowModifyFamily: { name: '允许覆盖列族版本数和 TTL', desc: '管理源专用，须明确确认目标并匹配白名单。' },
  HBaseAllowCreateNamespace: { name: '允许创建命名空间', desc: '管理源专用，须明确确认目标并匹配白名单。' },
  HBaseAllowModifyNamespace: { name: '允许更新命名空间描述', desc: '管理源专用，须明确确认目标并匹配白名单。' },
  HBaseAllowDropNamespace: { name: '允许删除空命名空间', desc: '管理源专用，须明确确认目标并匹配白名单。' },
  HBaseAllowGrant: { name: '允许授予表级 READ / WRITE', desc: '管理源专用，须明确确认目标并匹配白名单。' },
  HBaseAllowRevoke: { name: '允许撤销表级 READ / WRITE', desc: '管理源专用，须明确确认目标并匹配白名单。' },
  HBaseAllowSetBalancer: { name: '允许切换集群负载均衡', desc: '管理源专用，须明确确认目标并匹配白名单。' },
  HBaseAllowSetNormalizer: { name: '允许切换集群 Region 规范化', desc: '管理源专用，须明确确认目标并匹配白名单。' },
  HBaseAllowedPrincipals: { name: 'ACL 用户白名单', desc: '英文逗号分隔，不含空格或通配符，区分大小写。' },
  HBaseAllowedNamespaces: { name: '管理命名空间白名单', desc: '不允许系统命名空间，英文逗号分隔，不含空格或通配符，区分大小写。' },
  HBaseAllowedClusters: { name: '管理集群 ID 白名单', desc: '英文逗号分隔，不含空格或通配符，区分大小写。' },
  HBaseAllowPut: { name: '允许单元格写入', desc: '仅适用于独立变更源，须配置表和列族白名单。' },
  HBaseAllowDeleteVersion: { name: '允许删除指定版本', desc: '仅适用于独立变更源，须配置表和列族白名单。' },
  HBaseAllowCreateTable: { name: '允许创建表', desc: '仅适用于独立变更源，须配置表和列族白名单。' },
  HBaseAllowAddFamily: { name: '允许新增列族', desc: '仅适用于独立变更源，须配置表和列族白名单。' },
  HBaseForbidScan: { name: '禁止扫描', desc: '检查 Scan 操作，不影响按 RowKey 单行 Get。' },
  HBaseRequireLimit: { name: '扫描必须指定行数', desc: '检查 Scan 是否显式指定 limit。' },
  HBaseMaxScanRows: { name: '扫描申请行数上限', desc: '按申请值审核，未填 limit 视为 100。停用时沿用 100 行硬上限。' },
  HBaseMinPrefixBytes: { name: '前缀最短字节数', desc: '大于 0 时，起止范围扫描或解码后前缀字节数不足会命中规则。' },
  HBaseMaxColumns: { name: '投影列数上限', desc: '适用于 Get 和 Scan。停用时沿用 16 列硬上限。' },
  HBaseAllowedTables: { name: '允许访问的表', desc: '区分大小写，英文逗号分隔，无空格、通配符或命名空间。停用时查询不额外受限，相关变更须启用并填写。' },
  HBaseAllowedFamilies: { name: '允许访问的列族', desc: '每个投影列均须满足。英文逗号分隔，不含空格，停用时查询不额外受限，相关变更须启用并填写。' },
  HBaseForceMask: { name: '强制结果脱敏', desc: '遮蔽 RowKey、列限定符和单元格值。关闭不会取消数据源已有脱敏。' },
  HBaseMaxScanCells: { name: '扫描申请单元格上限', desc: '按申请行数 × 投影列数审核，未指定 limit 按 100 行计算，与实际返回量无关。' },
  HBaseMaxPutValueBytes: { name: '写入值字节上限', desc: '限制 put 解码后单个值的字节数，不授予写入权限。' },
  HBaseMaxFamilyVersions: { name: '列族版本数上限', desc: '限制建表、新增及修改列族时的 max_versions，不授予操作权限。' },
  HBaseMaxFamilyTTLSeconds: { name: '列族 TTL 上限', desc: '限制建表、新增及修改列族时的 TTL 秒数，不授予操作权限。' },
  ruleSettingInvalid: '{name} 必须是 {min} 到 {max} 之间的整数。',
  ruleNoRollback: '不可回滚',
  manifestDefaultPermission:
    '系统默认规则不能启用权限项。危险操作需在自定义规则集中显式授权，并将该规则集绑定到变更数据源。',
  ruleTypeDefault: '系统默认规则（按数据源类型）',
  selectCustomPolicy: '请选择自定义规则集',
  manifestMode: '全部操作',
  manifestBaseline: '安全基线',
  manifestModes: {
    query: '查询',
    read: '读取',
    write: '写入',
    dml: '数据写入',
    ddl: '结构变更',
    admin: '管理',
    change: '变更',
  },
  manifestCategory: {
    structure: '结构',
    performance: '性能',
    security: '安全与访问控制',
    query: '查询',
    dml: '数据写入',
    ddl: '结构变更',
    schema: '表结构',
    namespace: '命名空间',
    admin: '管理',
    statement: '语句',
    table: '表',
    column: '列',
    index: '索引',
    naming: '命名',
    system: '系统',
    engine: '引擎',
    execution: '执行限制',
    documentwrite: '文档写入',
    collection: '集合',
    command: '命令与连接',
    key: '键与作用域',
    read: '读取与扫描',
    write: '写入与容量',
    ttl: '过期与 TTL',
    delete: '删除保护',
    script: '脚本',
    distribution: '分布与分桶',
    replication: '副本',
    model: 'KEY 模型',
  },
  manifestEffect: {
    allow: '允许操作',
    finding: '启用检查',
    setting: '启用设置',
    constraint: '启用限制',
    prohibition: '启用禁止规则',
    permission: '允许操作',
    allowlist: '启用白名单',
    enforcement: '强制脱敏',
  },
  manifestUnit: {
    ms: '毫秒',
    minutes: '分钟',
    hours: '小时',
    keys: '个键',
    rows: '行',
    bytes: '字节',
    columns: '列',
    cells: '单元格',
    versions: '版本',
    seconds: '秒',
  },
  manifestRecommended: '生产推荐',
  manifestDisabled: '仅未启用',
  manifestListInvalid: '最多 100 项，用英文逗号分隔；名称不能留空、重复或包含空格与通配符。',
  manifestEnabled: '仅已启用',
  manifestRequires: '须启用并配置：',
  manifestEmpty: '请至少启用一条规则。仅设置级别不生效。',
  manifestUnavailable: '规则清单加载失败，请重新打开。',
  manifestParameter: '请填写有效参数：',
  manifestNameRequired: '请填写规则集名称',
  DDLCheckColumnNullable: { name: "字段非空检查", desc: "检查新增或修改的非 TIMESTAMP 字段是否声明 NOT NULL；主键隐含非空。" },
  DDLPrimaryKeyMust: { name: "主键字段命名", desc: "要求主键为单列且字段名为 id，支持列级和表级主键声明。" },
  DDLEnableAutoIncrement: { name: "主键自增检查", desc: "要求 MySQL 主键为单列 AUTO_INCREMENT；修改表时结合现有结构检查。" },
  DDLEnableAcrossDBRename: { name: "允许跨库重命名", desc: "关闭时禁止 RENAME TABLE 和 ALTER TABLE RENAME 将表迁移到其他库。" },
  DDLEnableNullIndexName: { name: "允许自动生成索引名", desc: "关闭时要求显式命名普通、唯一及全文索引；PRIMARY KEY 使用固定名称。" },
  DDLMaxKey: { name: "表索引数量上限", desc: "限制变更后的索引总数（含主键）；ALTER 和 CREATE INDEX 结合现有索引计算。0 表示不限制。" },
  DMLAllowInsertNull: { name: "允许插入 NULL", desc: "关闭时检查 INSERT、REPLACE 的 VALUES、SET 和 SELECT 输出中的显式 NULL；不将省略字段等同显式 NULL。" },
  DDLImplicitTypeConversion: { name: "隐式类型转换检查", desc: "结合真实字段类型检查比较和写入在数值、文本、时间、二进制、JSON 类型族之间的转换，不检查同族精度或长度变化；复杂表达式无法证明类型时报告证据不足，建议显式 CAST。" },
  DMLSelect: { name: "写入子查询检查", desc: "禁止 INSERT SELECT 以及 UPDATE、DELETE 中的子查询，字符串和注释中的 SELECT 不触发。" },
  DMLTransaction: {
    name: '事务执行',
    desc: '使用事务执行 DML；事务内失败时按执行器规则回滚，不涵盖隐式提交的 DDL。',
  },
  DDLCheckTableComment: {
    name: '表注释检查',
    desc: '检查建表语句是否包含非空表注释。',
  },
  DDlCheckColumnComment: {
    name: '列注释检查',
    desc: '检查新建或新增字段是否包含非空列注释。',
  },
  DDLCheckColumnDefault: {
    name: '字段默认值检查',
    desc: '检查普通字段的默认值声明；自增、自动生成和主键字段按引擎规则处理。',
  },
  DDLCheckFloatDouble: {
    name: '浮点类型检查',
    desc: '检查 FLOAT、DOUBLE 字段，建议按精度要求选用 DECIMAL；不会自动转换字段类型。',
  },
  DDLEnableAutoincrementInit: {
    name: '自增初始值检查',
    desc: '检查显式 AUTO_INCREMENT 初始值是否大于 1。',
  },
  DDLEnableAutoincrementUnsigned: {
    name: '自增列无符号检查',
    desc: '检查自增字段是否声明 UNSIGNED。',
  },
  DDLIndexNameSpec: {
    name: '索引命名检查',
    desc: '检查显式索引名是否以 idx_ 开头。',
  },
  CheckIdentifier: {
    name: '保留关键字检查',
    desc: '检查表名和字段名是否使用目标数据库的保留关键字。',
  },
  DDLEnableDropTable: {
    name: '删除表检查',
    desc: '删除表需核实依赖、影响范围和恢复方案。',
  },
  DDLEnableDropDatabase: {
    name: '删除数据库检查',
    desc: '删除数据库或 schema 需核实对象范围和恢复方案。',
  },
  DDLForbidTruncate: {
    name: '清空表检查',
    desc: 'TRUNCATE 清空表需确认影响范围和恢复来源。',
  },
  DMLInsertMustExplicitly: {
    name: '显式插入列检查',
    desc: '要求 INSERT、REPLACE 显式声明目标字段，避免依赖表内字段顺序。',
  },
  DDLEnableForeignKey: {
    name: '允许创建外键',
    desc: '开启时允许声明外键；关闭时按所选级别审核外键创建。',
  },
  DDLTablePrefix: {
    name: '表名前缀',
    desc: '表名必须使用指定前缀，例如 app_；留空表示不检查前缀。',
  },
  DDLAllowPRINotInt: {
    name: '允许非整数主键',
    desc: '开启时允许使用 INT、BIGINT 之外的主键类型。',
  },
  DDLMultiToCommit: {
    name: '允许多条结构变更',
    desc: '开启时允许同一工单包含多条 DDL；关闭时检查结构变更语句数量。',
  },
  DDLEnablePrimaryKey: {
    name: '主键完整性检查',
    desc: '检查新建表是否声明主键。',
  },
  DDLAllowMultiAlter: {
    name: '允许多条 ALTER',
    desc: '开启时允许对同一表分多条 ALTER 操作；关闭时提示合并变更。',
  },
  DDLAllowColumnType: {
    name: '允许修改字段类型',
    desc: '开启时允许修改字段类型或长度；仍需评估数据转换和截断风险。',
  },
  DDLAllowChangeColumnPosition: {
    name: '允许调整字段顺序',
    desc: '开启时允许通过 FIRST、AFTER 调整字段顺序。',
  },
  AllowCreateView: {
    name: '允许创建视图',
    desc: '开启时允许创建视图；关闭时按所选级别审核视图创建。',
  },
  AllowCreatePartition: {
    name: '允许创建分区',
    desc: '开启时允许建表语句声明分区。',
  },
  AllowSpecialType: {
    name: '允许特殊字段类型',
    desc: '开启时允许 BIT、ENUM、SET 字段类型。',
  },
  SupportCollation: {
    name: '排序规则白名单',
    desc: '建表或修改字段时允许的排序规则，多个值用逗号分隔；留空不检查。',
  },
  SupportCharset: {
    name: '字符集白名单',
    desc: '建表或修改字段时允许的字符集，多个值用逗号分隔；留空不检查。',
  },
  MustHaveColumns: {
    name: '必备字段清单',
    desc: '建表必须包含的字段名，多个值用逗号分隔；留空不检查。',
  },
  DDLMaxKeyParts: {
    name: '索引字段数上限',
    desc: '单个索引包含的字段数上限；0 表示不检查。',
  },
  MaxDDLAffectRows: {
    name: '结构变更行数上限',
    desc: '结构变更的影响行数上限；0 表示不设置该阈值，未知影响量仍按执行器策略处理。',
  },
  DDLMaxCharLength: {
    name: '字符字段长度上限',
    desc: 'CHAR、VARCHAR 等字符字段的声明长度上限；0 表示不检查。',
  },
  MaxTableNameLen: {
    name: '表名长度上限',
    desc: '表名长度上限，按字符计数；0 表示不检查。',
  },
  DMLMaxInsertRows: {
    name: '单条插入行数上限',
    desc: '单条 INSERT 或 REPLACE 的 VALUES 行数上限；0 表示不检查，不用于估算 INSERT SELECT。',
  },
  DMLAllowLimitSTMT: {
    name: '允许写入语句使用 LIMIT',
    desc: '开启时允许 UPDATE、DELETE 使用 LIMIT；关闭时按所选级别审核 LIMIT 子句。',
  },
  DMLInsertColumns: {
    name: '插入列清单检查',
    desc: '检查 INSERT、REPLACE 是否显式列出目标字段；不代替数据库的字段存在性校验。',
  },
  DMLWhere: {
    name: '写入条件检查',
    desc: '检查 UPDATE、DELETE 是否包含 WHERE 条件；包含条件不代表影响范围一定安全。',
  },
  DMLOrder: {
    name: '写入排序检查',
    desc: '检查 UPDATE、DELETE 中的 ORDER BY 子句。',
  },
  MaxAffectRows: {
    name: '写入影响行数上限',
    desc: '写入影响行数上限；0 表示不设置该阈值，具体计数方式由执行器决定。',
  },
  DMLWhereExprValueIsNull: {
    name: 'NULL 比较检查',
    desc: '检查 WHERE 中使用等号或比较运算符直接比较 NULL 的写法，建议使用 IS NULL 或 IS NOT NULL。',
  },
  ruleTextTab: '文本规则',
  ruleSystemDefault: '系统默认规则',
  ruleSetCreated: '已创建自定义规则集',
  ruleSetCopy: '复制为新集',
  ruleSetUnavailable: '无法加载该类型的系统默认规则，请重试。',
  ruleRefDeleteHint: '解除所有数据源引用后才可删除。',
  ruleSetInvalidFile: '请选择 {name} 的规则定义 JSON 文件。',
  ruleSetImportTips:
    '仅导入 {name} 的规则定义文件。导入会创建独立自定义集，不会覆盖现有规则。',
  manifestInvalid: '规则清单或规则定义无效，请核对类型、作用范围和级别。',
  custom: '自定义规则',
  customRule: '自定义审核规则',
  customRuleHelp: '对提交的语句文本进行正则匹配，命中后按所选级别拦截或提示。',
  customRuleAdd: '新增规则',
  customRuleEdit: '编辑规则',
  customRuleName: '规则名称',
  customRulePattern: '正则表达式',
  customRuleDesc: '说明',
  customRuleLevel: '级别',
  customRuleLevelError: '拦截',
  customRuleLevelWarn: '提示',
  customRuleEnabled: '启用',
  customRuleDeleteConfirm: '删除该自定义规则？',
  customRuleSaved: '自定义规则已保存',
  customRuleDeleted: '自定义规则已删除',
  ruleSearchTips: '搜索规则名称、编号或描述',
  ruleHistory: '变更历史',
  ruleDeleteConfirm: '删除该规则集？（若正被数据源使用会被拒绝）',
  ruleOperator: '操作人',
  ruleCreatedAt: '时间',
  ruleLevelTitle: '级别',
  ruleLevelError: '拦截(错误)',
  ruleLevelWarn: '提示(警告)',
  ruleLevelObserve: '观察(不拦)',
  ruleRollback: '回滚',
  ruleRollbackConfirm: '回滚到此版本？当前规则会被覆盖（回滚同样会记入历史）。',
  ruleRollbackDone: '已回滚',
  mongo: {
    runtime: {
      writable: {
        name: '节点可写检查',
        desc: '运行时 hello 确认可写；探测失败保留 UNKNOWN。',
      },
    },
    collection: {
      exists: {
        name: '目标集合存在',
        desc: '读取真实集合元数据；权限不足不能视为集合不存在。',
      },
      validator: {
        name: '集合验证器',
        desc: '预计最终集合必须配置 strict/error 验证器；无法推导时保留 UNKNOWN。',
      },
      capped: {
        name: '固定大小集合限制',
        desc: '当前及预计最终状态不得为 capped 集合。',
      },
      drop: { name: '集合删除', desc: '删除集合前核实目标和恢复方案。' },
      rename: {
        name: '集合重命名',
        desc: '重命名集合前核实源集合、目标集合和恢复方案。',
      },
    },
    index_count_limit: {
      name: '最终索引数量',
      desc: '真实索引与本次变更合并后的数量上限，0 不限制；无法推导时保留 UNKNOWN。',
    },
    plan: {
      collection_scan: {
        name: '全集合扫描',
        desc: '仅根据真实 queryPlanner 的获胜计划识别 COLLSCAN；未知计划按配置级别处理。',
      },
      blocking_sort: {
        name: '阻塞排序',
        desc: '仅根据真实获胜计划识别阻塞 SORT，排除被拒绝的候选计划。',
      },
    },
    empty_filter: {
      name: '写入过滤条件检查',
      desc: '检查 update、delete 是否使用非空 filter，避免无条件更新或删除文档。',
    },
    dangerous_command: {
      name: '高危命令检查',
      desc: '检查 dropDatabase、eval、mapReduce 等高危命令；未适配命令仍由执行能力检查拒绝。',
    },
    where: {
      name: '服务端脚本条件检查',
      desc: '检查 $where 条件，避免在数据库服务端执行 JavaScript。',
    },
    system_collection: {
      name: '系统集合保护',
      desc: '保护 system.* 系统集合，检查对其结构及文档的变更。',
    },
    account: {
      privilege: {
        name: '账号与权限变更',
        desc: '检查账号创建、删除及权限变更；未适配命令仍不可执行。',
      },
    },
    immutable_id: {
      name: '文档标识保护',
      desc: '检查更新是否修改不可变的 _id 字段。',
    },
    upsert: {
      name: '未命中插入检查',
      desc: '检查 upsert 写入，更新未匹配时可能新增文档。',
    },
    multi_write: {
      name: '多文档写入检查',
      desc: '检查单个 update、delete 子句是否可能修改多条文档。',
    },
    capped_convert: {
      name: '固定容量集合转换检查',
      desc: '检查 convertToCapped 转换，评估集合重建、数据保留和不可逆影响。',
    },
    coll_mod: {
      name: '集合属性变更检查',
      desc: '检查 collMod 对集合校验、TTL 和索引属性的修改。',
    },
    index_key_limit: {
      name: '索引键数上限',
      desc: '单个索引的键数上限；0 表示不检查。',
    },
    index_name_spec: {
      name: '索引命名正则',
      desc: '索引名称必须匹配此正则表达式，例如 ^idx_；留空不检查。',
    },
    collection_prefix: {
      name: '集合名前缀',
      desc: '集合名必须使用指定前缀；留空不检查。',
    },
    max_collection_name_len: {
      name: '集合名长度上限',
      desc: '集合名长度上限；0 表示不检查。',
    },
    regex_unanchored: {
      name: '正则前缀锚定检查',
      desc: '检查未以 ^ 锚定的 $regex；这类匹配可能增加扫描量，是否利用索引需结合实际计划判断。',
    },
    negation_operator: {
      name: '否定操作符检查',
      desc: '检查 $ne、$nin、$not、$nor 等否定条件，评估选择性和扫描成本。',
    },
    or_clause: {
      name: '或条件检查',
      desc: '检查 $or 条件的各分支，评估索引覆盖及全集合扫描风险。',
    },
    large_in_list: {
      name: 'IN 列表长度上限',
      desc: '$in 列表元素个数上限；0 表示不检查。',
    },
    query: {
      no_filter: {
        name: '查询过滤条件检查',
        desc: '检查 find 的 filter，以及 aggregate 首阶段是否包含非空 $match。',
      },
      no_lookup: {
        name: '关联查询检查',
        desc: '检查 $lookup、$graphLookup 等关联阶段的读取成本。',
      },
      no_limit: {
        name: '排序查询行数限制',
        desc: '检查带 sort 的 find 是否设置正整数 limit；返回行数限制不等于扫描量限制。',
      },
    },
  },
  MongoMaxAffectRows: {
    name: '变更文档数上限',
    desc: '单次变更命中文档数上限；0 表示不设置该阈值。',
  },
  RedisCommandSyntax: {
    name: '命令语法检查',
    desc: '检查命令、子命令、参数数量及选项组合；无法解析的命令仍由执行能力检查拒绝。',
  },
  RedisUnknownCommand: {
    name: '未适配命令检查',
    desc: '检查尚未登记语义的命令、模块命令及扩展命令；执行仍须通过命令支持检查。',
  },
  RedisKeyExtraction: {
    name: '访问键识别检查',
    desc: '核验命令访问的全部源键和目标键，避免遗漏跨键操作的授权范围。',
  },
  RedisKeyPrefix: {
    name: '授权键名前缀',
    desc: '键名必须位于授权前缀范围内，所有源键和目标键均需检查；留空表示不检查前缀',
  },
  RedisMaxKeyLen: {
    name: '键名长度上限',
    desc: '键名长度上限（字节），0 表示不限制',
  },
  RedisForbiddenKeyPattern: {
    name: '受限键访问保护',
    desc: '禁止访问匹配保护规则的键，如系统键、核心锁及内部状态键；多个规则用逗号分隔',
  },
  RedisSensitiveKeyAccess: {
    name: '敏感键访问检查',
    desc: '检查匹配敏感范围的业务键，例如凭据、Token 和个人信息；敏感模式用逗号分隔。',
  },
  RedisDbScope: {
    name: '逻辑库授权范围',
    desc: '命令只能访问指定 DB 范围（如 0-15）；超出授权范围时拦截',
  },
  RedisForbidConnectionControl: {
    name: '连接状态控制检查',
    desc: '禁止提交 AUTH、HELLO 等认证或连接状态控制命令，连接状态由审核入口统一管理',
  },
  RedisForbidDangerous: {
    name: '实例高危操作',
    desc: '检查 FLUSHALL、FLUSHDB、SHUTDOWN、SWAPDB 等实例级高危操作；当前执行器仍拒绝这些命令',
  },
  RedisForbidAdmin: {
    name: '实例管理变更',
    desc: '检查 CONFIG、CLIENT 中修改实例配置或连接状态的子命令；不支持的命令仍会拒绝，只读子命令按普通规则审核',
  },
  RedisForbidDebug: {
    name: '调试命令检查',
    desc: '禁止 DEBUG 命令',
  },
  RedisForbidMonitor: {
    name: '持续监听检查',
    desc: '禁止 MONITOR，避免持续监听带来的性能及数据暴露风险',
  },
  RedisForbidAclChange: {
    name: '账号与权限变更',
    desc: '检查 ACL SETUSER、DELUSER、LOAD 等用户与权限变更；当前执行器仍拒绝这些命令',
  },
  RedisForbidModuleChange: {
    name: '模块变更',
    desc: '检查 MODULE LOAD、LOADEX、UNLOAD 等模块变更；当前执行器仍拒绝这些命令',
  },
  RedisForbidReplica: {
    name: '复制关系变更',
    desc: '检查 REPLICAOF、SLAVEOF 等复制关系变更；当前执行器仍拒绝这些命令',
  },
  RedisForbidClusterChange: {
    name: '集群拓扑变更',
    desc: '检查 CLUSTER 拓扑或 Slot 变更；不支持的命令仍会拒绝，只读子命令按普通规则审核',
  },
  RedisForbidPersistence: {
    name: '持久化管理检查',
    desc: '禁止普通业务入口执行 SAVE、BGSAVE、BGREWRITEAOF 等持久化管理命令',
  },
  RedisForbidMigration: {
    name: '迁移与恢复',
    desc: '检查 MIGRATE、RESTORE 等迁移或恢复操作；当前执行器仍拒绝这些命令',
  },
  RedisForbidMove: {
    name: '跨库移动检查',
    desc: '禁止 MOVE，避免跨 DB 迁移数据；SELECT 另按 DB 权限及部署模式检查',
  },
  RedisForbidKeysCommand: {
    name: '全库遍历检查',
    desc: '禁止 KEYS，包括带业务前缀的 KEYS；建议改用受限 SCAN',
  },
  RedisForbidRandomKey: {
    name: '随机键读取检查',
    desc: '禁止 RANDOMKEY，避免读取范围超出业务键授权范围',
  },
  RedisScanMatchRequired: {
    name: '扫描匹配范围检查',
    desc: 'SCAN 必须指定允许的业务匹配范围；MATCH 无法确认属于授权范围时拦截',
  },
  RedisMaxScanCount: {
    name: '扫描 COUNT 建议上限',
    desc: 'SCAN、HSCAN、SSCAN、ZSCAN 的 COUNT 建议上限，0 表示不检查',
  },
  RedisFullCollectionRead: {
    name: '全集合读取检查',
    desc: 'HGETALL、SMEMBERS、全量 LRANGE/ZRANGE 等操作，在集合规模未知或超过阈值时提示',
  },
  RedisMaxReadElements: {
    name: '单次读取元素数上限',
    desc: '单次范围查询或随机读取的元素数上限，0 表示不限制',
  },
  RedisMaxReadKeys: {
    name: '批量读取键数上限',
    desc: 'MGET 等单条批量读取命令的键数上限，0 表示不限制',
  },
  RedisExpensiveRead: {
    name: '复杂读取开销检查',
    desc: 'SORT、集合交并差及其他复杂读取，输入规模未知或超过预算时提示',
  },
  RedisMaxValueSize: {
    name: '写入值大小上限',
    desc: '单个新写入值的字节数上限；0 表示不检查。',
  },
  RedisMaxCommandPayload: {
    name: '命令参数体积上限',
    desc: '单条命令全部参数的字节数上限，避免多个小值绕过单值预算；0 表示不检查。',
  },
  RedisMaxWriteKeys: {
    name: '写入键数上限',
    desc: '单条命令写入的键数上限；0 表示不检查。',
  },
  RedisMaxWriteElements: {
    name: '写入元素数上限',
    desc: '单条命令新增或修改的字段、成员或列表元素数上限；0 表示不检查。',
  },
  RedisNonIdempotentWrite: {
    name: '重复写入风险检查',
    desc: '检查 INCR、DECR、列表弹出等重复执行会改变结果的操作，评估重试及幂等风险。',
  },
  RedisLargeOffsetWrite: {
    name: '偏移写入体积上限',
    desc: 'SETRANGE、SETBIT 等按偏移写入的预计对象大小上限（字节），0 表示不限制',
  },
  RedisForbidRename: {
    name: '键重命名',
    desc: 'RENAME、RENAMENX 等键名变更需检查源键与目标键权限',
  },
  RedisCopyOverwrite: {
    name: '复制覆盖',
    desc: 'COPY 使用 REPLACE 覆盖目标键时需检查源键、目标键与目标 DB 权限',
  },
  RedisStoreOperation: {
    name: '计算结果写入检查',
    desc: '集合计算或排序结果写入目标键时，检查输入规模、目标覆盖及所有源键和目标键权限',
  },
  RedisRequireTtl: {
    name: '新键过期策略检查',
    desc: '缓存类键新建后必须有过期时间；明确登记为永久数据的业务键可豁免',
  },
  RedisTtlLossOnOverwrite: {
    name: '覆盖写入 TTL 丢失检查',
    desc: '覆盖写入可能清除原 TTL，且未明确指定过期策略或保留 TTL 时提示',
  },
  RedisRequireTtlExempt:
    '豁免前缀（逗号分隔）：登记为永久数据的业务键不要求 TTL',
  RedisForbidPersist: {
    name: '取消过期时间检查',
    desc: '禁止 PERSIST，避免将有过期时间的缓存转为永久保存；允许永久化的业务可单独豁免',
  },
  RedisMinTtl: {
    name: '最短过期时间',
    desc: '过期时间下限，单位秒；0 表示不检查。',
  },
  RedisMaxTtl: {
    name: '最长过期时间',
    desc: '过期时间上限，单位秒；0 表示不检查。',
  },
  RedisImmediateExpire: {
    name: '立即过期检查',
    desc: '指定立即过期或已过去的过期时间时，按删除操作处理并提示',
  },
  RedisDeleteKey: {
    name: '键删除检查',
    desc: '执行 DEL、UNLINK 时提示数据删除风险',
  },
  RedisMaxDeleteKeys: {
    name: '单次删除键数上限',
    desc: '单条删除命令涉及的键数上限；0 表示不检查。',
  },
  RedisProtectedKeyDelete: {
    name: '关键业务键删除保护',
    desc: '禁止删除匹配保护规则的锁、幂等键、核心状态及其他关键业务键；多个规则用逗号分隔',
  },
  RedisLargeRangeDelete: {
    name: '范围删除检查',
    desc: '集合范围删除、列表裁剪及 Stream 裁剪等操作，影响元素数量未知或超过阈值时提示',
  },
  RedisForbidScript: {
    name: '脚本与函数执行',
    desc: '脚本或函数执行；当前执行器不支持 EVAL、EVALSHA、FCALL 等命令，仍会拒绝',
  },
  RedisForbidScriptManagement: {
    name: '脚本与函数管理',
    desc: '检查 SCRIPT、FUNCTION 状态变更；不支持的命令仍会拒绝，只读子命令按普通规则审核',
  },
  RedisForbidWatch: {
    name: '会话监视检查',
    desc: '普通命令入口禁止 WATCH、UNWATCH；仅在明确支持完整会话语义时开放',
  },
  RedisForbidBlockingCommand: {
    name: '阻塞命令检查',
    desc: '普通命令入口禁止列表阻塞、Stream 阻塞等等待型操作；专项场景另行配置',
  },
  RedisForbidSubscription: {
    name: '持续订阅检查',
    desc: '禁止 SUBSCRIBE、PSUBSCRIBE、SSUBSCRIBE 等持续订阅操作',
  },
  RedisStreamStateChange: {
    name: '消息消费状态变更检查',
    desc: '消费组变更、消息确认、认领等操作会改变消费状态，执行时提示',
  },
  RedisTransactionIntegrity:
    '拦截 MULTI/EXEC 事务：单命令入口无法保证事务内命令全部受审',
  RedisClusterDbZero: '原生 Cluster 仅支持 db0，选择其它逻辑库时拦截',
  RedisClusterCrossSlot: 'Cluster 中多键命令必须落在同一 slot，否则拦截',
  RedisClusterScanScope: 'Cluster 下 SCAN 只覆盖单个节点，不能作为全局扫描依据',
  RedisClusterTransactionSlot:
    'Cluster 事务要求所有键在同一 slot，无法校验时拦截',
  RedisClusterScriptSlot:
    'Cluster 脚本要求所有键在同一 slot，无法确认键声明时拦截',
  RedisProxyDbSupport: '代理模式下未验证支持非 db0 逻辑库时拦截',
  RedisProxyCrossShard: '代理模式多键命令分片行为未验证时拦截',
  RedisProxyScanScope: '代理模式扫描覆盖范围未知时拦截',
  RedisProxyCommandSupport:
    'Proxy 集群未实现或受限的命令（如 Redis 4.0 代理不支持 BZPOPMAX/BZPOPMIN）',
  RedisProxyAtomicity:
    '源→目的类命令跨分片无法保证原子性（SMOVE/RENAME/RPOPLPUSH/BITOP/MSETNX 等要求同 slot）',
  RedisProxyScriptSupport:
    'Proxy 集群要求脚本显式声明 key（numkeys ≥ 1）且所有 key 同 slot',
  RedisProxyTransactionSupport:
    'Proxy 集群只支持单分片内事务，MULTI/EXEC 与 WATCH 跨分片无法保证',
  RedisReadConsistency: '分片架构下多键读不是同一时刻快照，可能一部分读到旧值',
  RedisTypeMismatch: '写命令的键类型与命令期望不符，执行会直接报 WRONGTYPE',
  RedisOverwriteExisting: '覆盖写入已存在的键，原值会丢失',
  RedisLargeValueRead: '读取超大 key（超过 1 MB）会长时间占用查询连接',
  RedisBigKeySyncDelete: '同步删除大 key 会阻塞服务端，建议改用 UNLINK',
  RedisProductionWrite: '生产数据源上的写命令，需要写明影响面与回滚方式',
  RedisCommandCompatibility: '命令需要更高的 Redis 版本，当前实例不支持',
  RedisBatchExpireConcentration:
    'TTL 取整点（整小时）会让同类键在同一时刻集中失效，建议加随机抖动',
  RedisDeleteManifestRequired:
    '批量删除（≥ 10 个键）需要附待删键清单并确认已备份',
  RedisMaxTransactionCommands:
    '单次提交内的命令数上限（0 表示不限制），超过请拆分提交',
  RedisScriptTemplateScope:
    '脚本只能访问显式声明（KEYS 下标不越界）且在允许前缀内的键',
  DorisRequireDistribution: {
    name: '分布策略检查',
    desc: '检查建表是否显式声明 DISTRIBUTED BY 分布策略，避免依赖实例默认行为。',
  },
  DorisBucketLimit: {
    name: '单表桶数上限',
    desc: '建表 BUCKETS 数量上限；0 表示不检查，启用后须显式声明桶数。',
  },
  DorisReplicationNum: {
    name: '副本数量检查',
    desc: '建表 replication_num 的期望值；0 表示不检查，启用后须显式声明副本数。',
  },
  DorisKeyModel: {
    name: '聚合模型检查',
    desc: '检查 AGGREGATE KEY 聚合模型，确认聚合函数与业务语义一致。',
  },
  ruleCatAll: '全部',
  ruleRefSources: '引用数据源',
  ruleSetImport: '导入',
  ruleSetExport: '导出',
  ruleSetFile: '规则集文件',
  ruleSetSelectFile: '选择 JSON 文件',
  ruleSetInvalidJson: '规则集文件不是有效 JSON',
  ruleSetImportRequired: '请填写规则集名称并选择 JSON 文件',
  ruleSetImportDone: '规则集导入成功',
  PostgresMaxResultRows: {
    name: "查询返回行数上限",
    desc: "限制单次查询返回的行数。默认 10000 行；试运行建议 10000 行；范围 0–1000000 的整数，0 使用默认值。超过上限即取消查询并报错，不返回不完整结果；同时受平台全局查询返回上限限制，取较小值。",
  },
  PostgresMaxResultBytes: {
    name: "查询结果体积上限",
    desc: "按各行结果 JSON 编码后的字节数累计，不含 HTTP 封装。默认 20971520 字节（20 MiB）；试运行建议 20 MiB；范围 0–1073741824 的整数，0 使用默认值。超限停止当前查询，不返回不完整结果。",
  },
  PostgresMaxUserConcurrency: {
    name: "每用户查询并发上限",
    desc: "限制同一平台进程内同一用户同时运行的 PostgreSQL 查询数。默认 2；试运行建议 2；范围 0–1000 的整数，0 使用默认值。达到上限时拒绝新的查询；不是 PostgreSQL 实例连接数上限。",
  },
  PostgresMaxWorkMemKB: {
    name: "工作内存设置",
    desc: "为执行连接设置 work_mem，单位 KiB。默认 4096（4 MiB）；试运行建议 4096；范围为 0 或 64–1048576 的整数，0 使用默认值。每个排序或哈希操作可分别使用内存，哈希倍率和并行还会放大用量；不是单条 SQL 的总内存硬上限。",
  },
  PostgresMaxTempFileKB: {
    name: "临时文件配置上限",
    desc: "校验执行角色的 temp_file_limit 配置，单位 KiB。默认允许上限 65536（64 MiB）；试运行建议 65536；范围 0–2147483647 的整数，0 使用默认值。平台不自动提权修改此配置；角色需预先设置不超过该值的限额，服务端按自身语义限制临时文件。",
  },
  PostgresMaxParallelWorkers: {
    name: "Gather 并行进程设置",
    desc: "设置执行连接的 max_parallel_workers_per_gather。默认 0；试运行建议 0，确认资源余量后再设为 1–2；范围 0–64 的整数。0 表示关闭该连接查询计划的 Gather 并行，不限制整个集群的其他进程。",
  },
  PostgresMaxTransactionMS: {
    name: "任务执行总时限",
    desc: "平台为查询或变更任务设置的总时限，单位 ms。0 时查询默认 30000 ms、变更默认 60000 ms；试运行建议分别使用上述默认值；范围 0–600000 的整数。超时取消当前任务，未提交事务执行回滚；不能保证撤销已提交或数据库外的副作用。",
  },
  PostgresMaxSnapshotAgeMS: {
    name: "事务年龄门槛",
    desc: "事务年龄检查使用的门槛，单位 ms。默认 60000；试运行建议 60000；范围 0–600000 的整数，0 使用默认值。预检关注实例长事务和持有快照的事务，运行监控按当前任务的 xact_start 计时，只有事务年龄规则开启且设为拦截时才会因此取消任务；不是独立测量每个快照的真实创建时间。",
  },
  PostgresMaxReplicationLagBytes: {
    name: "复制积压字节门槛",
    desc: "按 WAL 接收与回放位置差检查复制积压，单位字节，不是延迟秒数。默认 0，不检查此门槛；试运行可先观察，确认基线后参考 67108864（64 MiB）起步。范围为 0–9007199254740991 的整数；配置后指标缺失也会产生实例健康检查结果，其级别由对应规则控制。",
  },
  PostgresMaxActiveSessions: {
    name: "实例活动会话门槛",
    desc: "实例健康检查的活动会话数量门槛。默认 20；试运行建议 20，再按实例容量调整；范围为 0–9007199254740991 的整数，0 使用默认值。预检与运行监控会采样活动会话，只有实例健康规则开启且设为拦截时才会因此取消任务；它不是连接池大小，也不会自动终止其他业务连接。",
  },
  PostgresMaxRelationBytes: {
    name: "大表体积门槛",
    desc: "为非并发建索引风险检查定义大表，按 pg_total_relation_size 读取对象总体积，单位字节。默认 0，不按此项区分大表；试运行建议观察后以 1073741824（1 GiB）起步。范围为 0–9007199254740991 的整数。超限是否拦截由建索引阻塞风险规则的开关及级别决定。",
  },
  PostgresMaxIntermediateBytes: {
    name: "中间结果估算门槛",
    desc: "使用计划节点估算行数 × 行宽评估排序、哈希、聚合等中间结果，单位字节。默认 0，不比较此门槛；试运行建议先观察，可参考 67108864（64 MiB）起步。范围为 0–9007199254740991 的整数；这是估算提示门槛，不是实测内存或临时文件限额。",
  },
  PostgresMaxJoinExpansion: {
    name: "连接结果膨胀倍数",
    desc: "JOIN 节点估算输出行数与最大输入节点估算行数的比值门槛。默认 0，不检查此倍数；试运行建议先观察，可参考 10 倍起步；范围为 0–9007199254740991 的整数。超过门槛按连接结果膨胀规则处理，不代表实际结果一定错误。",
  },
  PostgresMaxStatisticsAgeHours: {
    name: "统计信息时效门槛",
    desc: "检查最近一次 ANALYZE 或自动 ANALYZE 距今的时间，单位小时。默认 24；试运行建议 24；范围为 0–9007199254740991 的整数，0 使用默认值。过期或缺失按统计信息时效规则处理，不会自动执行 ANALYZE。",
  },
  PostgresProtectedObjects: {
    name: "保护表清单",
    desc: "默认空清单；建议仅登记需额外写入审核的核心表。格式为 schema.table，多项用逗号或换行分隔，例如 app.orders。按完整名称匹配，不支持通配符；命中后按保护数据写入规则的开关及级别处理。",
  },
  PostgresSensitiveColumns: {
    name: "敏感字段清单",
    desc: "默认空清单；建议登记确需审查的敏感列。格式为 schema.table.column，多项用逗号或换行分隔，例如 app.users.phone。按完整名称匹配，不支持通配符；命中后按敏感数据访问规则处理，不替代平台数据权限和脱敏设置。",
  },
  PostgresGovernanceJSON: {
    name: "对象说明与校验配置",
    desc: "默认未配置；建议按需登记将要变更的表。JSON 键为 schema.table，值可包含 owner（负责人）、purpose（用途）、classification（数据级别）、retention（保留周期）、recovery_reference（恢复凭据）及 verification_sql（提交前校验查询）。字段均为字符串；校验查询只允许受控只读语句，返回一行一列 true 才通过。",
  },
  PostgresCapabilityJSON: {
    name: "实例能力核验记录",
    desc: "默认无记录；建议在实例、角色及资源参数完成实际验证后填写生成的 JSON，勿手工编造摘要。字段：version（版本号）、system_id（实例标识）、role（执行账号）、settings_hash（参数摘要）、valid_until（RFC3339 有效期）、product（版本信息），以及 cancellation、temp_limit、monitoring 三个布尔验收结果。启用审核证据完整性规则时检查记录；缺失、过期或不匹配按该规则级别处理，只有拦截级别会阻止执行。",
  },
  PostgresStatementTimeoutMS: {
    name: "单条语句超时",
    desc: "设置 PostgreSQL statement_timeout，限制每条语句耗时，单位 ms。默认 30000；试运行建议 30000；范围 0–600000 的整数，0 使用默认值。超时由服务端取消语句，变更执行器回滚未提交事务。",
  },
  PostgresLockTimeoutMS: {
    name: "单次锁等待超时",
    desc: "设置 PostgreSQL lock_timeout，限制每一次获取锁的等待时间，单位 ms。默认 2000；试运行建议 2000；范围 0–600000 的整数，0 使用默认值，通常应小于语句超时。超限结束当前语句；不限制成功取锁后的持锁时间，也不终止阻塞它的业务连接。",
  },
  PostgresIdleTransactionTimeoutMS: {
    name: "事务内空闲超时",
    desc: "设置 idle_in_transaction_session_timeout，限制事务开启后等待下一条客户端命令的空闲时间，单位 ms。默认 30000；试运行建议 30000；范围 0–600000 的整数，0 使用默认值。超时由 PostgreSQL 断开该连接并清理未提交事务，不是正在运行语句的耗时限制。",
  },
  PostgresMaxAffectRows: {
    name: "整单写入行数上限",
    desc: "累计当前工单各条 DML 命令实际报告的影响行数，在提交前检查。默认 1000 行；试运行建议 1000 行；范围为 0–9007199254740991 的整数，0 使用默认值。超限回滚本次未提交事务；不包含触发器、级联或数据库外副作用的全部影响。",
  },
  PostgresMaxPlanRows: {
    name: "计划节点估算行数门槛",
    desc: "比较执行计划中最大单个节点的估算输出行数，不对父子节点求和。默认 0，不设置此门槛；试运行建议先观察，再按正常任务规模设置（例如 100000 行）；范围为 0–9007199254740991 的整数。按上游计算开销规则处理，不等于扫描总量或实际写入行数。",
  },
  PostgresMaxPlanCost: {
    name: "计划成本门槛",
    desc: "比较根计划及访问节点的 Total Cost，使用 PostgreSQL 规划器成本单位，不能解释为 ms。默认 0，不设置此门槛；建议先采集正常 SQL 的成本分布，再确定门槛，不提供跨实例通用数值；范围为 0–9007199254740991 的整数。按扫描开销规则处理。",
  },
  PostgresMaxOffset: {
    name: "分页偏移门槛",
    desc: "检查显式 OFFSET 数值，单位行。默认 0，不设置此门槛；试运行建议 10000 行，按业务分页方式调整；范围为 0–9007199254740991 的整数。超过门槛按分页与返回规模规则处理，不自动改写 SQL。",
  },
  PostgresRequireConcurrentIndex: {
    name: "要求并发创建索引",
    desc: "默认关闭；一般业务表建议开启，确认为新空表或维护窗口时可关闭。开启后，建索引阻塞风险规则会检查是否使用 CREATE INDEX CONCURRENTLY，其拦截、提示或观察由该规则级别决定；并发建索引需单独提交。取值为开启或关闭。",
  },
  ruleExecutionLimit: '执行约束（拦截）',
  ruleExecutionSetting: '执行设置',
};
