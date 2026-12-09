package assistant

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"Yearning-go/src/lib/dbengine"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/format"
	_ "github.com/pingcap/tidb/pkg/parser/test_driver"
)

var credentialPattern = regexp.MustCompile(`(?i)(sk-[a-z0-9_-]{8,}|(?:password|passwd|api[_ -]?key|secret|密码)["'\x60]?\s*[:=：]\s*\S+|[a-z][a-z0-9+.-]*://[^\s/]+:[^\s@]+@|@tcp\(|(?:postgres|mysql)://)`)

func credentialCheck(text string) error {
	if credentialPattern.MatchString(text) {
		return fail(6003)
	}
	return nil
}

func parseSQL(sql string) (ast.StmtNode, error) {
	if len(sql) > 32000 {
		return nil, fail(6006)
	}
	n, err := parser.New().ParseOneStmt(sql, "utf8mb4", "utf8mb4_bin")
	if err != nil {
		return nil, fail(6004)
	}
	if err := checkRoot(n); err != nil {
		return nil, err
	}
	credentials := &credentialSQLVisitor{}
	n.Accept(credentials)
	if credentials.found {
		return nil, fail(6003)
	}
	return n, nil
}

type credentialSQLVisitor struct{ found bool }

func (v *credentialSQLVisitor) Enter(n ast.Node) (ast.Node, bool) {
	switch n.(type) {
	case *ast.BinaryOperationExpr, *ast.BetweenExpr, *ast.PatternInExpr, *ast.PatternLikeOrIlikeExpr:
		columns := &columnCollector{}
		n.Accept(columns)
		for _, column := range columns.columns {
			parts := strings.Split(column, ".")
			if isCredentialColumn(parts[len(parts)-1]) {
				v.found = true
			}
		}
	}
	return n, v.found
}
func (v *credentialSQLVisitor) Leave(n ast.Node) (ast.Node, bool) { return n, !v.found }
func checkRoot(n ast.StmtNode) error {
	switch s := n.(type) {
	case *ast.SelectStmt:
		if s.Kind != ast.SelectStmtKindSelect || s.SelectStmtOpts == nil || s.SelectIntoOpt != nil || s.LockInfo != nil || s.With != nil || len(s.TableHints) > 0 || len(s.WindowSpecs) > 0 {
			return fail(6004)
		}
	case *ast.InsertStmt:
		if s.IsReplace || s.IgnoreErr || s.Select != nil || len(s.OnDuplicate) > 0 || len(s.PartitionNames) > 0 || len(s.TableHints) > 0 {
			return fail(6004)
		}
	case *ast.UpdateStmt:
		if s.Where == nil || s.MultipleTable || s.With != nil || s.IgnoreErr || len(s.TableHints) > 0 {
			return fail(6004)
		}
	case *ast.DeleteStmt:
		if s.Where == nil || s.IsMultiTable || s.With != nil || len(s.TableHints) > 0 {
			return fail(6004)
		}
	case *ast.CreateIndexStmt:
		if s.IndexOption != nil && (!s.IndexOption.IsEmpty() || s.IndexOption.AddColumnarReplicaOnDemand != 0) || s.LockAlg != nil || s.IfNotExists || s.KeyType != ast.IndexKeyTypeNone {
			return fail(6004)
		}
		s.IndexOption = nil
	default:
		return fail(6001)
	}
	return nil
}
func sqlOperation(n ast.StmtNode) string {
	switch n.(type) {
	case *ast.SelectStmt:
		return "select"
	case *ast.InsertStmt:
		return "insert"
	case *ast.UpdateStmt:
		return "update"
	case *ast.DeleteStmt:
		return "delete"
	default:
		return "ddl"
	}
}
func restoreSQL(n ast.Node) (string, error) {
	return restoreSQLDialect(n, "mysql")
}

// Mapper validation mutates its AST; render a fresh parse of restored SQL.
func normalizeSQLDialect(text, dialect string) (string, error) {
	node, err := parseSQL(text)
	if err != nil {
		return "", err
	}
	return restoreSQLDialect(node, dialect)
}

func restoreSQLDialect(n ast.Node, dialect string) (string, error) {
	flags := format.DefaultRestoreFlags
	if dialect == "doris" {
		flags |= format.RestoreStringWithoutCharset
	}
	var out strings.Builder
	if err := n.Restore(format.NewRestoreCtx(flags, &out)); err != nil {
		return "", fail(6004)
	}
	return out.String(), nil
}

type discovery struct {
	schema  string
	tables  []string
	err     error
	aliases map[string]string
}

func (d *discovery) Enter(n ast.Node) (ast.Node, bool) {
	switch x := n.(type) {
	case *ast.TableName:
		if x.Schema.O != "" && !strings.EqualFold(x.Schema.O, d.schema) {
			d.err = fail(6002)
		}
		if !slices.Contains(d.tables, x.Name.O) {
			d.tables = append(d.tables, x.Name.O)
		}
	case *ast.TableSource:
		if x.AsName.O != "" {
			if t, ok := x.Source.(*ast.TableName); ok {
				d.aliases[strings.ToLower(x.AsName.O)] = t.Name.O
			} else {
				d.err = fail(6004)
			}
		}
	}
	return n, false
}
func (d *discovery) Leave(n ast.Node) (ast.Node, bool) { return n, d.err == nil }
func discoverSQL(n ast.StmtNode, schema string) (*discovery, error) {
	d := &discovery{schema: schema, aliases: map[string]string{}}
	_, ok := n.Accept(d)
	if !ok || d.err != nil {
		return nil, d.err
	}
	if len(d.tables) == 0 || len(d.tables) > 12 {
		return nil, fail(6004)
	}
	return d, nil
}

// Mappings only live in this request. Every identifier and value is restored as
// an AST node; model text is never used as a string replacement template.
type runMapper struct {
	schema                            string
	meta                              []tableMetadata
	anonymous                         bool
	reverse                           bool
	err                               error
	tables, columns, aliases, indexes map[string]string
	aliasTable                        map[string]string
	values                            map[string]ast.ValueExpr
	used                              map[string]int
	expected                          map[string]int
	structural                        map[ast.Node]bool
	allowedNumbers                    map[string]bool
	originalNames                     map[string]string
	anchors                           map[string]string
}

func newMapper(schema string, meta []tableMetadata, d *discovery, anonymous bool) *runMapper {
	m := &runMapper{schema: schema, meta: meta, anonymous: anonymous, tables: map[string]string{}, columns: map[string]string{}, aliases: map[string]string{}, indexes: map[string]string{}, aliasTable: d.aliases, values: map[string]ast.ValueExpr{}, used: map[string]int{}, expected: map[string]int{}, structural: map[ast.Node]bool{}, allowedNumbers: map[string]bool{"0": true, "1": true, "100": true}}
	m.originalNames = map[string]string{}
	for _, t := range meta {
		key := strings.ToLower(t.Name)
		if previous, ok := m.tables[key]; ok && m.originalNames[previous] != t.Name {
			m.err = fail(6004)
		}
		m.tables[key] = fmt.Sprintf("table_%d", len(m.tables)+1)
		m.originalNames[m.tables[key]] = t.Name
		for _, f := range t.Fields {
			key := strings.ToLower(f.Field)
			if _, ok := m.columns[key]; !ok {
				m.columns[key] = fmt.Sprintf("column_%d", len(m.columns)+1)
				m.originalNames[m.columns[key]] = f.Field
			}
		}
		for _, i := range t.Indexes {
			key := strings.ToLower(i.IndexName)
			if _, ok := m.indexes[key]; !ok {
				m.indexes[key] = fmt.Sprintf("index_%d", len(m.indexes)+1)
				m.originalNames[m.indexes[key]] = i.IndexName
			}
		}
	}
	keys := make([]string, 0, len(d.aliases))
	for k := range d.aliases {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		m.aliases[k] = fmt.Sprintf("alias_%d", len(m.aliases)+1)
		m.originalNames[m.aliases[k]] = k
	}
	return m
}
func (m *runMapper) name(names map[string]string, s string) string {
	if s == "" {
		return ""
	}
	if !m.reverse {
		v, ok := names[strings.ToLower(s)]
		if !ok {
			m.err = fail(6004)
			return s
		}
		if m.anonymous {
			return v
		}
		return s
	}
	if !m.anonymous {
		if _, ok := names[strings.ToLower(s)]; !ok {
			m.err = fail(6004)
		}
		return s
	}
	for k, v := range names {
		if s == v {
			if original, ok := m.originalNames[v]; ok {
				return original
			}
			return k
		}
	}
	m.err = fail(6004)
	return s
}
func (m *runMapper) sname(s string) string {
	if s == "" {
		return ""
	}
	expected := m.schema
	if m.reverse && m.anonymous {
		expected = "schema_1"
	}
	if !strings.EqualFold(s, expected) {
		m.err = fail(6004)
	}
	if m.reverse {
		return m.schema
	}
	if m.anonymous {
		return "schema_1"
	}
	return s
}
func (m *runMapper) tname(s string) string {
	if s == "" {
		return ""
	}
	names := m.tables
	for k, v := range m.aliases {
		if strings.EqualFold(k, s) || m.reverse && m.anonymous && s == v {
			names = m.aliases
			break
		}
	}
	return m.name(names, s)
}
func (m *runMapper) columnAllowed(table, column string) bool {
	if table == "" {
		_, ok := m.columns[strings.ToLower(column)]
		return ok
	}
	if t, ok := m.aliasTable[strings.ToLower(table)]; ok {
		table = t
	}
	for _, t := range m.meta {
		if strings.EqualFold(t.Name, table) {
			for _, f := range t.Fields {
				if strings.EqualFold(f.Field, column) {
					return true
				}
			}
		}
	}
	return false
}

var safeFunctions = map[string]bool{"abs": true, "ceil": true, "ceiling": true, "floor": true, "round": true, "coalesce": true, "ifnull": true, "nullif": true, "lower": true, "upper": true, "length": true, "char_length": true, "concat": true, "substring": true, "substr": true, "date": true, "year": true, "month": true, "day": true, "now": true, "current_timestamp": true}

func (m *runMapper) Enter(n ast.Node) (ast.Node, bool) {
	if m.err != nil {
		return n, true
	}
	switch x := n.(type) {
	case ast.ValueExpr:
		if x.GetValue() == nil {
			return n, true
		}
		if value, ok := x.GetValue().(string); ok && strings.ContainsAny(value, "\\\x00") {
			m.err = fail(6004)
			return n, true
		}
		if !m.reverse {
			if m.structural[n] {
				s, _ := restoreSQL(n)
				m.allowedNumbers[s] = true
				return n, true
			}
			kind := "str"
			switch x.GetValue().(type) {
			case nil:
				kind = "null"
			case int64, uint64, int, uint, float64, float32:
				kind = "num"
			}
			key := fmt.Sprintf("__val_%s_%d__", kind, len(m.values)+1)
			m.values[key] = x
			m.expected[key]++
			return ast.NewValueExpr(key, "utf8mb4", "utf8mb4_bin"), true
		}
		if key, ok := x.GetValue().(string); ok {
			if original, bound := m.values[key]; bound {
				m.used[key]++
				return original, true
			}
		}
		v, _ := restoreSQL(n)
		if !m.structural[n] || !m.allowedNumbers[v] {
			m.err = fail(6004)
		}
		return n, true
	case *ast.TableName:
		if len(x.PartitionNames) > 0 || len(x.IndexHints) > 0 || x.AsOf != nil || x.TableSample != nil {
			m.err = fail(6004)
		}
		x.Schema = ast.NewCIStr(m.sname(x.Schema.O))
		x.Name = ast.NewCIStr(m.name(m.tables, x.Name.O))
	case *ast.ColumnName:
		if !m.reverse && !m.columnAllowed(x.Table.O, x.Name.O) {
			m.err = fail(6004)
		}
		x.Schema = ast.NewCIStr(m.sname(x.Schema.O))
		x.Table = ast.NewCIStr(m.tname(x.Table.O))
		x.Name = ast.NewCIStr(m.name(m.columns, x.Name.O))
		if m.reverse && !m.columnAllowed(x.Table.O, x.Name.O) {
			m.err = fail(6004)
		}
	case *ast.TableSource:
		if x.Lateral || len(x.ColumnNames) > 0 {
			m.err = fail(6004)
		}
		switch x.Source.(type) {
		case *ast.TableName, *ast.Join:
		default:
			m.err = fail(6004)
		}
		x.AsName = ast.NewCIStr(m.name(m.aliases, x.AsName.O))
	case *ast.SelectField:
		if x.AsName.O != "" {
			if !m.reverse {
				key := strings.ToLower(x.AsName.O)
				if _, ok := m.aliases[key]; !ok {
					m.aliases[key] = fmt.Sprintf("alias_%d", len(m.aliases)+1)
				}
			}
			x.AsName = ast.NewCIStr(m.name(m.aliases, x.AsName.O))
		}
		if x.WildCard != nil {
			x.WildCard.Schema = ast.NewCIStr(m.sname(x.WildCard.Schema.O))
			x.WildCard.Table = ast.NewCIStr(m.tname(x.WildCard.Table.O))
		}
	case *ast.Limit:
		for _, v := range []ast.ExprNode{x.Count, x.Offset} {
			if v == nil {
				continue
			}
			literal, ok := v.(ast.ValueExpr)
			if !ok {
				m.err = fail(6004)
				continue
			}
			s, _ := restoreSQL(literal)
			i, err := strconv.ParseUint(s, 10, 64)
			if err != nil || i > 10000 {
				m.err = fail(6004)
			}
			m.structural[v] = true
			if !m.reverse {
				m.allowedNumbers[s] = true
			}
		}
	case *ast.FuncCallExpr:
		if x.Schema.O != "" || !safeFunctions[strings.ToLower(x.FnName.O)] {
			m.err = fail(6004)
		}
	case *ast.AggregateFuncExpr:
		if !slices.Contains([]string{"count", "sum", "avg", "min", "max"}, strings.ToLower(x.F)) {
			m.err = fail(6004)
		}
	case *ast.CreateIndexStmt:
		if !m.reverse {
			key := strings.ToLower(x.IndexName)
			if _, ok := m.indexes[key]; !ok {
				m.indexes[key] = fmt.Sprintf("index_%d", len(m.indexes)+1)
				m.originalNames[m.indexes[key]] = x.IndexName
			}
		}
		x.IndexName = m.name(m.indexes, x.IndexName)
	case *ast.SelectStmt:
		if err := checkRoot(x); err != nil {
			m.err = err
		}
	case *ast.PatternLikeOrIlikeExpr:
		if !x.IsLike || x.EscapeExplicit {
			// ESCAPE is stored as a raw byte outside ValueExpr traversal.
			m.err = fail(6004)
		}
	case *ast.InsertStmt, *ast.UpdateStmt, *ast.DeleteStmt,
		*ast.TableRefsClause, *ast.Join, *ast.OnCondition, *ast.FieldList, *ast.ColumnNameExpr,
		*ast.BinaryOperationExpr, *ast.UnaryOperationExpr, *ast.ParenthesesExpr, *ast.BetweenExpr,
		*ast.PatternInExpr, *ast.IsNullExpr, *ast.IsTruthExpr,
		*ast.GroupByClause, *ast.HavingClause, *ast.OrderByClause, *ast.ByItem, *ast.Assignment,
		*ast.CaseExpr, *ast.WhenClause, *ast.RowExpr, *ast.IndexPartSpecification:
	default:
		m.err = fail(6004)
	}
	return n, false
}
func (m *runMapper) Leave(n ast.Node) (ast.Node, bool) { return n, m.err == nil }
func (m *runMapper) encode(n ast.StmtNode) (string, error) {
	mapped, ok := n.Accept(m)
	if !ok || m.err != nil {
		return "", fail(6004)
	}
	m.anchors = bindingAnchors(mapped)
	return restoreSQL(mapped)
}
func (m *runMapper) decode(sql, operation string) (string, error) {
	n, err := parseSQL(sql)
	if err != nil {
		return "", err
	}
	if sqlOperation(n) != operation {
		return "", fail(6004)
	}
	actual := bindingAnchors(n)
	if len(actual) != len(m.anchors) {
		return "", fail(6004)
	}
	for k, v := range m.anchors {
		if actual[k] != v {
			return "", fail(6004)
		}
	}
	m.reverse = true
	m.structural = map[ast.Node]bool{}
	decoded, ok := n.Accept(m)
	if !ok || m.err != nil {
		return "", fail(6004)
	}
	for k, count := range m.expected {
		if m.used[k] != count {
			return "", fail(6004)
		}
	}
	return restoreSQL(decoded)
}

type anchorVisitor struct {
	stack     []ast.Node
	anchors   map[string]string
	duplicate bool
}

func (v *anchorVisitor) Enter(n ast.Node) (ast.Node, bool) {
	if literal, ok := n.(ast.ValueExpr); ok {
		if key, ok := literal.GetValue().(string); ok && strings.HasPrefix(key, "__val_") {
			anchor := "projection"
			for i := len(v.stack) - 1; i >= 0; i-- {
				parent := v.stack[i]
				switch p := parent.(type) {
				case *ast.Assignment:
					anchor = "assignment:" + p.Column.Name.O
				case *ast.InsertStmt:
					anchor = "insert"
					for _, row := range p.Lists {
						for index, e := range row {
							if e == n && index < len(p.Columns) {
								anchor = "insert:" + p.Columns[index].Name.O
							}
						}
					}
				case *ast.BinaryOperationExpr, *ast.BetweenExpr, *ast.PatternInExpr, *ast.PatternLikeOrIlikeExpr:
					columns := &columnCollector{}
					parent.Accept(columns)
					sort.Strings(columns.columns)
					anchor = fmt.Sprintf("%T:%s", parent, strings.Join(columns.columns, ","))
				default:
					continue
				}
				break
			}
			if _, exists := v.anchors[key]; exists {
				v.duplicate = true
			}
			v.anchors[key] = anchor
		}
	}
	v.stack = append(v.stack, n)
	return n, false
}
func (v *anchorVisitor) Leave(n ast.Node) (ast.Node, bool) {
	v.stack = v.stack[:len(v.stack)-1]
	return n, true
}

type columnCollector struct{ columns []string }

func (v *columnCollector) Enter(n ast.Node) (ast.Node, bool) {
	if c, ok := n.(*ast.ColumnName); ok {
		v.columns = append(v.columns, c.Schema.O+"."+c.Table.O+"."+c.Name.O)
	}
	return n, false
}
func (v *columnCollector) Leave(n ast.Node) (ast.Node, bool) { return n, true }
func bindingAnchors(n ast.Node) map[string]string {
	v := &anchorVisitor{anchors: map[string]string{}}
	n.Accept(v)
	if v.duplicate {
		v.anchors["__duplicate__"] = "invalid"
	}
	return v.anchors
}

func literalSQL(f dbengine.FieldInfo, v *string) (string, error) {
	if err := validateFieldValue(f, v); err != nil {
		return "", err
	}
	if v == nil {
		return "NULL", nil
	}
	if strings.EqualFold(f.Type, "bool") || strings.EqualFold(f.Type, "boolean") {
		if *v == "true" || *v == "1" {
			return "1", nil
		}
		return "0", nil
	}
	if t := fieldTypePattern.FindStringSubmatch(strings.ToLower(f.Type)); t != nil && slices.Contains([]string{"tinyint", "smallint", "mediumint", "int", "integer", "bigint", "largeint", "decimal", "numeric", "float", "double", "real"}, t[1]) {
		return *v, nil
	}
	return restoreSQL(ast.NewValueExpr(*v, "utf8mb4", "utf8mb4_bin"))
}
func quote(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }
func inferOperation(req *turnRequest) {
	s := strings.ToLower(req.Message)
	english := func(word string) bool { return regexp.MustCompile(`\b` + word + `\b`).MatchString(s) }
	switch {
	case strings.Contains(s, "插入") || strings.Contains(s, "新增") || strings.Contains(s, "写入") || english("insert"):
		req.Operation = "insert"
	case strings.Contains(s, "更新") || strings.Contains(s, "修改") || strings.Contains(s, "设置") || english("update"):
		req.Operation = "update"
	case strings.Contains(s, "删除") || english("delete"):
		req.Operation = "delete"
	case strings.Contains(s, "索引") || english("index"):
		req.Operation = "ddl"
	default:
		if req.Operation == "" {
			req.Operation = "select"
		}
	}
}
func fillNaturalValues(req *turnRequest, meta tableMetadata) {
	if req.Values == nil {
		req.Values = map[string]*string{}
	}
	if req.Filters == nil {
		req.Filters = map[string]*string{}
	}
	bindings := req.Values
	if req.Operation == "select" || req.Operation == "delete" {
		bindings = req.Filters
	}
	// Only field labels resolved against real metadata become local bindings.
	// Ambiguous business prose stays local and missing values require confirmation.
	commonLabels := map[string][]string{
		"name": {"名称"}, "warehouse_name": {"仓库名称", "仓库名"},
		"code": {"编码", "代码"}, "warehouse_code": {"仓库编码", "编码"},
		"contact": {"联系人"}, "contact_name": {"联系人"},
		"phone": {"电话", "联系电话"}, "mobile": {"手机号", "手机"},
		"contact_phone": {"联系人电话", "电话"}, "telephone": {"电话"},
		"address": {"地址"}, "region_code": {"区域编码"},
	}
	fieldLabels := map[string][]string{}
	labelOwners := map[string]map[string]bool{}
	for _, f := range meta.Fields {
		labels := []string{f.Field}
		labels = append(labels, commonLabels[strings.ToLower(f.Field)]...)
		if f.Comment != "" {
			parts := strings.FieldsFunc(f.Comment, func(r rune) bool { return strings.ContainsRune("，,;；（(\n", r) })
			if len(parts) > 0 && len([]rune(parts[0])) <= 16 {
				labels = append(labels, parts[0])
			}
		}
		fieldLabels[f.Field] = labels
		for _, label := range labels {
			if labelOwners[label] == nil {
				labelOwners[label] = map[string]bool{}
			}
			labelOwners[label][f.Field] = true
		}
	}
	for _, f := range meta.Fields {
		if _, ok := bindings[f.Field]; ok {
			continue
		}
		for _, label := range fieldLabels[f.Field] {
			if len(labelOwners[label]) != 1 {
				continue
			}
			separator := `\s*[:：=]\s*`
			if label != f.Field {
				separator = `\s*[:：=]?\s*`
			}
			p := regexp.MustCompile(`(?:^|[\s，,；;：:])` + regexp.QuoteMeta(label) + separator + `([^，,；;\n]+)`)
			match := p.FindStringSubmatch(req.Message)
			if len(match) > 1 {
				value := strings.Trim(strings.TrimSpace(match[1]), `"'“”`)
				bindings[f.Field] = &value
				break
			}
		}
	}
}
func seedSQL(req *turnRequest, meta tableMetadata) (string, []string, error) {
	return seedSQLWith(req, meta, quote, literalSQL)
}
func seedSQLWith(req *turnRequest, meta tableMetadata, quote func(string) string, literalSQL func(dbengine.FieldInfo, *string) (string, error)) (string, []string, error) {
	fields := map[string]dbengine.FieldInfo{}
	for _, f := range meta.Fields {
		fields[f.Field] = f
	}
	for _, values := range []map[string]*string{req.Values, req.Filters} {
		for k := range values {
			if _, ok := fields[k]; !ok {
				return "", nil, fail(6004)
			}
		}
	}
	missing := []string{}
	if req.Operation == "insert" {
		for _, f := range meta.Fields {
			if mandatory(f) {
				if _, ok := req.Values[f.Field]; !ok {
					missing = append(missing, f.Field)
				}
			}
		}
	}
	if len(missing) > 0 {
		return "", missing, nil
	}
	var where []string
	for _, f := range meta.Fields {
		if v, ok := req.Filters[f.Field]; ok {
			value, err := literalSQL(f, v)
			if err != nil {
				return "", nil, err
			}
			op := " = "
			if v == nil {
				op = " IS "
			}
			where = append(where, quote(f.Field)+op+value)
		}
	}
	target := quote(req.Database) + "." + quote(meta.Name)
	suffix := ""
	if len(where) > 0 {
		suffix = " WHERE " + strings.Join(where, " AND ")
	}
	switch req.Operation {
	case "insert", "update":
		var names, values, sets []string
		for _, f := range meta.Fields {
			if v, ok := req.Values[f.Field]; ok {
				value, err := literalSQL(f, v)
				if err != nil {
					return "", nil, err
				}
				names = append(names, quote(f.Field))
				values = append(values, value)
				sets = append(sets, quote(f.Field)+" = "+value)
			}
		}
		if len(names) == 0 {
			return "", []string{"请补充需要写入的字段和值"}, nil
		}
		if req.Operation == "insert" {
			return "INSERT INTO " + target + " (" + strings.Join(names, ",") + ") VALUES (" + strings.Join(values, ",") + ")", nil, nil
		}
		if len(where) == 0 {
			return "", []string{"请补充更新筛选条件，禁止生成无 WHERE 的更新"}, nil
		}
		return "UPDATE " + target + " SET " + strings.Join(sets, ",") + suffix, nil, nil
	case "delete":
		if len(where) == 0 {
			return "", []string{"请补充删除筛选条件，禁止生成无 WHERE 的删除"}, nil
		}
		return "DELETE FROM " + target + suffix, nil, nil
	case "select":
		columns := req.SelectColumns
		if len(columns) == 0 {
			for _, f := range meta.Fields {
				columns = append(columns, f.Field)
			}
		}
		quoted := []string{}
		for _, c := range columns {
			if _, ok := fields[c]; !ok {
				return "", nil, fail(6004)
			}
			quoted = append(quoted, quote(c))
		}
		return "SELECT " + strings.Join(quoted, ",") + " FROM " + target + suffix + " LIMIT 100", nil, nil
	case "ddl":
		if len(req.SelectColumns) == 0 {
			return "", []string{"请选择创建普通索引所需的列；其他 DDL 暂未开放安全生成"}, nil
		}
		cols := []string{}
		for _, c := range req.SelectColumns {
			if _, ok := fields[c]; !ok {
				return "", nil, fail(6004)
			}
			cols = append(cols, quote(c))
		}
		return "CREATE INDEX " + quote("idx_assistant_"+strings.Join(req.SelectColumns, "_")) + " ON " + target + " (" + strings.Join(cols, ",") + ")", nil, nil
	}
	return "", nil, fail(6001)
}

func (m *runMapper) metadataPayload() any {
	out := []map[string]any{}
	for _, t := range m.meta {
		fields := []map[string]any{}
		for _, f := range t.Fields {
			kind := "unknown"
			parts := strings.FieldsFunc(f.Type, func(r rune) bool { return r == '(' || r == ' ' })
			if len(parts) > 0 {
				kind = strings.ToLower(parts[0])
			}
			if !regexp.MustCompile(`^[a-z]+$`).MatchString(kind) {
				kind = "unknown"
			}
			fields = append(fields, map[string]any{"name": m.name(m.columns, f.Field), "type": kind, "nullable": strings.EqualFold(f.Null, "YES"), "has_default": f.Default != nil, "required": mandatory(f)})
		}
		indexes := []map[string]any{}
		for _, i := range t.Indexes {
			if i.ColumnName == "" {
				continue
			}
			indexes = append(indexes, map[string]any{"name": m.name(m.indexes, i.IndexName), "column": m.name(m.columns, i.ColumnName), "position": i.Seq, "unique": i.NonUnique == 0})
		}
		out = append(out, map[string]any{"table": m.name(m.tables, t.Name), "fields": fields, "indexes": indexes})
	}
	return out
}
func strictModelResult(content string) (string, []string, []string, error) {
	var result struct {
		SQL     string   `json:"sql"`
		Reasons []string `json:"reasons"`
		Risks   []string `json:"risks"`
	}
	d := json.NewDecoder(strings.NewReader(content))
	d.DisallowUnknownFields()
	if d.Decode(&result) != nil || result.SQL == "" || len(result.Reasons) > 12 || len(result.Risks) > 12 {
		return "", nil, nil, fail(6004)
	}
	var tail any
	if d.Decode(&tail) != io.EOF {
		return "", nil, nil, fail(6004)
	}
	return result.SQL, result.Reasons, result.Risks, nil
}
