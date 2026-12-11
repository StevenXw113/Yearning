package server

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"engine/internal/sqlcheck"
	"engine/internal/sqltext"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/pingcap/tidb/pkg/parser/ast"
	pmysql "github.com/pingcap/tidb/pkg/parser/mysql"
)

// MySQL defers some DDL default checks until execution, after PREPARE succeeds.
func validateMySQLTimestampDefaults(ctx context.Context, conn *sql.Conn, text string, options sqltext.Options) error {
	tokens, err := sqltext.Scan(text, options)
	if err != nil {
		return err
	}
	command := sqltext.Command(tokens)
	if (command != "CREATE" && command != "ALTER") || sqlcheck.DDLTable(tokens) == nil || !sqltext.Has(tokens, "TIMESTAMP") || !mysqlHasNullDefault(tokens) {
		return nil
	}
	stmt, err := dorisParse(text, options)
	if err != nil {
		return fmt.Errorf("无法解析 MySQL TIMESTAMP 字段定义，不能确认默认值是否有效")
	}
	var columns []*ast.ColumnDef
	var constraints []*ast.Constraint
	switch node := stmt.(type) {
	case *ast.CreateTableStmt:
		columns = node.Cols
		constraints = node.Constraints
	case *ast.AlterTableStmt:
		for _, spec := range node.Specs {
			columns = append(columns, spec.NewColumns...)
			if spec.Constraint != nil {
				constraints = append(constraints, spec.Constraint)
			}
		}
	}
	primaryColumns := make(map[string]bool)
	for _, constraint := range constraints {
		if constraint.Tp == ast.ConstraintPrimaryKey {
			for _, key := range constraint.Keys {
				if key.Column != nil {
					primaryColumns[strings.ToLower(key.Column.Name.O)] = true
				}
			}
		}
	}
	var explicitDefaults sql.NullBool
	for _, column := range columns {
		if column.Tp.GetType() != pmysql.TypeTimestamp {
			continue
		}
		nullable, notNull, defaultNull := false, false, false
		for _, option := range column.Options {
			switch option.Tp {
			case ast.ColumnOptionNull:
				nullable = true
			case ast.ColumnOptionNotNull, ast.ColumnOptionPrimaryKey:
				notNull = true
			case ast.ColumnOptionDefaultValue:
				value, literal := option.Expr.(ast.ValueExpr)
				defaultNull = literal && value.GetValue() == nil
			}
		}
		primary := primaryColumns[strings.ToLower(column.Name.Name.O)]
		if !defaultNull || nullable && !notNull && !primary {
			continue
		}
		invalidPrimary := func() error {
			return &mysql.MySQLError{Number: 1171, SQLState: [5]byte{'4', '2', '0', '0', '0'}, Message: "All parts of a PRIMARY KEY must be NOT NULL; if you need NULL in a key, use UNIQUE instead"}
		}
		if primary && nullable && !notNull {
			return invalidPrimary()
		}
		reason := "TIMESTAMP NOT NULL 不允许 DEFAULT NULL"
		if !notNull {
			// Read the audit connection's effective setting; never infer it from a global value or version.
			if !explicitDefaults.Valid {
				if err := conn.QueryRowContext(ctx, "SELECT @@SESSION.explicit_defaults_for_timestamp").Scan(&explicitDefaults); err != nil {
					return fmt.Errorf("无法读取会话参数 explicit_defaults_for_timestamp，不能确认 TIMESTAMP 默认值: %w", err)
				}
			}
			if explicitDefaults.Bool {
				if primary {
					return invalidPrimary()
				}
				continue
			}
			reason = "explicit_defaults_for_timestamp=OFF 时，未显式声明 NULL 的 TIMESTAMP 隐含 NOT NULL"
		}
		return &mysql.MySQLError{
			Number:   1067,
			SQLState: [5]byte{'4', '2', '0', '0', '0'},
			Message:  fmt.Sprintf("Invalid default value for '%s': %s；允许空值时请使用 TIMESTAMP NULL DEFAULT NULL", column.Name.Name.O, reason),
		}
	}
	return nil
}

// Only literal NULL (including redundant parentheses) needs this extra check.
func mysqlHasNullDefault(tokens []sqltext.Token) bool {
	for i, token := range tokens {
		if !token.Is("DEFAULT") {
			continue
		}
		j, parentheses := i+1, 0
		for j < len(tokens) && tokens[j].Is("(") {
			parentheses++
			j++
		}
		if j >= len(tokens) || !tokens[j].Is("NULL") {
			continue
		}
		j++
		for parentheses > 0 && j < len(tokens) && tokens[j].Is(")") {
			parentheses--
			j++
		}
		if parentheses == 0 {
			return true
		}
	}
	return false
}
