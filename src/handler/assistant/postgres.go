package assistant

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"Yearning-go/src/lib/dbengine"
	pg "github.com/pganalyze/pg_query_go/v6"
	pgquery "github.com/wasilibs/go-pgquery"
	"google.golang.org/protobuf/reflect/protoreflect"
)

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func walkPG(m protoreflect.Message, visit func(protoreflect.Message) error) error {
	if err := visit(m); err != nil {
		return err
	}
	var result error
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if f.Kind() != protoreflect.MessageKind {
			return true
		}
		if f.IsList() {
			for i := 0; i < v.List().Len(); i++ {
				if result = walkPG(v.List().Get(i).Message(), visit); result != nil {
					return false
				}
			}
		} else {
			result = walkPG(v.Message(), visit)
		}
		return result == nil
	})
	return result
}

func parsePostgres(text, schema string, meta []tableMetadata) (*nativeStatement, error) {
	tree, err := pgquery.Parse(text)
	if err != nil || len(tree.Stmts) != 1 {
		return nil, fail(6004)
	}
	root := tree.Stmts[0].Stmt
	operation := ""
	switch {
	case root.GetSelectStmt() != nil:
		operation = "select"
	case root.GetInsertStmt() != nil:
		operation = "insert"
	case root.GetUpdateStmt() != nil:
		operation = "update"
	case root.GetDeleteStmt() != nil:
		operation = "delete"
	case root.GetIndexStmt() != nil:
		operation = "ddl"
	default:
		return nil, fail(6001)
	}
	names := []string{}
	err = walkPG(tree.ProtoReflect(), func(m protoreflect.Message) error {
		switch x := m.Interface().(type) {
		case *pg.ParseResult, *pg.RawStmt, *pg.Node, *pg.String, *pg.Integer, *pg.Float, *pg.Boolean, *pg.List, *pg.A_Star, *pg.BoolExpr, *pg.NullTest, *pg.BooleanTest:
		case *pg.SelectStmt:
			if x.IntoClause != nil || x.WithClause != nil || len(x.LockingClause)+len(x.WindowClause) > 0 || x.Larg != nil || x.Rarg != nil {
				return fail(6004)
			}
		case *pg.InsertStmt:
			if x.WithClause != nil || x.OnConflictClause != nil || len(x.ReturningList) > 0 || x.Relation == nil || x.SelectStmt.GetSelectStmt() == nil || len(x.SelectStmt.GetSelectStmt().ValuesLists) == 0 {
				return fail(6004)
			}
		case *pg.UpdateStmt:
			if x.WithClause != nil || x.WhereClause == nil || len(x.FromClause)+len(x.ReturningList) > 0 {
				return fail(6004)
			}
		case *pg.DeleteStmt:
			if x.WithClause != nil || x.WhereClause == nil || len(x.UsingClause)+len(x.ReturningList) > 0 {
				return fail(6004)
			}
		case *pg.RangeVar:
			if x.Catalogname != "" || x.Schemaname != "" && x.Schemaname != schema || x.Alias != nil || !dbengine.IsValidIdentifier(x.Relname) {
				return fail(6004)
			}
			if !slices.Contains(names, x.Relname) {
				names = append(names, x.Relname)
			}
		case *pg.ColumnRef:
			if len(x.Fields) == 0 || len(x.Fields) > 3 {
				return fail(6004)
			}
			for i, f := range x.Fields {
				if f.GetAStar() != nil && i == len(x.Fields)-1 {
					continue
				}
				if f.GetString_() == nil || isCredentialColumn(f.GetString_().Sval) {
					return fail(6003)
				}
			}
		case *pg.ResTarget:
			if len(x.Indirection) > 0 || isCredentialColumn(x.Name) {
				return fail(6004)
			}
		case *pg.A_Const:
			if x.GetBsval() != nil {
				return fail(6004)
			}
		case *pg.FuncCall:
			if len(x.Funcname) != 1 || x.Funcname[0].GetString_() == nil || !slices.Contains([]string{"count", "sum", "avg", "min", "max", "lower", "upper", "length", "abs", "round", "coalesce", "nullif"}, x.Funcname[0].GetString_().Sval) || x.Over != nil || len(x.AggOrder) > 0 {
				return fail(6004)
			}
		case *pg.A_Expr:
			for _, n := range x.Name {
				if n.GetString_() == nil || !slices.Contains([]string{"=", "<>", "!=", "<", ">", "<=", ">=", "+", "-", "*", "/", "%", "~~", "!~~", "~~*", "!~~*"}, n.GetString_().Sval) {
					return fail(6004)
				}
			}
		case *pg.SortBy:
			if len(x.UseOp) > 0 {
				return fail(6004)
			}
		case *pg.IndexStmt:
			if x.Unique || x.Primary || x.Isconstraint || x.Concurrent || x.IfNotExists || x.WhereClause != nil || x.TableSpace != "" || len(x.IndexIncludingParams)+len(x.Options)+len(x.ExcludeOpNames) > 0 || x.Idxcomment != "" || x.AccessMethod != "" && x.AccessMethod != "btree" {
				return fail(6004)
			}
		case *pg.IndexElem:
			if x.Name == "" || x.Expr != nil || len(x.Collation)+len(x.Opclass)+len(x.Opclassopts) > 0 || x.Indexcolname != "" {
				return fail(6004)
			}
		default:
			return fail(6004)
		}
		return nil
	})
	if err != nil || len(names) != 1 {
		return nil, fail(6004)
	}
	if meta != nil {
		if len(meta) != 1 || meta[0].Name != names[0] {
			return nil, fail(6002)
		}
		fields := map[string]dbengine.FieldInfo{}
		for _, f := range meta[0].Fields {
			fields[f.Field] = f
		}
		err = walkPG(tree.ProtoReflect(), func(m protoreflect.Message) error {
			check := func(name string) error {
				if _, ok := fields[name]; !ok {
					return fail(6004)
				}
				return nil
			}
			switch x := m.Interface().(type) {
			case *pg.ColumnRef:
				if len(x.Fields) == 3 && x.Fields[0].GetString_().GetSval() != schema {
					return fail(6002)
				}
				if len(x.Fields) > 1 && x.Fields[len(x.Fields)-2].GetString_().GetSval() != names[0] {
					return fail(6002)
				}
				if last := x.Fields[len(x.Fields)-1]; last.GetAStar() == nil {
					return check(last.GetString_().GetSval())
				}
			case *pg.ResTarget:
				if x.Name != "" {
					return check(x.Name)
				}
			case *pg.IndexElem:
				return check(x.Name)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if err := validatePGWrites(root, fields); err != nil {
			return nil, err
		}
	}
	canonical, err := pgquery.Deparse(tree)
	if err != nil {
		return nil, fail(6004)
	}
	raw, err := pgquery.ParseToJSON(canonical)
	if err != nil {
		return nil, fail(6004)
	}
	var structure any
	if json.Unmarshal([]byte(raw), &structure) != nil {
		return nil, fail(6004)
	}
	anonymous, err := anonymousStructure(structure, schema, meta)
	if err != nil {
		return nil, err
	}
	return &nativeStatement{text: canonical, operation: operation, tables: names, anonymous: anonymous}, nil
}

func pgLiteral(n *pg.Node) (*string, error) {
	if n == nil || n.GetAConst() == nil {
		return nil, fail(6004)
	}
	c := n.GetAConst()
	if c.Isnull {
		return nil, nil
	}
	var value string
	switch {
	case c.GetSval() != nil:
		value = c.GetSval().Sval
	case c.GetIval() != nil:
		value = strconv.FormatInt(int64(c.GetIval().Ival), 10)
	case c.GetFval() != nil:
		value = c.GetFval().Fval
	case c.GetBoolval() != nil:
		value = strconv.FormatBool(c.GetBoolval().Boolval)
	default:
		return nil, fail(6004)
	}
	return &value, nil
}

func validatePGWrites(root *pg.Node, fields map[string]dbengine.FieldInfo) error {
	if insert := root.GetInsertStmt(); insert != nil {
		assigned := map[string]bool{}
		for _, col := range insert.Cols {
			if col.GetResTarget() == nil || assigned[col.GetResTarget().Name] {
				return fail(6004)
			}
			assigned[col.GetResTarget().Name] = true
		}
		for name, f := range fields {
			if mandatory(f) && !assigned[name] {
				return fail(6004)
			}
		}
		for _, row := range insert.SelectStmt.GetSelectStmt().ValuesLists {
			if row.GetList() == nil || len(row.GetList().Items) != len(insert.Cols) {
				return fail(6004)
			}
			for i, n := range row.GetList().Items {
				v, err := pgLiteral(n)
				if err != nil {
					return err
				}
				if err = validatePGValue(fields[insert.Cols[i].GetResTarget().Name], v); err != nil {
					return err
				}
			}
		}
	}
	if update := root.GetUpdateStmt(); update != nil {
		seen := map[string]bool{}
		for _, n := range update.TargetList {
			t := n.GetResTarget()
			if t == nil || seen[t.Name] {
				return fail(6004)
			}
			seen[t.Name] = true
			v, err := pgLiteral(t.Val)
			if err != nil {
				return err
			}
			if err = validatePGValue(fields[t.Name], v); err != nil {
				return err
			}
		}
	}
	return nil
}

func validatePGValue(f dbengine.FieldInfo, v *string) error {
	if v == nil {
		if f.Null != "YES" {
			return fail(6004)
		}
		return nil
	}
	t := strings.ToLower(f.Type)
	if t == "boolean" {
		if *v != "true" && *v != "false" {
			return fail(6004)
		}
		return nil
	}
	if t == "uuid" {
		if !uuidPattern.MatchString(*v) {
			return fail(6004)
		}
		return nil
	}
	if t == "numeric" {
		if !decimalValuePattern.MatchString(*v) {
			return fail(6004)
		}
		return nil
	}
	t = strings.ReplaceAll(t, "character varying", "varchar")
	t = strings.ReplaceAll(t, "double precision", "double")
	t = strings.ReplaceAll(t, "character(", "char(")
	if t == "timestamp without time zone" {
		t = "datetime(6)"
	}
	if t == "jsonb" {
		t = "json"
	}
	if t == "varchar" {
		t = "text"
	}
	f.Type, f.Collation = t, "utf8mb4_bin"
	return validateFieldValue(f, v)
}

func anonymousStructure(value any, schema string, meta []tableMetadata) (string, error) {
	count := 0
	identifiers := map[string]string{schema: "schema_1"}
	for ti, t := range meta {
		identifiers[t.Name] = fmt.Sprintf("table_%d", ti+1)
		for fi, f := range t.Fields {
			identifiers[f.Field] = fmt.Sprintf("column_%d", fi+1)
		}
	}
	var scrub func(any) any
	scrub = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			if constant, ok := x["A_Const"].(map[string]any); ok {
				count++
				kind := "null"
				for _, k := range []string{"ival", "fval", "sval", "boolval"} {
					if _, ok := constant[k]; ok {
						kind = k
						break
					}
				}
				return map[string]any{"A_Const": map[string]any{"type": kind, "typed_value": fmt.Sprintf("__value_%d__", count)}}
			}
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				x[k] = scrub(x[k])
			}
			return x
		case []any:
			for i, item := range x {
				x[i] = scrub(item)
			}
			return x
		case string:
			if mapped, ok := identifiers[x]; ok {
				return mapped
			}
			if slices.Contains([]string{"count", "sum", "avg", "min", "max", "lower", "upper", "length", "abs", "round", "coalesce", "nullif", "btree", "=", "<>", "!=", "<", ">", "<=", ">=", "+", "-", "*", "/", "%", "~~", "!~~", "~~*", "!~~*"}, x) {
				return x
			}
			count++
			return fmt.Sprintf("__token_%d__", count)
		case float64:
			// Locations, counts and business numeric constants are all anonymous.
			return float64(0)
		default:
			return v
		}
	}
	body, err := json.Marshal(scrub(value))
	return string(body), err
}
