package server

import (
	"context"
	"database/sql"
	"engine/api"
	"engine/internal/postgrescheck"
	"engine/internal/sqltext"
	"engine/queryguard"
	"fmt"
	"time"
)

// Business verification is an approved, read-only boolean assertion in the
// current transaction; neither inverse SQL nor a generic data recovery promise.
func verifyPostgresBusiness(ctx context.Context, tx *sql.Tx, stmt postgresStatement, schema string, cfg api.PostgresRules, production bool) (api.Finding, error) {
	governance := map[string]api.ObjectGovernance{}
	if err := api.DecodePostgresPolicy(cfg.PostgresGovernanceJSON, &governance); err != nil {
		return api.Finding{}, err
	}
	tokens, err := sqltext.Scan(stmt.original, sqltext.Options{Dialect: sqltext.Postgres})
	if err != nil {
		return api.Finding{}, err
	}
	relations, err := queryguard.PostgresRelationNames(tokens, schema, true)
	if err != nil {
		return api.Finding{}, err
	}
	seen := map[string]bool{}
	checked := 0
	for _, rel := range relations {
		key := rel.Schema + "." + rel.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		proof := governance[key].VerificationSQL
		if proof == "" {
			if production {
				return api.Finding{}, fmt.Errorf("PostgresPreCommitValidation：生产对象缺少批准的业务核验 SQL")
			}
			continue
		}
		t, err := sqltext.Scan(proof, sqltext.Options{Dialect: sqltext.Postgres})
		if err != nil || len(t) == 0 {
			return api.Finding{}, fmt.Errorf("PostgresPreCommitValidation：业务核验 SQL 无效")
		}
		policy := postgrescheck.Review(t, cfg, true)
		for _, f := range policy.Findings {
			if f.Action == "DENY" {
				return api.Finding{}, fmt.Errorf("PostgresPreCommitValidation：业务核验必须为可信只读布尔断言")
			}
		}
		safe, err := queryguard.Prepare(ctx, tx, proof, schema, "postgres")
		if err != nil {
			return api.Finding{}, fmt.Errorf("PostgresPreCommitValidation：业务核验目标或函数不可信")
		}
		verifyCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		passed, err := postgresBooleanAssertion(verifyCtx, tx, safe)
		cancel()
		if err != nil || !passed {
			return api.Finding{}, fmt.Errorf("PostgresPreCommitValidation：业务断言失败或结果未知，事务停止提交")
		}
		checked++
	}
	f := postgrescheck.Finding("PostgresPreCommitValidation", "write", "PASS", "ALLOW", "", "批准的只读业务断言通过，实际顶层行数另行核验")
	if checked == 0 {
		f.Status = "UNKNOWN"
		f.Action = "WARN"
		f.Reason = "BUSINESS_VERIFICATION_NOT_CONFIGURED"
		f.Message = "未配置业务断言，不将数据库提交成功解释为业务正确性已验收"
	}
	f.Source = "execution_verification"
	return f, nil
}

func postgresBooleanAssertion(ctx context.Context, tx *sql.Tx, text string) (bool, error) {
	rows, err := tx.QueryContext(ctx, text)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil || len(columns) != 1 || !rows.Next() {
		return false, fmt.Errorf("业务校验必须返回一行一列布尔值")
	}
	var passed bool
	if err := rows.Scan(&passed); err != nil {
		return false, err
	}
	if rows.Next() {
		return false, fmt.Errorf("业务校验返回多行")
	}
	return passed, rows.Err()
}
