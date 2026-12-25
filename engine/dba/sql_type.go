package dba

import (
	"engine/internal/sqltext"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ValidateSQLOrderType prevents a prepared SQL order from crossing its DDL/DML
// permission boundary. The target engine still validates the SQL grammar.
func ValidateSQLOrderType(kind, text string, orderType int) error {
	if orderType != 0 && orderType != 1 {
		return fmt.Errorf("示例 SQL 工单类型必须为 DDL 或 DML")
	}
	actual, _, err := ClassifySQLChange(kind, text)
	if err != nil {
		return err
	}
	if actual != orderType {
		return fmt.Errorf("SQL 与工单 DDL/DML 类型不一致，请按实际类型另建工单")
	}
	return nil
}

var ErrMixedChange = errors.New("与其他语句的变更类型不一致，请将数据变更和结构变更分开提交")

func changeOptions(kind string) ([]sqltext.Options, error) {
	dialect := sqltext.MySQL
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "mysql", "doris":
	case "postgres":
		dialect = sqltext.Postgres
	default:
		return nil, fmt.Errorf("该数据源不支持 SQL 示例工单")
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
	return options, nil
}

// SplitMixedSQL is a preview only. Never split on a delimiter inside a literal,
// nor guess session settings or carry state across separate connections.
func SplitMixedSQL(kind, text string) ([]string, error) {
	options, err := changeOptions(kind)
	if err != nil {
		return nil, err
	}
	var parts []string
	for _, opt := range options {
		parsed, err := sqltext.Split(text, opt)
		if err != nil || len(parsed) < 2 || len(parsed) > 50 || (parts != nil && !slices.Equal(parts, parsed)) {
			return nil, errors.New("无法可靠拆分 SQL 或超过 50 条，请手动拆分")
		}
		parts = parsed
	}
	mixed := false
	first := -1
	for _, part := range parts {
		typ, _, err := ClassifySQLChange(kind, part)
		if err != nil {
			return nil, err
		}
		if first < 0 {
			first = typ
		}
		mixed = mixed || typ != first
		tokens, err := sqltext.Scan(part, options[0])
		if err != nil {
			return nil, err
		}
		for _, token := range tokens {
			if !token.Literal && !token.Quoted && (token.Is("TEMPORARY") || token.Is("TEMP") || token.Is("@") || token.Is("LAST_INSERT_ID") || token.Is("CURRVAL") || token.Is("LASTVAL") || token.Is("PROCEDURE") || token.Is("FUNCTION") || token.Is("TRIGGER")) {
				return nil, errors.New("包含会话相关或复合语句，请手动拆分")
			}
		}
	}
	if !mixed {
		return nil, errors.New("仅支持拆分混合变更")
	}
	return parts, nil
}

// ClassifySQLChange uses the same dialect and ambiguity checks as submission.
func ClassifySQLChange(kind, text string) (int, string, error) {
	options, err := changeOptions(kind)
	if err != nil {
		return -1, "", err
	}
	var lexicalError error
	parsed := false
	kindID := -1
	var operations []string
	for _, option := range options {
		statements, err := sqltext.Split(text, option)
		if err != nil {
			lexicalError = err
			continue
		}
		if len(statements) == 0 {
			return -1, "", fmt.Errorf("SQL 不能为空或仅包含注释")
		}
		parsed = true
		for i, statement := range statements {
			tokens, err := sqltext.Scan(statement, option)
			if err != nil {
				return -1, "", err
			}
			command := sqltext.Command(tokens)
			statementType := -1
			switch command {
			case "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE":
				statementType = 1
			case "CREATE", "ALTER", "DROP", "TRUNCATE", "RENAME", "COMMENT", "GRANT", "REVOKE":
				statementType = 0
			}
			if statementType == -1 {
				return -1, "", fmt.Errorf("第 %d 条 SQL 不是支持的变更命令，查询请使用查询入口", i+1)
			}
			if kindID != -1 && kindID != statementType {
				return -1, "", fmt.Errorf("第 %d 条 SQL %w", i+1, ErrMixedChange)
			}
			kindID = statementType
			// Only recognized keywords may appear in the list, never identifiers or values.
			if len(tokens) > 1 && (command == "CREATE" || command == "ALTER" || command == "DROP" || command == "TRUNCATE") {
				for _, object := range []string{"TABLE", "INDEX", "DATABASE", "SCHEMA", "VIEW", "SEQUENCE"} {
					if tokens[1].Is(object) {
						command += " " + object
						break
					}
				}
			}
			if !slices.Contains(operations, command) {
				operations = append(operations, command)
			}
		}
	}
	if !parsed {
		return -1, "", lexicalError
	}
	return kindID, strings.Join(operations, " / "), nil
}

// SQLChangeObjects provides display hints only. Do not return SQL literals,
// account names, function bodies, or use inferred targets for authorization.
func SQLChangeObjects(kind, text string) []string {
	options := sqltext.Options{Dialect: sqltext.MySQL}
	if kind == "postgres" {
		options.Dialect = sqltext.Postgres
	}
	stmts, err := sqltext.Split(text, options)
	if err != nil {
		return nil
	}
	var out []string
	for _, stmt := range stmts {
		t, err := sqltext.Scan(stmt, options)
		if err != nil || len(t) < 2 {
			continue
		}
		targets := sqltext.TargetTables(t)
		switch sqltext.Command(t) {
		case "CREATE", "DROP", "ALTER", "TRUNCATE", "RENAME":
			i := 1
			if t[i].Is("TEMPORARY") || t[i].Is("TEMP") || t[i].Is("UNIQUE") {
				i++
			}
			if i >= len(t) {
				continue
			}
			if t[i].Is("TABLE") || t[i].Is("INDEX") || t[i].Is("VIEW") || t[i].Is("DATABASE") || t[i].Is("SCHEMA") || t[i].Is("SEQUENCE") {
				i++
			} else if !t[0].Is("TRUNCATE") {
				continue
			}
			for i < len(t) && (t[i].Is("IF") || t[i].Is("NOT") || t[i].Is("EXISTS") || t[i].Is("ONLY")) {
				i++
			}
			if table, _ := sqltext.TableAt(t, i); table != nil {
				targets = append(targets, *table)
			}
		}
		for _, target := range targets {
			name := target.Name
			if target.Schema != "" {
				name = target.Schema + "." + name
			}
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
			if len(out) >= 9 {
				return out
			}
		}
	}
	return out
}
