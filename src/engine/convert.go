package engine

import (
	"engine/api"
)

// AuditRoleToAPI 将本地审核规则转为引擎 API 规则。
func AuditRoleToAPI(r *AuditRole) *api.AuditRole {
	if r == nil {
		return nil
	}
	return &api.AuditRole{
		DdlCheckColumnNullable:         r.DDLCheckColumnNullable,
		DdlPrimaryKeyMust:              r.DDLPrimaryKeyMust,
		DdlEnableAutoIncrement:         r.DDLEnableAutoIncrement,
		DdlEnableAcrossDbRename:        r.DDLEnableAcrossDBRename,
		DdlEnableNullIndexName:         r.DDLEnableNullIndexName,
		DdlMaxKey:                      uint32(r.DDLMaxKey),
		DmlAllowInsertNull:             r.DMLAllowInsertNull,
		DdlImplicitTypeConversion:      r.DDLImplicitTypeConversion,
		DmlSelect:                      r.DMLSelect,
		PostgresRules:                  r.PostgresRules,
		DmlTransaction:                 r.DMLTransaction,
		DmlAllowLimitStmt:              r.DMLAllowLimitSTMT,
		DmlInsertColumns:               r.DMLInsertColumns,
		DmlMaxInsertRows:               int32(r.DMLMaxInsertRows),
		DmlWhere:                       r.DMLWhere,
		DmlWhereExprValueIsNull:        r.DMLWhereExprValueIsNull,
		DmlOrder:                       r.DMLOrder,
		DmlInsertMustExplicitly:        r.DMLInsertMustExplicitly,
		DdlEnablePrimaryKey:            r.DDLEnablePrimaryKey,
		DdlCheckTableComment:           r.DDLCheckTableComment,
		DdlCheckColumnComment:          r.DDlCheckColumnComment,
		DdlCheckColumnDefault:          r.DDLCheckColumnDefault,
		DdlEnableAutoincrementInit:     r.DDLEnableAutoincrementInit,
		DdlEnableAutoincrementUnsigned: r.DDLEnableAutoincrementUnsigned,
		DdlEnableDropTable:             r.DDLEnableDropTable,
		DdlEnableDropDatabase:          r.DDLEnableDropDatabase,
		DdlIndexNameSpec:               r.DDLIndexNameSpec,
		DdlMaxKeyParts:                 uint32(r.DDLMaxKeyParts),
		DdlMaxCharLength:               uint32(r.DDLMaxCharLength),
		MaxTableNameLen:                int32(r.MaxTableNameLen),
		MaxAffectRows:                  uint32(r.MaxAffectRows),
		MaxDdlAffectRows:               uint32(r.MaxDDLAffectRows),
		SupportCharset:                 r.SupportCharset,
		SupportCollation:               r.SupportCollation,
		CheckIdentifier:                r.CheckIdentifier,
		MustHaveColumns:                r.MustHaveColumns,
		DdlMultiToCommit:               r.DDLMultiToCommit,
		DdlAllowColumnType:             r.DDLAllowColumnType,
		DdlAllowPriNotInt:              r.DDLAllowPRINotInt,
		DdlAllowMultiAlter:             r.DDLAllowMultiAlter,
		DdlEnableForeignKey:            r.DDLEnableForeignKey,
		DdlTablePrefix:                 r.DDLTablePrefix,
		DdlColumnsMustHaveIndex:        r.DDLColumnsMustHaveIndex,
		DdlAllowChangeColumnPosition:   r.DDLAllowChangeColumnPosition,
		DdlCheckFloatDouble:            r.DDLCheckFloatDouble,
		AllowCreateView:                r.AllowCreateView,
		AllowCreateViewWithSelectStar:  r.AllowCrateViewWithSelectStar,
		AllowCreatePartition:           r.AllowCreatePartition,
		AllowSpecialType:               r.AllowSpecialType,
		PriRollBack:                    r.PRIRollBack,
		RuleLevels:                     r.RuleLevel,
		DdlForbidTruncate:              r.DDLForbidTruncate,
		MongoRules:                     MongoRulesToAPI(r.MongoRules),
		HBaseRules:                     r.HBaseRules,
		RedisRules:                     RedisRulesToAPI(r.RedisRules),
		DorisRequireDistribution:       r.DorisRequireDistribution,
		DorisBucketLimit:               int32(r.DorisBucketLimit),
		DorisReplicationNum:            int32(r.DorisReplicationNum),
		DorisKeyModel:                  r.DorisKeyModel,
	}
}

// MongoRulesToAPI converts persisted MongoDB values to the wire contract.
func MongoRulesToAPI(r MongoRules) api.MongoRules {
	return api.MongoRules{
		MongoRequireWritable:        r.MongoRequireWritable,
		MongoRequireCollection:      r.MongoRequireCollection,
		MongoRequireValidator:       r.MongoRequireValidator,
		MongoForbidCappedCollection: r.MongoForbidCappedCollection,
		MongoIndexCountLimit:        int32(r.MongoIndexCountLimit),
		MongoForbidCollectionScan:   r.MongoForbidCollectionScan,
		MongoForbidBlockingSort:     r.MongoForbidBlockingSort,
		MongoForbidEmptyFilter:      r.MongoForbidEmptyFilter,
		MongoForbidDangerous:        r.MongoForbidDangerous,
		MongoForbidWhere:            r.MongoForbidWhere,
		MongoForbidDropCollection:   r.MongoForbidDropCollection,
		MongoForbidSystemCollection: r.MongoForbidSystemCollection,
		MongoForbidAdminCommand:     r.MongoForbidAdminCommand,
		MongoForbidImmutableId:      r.MongoForbidImmutableID,
		MongoForbidUpsert:           r.MongoForbidUpsert,
		MongoForbidMultiWrite:       r.MongoForbidMultiWrite,
		MongoForbidCappedConvert:    r.MongoForbidCappedConvert,
		MongoForbidCollMod:          r.MongoForbidCollMod,
		MongoIndexKeyLimit:          int32(r.MongoIndexKeyLimit),
		MongoIndexNameSpec:          r.MongoIndexNameSpec,
		MongoCollectionPrefix:       r.MongoCollectionPrefix,
		MongoMaxCollectionNameLen:   int32(r.MongoMaxCollectionNameLen),
		MongoRegexUnanchored:        r.MongoRegexUnanchored,
		MongoNegationOperator:       r.MongoNegationOperator,
		MongoOrClause:               r.MongoOrClause,
		MongoLargeInList:            int32(r.MongoLargeInList),
		MongoQueryForbidNoFilter:    r.MongoQueryForbidNoFilter,
		MongoQueryForbidLookup:      r.MongoQueryForbidLookup,
		MongoQueryForbidNoLimit:     r.MongoQueryForbidNoLimit,
		MongoMaxAffectRows:          int32(r.MongoMaxAffectRows),
		RuleLevels:                  r.RuleLevel,
	}
}

// RedisRulesToAPI converts persisted Redis values to the wire contract.
func RedisRulesToAPI(r RedisRules) api.RedisRules {
	return api.RedisRules{
		RedisCommandSyntax:           r.RedisCommandSyntax,
		RedisUnknownCommand:          r.RedisUnknownCommand,
		RedisKeyExtraction:           r.RedisKeyExtraction,
		RedisKeyPrefix:               r.RedisKeyPrefix,
		RedisMaxKeyLen:               int32(r.RedisMaxKeyLen),
		RedisForbiddenKeyPattern:     r.RedisForbiddenKeyPattern,
		RedisSensitiveKeyAccess:      r.RedisSensitiveKeyAccess,
		RedisDbScope:                 r.RedisDbScope,
		RedisForbidConnectionControl: r.RedisForbidConnectionControl,
		RedisForbidDangerous:         r.RedisForbidDangerous,
		RedisForbidAdmin:             r.RedisForbidAdmin,
		RedisForbidDebug:             r.RedisForbidDebug,
		RedisForbidMonitor:           r.RedisForbidMonitor,
		RedisForbidAclChange:         r.RedisForbidAclChange,
		RedisForbidModuleChange:      r.RedisForbidModuleChange,
		RedisForbidReplica:           r.RedisForbidReplica,
		RedisForbidClusterChange:     r.RedisForbidClusterChange,
		RedisForbidPersistence:       r.RedisForbidPersistence,
		RedisForbidMigration:         r.RedisForbidMigration,
		RedisForbidMove:              r.RedisForbidMove,
		RedisForbidKeysCommand:       r.RedisForbidKeysCommand,
		RedisForbidRandomKey:         r.RedisForbidRandomKey,
		RedisScanMatchRequired:       r.RedisScanMatchRequired,
		RedisMaxScanCount:            int32(r.RedisMaxScanCount),
		RedisFullCollectionRead:      r.RedisFullCollectionRead,
		RedisMaxReadElements:         int32(r.RedisMaxReadElements),
		RedisMaxReadKeys:             int32(r.RedisMaxReadKeys),
		RedisExpensiveRead:           r.RedisExpensiveRead,
		RedisMaxValueSize:            int32(r.RedisMaxValueSize),
		RedisMaxCommandPayload:       int32(r.RedisMaxCommandPayload),
		RedisMaxWriteKeys:            int32(r.RedisMaxWriteKeys),
		RedisMaxWriteElements:        int32(r.RedisMaxWriteElements),
		RedisNonIdempotentWrite:      r.RedisNonIdempotentWrite,
		RedisLargeOffsetWrite:        int32(r.RedisLargeOffsetWrite),
		RedisForbidRename:            r.RedisForbidRename,
		RedisCopyOverwrite:           r.RedisCopyOverwrite,
		RedisStoreOperation:          r.RedisStoreOperation,
		RedisRequireTtl:              r.RedisRequireTTL,
		RedisTtlLossOnOverwrite:      r.RedisTtlLossOnOverwrite,
		RedisForbidPersist:           r.RedisForbidPersist,
		RedisMinTtl:                  int32(r.RedisMinTTL),
		RedisMaxTtl:                  int32(r.RedisMaxTTL),
		RedisImmediateExpire:         r.RedisImmediateExpire,
		RedisDeleteKey:               r.RedisDeleteKey,
		RedisMaxDeleteKeys:           int32(r.RedisMaxDeleteKeys),
		RedisProtectedKeyDelete:      r.RedisProtectedKeyDelete,
		RedisLargeRangeDelete:        r.RedisLargeRangeDelete,
		RedisForbidScript:            r.RedisForbidScript,
		RedisForbidScriptManagement:  r.RedisForbidScriptManagement,
		RedisForbidWatch:             r.RedisForbidWatch,
		RedisForbidBlockingCommand:   r.RedisForbidBlockingCommand,
		RedisForbidSubscription:      r.RedisForbidSubscription,
		RedisStreamStateChange:       r.RedisStreamStateChange,
		RuleLevels:                   r.RuleLevel,
	}
}

// 审核模式：引擎的 Check 服务两种入口，必须由调用方明说在审哪一种。
// 与 engine/internal/mongocheck 的 ModeWrite / ModeQuery 常量一一对应——
// 主程序不能 import engine 的内部包，这里是两边唯一的契约点，改一处要同步另一处。
const (
	// CheckModeWrite 变更命令审核：申请页检测、提单及修订审核、工单执行前复检
	CheckModeWrite = "write"
	// CheckModeQuery 只读命令审核：查询页
	CheckModeQuery = "query"
)

// RecordFromAPI 将引擎审核记录转为本地 engine.Record。
func RecordFromAPI(p *api.Record) Record {
	if p == nil {
		return Record{}
	}
	return Record{
		ExecutionState:      p.ExecutionState,
		Affected:            p.Affected,
		AffectedKnown:       p.AffectedKnown,
		AffectUnit:          p.AffectUnit,
		SQL:                 p.Sql,
		AffectRows:          uint(p.AffectRows),
		Status:              p.Status,
		Error:               p.Error,
		Level:               uint8(p.Level),
		ExecTime:            p.ExecTime,
		Table:               p.Table,
		Schema:              p.Schema,
		IsOSC:               p.IsOsc,
		InsulateWordList:    p.InsulateWordList,
		RollBack:            p.Rollback,
		RuleID:              p.RuleID,
		RuleIDs:             p.RuleIDs,
		RequiresDBAApproval: p.RequiresDBAApproval,
		DorisFindings:       p.DorisFindings,
		Findings:            p.Findings,
		Plan:                p.Plan,
	}
}
