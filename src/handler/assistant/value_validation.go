package assistant

import (
	"encoding/json"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"Yearning-go/src/lib/dbengine"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/opcode"
)

var fieldTypePattern = regexp.MustCompile(`^([a-z]+)(?:\(([0-9]+)(?:,([0-9]+))?\))?(?: (unsigned))?(?: zerofill)?$`)
var decimalValuePattern = regexp.MustCompile(`^-?[0-9]+(?:\.[0-9]+)?$`)
var timeValuePattern = regexp.MustCompile(`^-?([0-9]{1,3}):([0-9]{2}):([0-9]{2})(?:\.([0-9]{1,6}))?$`)

// Validation deliberately accepts a restricted literal subset. Unsupported types
// and ambiguous conversions require a manually reviewed SQL submission.
func validateFieldValue(f dbengine.FieldInfo, v *string) error {
	invalid := func() error { return fail(6004) }
	if isCredentialColumn(f.Field) && v != nil {
		return fail(6003)
	}
	if v == nil {
		if !strings.EqualFold(f.Null, "YES") {
			return invalid()
		}
		return nil
	}
	if !utf8.ValidString(*v) || len(*v) > 16000 {
		return invalid()
	}
	for _, r := range *v {
		if r == '\\' || r < 0x20 || r == 0x7f {
			return invalid()
		}
	}
	t := strings.ToLower(strings.TrimSpace(f.Type))
	if strings.HasPrefix(t, "enum(") || strings.HasPrefix(t, "set(") {
		choices, ok := declaredChoices(f.Type)
		if !ok || !validTextEncoding(f.Collation, *v) {
			return invalid()
		}
		values := []string{*v}
		if strings.HasPrefix(t, "set(") {
			if *v == "" {
				return nil
			}
			values = strings.Split(*v, ",")
		}
		seen := map[string]bool{}
		for _, value := range values {
			if !choices[value] || seen[value] {
				return invalid()
			}
			seen[value] = true
		}
		return nil
	}
	m := fieldTypePattern.FindStringSubmatch(t)
	if m == nil {
		return invalid()
	}
	param := func(i int, fallback int) (int, bool) {
		if m[i] == "" {
			return fallback, true
		}
		n, err := strconv.Atoi(m[i])
		return n, err == nil
	}
	p, ok := param(2, 0)
	if !ok {
		return invalid()
	}
	scale, ok := param(3, 0)
	if !ok {
		return invalid()
	}
	unsigned := m[4] != "" || strings.HasSuffix(t, " zerofill")
	bits := map[string]int{"tinyint": 8, "smallint": 16, "mediumint": 24, "int": 32, "integer": 32, "bigint": 64, "largeint": 128}
	if width, found := bits[m[1]]; found {
		if m[3] != "" || !integerWithin(*v, width, unsigned) {
			return invalid()
		}
		return nil
	}
	switch m[1] {
	case "bool", "boolean":
		if *v != "true" && *v != "false" && *v != "0" && *v != "1" {
			return invalid()
		}
	case "decimal", "numeric":
		if m[2] == "" {
			p = 10
		}
		if p < 1 || p > 65 || scale > 30 || scale > p || !decimalValuePattern.MatchString(*v) || unsigned && strings.HasPrefix(*v, "-") {
			return invalid()
		}
		parts := strings.Split(strings.TrimPrefix(*v, "-"), ".")
		if len(strings.TrimLeft(parts[0], "0")) > p-scale || len(parts) == 2 && len(parts[1]) > scale {
			return invalid()
		}
	case "float", "double", "real":
		if !decimalValuePattern.MatchString(*v) || unsigned && strings.HasPrefix(*v, "-") {
			return invalid()
		}
		width := 64
		if m[1] == "float" {
			width = 32
		}
		n, err := strconv.ParseFloat(*v, width)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return invalid()
		}
		if m[2] != "" {
			if m[3] == "" || p < 1 || scale > p {
				return invalid()
			}
			parts := strings.Split(strings.TrimPrefix(*v, "-"), ".")
			if len(strings.TrimLeft(parts[0], "0")) > p-scale || len(parts) == 2 && len(parts[1]) > scale {
				return invalid()
			}
		}
	case "char", "varchar", "binary", "varbinary":
		if unsigned || m[3] != "" || p < 1 || p > 65535 {
			return invalid()
		}
		length := utf8.RuneCountInString(*v)
		if m[1] == "binary" || m[1] == "varbinary" {
			length = len(*v)
		} else if !validTextEncoding(f.Collation, *v) {
			return invalid()
		}
		if length > p {
			return invalid()
		}
	case "tinytext", "text", "mediumtext", "longtext", "tinyblob", "blob", "mediumblob", "longblob":
		if unsigned || m[2] != "" {
			return invalid()
		}
		limit := uint64(4294967295)
		switch m[1] {
		case "tinytext", "tinyblob":
			limit = 255
		case "text", "blob":
			limit = 65535
		case "mediumtext", "mediumblob":
			limit = 16777215
		}
		if uint64(len(*v)) > limit || strings.HasSuffix(m[1], "text") && !validTextEncoding(f.Collation, *v) {
			return invalid()
		}
	case "date", "datetime", "timestamp", "time":
		if unsigned || m[3] != "" || p > 6 || m[1] == "date" && m[2] != "" || !validTemporal(m[1], p, *v) {
			return invalid()
		}
	case "year":
		n, err := strconv.Atoi(*v)
		if unsigned || m[3] != "" || m[2] != "" && p != 4 || err != nil || len(*v) != 4 || n < 1901 || n > 2155 {
			return invalid()
		}
	case "json":
		if unsigned || m[2] != "" || !json.Valid([]byte(*v)) {
			return invalid()
		}
	default:
		return invalid()
	}
	return nil
}

func isCredentialColumn(name string) bool {
	name = strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(name, "-", "_"), " ", "_"))
	for _, token := range []string{"password", "passwd", "pwd", "api_key", "apikey", "secret", "access_token", "refresh_token", "private_key", "密码"} {
		if name == token || strings.HasSuffix(name, "_"+token) {
			return true
		}
	}
	return false
}

func integerWithin(value string, bits int, unsigned bool) bool {
	if !decimalValuePattern.MatchString(value) || strings.Contains(value, ".") {
		return false
	}
	n, ok := new(big.Int).SetString(value, 10)
	if !ok {
		return false
	}
	bound := new(big.Int).Lsh(big.NewInt(1), uint(bits))
	if unsigned {
		return n.Sign() >= 0 && n.Cmp(bound) < 0
	}
	bound.Rsh(bound, 1)
	return n.Cmp(new(big.Int).Neg(new(big.Int).Set(bound))) >= 0 && n.Cmp(bound) < 0
}

func validTextEncoding(collation, value string) bool {
	charset := strings.SplitN(strings.ToLower(collation), "_", 2)[0]
	for _, r := range value {
		switch charset {
		case "utf8mb4", "binary":
		case "utf8", "utf8mb3", "ucs2":
			if r > 0xffff {
				return false
			}
		case "ascii":
			if r > 0x7f {
				return false
			}
		default:
			// Unknown legacy encodings accept only unambiguous ASCII.
			if r > 0x7f {
				return false
			}
		}
	}
	return true
}

func validTemporal(kind string, precision int, value string) bool {
	if kind == "time" {
		m := timeValuePattern.FindStringSubmatch(value)
		if m == nil || len(m[4]) > precision {
			return false
		}
		h, _ := strconv.Atoi(m[1])
		minute, _ := strconv.Atoi(m[2])
		second, _ := strconv.Atoi(m[3])
		return h <= 838 && minute < 60 && second < 60
	}
	layout := "2006-01-02"
	if kind != "date" {
		layout += " 15:04:05"
		parts := strings.Split(value, ".")
		if len(parts) > 2 || len(parts) == 2 && (len(parts[1]) == 0 || len(parts[1]) > precision) {
			return false
		}
		if len(parts) == 2 {
			layout += "." + strings.Repeat("0", len(parts[1]))
		}
	}
	t, err := time.Parse(layout, value)
	if err != nil || t.Format(layout) != value || t.Year() < 1000 {
		return false
	}
	if kind == "timestamp" {
		return t.Unix() >= 1 && t.Unix() <= 2147483647
	}
	return true
}

// SHOW FULL FIELDS emits quoted ENUM/SET members. Handle doubled quotes and
// reject backslash escapes because their meaning depends on sql_mode.
func declaredChoices(declaration string) (map[string]bool, bool) {
	start := strings.IndexByte(declaration, '(')
	if start < 0 || !strings.HasSuffix(declaration, ")") {
		return nil, false
	}
	input := declaration[start+1 : len(declaration)-1]
	choices := map[string]bool{}
	for len(input) > 0 {
		input = strings.TrimSpace(input)
		if len(input) == 0 || input[0] != '\'' {
			return nil, false
		}
		var value strings.Builder
		i, closed := 1, false
		for i < len(input) {
			if input[i] == '\\' {
				return nil, false
			}
			if input[i] == '\'' {
				if i+1 < len(input) && input[i+1] == '\'' {
					value.WriteByte('\'')
					i += 2
					continue
				}
				i++
				closed = true
				break
			}
			value.WriteByte(input[i])
			i++
		}
		if !closed || choices[value.String()] {
			return nil, false
		}
		choices[value.String()] = true
		input = strings.TrimSpace(input[i:])
		if input == "" {
			return choices, true
		}
		if input[0] != ',' || strings.TrimSpace(input[1:]) == "" {
			return nil, false
		}
		input = input[1:]
	}
	return nil, false
}

func validateAssignments(n ast.StmtNode, meta []tableMetadata) error {
	var refs *ast.TableRefsClause
	switch stmt := n.(type) {
	case *ast.InsertStmt:
		refs = stmt.Table
	case *ast.UpdateStmt:
		refs = stmt.TableRefs
	default:
		return nil
	}
	if refs == nil || refs.TableRefs == nil || refs.TableRefs.Right != nil {
		return fail(6004)
	}
	source, ok := refs.TableRefs.Left.(*ast.TableSource)
	if !ok {
		return fail(6004)
	}
	table, ok := source.Source.(*ast.TableName)
	if !ok {
		return fail(6004)
	}
	var target *tableMetadata
	for i := range meta {
		if meta[i].Name == table.Name.O {
			if target != nil {
				return fail(6004)
			}
			target = &meta[i]
		}
	}
	if target == nil || len(target.Fields) == 0 {
		return fail(6004)
	}
	fields := map[string]dbengine.FieldInfo{}
	for _, f := range target.Fields {
		fields[strings.ToLower(f.Field)] = f
	}
	assigned := map[string]bool{}
	resolve := func(col *ast.ColumnName) (dbengine.FieldInfo, error) {
		if col == nil || col.Schema.O != "" && col.Schema.O != table.Schema.O || col.Table.O != "" && !strings.EqualFold(col.Table.O, table.Name.O) && !strings.EqualFold(col.Table.O, source.AsName.O) {
			return dbengine.FieldInfo{}, fail(6004)
		}
		key := strings.ToLower(col.Name.O)
		f, found := fields[key]
		extra := strings.ToLower(f.Extra)
		if !found || assigned[key] || strings.Contains(extra, "virtual generated") || strings.Contains(extra, "stored generated") || extra == "generated" {
			return dbengine.FieldInfo{}, fail(6004)
		}
		assigned[key] = true
		return f, nil
	}
	switch stmt := n.(type) {
	case *ast.InsertStmt:
		if len(stmt.Columns) == 0 || len(stmt.Lists) == 0 || stmt.Select != nil || len(stmt.OnDuplicate) != 0 {
			return fail(6004)
		}
		columns := make([]dbengine.FieldInfo, len(stmt.Columns))
		for i, col := range stmt.Columns {
			f, err := resolve(col)
			if err != nil {
				return err
			}
			columns[i] = f
		}
		for _, f := range target.Fields {
			if mandatory(f) && !assigned[strings.ToLower(f.Field)] {
				return fail(6004)
			}
		}
		for _, row := range stmt.Lists {
			if len(row) != len(columns) {
				return fail(6004)
			}
			for i, value := range row {
				if err := validateAssignedLiteral(columns[i], value); err != nil {
					return err
				}
			}
		}
	case *ast.UpdateStmt:
		if len(stmt.List) == 0 || stmt.MultipleTable {
			return fail(6004)
		}
		for _, assignment := range stmt.List {
			if assignment == nil {
				return fail(6004)
			}
			f, err := resolve(assignment.Column)
			if err != nil {
				return err
			}
			if err := validateAssignedLiteral(f, assignment.Expr); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateAssignedLiteral(f dbengine.FieldInfo, expr ast.ExprNode) error {
	sign := ""
	hasUnary := false
	if unary, ok := expr.(*ast.UnaryOperationExpr); ok {
		hasUnary = true
		if unary.Op != opcode.Plus && unary.Op != opcode.Minus {
			return fail(6004)
		}
		if unary.Op == opcode.Minus {
			sign = "-"
		}
		expr = unary.V
	}
	if _, parameter := expr.(ast.ParamMarkerExpr); parameter {
		return fail(6004)
	}
	if fn, ok := expr.(*ast.FuncCallExpr); ok && fn.Schema.O == "" && (fn.FnName.L == "now" || fn.FnName.L == "current_timestamp") {
		return &assistantError{code: 6004, text: "写入值不支持 NOW() 或 CURRENT_TIMESTAMP。若必须使用执行时的时间，请保留原 SQL，改走人工审核工单。"}
	}
	literal, ok := expr.(ast.ValueExpr)
	if !ok {
		return fail(6004)
	}
	value := literal.GetValue()
	if value == nil {
		if hasUnary {
			return fail(6004)
		}
		return validateFieldValue(f, nil)
	}
	var text string
	if s, isString := value.(string); isString {
		if hasUnary {
			return fail(6004)
		}
		text = s
	} else {
		// Restore only a numeric literal; never accept a binary literal or an
		// expression whose evaluation could alter values during assignment.
		s, err := restoreSQL(literal)
		if err != nil || !decimalValuePattern.MatchString(s) || sign != "" && strings.HasPrefix(s, "-") {
			return fail(6004)
		}
		text = sign + s
		t := strings.ToLower(f.Type)
		if !strings.HasPrefix(t, "tinyint") && !strings.HasPrefix(t, "smallint") && !strings.HasPrefix(t, "mediumint") && !strings.HasPrefix(t, "int") && !strings.HasPrefix(t, "bigint") && !strings.HasPrefix(t, "largeint") && !strings.HasPrefix(t, "bool") && !strings.HasPrefix(t, "decimal") && !strings.HasPrefix(t, "numeric") && !strings.HasPrefix(t, "float") && !strings.HasPrefix(t, "double") && !strings.HasPrefix(t, "real") {
			return fail(6004)
		}
	}
	return validateFieldValue(f, &text)
}
