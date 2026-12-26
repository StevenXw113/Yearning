export default {
  ruleShowSources: 'View sources',
  ruleType: 'Rule type',
  rulePolicy: 'Rule set',
  rulePolicyName: 'Rule set name',
  ruleVersion: 'Version {version}',
  ruleMoreSources: '{count} more',
  ruleLessSources: 'Show less',
  ruleAllCategories: 'All categories',
  ruleAllStates: 'All statuses',
  ruleOn: 'Enabled',
  ruleOff: 'Disabled',
  ruleChanged: 'Modified',
  ruleMatches: 'Showing {count} of {total}',
  ruleEnabledCount: '{count} enabled',
  ruleClearFilters: 'Clear filters',
  ruleNoMatches: 'No matching rules',
  ruleReview: 'Review ({count})',
  ruleBefore: 'Before',
  ruleAfter: 'After',
  ruleUndo: 'Undo',
  ruleSaved: 'Rule set saved',
  ruleLocate: 'Show rule',
  ruleImpact: 'Saving affects {count} data sources',
  ruleDiscardTitle: 'Discard unsaved changes?',
  ruleDiscardBody: 'You will lose the changes made to this rule set.',
  ruleDiscard: 'Discard changes',
  ruleKeepEditing: 'Keep editing',
  rulePending: 'Wait for the current operation to finish.',
  ruleFinishFirst: 'Save or undo your changes first.',
  ruleDescription: 'Description',
  ruleTextSearch: 'Search names, patterns or descriptions',
  ruleTextEmpty: 'No text rules yet',
  ruleLoadFailed: 'Could not load rules. Try again.',
  PostgresSyntaxValidation: { name: 'SQL syntax and boundaries', desc: 'Check that the entire statement parses and every executable fragment is recognized.' },
  PostgresObjectResolution: { name: 'Object resolution', desc: 'Check that search_path, overloads and dependencies identify the intended objects.' },
  PostgresObjectPermission: { name: 'Object privileges', desc: 'Check access to databases, schemas, tables, columns, functions and sequences.' },
  PostgresSensitiveDataAccess: { name: 'Sensitive data access', desc: 'Check for unauthorized reads or disclosure of sensitive data.' },
  PostgresExternalAccess: { name: 'External access', desc: 'Check authorization for server files, COPY PROGRAM and network or operating system access.' },
  PostgresExtensionAuthorization: { name: 'Extension privileges', desc: 'Check approval for foreign data wrappers, dblink, extensions, procedures and user-defined functions.' },
  PostgresSecurityPolicyChange: { name: 'Security policy changes', desc: 'Review SECURITY DEFINER, ownership, row security and privilege changes.' },
  PostgresSessionParameterChange: { name: 'Session parameters', desc: 'Review role changes, session authorization and protected configuration parameters.' },
  PostgresAdministrativeCommand: { name: 'Administrative operations', desc: 'Check ordinary requests for changes to roles, system settings, replication slots or subscriptions.' },
  PostgresDynamicStatement: { name: 'Dynamic SQL', desc: 'Identify DO, CALL, dynamic statements and procedure bodies that cannot be reviewed.' },
  PostgresReadOnlySemantics: { name: 'Read-only queries', desc: 'Identify writes, SELECT INTO, row locks or mutating functions hidden inside a SELECT.' },
  PostgresApprovalIntegrity: { name: 'Approval integrity', desc: 'Check for changes to SQL, arguments, targets, roles or context after approval.' },
  PostgresCredentialExposure: { name: 'Credential exposure', desc: 'Detect plaintext credentials, unauthorized export destinations and sensitive log output.' },
  PostgresAuditEvidence: { name: 'Audit evidence', desc: 'Flag timeouts, missing evidence and metadata hidden by insufficient permissions.' },
  PostgresDestructiveDDL: { name: 'Destructive schema changes', desc: 'Review DROP DATABASE, DROP SCHEMA, DROP TABLE and TRUNCATE.' },
  PostgresCascadeDDL: { name: 'Cascading changes', desc: 'Review dependent objects affected by DROP or TRUNCATE with CASCADE.' },
  PostgresTableRewrite: { name: 'Table rewrite risk', desc: 'Check large table rewrites and prolonged exclusive locks against the budget.' },
  PostgresDDLLockBudget: { name: 'DDL lock budget', desc: 'Check for a controlled lock_timeout and a lock budget for schema changes.' },
  PostgresBlockingIndex: { name: 'Blocking index creation', desc: 'Check whether CREATE INDEX will block writes on a large active table.' },
  PostgresConcurrentIndexTransaction: { name: 'Transaction restrictions', desc: 'Identify concurrent index operations inside unsupported transaction blocks.' },
  PostgresConcurrentIndexConflict: { name: 'Concurrent index conflicts', desc: 'Check concurrent index builds for conflicts with long transactions and other tasks.' },
  PostgresIndexValidity: { name: 'Index validity', desc: 'Check for invalid indexes left by failed or canceled concurrent builds.' },
  PostgresPartitionConcurrentIndex: { name: 'Partitioned index builds', desc: 'Identify unsupported concurrent index creation on a partitioned parent table.' },
  PostgresConstraintScan: { name: 'Constraint scans', desc: 'Review large scans triggered by foreign keys, CHECK or NOT NULL constraints.' },
  PostgresConstraintValidation: { name: 'Constraint validation', desc: 'Check that constraints added with NOT VALID have a follow-up validation plan.' },
  PostgresUniqueConstraint: { name: 'Uniqueness constraints', desc: 'Review new or changed primary keys, unique constraints and exclusion constraints.' },
  PostgresColumnDataLoss: { name: 'Column data loss', desc: 'Check dropped columns, narrower types, reduced precision or length and collation changes.' },
  PostgresDefaultValueChange: { name: 'Changed defaults', desc: 'Changing a default does not update existing rows. Review any required backfill.' },
  PostgresAddedColumnRewrite: { name: 'Adding columns', desc: 'Check whether a default on a new column will rewrite a large table.' },
  PostgresPartitionChange: { name: 'Partition changes', desc: 'Review ATTACH, DETACH, DROP and changes involving the default partition.' },
  PostgresIndexChange: { name: 'Index changes', desc: 'Review removed or duplicate indexes, wide INCLUDE columns and changed index expressions.' },
  PostgresIntegrityProtection: { name: 'Integrity safeguards', desc: 'Review disabled triggers, constraints, row security and changes to replication behavior.' },
  PostgresStorageChange: { name: 'Storage changes', desc: 'Review persistence, UNLOGGED tables, tablespaces and storage parameters.' },
  PostgresDDLReadCost: { name: 'Read cost of schema changes', desc: 'Check expensive reads during table creation and materialized view creation or refresh.' },
  PostgresMaintenanceOperation: { name: 'Maintenance operations', desc: 'Review the impact of VACUUM FULL, CLUSTER, REINDEX and repacking.' },
  PostgresObjectGovernance: { name: 'Object documentation', desc: 'Check that owner, purpose, classification and retention policy are recorded.' },
  PostgresWritePredicate: { name: 'Write scope', desc: 'Check for UPDATE or DELETE without an effective filter or with an always-true predicate.' },
  PostgresProtectedObjectWrite: { name: 'Protected data writes', desc: 'Check changes to protected tables or sensitive business columns.' },
  PostgresWriteEstimate: { name: 'Estimated write volume', desc: 'Check for writes that exceed the budget or have an unknown scope.' },
  PostgresUpdateSourceUniqueness: { name: 'Update source uniqueness', desc: 'Check whether multiple source rows can match one target in UPDATE FROM.' },
  PostgresConflictWrite: { name: 'Conflict handling', desc: 'Review conflict keys, branches and overwrite behavior in ON CONFLICT and MERGE.' },
  PostgresInsertColumnList: { name: 'Insert column mapping', desc: 'Check INSERT for missing target columns and incorrect column mappings.' },
  PostgresKeyColumnChange: { name: 'Key column changes', desc: 'Review modifications to primary, partition and referenced keys, identity columns and sequences.' },
  PostgresWriteSideEffect: { name: 'Write side effects', desc: 'Account for the additional impact of triggers, rules and cascading foreign keys.' },
  PostgresBatchWritePressure: { name: 'Batch write pressure', desc: 'Estimate WAL volume, dead tuples and replication impact of bulk updates and deletes.' },
  PostgresWriteTransactionBudget: { name: 'Write transaction budget', desc: 'Check transaction duration, locked rows and time per batch.' },
  PostgresRedundantUpdate: { name: 'Redundant updates', desc: 'Identify UPDATE operations that rewrite unchanged values.' },
  PostgresReturningOutput: { name: 'Returned data', desc: 'Check whether RETURNING exposes sensitive data or produces oversized results.' },
  PostgresImportQuality: { name: 'Import quality', desc: 'Check error handling and skipped rows in COPY FROM and bulk inserts.' },
  PostgresSkipLockedSemantics: { name: 'Skipped locks', desc: 'Check whether SKIP LOCKED or NOWAIT could leave rows unprocessed.' },
  PostgresBatchRecovery: { name: 'Batch recovery', desc: 'Check for stable selection keys and restart checkpoints.' },
  PostgresPersistentCTID: { name: 'Physical row identifiers', desc: 'Do not use ctid as a durable checkpoint across transactions.' },
  PostgresSequenceSideEffect: { name: 'Sequence side effects', desc: 'Review sequence changes and nextval or setval calls against retry and recovery plans.' },
  PostgresRepeatedRowWrite: { name: 'Repeated row changes', desc: 'Check whether multiple modifying CTEs or steps affect the same row.' },
  PostgresUnknownWriteRetry: { name: 'Retries after uncertain writes', desc: 'Avoid automatic retries when the outcome of a previous write is unknown.' },
  PostgresPreCommitValidation: { name: 'Pre-commit validation', desc: 'Compare actual affected rows and business checks with the approved scope.' },
  PostgresScanCost: { name: 'Scan cost', desc: 'Review plans with low selectivity or heavy scans on large tables.' },
  PostgresIndexPredicate: { name: 'Index matching', desc: 'Check whether filters and join conditions can use available indexes.' },
  PostgresJoinExpansion: { name: 'Join expansion', desc: 'Identify large Cartesian products and unexpectedly large join results.' },
  PostgresRepeatedPlanWork: { name: 'Repeated plan work', desc: 'Review expensive repeated operations in nested loops and correlated subplans.' },
  PostgresIntermediateResult: { name: 'Intermediate results', desc: 'Check the size of intermediate data for sorts, hashes, aggregates and window functions.' },
  PostgresPartitionPruning: { name: 'Partition pruning', desc: 'Check whether insufficient pruning leaves a large volume of data to scan.' },
  PostgresPagination: { name: 'Pagination and result size', desc: 'Review large OFFSET values, wide or TOASTed columns and oversized results.' },
  PostgresSelectStar: { name: 'Wildcard projection', desc: 'Check SELECT * in result columns. COUNT(*) does not return all columns.' },
  PostgresRowLockQuery: { name: 'Row locking', desc: 'Check SELECT FOR UPDATE, FOR SHARE and similar locking queries.' },
  PostgresRecursiveExpansion: { name: 'Recursive expansion', desc: 'Check for excessive output from recursive CTEs, set-returning functions and array or JSON expansion.' },
  PostgresParameterPlan: { name: 'Parameter-sensitive plans', desc: 'Review custom and generic plans, parameter skew and partial index applicability.' },
  PostgresStatisticsFreshness: { name: 'Statistics quality', desc: 'Check for stale or missing statistics and unreliable estimates for correlated columns.' },
  PostgresRemoteRead: { name: 'Remote reads', desc: 'Review remote load from foreign scans and external functions.' },
  PostgresOptimizationBarrier: { name: 'Optimization barriers', desc: 'Identify materialized CTEs, functions and other barriers to optimization.' },
  PostgresQueryResourceBudget: { name: 'Query resource budget', desc: 'Estimate combined resource demand from parallel workers, work_mem and concurrency.' },
  PostgresQueryRuntimeLimit: { name: 'Query runtime limits', desc: 'Check time, output, temporary file and instance health limits.' },
  PostgresQueryTargetHealth: { name: 'Query target health', desc: 'Check whether heavy primary reads or long replica snapshots affect workloads.' },
  PostgresUpstreamCost: { name: 'Upstream computation', desc: 'Look for expensive sorts, aggregates and scans even when the result is small.' },
  PostgresSessionTimeout: { name: 'Session timeouts', desc: 'Check statement, lock wait and idle transaction timeouts.' },
  PostgresTransactionBoundary: { name: 'Transaction boundaries', desc: 'Check explicit transactions against the execution policy.' },
  PostgresTransactionAge: { name: 'Transaction age', desc: 'Identify long transactions, old snapshots and sessions idle in a transaction.' },
  PostgresLockWait: { name: 'Lock contention', desc: 'Check blocked target locks and the impact of lock queues.' },
  PostgresTransactionFailure: { name: 'Transaction failures', desc: 'Review handling of deadlocks, serialization failures and uniqueness conflicts.' },
  PostgresInstanceHealth: { name: 'Instance health', desc: 'Check CPU, I/O, temporary space, WAL, archiving and replication health.' },
  PostgresCancellationCleanup: { name: 'Cancellation cleanup', desc: 'Check for locks and failed transactions left after statement cancellation.' },
  PostgresCommitOutcome: { name: 'Commit outcome', desc: 'Verify the outcome of COMMIT after a connection loss or uncertain response.' },
  PostgresDuplicateExecution: { name: 'Duplicate execution', desc: 'Check for repeated submissions and duplicate queue deliveries under one approval.' },
  PostgresSessionIsolation: { name: 'Session isolation', desc: 'Check for inherited roles, search_path, settings and temporary objects on reused connections.' },
  HBaseAllowDropTable: { name: 'Drop table', desc: 'Admin only. Requires target confirmation and allowlists.' },
  HBaseAllowTruncateTable: { name: 'Truncate table (preserve splits)', desc: 'Admin only. Requires target confirmation and allowlists.' },
  HBaseAllowDropFamily: { name: 'Drop column family', desc: 'Admin only. Requires target confirmation and allowlists.' },
  HBaseAllowModifyFamily: { name: 'Update max versions and TTL', desc: 'Admin only. Requires target confirmation and allowlists.' },
  HBaseAllowCreateNamespace: { name: 'Create namespace', desc: 'Admin only. Requires target confirmation and allowlists.' },
  HBaseAllowModifyNamespace: { name: 'Edit namespace description', desc: 'Admin only. Requires target confirmation and allowlists.' },
  HBaseAllowDropNamespace: { name: 'Drop empty namespace', desc: 'Admin only. Requires target confirmation and allowlists.' },
  HBaseAllowGrant: { name: 'Grant table READ / WRITE', desc: 'Admin only. Requires target confirmation and allowlists.' },
  HBaseAllowRevoke: { name: 'Revoke table READ / WRITE', desc: 'Admin only. Requires target confirmation and allowlists.' },
  HBaseAllowSetBalancer: { name: 'Switch cluster balancer', desc: 'Admin only. Requires target confirmation and allowlists.' },
  HBaseAllowSetNormalizer: { name: 'Switch region normalizer', desc: 'Admin only. Requires target confirmation and allowlists.' },
  HBaseAllowedPrincipals: { name: 'Allowed ACL users', desc: 'Case-sensitive comma-separated names. No spaces or wildcards.' },
  HBaseAllowedNamespaces: { name: 'Allowed namespaces', desc: 'Case-sensitive comma-separated names. No spaces or wildcards.' },
  HBaseAllowedClusters: { name: 'Allowed cluster IDs', desc: 'Case-sensitive comma-separated names. No spaces or wildcards.' },
  HBaseAllowPut: { name: 'Allow cell put', desc: 'Dedicated change source only. Table and family allowlists are required.' },
  HBaseAllowDeleteVersion: { name: 'Allow single-version delete', desc: 'Dedicated change source only. Table and family allowlists are required.' },
  HBaseAllowCreateTable: { name: 'Allow table creation', desc: 'Dedicated change source only. Table and family allowlists are required.' },
  HBaseAllowAddFamily: { name: 'Allow adding a family', desc: 'Dedicated change source only. Table and family allowlists are required.' },
  HBaseForbidScan: { name: 'Block scans', desc: 'Flag scans without affecting single-row Get operations.' },
  HBaseRequireLimit: { name: 'Require a scan limit', desc: 'Flag scans without an explicit limit.' },
  HBaseMaxScanRows: { name: 'Maximum requested scan rows', desc: 'Omitting limit requests 100 rows. Disabling this rule keeps the hard cap of 100.' },
  HBaseMinPrefixBytes: { name: 'Minimum prefix bytes', desc: 'A positive value flags start/stop scans and prefixes shorter than this many decoded bytes.' },
  HBaseMaxColumns: { name: 'Maximum projected columns', desc: 'Applies to Get and Scan. Disabling this rule keeps the hard cap of 16.' },
  HBaseAllowedTables: { name: 'Allowed tables', desc: 'Exact, case-sensitive names without namespaces, separated by commas. No spaces or wildcards. Required for changes; optional for queries.' },
  HBaseAllowedFamilies: { name: 'Allowed families', desc: 'Every projected family must match. Comma-separated names without spaces. Required for changes; optional for queries.' },
  HBaseForceMask: { name: 'Force result masking', desc: 'Mask row keys, qualifiers and values. Turning this off never disables source masking.' },
  HBaseMaxScanCells: { name: 'Maximum requested scan cells', desc: 'Requested rows × projected columns. A missing limit counts as 100 rows, regardless of the actual result size.' },
  HBaseMaxPutValueBytes: { name: 'Maximum put value size', desc: 'Limits the decoded size of a single value. Does not authorize puts.' },
  HBaseMaxFamilyVersions: { name: 'Maximum family versions', desc: 'Limits max_versions for table creation and family additions or changes. Does not grant permission.' },
  HBaseMaxFamilyTTLSeconds: { name: 'Maximum family TTL', desc: 'Limits TTL in seconds for table creation and family additions or changes. Does not grant permission.' },
  ruleSettingInvalid: '{name} must be an integer from {min} to {max}.',
  ruleNoRollback: 'Unavailable',
  manifestDefaultPermission:
    'System defaults cannot grant permissions. Explicitly authorize dangerous operations in a custom rule set and bind it to the change data source.',
  ruleTypeDefault: 'System default for this data source type',
  selectCustomPolicy: 'Select a custom rule set',
  manifestMode: 'All operations',
  manifestBaseline: 'Safety baseline',
  manifestModes: {
    query: 'Query',
    read: 'Read',
    write: 'Write',
    dml: 'Data writes',
    ddl: 'Schema changes',
    admin: 'Administration',
    change: 'Change',
  },
  manifestCategory: {
    structure: 'Structure',
    performance: 'Performance',
    security: 'Security and access',
    query: 'Queries',
    dml: 'Data writes',
    ddl: 'Schema changes',
    schema: 'Schema',
    namespace: 'Namespaces',
    admin: 'Administration',
    statement: 'Statement',
    table: 'Table',
    column: 'Column',
    index: 'Index',
    naming: 'Naming',
    system: 'System',
    engine: 'Engine',
    execution: 'Execution limits',
    documentwrite: 'Document writes',
    collection: 'Collections',
    command: 'Commands & connections',
    key: 'Keys & scope',
    read: 'Reads & scans',
    write: 'Writes & size limits',
    ttl: 'Expiration & TTL',
    delete: 'Deletion protection',
    script: 'Scripts',
    distribution: 'Distribution & buckets',
    replication: 'Replication',
    model: 'KEY models',
  },
  manifestEffect: {
    allow: 'Allow operation',
    finding: 'Enable check',
    setting: 'Enable setting',
    constraint: 'Apply limit',
    prohibition: 'Prohibit operation',
    permission: 'Allow operation',
    allowlist: 'Apply allowlist',
    enforcement: 'Force masking',
  },
  manifestUnit: {
    ms: 'ms',
    minutes: 'minutes',
    hours: 'hours',
    keys: 'keys',
    rows: 'rows',
    bytes: 'bytes',
    columns: 'columns',
    cells: 'cells',
    versions: 'versions',
    seconds: 'seconds',
  },
  manifestRecommended: 'Recommended for production',
  manifestDisabled: 'Disabled only',
  manifestListInvalid: 'Use commas to separate up to 100 distinct names. No empty entries, spaces or wildcards.',
  manifestEnabled: 'Enabled only',
  manifestRequires: 'Enable and configure:',
  manifestEmpty: 'Enable at least one rule. Setting a level alone does not enable a rule.',
  manifestUnavailable: 'Could not load the manifest. Reopen it to retry.',
  manifestParameter: 'Enter a valid value for',
  manifestNameRequired: 'Enter a rule set name',
  DDLCheckColumnNullable: { name: "Required column nullability", desc: "Require NOT NULL on new or modified non-TIMESTAMP columns; primary keys are implicitly non-null." },
  DDLPrimaryKeyMust: { name: "Primary key column name", desc: "Require a single primary key column named id." },
  DDLEnableAutoIncrement: { name: "Auto-increment primary key", desc: "Require a single AUTO_INCREMENT primary key; inspect existing metadata for ALTER TABLE." },
  DDLEnableAcrossDBRename: { name: "Allow cross-database rename", desc: "When disabled, reject table renames that move a table to another database." },
  DDLEnableNullIndexName: { name: "Allow generated index names", desc: "When disabled, require explicit secondary index names; PRIMARY KEY has a fixed name." },
  DDLMaxKey: { name: "Maximum table indexes", desc: "Limit the resulting index count including the primary key; 0 disables the limit." },
  DMLAllowInsertNull: { name: "Allow explicit NULL inserts", desc: "When disabled, reject explicit NULL in INSERT/REPLACE VALUES, SET, or SELECT projections." },
  DDLImplicitTypeConversion: { name: "Implicit type conversion", desc: "Inspect conversions between number, string, temporal, binary and JSON type families using actual column metadata; same-family precision and length changes are not checked; require explicit CAST when expression types cannot be established." },
  DMLSelect: { name: "DML subquery check", desc: "Reject INSERT SELECT and subqueries in UPDATE or DELETE." },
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
    name: 'Table deletion check',
    desc: 'Dropping a table requires impact review and a recovery plan.',
  },
  DDLEnableDropDatabase: {
    name: 'Database deletion check',
    desc: 'Dropping a database or schema requires object review and a recovery plan.',
  },
  DDLForbidTruncate: {
    name: 'Table truncation check',
    desc: 'TRUNCATE requires a verified impact scope and recovery source.',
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
  ruleTextTab: 'Text rules',
  ruleSystemDefault: 'System default',
  ruleSetCreated: 'Custom rule set created',
  ruleSetCopy: 'Copy as new set',
  ruleSetUnavailable:
    'Could not load the system default for this type. Try again.',
  ruleRefDeleteHint: 'Unbind all data sources before deleting this rule set.',
  ruleSetInvalidFile: 'Select a rule definition JSON file for {name}.',
  ruleSetImportTips:
    'Import a {name} rule definition as a new custom set. Existing rules will not change.',
  manifestInvalid:
    'Invalid rule catalog or definition. Check the type, scope and levels.',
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
  ruleDeleteConfirm:
    'Delete this rule set? (refused if a data source still uses it)',
  ruleOperator: 'Operator',
  ruleCreatedAt: 'Time',
  ruleLevelTitle: 'Level',
  ruleLevelError: 'Block (error)',
  ruleLevelWarn: 'Notify (warning)',
  ruleLevelObserve: 'Observe (no block)',
  ruleRollback: 'Rollback',
  ruleRollbackConfirm:
    'Roll back to this version? Current rules will be overwritten (the rollback itself is recorded too).',
  ruleRollbackDone: 'Rolled back',
  mongo: {
    runtime: {
      writable: {
        name: 'Writable node',
        desc: 'Require a writable node from hello; unavailable evidence stays UNKNOWN.',
      },
    },
    collection: {
      exists: {
        name: 'Existing collection',
        desc: 'Require the target collection to exist; permission failures stay UNKNOWN.',
      },
      validator: {
        name: 'Collection validator',
        desc: 'Require a strict/error validator in projected final metadata.',
      },
      capped: {
        name: 'Capped collection',
        desc: 'Forbid writes to or changes into capped collections.',
      },
      drop: {
        name: 'Drop collection',
        desc: 'Review the target and recovery plan before dropping a collection.',
      },
      rename: {
        name: 'Rename collection',
        desc: 'Review source, destination and recovery before renaming a collection.',
      },
    },
    index_count_limit: {
      name: 'Final index count',
      desc: 'Limit the projected final index count; zero disables the rule.',
    },
    plan: {
      collection_scan: {
        name: 'Collection scan',
        desc: 'Detect COLLSCAN in real winning queryPlanner plans; unknown plans follow the configured level.',
      },
      blocking_sort: {
        name: 'Blocking sort',
        desc: 'Detect blocking SORT in real winning plans, excluding rejected candidates.',
      },
    },
    empty_filter: {
      name: 'Write filter',
      desc: 'Require a non-empty filter for update and delete to avoid unrestricted writes.',
    },
    dangerous_command: {
      name: 'Dangerous commands',
      desc: 'Check high-risk commands such as dropDatabase, eval and mapReduce; unsupported commands remain blocked.',
    },
    where: {
      name: 'Server-side script filters',
      desc: 'Check $where filters that execute JavaScript on the server.',
    },
    system_collection: {
      name: 'System collection protection',
      desc: 'Check structural and document changes to protected system.* collections.',
    },
    account: {
      privilege: {
        name: 'Account and privilege check',
        desc: 'Account and privilege changes are checked; unsupported commands remain unavailable.',
      },
    },
    immutable_id: {
      name: 'Document ID protection',
      desc: 'Check updates for changes to the immutable _id field.',
    },
    upsert: {
      name: 'Upsert writes',
      desc: 'Check upsert writes that may insert a document when no match is found.',
    },
    multi_write: {
      name: 'Multi-document writes',
      desc: 'Check whether one update or delete clause can affect multiple documents.',
    },
    capped_convert: {
      name: 'Capped collection conversion',
      desc: 'Review convertToCapped for collection rebuilds, retention and irreversible effects.',
    },
    coll_mod: {
      name: 'Collection option changes',
      desc: 'Check collMod changes to validation, TTL and index options.',
    },
    index_key_limit: {
      name: 'Index key limit',
      desc: 'Maximum keys in one index; 0 skips this check.',
    },
    index_name_spec: {
      name: 'Index naming pattern',
      desc: 'Required index name pattern, such as ^idx_; empty to skip.',
    },
    collection_prefix: {
      name: 'Collection name prefix',
      desc: 'Required collection name prefix; empty to skip.',
    },
    max_collection_name_len: {
      name: 'Collection name length',
      desc: 'Maximum collection name length; 0 skips this check.',
    },
    regex_unanchored: {
      name: 'Regex prefix anchoring',
      desc: 'Check unanchored $regex filters; scan cost and index use depend on the actual plan.',
    },
    negation_operator: {
      name: 'Negation operators',
      desc: 'Check negation filters such as $ne, $nin, $not and $nor for selectivity and scan cost.',
    },
    or_clause: {
      name: 'OR conditions',
      desc: 'Review each $or branch for index access and full collection scan risk.',
    },
    large_in_list: {
      name: 'IN list length',
      desc: 'Maximum items in an $in list; 0 skips this check.',
    },
    query: {
      no_filter: {
        name: 'Query filter',
        desc: 'Check find filters and require a non-empty initial $match for aggregate.',
      },
      no_lookup: {
        name: 'Lookup stages',
        desc: 'Check read costs of $lookup and $graphLookup stages.',
      },
      no_limit: {
        name: 'Sorted query limit',
        desc: 'Require a positive limit for sorted find queries; a result limit does not bound scan work.',
      },
    },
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
    name: 'Destructive instance check',
    desc: 'FLUSHALL / FLUSHDB / SHUTDOWN / SWAPDB are checked; the current executor does not support these commands and still rejects them',
  },
  RedisForbidAdmin: {
    name: 'Instance administration check',
    desc: 'CONFIG / CLIENT state-changing subcommands are checked; unsupported forms remain rejected and read-only forms follow normal rules',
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
    name: 'ACL change check',
    desc: 'ACL SETUSER / DELUSER / LOAD are checked; the current executor still rejects these unsupported commands',
  },
  RedisForbidModuleChange: {
    name: 'Module change check',
    desc: 'MODULE LOAD / LOADEX / UNLOAD are checked; the current executor still rejects these unsupported commands',
  },
  RedisForbidReplica: {
    name: 'Replication change check',
    desc: 'REPLICAOF / SLAVEOF are checked; the current executor still rejects these unsupported commands',
  },
  RedisForbidClusterChange: {
    name: 'Cluster topology check',
    desc: 'CLUSTER topology or slot changes are checked; unsupported forms remain rejected and read-only forms follow normal rules',
  },
  RedisForbidPersistence: {
    name: 'Persistence management',
    desc: 'Forbid SAVE / BGSAVE / BGREWRITEAOF from the business entry point',
  },
  RedisForbidMigration: {
    name: 'Migration and restore check',
    desc: 'MIGRATE / RESTORE are checked; the current executor still rejects these unsupported commands',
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
    name: 'Key rename check',
    desc: 'RENAME / RENAMENX require source/target key permission checks',
  },
  RedisCopyOverwrite: {
    name: 'Copy overwrite check',
    desc: 'COPY with REPLACE requires source, target and DB permission checks',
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
    name: 'Script execution check',
    desc: 'Script or function execution is checked; EVAL / EVALSHA / FCALL and other unsupported commands remain rejected',
  },
  RedisForbidScriptManagement: {
    name: 'Script management check',
    desc: 'SCRIPT / FUNCTION state changes are checked; unsupported forms remain rejected and read-only forms follow normal rules',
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
  ruleRefSources: 'Used by sources',
  ruleSetImport: 'Import',
  ruleSetExport: 'Export',
  ruleSetFile: 'Rule set file',
  ruleSetSelectFile: 'Select a JSON file',
  ruleSetInvalidJson: 'The rule set file is not valid JSON',
  ruleSetImportRequired: 'Enter a name and select a JSON file',
  ruleSetImportDone: 'Rule set imported',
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
