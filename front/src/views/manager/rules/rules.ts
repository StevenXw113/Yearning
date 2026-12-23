import i18n from '@/lang';
import postgresCatalog from '../../../../../engine/api/postgres_catalog.json';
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
  | 'model';

interface Rule {
  displayName: string;
  catalogRule?: boolean;
  minValue?: number;
  maxValue?: number;
  fixedLevel?: string;
  desc: string;
  // 分类仅用于展示；规则字段直接保存到对应引擎配置。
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
  displayName: t(`${name}.name`),
  category,
  desc: t(`${name}.desc`),
  type: 'Redis',
  tp,
  level,
  dbaApproval: REDIS_DBA_APPROVAL_RULES.includes(name),
});

function hbaseRule(
  name: string,
  category: RuleCategory,
  tp = 0,
  maxValue?: number,
): Rule {
  return {
    name,
    category,
    tp,
    maxValue,
    type: 'HBase',
    fixedLevel: 'error',
    displayName: t(`${name}.name`),
    desc: t(`${name}.desc`),
  };
}

const postgresParameterMax: Record<string, number> = {
  PostgresMaxResultRows: 1000000,
  PostgresMaxResultBytes: 1073741824,
  PostgresMaxUserConcurrency: 1000,
  PostgresMaxWorkMemKB: 1048576,
  PostgresMaxTempFileKB: 2147483647,
  PostgresMaxParallelWorkers: 64,
  PostgresMaxTransactionMS: 600000,
  PostgresMaxSnapshotAgeMS: 600000,
  PostgresStatementTimeoutMS: 600000,
  PostgresLockTimeoutMS: 600000,
  PostgresIdleTransactionTimeoutMS: 600000,
};

const rule: Rule[] = [
  {
    name: 'DDLCheckColumnNullable',
    displayName: t('DDLCheckColumnNullable.name'),
    desc: t('DDLCheckColumnNullable.desc'),
    category: 'column',
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLPrimaryKeyMust',
    displayName: t('DDLPrimaryKeyMust.name'),
    desc: t('DDLPrimaryKeyMust.desc'),
    category: 'naming',
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableAutoIncrement',
    displayName: t('DDLEnableAutoIncrement.name'),
    desc: t('DDLEnableAutoIncrement.desc'),
    category: 'column',
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableAcrossDBRename',
    displayName: t('DDLEnableAcrossDBRename.name'),
    desc: t('DDLEnableAcrossDBRename.desc'),
    category: 'table',
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableNullIndexName',
    displayName: t('DDLEnableNullIndexName.name'),
    desc: t('DDLEnableNullIndexName.desc'),
    category: 'index',
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLMaxKey',
    displayName: t('DDLMaxKey.name'),
    desc: t('DDLMaxKey.desc'),
    category: 'index',
    type: 'DDL',
    tp: 1,
  },
  {
    name: 'DMLAllowInsertNull',
    displayName: t('DMLAllowInsertNull.name'),
    desc: t('DMLAllowInsertNull.desc'),
    category: 'statement',
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DDLImplicitTypeConversion',
    displayName: t('DDLImplicitTypeConversion.name'),
    desc: t('DDLImplicitTypeConversion.desc'),
    category: 'statement',
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLSelect',
    displayName: t('DMLSelect.name'),
    desc: t('DMLSelect.desc'),
    category: 'statement',
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DDLCheckTableComment',
    displayName: t('DDLCheckTableComment.name'),
    category: 'table',

    desc: t('DDLCheckTableComment.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDlCheckColumnComment',
    displayName: t('DDlCheckColumnComment.name'),
    category: 'column',

    desc: t('DDlCheckColumnComment.desc'),
    type: 'DDL',
    tp: 0,
  },

  {
    name: 'DDLCheckColumnDefault',
    displayName: t('DDLCheckColumnDefault.name'),
    category: 'column',

    desc: t('DDLCheckColumnDefault.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLCheckFloatDouble',
    displayName: t('DDLCheckFloatDouble.name'),
    category: 'column',

    desc: t('DDLCheckFloatDouble.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableAutoincrementInit',
    displayName: t('DDLEnableAutoincrementInit.name'),
    category: 'column',

    desc: t('DDLEnableAutoincrementInit.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnablePrimaryKey',
    displayName: t('DDLEnablePrimaryKey.name'),
    category: 'table',

    desc: t('DDLEnablePrimaryKey.desc'),
    type: 'DDL',
    tp: 0,
  },

  {
    name: 'DDLEnableAutoincrementUnsigned',
    displayName: t('DDLEnableAutoincrementUnsigned.name'),
    category: 'column',

    desc: t('DDLEnableAutoincrementUnsigned.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLIndexNameSpec',
    displayName: t('DDLIndexNameSpec.name'),
    category: 'naming',

    desc: t('DDLIndexNameSpec.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'CheckIdentifier',
    displayName: t('CheckIdentifier.name'),
    category: 'naming',

    desc: t('CheckIdentifier.desc'),
    type: 'DDL',
    tp: 0,
  },

  {
    name: 'DDLEnableDropTable',
    displayName: t('DDLEnableDropTable.name'),
    dbaApproval: true,
    category: 'table',

    desc: t('DDLEnableDropTable.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableDropDatabase',
    displayName: t('DDLEnableDropDatabase.name'),
    dbaApproval: true,
    category: 'table',

    desc: t('DDLEnableDropDatabase.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLForbidTruncate',
    displayName: t('DDLForbidTruncate.name'),
    dbaApproval: true,
    category: 'table',

    desc: t('DDLForbidTruncate.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLEnableForeignKey',
    displayName: t('DDLEnableForeignKey.name'),
    category: 'table',

    desc: t('DDLEnableForeignKey.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    // 表名前缀：与「表名最大长度」合成同一条命名规则（tp=2 为文本输入）
    name: 'DDLTablePrefix',
    displayName: t('DDLTablePrefix.name'),
    category: 'naming',

    desc: t('DDLTablePrefix.desc'),
    type: 'DDL',
    tp: 2,
  },
  {
    name: 'DDLAllowPRINotInt',
    displayName: t('DDLAllowPRINotInt.name'),
    category: 'table',

    desc: t('DDLAllowPRINotInt.desc'),
    type: 'DDL',
    tp: 0,
  },

  {
    name: 'DDLMultiToCommit',
    displayName: t('DDLMultiToCommit.name'),
    category: 'engine',

    desc: t('DDLMultiToCommit.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLAllowMultiAlter',
    displayName: t('DDLAllowMultiAlter.name'),
    category: 'table',

    desc: t('DDLAllowMultiAlter.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLAllowColumnType',
    displayName: t('DDLAllowColumnType.name'),
    category: 'column',

    desc: t('DDLAllowColumnType.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'DDLAllowChangeColumnPosition',
    displayName: t('DDLAllowChangeColumnPosition.name'),
    category: 'column',

    desc: t('DDLAllowChangeColumnPosition.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'AllowCreateView',
    displayName: t('AllowCreateView.name'),
    category: 'table',

    desc: t('AllowCreateView.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'AllowCreatePartition',
    displayName: t('AllowCreatePartition.name'),
    category: 'table',

    desc: t('AllowCreatePartition.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'AllowSpecialType',
    displayName: t('AllowSpecialType.name'),
    category: 'system',

    desc: t('AllowSpecialType.desc'),
    type: 'DDL',
    tp: 0,
  },
  {
    name: 'SupportCollation',
    displayName: t('SupportCollation.name'),
    category: 'system',

    desc: t('SupportCollation.desc'),
    type: 'DDL',
    tp: 2,
  },
  {
    name: 'SupportCharset',
    displayName: t('SupportCharset.name'),
    category: 'system',

    desc: t('SupportCharset.desc'),
    type: 'DDL',
    tp: 2,
  },
  {
    name: 'MustHaveColumns',
    displayName: t('MustHaveColumns.name'),
    category: 'system',

    desc: t('MustHaveColumns.desc'),
    type: 'DDL',
    tp: 2,
  },
  {
    name: 'DDLMaxKeyParts',
    displayName: t('DDLMaxKeyParts.name'),
    category: 'index',

    desc: t('DDLMaxKeyParts.desc'),
    type: 'DDL',
    tp: 1,
  },

  {
    name: 'MaxDDLAffectRows',
    fixedLevel: t('ruleExecutionLimit'),
    displayName: t('MaxDDLAffectRows.name'),
    category: 'engine',

    desc: t('MaxDDLAffectRows.desc'),
    type: 'DDL',
    tp: 1,
  },
  {
    name: 'DDLMaxCharLength',
    displayName: t('DDLMaxCharLength.name'),
    category: 'column',

    desc: t('DDLMaxCharLength.desc'),
    type: 'DDL',
    tp: 1,
  },
  {
    name: 'MaxTableNameLen',
    displayName: t('MaxTableNameLen.name'),
    category: 'naming',

    desc: t('MaxTableNameLen.desc'),
    type: 'DDL',
    tp: 1,
  },
  {
    name: 'DMLMaxInsertRows',
    displayName: t('DMLMaxInsertRows.name'),
    category: 'engine',

    desc: t('DMLMaxInsertRows.desc'),
    type: 'DML',
    tp: 1,
  },
  {
    name: 'DMLWhereExprValueIsNull',
    displayName: t('DMLWhereExprValueIsNull.name'),
    category: 'statement',

    desc: t('DMLWhereExprValueIsNull.desc'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLAllowLimitSTMT',
    displayName: t('DMLAllowLimitSTMT.name'),
    category: 'statement',

    desc: t('DMLAllowLimitSTMT.desc'),
    type: 'DML',
    tp: 0,
  },

  {
    name: 'DMLInsertColumns',
    displayName: t('DMLInsertColumns.name'),
    category: 'statement',

    desc: t('DMLInsertColumns.desc'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLInsertMustExplicitly',
    displayName: t('DMLInsertMustExplicitly.name'),
    category: 'statement',

    desc: t('DMLInsertMustExplicitly.desc'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLWhere',
    displayName: t('DMLWhere.name'),
    category: 'statement',

    desc: t('DMLWhere.desc'),
    type: 'DML',
    tp: 0,
  },
  {
    name: 'DMLOrder',
    displayName: t('DMLOrder.name'),
    category: 'statement',

    desc: t('DMLOrder.desc'),
    type: 'DML',
    tp: 0,
  },

  {
    name: 'MaxAffectRows',
    fixedLevel: t('ruleExecutionLimit'),
    displayName: t('MaxAffectRows.name'),
    category: 'engine',

    desc: t('MaxAffectRows.desc'),
    type: 'DML',
    tp: 1,
  },
  {
    name: 'DMLTransaction',
    fixedLevel: t('ruleExecutionSetting'),
    displayName: t('DMLTransaction.name'),
    category: 'engine',

    desc: t('DMLTransaction.desc'),
    type: 'DML',
    tp: 0,
  },

  // --- MongoDB 变更规则 ---
  // 与 SQL 规则同构：开关 + 级别（级别走 RuleLevel，默认 error）
  {
    name: 'MongoForbidEmptyFilter',
    displayName: t('MongoForbidEmptyFilter.name'),
    category: 'statement',

    desc: t('MongoForbidEmptyFilter.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidDangerous',
    displayName: t('MongoForbidDangerous.name'),
    category: 'statement',

    desc: t('MongoForbidDangerous.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidWhere',
    displayName: t('MongoForbidWhere.name'),
    category: 'statement',

    desc: t('MongoForbidWhere.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidDropCollection',
    displayName: t('MongoForbidDropCollection.name'),
    dbaApproval: true,
    category: 'table',

    desc: t('MongoForbidDropCollection.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidSystemCollection',
    displayName: t('MongoForbidSystemCollection.name'),
    category: 'table',

    desc: t('MongoForbidSystemCollection.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidAdminCommand',
    displayName: t('MongoForbidAdminCommand.name'),
    dbaApproval: true,
    category: 'statement',

    desc: t('MongoForbidAdminCommand.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidImmutableId',
    displayName: t('MongoForbidImmutableId.name'),
    category: 'table',

    desc: t('MongoForbidImmutableId.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidUpsert',
    displayName: t('MongoForbidUpsert.name'),
    category: 'statement',
    desc: t('MongoForbidUpsert.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidMultiWrite',
    displayName: t('MongoForbidMultiWrite.name'),
    category: 'statement',
    desc: t('MongoForbidMultiWrite.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidCappedConvert',
    displayName: t('MongoForbidCappedConvert.name'),
    category: 'table',

    desc: t('MongoForbidCappedConvert.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidCollMod',
    displayName: t('MongoForbidCollMod.name'),
    category: 'table',

    desc: t('MongoForbidCollMod.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoIndexKeyLimit',
    displayName: t('MongoIndexKeyLimit.name'),
    category: 'index',

    desc: t('MongoIndexKeyLimit.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 1,
  },
  {
    name: 'MongoIndexNameSpec',
    displayName: t('MongoIndexNameSpec.name'),
    category: 'naming',

    desc: t('MongoIndexNameSpec.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 2,
  },
  {
    name: 'MongoCollectionPrefix',
    displayName: t('MongoCollectionPrefix.name'),
    category: 'naming',

    desc: t('MongoCollectionPrefix.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 2,
  },
  {
    name: 'MongoMaxCollectionNameLen',
    displayName: t('MongoMaxCollectionNameLen.name'),
    category: 'naming',

    desc: t('MongoMaxCollectionNameLen.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 1,
  },
  {
    name: 'MongoRegexUnanchored',
    displayName: t('MongoRegexUnanchored.name'),
    category: 'statement',

    desc: t('MongoRegexUnanchored.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoNegationOperator',
    displayName: t('MongoNegationOperator.name'),
    category: 'statement',

    desc: t('MongoNegationOperator.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoOrClause',
    displayName: t('MongoOrClause.name'),
    category: 'statement',

    desc: t('MongoOrClause.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoLargeInList',
    displayName: t('MongoLargeInList.name'),
    category: 'statement',

    desc: t('MongoLargeInList.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 1,
  },
  {
    name: 'MongoQueryForbidNoFilter',
    displayName: t('MongoQueryForbidNoFilter.name'),
    category: 'statement',

    desc: t('MongoQueryForbidNoFilter.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoQueryForbidLookup',
    displayName: t('MongoQueryForbidLookup.name'),
    category: 'statement',

    desc: t('MongoQueryForbidLookup.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoQueryForbidNoLimit',
    displayName: t('MongoQueryForbidNoLimit.name'),
    category: 'statement',

    desc: t('MongoQueryForbidNoLimit.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoRequireWritable',
    displayName: t('MongoRequireWritable.name'),
    category: 'engine',
    desc: t('MongoRequireWritable.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoRequireCollection',
    displayName: t('MongoRequireCollection.name'),
    category: 'engine',
    desc: t('MongoRequireCollection.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoRequireValidator',
    displayName: t('MongoRequireValidator.name'),
    category: 'engine',
    desc: t('MongoRequireValidator.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidCappedCollection',
    displayName: t('MongoForbidCappedCollection.name'),
    category: 'engine',
    desc: t('MongoForbidCappedCollection.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoIndexCountLimit',
    displayName: t('MongoIndexCountLimit.name'),
    category: 'index',
    desc: t('MongoIndexCountLimit.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 1,
  },
  {
    name: 'MongoForbidCollectionScan',
    displayName: t('MongoForbidCollectionScan.name'),
    category: 'statement',
    desc: t('MongoForbidCollectionScan.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoForbidBlockingSort',
    displayName: t('MongoForbidBlockingSort.name'),
    category: 'statement',
    desc: t('MongoForbidBlockingSort.desc'),
    level: 'warn',
    type: 'MongoDB',
    tp: 0,
  },
  {
    name: 'MongoMaxAffectRows',
    fixedLevel: t('ruleExecutionLimit'),
    displayName: t('MongoMaxAffectRows.name'),
    category: 'engine',

    desc: t('MongoMaxAffectRows.desc'),
    level: 'error',
    type: 'MongoDB',
    tp: 1,
  },
  hbaseRule('HBaseAllowDropTable', 'security'),
  hbaseRule('HBaseAllowTruncateTable', 'security'),
  hbaseRule('HBaseAllowDropFamily', 'security'),
  hbaseRule('HBaseAllowModifyFamily', 'security'),
  hbaseRule('HBaseAllowCreateNamespace', 'security'),
  hbaseRule('HBaseAllowModifyNamespace', 'security'),
  hbaseRule('HBaseAllowDropNamespace', 'security'),
  hbaseRule('HBaseAllowGrant', 'security'),
  hbaseRule('HBaseAllowRevoke', 'security'),
  hbaseRule('HBaseAllowSetBalancer', 'security'),
  hbaseRule('HBaseAllowSetNormalizer', 'security'),
  hbaseRule('HBaseAllowedPrincipals', 'security', 2),
  hbaseRule('HBaseAllowedNamespaces', 'security', 2),
  hbaseRule('HBaseAllowedClusters', 'security', 2),
  hbaseRule('HBaseAllowPut', 'security'),
  hbaseRule('HBaseAllowDeleteVersion', 'security'),
  hbaseRule('HBaseAllowCreateTable', 'security'),
  hbaseRule('HBaseAllowAddFamily', 'security'),
  hbaseRule('HBaseForbidScan', 'query'),
  hbaseRule('HBaseRequireLimit', 'query'),
  hbaseRule('HBaseMaxScanRows', 'query', 1, 100),
  hbaseRule('HBaseMinPrefixBytes', 'query', 1, 4096),
  hbaseRule('HBaseMaxColumns', 'query', 1, 16),
  hbaseRule('HBaseAllowedTables', 'security', 2),
  hbaseRule('HBaseAllowedFamilies', 'security', 2),
  hbaseRule('HBaseForceMask', 'security'),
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
    level: 'error',
    displayName: t('DorisRequireDistribution.name'),
    category: 'table',

    desc: t('DorisRequireDistribution.desc'),
    type: 'Doris',
    tp: 0,
  },
  {
    name: 'DorisBucketLimit',
    level: 'warn',
    displayName: t('DorisBucketLimit.name'),
    category: 'table',

    desc: t('DorisBucketLimit.desc'),
    type: 'Doris',
    tp: 1,
  },
  {
    name: 'DorisReplicationNum',
    level: 'warn',
    displayName: t('DorisReplicationNum.name'),
    category: 'table',

    desc: t('DorisReplicationNum.desc'),
    type: 'Doris',
    tp: 1,
  },
  {
    name: 'DorisKeyModel',
    level: 'observe',
    displayName: t('DorisKeyModel.name'),
    category: 'table',

    desc: t('DorisKeyModel.desc'),
    type: 'Doris',
    tp: 0,
  },
  ...postgresCatalog.map((entry): Rule => ({
    name: entry.id,
    displayName: entry.name,
    category: entry.category as RuleCategory,
    catalogRule: true,
    desc: entry.description,
    type: 'PostgreSQL',
    tp: 0,
    level: entry.default_level as 'error' | 'warn' | 'observe',
    dbaApproval: entry.requires_dba_approval,
  })),
  ...[
    ['PostgresMaxResultRows', 'query', 1],
    ['PostgresMaxResultBytes', 'query', 1],
    ['PostgresMaxUserConcurrency', 'engine', 1],
    ['PostgresMaxWorkMemKB', 'engine', 1],
    ['PostgresMaxTempFileKB', 'engine', 1],
    ['PostgresMaxParallelWorkers', 'engine', 1],
    ['PostgresMaxTransactionMS', 'engine', 1],
    ['PostgresMaxSnapshotAgeMS', 'engine', 1],
    ['PostgresMaxReplicationLagBytes', 'engine', 1],
    ['PostgresMaxActiveSessions', 'engine', 1],
    ['PostgresMaxRelationBytes', 'table', 1],
    ['PostgresMaxIntermediateBytes', 'query', 1],
    ['PostgresMaxJoinExpansion', 'query', 1],
    ['PostgresMaxStatisticsAgeHours', 'query', 1],
    ['PostgresProtectedObjects', 'security', 3],
    ['PostgresSensitiveColumns', 'security', 3],
    ['PostgresGovernanceJSON', 'table', 3],
    ['PostgresCapabilityJSON', 'engine', 3],
    ['PostgresStatementTimeoutMS', 'engine', 1],
    ['PostgresLockTimeoutMS', 'engine', 1],
    ['PostgresIdleTransactionTimeoutMS', 'engine', 1],
    ['PostgresMaxAffectRows', 'write', 1],
    ['PostgresMaxPlanRows', 'query', 1],
    ['PostgresMaxPlanCost', 'query', 1],
    ['PostgresMaxOffset', 'query', 1],
    ['PostgresRequireConcurrentIndex', 'index', 0],
  ].map(([name, category, tp]): Rule => ({
    name: name as string,
    displayName: t(`${name}.name`),
    category: category as RuleCategory,
    desc: t(`${name}.desc`),
    type: 'PostgreSQL',
    tp: tp as number,
    level: 'warn',
    fixedLevel: t('ruleParameterSetting'),
    minValue: 0,
    maxValue: postgresParameterMax[name as string] ?? Number.MAX_SAFE_INTEGER,
  })),
];

export { rule, Rule };
// 通用分类的顺序即页签顺序；各引擎按实际适用规则计算数量。
export const RULE_CATEGORIES: { key: RuleCategory; i18n: string }[] = [
  { key: 'statement', i18n: 'ruleCatStatement' },
  { key: 'table', i18n: 'ruleCatTable' },
  { key: 'column', i18n: 'ruleCatColumn' },
  { key: 'index', i18n: 'ruleCatIndex' },
  { key: 'naming', i18n: 'ruleCatNaming' },
  { key: 'system', i18n: 'ruleCatSystem' },
  { key: 'engine', i18n: 'ruleCatEngine' },
  { key: 'security', i18n: 'ruleCatSecurity' },
  { key: 'write', i18n: 'ruleCatWrite' },
  { key: 'query', i18n: 'ruleCatQuery' },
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
// PostgreSQL 使用独立规则命名空间，Doris 仅复用实际接入的公共控制。
export type RuleEngine =
  'mysql' | 'postgres' | 'mongo' | 'redis' | 'doris' | 'hbase';

export const RULE_ENGINES: { key: RuleEngine; label: string }[] = [
  { key: 'mysql', label: 'MySQL' },
  { key: 'postgres', label: 'PostgreSQL' },
  { key: 'mongo', label: 'MongoDB' },
  { key: 'redis', label: 'Redis' },
  { key: 'hbase', label: 'HBase' },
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
  ],
  postgres: [
    { key: 'security', i18n: 'ruleCatSecurity' },
    { key: 'table', i18n: 'ruleCatTable' },
    { key: 'index', i18n: 'ruleCatIndex' },
    { key: 'write', i18n: 'ruleCatWrite' },
    { key: 'query', i18n: 'ruleCatQuery' },
    { key: 'engine', i18n: 'ruleCatExecution' },
  ],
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
        'MongoRequireWritable',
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
        'MongoRequireCollection',
        'MongoRequireValidator',
        'MongoForbidCappedCollection',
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
        'MongoForbidCollectionScan',
        'MongoForbidBlockingSort',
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
  hbase: [
    { key: 'query', i18n: 'ruleCatRead' },
    { key: 'security', i18n: 'ruleCatSecurity' },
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
    case 'PostgreSQL':
      return ['postgres'];
    case 'MongoDB':
      return ['mongo'];
    case 'HBase':
      return ['hbase'];
    case 'Redis':
      return ['redis'];
    case 'Doris':
      return ['doris'];
    default:
      return [
        'DDLEnableDropTable',
        'DDLEnableDropDatabase',
        'DDLForbidTruncate',
        'DDLMultiToCommit',
        'MaxDDLAffectRows',
        'MaxAffectRows',
        'DDLCheckTableComment',
        'DDlCheckColumnComment',
        'DDLCheckColumnDefault',
        'DDLCheckColumnNullable',
        'DDLCheckFloatDouble',
        'DDLTablePrefix',
        'MaxTableNameLen',
        'DDLMaxCharLength',
        'MustHaveColumns',
        'DMLWhere',
        'DMLWhereExprValueIsNull',
        'DMLInsertColumns',
        'DMLInsertMustExplicitly',
        'DMLMaxInsertRows',
        'DMLAllowInsertNull',
        'DDLImplicitTypeConversion',
        'DMLSelect',
      ].includes(r.name)
        ? ['mysql', 'doris']
        : ['mysql'];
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

// Engine policies are stored in their own persisted namespaces.
export function ruleConfig(
  config: Rules,
  name: string,
  create = true,
): EngineRuleConfig {
  const namespace = name.startsWith('Postgres')
    ? 'postgres'
    : name.startsWith('Mongo')
      ? 'mongodb'
      : name.startsWith('Redis')
        ? 'redis'
        : name.startsWith('HBase')
          ? 'hbase'
          : undefined;
  if (namespace)
    return create ? (config[namespace] ??= {}) : (config[namespace] ?? {});
  return config as EngineRuleConfig;
}
