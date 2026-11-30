package dbengine

import (
	"Yearning-go/src/model"

	"engine/ruleset"
)

// Doris 兼容 information_schema,与 MySQL 共用 sqlEngine,仅系统库不同：
// information_schema / __internal_schema。
func init() {
	register(model.DBTypeDoris, sqlEngine{
		kind:       "doris",
		dbType:     model.DBTypeDoris,
		dialect:    ruleset.DialectDoris,
		sysSchemas: []string{"information_schema", "__internal_schema"},
		policy: Policy{
			SupportsDDL:    true,
			GlobalRowLimit: true,
			Retry:          RetryByRemainingSQL,
			Query:          FlavorSQL,
		},
	})
}
