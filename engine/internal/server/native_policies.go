package server

import (
	"context"
	"engine/api"
	"engine/internal/sqlcheck"
	"engine/internal/sqltext"
	"fmt"
	"strings"
)

func nativeAuditSupported(t []sqltext.Token) error {
	cmd := sqltext.Command(t)
	if cmd == "DO" || cmd == "CALL" || cmd == "EXECUTE" || cmd == "PREPARE" || cmd == "SET" || cmd == "USE" || cmd == "DELIMITER" {
		return fmt.Errorf("原生审核不支持 %s：会话变更或动态 SQL 无法在不执行的条件下完整审核", cmd)
	}
	if cmd == "CREATE" && (sqltext.Find(t, "FUNCTION", 0) >= 0 || sqltext.Find(t, "PROCEDURE", 0) >= 0 || sqltext.Find(t, "TRIGGER", 0) >= 0 || sqltext.Find(t, "EVENT", 0) >= 0) {
		return fmt.Errorf("原生审核暂不支持过程、函数、触发器或事件正文")
	}
	return nil
}

func prepareNativePolicies(ctx context.Context, s *nativeSQLSession, stmts []string, schema string, plan reviewPlan) error {
	var keywords map[string]bool
	for _, r := range plan.all() {
		if r.Type == "NAMING_IDENTIFIER_NO_KEYWORD" {
			q := "SELECT WORD FROM information_schema.KEYWORDS WHERE RESERVED=1"
			if s.options.Dialect == sqltext.Postgres {
				q = "SELECT word FROM pg_get_keywords() WHERE catcode='R'"
			}
			rows, err := s.conn.QueryContext(ctx, q)
			if err != nil {
				return fmt.Errorf("读取数据库保留字失败: %w", err)
			}
			keywords = map[string]bool{}
			for rows.Next() {
				var word string
				if err := rows.Scan(&word); err != nil {
					rows.Close()
					return err
				}
				keywords[strings.ToUpper(word)] = true
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return err
			}
			break
		}
	}
	comments := map[string]bool{}
	if s.options.Dialect == sqltext.Postgres {
		for _, text := range stmts {
			t, err := sqltext.Scan(text, s.options)
			if err != nil {
				return err
			}
			if len(t) < 6 || !sqltext.Match(t, 0, "COMMENT", "ON") || !(t[2].Is("TABLE") || t[2].Is("COLUMN")) {
				continue
			}
			names := []string{}
			i := 3
			for i < len(t) && !t[i].Is("IS") {
				if sqltext.Identifier(t[i]) {
					names = append(names, sqltext.Name(t[i]))
				} else if !t[i].Is(".") {
					break
				}
				i++
			}
			if i+1 >= len(t) || !t[i].Is("IS") {
				continue
			}
			want := 2
			if t[2].Is("COLUMN") {
				want = 3
			}
			if len(names) == want-1 {
				names = append([]string{schema}, names...)
			}
			if len(names) != want {
				continue
			}
			v := t[i+1]
			comments[strings.Join(names, ".")] = v.Literal && v.Text != "''" && v.Text != "$$$$"
		}
	}
	for _, r := range plan.all() {
		r.Schema = schema
		r.Comments = comments
		r.Keywords = keywords
	}
	return nil
}

// appendBatchPolicyCheck handles policies whose scope is the entire work order.
func appendBatchPolicyCheck(recs []*api.Record, stmts []string, o sqltext.Options, role *api.AuditRole) []*api.Record {
	if role == nil || role.DdlAllowMultiAlter {
		return recs
	}
	tables := map[string]int{}
	for _, text := range stmts {
		t, err := sqltext.Scan(text, o)
		if err != nil || sqltext.Command(t) != "ALTER" {
			continue
		}
		tbl := sqlcheck.DDLTable(t)
		if tbl != nil {
			tables[tbl.Schema+"."+tbl.Name]++
		}
	}
	for _, n := range tables {
		if n > 1 {
			level, status := uint32(1), "审核不通过"
			switch ruleLevel(role, "DDLAllowMultiAlter") {
			case ruleLevelWarn:
				level, status = 2, "警告"
			case ruleLevelObserve:
				level, status = 3, "观察"
			}
			return append(recs, &api.Record{Sql: "(整单校验)", Level: level, Status: status, Error: "[STATEMENT_MERGE_ALTER_TABLE] 同一张表存在多条 ALTER，请合并或开启 DDLAllowMultiAlter"})
		}
	}
	return recs
}
