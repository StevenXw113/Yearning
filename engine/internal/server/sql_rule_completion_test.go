package server

import (
	"context"
	"engine/api"
	"engine/internal/sqltext"
	"strings"
	"testing"
)

func TestAdditionalSQLPolicies(t *testing.T) {
	for _, tc := range []struct {
		name, text, rule string
		configure        func(*api.AuditRole)
	}{
		{"nullable", "CREATE TABLE t(id int)", "DDLCheckColumnNullable", func(r *api.AuditRole) { r.DdlCheckColumnNullable = true }},
		{"primary", "CREATE TABLE t(code int PRIMARY KEY)", "DDLPrimaryKeyMust", func(r *api.AuditRole) { r.DdlPrimaryKeyMust = true }},
		{"auto", "CREATE TABLE t(id int PRIMARY KEY)", "DDLEnableAutoIncrement", func(r *api.AuditRole) { r.DdlEnableAutoIncrement = true }},
		{"rename", "RENAME TABLE app.t TO other.t", "DDLEnableAcrossDBRename", func(r *api.AuditRole) { r.DdlEnableAcrossDbRename = false }},
		{"index_name", "CREATE TABLE t(id int,KEY(id))", "DDLEnableNullIndexName", func(r *api.AuditRole) { r.DdlEnableNullIndexName = false }},
		{"index_count", "CREATE TABLE t(id int PRIMARY KEY,v int,KEY ix_v(v))", "DDLMaxKey", func(r *api.AuditRole) { r.DdlMaxKey = 1 }},
		{"insert_null", "INSERT INTO t(id) VALUES(NULL)", "DMLAllowInsertNull", func(r *api.AuditRole) { r.DmlAllowInsertNull = false }},
		{"conversion", "SELECT 1='1'", "DDLImplicitTypeConversion", func(r *api.AuditRole) { r.DdlImplicitTypeConversion = true }},
		{"subquery", "INSERT INTO t(id) SELECT 1", "DMLSelect", func(r *api.AuditRole) { r.DmlSelect = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for level, want := range map[string]uint32{"error": 1, "warn": 2, "observe": 3} {
				r := &api.AuditRole{DdlEnableAcrossDbRename: true, DdlEnableNullIndexName: true, DmlAllowInsertNull: true, RuleLevels: map[string]string{tc.rule: level}}
				tc.configure(r)
				rec := &api.Record{}
				checkAdditionalSQLPolicies(context.Background(), nil, tc.text, "app", sqltext.Options{Dialect: sqltext.MySQL}, r, rec, false, nil)
				if rec.Level != want || !strings.Contains(rec.Error, "["+tc.rule+"]") {
					t.Fatalf("%s: %+v", level, rec)
				}
			}
		})
	}
}

func TestAdditionalSQLPoliciesLiteralAndCast(t *testing.T) {
	r := &api.AuditRole{DdlEnableAcrossDbRename: true, DdlEnableNullIndexName: true, DmlSelect: true}
	for _, text := range []string{"INSERT INTO t(id) VALUES('SELECT NULL') /* SELECT NULL */", "INSERT INTO t(id) SELECT count(*) FROM other WHERE v IS NULL", "SELECT CAST('1' AS SIGNED)=1"} {
		r.DdlImplicitTypeConversion = strings.HasPrefix(text, "SELECT")
		rec := &api.Record{}
		checkAdditionalSQLPolicies(context.Background(), nil, text, "app", sqltext.Options{Dialect: sqltext.MySQL}, r, rec, false, nil)
		if strings.Contains(rec.Error, "DMLAllowInsertNull") || strings.Contains(rec.Error, "DDLImplicitTypeConversion") {
			t.Fatalf("literal/WHERE NULL/explicit CAST incorrectly flagged: %s: %+v", text, rec)
		}
		if strings.Contains(text, "VALUES") && strings.Contains(rec.Error, "DMLSelect") {
			t.Fatalf("literal incorrectly treated as subquery: %+v", rec)
		}
	}
}

func TestAdditionalSQLPoliciesBatchShape(t *testing.T) {
	r := &api.AuditRole{DdlEnableAcrossDbRename: true, DdlEnableNullIndexName: true, DmlAllowInsertNull: true, DdlMaxKey: 2, DdlPrimaryKeyMust: true}
	batch := map[string]*sqlPolicyShape{}
	for i, text := range []string{
		"CREATE TABLE t(id int PRIMARY KEY,v int,w int)",
		"ALTER TABLE t ADD KEY ix_v(v)",
		"ALTER TABLE t ADD KEY ix_w(w)",
		"ALTER TABLE t DROP COLUMN v",
	} {
		rec := &api.Record{}
		checkAdditionalSQLPolicies(context.Background(), nil, text, "app", sqltext.Options{Dialect: sqltext.MySQL}, r, rec, false, batch)
		if hit := strings.Contains(rec.Error, "DDLMaxKey"); hit != (i == 2) {
			t.Fatalf("batch statement %d: %+v", i, rec)
		}
	}
	if len(batch["app.t"].indexes) != 2 {
		t.Fatalf("dropped column index retained: %+v", batch["app.t"].indexes)
	}
}
