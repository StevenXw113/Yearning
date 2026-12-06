// Package queryguard enforces a conservative query-page boundary before native
// prepare or execution. Unknown routines and untrusted relation definitions fail closed.
package queryguard

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"engine/internal/sqltext"
)

var errUnsafe = errors.New("查询无法证明为安全只读：仅支持普通基表和允许的内置函数，视图、自定义函数及类型请使用受控数据源")

// Catalog failures must not be reported as an unsupported SQL expression.
var (
	ErrRelationUnavailable = errors.New("引用的表不存在或当前账号不可见，请核对 SQL 中的库名、表名和数据源权限")
	ErrMetadataUnavailable = errors.New("无法读取表元数据，请检查数据源权限、连接状态或稍后重试")
)

// Queryer is implemented by a pinned sql.Conn or a read-only sql.Tx.
type Queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

var safeFunctions = words(`abs acos asin atan atan2 ceil ceiling floor round trunc truncate sign mod power pow sqrt exp ln log log10
length char_length character_length octet_length lower upper lcase ucase concat concat_ws substring substr left right trim ltrim rtrim replace reverse repeat position strpos locate instr
coalesce nullif greatest least if ifnull count sum avg min max stddev stddev_pop stddev_samp variance var_pop var_samp
date date_part date_trunc extract year month day hour minute second dayofmonth dayofweek dayofyear week weekday monthname dayname
now current_date current_time current_timestamp localtime localtimestamp utc_date utc_time utc_timestamp date_format to_char
cast convert char
json_object json_array json_extract json_unquote json_length json_type json_keys json_valid json_build_object json_build_array jsonb_build_object jsonb_build_array json_agg jsonb_agg array_agg string_agg group_concat
row_number rank dense_rank ntile lead lag first_value last_value nth_value bool_and bool_or every bit_and bit_or bit_xor
md5 sha1 sha2 encode decode hex unhex ascii chr char_length bit_length format format_number`)

var grammarGroups = words(`select from where join on and or not in exists as over filter by values using when then else distinct all union intersect except with recursive within group having case`)
var writeWords = words(`insert update delete replace merge create drop alter truncate rename grant revoke set call copy execute lock vacuum comment use prepare refresh into analyze analyse operator`)

// Keep the MySQL set to long-established builtins: names introduced in newer
// releases can otherwise fall back to a same-named source routine on old servers.
var mysqlFunctions = words(`abs acos asin atan atan2 ceil ceiling floor round truncate sign mod power pow sqrt exp ln log log10
length char_length character_length octet_length lower upper lcase ucase concat concat_ws substring substr left right trim ltrim rtrim replace reverse repeat position locate instr
coalesce nullif greatest least if ifnull count sum avg min max stddev stddev_pop stddev_samp variance var_pop var_samp
date extract year month day hour minute second dayofmonth dayofweek dayofyear week weekday monthname dayname
now current_date current_time current_timestamp localtime localtimestamp utc_date utc_time utc_timestamp date_format
cast convert char group_concat bit_and bit_or bit_xor
md5 sha1 sha2 hex unhex ascii char_length bit_length format`)
var builtinTypes = words(`binary decimal numeric signed unsigned char varchar nchar nvarchar bigint integer int smallint double float real timestamp time date text boolean bool bytea json jsonb`)
var literalPrefixes = words(`select where when then else is not like ilike escape similar to interval date time timestamp and or in between as`)

func words(s string) map[string]bool {
	out := make(map[string]bool)
	for _, word := range strings.Fields(s) {
		out[word] = true
	}
	return out
}

func options(kind string) sqltext.Options {
	d := sqltext.MySQL
	if kind == "postgres" {
		d = sqltext.Postgres
	}
	return sqltext.Options{Dialect: d}
}

// Check rejects explicit side effects without connecting to the source. Native
// syntax validation remains the database's responsibility.
func Check(text, kind string) error {
	t, err := sqltext.Scan(text, options(kind))
	if err != nil {
		return errUnsafe
	}
	return checkTokens(t, kind)
}

func checkTokens(t []sqltext.Token, kind string) error {
	return checkTokensMode(t, kind, false, nil)
}

func checkTokensMode(t []sqltext.Token, kind string, audit bool, refs []reference) error {
	if len(t) == 0 {
		return errUnsafe
	}
	first := strings.ToLower(t[0].Text)
	if !words("select show desc describe explain table values with")[first] && !(audit && words("insert update delete replace merge create alter drop truncate rename comment")[first]) {
		return errUnsafe
	}
	// Metadata-only forms do not execute expressions. SHOW CREATE remains valid.
	metadata := first == "show" || first == "desc" || first == "describe"
	for i, tok := range t {
		name := strings.ToLower(tok.Text)
		if !audit && !metadata && !tok.Quoted && !tok.Literal && writeWords[name] && !(safeFunctions[name] && i+1 < len(t) && t[i+1].Is("(")) {
			return errUnsafe
		}
		if tok.Is(";") || tok.Is(":") || tok.Is("@") || tok.Is("!") || tok.Is("~") {
			return errUnsafe
		}
		if kind == "postgres" && i+1 < len(t) && t[i+1].Literal && sqltext.Identifier(tok) && (tok.Quoted || !literalPrefixes[name] && !(audit && (tok.Is("DEFAULT") || tok.Is("COMMENT")))) {
			return errUnsafe
		}
		if tok.Is("FOR") && i+1 < len(t) && (t[i+1].Is("UPDATE") || t[i+1].Is("SHARE") || t[i+1].Is("NO") || t[i+1].Is("KEY")) {
			return errUnsafe
		}
		if tok.Literal && i+1 < len(t) && t[i+1].Is("(") {
			return errUnsafe
		}
		if i+1 >= len(t) || !t[i+1].Is("(") || !sqltext.Identifier(tok) {
			continue
		}
		qualified := i > 0 && t[i-1].Is(".")
		if audit {
			ddl := first == "create" || first == "alter"
			typePosition := i > 0 && t[i-1].Is("AS") || ddl && i > 0 && t[i-1].Is("TYPE")
			if ddl && i > 1 && sqltext.Identifier(t[i-1]) && (t[i-2].Is("(") || t[i-2].Is(",") || t[i-2].Is("COLUMN") || t[i-2].Is("ADD")) {
				typePosition = true
			}
			syntax := !qualified && !tok.Quoted && (builtinTypes[name] && typePosition || ddl && words("key index unique check primary foreign")[name])
			for _, ref := range refs {
				syntax = syntax || tok.Start >= ref.start && tok.End <= ref.end
			}
			if i > 0 && (t[i-1].Is("INDEX") || t[i-1].Is("KEY")) {
				syntax = true
			}
			if syntax {
				continue
			}
		}
		name = sqltext.Name(tok)
		if !tok.Quoted || kind != "postgres" {
			name = strings.ToLower(name)
		}
		if !qualified && !tok.Quoted && grammarGroups[name] {
			continue
		}
		if !qualified && !tok.Quoted && builtinTypes[name] && i > 0 && t[i-1].Is("AS") {
			continue
		}
		if !safeFunctions[name] {
			return errUnsafe
		}
		if kind != "postgres" && !mysqlFunctions[name] {
			return errUnsafe
		}
		// MySQL can resolve a quoted name or whitespace before '(' as a stored
		// routine instead of a builtin when IGNORE_SPACE is disabled.
		if kind != "postgres" && (tok.Quoted || tok.End != t[i+1].Start) {
			return errUnsafe
		}
		// A qualified call could select a stored routine with the same builtin name.
		if qualified && (kind != "postgres" || i < 2 || sqltext.Name(t[i-2]) != "pg_catalog" || i > 2 && t[i-3].Is(".")) {
			return errUnsafe
		}
		if name == "cast" {
			for j := i + 2; j+1 < len(t) && t[j].Depth > tok.Depth; j++ {
				if t[j].Depth == tok.Depth+1 && t[j].Is("AS") && (!builtinTypes[strings.ToLower(sqltext.Name(t[j+1]))] || j+2 < len(t) && t[j+2].Is(".")) {
					return errUnsafe
				}
			}
		}
	}
	return nil
}

// Prepare checks relation metadata before native prepare. Views, RLS, foreign
// and inherited tables, generated expressions and custom PG types may execute
// hidden routines, so they are outside the query-page subset.
func Prepare(ctx context.Context, db Queryer, text, schema, kind string) (string, error) {
	return prepare(ctx, db, text, schema, kind, false)
}

func prepare(ctx context.Context, db Queryer, text, schema, kind string, audit bool) (string, error) {
	o := options(kind)
	var mode string
	if kind == "postgres" {
		if err := db.QueryRowContext(ctx, "SHOW standard_conforming_strings").Scan(&mode); err != nil {
			return "", errUnsafe
		}
		o.EscapeStrings = strings.EqualFold(mode, "off")
	} else {
		if err := db.QueryRowContext(ctx, "SELECT @@SESSION.sql_mode").Scan(&mode); err != nil {
			return "", errUnsafe
		}
		for _, flag := range strings.Split(mode, ",") {
			o.NoBackslashEscapes = o.NoBackslashEscapes || flag == "NO_BACKSLASH_ESCAPES"
			o.ANSIQuotes = o.ANSIQuotes || flag == "ANSI_QUOTES"
		}
		if kind == "doris" {
			if bits, err := strconv.ParseUint(strings.TrimSpace(mode), 10, 64); err == nil {
				o.ANSIQuotes = bits&4 != 0
				o.NoBackslashEscapes = bits&(1<<20) != 0
			}
		}
	}
	t, err := sqltext.Scan(text, o)
	if err != nil {
		return "", errUnsafe
	}
	refs, err := relationReferences(t, audit)
	if err != nil {
		return "", errUnsafe
	}
	if checkTokensMode(t, kind, audit, refs) != nil {
		return "", errUnsafe
	}
	for _, ref := range refs {
		if kind == "postgres" && audit {
			namespace := ref.Schema
			if namespace == "" {
				namespace = schema
			}
			if namespace == "pg_catalog" || namespace == "information_schema" || strings.HasPrefix(namespace, "pg_") {
				return "", errUnsafe
			}
		}
		if ref.declaration {
			continue
		}
		if ref.Schema == "" {
			ref.Schema = schema
		}
		if kind == "postgres" {
			var safe bool
			qualified := `"` + strings.ReplaceAll(ref.Schema, `"`, `""`) + `"."` + strings.ReplaceAll(ref.Name, `"`, `""`) + `"`
			err = db.QueryRowContext(ctx, `SELECT c.relkind = 'r' AND NOT c.relrowsecurity AND c.relpersistence <> 't'
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_inherits i WHERE i.inhparent = c.oid OR i.inhrelid = c.oid)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_rewrite r WHERE r.ev_class=c.oid)
AND (NOT $2 OR (
 NOT EXISTS (SELECT 1 FROM pg_catalog.pg_trigger tr WHERE tr.tgrelid=c.oid AND NOT tr.tgisinternal)
 AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint co WHERE co.contype='f' AND (co.conrelid=c.oid OR co.confrelid=c.oid))
 AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_depend sd JOIN pg_catalog.pg_class seq ON seq.oid=sd.objid AND sd.classid='pg_catalog.pg_class'::pg_catalog.regclass WHERE sd.refobjid=c.oid AND seq.relkind='S')
))
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_index i CROSS JOIN LATERAL pg_catalog.unnest(i.indclass) cl(oid)
 JOIN pg_catalog.pg_opclass oc ON oc.oid=cl.oid WHERE i.indrelid=c.oid AND oc.opcnamespace <> 'pg_catalog'::pg_catalog.regnamespace)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_type ty ON ty.oid = a.atttypid
 WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
 AND (ty.typnamespace <> 'pg_catalog'::pg_catalog.regnamespace OR a.attgenerated <> ''))
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_depend d
 LEFT JOIN pg_catalog.pg_proc p ON d.refclassid = 'pg_catalog.pg_proc'::pg_catalog.regclass AND d.refobjid = p.oid
 LEFT JOIN pg_catalog.pg_operator op ON d.refclassid = 'pg_catalog.pg_operator'::pg_catalog.regclass AND d.refobjid = op.oid
 WHERE (p.pronamespace <> 'pg_catalog'::pg_catalog.regnamespace OR op.oprnamespace <> 'pg_catalog'::pg_catalog.regnamespace) AND
 ((d.classid = 'pg_catalog.pg_attrdef'::pg_catalog.regclass AND d.objid IN (SELECT oid FROM pg_catalog.pg_attrdef WHERE adrelid=c.oid))
 OR (d.classid = 'pg_catalog.pg_constraint'::pg_catalog.regclass AND d.objid IN (SELECT oid FROM pg_catalog.pg_constraint WHERE conrelid=c.oid))
 OR (d.classid = 'pg_catalog.pg_rewrite'::pg_catalog.regclass AND d.objid IN (SELECT oid FROM pg_catalog.pg_rewrite WHERE ev_class=c.oid))
 OR (d.classid = 'pg_catalog.pg_class'::pg_catalog.regclass AND d.objid IN (SELECT indexrelid FROM pg_catalog.pg_index WHERE indrelid=c.oid))))
FROM pg_catalog.pg_class c WHERE c.oid = pg_catalog.to_regclass($1)`, qualified, audit).Scan(&safe)
			if errors.Is(err, sql.ErrNoRows) {
				return "", fmt.Errorf("%w：%q.%q", ErrRelationUnavailable, ref.Schema, ref.Name)
			}
			if err != nil {
				return "", ErrMetadataUnavailable
			}
			if !safe {
				return "", errUnsafe
			}
		} else {
			var tableType, engine string
			err = db.QueryRowContext(ctx, `SELECT TABLE_TYPE, COALESCE(ENGINE,'') FROM information_schema.tables WHERE table_schema = ? AND table_name = ?`, ref.Schema, ref.Name).Scan(&tableType, &engine)
			if errors.Is(err, sql.ErrNoRows) {
				return "", fmt.Errorf("%w：%q.%q", ErrRelationUnavailable, ref.Schema, ref.Name)
			}
			if err != nil {
				return "", ErrMetadataUnavailable
			}
			allowedEngine := words("innodb myisam memory aria olap")[strings.ToLower(engine)]
			if kind == "doris" {
				allowedEngine = words("olap doris")[strings.ToLower(engine)]
			}
			if tableType != "BASE TABLE" || !allowedEngine {
				return "", errUnsafe
			}
		}
	}
	if kind == "postgres" {
		// Execution uses search_path=pg_catalog only. Qualify base relations instead
		// of making user schemas available for function/operator/type resolution.
		for i := len(refs) - 1; i >= 0; i-- {
			ref := refs[i]
			if ref.Schema == "" {
				qualified := `"` + strings.ReplaceAll(schema, `"`, `""`) + `"."` + strings.ReplaceAll(ref.Name, `"`, `""`) + `"`
				text = text[:ref.start] + qualified + text[ref.end:]
			}
		}
	}
	return text, nil
}

type reference struct {
	sqltext.Table
	start, end  int
	declaration bool
}

func relations(t []sqltext.Token) ([]reference, error) {
	return relationReferences(t, false)
}

func relationReferences(t []sqltext.Token, audit bool) ([]reference, error) {
	if len(t) == 0 {
		return nil, errUnsafe
	}
	if audit && sqltext.Match(t, 0, "COMMENT", "ON", "COLUMN") {
		var names []sqltext.Token
		i := 3
		for i < len(t) && sqltext.Identifier(t[i]) {
			names = append(names, t[i])
			i++
			if i < len(t) && t[i].Is(".") {
				i++
				continue
			}
			break
		}
		if len(names) < 2 || len(names) > 3 || i >= len(t) || !t[i].Is("IS") {
			return nil, errUnsafe
		}
		tbl := sqltext.Table{Name: sqltext.Name(names[len(names)-2])}
		if len(names) == 3 {
			tbl.Schema = sqltext.Name(names[0])
		}
		return []reference{{Table: tbl, start: names[0].Start, end: names[len(names)-2].End}}, nil
	}
	ctes := make(map[string]bool)
	if t[0].Is("WITH") {
		for i := 1; i+2 < len(t); i++ {
			if t[i].Depth == 0 && sqltext.Identifier(t[i]) && t[i+1].Is("AS") && t[i+2].Is("(") {
				ctes[sqltext.Name(t[i])] = true
			}
		}
	}
	var out []reference
	from := make(map[int]bool)
	selectDepth := make(map[int]bool)
	commands := make(map[int]string)
	for i, tok := range t {
		if tok.Is("(") || tok.Is(")") {
			delete(selectDepth, tok.Depth+1)
			delete(from, tok.Depth+1)
			delete(commands, tok.Depth+1)
		}
		if tok.Is("SELECT") {
			selectDepth[tok.Depth] = true
		}
		if tok.Is("SELECT") || tok.Is("DELETE") || tok.Is("MERGE") {
			commands[tok.Depth] = strings.ToUpper(tok.Text)
		}
		if tok.Is("WHERE") || tok.Is("GROUP") || tok.Is("HAVING") || tok.Is("ORDER") || tok.Is("LIMIT") || tok.Is("UNION") || tok.Is("EXCEPT") || tok.Is("INTERSECT") || audit && (tok.Is("SET") || tok.Is("VALUES")) {
			from[tok.Depth] = false
		}
		isFrom := tok.Is("FROM") && (selectDepth[tok.Depth] || t[0].Is("SHOW") || audit && commands[tok.Depth] == "DELETE") || tok.Is("JOIN") || tok.Is("STRAIGHT_JOIN") || tok.Is("TABLE") || i == 0 && (tok.Is("DESC") || tok.Is("DESCRIBE"))
		if audit {
			isFrom = isFrom || tok.Is("UPDATE") && (i == 0 || t[0].Is("WITH")) || tok.Is("INTO") || tok.Is("REFERENCES") || tok.Is("ON") && t[0].Is("CREATE") && sqltext.Find(t[:i], "INDEX", 0) >= 0 || tok.Is("USING") && (commands[tok.Depth] == "DELETE" || commands[tok.Depth] == "MERGE")
		}
		if isFrom {
			from[tok.Depth] = true
		}
		if !isFrom && !(tok.Is(",") && from[tok.Depth]) {
			continue
		}
		if i+1 >= len(t) {
			return nil, errUnsafe
		}
		start := i + 1
		for audit && start < len(t) && (t[start].Is("IF") || t[start].Is("NOT") || t[start].Is("EXISTS") || t[start].Is("ONLY")) {
			start++
		}
		if start >= len(t) {
			return nil, errUnsafe
		}
		if t[start].Is("(") {
			if start+1 >= len(t) || !(t[start+1].Is("SELECT") || t[start+1].Is("WITH")) {
				return nil, errUnsafe
			}
			continue
		}
		ref, end := sqltext.TableAt(t, start)
		columnList := audit && (tok.Is("INTO") || tok.Is("REFERENCES") || tok.Is("TABLE") && t[0].Is("CREATE") || tok.Is("ON") && t[0].Is("CREATE"))
		if ref == nil || end < len(t) && (t[end].Is(".") || !columnList && t[end].Is("(")) {
			return nil, errUnsafe
		}
		if ref.Schema == "" && ctes[ref.Name] {
			continue
		}
		declaration := audit && tok.Is("TABLE") && t[0].Is("CREATE")
		out = append(out, reference{Table: *ref, start: t[start].Start, end: t[end-1].End, declaration: declaration})
		if audit && (tok.Is("TABLE") || tok.Is("INTO") || tok.Is("REFERENCES") || tok.Is("ON")) {
			from[tok.Depth] = false
		}
	}
	return out, nil
}
