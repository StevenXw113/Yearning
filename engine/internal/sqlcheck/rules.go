// Package sqlcheck implements Yearning's SQL policies over lexical facts.
// The database server remains the authority for SQL grammar and name resolution.
package sqlcheck

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"engine/internal/sqltext"
)

type Rule struct {
	Type      string
	Key       string
	Number    int32
	List      []string
	Format    string
	MaxLength int32
	Schema    string
	Comments  map[string]bool
	Keywords  map[string]bool
}

type Finding struct{ Title, Content string }

func Check(r *Rule, t []sqltext.Token, dialect sqltext.Dialect) *Finding {
	if violated(r, t, dialect) {
		return &Finding{Title: r.Type, Content: fmt.Sprintf("语句不符合审核规则 %s", r.Key)}
	}
	return nil
}

func violated(r *Rule, t []sqltext.Token, d sqltext.Dialect) bool {
	cmd := sqltext.Command(t)
	dml := cmd == "UPDATE" || cmd == "DELETE"
	create := cmd == "CREATE" && sqltext.Has(t, "TABLE")
	alter := cmd == "ALTER" && sqltext.Has(t, "TABLE")
	cols := columns(t)
	switch r.Type {
	case "STATEMENT_WHERE_REQUIRE_UPDATE_DELETE":
		// CTE write bodies must obey the same policy as the outer statement.
		for i, v := range t {
			if v.Is("UPDATE") || v.Is("DELETE") {
				if i > 0 && (t[i-1].Is("FOR") || t[i-1].Is("KEY") || t[i-1].Is("ON")) {
					continue
				}
				end := len(t)
				for j := i + 1; j < len(t); j++ {
					if t[j].Depth < v.Depth {
						end = j
						break
					}
				}
				if sqltext.Find(t[i:end], "WHERE", v.Depth) < 0 {
					return true
				}
			}
		}
	case "STATEMENT_DISALLOW_ORDER_BY":
		return dml && topSequence(t, "ORDER", "BY")
	case "STATEMENT_WHERE_NO_EQUAL_NULL":
		for i, v := range t {
			if !v.Is("WHERE") {
				continue
			}
			for j := i + 1; j < len(t); j++ {
				tok := t[j]
				if tok.Depth < v.Depth || tok.Depth == v.Depth && (tok.Is("RETURNING") || tok.Is("ORDER") || tok.Is("LIMIT") || tok.Is("GROUP") || tok.Is("UNION")) {
					break
				}
				if tok.Is("NULL") && (j > 0 && comparison(t[j-1]) || j+1 < len(t) && comparison(t[j+1])) {
					return true
				}
			}
		}
	case "STATEMENT_INSERT_MUST_SPECIFY_COLUMN":
		if cmd == "INSERT" || cmd == "REPLACE" {
			i := sqltext.Find(t, "INTO", 0)
			if i < 0 {
				i = 0
			}
			_, end := sqltext.TableAt(t, i+1)
			return end >= len(t) || !t[end].Is("(")
		}
	case "STATEMENT_INSERT_ROW_LIMIT":
		return int32(ValueRows(t)) > r.Number
	case "STATEMENT_DISALLOW_LIMIT":
		return d == sqltext.MySQL && dml && sqltext.Find(t, "LIMIT", 0) >= 0
	case "TABLE_REQUIRE_PK":
		return create && !sqltext.Has(t, "PRIMARY", "KEY")
	case "TABLE_COMMENT":
		if d == sqltext.Postgres && create {
			tbl := DDLTable(t)
			return tbl != nil && !r.Comments[tableKey(tbl, r.Schema)]
		}
		return d == sqltext.MySQL && create && !nonemptyOption(t, "COMMENT", 0)
	case "COLUMN_COMMENT":
		if d == sqltext.Postgres {
			tbl := DDLTable(t)
			if tbl != nil {
				for _, c := range cols {
					if !r.Comments[tableKey(tbl, r.Schema)+"."+sqltext.Name(c[0])] {
						return true
					}
				}
			}
		}
		if d == sqltext.MySQL {
			for _, c := range cols {
				if !nonemptyOption(c, "COMMENT", c[0].Depth) {
					return true
				}
			}
		}
	case "COLUMN_REQUIRE_DEFAULT":
		for _, c := range cols {
			if len(c) > 1 && (c[1].Is("TEXT") || c[1].Is("TINYTEXT") || c[1].Is("MEDIUMTEXT") || c[1].Is("LONGTEXT") || c[1].Is("BLOB") || c[1].Is("TINYBLOB") || c[1].Is("MEDIUMBLOB") || c[1].Is("LONGBLOB") || c[1].Is("JSON") || c[1].Is("TIMESTAMP")) {
				continue
			}
			if !sqltext.Has(c, "DEFAULT") && !sqltext.Has(c, "AUTO_INCREMENT") && !sqltext.Has(c, "IDENTITY") && !sqltext.Has(c, "GENERATED") && !sqltext.Has(c, "PRIMARY", "KEY") && !sqltext.Has(c, "SERIAL") && !sqltext.Has(c, "BIGSERIAL") {
				return true
			}
		}
	case "COLUMN_REQUIRE_NOT_NULL":
		for _, c := range cols {
			if len(c) > 1 && !c[1].Is("TIMESTAMP") && !sqltext.Has(c, "NOT", "NULL") {
				return true
			}
		}
	case "COLUMN_AUTO_INCREMENT_INITIAL_VALUE":
		if d == sqltext.MySQL {
			for i, v := range t {
				if v.Depth == 0 && v.Is("AUTO_INCREMENT") {
					j := i + 1
					if j < len(t) && t[j].Is("=") {
						j++
					}
					if j < len(t) {
						n, _ := strconv.ParseInt(t[j].Text, 10, 64)
						return n > int64(r.Number)
					}
				}
			}
		}
	case "COLUMN_AUTO_INCREMENT_MUST_UNSIGNED":
		if d == sqltext.MySQL {
			for _, c := range cols {
				if sqltext.Has(c, "AUTO_INCREMENT") && !sqltext.Has(c, "UNSIGNED") {
					return true
				}
			}
		}
	case "NAMING_INDEX_IDX":
		for i, v := range t {
			if (v.Is("INDEX") || v.Is("KEY")) && i+1 < len(t) && sqltext.Identifier(t[i+1]) && !(i > 0 && (t[i-1].Is("PRIMARY") || t[i-1].Is("FOREIGN"))) {
				if !nameOK(sqltext.Name(t[i+1]), r) {
					return true
				}
			}
		}
	case "NAMING_IDENTIFIER_NO_KEYWORD":
		if (create || alter) && r.Keywords == nil {
			return true
		}
		for _, c := range cols {
			if r.Keywords[strings.ToUpper(sqltext.Name(c[0]))] {
				return true
			}
		}
		if tbl := DDLTable(t); tbl != nil && r.Keywords[strings.ToUpper(tbl.Name)] {
			return true
		}
	case "INDEX_KEY_NUMBER_LIMIT":
		for i, v := range t {
			if v.Is("KEY") || v.Is("INDEX") || v.Is("UNIQUE") {
				j := i + 1
				for j < len(t) && t[j].Depth == v.Depth && !t[j].Is("(") {
					j++
				}
				if j < len(t) && t[j].Is("(") {
					k := j + 1
					for k < len(t) && t[k].Depth > v.Depth {
						k++
					}
					if int32(len(sqltext.Groups(t[j+1:k], v.Depth+1))) > r.Number {
						return true
					}
				}
			}
		}
	case "COLUMN_MAXIMUM_CHARACTER_LENGTH":
		for _, c := range cols {
			for i, v := range c {
				j := i + 1
				if v.Is("CHARACTER") && j < len(c) && c[j].Is("VARYING") {
					j++
				}
				if (v.Is("VARCHAR") || v.Is("CHAR") || v.Is("NVARCHAR") || v.Is("CHARACTER")) && j+1 < len(c) && c[j].Is("(") {
					n, _ := strconv.ParseInt(c[j+1].Text, 10, 32)
					if n > int64(r.Number) {
						return true
					}
				}
			}
		}
	case "NAMING_TABLE":
		if create {
			tbl := DDLTable(t)
			return tbl != nil && !nameOK(tbl.Name, r)
		}
	case "SYSTEM_CHARSET_ALLOWLIST", "SYSTEM_COLLATION_ALLOWLIST":
		if d == sqltext.MySQL {
			for i, v := range t {
				match := r.Type == "SYSTEM_CHARSET_ALLOWLIST" && (v.Is("CHARSET") || v.Is("CHARACTER") && i+1 < len(t) && t[i+1].Is("SET")) || r.Type == "SYSTEM_COLLATION_ALLOWLIST" && v.Is("COLLATE")
				if !match {
					continue
				}
				j := i + 1
				if v.Is("CHARACTER") {
					j++
				}
				if j < len(t) && t[j].Is("=") {
					j++
				}
				if j < len(t) && !inList(sqltext.Name(t[j]), r.List) {
					return true
				}
			}
		}
	case "COLUMN_REQUIRED":
		if create {
			names := map[string]bool{}
			for _, c := range cols {
				names[strings.ToLower(sqltext.Name(c[0]))] = true
			}
			for _, n := range r.List {
				if !names[strings.ToLower(n)] {
					return true
				}
			}
		}
	case "COLUMN_TYPE_DISALLOW_LIST":
		for _, c := range cols {
			if len(c) > 1 && inList(c[1].Text, r.List) {
				return true
			}
			if d == sqltext.Postgres && len(c) > 2 && c[1].Is("DOUBLE") && c[2].Is("PRECISION") && inList("double", r.List) {
				return true
			}
			if d == sqltext.Postgres && len(c) > 1 && ((c[1].Is("REAL") || c[1].Is("FLOAT4")) && inList("float", r.List) || c[1].Is("FLOAT8") && inList("double", r.List)) {
				return true
			}
		}
	case "TABLE_NO_FOREIGN_KEY":
		return sqltext.Has(t, "FOREIGN", "KEY") || sqltext.Has(t, "REFERENCES")
	case "TABLE_DISALLOW_PARTITION":
		return (create || alter) && sqltext.Has(t, "PARTITION", "BY")
	case "SYSTEM_VIEW_DISALLOW_CREATE":
		return cmd == "CREATE" && sqltext.Find(t, "VIEW", 0) >= 0 && sqltext.Find(t, "TABLE", 0) < 0
	case "COLUMN_DISALLOW_CHANGE_TYPE":
		return alter && (sqltext.Has(t, "MODIFY") || sqltext.Has(t, "CHANGE") || sqltext.Has(t, "TYPE"))
	case "COLUMN_DISALLOW_CHANGING_ORDER":
		return d == sqltext.MySQL && alter && (sqltext.Has(t, "FIRST") || sqltext.Has(t, "AFTER"))
	case "INDEX_PK_TYPE_LIMIT":
		if !create {
			return false
		}
		for _, c := range cols {
			if sqltext.Has(c, "PRIMARY", "KEY") && len(c) > 1 && !integer(c[1].Text) {
				return true
			}
		}
		for i := range t {
			if sqltext.Match(t, i, "PRIMARY", "KEY", "(") {
				for j := i + 3; j < len(t) && !t[j].Is(")"); j++ {
					if !sqltext.Identifier(t[j]) {
						continue
					}
					for _, c := range cols {
						if strings.EqualFold(sqltext.Name(c[0]), sqltext.Name(t[j])) && len(c) > 1 && !integer(c[1].Text) {
							return true
						}
					}
				}
			}
		}
	case "STATEMENT_MERGE_ALTER_TABLE":
		// This policy applies to a batch; CheckBatch handles it.
	default:
		return true
	}
	return false
}

func nameOK(name string, r *Rule) bool {
	if r.MaxLength > 0 && utf8.RuneCountInString(name) > int(r.MaxLength) {
		return false
	}
	if r.Format != "" {
		ok, err := regexp.MatchString(r.Format, name)
		return err == nil && ok
	}
	return true
}
func inList(s string, list []string) bool {
	for _, v := range list {
		if strings.EqualFold(s, v) {
			return true
		}
	}
	return false
}

func comparison(t sqltext.Token) bool { return t.Is("=") || t.Is("<") || t.Is(">") || t.Is("!") }
func integer(s string) bool {
	return inList(s, []string{"int", "integer", "bigint", "smallint", "tinyint", "mediumint", "serial", "bigserial", "smallserial", "int2", "int4", "int8"})
}
func topSequence(t []sqltext.Token, words ...string) bool {
	for i, v := range t {
		if v.Depth == 0 && sqltext.Match(t, i, words...) {
			return true
		}
	}
	return false
}
func nonemptyOption(t []sqltext.Token, key string, depth int) bool {
	for i, v := range t {
		if v.Depth == depth && v.Is(key) {
			j := i + 1
			if j < len(t) && t[j].Is("=") {
				j++
			}
			return j < len(t) && t[j].Literal && len(t[j].Text) > 2
		}
	}
	return false
}
func DDLTable(t []sqltext.Token) *sqltext.Table {
	if i := sqltext.Find(t, "TABLE", 0); i >= 0 {
		i++
		for i < len(t) && (t[i].Is("IF") || t[i].Is("NOT") || t[i].Is("EXISTS")) {
			i++
		}
		tbl, _ := sqltext.TableAt(t, i)
		return tbl
	}
	return nil
}

func tableKey(tbl *sqltext.Table, schema string) string {
	if tbl.Schema != "" {
		schema = tbl.Schema
	}
	return schema + "." + tbl.Name
}

func columns(t []sqltext.Token) [][]sqltext.Token {
	var out [][]sqltext.Token
	cmd := sqltext.Command(t)
	if cmd == "CREATE" && sqltext.Has(t, "TABLE") {
		i := sqltext.Find(t, "(", 0)
		if i < 0 {
			return nil
		}
		j := i + 1
		for j < len(t) && t[j].Depth > 0 {
			j++
		}
		for _, g := range sqltext.Groups(t[i+1:j], 1) {
			if len(g) > 1 && sqltext.Identifier(g[0]) && !constraint(g[0]) {
				out = append(out, g)
			}
		}
	} else if cmd == "ALTER" && sqltext.Has(t, "TABLE") {
		i := sqltext.Find(t, "TABLE", 0)
		_, end := sqltext.TableAt(t, i+1)
		for _, g := range sqltext.Groups(t[end:], 0) {
			if len(g) < 3 || !(g[0].Is("ADD") || g[0].Is("MODIFY") || g[0].Is("CHANGE")) {
				continue
			}
			change := g[0].Is("CHANGE")
			g = g[1:]
			if len(g) > 0 && g[0].Is("COLUMN") {
				g = g[1:]
			}
			if len(g) > 0 && g[0].Is("IF") {
				if len(g) < 4 {
					continue
				}
				g = g[3:]
			}
			if change && len(g) > 0 {
				g = g[1:]
			}
			if len(g) > 1 && g[0].Is("(") {
				end := 1
				for end < len(g) && g[end].Depth > g[0].Depth {
					end++
				}
				for _, part := range sqltext.Groups(g[1:end], g[0].Depth+1) {
					if len(part) > 1 && !constraint(part[0]) {
						out = append(out, part)
					}
				}
				continue
			}
			if len(g) > 1 && !constraint(g[0]) {
				out = append(out, g)
			}
		}
	}
	return out
}
func constraint(t sqltext.Token) bool {
	return t.Is("PRIMARY") || t.Is("UNIQUE") || t.Is("KEY") || t.Is("INDEX") || t.Is("CONSTRAINT") || t.Is("CHECK") || t.Is("FOREIGN") || t.Is("LIKE") || t.Is("EXCLUDE")
}

func ValueRows(t []sqltext.Token) int {
	if c := sqltext.Command(t); c != "INSERT" && c != "REPLACE" {
		return 0
	}
	i := sqltext.Find(t, "VALUES", 0)
	if i < 0 {
		return 0
	}
	n := 0
	for _, v := range t[i+1:] {
		if v.Depth == 0 && v.Is("(") {
			n++
		}
		if v.Depth == 0 && (v.Is("ON") || v.Is("RETURNING")) {
			break
		}
	}
	return n
}
