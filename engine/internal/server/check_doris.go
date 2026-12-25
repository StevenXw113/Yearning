package server

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"engine/api"
	"engine/internal/dorischeck"
	"engine/internal/sqltext"
	"engine/queryguard"
)

func checkDoris(ctx context.Context, req *api.CheckRequest) *api.CheckReply {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := sqltext.Split(req.Sql, sqltext.Options{Dialect: sqltext.MySQL}); err != nil {
		return &api.CheckReply{Ok: true, Records: []*api.Record{dorisBlockedRecord(req.Sql, req.Schema, "DORIS.COM.001", "PARSER_UNSUPPORTED", err.Error())}}
	}
	db, conn, options, err := openDoris(ctx, req.Source, req.Schema)
	if err != nil {
		return &api.CheckReply{Ok: true, Records: []*api.Record{dorisBlockedRecord(req.Sql, req.Schema, "DORIS.COM.002", "METADATA_UNAVAILABLE", "Doris 元数据连接不可用，请检查连接、权限及网络")}}
	}
	defer db.Close()
	defer conn.Close()
	return checkDorisConnection(ctx, req, conn, options)
}

func checkDorisConnection(ctx context.Context, req *api.CheckRequest, conn *sql.Conn, options sqltext.Options) *api.CheckReply {
	statements, err := sqltext.Split(req.Sql, options)
	if err != nil || len(statements) == 0 {
		return &api.CheckReply{Error: "Doris SQL 拆分失败"}
	}
	records := make([]*api.Record, 0, len(statements))
	sharedPlan := dorisSharedSQLRules(req.RuleSet)
	for _, text := range statements {
		tokens, err := sqltext.Scan(text, options)
		if err != nil {
			records = append(records, dorisBlockedRecord(text, req.Schema, "DORIS.COM.001", "PARSER_UNSUPPORTED", err.Error()))
			continue
		}
		rec := &api.Record{Sql: text, Schema: req.Schema, Status: "审核通过"}
		records = append(records, rec)
		if finding := dorisStatementPolicy(text, tokens, req.Mode); finding != nil {
			addDorisFinding(rec, *finding)
			continue
		}
		cmd := sqltext.Command(tokens)
		checkDorisSharedPolicies(rec, req.RuleSet, tokens, sharedPlan)
		checkAdditionalSQLPolicies(ctx, conn, text, req.Schema, options, req.RuleSet, rec, true, nil)
		advisePolicy(req.Source, rec)
		switch cmd {
		case "CREATE":
			stmt, err := dorischeck.ParseWithOptions(text, options)
			if err != nil || stmt == nil {
				addDorisFinding(rec, dorisUnknown("DORIS.COM.001", "PARSER_UNSUPPORTED", "仅支持显式列定义的 Doris OLAP 建表语句", "DENY"))
				continue
			}
			if err := dorisCreateSyntax(text, tokens, options); err != nil {
				addDorisFinding(rec, dorisUnknown("DORIS.COM.001", "PARSER_UNSUPPORTED", err.Error(), "DENY"))
				continue
			}
			if stmt.KeyModel == "" {
				addDorisFinding(rec, dorisHit("DORIS.DDL.007", "MEDIUM", "WARN", "请显式声明 DUPLICATE/UNIQUE/AGGREGATE KEY 模型"))
			}
			for _, f := range dorischeck.Check(text, dorischeck.ConfigFromAPI(req.RuleSet)) {
				action := "WARN"
				if f.Level == dorischeck.LevelError {
					action = "DENY"
				} else if f.Level == dorischeck.LevelObserve {
					action = "OBSERVE"
				}
				addDorisFinding(rec, dorisHit(f.Rule, "MEDIUM", action, f.Message))
			}
			advisePolicy(req.Source, rec)
			if req.RuleSet != nil && req.RuleSet.DorisBucketLimit > 0 && stmt.Buckets == 0 {
				addDorisFinding(rec, dorisUnknown("DorisBucketLimit", "CAPABILITY_UNVERIFIED", "未显式设置桶数，无法证明不超过规则上限", "DENY"))
			}
			if req.RuleSet != nil && req.RuleSet.DorisReplicationNum > 0 && stmt.ReplicationNum == 0 {
				addDorisFinding(rec, dorisUnknown("DorisReplicationNum", "METADATA_MISSING", "未显式设置 replication_num，无法核实可靠性基线", "DENY"))
			}
			addDorisFinding(rec, api.DorisFinding{RuleID: "DORIS.COM.001", Status: "PASS", Action: "ALLOW", Message: "已检查受支持的建表语法；最终类型与版本合法性由目标实例执行时校验"})
		case "INSERT", "UPDATE", "DELETE":
			if err := dorisDMLSyntax(text, cmd, options); err != nil {
				addDorisFinding(rec, dorisUnknown("DORIS.COM.001", "PARSER_UNSUPPORTED", err.Error(), "DENY"))
				continue
			}
			dml := sqltext.InspectDML(tokens)
			if dml.Table == nil {
				addDorisFinding(rec, dorisUnknown("DORIS.COM.002", "OBJECT_UNRESOLVED", "无法可靠解析写入目标", "DENY"))
				continue
			}
			model, err := dorisTableModel(ctx, conn, req.Schema, *dml.Table, options)
			if err != nil {
				addDorisFinding(rec, dorisUnknown("DORIS.COM.002", "METADATA_UNAVAILABLE", "目标表结构或模型不可用，请核对库表与权限", "DENY"))
				continue
			}
			rec.Table = model.TableName
			dorisDMLModel(rec, tokens, dml, model)
			if rec.Level == 1 {
				continue
			}
			safe, err := queryguard.PrepareAudit(ctx, conn, text, req.Schema, "doris")
			if err != nil {
				addDorisFinding(rec, dorisUnknown("DORIS.COM.003", "OBJECT_OR_FUNCTION_UNVERIFIED", "无法确认所有依赖都是可访问的原生基表和允许的内置函数", "DENY"))
				continue
			}
			if cmd == "INSERT" {
				if err := dorisExplain(ctx, conn, safe); err != nil {
					addDorisFinding(rec, dorisUnknown("DORIS.COM.001", "PLAN_UNAVAILABLE", "Doris 无法规划该 INSERT；语法、权限或能力尚未确认", "DENY"))
					continue
				}
			}
			if sqltext.Find(tokens, "SELECT", 0) >= 0 || cmd == "UPDATE" || cmd == "DELETE" {
				addDorisFinding(rec, dorisUnknown("DORIS.QRY.001", "SCAN_ESTIMATE_UNAVAILABLE", "未取得可靠扫描量与修改范围估算；输出 cardinality 不代表扫描或影响行数", "WARN"))
			}
		case "SELECT":
			safe, err := queryguard.Prepare(ctx, conn, text, req.Schema, "doris")
			if err != nil {
				addDorisFinding(rec, dorisUnknown("DORIS.COM.003", "OBJECT_OR_FUNCTION_UNVERIFIED", "查询依赖或函数无法确认为受支持的只读原生对象", "DENY"))
				continue
			}
			if err := dorisExplain(ctx, conn, safe); err != nil {
				addDorisFinding(rec, dorisUnknown("DORIS.COM.001", "PLAN_UNAVAILABLE", "Doris 查询计划不可用，请检查语法、权限或目标能力", "DENY"))
				continue
			}
			addDorisFinding(rec, dorisUnknown("DORIS.QRY.001", "SCAN_ESTIMATE_UNAVAILABLE", "已获取只规划的执行计划；扫描字节、内存和耗时仍未知，结果 LIMIT 不代表上游计算受限", "WARN"))
		case "DROP", "TRUNCATE":
			if cmd == "TRUNCATE" && req.RuleSet != nil && req.RuleSet.GetDdlForbidTruncate() {
				addDorisFinding(rec, dorisHit("DDLForbidTruncate", "HIGH", "DENY", "规则集禁止 TRUNCATE，DBA 特批不能豁免"))
				continue
			}
			if err := dorisDestructiveSyntax(tokens); err != nil {
				addDorisFinding(rec, dorisUnknown("DORIS.COM.001", "PARSER_UNSUPPORTED", err.Error(), "DENY"))
				continue
			}
			if _, err := queryguard.PrepareAudit(ctx, conn, text, req.Schema, "doris"); err != nil {
				addDorisFinding(rec, dorisUnknown("DORIS.COM.002", "METADATA_UNAVAILABLE", "目标表无法核实或属于非原生对象", "DENY"))
				continue
			}
			addDorisFinding(rec, dorisHit("DORIS.DDL.001", "HIGH", "REQUIRE_APPROVAL", "删除或清空数据需要专项 DBA 审批及明确恢复方案；平台不生成通用反向 SQL"))
		}
	}
	before := len(records)
	records = appendMultiDDLCheck(records, statements, req.RuleSet)
	adviseBatch(req.Source, records, before)
	return &api.CheckReply{Ok: true, Records: records}
}

func dorisExplain(ctx context.Context, conn *sql.Conn, text string) error {
	rows, err := conn.QueryContext(ctx, "EXPLAIN "+text)
	if err != nil {
		return err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	total, count := 0, 0
	for rows.Next() {
		values := make([]sql.RawBytes, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return err
		}
		count++
		for _, value := range values {
			total += len(value)
		}
		if total > 1024*1024 || count > 10000 {
			return fmt.Errorf("执行计划超过审核预算")
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count == 0 {
		return fmt.Errorf("执行计划为空")
	}
	return nil
}

func dorisHit(id, risk, action, message string) api.DorisFinding {
	return api.DorisFinding{RuleID: id, Status: "HIT", Risk: risk, Action: action, Message: message}
}
func dorisUnknown(id, reason, message, action string) api.DorisFinding {
	return api.DorisFinding{RuleID: id, Status: "UNKNOWN", Reason: reason, Risk: "HIGH", Action: action, Message: message}
}
func dorisBlockedRecord(text, schema, id, reason, message string) *api.Record {
	rec := &api.Record{Sql: text, Schema: schema}
	addDorisFinding(rec, dorisUnknown(id, reason, message, "DENY"))
	return rec
}
func addDorisFinding(rec *api.Record, f api.DorisFinding) {
	rec.DorisFindings = append(rec.DorisFindings, f)
	if f.Status == "PASS" || f.Status == "NOT_APPLICABLE" {
		return
	}
	rec.RuleIDs = append(rec.RuleIDs, f.RuleID)
	if rec.RuleID == "" {
		rec.RuleID = f.RuleID
	}
	if rec.Error != "" {
		rec.Error += "；"
	}
	rec.Error += "[" + f.RuleID + " " + f.Status + "] " + f.Message
	if f.Action == "DENY" {
		rec.Level, rec.Status = 1, "审核不通过"
	} else if f.Action == "OBSERVE" {
		if rec.Level == 0 || rec.Level == 3 {
			rec.Level, rec.Status = 3, "观察"
		}
	} else if rec.Level != 1 {
		rec.Level, rec.Status = 2, "警告"
	}
}
