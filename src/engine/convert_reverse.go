package engine

import (
	"encoding/json"
	"reflect"

	"engine/api"
)

// UnmarshalLegacyRuleSet 读取 v2 之前把 Mongo/Redis/Doris 开关平铺在顶层的规则集 JSON，
// 按 Go 字段名映射进当前的分命名空间结构。新格式仍走标准 JSON 反序列化，
// 这里只补齐平铺键，避免旧数据加载后被当成空规则。
func UnmarshalLegacyRuleSet(data []byte, out *AuditRole) error {
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return err
	}
	var flat map[string]json.RawMessage
	if err := json.Unmarshal(data, &flat); err != nil {
		return err
	}
	value := reflect.ValueOf(out).Elem()
	for name, raw := range flat {
		// RuleLevel / 版本与顶层字段已由标准反序列化处理， nested 命名空间不能被覆盖。
		if name == "RuleLevel" || name == "version" || name == "mongodb" || name == "redis" {
			continue
		}
		overlayLegacyField(value, name, raw)
	}
	return nil
}

func overlayLegacyField(value reflect.Value, name string, raw json.RawMessage) bool {
	for i := 0; i < value.NumField(); i++ {
		field := value.Field(i)
		meta := value.Type().Field(i)
		if meta.Anonymous && field.Kind() == reflect.Struct {
			if overlayLegacyField(field, name, raw) {
				return true
			}
			continue
		}
		if meta.Name != name || !field.CanAddr() {
			continue
		}
		return json.Unmarshal(raw, field.Addr().Interface()) == nil
	}
	return false
}

// AuditRoleFromAPI 将引擎线缆 AuditRole 转回主程序 AuditRole。
// 与 AuditRoleToAPI 保持显式字段映射，避免 snake_case / PascalCase JSON 往返丢字段。
func AuditRoleFromAPI(p *api.AuditRole) *AuditRole {
	if p == nil {
		return nil
	}
	return &AuditRole{
		DMLTransaction:                 p.DmlTransaction,
		DMLAllowLimitSTMT:              p.DmlAllowLimitStmt,
		DMLInsertColumns:               p.DmlInsertColumns,
		DMLMaxInsertRows:               int(p.DmlMaxInsertRows),
		DMLWhere:                       p.DmlWhere,
		DMLWhereExprValueIsNull:        p.DmlWhereExprValueIsNull,
		DMLOrder:                       p.DmlOrder,
		DMLSelect:                      p.DmlSelect,
		DMLAllowInsertNull:             p.DmlAllowInsertNull,
		DMLInsertMustExplicitly:        p.DmlInsertMustExplicitly,
		DDLEnablePrimaryKey:            p.DdlEnablePrimaryKey,
		DDLCheckTableComment:           p.DdlCheckTableComment,
		DDlCheckColumnComment:          p.DdlCheckColumnComment,
		DDLCheckColumnNullable:         p.DdlCheckColumnNullable,
		DDLCheckColumnDefault:          p.DdlCheckColumnDefault,
		DDLEnableAcrossDBRename:        p.DdlEnableAcrossDbRename,
		DDLEnableAutoincrementInit:     p.DdlEnableAutoincrementInit,
		DDLEnableAutoIncrement:         p.DdlEnableAutoIncrement,
		DDLEnableAutoincrementUnsigned: p.DdlEnableAutoincrementUnsigned,
		DDLEnableDropTable:             p.DdlEnableDropTable,
		DDLEnableDropDatabase:          p.DdlEnableDropDatabase,
		DDLEnableNullIndexName:         p.DdlEnableNullIndexName,
		DDLIndexNameSpec:               p.DdlIndexNameSpec,
		DDLMaxKeyParts:                 uint(p.DdlMaxKeyParts),
		DDLMaxKey:                      uint(p.DdlMaxKey),
		DDLMaxCharLength:               uint(p.DdlMaxCharLength),
		MaxTableNameLen:                int(p.MaxTableNameLen),
		MaxAffectRows:                  uint(p.MaxAffectRows),
		MaxDDLAffectRows:               uint(p.MaxDdlAffectRows),
		SupportCharset:                 p.SupportCharset,
		SupportCollation:               p.SupportCollation,
		CheckIdentifier:                p.CheckIdentifier,
		MustHaveColumns:                p.MustHaveColumns,
		DDLMultiToCommit:               p.DdlMultiToCommit,
		DDLPrimaryKeyMust:              p.DdlPrimaryKeyMust,
		DDLAllowColumnType:             p.DdlAllowColumnType,
		DDLImplicitTypeConversion:      p.DdlImplicitTypeConversion,
		DDLAllowPRINotInt:              p.DdlAllowPriNotInt,
		DDLAllowMultiAlter:             p.DdlAllowMultiAlter,
		DDLEnableForeignKey:            p.DdlEnableForeignKey,
		DDLTablePrefix:                 p.DdlTablePrefix,
		DDLColumnsMustHaveIndex:        p.DdlColumnsMustHaveIndex,
		DDLAllowChangeColumnPosition:   p.DdlAllowChangeColumnPosition,
		DDLCheckFloatDouble:            p.DdlCheckFloatDouble,
		IsOSC:                          p.IsOsc,
		OSCExpr:                        p.OscExpr,
		OscSize:                        uint(p.OscSize),
		AllowCreateView:                p.AllowCreateView,
		AllowCrateViewWithSelectStar:   p.AllowCreateViewWithSelectStar,
		AllowCreatePartition:           p.AllowCreatePartition,
		AllowSpecialType:               p.AllowSpecialType,
		PRIRollBack:                    p.PriRollBack,
		RuleLevel:                      p.RuleLevels,
		DDLForbidTruncate:              p.DdlForbidTruncate,
		MongoRules:                     MongoRulesFromAPI(p.MongoRules),
		RedisRules:                     RedisRulesFromAPI(p.RedisRules),
		DorisRequireDistribution:       p.DorisRequireDistribution,
		DorisBucketLimit:               int(p.DorisBucketLimit),
		DorisReplicationNum:            int(p.DorisReplicationNum),
		DorisKeyModel:                  p.DorisKeyModel,
	}
}

// MongoRulesFromAPI converts the wire MongoDB namespace back to persisted values.
func MongoRulesFromAPI(p api.MongoRules) MongoRules {
	return MongoRules{
		Version:                     p.Version,
		MongoForbidEmptyFilter:      p.MongoForbidEmptyFilter,
		MongoForbidDangerous:        p.MongoForbidDangerous,
		MongoForbidWhere:            p.MongoForbidWhere,
		MongoForbidDropCollection:   p.MongoForbidDropCollection,
		MongoForbidSystemCollection: p.MongoForbidSystemCollection,
		MongoForbidAdminCommand:     p.MongoForbidAdminCommand,
		MongoForbidImmutableID:      p.MongoForbidImmutableId,
		MongoForbidUpsert:           p.MongoForbidUpsert,
		MongoForbidMultiWrite:       p.MongoForbidMultiWrite,
		MongoForbidCappedConvert:    p.MongoForbidCappedConvert,
		MongoForbidCollMod:          p.MongoForbidCollMod,
		MongoIndexKeyLimit:          int(p.MongoIndexKeyLimit),
		MongoIndexNameSpec:          p.MongoIndexNameSpec,
		MongoCollectionPrefix:       p.MongoCollectionPrefix,
		MongoMaxCollectionNameLen:   int(p.MongoMaxCollectionNameLen),
		MongoRegexUnanchored:        p.MongoRegexUnanchored,
		MongoNegationOperator:       p.MongoNegationOperator,
		MongoOrClause:               p.MongoOrClause,
		MongoLargeInList:            int(p.MongoLargeInList),
		MongoQueryForbidNoFilter:    p.MongoQueryForbidNoFilter,
		MongoQueryForbidLookup:      p.MongoQueryForbidLookup,
		MongoQueryForbidNoLimit:     p.MongoQueryForbidNoLimit,
		MongoMaxAffectRows:          int(p.MongoMaxAffectRows),
		RuleLevel:                   p.RuleLevels,
	}
}

// RedisRulesFromAPI converts the wire Redis namespace back to persisted values.
func RedisRulesFromAPI(p api.RedisRules) RedisRules {
	return RedisRules{
		Version:                      p.Version,
		RedisCommandSyntax:           p.RedisCommandSyntax,
		RedisUnknownCommand:          p.RedisUnknownCommand,
		RedisKeyExtraction:           p.RedisKeyExtraction,
		RedisKeyPrefix:               p.RedisKeyPrefix,
		RedisMaxKeyLen:               int(p.RedisMaxKeyLen),
		RedisForbiddenKeyPattern:     p.RedisForbiddenKeyPattern,
		RedisSensitiveKeyAccess:      p.RedisSensitiveKeyAccess,
		RedisDbScope:                 p.RedisDbScope,
		RedisForbidConnectionControl: p.RedisForbidConnectionControl,
		RedisForbidDangerous:         p.RedisForbidDangerous,
		RedisForbidAdmin:             p.RedisForbidAdmin,
		RedisForbidDebug:             p.RedisForbidDebug,
		RedisForbidMonitor:           p.RedisForbidMonitor,
		RedisForbidAclChange:         p.RedisForbidAclChange,
		RedisForbidModuleChange:      p.RedisForbidModuleChange,
		RedisForbidReplica:           p.RedisForbidReplica,
		RedisForbidClusterChange:     p.RedisForbidClusterChange,
		RedisForbidPersistence:       p.RedisForbidPersistence,
		RedisForbidMigration:         p.RedisForbidMigration,
		RedisForbidMove:              p.RedisForbidMove,
		RedisForbidKeysCommand:       p.RedisForbidKeysCommand,
		RedisForbidRandomKey:         p.RedisForbidRandomKey,
		RedisScanMatchRequired:       p.RedisScanMatchRequired,
		RedisMaxScanCount:            int(p.RedisMaxScanCount),
		RedisFullCollectionRead:      p.RedisFullCollectionRead,
		RedisMaxReadElements:         int(p.RedisMaxReadElements),
		RedisMaxReadKeys:             int(p.RedisMaxReadKeys),
		RedisExpensiveRead:           p.RedisExpensiveRead,
		RedisMaxValueSize:            int(p.RedisMaxValueSize),
		RedisMaxCommandPayload:       int(p.RedisMaxCommandPayload),
		RedisMaxWriteKeys:            int(p.RedisMaxWriteKeys),
		RedisMaxWriteElements:        int(p.RedisMaxWriteElements),
		RedisNonIdempotentWrite:      p.RedisNonIdempotentWrite,
		RedisLargeOffsetWrite:        int(p.RedisLargeOffsetWrite),
		RedisForbidRename:            p.RedisForbidRename,
		RedisCopyOverwrite:           p.RedisCopyOverwrite,
		RedisStoreOperation:          p.RedisStoreOperation,
		RedisRequireTTL:              p.RedisRequireTtl,
		RedisTtlLossOnOverwrite:      p.RedisTtlLossOnOverwrite,
		RedisForbidPersist:           p.RedisForbidPersist,
		RedisMinTTL:                  int(p.RedisMinTtl),
		RedisMaxTTL:                  int(p.RedisMaxTtl),
		RedisImmediateExpire:         p.RedisImmediateExpire,
		RedisDeleteKey:               p.RedisDeleteKey,
		RedisMaxDeleteKeys:           int(p.RedisMaxDeleteKeys),
		RedisProtectedKeyDelete:      p.RedisProtectedKeyDelete,
		RedisLargeRangeDelete:        p.RedisLargeRangeDelete,
		RedisForbidScript:            p.RedisForbidScript,
		RedisForbidScriptManagement:  p.RedisForbidScriptManagement,
		RedisForbidWatch:             p.RedisForbidWatch,
		RedisForbidBlockingCommand:   p.RedisForbidBlockingCommand,
		RedisForbidSubscription:      p.RedisForbidSubscription,
		RedisStreamStateChange:       p.RedisStreamStateChange,
		RuleLevel:                    p.RuleLevels,
	}
}
