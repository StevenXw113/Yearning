package factory

import (
	"database/sql"
	json "encoding/json/v2"
	"errors"
	"testing"

	"Yearning-go/src/model"
	"engine/api"
	"engine/ruleset"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Dry-run metadata store: only exact, parameterized default-key and ID reads.
func ruleStore(t *testing.T, rows ...*model.CoreRules) {
	t.Helper()
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: &sql.DB{}, SkipInitializeWithVersion: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		where := tx.Statement.Clauses["WHERE"].Expression.(clause.Where)
		expr := where.Exprs[0].(clause.Expr)
		if tx.Statement.Table != "core_rules" || len(expr.Vars) != 1 {
			t.Fatalf("unexpected query: %v", where)
		}
		for _, row := range rows {
			if expr.SQL == "default_key = ?" && row.DefaultKey != nil && *row.DefaultKey == expr.Vars[0] || expr.SQL == "id = ?" && int(row.ID) == expr.Vars[0] {
				*tx.Statement.Dest.(*model.CoreRules) = *row
				tx.RowsAffected = 1
				return
			}
		}
		tx.AddError(gorm.ErrRecordNotFound)
	}); err != nil {
		t.Fatal(err)
	}
	old := model.DB()
	model.UseDB(db)
	t.Cleanup(func() { model.UseDB(old) })
}

func policyDefinition(t *testing.T, key string, role *api.AuditRole) model.JSON {
	t.Helper()
	def, err := ruleset.FromRole(ruleset.Dialect(key), role)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDataSourcePolicyReloadAndIsolation(t *testing.T) {
	key := "mysql"
	def := model.CoreRules{ID: 4, Dialect: key, Scope: "data_source", DefaultKey: &key, Definition: policyDefinition(t, key, &api.AuditRole{DmlWhere: true, MaxAffectRows: 13})}
	custom := model.CoreRules{ID: 5, Dialect: key, Scope: "data_source", Definition: policyDefinition(t, key, &api.AuditRole{MaxAffectRows: 27})}
	ruleStore(t, &def, &custom)
	s := &model.CoreDataSource{}
	for _, want := range []uint{13, 17} {
		_, role, err := CheckDataSourceRuleSet(s)
		if err != nil || role == nil || role.MaxAffectRows != want || !role.DMLWhere {
			t.Fatalf("default not refreshed, want %d: %v", want, err)
		}
		def.Definition = policyDefinition(t, key, &api.AuditRole{DmlWhere: true, MaxAffectRows: 17})
	}
	s.RuleId = 5
	_, role, err := CheckDataSourceRuleSet(s)
	if err != nil || role == nil || role.MaxAffectRows != 27 || role.DMLWhere {
		t.Fatalf("custom policy not independent: %v", err)
	}
	for _, id := range []int{4, 6, -1} {
		s.RuleId = id
		if _, _, err := CheckDataSourceRuleSet(s); err == nil {
			t.Fatalf("accepted invalid binding %d", id)
		}
	}
	s.RuleId = 0
	def.Definition = model.JSON(`null`)
	if _, _, err := CheckDataSourceRuleSet(s); err == nil {
		t.Fatal("invalid default allowed")
	}
	def.DefaultKey = nil
	if _, _, err := CheckDataSourceRuleSet(s); err == nil {
		t.Fatal("missing default allowed")
	}
	if err := model.DB().Callback().Query().Replace("gorm:query", func(tx *gorm.DB) { tx.AddError(errors.New("metadata unavailable")) }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := CheckDataSourceRuleSet(s); err == nil {
		t.Fatal("read failure allowed")
	}
}

func TestCustomMongoAndRedisAreIndependent(t *testing.T) {
	for _, tc := range []struct {
		kind  int
		key   string
		input api.AuditRole
	}{
		{model.DBTypeMongoDB, "mongodb", api.AuditRole{MongoRules: api.MongoRules{MongoForbidDropCollection: true, MongoMaxAffectRows: 17}}},
		{model.DBTypeRedis, "redis", api.AuditRole{RedisRules: api.RedisRules{RedisMaxWriteKeys: 13}}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			row := model.CoreRules{ID: 9, Dialect: tc.key, Scope: "data_source", Definition: policyDefinition(t, tc.key, &tc.input)}
			ruleStore(t, &row)
			s := &model.CoreDataSource{DBType: tc.kind, RuleId: 9}
			def, role, err := CheckDataSourceRuleSet(s)
			if err != nil || def == nil || role == nil {
				t.Fatalf("custom rule without default: %v", err)
			}
			if tc.kind == model.DBTypeMongoDB && (!role.MongoForbidDropCollection || role.MongoMaxAffectRows != 17) {
				t.Fatal("lost MongoDB policy")
			}
			if tc.kind == model.DBTypeRedis && role.RedisMaxWriteKeys != 13 {
				t.Fatal("lost Redis policy")
			}
			s.DBType = 0
			if _, _, err := CheckDataSourceRuleSet(s); err == nil {
				t.Fatal("cross-dialect binding used")
			}
		})
	}
}
