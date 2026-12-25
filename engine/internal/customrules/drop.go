package customrules

import "engine/internal/sqltext"

func init() {
	Register(forbidDrop{})
}

// forbidDrop 禁止 DROP DATABASE / DROP TABLE。
//
// 语义来自 Yearning 的 AuditRole：DDLEnableDropDatabase / DDLEnableDropTable
// 表示“允许删除”，关闭即禁止。删除策略统一由本规则层维护
// 在数据库原生校验之外提供独立策略。
//
// 这是新增自定义规则的模板：实现 Name/Check，在 init 中 Register 即可。
//   - 只读 Context.SQL / Context.Schema 与 Config，不要依赖数据库驱动；
//   - 返回 nil 表示未命中；命中项会被 server 转成统一的 Record。
type forbidDrop struct{}

func (forbidDrop) Name() string { return "forbid-drop" }

func (forbidDrop) Switches() []string {
	return []string{"DDLEnableDropDatabase", "DDLEnableDropTable"}
}

func (forbidDrop) Desc() string {
	return "禁止 DROP DATABASE / DROP TABLE（受「允许删除数据库/表」两个开关控制）"
}

func (forbidDrop) Check(cfg Config, c Context) []Finding {
	tokens := statementTokens(c)
	if len(tokens) < 2 || !tokens[0].Is("DROP") {
		return nil
	}
	i := 1
	if tokens[i].Is("TEMPORARY") {
		i++
	}
	if i >= len(tokens) {
		return nil
	}
	switch {
	case !cfg.AllowDropDatabase && (tokens[i].Is("DATABASE") || tokens[i].Is("SCHEMA")):
		return []Finding{{Title: "DDLEnableDropDatabase", Content: "检测到 DROP DATABASE / SCHEMA 操作", Level: LevelError}}
	case !cfg.AllowDropTable && tokens[i].Is("TABLE"):
		return []Finding{{Title: "DDLEnableDropTable", Content: "检测到 DROP TABLE 操作", Level: LevelError}}
	}
	return nil
}

func statementTokens(c Context) []sqltext.Token {
	if c.Tokens != nil {
		return c.Tokens
	}
	t, _ := sqltext.Scan(c.SQL, sqltext.Options{Dialect: sqltext.MySQL})
	return t
}
