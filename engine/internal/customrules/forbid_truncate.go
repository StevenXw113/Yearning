package customrules

func init() {
	Register(forbidTruncate{})
}

// forbidTruncate 在 DDLForbidTruncate 开启时禁止 TRUNCATE。新增规则步骤见本包 README。
type forbidTruncate struct{}

func (forbidTruncate) Name() string { return "forbid-truncate" }

func (forbidTruncate) Switches() []string { return []string{"DDLForbidTruncate"} }

func (forbidTruncate) Desc() string {
	return "禁止 TRUNCATE（不可回滚，如需清空数据请改用 DELETE 并走审批）"
}

func (forbidTruncate) Check(cfg Config, c Context) []Finding {
	if !cfg.ForbidTruncate {
		return nil
	}
	tokens := statementTokens(c)
	if len(tokens) > 0 && tokens[0].Is("TRUNCATE") {
		return []Finding{{
			Title:   "DDLForbidTruncate",
			Content: "检测到 TRUNCATE 操作（不可回滚，如需清空数据请改用 DELETE 并走审批）",
			Level:   LevelError,
		}}
	}
	return nil
}
