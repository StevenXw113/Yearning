package dba

import (
	"engine/internal/sqltext"
	"fmt"
	"strings"
)

// ValidateSQLOrderType prevents a prepared SQL order from crossing its DDL/DML
// permission boundary. The target engine still validates the SQL grammar.
func ValidateSQLOrderType(kind, text string, orderType int) error {
	if orderType != 0 && orderType != 1 {
		return fmt.Errorf("示例 SQL 工单类型必须为 DDL 或 DML")
	}
	dialect := sqltext.MySQL
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "mysql", "doris":
	case "postgres":
		dialect = sqltext.Postgres
	default:
		return fmt.Errorf("该数据源不支持 SQL 示例工单")
	}
	// Session lexical settings are unavailable here. Every interpretation that
	// parses successfully must stay within the same permission boundary.
	options := []sqltext.Options{
		{Dialect: dialect},
		{Dialect: dialect, EscapeStrings: true, NoBackslashEscapes: true},
	}
	if dialect == sqltext.MySQL {
		options = append(options,
			sqltext.Options{Dialect: dialect, ANSIQuotes: true},
			sqltext.Options{Dialect: dialect, ANSIQuotes: true, NoBackslashEscapes: true})
	}
	var lexicalError error
	parsed := false
	for _, option := range options {
		statements, err := sqltext.Split(text, option)
		if err != nil {
			lexicalError = err
			continue
		}
		if len(statements) == 0 {
			return fmt.Errorf("示例 SQL 不能为空或仅包含注释")
		}
		parsed = true
		for i, statement := range statements {
			tokens, err := sqltext.Scan(statement, option)
			if err != nil {
				return err
			}
			command := sqltext.Command(tokens)
			statementType := -1
			switch command {
			case "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE":
				statementType = 1
			case "CREATE", "ALTER", "DROP", "TRUNCATE", "RENAME", "COMMENT", "GRANT", "REVOKE":
				statementType = 0
			}
			if statementType != orderType {
				return fmt.Errorf("第 %d 条 SQL（%s）与工单 DDL/DML 类型不一致或不支持；请按实际类型另建工单", i+1, command)
			}
		}
	}
	if !parsed {
		return lexicalError
	}
	return nil
}
