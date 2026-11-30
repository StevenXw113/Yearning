package sqltext

import "strings"

type Table struct{ Schema, Name, Alias string }

func TableAt(t []Token, i int) (*Table, int) {
	if i >= len(t) || !Identifier(t[i]) {
		return nil, i
	}
	tbl := &Table{Name: Name(t[i])}
	i++
	if i+1 < len(t) && t[i].Is(".") && Identifier(t[i+1]) {
		tbl.Schema, tbl.Name = tbl.Name, Name(t[i+1])
		i += 2
	}
	return tbl, i
}

type DML struct {
	Command      string
	Table        *Table
	Single       bool
	HasWhere     bool
	SetColumns   []string
	Columns      []string
	Values       [][]Token
	UnsafeInsert bool
}

// InspectDML accepts a conservative subset for pre-image rollback. Complex
// statements still execute natively; binlog capture handles their rollback.
func InspectDML(t []Token) DML {
	n := DML{Command: Command(t)}
	if len(t) > 0 && t[0].Is("WITH") {
		n.UnsafeInsert = true
		return n
	}
	i := 0
	switch n.Command {
	case "INSERT", "REPLACE":
		i = Find(t, "INTO", 0)
		if i < 0 {
			i = 0
		}
		n.Table, i = TableAt(t, i+1)
		n.UnsafeInsert = n.Command == "REPLACE" || Has(t, "ON", "DUPLICATE", "KEY") || Find(t, "SELECT", 0) >= 0 || Find(t, "SET", 0) >= 0
		if i < len(t) && t[i].Is("(") {
			i++
			for i < len(t) && !t[i].Is(")") {
				if Identifier(t[i]) {
					n.Columns = append(n.Columns, Name(t[i]))
				} else if !t[i].Is(",") {
					n.UnsafeInsert = true
				}
				i++
			}
		}
		v := Find(t, "VALUES", 0)
		if v >= 0 {
			for j := v + 1; j < len(t); j++ {
				if t[j].Depth == 0 && t[j].Is("(") {
					start := j + 1
					j++
					for j < len(t) && t[j].Depth > 0 {
						j++
					}
					var row []Token
					for _, g := range Groups(t[start:j], 1) {
						if len(g) != 1 {
							n.UnsafeInsert = true
						}
						if len(g) > 0 {
							row = append(row, g[0])
						}
					}
					n.Values = append(n.Values, row)
				}
			}
		}
	case "UPDATE", "DELETE":
		i = Find(t, n.Command, 0) + 1
		if n.Command == "DELETE" {
			i = Find(t, "FROM", 0) + 1
		}
		for i < len(t) && (t[i].Is("LOW_PRIORITY") || t[i].Is("IGNORE")) {
			i++
		}
		n.Table, i = TableAt(t, i)
		if i < len(t) && t[i].Is("AS") {
			i++
			if i < len(t) && n.Table != nil {
				n.Table.Alias = Name(t[i])
				i++
			}
		} else if i < len(t) && Identifier(t[i]) && !t[i].Is("SET") && !t[i].Is("WHERE") && !t[i].Is("USING") && !t[i].Is("JOIN") && !t[i].Is("LEFT") && !t[i].Is("RIGHT") && !t[i].Is("INNER") && !t[i].Is("CROSS") {
			if n.Table != nil {
				n.Table.Alias = Name(t[i])
			}
			i++
		}
		n.Single = n.Table != nil && Find(t, "JOIN", 0) < 0 && Find(t, "USING", 0) < 0
		end := Find(t, "SET", 0)
		if n.Command == "DELETE" {
			end = Find(t, "WHERE", 0)
		}
		if end < 0 {
			end = len(t)
		}
		for _, v := range t[i:end] {
			if v.Is(",") {
				n.Single = false
			}
		}
		if n.Command == "DELETE" && len(t) > 1 && !t[1].Is("FROM") {
			n.Single = false
		}
		n.HasWhere = Find(t, "WHERE", 0) >= 0
		if n.Command == "UPDATE" {
			start := Find(t, "SET", 0) + 1
			end := Find(t, "WHERE", 0)
			if end < 0 {
				end = len(t)
			}
			if start > 0 && start < end {
				for _, g := range Groups(t[start:end], 0) {
					eq := Find(g, "=", 0)
					if eq > 0 && Identifier(g[eq-1]) {
						n.SetColumns = append(n.SetColumns, Name(g[eq-1]))
					} else {
						n.Single = false
					}
				}
			}
		}
	}
	return n
}

func TargetTables(t []Token) []Table {
	var out []Table
	cmd := Command(t)
	if cmd != "INSERT" && cmd != "REPLACE" && cmd != "UPDATE" && cmd != "DELETE" {
		return nil
	}
	if cmd == "INSERT" || cmd == "REPLACE" {
		i := Find(t, "INTO", 0)
		if i < 0 {
			i = 0
		}
		tbl, _ := TableAt(t, i+1)
		if tbl != nil {
			return []Table{*tbl}
		}
		return nil
	}
	for i, v := range t {
		if v.Depth != 0 {
			continue
		}
		if v.Is("UPDATE") || v.Is("INTO") || v.Is("FROM") || v.Is("JOIN") || v.Is("USING") {
			j := i + 1
			for j < len(t) && (t[j].Is("IGNORE") || t[j].Is("LOW_PRIORITY")) {
				j++
			}
			tbl, end := TableAt(t, j)
			if tbl != nil {
				out = append(out, *tbl)
			}
			if end < len(t) && t[end].Is("AS") {
				end += 2
			} else if end < len(t) && Identifier(t[end]) && !t[end].Is("SET") && !t[end].Is("WHERE") && !t[end].Is("JOIN") && !t[end].Is("LEFT") && !t[end].Is("RIGHT") && !t[end].Is("CROSS") && !t[end].Is("INNER") && !t[end].Is("ON") {
				end++
			}
			for end < len(t) && t[end].Is(",") {
				tbl, end = TableAt(t, end+1)
				if tbl == nil {
					break
				}
				out = append(out, *tbl)
			}
		}
	}
	return out
}

func Literal(t Token) (string, bool) {
	if t.Literal {
		return t.Text, true
	}
	if t.Is("NULL") || t.Is("TRUE") || t.Is("FALSE") {
		return strings.ToUpper(t.Text), true
	}
	if t.Text == "" {
		return "", false
	}
	for _, c := range t.Text {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	return t.Text, true
}
