package dorischeck

import (
	"engine/internal/sqltext"
	"fmt"
	"strconv"
	"strings"
)

// CreateTable contains explicit syntax facts; absent attributes remain unknown.
type CreateTable struct {
	Raw             string
	TableName       string
	HasDistribution bool
	Distribution    string
	Buckets         int
	ReplicationNum  int
	KeyModel        string
	Columns         []string
	KeyColumns      []string
	Properties      map[string]string
}

func Parse(text string) *CreateTable {
	stmt, _ := ParseWithOptions(text, sqltext.Options{Dialect: sqltext.MySQL})
	return stmt
}

// ParseWithOptions extracts only syntax tokens, never words inside comments or literals.
func ParseWithOptions(text string, options sqltext.Options) (*CreateTable, error) {
	tokens, err := sqltext.Scan(text, options)
	if err != nil {
		return nil, err
	}
	if !sqltext.Match(tokens, 0, "CREATE", "TABLE") {
		return nil, nil
	}
	i := 2
	if sqltext.Match(tokens, i, "IF", "NOT", "EXISTS") {
		i += 3
	}
	table, end := sqltext.TableAt(tokens, i)
	if table == nil || end >= len(tokens) || tokens[end].Is(".") {
		return nil, fmt.Errorf("无法解析 Doris 建表目标")
	}
	stmt := &CreateTable{Raw: text, TableName: table.Name, Properties: map[string]string{}}
	if table.Schema != "" {
		stmt.TableName = table.Schema + "." + table.Name
	}
	if !tokens[end].Is("(") {
		return nil, fmt.Errorf("仅支持显式列定义的 CREATE TABLE；CTAS/LIKE 需专项审核")
	}
	close := closing(tokens, end)
	if close < 0 {
		return nil, fmt.Errorf("建表列定义不完整")
	}
	for _, group := range sqltext.Groups(tokens[end+1:close], 1) {
		if len(group) < 2 || !sqltext.Identifier(group[0]) {
			return nil, fmt.Errorf("建表列定义无法解析")
		}
		stmt.Columns = append(stmt.Columns, sqltext.Name(group[0]))
	}
	if len(stmt.Columns) == 0 {
		return nil, fmt.Errorf("建表缺少列定义")
	}
	for i = close + 1; i < len(tokens); i++ {
		if tokens[i].Depth != 0 {
			continue
		}
		switch {
		case sqltext.Match(tokens, i, "DISTRIBUTED", "BY") && i+2 < len(tokens):
			kind := tokens[i+2]
			if !kind.Is("HASH") && !kind.Is("RANDOM") {
				return nil, fmt.Errorf("未知分桶方式")
			}
			stmt.HasDistribution, stmt.Distribution = true, strings.ToLower(kind.Text)
		case tokens[i].Is("BUCKETS") && i+1 < len(tokens):
			if !tokens[i+1].Is("AUTO") {
				stmt.Buckets, err = strconv.Atoi(tokens[i+1].Text)
				if err != nil || stmt.Buckets <= 0 {
					return nil, fmt.Errorf("BUCKETS 数值无效")
				}
			}
		case (tokens[i].Is("UNIQUE") || tokens[i].Is("DUPLICATE") || tokens[i].Is("AGGREGATE")) && i+2 < len(tokens) && tokens[i+1].Is("KEY") && tokens[i+2].Is("("):
			stmt.KeyModel = strings.ToLower(tokens[i].Text)
			end := closing(tokens, i+2)
			if end < 0 {
				return nil, fmt.Errorf("KEY 列定义不完整")
			}
			for _, group := range sqltext.Groups(tokens[i+3:end], 1) {
				if len(group) != 1 || !sqltext.Identifier(group[0]) {
					return nil, fmt.Errorf("KEY 列定义无法解析")
				}
				stmt.KeyColumns = append(stmt.KeyColumns, sqltext.Name(group[0]))
			}
		case tokens[i].Is("PROPERTIES") && i+1 < len(tokens) && tokens[i+1].Is("("):
			end := closing(tokens, i+1)
			if end < 0 {
				return nil, fmt.Errorf("PROPERTIES 不完整")
			}
			for _, group := range sqltext.Groups(tokens[i+2:end], 1) {
				if len(group) != 3 || !group[1].Is("=") || !group[0].Literal || !group[2].Literal {
					return nil, fmt.Errorf("PROPERTIES 必须使用明确的字面值键值对")
				}
				key, value := unquote(group[0].Text), unquote(group[2].Text)
				if _, duplicate := stmt.Properties[strings.ToLower(key)]; duplicate {
					return nil, fmt.Errorf("重复表属性")
				}
				stmt.Properties[strings.ToLower(key)] = value
			}
		}
	}
	if value, ok := stmt.Properties["replication_num"]; ok {
		stmt.ReplicationNum, err = strconv.Atoi(value)
		if err != nil || stmt.ReplicationNum < 1 {
			return nil, fmt.Errorf("replication_num 无效")
		}
	}
	return stmt, nil
}

func closing(tokens []sqltext.Token, start int) int {
	for i := start + 1; i < len(tokens); i++ {
		if tokens[i].Is(")") && tokens[i].Depth == tokens[start].Depth {
			return i
		}
	}
	return -1
}
func unquote(s string) string {
	if len(s) < 2 {
		return s
	}
	q := s[:1]
	return strings.ReplaceAll(s[1:len(s)-1], q+q, q)
}
