package roles

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestRuleWritesRejectInvalidNamespaces(t *testing.T) {
	i18n.MakeBuild(i18n.CN)
	// DryRun and replaced callbacks ensure no database or network I/O.
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: &policyPool{new(sql.DB)}, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, DryRun: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB()
	model.UseDB(db)
	t.Cleanup(func() { model.UseDB(oldDB) })
	var snapshot string
	writes, queries := 0, 0
	countWrite := func(*gorm.DB) { writes++ }
	if err := db.Callback().Create().Replace("gorm:create", countWrite); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Replace("gorm:update", countWrite); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		queries++
		history, ok := tx.Statement.Dest.(*model.CoreRuleSetHistory)
		if !ok {
			t.Fatalf("unexpected read: %T", tx.Statement.Dest)
		}
		*history = model.CoreRuleSetHistory{ID: 1, RuleId: 7, Before: model.JSON(snapshot)}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	e := yee.New()

	e.POST("/add", SuperRolesAdd)
	e.POST("/delete", SuperRoleDelete)
	e.POST("/update", SuperRoleUpdate)
	e.POST("/restore", SuperRoleRollback)
	for _, invalid := range []string{
		`{"hbase":{"HBaseForceMask":true}}`,
		`{"hbase":{"RuleLevel":{"HBaseRequireLimit":"warn"}}}`,
		`{"mongodb":{"typo":true}}`,
		`{"redis":{"typo":true}}`,
		`{"mongodb":{"MongoForbidWhere":true,"mongoforbidwhere":false}}`,
		`{"redis":{"RedisRequireTtl":true,"redis_require_ttl":false}}`,
		`{"mongodb":{"RuleLevel":{"MongoMaxAffectRows":"warn"}}}`,
		`{"redis":{"RuleLevel":{"RedisTypo":"warn"}}}`,
		`{"mongodb":{"RuleLevel":{"MongoForbidWhere":"off"}}}`,
		`{"redis":{"RuleLevel":{"RedisRequireTtl":"warning"}}}`,
		`{"mongodb":{"MongoMaxAffectRows":-1}}`,
		`{"redis":{"RedisMaxReadElements":-1}}`,
		`{"mongodb":{},"MongoDB":{}}`,
		`{"mongodb":{"MongoForbidWhere":true,"MongoForbidWhere":false}}`,
	} {
		for _, path := range []string{"/add", "/update", "/restore"} {
			t.Run(path+invalid, func(t *testing.T) {
				snapshot = invalid
				writes = 0
				queries = 0
				body := invalid
				if path == "/add" || path == "/update" {
					body = `{"id":7,"audit_role":` + invalid + "}"
				}
				if path == "/restore" {
					body = `{"id":1,"version":1}`
				}
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				e.ServeHTTP(rec, req)
				var result struct {
					Code int `json:"code"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
					t.Fatalf("invalid response %s: %v", rec.Body.String(), err)
				}
				if rec.Code != http.StatusOK || result.Code == 1200 || writes != 0 {
					t.Fatalf("invalid configuration persisted: response=%s writes=%d", rec.Body.String(), writes)
				}
				wantQueries := 0
				if path == "/restore" {
					wantQueries = 1
				}
				if queries != wantQueries {
					t.Fatalf("unexpected reads=%d want=%d", queries, wantQueries)
				}
			})
		}
	}
}

type policyPool struct{ gorm.ConnPool }
type policyTx struct{ *policyPool }

func (p *policyPool) BeginTx(context.Context, *sql.TxOptions) (gorm.ConnPool, error) {
	return &policyTx{p}, nil
}
func (*policyTx) Commit() error   { return nil }
func (*policyTx) Rollback() error { return nil }

// Exercise the real HTTP codecs and CRUD paths, with no DB connection or driver I/O.
func TestHBaseRuleLifecycle(t *testing.T) {
	i18n.MakeBuild(i18n.CN)
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: &policyPool{new(sql.DB)}, SkipInitializeWithVersion: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	old := model.DB()
	model.UseDB(db)
	t.Cleanup(func() { model.UseDB(old) })
	var stored model.CoreRules
	var snapshot model.CoreRuleSetHistory
	writes := 0
	if err := db.Callback().Create().Replace("gorm:create", func(tx *gorm.DB) {
		switch v := tx.Statement.Dest.(type) {
		case *model.CoreRules:
			v.ID = 7
			stored = *v
			writes++
		case *model.CoreRuleSetHistory:
			snapshot = *v
		default:
			t.Fatalf("unexpected create: %T", v)
		}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		switch v := tx.Statement.Dest.(type) {
		case *model.CoreRules:
			*v = stored
		case *model.CoreRuleSetHistory:
			*v = snapshot
		default:
			t.Fatalf("unexpected query: %T", v)
		}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
		v := tx.Statement.Dest.(map[string]any)
		stored.Version = v["version"].(uint)
		stored.Definition = v["definition"].(model.JSON)

		writes++
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	e := yee.New()
	e.POST("/add", SuperRolesAdd)
	e.POST("/delete", SuperRoleDelete)
	e.POST("/update", SuperRoleUpdate)
	e.POST("/rollback", SuperRoleRollback)
	e.POST("/import", SuperRuleSetImport)
	e.GET("/export", SuperRuleSetExport)
	e.GET("/manifest", SuperRuleCatalog)
	call := func(path, raw string, ok bool) string {
		t.Helper()
		method := "POST"
		if raw == "" {
			method = "GET"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		var res struct {
			Code    int             `json:"code"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &res) != nil || (res.Code == 1200) != ok {
			t.Fatalf("%s: %s", path, rec.Body.String())
		}
		return string(res.Payload)
	}
	if !strings.Contains(call("/manifest", "", true), `"HBaseMaxScanCells"`) || !strings.Contains(call("/manifest", "", true), `"mongodb"`) {
		t.Fatal("catalog routing")
	}

	const body = `{"desc":"read","dialect":"hbase","scope":"data_source","definition":{"dialect":"hbase","scope":"data_source","settings":{},"rules":[{"id":"HBaseForceMask","enabled":true,"level":"error"}]}}`
	call("/add", body, true)
	if stored.Definition == nil {
		t.Fatal("expected definition only")
	}
	source := &model.CoreDataSource{DBType: model.DBTypeHBase, RuleId: 7}
	checkRuntime := func(mask bool) {
		t.Helper()
		def, role, err := factory.CheckDataSourceRuleSet(source)
		if err != nil || def == nil || role == nil || role.ForceMask != mask || role.RequireLimit == mask {
			t.Fatalf("runtime diverged from stored policy: %v", err)
		}
	}
	checkRuntime(true)
	call("/update", `{"id":7,"version":1,`+strings.Replace(body[1:], "HBaseForceMask", "HBaseRequireLimit", 1), true)
	if !strings.Contains(string(stored.Definition), "HBaseRequireLimit") {
		t.Fatal("update lost")
	}
	checkRuntime(false)
	if stored.Version != 2 {
		t.Fatal("missed version increment")
	}
	call("/update", `{"id":7,"version":1,`+body[1:], false)
	call("/rollback", `{"id":1,"version":2}`, true)
	checkRuntime(true)
	exported := call("/export?rule_id=7", "", true)
	if !strings.Contains(exported, "HBaseForceMask") || strings.Contains(exported, "audit_role") {
		t.Fatal(exported)
	}
	call("/import?desc=copy&target_dialect=hbase", exported, true)
	call("/add", `{"default_key":"hbase",`+body[1:], false)
	call("/add", `{"default_key":null,`+body[1:], false)
	dialect := "hbase"
	stored.DefaultKey = &dialect
	stored.Desc = "read"
	call("/delete", `{"id":7,"version":1}`, false)
	const permission = `{"id":"HBaseAllowPut","enabled":true,"level":"error"},{"id":"HBaseAllowedTables","enabled":true,"level":"error","params":{"tables":"users"}},{"id":"HBaseAllowedFamilies","enabled":true,"level":"error","params":{"families":"f"}}`
	update := `{"id":7,"version":1,` + body[1:]
	unsafe := strings.Replace(update, `"rules":[`, `"rules":[`+permission+`,`, 1)
	call("/update", unsafe, false)
	call("/update", update, true)
	if stored.Version != 2 || stored.DefaultKey == nil {
		t.Fatal("default metadata lost")
	}
	call("/rollback", `{"id":1,"version":1}`, false)
	call("/rollback", `{"id":1,"version":2}`, true)
	if stored.Version != 3 {
		t.Fatal("rollback must increment version")
	}
	stored.DefaultKey = nil
	call("/add", strings.Replace(body, `"enabled":true`, `"enabled":false,"enabled":true`, 1), false)
	call("/import?desc=copy&target_dialect=hbase", strings.Replace(exported, `"enabled":true`, `"enabled":false,"enabled":true`, 1), false)
	call("/add", `{"dialect":"hbase","scope":"data_source","audit_role":{"hbase":{"HBaseForceMask":true}}}`, false)
	stored.Definition = model.JSON(`{"dialect":"hbase","scope":"data_source","rules":[]}`)
	if _, _, err := factory.CheckDataSourceRuleSet(source); err == nil {
		t.Fatal("invalid bound policy must not fall back")
	}
	if writes != 6 {
		t.Fatalf("writes=%d", writes)
	}
	const mongo = `{"desc":"mongo","dialect":"mongodb","scope":"data_source","definition":{"dialect":"mongodb","scope":"data_source","rules":[{"id":"mongo.multi_write","enabled":true,"level":"error"}]}}`
	call("/add", mongo, true)
	const empty = `{"id":7,"version":1,"desc":"mongo","dialect":"mongodb","scope":"data_source","definition":{"dialect":"mongodb","scope":"data_source","rules":[]}}`
	call("/update", empty, false)
	call("/update", `{"id":7,"version":1,`+strings.Replace(mongo[1:], `"enabled":true`, `"enabled":false`, 1), true)
	call("/rollback", `{"id":1,"version":2,"unexpected":true}`, false)
	call("/rollback", `{"id":1,"version":1,"version":2}`, false)
	if stored.Version != 2 {
		t.Fatal("unexpected write")
	}

}
