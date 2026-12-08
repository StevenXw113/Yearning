package assistant

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/pingcap/tidb/pkg/parser/ast"
)

type planFact struct {
	Table      string   `json:"table"`
	AccessType string   `json:"access_type"`
	Index      string   `json:"index,omitempty"`
	Rows       *uint64  `json:"estimated_rows,omitempty"`
	Filtered   *float64 `json:"filtered_percent,omitempty"`
	Flags      []string `json:"flags,omitempty"`
}

// Only closed plan fields enter the model payload. Raw conditions, attached
// expressions, JSON paths and arbitrary Extra text may contain business values.
func structuredPlan(text string, m *runMapper) ([]planFact, bool) {
	out := []planFact{}
	if strings.TrimSpace(text) == "" {
		return out, false
	}
	add := func(row map[string]string) bool {
		table := row["table"]
		if actual, ok := m.aliasTable[strings.ToLower(table)]; ok {
			table = actual
		}
		if _, ok := m.tables[strings.ToLower(table)]; !ok {
			return false
		}
		access := strings.ToLower(row["type"])
		switch access {
		case "system", "const", "eq_ref", "ref", "fulltext", "ref_or_null", "index_merge", "unique_subquery", "index_subquery", "range", "index", "all":
		default:
			return false
		}
		fact := planFact{Table: m.name(m.tables, table), AccessType: access}
		if key := row["key"]; key != "" && !strings.EqualFold(key, "null") {
			if _, ok := m.indexes[strings.ToLower(key)]; !ok {
				return false
			}
			fact.Index = m.name(m.indexes, key)
		}
		if s := row["rows"]; s != "" {
			v, err := strconv.ParseUint(s, 10, 64)
			if err != nil || v > 1_000_000_000_000_000 {
				return false
			}
			fact.Rows = &v
		}
		if s := row["filtered"]; s != "" {
			v, err := strconv.ParseFloat(s, 64)
			if err != nil || !(v >= 0 && v <= 100) {
				return false
			}
			fact.Filtered = &v
		}
		extra := strings.ToLower(row["extra"])
		for _, flag := range []string{"using where", "using index", "using temporary", "using filesort", "using index condition", "using join buffer", "not exists", "distinct"} {
			if strings.Contains(extra, flag) {
				fact.Flags = append(fact.Flags, flag)
			}
		}
		out = append(out, fact)
		return len(out) <= 100
	}
	if strings.HasPrefix(strings.TrimSpace(text), "{") {
		var document any
		d := json.NewDecoder(strings.NewReader(text))
		d.UseNumber()
		if d.Decode(&document) != nil {
			return []planFact{}, false
		}
		var walk func(any) bool
		walk = func(node any) bool {
			switch v := node.(type) {
			case map[string]any:
				if name, ok := v["table_name"].(string); ok {
					row := map[string]string{"table": name}
					for target, key := range map[string]string{"type": "access_type", "key": "key", "rows": "rows_examined_per_scan", "filtered": "filtered"} {
						switch value := v[key].(type) {
						case string:
							row[target] = value
						case json.Number:
							row[target] = value.String()
						}
					}
					if !add(row) {
						return false
					}
				}
				for _, child := range v {
					if !walk(child) {
						return false
					}
				}
			case []any:
				for _, child := range v {
					if !walk(child) {
						return false
					}
				}
			}
			return true
		}
		if !walk(document) || len(out) == 0 {
			return []planFact{}, false
		}
		return out, true
	}
	var headers []string
	separator := "\t"
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "+-") {
			continue
		}
		if len(headers) == 0 && strings.Contains(line, "|") {
			separator = "|"
		}
		parts := strings.Split(strings.Trim(line, "|"), separator)
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if len(headers) == 0 {
			header := map[string]bool{}
			for _, key := range parts {
				header[strings.ToLower(key)] = true
			}
			if !header["table"] || !header["type"] {
				return []planFact{}, false
			}
			headers = parts
			continue
		}
		if len(parts) != len(headers) {
			return []planFact{}, false
		}
		row := map[string]string{}
		for i, key := range headers {
			row[strings.ToLower(key)] = parts[i]
		}
		if !add(row) {
			return []planFact{}, false
		}
	}
	return out, len(out) > 0
}

type nativeLiteralClipper struct{}

func (nativeLiteralClipper) Enter(n ast.Node) (ast.Node, bool) {
	if value, ok := n.(ast.ValueExpr); ok {
		if text, ok := value.GetValue().(string); ok && len([]rune(text)) > 256 {
			return ast.NewValueExpr(truncateContext(text), "utf8mb4", "utf8mb4_bin"), true
		}
	}
	return n, false
}
func (nativeLiteralClipper) Leave(n ast.Node) (ast.Node, bool) { return n, true }
func nativeContextSQL(sql string) (string, error) {
	n, err := parseSQL(sql)
	if err != nil {
		return "", err
	}
	n.Accept(nativeLiteralClipper{})
	return restoreSQL(n)
}
