export default {
  HBaseAllowDropTable: { name: 'Drop table', desc: 'Admin only. Requires target confirmation, allowlists and DBA approval.' },
  HBaseAllowTruncateTable: { name: 'Truncate table (preserve splits)', desc: 'Admin only. Requires target confirmation, allowlists and DBA approval.' },
  HBaseAllowDropFamily: { name: 'Drop column family', desc: 'Admin only. Requires target confirmation, allowlists and DBA approval.' },
  HBaseAllowModifyFamily: { name: 'Update max versions and TTL', desc: 'Admin only. Requires target confirmation, allowlists and DBA approval.' },
  HBaseAllowCreateNamespace: { name: 'Create namespace', desc: 'Admin only. Requires target confirmation, allowlists and DBA approval.' },
  HBaseAllowModifyNamespace: { name: 'Edit namespace description', desc: 'Admin only. Requires target confirmation, allowlists and DBA approval.' },
  HBaseAllowDropNamespace: { name: 'Drop empty namespace', desc: 'Admin only. Requires target confirmation, allowlists and DBA approval.' },
  HBaseAllowGrant: { name: 'Grant table READ / WRITE', desc: 'Admin only. Requires target confirmation, allowlists and DBA approval.' },
  HBaseAllowRevoke: { name: 'Revoke table READ / WRITE', desc: 'Admin only. Requires target confirmation, allowlists and DBA approval.' },
  HBaseAllowSetBalancer: { name: 'Switch cluster balancer', desc: 'Admin only. Requires target confirmation, allowlists and DBA approval.' },
  HBaseAllowSetNormalizer: { name: 'Switch region normalizer', desc: 'Admin only. Requires target confirmation, allowlists and DBA approval.' },
  HBaseAllowedPrincipals: { name: 'Allowed ACL users', desc: 'Case-sensitive comma-separated names. No spaces or wildcards.' },
  HBaseAllowedNamespaces: { name: 'Allowed namespaces', desc: 'Case-sensitive comma-separated names. No spaces or wildcards.' },
  HBaseAllowedClusters: { name: 'Allowed cluster IDs', desc: 'Case-sensitive comma-separated names. No spaces or wildcards.' },
  HBaseAllowPut: { name: 'Allow cell put', desc: 'Dedicated change source only. Both allowlists and DBA approval are required.' },
  HBaseAllowDeleteVersion: { name: 'Allow single-version delete', desc: 'Dedicated change source only. Both allowlists and DBA approval are required.' },
  HBaseAllowCreateTable: { name: 'Allow table creation', desc: 'Dedicated change source only. Both allowlists and DBA approval are required.' },
  HBaseAllowAddFamily: { name: 'Allow adding a family', desc: 'Dedicated change source only. Both allowlists and DBA approval are required.' },
  HBaseForbidScan: { name: 'Block scans', desc: 'Allow only single-row Get operations.' },
  HBaseRequireLimit: { name: 'Require a scan limit', desc: 'Reject scans without an explicit limit.' },
  HBaseMaxScanRows: { name: 'Maximum requested scan rows', desc: 'Omitting limit requests 100 rows. Zero keeps the hard cap of 100.' },
  HBaseMinPrefixBytes: { name: 'Minimum prefix bytes', desc: 'A positive value requires a prefix of at least this many decoded bytes and disallows start/stop scans.' },
  HBaseMaxColumns: { name: 'Maximum projected columns', desc: 'Applies to Get and Scan. Zero keeps the hard cap of 16.' },
  HBaseAllowedTables: { name: 'Allowed tables', desc: 'Exact, case-sensitive names without namespaces, separated by commas. No spaces or wildcards. Required for changes; optional for queries.' },
  HBaseAllowedFamilies: { name: 'Allowed families', desc: 'Every projected family must match. Comma-separated names without spaces. Required for changes; optional for queries.' },
  HBaseForceMask: { name: 'Force result masking', desc: 'Mask row keys, qualifiers and values. Turning this off never disables source masking.' },
  ruleParameterSetting: 'Parameter setting',
  DDLCheckColumnNullable: { name: "Required column nullability", desc: "Require NOT NULL on new or modified non-TIMESTAMP columns; primary keys are implicitly non-null." },
  DDLPrimaryKeyMust: { name: "Primary key column name", desc: "Require a single primary key column named id." },
  DDLEnableAutoIncrement: { name: "Auto-increment primary key", desc: "Require a single AUTO_INCREMENT primary key; inspect existing metadata for ALTER TABLE." },
  DDLEnableAcrossDBRename: { name: "Allow cross-database rename", desc: "When disabled, reject table renames that move a table to another database." },
  DDLEnableNullIndexName: { name: "Allow generated index names", desc: "When disabled, require explicit secondary index names; PRIMARY KEY has a fixed name." },
  DDLMaxKey: { name: "Maximum table indexes", desc: "Limit the resulting index count including the primary key; 0 disables the limit." },
  DMLAllowInsertNull: { name: "Allow explicit NULL inserts", desc: "When disabled, reject explicit NULL in INSERT/REPLACE VALUES, SET, or SELECT projections." },
  DDLImplicitTypeConversion: { name: "Implicit type conversion", desc: "Inspect conversions between number, string, temporal, binary and JSON type families using actual column metadata; same-family precision and length changes are not checked; require explicit CAST when expression types cannot be established." },
  DMLSelect: { name: "DML subquery check", desc: "Reject INSERT SELECT and subqueries in UPDATE or DELETE." },
  ruleDBAApprovalPolicyDesc:
    'Destructive database/table changes, data clearing, column deletion, privilege changes and instance configuration require DBA approval regardless of rule switches or levels. Naming, comments and index conventions follow their review levels. Unsupported commands remain unavailable after approval.',
  ruleDBAApprovalPolicy:
    'High-risk operations require DBA approval across all engines',
  ruleDBAApprovalLevel: 'DBA approval',
  ruleDBAApprovalRequired: 'DBA approval required; always enabled',
  DMLTransaction: {
    name: 'Transactional writes',
    desc: 'Execute DML in a transaction and roll back failures according to executor policy; implicit-commit DDL is excluded.',
  },
  DDLCheckTableComment: {
    name: 'Table comments',
    desc: 'Require a non-empty table comment in CREATE TABLE.',
  },
  DDlCheckColumnComment: {
    name: 'Column comments',
    desc: 'Require a non-empty comment for each new column.',
  },
  DDLCheckColumnDefault: {
    name: 'Column defaults',
    desc: 'Check defaults on ordinary columns; generated, auto-increment and primary key columns follow engine policy.',
  },
  DDLCheckFloatDouble: {
    name: 'Floating-point types',
    desc: 'Check FLOAT and DOUBLE columns; consider DECIMAL for exact values. This rule does not convert types.',
  },
  DDLEnableAutoincrementInit: {
    name: 'Auto-increment start',
    desc: 'Check whether an explicit AUTO_INCREMENT start exceeds 1.',
  },
  DDLEnableAutoincrementUnsigned: {
    name: 'Unsigned auto-increment',
    desc: 'Check whether auto-increment columns declare UNSIGNED.',
  },
  DDLIndexNameSpec: {
    name: 'Index naming',
    desc: 'Check whether explicit index names start with idx_.',
  },
  CheckIdentifier: {
    name: 'Reserved identifiers',
    desc: 'Check table and column names against the target database reserved words.',
  },
  DDLEnableDropTable: {
    name: 'Table deletion approval',
    desc: 'Dropping a table requires DBA approval, impact review and a recovery plan.',
  },
  DDLEnableDropDatabase: {
    name: 'Database deletion approval',
    desc: 'Dropping a database or schema requires DBA approval, object review and a recovery plan.',
  },
  DDLForbidTruncate: {
    name: 'Table truncation approval',
    desc: 'TRUNCATE requires DBA approval and a verified impact scope and recovery source.',
  },
  DMLInsertMustExplicitly: {
    name: 'Explicit INSERT columns',
    desc: 'Require explicit INSERT and REPLACE columns instead of relying on table column order.',
  },
  DDLEnableForeignKey: {
    name: 'Allow foreign keys',
    desc: 'Allow foreign keys when on; review foreign key creation at the selected level when off.',
  },
  DDLTablePrefix: {
    name: 'Table name prefix',
    desc: 'Required table name prefix, such as app_; leave empty to skip this check.',
  },
  DDLAllowPRINotInt: {
    name: 'Allow non-integer primary keys',
    desc: 'Allow primary key types other than INT and BIGINT when on.',
  },
  DDLMultiToCommit: {
    name: 'Allow multiple DDL statements',
    desc: 'Allow multiple DDL statements per order when on; check their count when off.',
  },
  DDLAllowMultiAlter: {
    name: 'Allow multiple ALTER statements',
    desc: 'Allow separate ALTER statements for the same table when on; review them for consolidation when off.',
  },
  DDLAllowColumnType: {
    name: 'Allow column type changes',
    desc: 'Allow column type or length changes when on; data conversion and truncation risks still require review.',
  },
  DDLAllowChangeColumnPosition: {
    name: 'Allow column reordering',
    desc: 'Allow FIRST and AFTER column reordering when on.',
  },
  AllowCreateView: {
    name: 'Allow views',
    desc: 'Allow CREATE VIEW when on; review view creation at the selected level when off.',
  },
  AllowCreatePartition: {
    name: 'Allow partitions',
    desc: 'Allow partition declarations in CREATE TABLE when on.',
  },
  AllowSpecialType: {
    name: 'Allow special column types',
    desc: 'Allow BIT, ENUM and SET column types when on.',
  },
  SupportCollation: {
    name: 'Allowed collations',
    desc: 'Allowed collations for table or column definitions; comma-separated, empty to skip.',
  },
  SupportCharset: {
    name: 'Allowed character sets',
    desc: 'Allowed character sets for table or column definitions; comma-separated, empty to skip.',
  },
  MustHaveColumns: {
    name: 'Required columns',
    desc: 'Required column names for new tables; comma-separated, empty to skip.',
  },
  DDLMaxKeyParts: {
    name: 'Index column limit',
    desc: 'Maximum columns per index; 0 skips this check.',
  },
  MaxDDLAffectRows: {
    name: 'DDL row limit',
    desc: 'DDL affected-row limit; 0 sets no threshold. Unknown impact remains subject to executor policy.',
  },
  DDLMaxCharLength: {
    name: 'Character column length',
    desc: 'Maximum declared length of character columns, including CHAR and VARCHAR; 0 skips this check.',
  },
  MaxTableNameLen: {
    name: 'Table name length',
    desc: 'Maximum table name length in characters; 0 skips this check.',
  },
  DMLMaxInsertRows: {
    name: 'Rows per INSERT',
    desc: 'Maximum VALUES rows in one INSERT or REPLACE; 0 skips this check. This does not estimate INSERT SELECT.',
  },
  DMLAllowLimitSTMT: {
    name: 'Allow LIMIT in writes',
    desc: 'Allow LIMIT in UPDATE and DELETE when on; review LIMIT clauses at the selected level when off.',
  },
  DMLInsertColumns: {
    name: 'INSERT column list',
    desc: 'Require an explicit target column list in INSERT and REPLACE; database name validation still applies.',
  },
  DMLWhere: {
    name: 'Write filter',
    desc: 'Require WHERE in UPDATE and DELETE; having a filter does not prove a safe impact scope.',
  },
  DMLOrder: {
    name: 'Write ordering',
    desc: 'Check ORDER BY clauses in UPDATE and DELETE.',
  },
  DMLWhereExprValueIsNull: {
    name: 'NULL comparisons',
    desc: 'Check direct NULL comparisons in WHERE; use IS NULL or IS NOT NULL.',
  },
  MaxAffectRows: {
    name: 'Affected row limit',
    desc: 'Write affected-row limit; 0 sets no threshold. Counting follows the executor policy.',
  },
  global: 'Global rules',
  custom_list: 'Custom rule list',
  custom: 'Custom rule',
  customRule: 'Custom audit rules',
  customRuleHelp: 'Matches the submitted statement text with a regular expression. Matches block or warn according to the selected level.',
  customRuleAdd: 'New rule',
  customRuleEdit: 'Edit rule',
  customRuleName: 'Rule name',
  customRulePattern: 'Regular expression',
  customRuleDesc: 'Description',
  customRuleLevel: 'Level',
  customRuleLevelError: 'Block',
  customRuleLevelWarn: 'Warn',
  customRuleEnabled: 'Enabled',
  customRuleDeleteConfirm: 'Delete this custom rule?',
  customRuleSaved: 'Custom rule saved',
  customRuleDeleted: 'Custom rule deleted',
  ruleSearchTips: 'Search rule names, IDs or descriptions',
  ruleHistory: 'Change history',
  ruleHelp: 'How to use',
  ruleDeleteConfirm:
    'Delete this rule set? (refused if a data source still uses it)',
  ruleDeleteDone:
    'Rule set deleted — you can restore it from the change history',
  ruleHelpIntro:
    'Every row on this page (including custom rules that default to off) is defined in engine code; the page only controls the switch and the level. Data sources bind a rule set and configure masked fields in Data source management.',
  ruleHelpAdd:
    'Find rules by engine and category, then review their conditions, units and defaults before changing them.',
  ruleHelpEnable:
    'Normal rules: enable the switch and save. Start with "observe" or "notify" before promoting to "block". High-risk operations always require DBA approval and cannot be disabled or downgraded.',
  ruleHelpDelete:
    'Disable an ordinary rule with its switch; Observe still records findings. Remove source references before deleting a rule set.',
  ruleHelpDoc:
    'Set numeric and text parameters as described. Engines enforce mandatory approvals, safety baselines and execution limits.',
  ruleOperator: 'Operator',
  ruleCreatedAt: 'Time',
  ruleLevelTitle: 'Level',
  ruleLevelError: 'Block (error)',
  ruleLevelWarn: 'Notify (warning)',
  ruleLevelObserve: 'Observe (no block)',
  ruleRollback: 'Rollback',
  ruleLevelDefault: 'Default',
  ruleLevelShortError: 'Block',
  ruleLevelShortWarn: 'Notify',
  ruleLevelShortObserve: 'Observe',
  ruleRollbackConfirm:
    'Roll back to this version? Current rules will be overwritten (the rollback itself is recorded too).',
  ruleRollbackDone: 'Rolled back',
  MongoForbidEmptyFilter: {
    name: 'Write filter',
    desc: 'Require a non-empty filter for update and delete to avoid unrestricted writes.',
  },
  MongoForbidDangerous: {
    name: 'Dangerous commands',
    desc: 'Check high-risk commands such as dropDatabase, eval and mapReduce; unsupported commands remain blocked.',
  },
  MongoForbidWhere: {
    name: 'Server-side script filters',
    desc: 'Check $where filters that execute JavaScript on the server.',
  },
  MongoForbidDropCollection: {
    name: 'Collection deletion and rename approval',
    desc: 'Dropping or renaming a collection requires DBA approval and review of source, target and recovery.',
  },
  MongoForbidSystemCollection: {
    name: 'System collection protection',
    desc: 'Check structural and document changes to protected system.* collections.',
  },
  MongoForbidAdminCommand: {
    name: 'Account and privilege approval',
    desc: 'Account and privilege changes require DBA approval; unsupported commands remain unavailable.',
  },
  MongoForbidImmutableId: {
    name: 'Document ID protection',
    desc: 'Check updates for changes to the immutable _id field.',
  },
  MongoForbidUpsert: {
    name: 'Upsert writes',
    desc: 'Check upsert writes that may insert a document when no match is found.',
  },
  MongoForbidMultiWrite: {
    name: 'Multi-document writes',
    desc: 'Check whether one update or delete clause can affect multiple documents.',
  },
  MongoForbidCappedConvert: {
    name: 'Capped collection conversion',
    desc: 'Review convertToCapped for collection rebuilds, retention and irreversible effects.',
  },
  MongoForbidCollMod: {
    name: 'Collection option changes',
    desc: 'Check collMod changes to validation, TTL and index options.',
  },
  MongoIndexKeyLimit: {
    name: 'Index key limit',
    desc: 'Maximum keys in one index; 0 skips this check.',
  },
  MongoIndexNameSpec: {
    name: 'Index naming pattern',
    desc: 'Required index name pattern, such as ^idx_; empty to skip.',
  },
  MongoCollectionPrefix: {
    name: 'Collection name prefix',
    desc: 'Required collection name prefix; empty to skip.',
  },
  MongoMaxCollectionNameLen: {
    name: 'Collection name length',
    desc: 'Maximum collection name length; 0 skips this check.',
  },
  MongoRegexUnanchored: {
    name: 'Regex prefix anchoring',
    desc: 'Check unanchored $regex filters; scan cost and index use depend on the actual plan.',
  },
  MongoNegationOperator: {
    name: 'Negation operators',
    desc: 'Check negation filters such as $ne, $nin, $not and $nor for selectivity and scan cost.',
  },
  MongoOrClause: {
    name: 'OR conditions',
    desc: 'Review each $or branch for index access and full collection scan risk.',
  },
  MongoLargeInList: {
    name: 'IN list length',
    desc: 'Maximum items in an $in list; 0 skips this check.',
  },
  MongoQueryForbidNoFilter: {
    name: 'Query filter',
    desc: 'Check find filters and require a non-empty initial $match for aggregate.',
  },
  MongoQueryForbidLookup: {
    name: 'Lookup stages',
    desc: 'Check read costs of $lookup and $graphLookup stages.',
  },
  MongoQueryForbidNoLimit: {
    name: 'Sorted query limit',
    desc: 'Require a positive limit for sorted find queries; a result limit does not bound scan work.',
  },
  MongoRequireWritable: {
    name: 'Writable node',
    desc: 'Require a writable node from hello; unavailable evidence stays UNKNOWN.',
  },
  MongoRequireCollection: {
    name: 'Existing collection',
    desc: 'Require the target collection to exist; permission failures stay UNKNOWN.',
  },
  MongoRequireValidator: {
    name: 'Collection validator',
    desc: 'Require a strict/error validator in projected final metadata.',
  },
  MongoForbidCappedCollection: {
    name: 'Capped collection',
    desc: 'Forbid writes to or changes into capped collections.',
  },
  MongoIndexCountLimit: {
    name: 'Final index count',
    desc: 'Limit the projected final index count; zero disables the rule.',
  },
  MongoForbidCollectionScan: {
    name: 'Collection scan',
    desc: 'Detect COLLSCAN in real winning queryPlanner plans; unknown plans follow the configured level.',
  },
  MongoForbidBlockingSort: {
    name: 'Blocking sort',
    desc: 'Detect blocking SORT in real winning plans, excluding rejected candidates.',
  },
  MongoMaxAffectRows: {
    name: 'Affected document limit',
    desc: 'Maximum matched documents per change; 0 sets no threshold.',
  },
  RedisCommandSyntax: {
    name: 'Command syntax',
    desc: 'Check command names, subcommands, arity and options; unparseable commands remain subject to execution capability checks.',
  },
  RedisUnknownCommand: {
    name: 'Unsupported commands',
    desc: 'Review commands with unknown semantics, including module and extension commands; execution still requires supported command semantics.',
  },
  RedisKeyExtraction: {
    name: 'Key extraction',
    desc: 'Verify all source and destination keys to cover the full authorization scope.',
  },
  RedisKeyPrefix: {
    name: 'Authorized key prefixes',
    desc: 'Keys must stay within the allowed prefix; source and target keys are both checked; empty = off',
  },
  RedisMaxKeyLen: {
    name: 'Key name length',
    desc: 'Max key name length in bytes, 0 = unlimited',
  },
  RedisForbiddenKeyPattern: {
    name: 'Restricted key access',
    desc: 'Forbid protected keys (system keys, core locks, internal state); multiple patterns separated by commas',
  },
  RedisSensitiveKeyAccess: {
    name: 'Sensitive key access',
    desc: 'Warn when accessing sensitive keys (credentials, tokens, personal data); patterns configured by business',
  },
  RedisDbScope: {
    name: 'Authorized databases',
    desc: 'Commands may only touch the allowed DB range (e.g. 0-15); block outside it',
  },
  RedisForbidConnectionControl: {
    name: 'Connection state commands',
    desc: 'Forbid AUTH / HELLO and other connection-state commands; the entry point manages connections',
  },
  RedisForbidDangerous: {
    name: 'Destructive instance approval',
    desc: 'FLUSHALL / FLUSHDB / SHUTDOWN / SWAPDB require DBA approval; the current executor does not support these commands and still rejects them',
  },
  RedisForbidAdmin: {
    name: 'Instance administration approval',
    desc: 'CONFIG / CLIENT state-changing subcommands require DBA approval; unsupported forms remain rejected and read-only forms follow normal rules',
  },
  RedisForbidDebug: {
    name: 'Debug commands',
    desc: 'Forbid DEBUG',
  },
  RedisForbidMonitor: {
    name: 'Command monitoring',
    desc: 'Forbid MONITOR (performance impact and data exposure)',
  },
  RedisForbidAclChange: {
    name: 'ACL change approval',
    desc: 'ACL SETUSER / DELUSER / LOAD require DBA approval; the current executor still rejects these unsupported commands',
  },
  RedisForbidModuleChange: {
    name: 'Module change approval',
    desc: 'MODULE LOAD / LOADEX / UNLOAD require DBA approval; the current executor still rejects these unsupported commands',
  },
  RedisForbidReplica: {
    name: 'Replication change approval',
    desc: 'REPLICAOF / SLAVEOF require DBA approval; the current executor still rejects these unsupported commands',
  },
  RedisForbidClusterChange: {
    name: 'Cluster topology approval',
    desc: 'CLUSTER topology or slot changes require DBA approval; unsupported forms remain rejected and read-only forms follow normal rules',
  },
  RedisForbidPersistence: {
    name: 'Persistence management',
    desc: 'Forbid SAVE / BGSAVE / BGREWRITEAOF from the business entry point',
  },
  RedisForbidMigration: {
    name: 'Migration and restore approval',
    desc: 'MIGRATE / RESTORE require DBA approval; the current executor still rejects these unsupported commands',
  },
  RedisForbidMove: {
    name: 'Cross-database moves',
    desc: 'Forbid MOVE; SELECT is checked by the DB scope rule',
  },
  RedisForbidKeysCommand: {
    name: 'KEYS scans',
    desc: 'Forbid KEYS, use a bounded SCAN instead',
  },
  RedisForbidRandomKey: {
    name: 'Random key reads',
    desc: 'Forbid RANDOMKEY (result is outside the authorized key range)',
  },
  RedisScanMatchRequired: {
    name: 'Scan match scope',
    desc: 'SCAN must carry an allowed MATCH range; block when it cannot be confirmed',
  },
  RedisMaxScanCount: {
    name: 'Scan COUNT threshold',
    desc: 'Max COUNT for SCAN / HSCAN / SSCAN / ZSCAN, 0 = no check',
  },
  RedisFullCollectionRead: {
    name: 'Full collection reads',
    desc: 'Warn on HGETALL / SMEMBERS / full LRANGE / ZRANGE when collection size is unknown or large',
  },
  RedisMaxReadElements: {
    name: 'Read element limit',
    desc: 'Max elements per range or random read, 0 = unlimited',
  },
  RedisMaxReadKeys: {
    name: 'Read key limit',
    desc: 'Max keys per batch read command such as MGET, 0 = unlimited',
  },
  RedisExpensiveRead: {
    name: 'Expensive reads',
    desc: 'Warn on SORT and set intersections/unions when input size is unknown or over budget',
  },
  RedisMaxValueSize: {
    name: 'Value size limit',
    desc: 'Maximum bytes in a newly written value; 0 skips this check.',
  },
  RedisMaxCommandPayload: {
    name: 'Command payload limit',
    desc: 'Maximum bytes across all arguments in one command; 0 skips this check.',
  },
  RedisMaxWriteKeys: {
    name: 'Write key limit',
    desc: 'Maximum keys written by one command; 0 skips this check.',
  },
  RedisMaxWriteElements: {
    name: 'Write element limit',
    desc: 'Maximum fields, members or elements changed by one command; 0 skips this check.',
  },
  RedisNonIdempotentWrite: {
    name: 'Non-idempotent writes',
    desc: 'Warn on non-idempotent writes such as INCR / DECR / list pop',
  },
  RedisLargeOffsetWrite: {
    name: 'Offset write size limit',
    desc: 'Max projected object size for offset writes (SETRANGE / SETBIT), 0 = unlimited',
  },
  RedisForbidRename: {
    name: 'Key rename approval',
    desc: 'RENAME / RENAMENX require DBA approval and source/target key permission checks',
  },
  RedisCopyOverwrite: {
    name: 'Copy overwrite approval',
    desc: 'COPY with REPLACE requires DBA approval and source, target and DB permission checks',
  },
  RedisStoreOperation: {
    name: 'Stored computation results',
    desc: 'Check input size, target overwrite and key permissions for store operations',
  },
  RedisRequireTtl: {
    name: 'New key expiry',
    desc: 'Cache keys must carry a TTL; registered permanent keys may be exempted',
  },
  RedisTtlLossOnOverwrite: {
    name: 'TTL loss on overwrite',
    desc: 'Warn when an overwrite may drop the existing TTL without KEEPTTL or a new expiry',
  },
  RedisForbidPersist: {
    name: 'Expiry removal',
    desc: 'Forbid PERSIST; permanent business keys may be exempted',
  },
  RedisMinTtl: {
    name: 'Minimum TTL',
    desc: 'Minimum TTL in seconds; 0 skips this check.',
  },
  RedisMaxTtl: {
    name: 'Maximum TTL',
    desc: 'Maximum TTL in seconds; 0 skips this check.',
  },
  RedisImmediateExpire: {
    name: 'Immediate expiry',
    desc: 'Warn when the expiry is immediate or already past (the key is deleted)',
  },
  RedisDeleteKey: {
    name: 'Key deletion',
    desc: 'Warn on DEL / UNLINK data deletion',
  },
  RedisMaxDeleteKeys: {
    name: 'Delete key limit',
    desc: 'Maximum keys deleted by one command; 0 skips this check.',
  },
  RedisProtectedKeyDelete: {
    name: 'Protected key deletion',
    desc: 'Forbid deleting protected keys (locks, idempotency keys, core state); comma separated patterns',
  },
  RedisLargeRangeDelete: {
    name: 'Range deletion',
    desc: 'Warn on range deletes, list trims and stream trims when the affected count is unknown',
  },
  RedisForbidScript: {
    name: 'Script execution approval',
    desc: 'Script or function execution requires DBA approval; EVAL / EVALSHA / FCALL and other unsupported commands remain rejected',
  },
  RedisForbidScriptManagement: {
    name: 'Script management approval',
    desc: 'SCRIPT / FUNCTION state changes require DBA approval; unsupported forms remain rejected and read-only forms follow normal rules',
  },
  RedisForbidWatch: {
    name: 'WATCH sessions',
    desc: 'Forbid WATCH / UNWATCH unless full session semantics are supported',
  },
  RedisForbidBlockingCommand: {
    name: 'Blocking commands',
    desc: 'Forbid blocking commands (list / stream waits); configure dedicated scenarios separately',
  },
  RedisForbidSubscription: {
    name: 'Subscriptions',
    desc: 'Forbid SUBSCRIBE / PSUBSCRIBE / SSUBSCRIBE and other long-lived subscriptions',
  },
  RedisStreamStateChange: {
    name: 'Stream consumer state changes',
    desc: 'Warn on consumer-group changes, acknowledgements and claims',
  },
  RedisTransactionIntegrity:
    'Block MULTI/EXEC: single-command entry cannot guarantee every command in the transaction is reviewed',
  RedisClusterDbZero:
    'Native Cluster only supports db0; block other logical DBs',
  RedisClusterCrossSlot:
    'In Cluster, multi-key commands must hash to the same slot',
  RedisClusterScanScope:
    'In Cluster, SCAN only covers one node and cannot serve as a global scan',
  RedisClusterTransactionSlot:
    'Cluster transactions require all keys in one slot; block when unverifiable',
  RedisClusterScriptSlot:
    'Cluster scripts require all keys in one slot; block when key declaration is missing',
  RedisProxyDbSupport:
    'Proxy mode: block non-db0 logical DBs whose support is unverified',
  RedisProxyCrossShard:
    'Proxy mode: block multi-key commands whose sharding behaviour is unverified',
  RedisProxyScanScope:
    'Proxy mode: block scans when coverage and cursor semantics are unknown',
  RedisProxyCommandSupport:
    'Commands not implemented or restricted on Proxy cluster (e.g. BZPOPMAX/BZPOPMIN unsupported on Redis 4.0 proxy)',
  RedisProxyAtomicity:
    'Source-to-destination commands cannot stay atomic across shards (SMOVE/RENAME/RPOPLPUSH/BITOP/MSETNX need same slot)',
  RedisProxyScriptSupport:
    'Proxy cluster requires scripts to declare keys (numkeys >= 1) and all keys in the same slot',
  RedisProxyTransactionSupport:
    'Proxy cluster only supports single-shard transactions; MULTI/EXEC and WATCH across shards are unreliable',
  RedisReadConsistency:
    'Multi-key reads across shards are not a single point-in-time snapshot; some values may be stale',
  RedisTypeMismatch:
    'Key type does not match what the write command expects; the command will fail with WRONGTYPE',
  RedisOverwriteExisting:
    'Overwriting an existing key discards its previous value',
  RedisLargeValueRead:
    'Reading a key larger than 1 MB holds the query connection for a long time',
  RedisBigKeySyncDelete:
    'Synchronous deletion of a big key blocks the server; prefer UNLINK',
  RedisProductionWrite:
    'Write against a production data source; describe blast radius and rollback',
  RedisCommandCompatibility:
    'Command requires a newer Redis version than this instance provides',
  RedisBatchExpireConcentration:
    'Round-hour TTLs make similar keys expire at the same instant; add jitter',
  RedisDeleteManifestRequired:
    'Bulk deletion (10+ keys) requires a key manifest and confirmed backup',
  RedisMaxTransactionCommands:
    'Max commands per submission (0 = unlimited); split larger submissions',
  RedisScriptTemplateScope:
    'Scripts may only touch explicitly declared keys (no KEYS index overflow) within the allowed prefix',
  DorisRequireDistribution: {
    name: 'Distribution strategy',
    desc: 'Require an explicit DISTRIBUTED BY strategy instead of relying on instance defaults.',
  },
  DorisBucketLimit: {
    name: 'Buckets per table',
    desc: 'Maximum BUCKETS for a new table; 0 skips the check. An enabled limit requires an explicit bucket count.',
  },
  DorisReplicationNum: {
    name: 'Replication count',
    desc: 'Expected replication_num for a new table; 0 skips the check. An enabled check requires an explicit replica count.',
  },
  DorisKeyModel: {
    name: 'Aggregate key model',
    desc: 'Review AGGREGATE KEY aggregate functions against business semantics.',
  },
  ruleCatAll: 'All',
  ruleCatStatement: 'Statement',
  ruleCatTable: 'Table',
  ruleCatColumn: 'Column',
  ruleCatIndex: 'Index',
  ruleCatNaming: 'Naming',
  ruleCatSystem: 'System',
  ruleCatEngine: 'Engine',
  ruleCatExecution: 'Execution limits',
  ruleCatDocumentWrite: 'Document writes',
  ruleCatCollection: 'Collections',
  ruleCatQuery: 'Queries & aggregation',
  ruleCatSecurity: 'Security & administration',
  ruleCatCommand: 'Commands & connections',
  ruleCatKey: 'Keys & scope',
  ruleCatRead: 'Reads & scans',
  ruleCatWrite: 'Writes & size limits',
  ruleCatTTL: 'Expiration & TTL',
  ruleCatDelete: 'Deletion protection',
  ruleCatScript: 'Scripts',
  ruleCatDistribution: 'Distribution & buckets',
  ruleCatReplication: 'Replication',
  ruleCatKeyModel: 'KEY models',
  ruleRefSources: 'Used by sources',
  ruleRefNone: '—',
  ruleManifest: 'Rule manifest',
  ruleSetImport: 'Import rule set',
  ruleSetExport: 'Export rule set',
  ruleSetType: 'Rule set type',
  ruleSetTypeTips:
    'Rule sets use a single contract: general rule sets store AuditRole, MongoDB stores a Definition, isolated by data source type.',
  ruleSetTypeGeneral: 'General rule set',
  ruleSetDialect: 'Dialect',
  ruleSetScope: 'Scope',
  ruleStableIds: 'Stable rule IDs',
  ruleStableId: 'Rule ID',
  ruleAuditRoleField: 'AuditRole field',
  ruleParam: 'Parameter',
  ruleSetFile: 'Rule set file',
  ruleSetSelectFile: 'Select a JSON file',
  ruleSetImportTips:
    'Definitions are validated before import; the three MongoDB DBA baseline rules are always enforced.',
  ruleSetInvalidJson: 'The rule set file is not valid JSON',
  ruleSetImportRequired: 'Enter a name and select a JSON file',
  ruleSetImportDone: 'Rule set imported',
  ruleSetTargetDialect: 'Target data source type',
  ruleSetTargetDialectTips:
    'SQL rule sets cannot distinguish MySQL from PostgreSQL; choose the target data source when importing.',
  DDLEnablePrimaryKey: {
    name: 'Required primary key',
    desc: 'Check whether a new table declares a primary key.',
  },
  PostgresMaxResultRows: {
    name: "Query result row limit",
    desc: "Maximum returned rows per query. Default and starting suggestion: 10000 rows. Integer range: 0–1000000; 0 uses the default. Exceeding the limit cancels the query and returns an error; the smaller global result limit also applies.",
  },
  PostgresMaxResultBytes: {
    name: "Query result byte limit",
    desc: "Sum of each result row encoded as JSON, excluding HTTP framing. Default and starting suggestion: 20971520 bytes (20 MiB). Integer range: 0–1073741824; 0 uses the default. Exceeding it cancels the query and returns an error.",
  },
  PostgresMaxUserConcurrency: {
    name: "Per-user query concurrency",
    desc: "Concurrent PostgreSQL queries per user within one application process. Default and starting suggestion: 2. Integer range: 0–1000; 0 uses the default. New queries are rejected when full; this is not the instance connection limit.",
  },
  PostgresMaxWorkMemKB: {
    name: "work_mem setting",
    desc: "Session work_mem in KiB. Default and starting suggestion: 4096 (4 MiB). Allowed integers: 0 or 64–1048576; 0 uses the default. Multiple operations, hash multipliers and workers can consume more; this is not a per-query total memory cap.",
  },
  PostgresMaxTempFileKB: {
    name: "Temporary file configuration limit",
    desc: "Checks the role temp_file_limit in KiB. Default and starting suggestion: 65536 (64 MiB). Integer range: 0–2147483647; 0 uses the default. An administrator must set a finite role limit no larger than this value; the application does not elevate privileges to set it.",
  },
  PostgresMaxParallelWorkers: {
    name: "Parallel workers per Gather",
    desc: "Sets session max_parallel_workers_per_gather. Default and starting suggestion: 0; consider 1–2 after measuring capacity. Integer range: 0–64. Zero disables Gather parallelism for this session, not cluster-wide processes.",
  },
  PostgresMaxTransactionMS: {
    name: "Total task duration",
    desc: "Application query/change deadline in ms. At 0, queries default to 30000 ms and changes to 60000 ms; start with those defaults. Integer range: 0–600000. Expiry cancels work and rolls back an uncommitted transaction, without promising reversal of committed or external effects.",
  },
  PostgresMaxSnapshotAgeMS: {
    name: "Transaction age threshold",
    desc: "Transaction age threshold in ms. Default and starting suggestion: 60000. Integer range: 0–600000; 0 uses the default. Preview checks long transactions/snapshot holders; runtime uses the task xact_start. Runtime cancellation requires the transaction-age rule to be enabled at error level; individual snapshot creation time is not measured.",
  },
  PostgresMaxReplicationLagBytes: {
    name: "Replication backlog threshold",
    desc: "WAL position gap in bytes, not delay seconds. Default: 0, disabling this threshold. Observe first; 67108864 bytes (64 MiB) is a trial starting point after calibration. Integer range: 0–9007199254740991. Missing metrics also produce a finding when configured.",
  },
  PostgresMaxActiveSessions: {
    name: "Instance active session threshold",
    desc: "Active session threshold for instance health checks. Default and starting suggestion: 20; adjust to capacity. Integer range: 0–9007199254740991; 0 uses the default. Sampled in preview and runtime; runtime cancellation requires the health rule to be enabled at error level. This is not a connection pool size and does not terminate other sessions.",
  },
  PostgresMaxRelationBytes: {
    name: "Large relation size threshold",
    desc: "Defines a large relation for blocking index checks using pg_total_relation_size, in bytes. Default: 0, disabling this threshold. A trial starting value after observation is 1073741824 (1 GiB). Integer range: 0–9007199254740991; the corresponding rule determines the action.",
  },
  PostgresMaxIntermediateBytes: {
    name: "Estimated intermediate result threshold",
    desc: "Estimated plan rows multiplied by width for intermediate results, in bytes. Default: 0, disabling this threshold. Observe first; 67108864 (64 MiB) is a trial starting value. Integer range: 0–9007199254740991; this is not measured memory or a temporary-file cap.",
  },
  PostgresMaxJoinExpansion: {
    name: "Join expansion ratio",
    desc: "Estimated join output divided by the largest input estimate. Default: 0, disabling this threshold. Observe first; a ratio of 10 is a trial starting point. Integer range: 0–9007199254740991. The join expansion rule determines the action.",
  },
  PostgresMaxStatisticsAgeHours: {
    name: "Statistics freshness threshold",
    desc: "Hours since the latest ANALYZE or auto-ANALYZE. Default and starting suggestion: 24. Integer range: 0–9007199254740991; 0 uses the default. Stale or missing evidence is handled by the statistics rule; ANALYZE is not started automatically.",
  },
  PostgresProtectedObjects: {
    name: "Protected table list",
    desc: "Default: empty. Register tables requiring extra write review. Use schema.table, separated by commas or newlines, e.g. app.orders. Exact names only, without wildcards. The protected-object write rule determines the action.",
  },
  PostgresSensitiveColumns: {
    name: "Sensitive column list",
    desc: "Default: empty. Use exact schema.table.column names separated by commas or newlines, e.g. app.users.phone; wildcards are unsupported. The sensitive-data rule determines the action, in addition to platform permissions and masking.",
  },
  PostgresGovernanceJSON: {
    name: "Object details and verification",
    desc: "Default: empty object. Map schema.table to string fields owner, purpose, classification, retention, recovery_reference and verification_sql as needed. Verification must be a supported read-only query returning exactly one row and one true value.",
  },
  PostgresCapabilityJSON: {
    name: "Instance capability verification record",
    desc: "Default: absent. Populate the JSON after actual instance/role/resource validation. Fields: version, system_id, role, settings_hash, valid_until (RFC3339), product, and boolean cancellation/temp_limit/monitoring. The audit evidence rule checks this record when enabled. Missing, expired or mismatched records follow its configured level; only error blocks execution.",
  },
  PostgresStatementTimeoutMS: {
    name: "Statement timeout",
    desc: "Sets PostgreSQL statement_timeout per statement in ms. Default and starting suggestion: 30000. Integer range: 0–600000; 0 uses the default. The server cancels timed-out statements and the change executor rolls back uncommitted work.",
  },
  PostgresLockTimeoutMS: {
    name: "Lock acquisition timeout",
    desc: "Sets PostgreSQL lock_timeout for each lock acquisition, in ms. Default and starting suggestion: 2000. Integer range: 0–600000; 0 uses the default. Normally keep below statement_timeout. It does not limit lock holding time or terminate blockers.",
  },
  PostgresIdleTransactionTimeoutMS: {
    name: "Idle-in-transaction timeout",
    desc: "Sets idle_in_transaction_session_timeout in ms. Default and starting suggestion: 30000. Integer range: 0–600000; 0 uses the default. PostgreSQL disconnects sessions idle inside a transaction and cleans up uncommitted work; this is not a running statement timeout.",
  },
  PostgresMaxAffectRows: {
    name: "Total affected row limit",
    desc: "Sum of actual affected rows reported by DML commands in the order, checked before commit. Default and starting suggestion: 1000 rows. Integer range: 0–9007199254740991; 0 uses the default. Exceeding it rolls back uncommitted work; trigger/cascade/external effects are not all counted.",
  },
  PostgresMaxPlanRows: {
    name: "Estimated plan node row threshold",
    desc: "Largest individual node output estimate, without summing parent and child nodes. Default: 0, disabling this threshold. Observe first; 100000 rows is a trial example. Integer range: 0–9007199254740991. The upstream-cost rule determines the action; this is not total scanned or affected rows.",
  },
  PostgresMaxPlanCost: {
    name: "Planner cost threshold",
    desc: "Checks root and access-node Total Cost in PostgreSQL planner cost units, not ms. Default: 0, disabling this threshold. Suggested setup: collect normal SQL costs and calibrate a local threshold; there is no universal cross-instance value. Integer range: 0–9007199254740991; the scan-cost rule determines the action.",
  },
  PostgresMaxOffset: {
    name: "OFFSET threshold",
    desc: "Explicit OFFSET in rows. Default: 0, disabling this threshold. Trial suggestion: 10000 rows, adjusted to the paging model. Integer range: 0–9007199254740991. The pagination rule determines the action; SQL is not rewritten automatically.",
  },
  PostgresRequireConcurrentIndex: {
    name: "Require concurrent index creation",
    desc: "Default: off. Suggested on for live business tables, off for confirmed new empty tables or maintenance windows. When enabled, the blocking-index rule checks CREATE INDEX CONCURRENTLY at its configured severity. Concurrent creation must be submitted separately. Boolean on/off.",
  },
  ruleExecutionLimit: 'Execution limit (block)',
  ruleExecutionSetting: 'Execution setting',
};
