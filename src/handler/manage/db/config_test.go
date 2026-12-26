package db

import (
	"Yearning-go/internal/handlertest"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"engine/api"

	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// The GORM boundary stores rows in memory and rejects all actual SQL/network I/O.
type sourceStore struct {
	rule      *model.CoreRules
	source    model.CoreDataSource
	template  model.CoreWorkflowTpl
	writes    int
	failWrite bool
	failRead  bool
}

type sourceTx struct {
	*sourceStore
	original model.CoreDataSource
}

func (s *sourceStore) BeginTx(context.Context, *sql.TxOptions) (gorm.ConnPool, error) {
	return &sourceTx{s, s.source}, nil
}
func (s *sourceTx) Commit() error   { return nil }
func (s *sourceTx) Rollback() error { s.source = s.original; return nil }

func (*sourceStore) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, errors.New("unexpected SQL")
}
func (*sourceStore) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, errors.New("unexpected SQL")
}
func (*sourceStore) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("unexpected SQL")
}
func (*sourceStore) QueryRowContext(context.Context, string, ...any) *sql.Row {
	panic("unexpected SQL")
}

func sourceHarness(t *testing.T, source model.CoreDataSource) *sourceStore {
	t.Helper()
	i18n.MakeBuild(i18n.CN)
	s := &sourceStore{source: source}
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: s, SkipInitializeWithVersion: true}), &gorm.Config{
		DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
		if tx.Statement.Schema.Table != "core_data_sources" {
			return
		}
		values, ok := tx.Statement.Dest.(map[string]interface{})
		if !ok {
			t.Errorf("unexpected source update %T", tx.Statement.Dest)
			return
		}
		s.writes++
		if s.failWrite {
			tx.AddError(errors.New("write failed"))
			return
		}
		for column, value := range values {
			if column == "connection" && value != nil {
				encoded, ok := value.(string)
				if !ok {
					t.Errorf("connection must reach SQL as JSON, got %T", value)
					continue
				}
				var config api.ConnectionConfig
				if err := json.Unmarshal([]byte(encoded), &config); err != nil {
					t.Error(err)
				}
				s.source.Connection = &config
				continue
			}
			field := tx.Statement.Schema.LookUpField(column)
			if field == nil {
				t.Errorf("unknown source column %s", column)
				continue
			}
			if err := field.Set(tx.Statement.Context, reflect.ValueOf(&s.source).Elem(), value); err != nil {
				t.Error(err)
			}
		}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *[]model.CoreMemberRole:
			*dest = []model.CoreMemberRole{{Role: "system_admin"}}
			tx.RowsAffected = 1
		case *model.CoreMember:
			*dest = model.CoreMember{ID: 1, Username: "admin"}
			tx.RowsAffected = 1
		case *model.CoreRules:
			if _, ok := tx.Statement.Clauses["FOR"]; !ok {
				t.Error("rule binding not locked during save")
			}
			if s.rule != nil {
				*dest = *s.rule
				break
			}
			expr := tx.Statement.Clauses["WHERE"].Expression.(clause.Where).Exprs[0].(clause.Expr)
			if expr.SQL != "default_key = ?" {
				tx.AddError(gorm.ErrRecordNotFound)
				return
			}
			key := expr.Vars[0].(string)
			*dest = model.CoreRules{ID: 1, Dialect: key, Scope: "data_source", DefaultKey: &key, Definition: model.JSON(`{"dialect":"` + key + `","scope":"data_source","rules":[]}`)}
			if key == "hbase" {
				dest.Definition = model.JSON(`{"dialect":"hbase","scope":"data_source","rules":[{"id":"HBaseForceMask","enabled":true,"level":"error"}]}`)
			}
		case *model.CoreWorkflowTpl:
			if _, ok := tx.Statement.Clauses["FOR"]; !ok {
				t.Error("missing template lock")
			}
			*dest = s.template
		case *model.CoreDataSource:
			if s.failRead {
				tx.AddError(errors.New("query failed"))
				return
			}
			// This seam must receive an exact, parameterized source_id lookup.
			where, ok := tx.Statement.Clauses["WHERE"].Expression.(clause.Where)
			if !ok || len(where.Exprs) != 1 {
				t.Errorf("expected source_id filter")
				return
			}
			expr, ok := where.Exprs[0].(clause.Expr)
			if !ok || strings.Join(strings.Fields(expr.SQL), " ") != "source_id = ?" || len(expr.Vars) != 1 {
				t.Errorf("unsafe source_id lookup: %#v", where)
				return
			}
			if expr.Vars[0] != s.source.SourceId {
				tx.AddError(gorm.ErrRecordNotFound)
				return
			}
			*dest = s.source
		case *int64:
			*dest = 0
		case *[]model.CoreDataSource:
			var row model.CoreDataSource
			columns := []string{"*"}
			if len(tx.Statement.Selects) > 0 {
				columns = strings.Split(strings.Join(tx.Statement.Selects, ","), ",")
			}
			for _, column := range columns {
				if column == "*" {
					row = s.source
					break
				}
				field := tx.Statement.Schema.LookUpField(strings.TrimSpace(column))
				if field == nil {
					t.Errorf("unknown source column %s", column)
					continue
				}
				value := field.ReflectValueOf(tx.Statement.Context, reflect.ValueOf(&s.source).Elem()).Interface()
				if err := field.Set(tx.Statement.Context, reflect.ValueOf(&row).Elem(), value); err != nil {
					t.Error(err)
				}
			}
			*dest = []model.CoreDataSource{row}
		default:
			t.Errorf("unexpected source query %T", dest)
		}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Create().Replace("gorm:create", func(tx *gorm.DB) {
		s.writes++
		if s.failWrite {
			tx.AddError(errors.New("write failed"))
			return
		}
		source := tx.Statement.Dest.(*model.CoreDataSource)
		s.source = *source
		field := tx.Statement.Schema.LookUpField("connection")
		encoded, err := field.Serializer.Value(tx.Statement.Context, field, reflect.ValueOf(source).Elem(), source.Connection)
		if err != nil {
			t.Fatal(err)
		}
		if err := field.Serializer.Scan(tx.Statement.Context, field, reflect.ValueOf(&s.source).Elem(), encoded); err != nil {
			t.Fatal(err)
		}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB()
	model.UseDB(db)
	t.Cleanup(func() { model.UseDB(oldDB) })
	return s
}

func sourceRequest(t *testing.T, method, body string) *httptest.ResponseRecorder {
	return sourceRequestWithConnector(t, method, body, nil)
}

func sourceRequestWithConnector(t *testing.T, method, body string, connect func(*model.CoreDataSource) error) *httptest.ResponseRecorder {
	t.Helper()
	oldLogger := model.DefaultLogger
	model.DefaultLogger = yeelogger.DefaultLogger
	t.Cleanup(func() { model.DefaultLogger = oldLogger })
	app := yee.New()
	e := app.Group("", handlertest.Claims)
	if connect == nil {
		e.POST("/api/manage/db", ManageDBCreateOrEdit)
	} else {
		e.POST("/api/manage/db", func(c yee.Context) error { return manageDBCreateOrEdit(c, connect) })
	}
	e.PUT("/api/manage/db", SuperFetchSource)
	req := httptest.NewRequest(method, "/api/manage/db", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	token, err := factory.JwtAuth(factory.Token{Username: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", rec.Code, rec.Body.String())
	}
	return rec
}

func redisConfig(mode string) *api.ConnectionConfig {
	return &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "r1:6379", Port: 6379, Mode: mode}}
}
func mongoConfig(authDB string) *api.ConnectionConfig {
	return &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: "mongodb://m1:27017,m2:27017/?replicaSet=rs0", Port: 0, AuthDB: authDB}}
}
func responseCode(t *testing.T, response *httptest.ResponseRecorder) int {
	t.Helper()
	var result struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result.Code
}
func sourceBody(t *testing.T, action string, source model.CoreDataSource) string {
	t.Helper()
	b, err := json.Marshal(CommonDBPost{Tp: action, DB: source})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func TestFlowBinding(t *testing.T) {
	store := sourceHarness(t, model.CoreDataSource{})
	single := "general-single"
	for _, tc := range []struct {
		tag                       string
		dedicated, draft, allowed bool
	}{
		{"test", false, true, true}, {"stage", false, true, false}, {"stage", false, false, true},
		{"stage", true, false, false}, {"prod", false, false, false}, {"prod", true, false, true},
	} {
		store.template = model.CoreWorkflowTpl{ID: 1, Production: tc.dedicated, Draft: tc.draft, Steps: model.JSON(`[{},{}]`)}
		if !tc.dedicated {
			store.template.Preset = &single
		}
		err := model.DB().Transaction(func(tx *gorm.DB) error {
			return validateEnvironment(tx, &model.CoreDataSource{EnvironmentTag: tc.tag, FlowID: 1})
		})
		if (err == nil) != tc.allowed {
			t.Errorf("binding %+v: %v", tc, err)
		}
	}
}

func TestSaveConnection(t *testing.T) {
	for _, action := range []string{"create", "edit"} {
		for _, tc := range []struct {
			name   string
			dbType int
			config *api.ConnectionConfig
		}{
			{"standalone", model.DBTypeRedis, redisConfig("standalone")}, {"cluster", model.DBTypeRedis, redisConfig("cluster")}, {"proxy", model.DBTypeRedis, redisConfig("proxy")},
			{"mongo-auth", model.DBTypeMongoDB, mongoConfig("accounts")}, {"mongo-clear-auth", model.DBTypeMongoDB, mongoConfig("")},
			{"postgres", model.DBTypePostgreSQL, &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: "pg.internal", Port: 5432, Database: "business", SSLMode: "verify-full"}}},
		} {
			t.Run(action+"/"+tc.name, func(t *testing.T) {
				store := sourceHarness(t, model.CoreDataSource{SourceId: "source", DBType: tc.dbType, Connection: mongoConfig("old")})
				source := model.CoreDataSource{SourceId: "source", DBType: tc.dbType, IP: "legacy-ignored", Port: 1234, Connection: tc.config}
				response := sourceRequest(t, http.MethodPost, sourceBody(t, action, source))
				if responseCode(t, response) != 1200 {
					t.Fatalf("save failed: %s", response.Body)
				}
				if !reflect.DeepEqual(store.source.Connection, tc.config) {
					t.Fatalf("connection lost: %#v", store.source.Connection)
				}
			})
		}
	}
}
func TestFetchSourceReturnsConnectionWithoutSecrets(t *testing.T) {
	config := redisConfig("proxy")
	sourceHarness(t, model.CoreDataSource{SourceId: "source", DBType: model.DBTypeRedis, Connection: config, Password: "encrypted-password", CAFile: "ca-pem", Cert: "client-pem", KeyFile: "private-key"})
	response := sourceRequest(t, http.MethodPut, `{"current":1,"pageSize":10}`)
	var result struct {
		Payload struct {
			Data []model.CoreDataSource `json:"data"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if responseCode(t, response) != 1200 || len(result.Payload.Data) != 1 {
		t.Fatalf("list failed: %s", response.Body)
	}
	source := result.Payload.Data[0]
	if !reflect.DeepEqual(source.Connection, config) {
		t.Fatalf("list dropped connection: %#v", source.Connection)
	}
	if source.Password != "" || source.CAFile != "" || source.Cert != "" || source.KeyFile != "" {
		t.Fatal("list exposed secrets")
	}
}
func TestRejectInvalidConnectionBeforeWritesOrDial(t *testing.T) {
	for _, action := range []string{"create", "edit", "test"} {
		for _, config := range []string{
			"null", `{"kind":"redis","timeout":2,"redis":{"address":"r1","port":6379,"mode":"standalone"}}`,
			`{"kind":"mongodb","mongodb":{"address":"m1","port":27017,"auth_db":"admin"}}`,
			`{"kind":"redis","redis":{"address":"r1","port":6379,"mode":""}}`,
			`{"kind":"redis","redis":{"address":"r1","port":-1,"mode":"standalone"}}`,
			`{"kind":"redis","redis":{"address":"r1","port":6379,"mode":"standalone"},"mongodb":{"address":"m1","port":27017}}`,
			`{"kind":"redis","redis":{"address":"redis://user:private-secret@r1:6379","port":0,"mode":"standalone"}}`,
		} {
			t.Run(action+"/"+config, func(t *testing.T) {
				store := sourceHarness(t, model.CoreDataSource{})
				body := `{"tp":"` + action + `","db":{"db_type":3,"ip":"legacy","port":6379,"redis_mode":"standalone","connection":` + config + `}}`
				response := sourceRequest(t, http.MethodPost, body)
				if responseCode(t, response) == 1200 || store.writes != 0 {
					t.Fatalf("invalid connection accepted: %s", response.Body)
				}
				if strings.Contains(response.Body.String(), "private-secret") {
					t.Fatal("validation exposed URI secret")
				}
			})
		}
	}
}
func TestRejectUnknownConnectionFields(t *testing.T) {
	for _, action := range []string{"create", "edit", "test"} {
		for _, config := range []string{
			`{"kind":"redis","timeout":2,"redis":{"address":"r1","port":6379,"mode":"standalone"}}`,
			`{"kind":"redis","redis":{"address":"r1","port":6379,"mode":"standalone","password":"hidden-secret"}}`,
			`{"kind":"mongodb","mongodb":{"address":"m1","port":27017,"auth_db":"admin","option":{"nested":true}}}`,
		} {
			t.Run(action+config, func(t *testing.T) {
				store := sourceHarness(t, model.CoreDataSource{})
				dbType := "3"
				if strings.Contains(config, `"kind":"mongodb"`) {
					dbType = "2"
				}
				body := `{"tp":"` + action + `","db":{"db_type":` + dbType + `,"ca_file":"invalid-pem","connection":` + config + `}}`
				response := sourceRequest(t, http.MethodPost, body)
				if responseCode(t, response) == 1200 || store.writes != 0 {
					t.Fatalf("unknown field accepted: %s", response.Body)
				}
				if strings.Contains(response.Body.String(), "hidden-secret") {
					t.Fatal("bind exposed secret")
				}
			})
		}
	}
}
func TestConnectTestReceivesRedisMode(t *testing.T) {
	sourceHarness(t, model.CoreDataSource{})
	for _, mode := range []string{"standalone", "proxy", "cluster"} {
		t.Run(mode, func(t *testing.T) {
			config := redisConfig(mode)
			response := sourceRequestWithConnector(t, http.MethodPost, sourceBody(t, "test", model.CoreDataSource{DBType: model.DBTypeRedis, Connection: config, IP: "ignored", CAFile: "invalid-pem"}), func(source *model.CoreDataSource) error {
				if source.Connection == nil || source.Connection.Redis.Mode != mode || source.CAFile != "invalid-pem" {
					t.Fatal("connection settings lost before engine dispatch")
				}
				return errors.New("engine validation fixture")
			})
			if responseCode(t, response) == 1200 || !strings.Contains(response.Body.String(), "engine validation fixture") {
				t.Fatal("engine failure was not propagated")
			}
		})
	}
}
func TestSaveReportsPersistenceFailure(t *testing.T) {
	for _, action := range []string{"create", "edit"} {
		t.Run(action, func(t *testing.T) {
			store := sourceHarness(t, model.CoreDataSource{DBType: model.DBTypeRedis})
			store.failWrite = true
			response := sourceRequest(t, http.MethodPost, sourceBody(t, action, model.CoreDataSource{DBType: model.DBTypeRedis, Connection: redisConfig("standalone")}))
			if responseCode(t, response) == 1200 {
				t.Fatalf("write failure reported success: %s", response.Body)
			}
		})
	}
}

func TestHBaseSaveAndEdit(t *testing.T) {
	source := model.CoreDataSource{SourceId: "demo", DBType: model.DBTypeHBase, IsQuery: 1, EnvironmentTag: "test", Connection: &api.ConnectionConfig{Kind: "hbase", HBase: &api.HBaseConnectionConfig{Address: "localhost", Port: 9090, Namespace: "demo", ProbeTable: "events", Transport: "buffered", Protocol: "binary", AuthMode: "simple"}}}
	for _, action := range []string{"create", "edit"} {
		t.Run(action, func(t *testing.T) {
			store := sourceHarness(t, model.CoreDataSource{SourceId: "demo", DBType: model.DBTypeHBase})
			response := sourceRequest(t, http.MethodPost, sourceBody(t, action, source))
			if responseCode(t, response) != 1200 || store.source.IsQuery != 1 || !reflect.DeepEqual(store.source.Connection, source.Connection) {
				t.Fatalf("save failed: %s", response.Body)
			}
		})
	}
	store := sourceHarness(t, model.CoreDataSource{SourceId: "demo", DBType: model.DBTypeRedis})
	if responseCode(t, sourceRequest(t, http.MethodPost, sourceBody(t, "edit", source))) == 1200 || store.writes != 0 {
		t.Fatal("changed engine type")
	}
}

func TestHBaseBinding(t *testing.T) {
	valid := model.CoreRules{Dialect: "hbase", Scope: "data_source", Definition: model.JSON(`{"dialect":"hbase","scope":"data_source","rules":[{"id":"HBaseForceMask","enabled":true,"level":"error"}]}`)}
	if _, _, err := dbengine.ResolveDefinition(model.DBTypeHBase, &valid); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []model.CoreRules{
		{Dialect: "redis", Scope: valid.Scope, Definition: valid.Definition}, {Scope: valid.Scope, Definition: valid.Definition},
		{Dialect: "hbase", Scope: "global", Definition: valid.Definition}, {Dialect: "hbase", Scope: valid.Scope},
		{Dialect: "hbase", Scope: valid.Scope, Definition: model.JSON(`{}`)},
	} {
		if _, _, err := dbengine.ResolveDefinition(model.DBTypeHBase, &rule); err == nil {
			t.Errorf("accepted invalid binding: %+v", rule)
		}
	}
}
