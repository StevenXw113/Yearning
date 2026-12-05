import i18n from '@/lang';
import type { EngineRuleConfig, Rules } from '@/apis/rules';

export type RuleCategory =
  | 'statement'
  | 'table'
  | 'column'
  | 'index'
  | 'naming'
  | 'system'
  | 'engine'
  | 'command'
  | 'key'
  | 'read'
  | 'write'
  | 'ttl'
  | 'delete'
  | 'script'
  | 'security'
  | 'collection'
  | 'document'
  | 'query'
  | 'distribution'
  | 'replication'
  | 'model'
  | 'osc';

interface Rule {
  desc: string;
  // category 分类页签的归属(纯展示维度,不进存储、不影响引擎)
  category: RuleCategory;
  name: string;
  type: string;
  tp: number;
  // level 规则自带的默认级别（引擎缺少配置时用的那一档），只用于把级别下拉显示成
  // 「默认(拦截/提示/观察)」。必须与引擎的 DefaultLevel 一致，由 archguard 护栏核对。
  level?: 'error' | 'warn' | 'observe';
  // 高危操作必须走 DBA 特批，不受普通规则开关与级别影响。
  dbaApproval?: boolean;
}

const { t } = i18n.global;

const REDIS_DBA_APPROVAL_RULES = [
  'RedisForbidDangerous',
  'RedisForbidAdmin',
  'RedisForbidAclChange',
  'RedisForbidModuleChange',
  'RedisForbidReplica',
  'RedisForbidClusterChange',
  'RedisForbidMigration',
  'RedisForbidRename',
  'RedisCopyOverwrite',
  'RedisForbidScript',
  'RedisForbidScriptManagement',
];

// Redis 规则条目较多，用工厂函数声明，避免几十份重复的对象字面量
const redisRule = (
  name: string,
  category: RuleCategory,
  tp = 0,
  level: 'error' | 'warn' | 'observe' = 'error',
): Rule => ({
  name,
  category,
  desc: t(name),
  type: 'Redis',
  tp,
  level,
  dbaApproval: REDIS_DBA_APPROVAL_RULES.includes(name),
});

const rule: Rule[] = [
  {
    name: 'DDLCheckTableComment',
    category: 'table',

    desc: t('DDLCheckTableComment'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDlCheckColumnComment',
    category: 'column',

    desc: t('DDlCheckColumnComment'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLCheckColumnNullable',
    category: 'column',

    desc: t('DDLCheckColumnNullable'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLCheckColumnDefault',
    category: 'column',

    desc: t('DDLCheckColumnDefault'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLCheckFloatDouble',
    category: 'column',

    desc: t('DDLCheckFloatDouble'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableAutoincrementInit',
    category: 'column',

    desc: t('DDLEnableAutoincrementInit'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnablePrimaryKey',
    category: 'table',

    desc: t('DDLEnablePrimaryKey'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLPrimaryKeyMust',
    category: 'table',

    desc: t('DDLPrimaryKeyMust'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableAutoIncrement',
    category: 'column',

    desc: t('DDLEnableAutoIncrement'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableAutoincrementUnsigned',
    category: 'column',

    desc: t('DDLEnableAutoincrementUnsigned'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLIndexNameSpec',
    category: 'naming',

    desc: t('DDLIndexNameSpec'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'CheckIdentifier',
    category: 'naming',

    desc: t('CheckIdentifier'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableAcrossDBRename',
    category: 'table',

    desc: t('DDLEnableAcrossDBRename'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableDropTable',
    dbaApproval: true,
    category: 'table',

    desc: t('DDLEnableDropTable'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableDropDatabase',
    dbaApproval: true,
    category: 'table',

    desc: t('DDLEnableDropDatabase'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLForbidTruncate',
    dbaApproval: true,
    category: 'table',

    desc: t('DDLForbidTruncate'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableForeignKey',
    category: 'table',

    desc: t('DDLEnableForeignKey'),
    type: 'DDL',
    tp: 0,
  },
  {
    // 表名前缀：与「表名最大长度」合成同一条命名规则（tp=2 为文本输入）
    name: 'DDLTablePrefix',
    category: 'naming',

    desc: t('DDLTablePrefix'),
    type: 'DDL',
    tp: 2,
  },
  {
    name: 'DDLAllowPRINotInt',
    category: 'table',

    desc: t('DDLAllowPRINotInt'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableNullIndexName',
    category: 'index',

    desc: t('DDLEnableNullIndexName'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLMultiToCommit',
    category: 'engine',

    desc: t('DDLMultiToCommit'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLAllowMultiAlter',
    category: 'table',

    desc: t('DDLAllowMultiAlter'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLAllowColumnType',
    category: 'column',

    desc: t('DDLAllowColumnType'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLAllowChangeColumnPosition',
    category: 'column',

    desc: t('DDLAllowChangeColumnPosition'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'AllowCreateView',
    category: 'table',

    desc: t('AllowCreateView'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'AllowCreatePartition',
    category: 'table',

    desc: t('AllowCreatePartition'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'AllowSpecialType',
    category: 'system',

    desc: t('AllowSpecialType'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'SupportCollation',
    category: 'system',

    desc: t('SupportCollation'),
    type: 'DDL',
    tp: 2,
  },
  {
    name: 'SupportCharset',
    category: 'system',

    desc: t('SupportCharset'),
    type: 'DDL',
    tp: 2,
  },
  {
    name: 'MustHaveColumns',
    category: 'system',

    desc: t('MustHaveColumns'),
    type: 'DDL',
    tp: 2,
  },
  {
    name: 'DDLMaxKeyParts',
    category: 'index',

    desc: t('DDLMaxKeyParts'),
    type: 'DDL',
    tp: 1,
  },
  {
    name: 'DDLMaxKey',
    category: 'index',

    desc: t('DDLMaxKey'),
    type: 'DDL',
    tp: 1,
  },
  {
    name: 'MaxDDLAffectRows',
    category: 'engine',

    desc: t('MaxDDLAffectRows'),
    type: 'DDL',
    tp: 1,
  },
  {
    name: 'DDLMaxCharLength',
    category: 'column',

    desc: t('DDLMaxCharLength'),
    type: 'DDL',
    tp: 1,
  },
  {
    name: 'MaxTableNameLen',
    category: 'naming',

    desc: t('MaxTableNameLen'),
    type: 'DDL',
    tp: 1,
  },
  {
    name: 'DMLMaxInsertRows',
    category: 'engine',

    desc: t('DMLMaxInsertRows'),
    type: 'DML',
    tp: 1,
  },
  {
    name: 'DMLWhereExprValueIsNull',
    category: 'statement',

    desc: t('DMLWhereExprValueIsNull'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLAllowLimitSTMT',
    category: 'statement',

    desc: t('DMLAllowLimitSTMT'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLAllowInsertNull',
    category: 'statement',

    desc: t('DMLAllowInsertNull'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DDLImplicitTypeConversion',
    category: 'statement',

    desc: t('DDLImplicitTypeConversion'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLInsertColumns',
    category: 'statement',

    desc: t('DMLInsertColumns'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLInsertMustExplicitly',
    category: 'statement',

    desc: t('DMLInsertMustExplicitly'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLWhere',
    category: 'statement',

    desc: t('DMLWhere'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLOrder',
    category: 'statement',

    desc: t('DMLOrder'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLSelect',
    category: 'statement',

    desc: t('DMLSelect'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'MaxAffectRows',
    category: 'engine',

    desc: t('MaxAffectRows'),
    type: 'DML',
    tp: 1,
  },
  {
    name: 'DMLTransaction',
    category: 'engine',

    desc: t('DMLTransaction'),
    type: 'DML',
    tp: 0,
  },

  {
    name: 'IsOSC',
    category: 'engine',

    desc: t('IsOSC'),
    type: 'Online-DDL',
    tp: 0,
  },
  {
    name: 'OscSize',
    category: 'engine',

    desc: t('OscSize'),
    type: 'Online-DDL',
    tp: 1,
  },
  {
    name: 'OSCExpr',
    category: 'engine',

    desc: t('OSCExpr'),
    type: 'Online-DDL',
    tp: 3,
  },
  // --- MongoDB 变更规则 ---
  // 与 SQL 规则同构：开关 + 级别（级别走 RuleLevel，默认 error）
  {
    name: 'MongoForbidEmptyFilter',
    category: 'statement',

    desc: t('MongoForbidEmptyFilter'),
    level: 'error',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoForbidDangerous',
    category: 'statement',

    desc: t('MongoForbidDangerous'),
    level: 'error',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoForbidWhere',
    category: 'statement',

    desc: t('MongoForbidWhere'),
    level: 'error',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoForbidDropCollection',
    dbaApproval: true,
    category: 'table',

    desc: t('MongoForbidDropCollection'),
    level: 'error',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoForbidSystemCollection',
    category: 'table',

    desc: t('MongoForbidSystemCollection'),
    level: 'error',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoForbidAdminCommand',
    dbaApproval: true,
    category: 'statement',

    desc: t('MongoForbidAdminCommand'),
    level: 'error',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoForbidImmutableId',
    category: 'table',

    desc: t('MongoForbidImmutableId'),
    level: 'error',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoForbidUpsert',
    category: 'statement',
    desc: t('MongoForbidUpsert'),
    level: 'error',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoForbidMultiWrite',
    category: 'statement',
    desc: t('MongoForbidMultiWrite'),
    level: 'error',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoForbidCappedConvert',
    category: 'table',

    desc: t('MongoForbidCappedConvert'),
    level: 'error',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoForbidCollMod',
    category: 'table',

    desc: t('MongoForbidCollMod'),
    level: 'warn',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoIndexKeyLimit',
    category: 'index',

    desc: t('MongoIndexKeyLimit'),
    level: 'warn',
    type: 'Mongo',
    tp: 1,
  },
  {
    name: 'MongoIndexNameSpec',
    category: 'naming',

    desc: t('MongoIndexNameSpec'),
    level: 'warn',
    type: 'Mongo',
    tp: 2,
  },
  {
    name: 'MongoCollectionPrefix',
    category: 'naming',

    desc: t('MongoCollectionPrefix'),
    level: 'warn',
    type: 'Mongo',
    tp: 2,
  },
  {
    name: 'MongoMaxCollectionNameLen',
    category: 'naming',

    desc: t('MongoMaxCollectionNameLen'),
    level: 'warn',
    type: 'Mongo',
    tp: 1,
  },
  {
    name: 'MongoRegexUnanchored',
    category: 'statement',

    desc: t('MongoRegexUnanchored'),
    level: 'warn',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoNegationOperator',
    category: 'statement',

    desc: t('MongoNegationOperator'),
    level: 'warn',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoOrClause',
    category: 'statement',

    desc: t('MongoOrClause'),
    level: 'warn',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoLargeInList',
    category: 'statement',

    desc: t('MongoLargeInList'),
    level: 'warn',
    type: 'Mongo',
    tp: 1,
  },
  {
    name: 'MongoQueryForbidNoFilter',
    category: 'statement',

    desc: t('MongoQueryForbidNoFilter'),
    level: 'warn',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoQueryForbidLookup',
    category: 'statement',

    desc: t('MongoQueryForbidLookup'),
    level: 'warn',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoQueryForbidNoLimit',
    category: 'statement',

    desc: t('MongoQueryForbidNoLimit'),
    level: 'warn',
    type: 'Mongo',
    tp: 0,
  },
  {
    name: 'MongoMaxAffectRows',
    category: 'engine',

    desc: t('MongoMaxAffectRows'),
    level: 'error',
    type: 'Mongo',
    tp: 1,
  },
  // Redis 规则：开关名与引擎 / 契约字段逐字一致，由 archguard 核对
  redisRule('RedisCommandSyntax', 'statement', 0, 'error'),
  redisRule('RedisUnknownCommand', 'statement', 0, 'error'),
  redisRule('RedisKeyExtraction', 'statement', 0, 'error'),
  redisRule('RedisKeyPrefix', 'naming', 2, 'error'),
  redisRule('RedisMaxKeyLen', 'naming', 1, 'warn'),
  redisRule('RedisForbiddenKeyPattern', 'naming', 2, 'error'),
  redisRule('RedisSensitiveKeyAccess', 'naming', 2, 'warn'),
  redisRule('RedisDbScope', 'system', 2, 'error'),
  redisRule('RedisForbidConnectionControl', 'statement', 0, 'error'),
  redisRule('RedisForbidDangerous', 'statement', 0, 'error'),
  redisRule('RedisForbidAdmin', 'statement', 0, 'error'),
  redisRule('RedisForbidDebug', 'statement', 0, 'error'),
  redisRule('RedisForbidMonitor', 'statement', 0, 'error'),
  redisRule('RedisForbidAclChange', 'statement', 0, 'error'),
  redisRule('RedisForbidModuleChange', 'statement', 0, 'error'),
  redisRule('RedisForbidReplica', 'statement', 0, 'error'),
  redisRule('RedisForbidClusterChange', 'statement', 0, 'error'),
  redisRule('RedisForbidPersistence', 'statement', 0, 'error'),
  redisRule('RedisForbidMigration', 'statement', 0, 'error'),
  redisRule('RedisForbidMove', 'statement', 0, 'error'),
  redisRule('RedisForbidKeysCommand', 'statement', 0, 'error'),
  redisRule('RedisForbidRandomKey', 'statement', 0, 'error'),
  redisRule('RedisScanMatchRequired', 'statement', 0, 'error'),
  redisRule('RedisMaxScanCount', 'engine', 1, 'warn'),
  redisRule('RedisFullCollectionRead', 'statement', 0, 'warn'),
  redisRule('RedisMaxReadElements', 'engine', 1, 'warn'),
  redisRule('RedisMaxReadKeys', 'engine', 1, 'warn'),
  redisRule('RedisExpensiveRead', 'statement', 0, 'warn'),
  redisRule('RedisMaxValueSize', 'engine', 1, 'error'),
  redisRule('RedisMaxCommandPayload', 'engine', 1, 'error'),
  redisRule('RedisMaxWriteKeys', 'engine', 1, 'error'),
  redisRule('RedisMaxWriteElements', 'engine', 1, 'error'),
  redisRule('RedisNonIdempotentWrite', 'engine', 0, 'warn'),
  redisRule('RedisLargeOffsetWrite', 'engine', 1, 'error'),
  redisRule('RedisForbidRename', 'statement', 0, 'error'),
  redisRule('RedisCopyOverwrite', 'statement', 0, 'warn'),
  redisRule('RedisStoreOperation', 'statement', 0, 'warn'),
  redisRule('RedisRequireTtl', 'system', 0, 'error'),
  redisRule('RedisTtlLossOnOverwrite', 'system', 0, 'warn'),
  redisRule('RedisForbidPersist', 'system', 0, 'error'),
  redisRule('RedisMinTtl', 'system', 1, 'warn'),
  redisRule('RedisMaxTtl', 'system', 1, 'warn'),
  redisRule('RedisImmediateExpire', 'system', 0, 'warn'),
  redisRule('RedisDeleteKey', 'statement', 0, 'warn'),
  redisRule('RedisMaxDeleteKeys', 'engine', 1, 'error'),
  redisRule('RedisProtectedKeyDelete', 'statement', 2, 'error'),
  redisRule('RedisLargeRangeDelete', 'statement', 0, 'warn'),
  redisRule('RedisForbidScript', 'statement', 0, 'error'),
  redisRule('RedisForbidScriptManagement', 'statement', 0, 'error'),
  redisRule('RedisForbidWatch', 'statement', 0, 'error'),
  redisRule('RedisForbidBlockingCommand', 'statement', 0, 'error'),
  redisRule('RedisForbidSubscription', 'statement', 0, 'error'),
  redisRule('RedisStreamStateChange', 'statement', 0, 'warn'),
  {
    name: 'DorisRequireDistribution',
    category: 'table',

    desc: t('DorisRequireDistribution'),
    type: 'Doris',
    tp: 0,
  },
  {
    name: 'DorisBucketLimit',
    category: 'table',

    desc: t('DorisBucketLimit'),
    type: 'Doris',
    tp: 1,
  },
  {
    name: 'DorisReplicationNum',
    category: 'table',

    desc: t('DorisReplicationNum'),
    type: 'Doris',
    tp: 1,
  },
  {
    name: 'DorisKeyModel',
    category: 'table',

    desc: t('DorisKeyModel'),
    type: 'Doris',
    tp: 0,
  },
];

export { rule, Rule };
// 七类页签:顺序即页签顺序,计数由 categoryCounts 运行时算出(设计见 .zcode/superpowers/design.md)。
export const RULE_CATEGORIES: { key: RuleCategory; i18n: string }[] = [
  { key: 'statement', i18n: 'ruleCatStatement' },
  { key: 'table', i18n: 'ruleCatTable' },
  { key: 'column', i18n: 'ruleCatColumn' },
  { key: 'index', i18n: 'ruleCatIndex' },
  { key: 'naming', i18n: 'ruleCatNaming' },
  { key: 'system', i18n: 'ruleCatSystem' },
  { key: 'engine', i18n: 'ruleCatEngine' },
];

export function filterRules(
  list: Rule[],
  cat: RuleCategory | 'all',
  engine?: RuleEngine,
): Rule[] {
  return cat === 'all'
    ? list
    : list.filter((r) => ruleCategory(r, engine) === cat);
}

// 规则适用的数据库类型：Mongo/Redis/Doris 是各自专属规则；
// Online-DDL 只在 MySQL 走 gh-ost；其余 SQL 规则在 MySQL/PostgreSQL/Doris 之间共用同一批开关。
export type RuleEngine = 'mysql' | 'postgres' | 'mongo' | 'redis' | 'doris';

export const RULE_ENGINES: { key: RuleEngine; label: string }[] = [
  { key: 'mysql', label: 'MySQL' },
  { key: 'postgres', label: 'PostgreSQL' },
  { key: 'mongo', label: 'MongoDB' },
  { key: 'redis', label: 'Redis' },
  { key: 'doris', label: 'Doris' },
];

interface EngineCategory {
  key: RuleCategory;
  i18n: string;
  // 未列出规则时沿用通用分类；列出的规则仅在当前引擎下重新分组。
  rules?: string[];
}

const ENGINE_CATEGORIES: Record<RuleEngine, EngineCategory[]> = {
  mysql: [
    ...RULE_CATEGORIES.map((c) =>
      c.key === 'engine' ? { ...c, i18n: 'ruleCatExecution' } : c,
    ),
    {
      key: 'osc',
      i18n: 'ruleCatOnlineChange',
      rules: ['IsOSC', 'OscSize', 'OSCExpr'],
    },
  ],
  postgres: RULE_CATEGORIES.map((c) =>
    c.key === 'engine' ? { ...c, i18n: 'ruleCatExecution' } : c,
  ),
  mongo: [
    {
      key: 'document',
      i18n: 'ruleCatDocumentWrite',
      rules: [
        'MongoForbidEmptyFilter',
        'MongoForbidImmutableId',
        'MongoForbidUpsert',
        'MongoForbidMultiWrite',
        'MongoMaxAffectRows',
      ],
    },
    {
      key: 'collection',
      i18n: 'ruleCatCollection',
      rules: [
        'MongoForbidDropCollection',
        'MongoForbidSystemCollection',
        'MongoForbidCappedConvert',
        'MongoForbidCollMod',
      ],
    },
    {
      key: 'query',
      i18n: 'ruleCatQuery',
      rules: [
        'MongoRegexUnanchored',
        'MongoNegationOperator',
        'MongoOrClause',
        'MongoLargeInList',
        'MongoQueryForbidNoFilter',
        'MongoQueryForbidLookup',
        'MongoQueryForbidNoLimit',
      ],
    },
    { key: 'index', i18n: 'ruleCatIndex' },
    { key: 'naming', i18n: 'ruleCatNaming' },
    {
      key: 'security',
      i18n: 'ruleCatSecurity',
      rules: [
        'MongoForbidDangerous',
        'MongoForbidWhere',
        'MongoForbidAdminCommand',
      ],
    },
  ],
  redis: [
    {
      key: 'command',
      i18n: 'ruleCatCommand',
      rules: [
        'RedisCommandSyntax',
        'RedisUnknownCommand',
        'RedisKeyExtraction',
        'RedisForbidConnectionControl',
        'RedisForbidWatch',
        'RedisForbidBlockingCommand',
        'RedisForbidSubscription',
      ],
    },
    {
      key: 'key',
      i18n: 'ruleCatKey',
      rules: [
        'RedisKeyPrefix',
        'RedisMaxKeyLen',
        'RedisForbiddenKeyPattern',
        'RedisSensitiveKeyAccess',
        'RedisDbScope',
      ],
    },
    {
      key: 'read',
      i18n: 'ruleCatRead',
      rules: [
        'RedisForbidKeysCommand',
        'RedisForbidRandomKey',
        'RedisScanMatchRequired',
        'RedisMaxScanCount',
        'RedisFullCollectionRead',
        'RedisMaxReadElements',
        'RedisMaxReadKeys',
        'RedisExpensiveRead',
      ],
    },
    {
      key: 'write',
      i18n: 'ruleCatWrite',
      rules: [
        'RedisMaxValueSize',
        'RedisMaxCommandPayload',
        'RedisMaxWriteKeys',
        'RedisMaxWriteElements',
        'RedisNonIdempotentWrite',
        'RedisLargeOffsetWrite',
        'RedisForbidRename',
        'RedisCopyOverwrite',
        'RedisStoreOperation',
        'RedisStreamStateChange',
      ],
    },
    {
      key: 'ttl',
      i18n: 'ruleCatTTL',
      rules: [
        'RedisRequireTtl',
        'RedisTtlLossOnOverwrite',
        'RedisForbidPersist',
        'RedisMinTtl',
        'RedisMaxTtl',
        'RedisImmediateExpire',
      ],
    },
    {
      key: 'delete',
      i18n: 'ruleCatDelete',
      rules: [
        'RedisDeleteKey',
        'RedisMaxDeleteKeys',
        'RedisProtectedKeyDelete',
        'RedisLargeRangeDelete',
      ],
    },
    {
      key: 'script',
      i18n: 'ruleCatScript',
      rules: ['RedisForbidScript', 'RedisForbidScriptManagement'],
    },
    {
      key: 'security',
      i18n: 'ruleCatSecurity',
      rules: [
        'RedisForbidDangerous',
        'RedisForbidAdmin',
        'RedisForbidDebug',
        'RedisForbidMonitor',
        'RedisForbidAclChange',
        'RedisForbidModuleChange',
        'RedisForbidReplica',
        'RedisForbidClusterChange',
        'RedisForbidPersistence',
        'RedisForbidMigration',
        'RedisForbidMove',
      ],
    },
  ],
  doris: [
    ...RULE_CATEGORIES.map((c) =>
      c.key === 'engine' ? { ...c, i18n: 'ruleCatExecution' } : c,
    ),
    {
      key: 'distribution',
      i18n: 'ruleCatDistribution',
      rules: ['DorisRequireDistribution', 'DorisBucketLimit'],
    },
    {
      key: 'replication',
      i18n: 'ruleCatReplication',
      rules: ['DorisReplicationNum'],
    },
    { key: 'model', i18n: 'ruleCatKeyModel', rules: ['DorisKeyModel'] },
  ],
};

function ruleCategory(r: Rule, engine?: RuleEngine): RuleCategory {
  if (!engine) return r.category;
  return (
    ENGINE_CATEGORIES[engine].find((c) => c.rules?.includes(r.name))?.key ??
    r.category
  );
}

export function ruleCategories(engine?: RuleEngine): EngineCategory[] {
  return engine ? ENGINE_CATEGORIES[engine] : RULE_CATEGORIES;
}

export function ruleEngines(r: Rule): RuleEngine[] {
  switch (r.type) {
    case 'Mongo':
      return ['mongo'];
    case 'Redis':
      return ['redis'];
    case 'Doris':
      return ['doris'];
    case 'Online-DDL':
      return ['mysql'];
    default:
      return ['mysql', 'postgres', 'doris'];
  }
}

export function filterByEngine(list: Rule[], engine?: RuleEngine): Rule[] {
  return engine ? list.filter((r) => ruleEngines(r).includes(engine)) : list;
}

export function categoryCounts(
  list: Rule[],
  engine?: RuleEngine,
): Record<RuleCategory | 'all', number> {
  const out = { all: list.length } as Record<RuleCategory | 'all', number>;
  for (const c of ruleCategories(engine)) out[c.key] = 0;
  for (const r of list) {
    const category = ruleCategory(r, engine);
    out[category] = (out[category] ?? 0) + 1;
  }
  return out;
}

// Only MongoDB and Redis have dedicated persisted namespaces; SQL fields stay flat.
export function ruleConfig(config: Rules, name: string): EngineRuleConfig {
  if (name.startsWith('Mongo')) return (config.mongodb ??= {});
  if (name.startsWith('Redis')) return (config.redis ??= {});
  return config as EngineRuleConfig;
}
