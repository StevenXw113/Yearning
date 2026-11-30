package server

import (
	"engine/api"
	"engine/internal/sqlcheck"
	"engine/internal/sqltext"
	"regexp"
	"strings"
)

const (
	ruleLevelError   = "error"
	ruleLevelWarn    = "warn"
	ruleLevelObserve = "observe"
)

type reviewPlan struct{ error, warning, observe []*sqlcheck.Rule }

func (p reviewPlan) all() []*sqlcheck.Rule {
	out := append([]*sqlcheck.Rule{}, p.error...)
	out = append(out, p.warning...)
	return append(out, p.observe...)
}
func ruleLevel(r *api.AuditRole, key string) string {
	switch strings.ToLower(strings.TrimSpace(r.GetRuleLevels()[key])) {
	case "warn", "warning":
		return ruleLevelWarn
	case "observe", "info":
		return ruleLevelObserve
	default:
		return ruleLevelError
	}
}

// reviewRules maps the existing rule switches to project-owned SQL policies.
func reviewRules(r *api.AuditRole, _ sqltext.Dialect) reviewPlan {
	var plan reviewPlan
	if r == nil {
		return plan
	}
	put := func(rule *sqlcheck.Rule, key string) {
		rule.Key = key
		switch ruleLevel(r, key) {
		case ruleLevelWarn:
			plan.warning = append(plan.warning, rule)
		case ruleLevelObserve:
			plan.observe = append(plan.observe, rule)
		default:
			plan.error = append(plan.error, rule)
		}
	}
	add := func(id, key string) { put(&sqlcheck.Rule{Type: id}, key) }
	number := func(id, key string, n int32) { put(&sqlcheck.Rule{Type: id, Number: n}, key) }
	list := func(id, key string, items ...string) { put(&sqlcheck.Rule{Type: id, List: items}, key) }
	naming := func(id, key, format string, maxLength int32) {
		put(&sqlcheck.Rule{Type: id, Format: format, MaxLength: maxLength}, key)
	}
	commentRequired := func(id, key string) { add(id, key) }
	// ---- DML ----
	if r.GetDmlWhere() {
		add("STATEMENT_WHERE_REQUIRE_UPDATE_DELETE", "DMLWhere")
	}
	if r.GetDmlOrder() {
		add("STATEMENT_DISALLOW_ORDER_BY", "DMLOrder")
	}
	if r.GetDmlWhereExprValueIsNull() {
		add("STATEMENT_WHERE_NO_EQUAL_NULL", "DMLWhereExprValueIsNull")
	}
	if r.GetDmlInsertColumns() || r.GetDmlInsertMustExplicitly() {
		// 两个开关合成同一条规则，级别取先开启的那个
		key := "DMLInsertColumns"
		if !r.GetDmlInsertColumns() {
			key = "DMLInsertMustExplicitly"
		}
		add("STATEMENT_INSERT_MUST_SPECIFY_COLUMN", key)
	}
	if n := r.GetDmlMaxInsertRows(); n > 0 {
		number("STATEMENT_INSERT_ROW_LIMIT", "DMLMaxInsertRows", n)
	}
	// DMLAllowLimitSTMT 语义为“允许 update/insert 使用 LIMIT”，关闭即禁止。
	if !r.GetDmlAllowLimitStmt() {
		add("STATEMENT_DISALLOW_LIMIT", "DMLAllowLimitSTMT")
	}

	// ---- DDL：强制/检查类 ----
	if r.GetDdlEnablePrimaryKey() {
		add("TABLE_REQUIRE_PK", "DDLEnablePrimaryKey")
	}
	if r.GetDdlCheckTableComment() {
		commentRequired("TABLE_COMMENT", "DDLCheckTableComment")
	}
	if r.GetDdlCheckColumnComment() {
		commentRequired("COLUMN_COMMENT", "DDlCheckColumnComment")
	}
	if r.GetDdlCheckColumnDefault() {
		add("COLUMN_REQUIRE_DEFAULT", "DDLCheckColumnDefault")
	}
	if r.GetDdlEnableAutoincrementInit() {
		number("COLUMN_AUTO_INCREMENT_INITIAL_VALUE", "DDLEnableAutoincrementInit", 1)
	}
	if r.GetDdlEnableAutoincrementUnsigned() {
		add("COLUMN_AUTO_INCREMENT_MUST_UNSIGNED", "DDLEnableAutoincrementUnsigned")
	}
	if r.GetDdlIndexNameSpec() {
		naming("NAMING_INDEX_IDX", "DDLIndexNameSpec", "^idx_", 0)
	}
	if r.GetCheckIdentifier() {
		add("NAMING_IDENTIFIER_NO_KEYWORD", "CheckIdentifier")
	}
	if n := r.GetDdlMaxKeyParts(); n > 0 {
		number("INDEX_KEY_NUMBER_LIMIT", "DDLMaxKeyParts", int32(n))
	}
	if n := r.GetDdlMaxCharLength(); n > 0 {
		number("COLUMN_MAXIMUM_CHARACTER_LENGTH", "DDLMaxCharLength", int32(n))
	}

	// ---- 表名规范：前缀与长度合成为一条命名规则 ----
	if r.GetDdlTablePrefix() != "" || r.GetMaxTableNameLen() > 0 {
		format, key := "", "MaxTableNameLen"
		if r.GetDdlTablePrefix() != "" {
			format = "^" + regexp.QuoteMeta(r.GetDdlTablePrefix())
			key = "DDLTablePrefix"
		}
		naming("NAMING_TABLE", key, format, r.GetMaxTableNameLen())
	}

	// ---- 白名单/必填列 ----
	if v := strings.TrimSpace(r.GetSupportCharset()); v != "" {
		list("SYSTEM_CHARSET_ALLOWLIST", "SupportCharset", splitList(v)...)
	}
	if v := strings.TrimSpace(r.GetSupportCollation()); v != "" {
		list("SYSTEM_COLLATION_ALLOWLIST", "SupportCollation", splitList(v)...)
	}
	if v := strings.TrimSpace(r.GetMustHaveColumns()); v != "" {
		list("COLUMN_REQUIRED", "MustHaveColumns", splitList(v)...)
	}

	// ---- 禁止的列类型：特殊类型与 float/double 合成为一条规则 ----
	var disallowTypes []string
	key := "DDLCheckFloatDouble"
	if !r.GetAllowSpecialType() {
		disallowTypes = append(disallowTypes, "bit", "enum", "set")
		key = "AllowSpecialType"
	}
	if r.GetDdlCheckFloatDouble() {
		disallowTypes = append(disallowTypes, "float", "double")
	}
	if len(disallowTypes) > 0 {
		list("COLUMN_TYPE_DISALLOW_LIST", key, disallowTypes...)
	}

	// ---- DDL：允许类开关取反 ----
	if !r.GetDdlEnableForeignKey() {
		add("TABLE_NO_FOREIGN_KEY", "DDLEnableForeignKey")
	}
	if !r.GetAllowCreatePartition() {
		add("TABLE_DISALLOW_PARTITION", "AllowCreatePartition")
	}
	if !r.GetAllowCreateView() {
		add("SYSTEM_VIEW_DISALLOW_CREATE", "AllowCreateView")
	}
	if !r.GetDdlAllowColumnType() {
		add("COLUMN_DISALLOW_CHANGE_TYPE", "DDLAllowColumnType")
	}
	if !r.GetDdlAllowChangeColumnPosition() {
		add("COLUMN_DISALLOW_CHANGING_ORDER", "DDLAllowChangeColumnPosition")
	}
	if !r.GetDdlAllowPriNotInt() {
		add("INDEX_PK_TYPE_LIMIT", "DDLAllowPRINotInt")
	}
	if !r.GetDdlAllowMultiAlter() {
		add("STATEMENT_MERGE_ALTER_TABLE", "DDLAllowMultiAlter")
	}

	return plan
}
