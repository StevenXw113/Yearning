package server

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"engine/api"
	"engine/internal/dorischeck"
	"engine/internal/sqltext"

	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	pmysql "github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/parser/opcode"
	_ "github.com/pingcap/tidb/pkg/parser/test_driver"
)

func dorisStatementPolicy(text string, tokens []sqltext.Token, mode string) *api.DorisFinding {
	reject := func(id, message string) *api.DorisFinding { f := dorisHit(id, "HIGH", "DENY", message); return &f }
	// Hints can override resource/session controls and are not ordinary comments.
	last := 0
	for _, token := range tokens {
		if strings.Contains(text[last:token.Start], "/*+") {
			return reject("DORIS.COM.008", "普通工单不允许 Hint 覆盖会话或资源控制")
		}
		last = token.End
	}
	if strings.Contains(text[last:], "/*+") {
		return reject("DORIS.COM.008", "普通工单不允许 Hint 覆盖会话或资源控制")
	}
	cmd := sqltext.Command(tokens)
	if strings.EqualFold(mode, "query") && cmd != "SELECT" {
		return reject("DORIS.COM.007", "Doris 查询入口仅支持 SELECT，元数据通过结构查看接口获取")
	}
	switch cmd {
	case "SELECT", "INSERT", "UPDATE", "DELETE", "CREATE", "DROP", "TRUNCATE":
	default:
		return reject("DORIS.COM.007", "该 Doris 语句类型尚未开放；会话、管理、异步任务和外部操作需专门流程")
	}
	for i, token := range tokens {
		if token.Is("OUTFILE") || token.Is("DUMPFILE") || token.Is("EXPORT") || token.Is("LOAD") || token.Is("CATALOG") || token.Is("BROKER") {
			return reject("DORIS.COM.005", "不允许未经登记的外部访问、导入、导出或目的地")
		}
		if token.Is("@") || token.Is("?") {
			return reject("DORIS.COM.008", "普通工单不允许未绑定参数或用户变量")
		}
		if token.Is("OVERWRITE") {
			return reject("DORIS.DML.015", "INSERT OVERWRITE 尚无已验收的范围与恢复控制，请走专项流程")
		}
		if token.Is("PROPERTIES") && i > 0 && cmd != "CREATE" {
			return reject("DORIS.COM.008", "不允许覆盖任务或会话属性")
		}
	}
	return nil
}

func dorisParse(text string, options sqltext.Options) (ast.StmtNode, error) {
	p := parser.New()
	mode := pmysql.SQLMode(0)
	if options.ANSIQuotes {
		mode |= pmysql.ModeANSIQuotes
	}
	if options.NoBackslashEscapes {
		mode |= pmysql.ModeNoBackslashEscapes
	}
	p.SetSQLMode(mode)
	stmt, err := p.ParseOneStmt(text, "", "")
	if err != nil {
		return nil, fmt.Errorf("语句超出当前 Doris 保守语法子集")
	}
	return stmt, nil
}

func dorisDMLSyntax(text, command string, options sqltext.Options) error {
	stmt, err := dorisParse(text, options)
	if err != nil {
		return err
	}
	valid := false
	var where ast.ExprNode
	switch node := stmt.(type) {
	case *ast.InsertStmt:
		valid = command == "INSERT" && !node.IsReplace && !node.IgnoreErr && !node.Setlist && node.Priority == pmysql.NoPriority && len(node.OnDuplicate) == 0 && len(node.PartitionNames) == 0
	case *ast.UpdateStmt:
		valid = command == "UPDATE" && !node.IgnoreErr && node.Priority == pmysql.NoPriority && !node.MultipleTable && node.Order == nil && node.Limit == nil && node.With == nil
		where = node.Where
	case *ast.DeleteStmt:
		valid = command == "DELETE" && !node.IgnoreErr && !node.Quick && node.Priority == pmysql.NoPriority && !node.IsMultiTable && node.Order == nil && node.Limit == nil && node.With == nil
		where = node.Where
	}
	if !valid {
		return fmt.Errorf("未支持的 Doris 写入语法")
	}
	if command == "UPDATE" || command == "DELETE" {
		if where == nil {
			return fmt.Errorf("UPDATE/DELETE 必须具有有效 WHERE 范围条件")
		}
		if yes, known := dorisTruth(where); known && yes {
			return fmt.Errorf("UPDATE/DELETE 的 WHERE 条件恒真，不构成有效范围限制")
		}
		v := &dorisColumns{}
		where.Accept(v)
		if len(v.names) == 0 {
			return fmt.Errorf("WHERE 未引用业务列，无法证明有效范围")
		}
		if dorisUnboundedOR(where) {
			return fmt.Errorf("WHERE 的 OR 分支范围无法确认，请去除无业务列的条件")
		}
	}
	return nil
}

func dorisUnboundedOR(expr ast.ExprNode) bool {
	switch e := expr.(type) {
	case *ast.ParenthesesExpr:
		return dorisUnboundedOR(e.Expr)
	case *ast.BinaryOperationExpr:
		if e.Op == opcode.LogicOr {
			for _, branch := range []ast.ExprNode{e.L, e.R} {
				truth, known := dorisTruth(branch)
				v := &dorisColumns{}
				branch.Accept(v)
				if len(v.names) == 0 && !(known && !truth) {
					return true
				}
			}
		}
		return dorisUnboundedOR(e.L) || dorisUnboundedOR(e.R)
	}
	return false
}

func dorisTruth(expr ast.ExprNode) (bool, bool) {
	switch e := expr.(type) {
	case *ast.ParenthesesExpr:
		return dorisTruth(e.Expr)
	case ast.ValueExpr:
		switch n := e.GetValue().(type) {
		case int64:
			return n != 0, true
		case uint64:
			return n != 0, true
		}
	case *ast.BinaryOperationExpr:
		l, lk := dorisTruth(e.L)
		r, rk := dorisTruth(e.R)
		if e.Op == opcode.LogicOr {
			if lk && l || rk && r {
				return true, true
			}
			if lk && rk {
				return l || r, true
			}
		}
		if e.Op == opcode.LogicAnd {
			if lk && !l || rk && !r {
				return false, true
			}
			if lk && rk {
				return l && r, true
			}
		}
		left, lok := e.L.(ast.ValueExpr)
		right, rok := e.R.(ast.ValueExpr)
		if lok && rok {
			if a, ok := left.GetValue().(string); ok {
				if b, ok := right.GetValue().(string); ok && a == b {
					switch e.Op {
					case opcode.EQ, opcode.GE, opcode.LE:
						return true, true
					case opcode.NE, opcode.GT, opcode.LT:
						return false, true
					}
				}
			}
			a, aok := left.GetValue().(int64)
			b, bok := right.GetValue().(int64)
			if aok && bok {
				switch e.Op {
				case opcode.EQ:
					return a == b, true
				case opcode.NE:
					return a != b, true
				case opcode.GE:
					return a >= b, true
				case opcode.LE:
					return a <= b, true
				case opcode.GT:
					return a > b, true
				case opcode.LT:
					return a < b, true
				}
			}
		}
	}
	return false, false
}

type dorisColumns struct{ names []string }

func (v *dorisColumns) Enter(node ast.Node) (ast.Node, bool) {
	if col, ok := node.(*ast.ColumnNameExpr); ok {
		v.names = append(v.names, col.Name.Name.L)
	}
	return node, false
}
func (v *dorisColumns) Leave(node ast.Node) (ast.Node, bool) { return node, true }

func dorisCreateSyntax(text string, t []sqltext.Token, options sqltext.Options) error {
	start := sqltext.Find(t, "TABLE", 0) + 1
	if sqltext.Match(t, start, "IF", "NOT", "EXISTS") {
		start += 3
	}
	table, end := sqltext.TableAt(t, start)
	if table == nil || end >= len(t) || !t[end].Is("(") {
		return fmt.Errorf("建表必须显式声明原生表列定义")
	}
	close := -1
	for i := end + 1; i < len(t); i++ {
		if t[i].Is(")") && t[i].Depth == 0 {
			close = i
			break
		}
	}
	if close < 0 {
		return fmt.Errorf("建表列定义未闭合")
	}
	for _, token := range t[end+1 : close] {
		if token.Is("GENERATED") || token.Is("REFERENCES") || token.Is("CHECK") {
			return fmt.Errorf("生成列、外键及检查表达式尚未完成 Doris 方言验收")
		}
	}
	for i := end + 1; i+1 < close; i++ {
		if t[i].Is("DEFAULT") {
			value := i + 1
			if t[value].Is("+") || t[value].Is("-") {
				value++
			}
			if value >= close {
				return fmt.Errorf("DEFAULT 值不完整")
			}
			if _, ok := sqltext.Literal(t[value]); !ok {
				return fmt.Errorf("DEFAULT 表达式尚未验收，请使用常量默认值")
			}
		}
	}
	base := text[:t[close].End]
	// Aggregate value modifiers are Doris column attributes, not MySQL functions.
	for i := close - 1; i > end; i-- {
		token := t[i]
		if token.Depth == 1 && (token.Is("SUM") || token.Is("REPLACE") || token.Is("REPLACE_IF_NOT_NULL") || token.Is("MIN") || token.Is("MAX") || token.Is("HLL_UNION") || token.Is("BITMAP_UNION")) {
			base = base[:token.Start] + strings.Repeat(" ", token.End-token.Start) + base[token.End:]
		}
	}
	stmt, err := dorisParse(base, options)
	if err != nil {
		return err
	}
	create, ok := stmt.(*ast.CreateTableStmt)
	if !ok {
		return fmt.Errorf("无法解析建表列定义")
	}
	columns := map[string]bool{}
	for _, column := range create.Cols {
		name := column.Name.Name.L
		if columns[name] {
			return fmt.Errorf("建表列名重复")
		}
		columns[name] = true
	}
	seen := map[string]bool{}
	for i := close + 1; i < len(t); {
		clause := strings.ToUpper(t[i].Text)
		if clause == "UNIQUE" || clause == "DUPLICATE" || clause == "AGGREGATE" {
			clause = "KEY"
		}
		if seen[clause] {
			return fmt.Errorf("建表子句重复")
		}
		seen[clause] = true
		switch {
		case t[i].Is("ENGINE"):
			i++
			if i < len(t) && t[i].Is("=") {
				i++
			}
			if i >= len(t) || !t[i].Is("OLAP") {
				return fmt.Errorf("仅开放原生 ENGINE=OLAP 表")
			}
			i++
		case (t[i].Is("UNIQUE") || t[i].Is("DUPLICATE") || t[i].Is("AGGREGATE")) && sqltext.Match(t, i+1, "KEY", "("):
			i += 2
			end := dorisClosing(t, i)
			if end < 0 {
				return fmt.Errorf("KEY 定义无效")
			}
			if err := dorisCreateColumnList(t[i+1:end], columns); err != nil {
				return err
			}
			i = end + 1
		case sqltext.Match(t, i, "DISTRIBUTED", "BY"):
			i += 2
			if i >= len(t) {
				return fmt.Errorf("分桶定义不完整")
			}
			if t[i].Is("RANDOM") {
				i++
			} else if t[i].Is("HASH") && i+1 < len(t) && t[i+1].Is("(") {
				end := dorisClosing(t, i+1)
				if end < 0 {
					return fmt.Errorf("HASH 定义无效")
				}
				if err := dorisCreateColumnList(t[i+2:end], columns); err != nil {
					return err
				}
				i = end + 1
			} else {
				return fmt.Errorf("分桶方式尚未支持")
			}
		case t[i].Is("BUCKETS"):
			if i+1 >= len(t) {
				return fmt.Errorf("BUCKETS 定义不完整")
			}
			if !t[i+1].Is("AUTO") {
				if n, err := strconv.Atoi(t[i+1].Text); err != nil || n <= 0 {
					return fmt.Errorf("BUCKETS 数值无效")
				}
			}
			i += 2
		case t[i].Is("PROPERTIES") && i+1 < len(t) && t[i+1].Is("("):
			end := dorisClosing(t, i+1)
			if end < 0 {
				return fmt.Errorf("PROPERTIES 不完整")
			}
			for _, token := range t[i+2 : end] {
				if token.Literal {
					value := strings.ToLower(token.Text)
					for _, secret := range []string{"password", "secret_key", "access_key", "token"} {
						if strings.Contains(value, secret) {
							return fmt.Errorf("表属性包含凭据或外部访问配置，需凭据引用与专门流程")
						}
					}
				}
			}
			i = end + 1
		case t[i].Is("COMMENT") && i+1 < len(t) && t[i+1].Literal:
			i += 2
		default:
			return fmt.Errorf("建表子句尚未完成审核适配；分区、CTAS、LIKE 和异步任务请使用专项流程")
		}
	}
	return nil
}

func dorisCreateColumnList(tokens []sqltext.Token, columns map[string]bool) error {
	groups := sqltext.Groups(tokens, 1)
	if len(groups) == 0 {
		return fmt.Errorf("KEY/HASH 列清单为空")
	}
	seen := map[string]bool{}
	for _, group := range groups {
		if len(group) != 1 || !sqltext.Identifier(group[0]) {
			return fmt.Errorf("KEY/HASH 仅支持显式列名")
		}
		name := strings.ToLower(sqltext.Name(group[0]))
		if !columns[name] || seen[name] {
			return fmt.Errorf("KEY/HASH 引用了不存在或重复的列")
		}
		seen[name] = true
	}
	return nil
}

func dorisClosing(t []sqltext.Token, start int) int {
	for i := start + 1; i < len(t); i++ {
		if t[i].Is(")") && t[i].Depth == t[start].Depth {
			return i
		}
	}
	return -1
}

func dorisDestructiveSyntax(t []sqltext.Token) error {
	i := 1
	if i < len(t) && t[i].Is("TABLE") {
		i++
	} else {
		return fmt.Errorf("当前仅开放 DROP TABLE/TRUNCATE TABLE")
	}
	if sqltext.Match(t, i, "IF", "EXISTS") {
		i += 2
	}
	table, end := sqltext.TableAt(t, i)
	if table == nil || end != len(t) {
		return fmt.Errorf("分区替换、FORCE 或多对象删除需专项审核")
	}
	return nil
}

func dorisTableModel(ctx context.Context, conn *sql.Conn, schema string, table sqltext.Table, options sqltext.Options) (*dorischeck.CreateTable, error) {
	if table.Schema != "" {
		schema = table.Schema
	}
	if schema == "" {
		return nil, fmt.Errorf("未指定目标库")
	}
	var name, ddl string
	if err := conn.QueryRowContext(ctx, "SHOW CREATE TABLE "+quoteIdent(schema)+"."+quoteIdent(table.Name)).Scan(&name, &ddl); err != nil {
		return nil, err
	}
	model, err := dorischeck.ParseWithOptions(ddl, options)
	if err != nil || model == nil || model.KeyModel == "" {
		return nil, fmt.Errorf("无法取得表模型")
	}
	return model, nil
}

func dorisDMLModel(rec *api.Record, t []sqltext.Token, dml sqltext.DML, model *dorischeck.CreateTable) {
	columns, keys := map[string]bool{}, map[string]bool{}
	for _, col := range model.Columns {
		columns[strings.ToLower(col)] = true
	}
	for _, col := range model.KeyColumns {
		keys[strings.ToLower(col)] = true
	}
	if dml.Command == "INSERT" {
		if len(dml.Columns) == 0 {
			addDorisFinding(rec, dorisHit("DORIS.DML.008", "HIGH", "DENY", "人工 INSERT 必须显式声明目标列"))
			return
		}
		supplied := map[string]bool{}
		for _, col := range dml.Columns {
			col = strings.ToLower(col)
			if !columns[col] || supplied[col] || strings.HasPrefix(col, "__doris_") {
				addDorisFinding(rec, dorisHit("DORIS.DML.016", "HIGH", "DENY", "INSERT 目标列不存在、重复或包含隐藏列"))
				return
			}
			supplied[col] = true
		}
		if len(supplied) < len(columns) {
			addDorisFinding(rec, dorisUnknown("DORIS.DML.009", "CAPABILITY_UNVERIFIED", "部分列写入尚未验收；无法承诺遗漏列保持原值，请显式提供全部列", "DENY"))
			return
		}
		if model.KeyModel == "unique" {
			addDorisFinding(rec, dorisHit("DORIS.DML.007", "HIGH", "REQUIRE_APPROVAL", "Unique Key 写入具有 UPSERT 覆盖语义，需确认目标主键与恢复方案"))
		}
		if model.KeyModel == "aggregate" {
			addDorisFinding(rec, dorisHit("DORIS.DML.012", "HIGH", "REQUIRE_APPROVAL", "Aggregate Key 写入可能重复累加，需确认幂等、去重或补偿方案"))
		}
		if model.KeyModel == "duplicate" {
			addDorisFinding(rec, dorisHit("DORIS.DML.013", "MEDIUM", "WARN", "Duplicate Key 重复提交可产生重复业务记录，请确认幂等要求"))
		}
	}
	if dml.Command == "UPDATE" {
		if model.KeyModel != "unique" {
			addDorisFinding(rec, dorisHit("DORIS.DML.005", "HIGH", "DENY", "当前 UPDATE 适配仅开放 Unique Key 表"))
			return
		}
		if !dml.Single || len(dml.SetColumns) == 0 {
			addDorisFinding(rec, dorisUnknown("DORIS.DML.005", "CAPABILITY_UNVERIFIED", "关联或复杂 UPDATE 尚未验收", "DENY"))
			return
		}
		for _, col := range dml.SetColumns {
			col = strings.ToLower(col)
			if keys[col] || !columns[col] || strings.HasPrefix(col, "__doris_") {
				addDorisFinding(rec, dorisHit("DORIS.DML.005", "HIGH", "DENY", "UPDATE 只能修改已存在的 Value 列，不允许修改 Key 或隐藏列"))
				return
			}
		}
	}
	if dml.Command == "DELETE" && !dml.Single {
		addDorisFinding(rec, dorisUnknown("DORIS.DML.006", "CAPABILITY_UNVERIFIED", "关联 DELETE 尚未完成模型与版本验收", "DENY"))
	}
	if dml.Command == "UPDATE" || dml.Command == "DELETE" {
		where := sqltext.Find(t, "WHERE", 0)
		if where < 0 {
			addDorisFinding(rec, dorisHit("DORIS.DML.001", "CRITICAL", "DENY", "UPDATE/DELETE 缺少 WHERE"))
			return
		}
		for _, token := range t[where+1:] {
			name := strings.ToLower(sqltext.Name(token))
			if strings.HasPrefix(name, "__doris_") {
				addDorisFinding(rec, dorisHit("DORIS.DML.017", "HIGH", "DENY", "不允许访问隐藏删除标记或内部列"))
				return
			}
			if dml.Command == "DELETE" && model.KeyModel == "aggregate" && columns[name] && !keys[name] {
				addDorisFinding(rec, dorisHit("DORIS.DML.006", "HIGH", "DENY", "当前 Aggregate Key DELETE 仅开放 Key 列谓词"))
				return
			}
		}
	}
}
