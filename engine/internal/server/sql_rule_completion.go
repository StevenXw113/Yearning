package server

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"engine/api"
	"engine/internal/sqltext"

	"github.com/pingcap/tidb/pkg/parser/ast"
	pmysql "github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/parser/opcode"
)

type sqlPolicyShape struct {
	primary, auto, indexes map[string]bool
	indexColumns           map[string]map[string]bool
}

// These policies use syntax nodes and actual metadata, never SQL text matches.
func checkAdditionalSQLPolicies(ctx context.Context, conn *sql.Conn, text, schema string, options sqltext.Options, role *api.AuditRole, rec *api.Record, doris bool, batch map[string]*sqlPolicyShape) {
	if role == nil {
		return
	}
	tokens, err := sqltext.Scan(text, options)
	if err != nil {
		return // The caller reports lexical errors.
	}
	command := sqltext.Command(tokens)
	ddl := command == "CREATE" || command == "ALTER" || command == "RENAME"
	dml := command == "INSERT" || command == "REPLACE" || command == "UPDATE" || command == "DELETE"
	if !ddl && !dml && !(role.DdlImplicitTypeConversion && command == "SELECT") {
		return
	}
	if doris && ddl {
		return // Doris DDL uses its own syntax and the shared lexical policies.
	}
	stmt, err := dorisParse(text, options)
	if err != nil {
		if role.DdlCheckColumnNullable || role.DdlPrimaryKeyMust || role.DdlEnableAutoIncrement || role.DdlMaxKey > 0 || role.DdlImplicitTypeConversion || role.DmlSelect || !role.DmlAllowInsertNull || !role.DdlEnableAcrossDbRename || !role.DdlEnableNullIndexName {
			addSQLPolicyFinding(rec, role, "SQLPolicySyntax", "无法完整解析已开启审核规则所需的语法结构", doris)
		}
		return
	}
	hit := func(key, message string) { addSQLPolicyFinding(rec, role, key, message, doris) }
	var columns []*ast.ColumnDef
	var constraints []*ast.Constraint
	var table *ast.TableName
	var specs []*ast.AlterTableSpec
	create := false
	switch node := stmt.(type) {
	case *ast.CreateTableStmt:
		columns, constraints, table, create = node.Cols, node.Constraints, node.Table, true
		if node.ReferTable != nil && (role.DdlPrimaryKeyMust || role.DdlEnableAutoIncrement || role.DdlMaxKey > 0 || role.DdlCheckColumnNullable) {
			hit("SQLPolicySyntax", "CREATE TABLE LIKE 缺少显式目标结构，无法完成已开启的字段及索引检查")
		}
	case *ast.AlterTableStmt:
		table, specs = node.Table, node.Specs
		for _, spec := range specs {
			columns = append(columns, spec.NewColumns...)
			if spec.Constraint != nil {
				constraints = append(constraints, spec.Constraint)
			}
			constraints = append(constraints, spec.NewConstraints...)
			if spec.Tp == ast.AlterTableRenameTable && !role.DdlEnableAcrossDbRename && differentSQLSchema(node.Table, spec.NewTable, schema) {
				hit("DDLEnableAcrossDBRename", "规则集不允许跨库迁移表")
			}
		}
	case *ast.RenameTableStmt:
		for _, pair := range node.TableToTables {
			if !role.DdlEnableAcrossDbRename && differentSQLSchema(pair.OldTable, pair.NewTable, schema) {
				hit("DDLEnableAcrossDBRename", "规则集不允许跨库迁移表")
			}
		}
	case *ast.CreateIndexStmt:
		table = node.Table
		constraints = []*ast.Constraint{{Tp: ast.ConstraintIndex, Name: node.IndexName, Keys: node.IndexPartSpecifications}}
	}
	primary := map[string]bool{}
	auto := map[string]bool{}
	indexes := map[string]bool{}
	indexColumns := map[string]map[string]bool{}
	metadataOK := true
	key := ""
	if table != nil {
		key = sqlSchema(table, schema) + "." + table.Name.O
	}
	shape := batch[key]
	if !create && shape != nil {
		primary, auto, indexes, indexColumns = shape.primary, shape.auto, shape.indexes, shape.indexColumns
	}
	if table != nil && !create && shape == nil && (role.DdlMaxKey > 0 || role.DdlPrimaryKeyMust || role.DdlEnableAutoIncrement) {
		rows, err := conn.QueryContext(ctx, "SELECT COLUMN_NAME,COLUMN_KEY,EXTRA FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=? AND TABLE_NAME=?", sqlSchema(table, schema), table.Name.O)
		if err != nil {
			metadataOK = false
		} else {
			count := 0
			for rows.Next() {
				var name, key, extra string
				if err := rows.Scan(&name, &key, &extra); err != nil {
					metadataOK = false
					break
				}
				count++
				name = strings.ToLower(name)
				if key == "PRI" {
					primary[name] = true
				}
				auto[name] = strings.Contains(strings.ToLower(extra), "auto_increment")
			}
			metadataOK = metadataOK && rows.Err() == nil && count > 0
			rows.Close()
		}
		if role.DdlMaxKey > 0 {
			rows, err := conn.QueryContext(ctx, "SELECT INDEX_NAME,COLUMN_NAME FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=? AND TABLE_NAME=?", sqlSchema(table, schema), table.Name.O)
			if err != nil {
				metadataOK = false
			} else {
				for rows.Next() {
					var name string
					var column sql.NullString
					if err := rows.Scan(&name, &column); err != nil {
						metadataOK = false
						break
					}
					name = strings.ToLower(name)
					indexes[name] = true
					if indexColumns[name] == nil {
						indexColumns[name] = map[string]bool{}
					}
					indexColumns[name][strings.ToLower(column.String)] = true
				}
				metadataOK = metadataOK && rows.Err() == nil
				rows.Close()
			}
		}
		if !metadataOK {
			for key, enabled := range map[string]bool{"DDLMaxKey": role.DdlMaxKey > 0, "DDLPrimaryKeyMust": role.DdlPrimaryKeyMust, "DDLEnableAutoIncrement": role.DdlEnableAutoIncrement} {
				if enabled {
					hit(key, "无法读取现有字段或索引，不能确认变更后的表结构")
				}
			}
		}
	}
	for _, spec := range specs {
		switch spec.Tp {
		case ast.AlterTableDropPrimaryKey:
			primary = map[string]bool{}
			delete(indexes, "primary")
		case ast.AlterTableDropIndex:
			delete(indexes, strings.ToLower(spec.Name))
		case ast.AlterTableRenameIndex:
			delete(indexes, spec.FromKey.L)
			indexes[spec.ToKey.L] = true
			indexColumns[spec.ToKey.L] = indexColumns[spec.FromKey.L]
			delete(indexColumns, spec.FromKey.L)
		case ast.AlterTableDropColumn:
			delete(primary, spec.OldColumnName.Name.L)
			delete(auto, spec.OldColumnName.Name.L)
			for name, parts := range indexColumns {
				delete(parts, spec.OldColumnName.Name.L)
				if len(parts) == 0 {
					delete(indexes, name)
					delete(indexColumns, name)
				}
			}
		case ast.AlterTableChangeColumn, ast.AlterTableRenameColumn:
			old := spec.OldColumnName.Name.L
			name := ""
			if spec.NewColumnName != nil {
				name = spec.NewColumnName.Name.L
			}
			if len(spec.NewColumns) > 0 {
				name = spec.NewColumns[0].Name.Name.L
			}
			for _, parts := range indexColumns {
				if parts[old] {
					delete(parts, old)
					parts[name] = true
				}
			}
			if primary[old] {
				delete(primary, old)
				primary[name] = true
			}
			if auto[old] {
				delete(auto, old)
				auto[name] = true
			}
		}
	}
	for _, constraint := range constraints {
		if constraint.Tp == ast.ConstraintPrimaryKey {
			primary = map[string]bool{}
			for _, key := range constraint.Keys {
				if key.Column != nil {
					primary[key.Column.Name.L] = true
				}
			}
		}
	}
	for _, col := range columns {
		name := col.Name.Name.L
		auto[name] = false
		for _, opt := range col.Options {
			if opt.Tp == ast.ColumnOptionPrimaryKey {
				primary[name] = true
				indexes["primary"] = true
				indexColumns["primary"] = map[string]bool{name: true}
			}
			if opt.Tp == ast.ColumnOptionAutoIncrement {
				auto[name] = true
			}
			if opt.Tp == ast.ColumnOptionUniqKey {
				indexes["column:"+name] = true
				indexColumns["column:"+name] = map[string]bool{name: true}
				if !role.DdlEnableNullIndexName {
					hit("DDLEnableNullIndexName", "列级 UNIQUE 未显式命名索引，请使用带名称的 UNIQUE KEY")
				}
			}
		}
	}
	for _, col := range columns {
		if role.DdlCheckColumnNullable && col.Tp.GetType() != pmysql.TypeTimestamp && !primary[col.Name.Name.L] {
			notNull := false
			for _, opt := range col.Options {
				if opt.Tp == ast.ColumnOptionNotNull {
					notNull = true
				}
			}
			if !notNull {
				hit("DDLCheckColumnNullable", "字段 "+col.Name.Name.O+" 必须声明 NOT NULL")
			}
		}
	}
	for i, constraint := range constraints {
		if !sqlIndexConstraint(constraint.Tp) {
			continue
		}
		name := strings.ToLower(constraint.Name)
		if constraint.Tp == ast.ConstraintPrimaryKey {
			name = "primary"
		}
		if name == "" {
			if !role.DdlEnableNullIndexName {
				hit("DDLEnableNullIndexName", "索引必须显式命名")
			}
			name = fmt.Sprintf("unnamed:%d", i)
		}
		indexes[name] = true
		indexColumns[name] = map[string]bool{}
		for _, part := range constraint.Keys {
			if part.Column != nil {
				indexColumns[name][part.Column.Name.L] = true
			} else {
				indexColumns[name][""] = true
			}
		}
	}
	if table != nil && metadataOK {
		if role.DdlPrimaryKeyMust && (len(primary) != 1 || !primary["id"]) {
			hit("DDLPrimaryKeyMust", "主键必须为单列 id")
		}
		if role.DdlEnableAutoIncrement {
			valid := len(primary) == 1
			for name := range primary {
				valid = valid && auto[name]
			}
			if !valid {
				hit("DDLEnableAutoIncrement", "主键必须为单列 AUTO_INCREMENT")
			}
		}
		if role.DdlMaxKey > 0 && len(indexes) > int(role.DdlMaxKey) {
			hit("DDLMaxKey", fmt.Sprintf("变更后索引数量 %d 超过上限 %d（含主键）", len(indexes), role.DdlMaxKey))
		}
	}
	if table != nil && metadataOK && batch != nil {
		batch[key] = &sqlPolicyShape{primary: primary, auto: auto, indexes: indexes, indexColumns: indexColumns}
		for _, spec := range specs {
			if spec.Tp == ast.AlterTableRenameTable {
				batch[sqlSchema(spec.NewTable, schema)+"."+spec.NewTable.Name.O] = batch[key]
				delete(batch, key)
			}
		}
	}
	if dml {
		v := &sqlWriteFacts{insert: command == "INSERT" || command == "REPLACE"}
		stmt.Accept(v)
		if role.DmlSelect && v.hasSelect {
			hit("DMLSelect", "写入语句包含 SELECT 或子查询")
		}
		if !role.DmlAllowInsertNull && v.insertNull {
			hit("DMLAllowInsertNull", "规则集不允许显式插入 NULL")
		}
	}
	if role.DdlImplicitTypeConversion && (dml || command == "SELECT") {
		checkSQLConversions(ctx, conn, stmt, schema, hit)
	}
}

func sqlSchema(table *ast.TableName, schema string) string {
	if table.Schema.O != "" {
		return table.Schema.O
	}
	return schema
}
func differentSQLSchema(old, next *ast.TableName, schema string) bool {
	return old != nil && next != nil && sqlSchema(old, schema) != sqlSchema(next, schema)
}
func sqlIndexConstraint(tp ast.ConstraintType) bool {
	switch tp {
	case ast.ConstraintPrimaryKey, ast.ConstraintKey, ast.ConstraintIndex, ast.ConstraintUniq, ast.ConstraintUniqKey, ast.ConstraintUniqIndex, ast.ConstraintFulltext:
		return true
	}
	return false
}

func addSQLPolicyFinding(rec *api.Record, role *api.AuditRole, key, message string, doris bool) {
	level, status, action := uint32(1), "审核不通过", "DENY"
	switch ruleLevel(role, key) {
	case ruleLevelWarn:
		level, status, action = 2, "警告", "WARN"
	case ruleLevelObserve:
		level, status, action = 3, "观察", "OBSERVE"
	}
	if doris {
		addDorisFinding(rec, dorisHit(key, "MEDIUM", action, message))
		return
	}
	if rec.Error != "" {
		rec.Error += "；"
	}
	rec.Error += "[" + key + "] " + message
	rec.RuleIDs = append(rec.RuleIDs, key)
	if rec.RuleID == "" {
		rec.RuleID = key
	}
	if rec.Level == 0 || rec.Level > level {
		rec.Level, rec.Status = level, status
	}
}

type sqlWriteFacts struct{ insert, hasSelect, insertNull bool }

func (v *sqlWriteFacts) Enter(node ast.Node) (ast.Node, bool) {
	switch n := node.(type) {
	case *ast.SelectStmt:
		v.hasSelect = true
	case *ast.SelectField:
		if v.insert && sqlExplicitNull(n.Expr) {
			v.insertNull = true
		}
	case *ast.InsertStmt:
		for _, row := range n.Lists {
			for _, expr := range row {
				if sqlExplicitNull(expr) {
					v.insertNull = true
				}
			}
		}
	case *ast.Assignment:
		if v.insert && sqlExplicitNull(n.Expr) {
			v.insertNull = true
		}
	}
	return node, false
}
func (v *sqlWriteFacts) Leave(node ast.Node) (ast.Node, bool) {
	return node, true
}
func sqlExplicitNull(expr ast.ExprNode) bool {
	switch e := expr.(type) {
	case ast.ValueExpr:
		return e.GetValue() == nil
	case *ast.ParenthesesExpr:
		return sqlExplicitNull(e.Expr)
	case *ast.FuncCastExpr:
		return sqlExplicitNull(e.Expr)
	}
	return false
}

type sqlConversionChecker struct {
	inspect bool
	columns map[string]string
	tables  map[string]*ast.TableName
	aliases map[string]string
	hit     func(string, string)
}

func checkSQLConversions(ctx context.Context, conn *sql.Conn, stmt ast.StmtNode, schema string, hit func(string, string)) {
	v := &sqlConversionChecker{columns: map[string]string{}, tables: map[string]*ast.TableName{}, aliases: map[string]string{}, hit: hit}
	stmt.Accept(v)
	for key, table := range v.tables {
		rows, err := conn.QueryContext(ctx, "SELECT COLUMN_NAME,DATA_TYPE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=? AND TABLE_NAME=?", sqlSchema(table, schema), table.Name.O)
		if err != nil {
			hit("DDLImplicitTypeConversion", "字段类型元数据不可用，无法核实隐式转换")
			return
		}
		count := 0
		for rows.Next() {
			var name, typ string
			if err := rows.Scan(&name, &typ); err != nil {
				rows.Close()
				hit("DDLImplicitTypeConversion", "字段类型读取失败")
				return
			}
			count++
			v.columns[key+"."+strings.ToLower(name)] = sqlTypeFamily(typ)
		}
		err = rows.Err()
		rows.Close()
		if err != nil || count == 0 {
			hit("DDLImplicitTypeConversion", "对象字段类型未知，无法核实隐式转换")
			return
		}
	}
	v.hit = hit
	v.inspect = true
	stmt.Accept(v)
	if insert, ok := stmt.(*ast.InsertStmt); ok {
		if len(insert.Columns) == 0 || insert.Select != nil {
			hit("DDLImplicitTypeConversion", "插入类型映射无法完整核实，请显式列出目标列并对输入做 CAST")
			return
		}
		for _, row := range insert.Lists {
			for i, expr := range row {
				if i < len(insert.Columns) {
					v.compare(v.columnType(insert.Columns[i]), v.exprType(expr))
				}
			}
		}
	}
}

func (v *sqlConversionChecker) Enter(node ast.Node) (ast.Node, bool) {
	switch n := node.(type) {
	case *ast.TableName:
		v.tables[n.Schema.L+"."+n.Name.L] = n
	case *ast.TableSource:
		if table, ok := n.Source.(*ast.TableName); ok && n.AsName.L != "" {
			v.aliases[n.AsName.L] = table.Schema.L + "." + table.Name.L
		}
	case *ast.BinaryOperationExpr:
		if !v.inspect {
			break
		}
		switch n.Op {
		case opcode.EQ, opcode.NE, opcode.LT, opcode.LE, opcode.GT, opcode.GE, opcode.NullEQ:
			v.compare(v.exprType(n.L), v.exprType(n.R))
		}
	case *ast.BetweenExpr:
		if v.inspect {
			v.compare(v.exprType(n.Expr), v.exprType(n.Left))
			v.compare(v.exprType(n.Expr), v.exprType(n.Right))
		}
	case *ast.PatternInExpr:
		if v.inspect {
			for _, expr := range n.List {
				v.compare(v.exprType(n.Expr), v.exprType(expr))
			}
		}
	case *ast.Assignment:
		if v.inspect {
			v.compare(v.columnType(n.Column), v.exprType(n.Expr))
		}
	}
	return node, false
}
func (v *sqlConversionChecker) Leave(node ast.Node) (ast.Node, bool) { return node, true }
func (v *sqlConversionChecker) columnType(col *ast.ColumnName) string {
	if col.Table.L != "" {
		if key := v.aliases[col.Table.L]; key != "" {
			return v.columns[key+"."+col.Name.L]
		}
	}
	found := ""
	for key, table := range v.tables {
		if col.Table.L != "" && table.Name.L != col.Table.L || col.Schema.L != "" && table.Schema.L != col.Schema.L {
			continue
		}
		if typ, ok := v.columns[key+"."+col.Name.L]; ok {
			if found != "" {
				return ""
			}
			found = typ
		}
	}
	return found
}
func (v *sqlConversionChecker) exprType(expr ast.ExprNode) string {
	switch e := expr.(type) {
	case ast.ValueExpr:
		if e.GetValue() == nil {
			return "null"
		}
		return sqlTypeFamily(e.GetType().String())
	case *ast.ColumnNameExpr:
		return v.columnType(e.Name)
	case *ast.ParenthesesExpr:
		return v.exprType(e.Expr)
	case *ast.UnaryOperationExpr:
		return v.exprType(e.V)
	case *ast.FuncCastExpr:
		return sqlTypeFamily(e.Tp.String())
	}
	return ""
}
func (v *sqlConversionChecker) compare(left, right string) {
	if left == "null" || right == "null" {
		return
	}
	if left == "" || right == "" {
		v.hit("DDLImplicitTypeConversion", "表达式类型或作用域无法完整核实，请使用显式 CAST")
		return
	}
	if left != right {
		v.hit("DDLImplicitTypeConversion", "检测到 "+left+" 与 "+right+" 之间的隐式类型转换，请使用显式 CAST")
	}
}
func sqlTypeFamily(typ string) string {
	typ = strings.ToLower(typ)
	if i := strings.IndexAny(typ, "( "); i >= 0 {
		typ = typ[:i]
	}
	switch typ {
	case "tinyint", "smallint", "mediumint", "int", "integer", "bigint", "largeint", "decimal", "numeric", "float", "double", "real", "boolean", "bool", "year":
		return "number"
	case "char", "varchar", "string", "text", "tinytext", "mediumtext", "longtext", "enum", "set":
		return "string"
	case "date", "datetime", "datetimev2", "datev2", "timestamp", "time":
		return "temporal"
	case "binary", "varbinary", "blob", "tinyblob", "mediumblob", "longblob":
		return "binary"
	case "json", "jsonb":
		return "json"
	}
	return ""
}
