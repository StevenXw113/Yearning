package fetch_test

import (
	"Yearning-go/internal/handlertest"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"Yearning-go/src/engine"
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/lib/factory"

	"Yearning-go/src/model"
	"Yearning-go/src/router"
	"engine/api"
	"engine/ruleset"

	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// Only GORM boundary callbacks may supply rows; accidental SQL is a test failure.
type checkNoSQL struct{ t *testing.T }

func (s checkNoSQL) unexpected() error {
	s.t.Helper()
	s.t.Error("FetchSQLTest attempted real SQL")
	return errors.New("SQL disabled in handler regression test")
}
func (s checkNoSQL) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, s.unexpected()
}
func (s checkNoSQL) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, s.unexpected()
}
func (s checkNoSQL) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, s.unexpected()
}
func (s checkNoSQL) QueryRowContext(context.Context, string, ...any) *sql.Row { panic(s.unexpected()) }

// calls.Client caches its address for the entire test process, including -count
// iterations. The HTTP fixture therefore has the same lifetime. Its handler
// reports errors through a channel rather than retaining an expired testing.T.
var (
	checkEngineServer   *httptest.Server
	checkEngineRequests = make(chan api.CheckRequest, 16)
	checkEngineErrors   = make(chan error, 16)
	checkEngineCalls    atomic.Int32
)

func TestMain(m *testing.M) {
	checkEngineServer = httptest.NewServer(http.HandlerFunc(serveCheckEngine))
	code := m.Run()
	checkEngineServer.Close()
	os.Exit(code)
}

func serveCheckEngine(w http.ResponseWriter, r *http.Request) {
	checkEngineCalls.Add(1)
	if r.Method != http.MethodPost || r.URL.Path != "/check" {
		checkEngineErrors <- fmt.Errorf("unexpected engine request: %s %s", r.Method, r.URL.Path)
		http.Error(w, "unexpected endpoint", http.StatusBadRequest)
		return
	}
	if r.Header.Get("Authorization") != "Bearer offline-check-token" {
		checkEngineErrors <- errors.New("engine authorization not forwarded")
	}
	var req api.CheckRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		checkEngineErrors <- fmt.Errorf("decode Check request: %w", err)
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	checkEngineRequests <- req
	w.Header().Set("Content-Type", "application/json")
	record := &api.Record{Sql: "engine-check-marker", Level: 2}
	if req.Source.GetKind() == "redis" {
		record.Affected, record.AffectUnit = 2, "key"
	} else if req.Source.GetKind() == "mysql" {
		record.AffectRows = 7
	}
	if err := json.NewEncoder(w).Encode(api.CheckReply{Ok: true, Records: []*api.Record{record}}); err != nil {
		checkEngineErrors <- fmt.Errorf("encode Check reply: %w", err)
	}
}

func TestFetchSQLTestSendsStoredConnectionAndRejectsSourceReadFailure(t *testing.T) {
	requests := checkEngineRequests
	engineCalls := &checkEngineCalls
	t.Cleanup(func() {
		for len(checkEngineErrors) > 0 {
			t.Error(<-checkEngineErrors)
		}
	})
	oldGeneral, oldLogger, oldDB := model.C.General, model.DefaultLogger, model.DB()
	t.Cleanup(func() {
		model.C.General, model.DefaultLogger = oldGeneral, oldLogger
		model.UseDB(oldDB)

	})
	model.C.General.RpcAddr = checkEngineServer.URL
	model.C.General.RpcToken = "offline-check-token"
	model.C.General.RpcTLSCA, model.C.General.RpcTLSCert, model.C.General.RpcTLSKey, model.C.General.RpcTLSServerName = "", "", "", ""
	model.C.General.SecretKey = "offline-handler-regression-secret"
	model.C.General.Lang = "en"
	model.DefaultLogger = yeelogger.DefaultLogger
	i18n.MakeBuild(i18n.CN)

	var stored model.CoreDataSource
	var readErr error
	var sourceReads int
	var who string
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: checkNoSQL{t}, SkipInitializeWithVersion: true}), &gorm.Config{
		DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *model.CoreMember:
			who = tx.Statement.Clauses["WHERE"].Expression.(clause.Where).Exprs[0].(clause.Expr).Vars[0].(string)
			*dest = model.CoreMember{ID: 1, Username: who, RoleVersion: 1}
			tx.RowsAffected = 1
		case *[]model.CoreDataSource:
			*dest = []model.CoreDataSource{{ID: 1, SourceId: "mysql-source", EnvironmentTag: "test"}, {ID: 2, SourceId: "mongo-source", EnvironmentTag: "test"}, {ID: 3, SourceId: "redis-source", EnvironmentTag: "test"}}
			if stored.SourceId == "mysql-source" && stored.EnvironmentTag != "" {
				(*dest)[0].EnvironmentTag = stored.EnvironmentTag
				(*dest)[0].IsQuery = stored.IsQuery
			}
			tx.RowsAffected = 1
		case *[]string:
			*dest = []string{"mongo-source", "redis-source", "mysql-source"}
			tx.RowsAffected = 3
		case *[]model.CoreMemberRole:
			if who == "admin" {
				*dest = []model.CoreMemberRole{{Role: "system_admin"}}
			} else if who == "submitter" || who == "proddev" {
				*dest = []model.CoreMemberRole{{Role: "developer"}}
			}
			tx.RowsAffected = int64(len(*dest))
		case *model.CoreRules:
			e, _ := api.EngineByDBType(stored.DBType)
			base := &api.AuditRole{MaxAffectRows: 37, MongoRules: api.MongoRules{MongoMaxAffectRows: 37}, RedisRules: api.RedisRules{RedisMaxWriteKeys: 37}}
			def, err := ruleset.FromRole(ruleset.Dialect(e.Kind), base)
			if err != nil {
				t.Fatal(err)
			}
			*dest = model.CoreRules{ID: 7, Version: 1, DefaultKey: &e.Kind, Dialect: e.Kind, Scope: "data_source", Definition: factory.JsonStringify(def)}
			tx.RowsAffected = 1
		case *model.CoreDataSource:
			sourceReads++
			*dest = stored
			if readErr != nil {
				tx.AddError(readErr)
				return
			}
			tx.RowsAffected = 1
		case *[]model.CoreCustomRule:
			*dest = nil
		default:
			t.Errorf("unexpected GORM query destination %T", dest)
			tx.AddError(errors.New("unexpected GORM query"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	model.UseDB(db)

	token, err := factory.JwtAuth(factory.Token{Username: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	app := yee.New()
	router.MountBusinessAPI(app, handlertest.Claims)

	for _, tc := range []struct {
		name, sourceID, schema, command string
		stored                          model.CoreDataSource
		want                            api.DataSource
		readErr                         error
	}{
		{
			name: "mongodb typed connection", sourceID: "mongo-source", schema: "inventory", command: `db.items.insertOne({name:"book"})`,
			stored: model.CoreDataSource{SourceId: "mongo-source", DBType: 2, IP: "legacy-mongo.invalid", Port: 1, Username: "mongo-user", AuthDatabase: "legacy-auth", Connection: &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: "mongo-a.invalid,mongo-b.invalid", Port: 27018, AuthDB: "typed-auth"}}},
			want:   api.DataSource{SourceID: "mongo-source", Kind: "mongodb", Ip: "legacy-mongo.invalid", Port: 1, Username: "mongo-user", Password: "offline-password", AuthDb: "legacy-auth", Connection: &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: "mongo-a.invalid,mongo-b.invalid", Port: 27018, AuthDB: "typed-auth"}}},
		},
		{
			name: "redis typed cluster connection", sourceID: "redis-source", schema: "db0", command: "MSET item book other pen",
			stored: model.CoreDataSource{SourceId: "redis-source", DBType: 3, IP: "legacy-redis.invalid", Port: 2, Username: "redis-user", Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "redis-a.invalid,redis-b.invalid", Port: 6380, Mode: "cluster"}}},
			want:   api.DataSource{SourceID: "redis-source", Kind: "redis", Ip: "legacy-redis.invalid", Port: 2, Username: "redis-user", Password: "offline-password", Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "redis-a.invalid,redis-b.invalid", Port: 6380, Mode: "cluster"}}},
		},
		{
			name: "mysql legacy ip and TLS", sourceID: "mysql-source", schema: "inventory", command: "UPDATE items SET price=2 WHERE id=1",
			stored: model.CoreDataSource{SourceId: "mysql-source", DBType: 0, IP: "mysql.invalid", Port: 3307, Username: "mysql-user", CAFile: "ca-marker", Cert: "cert-marker", KeyFile: "key-marker"},
			want:   api.DataSource{SourceID: "mysql-source", Kind: "mysql", Ip: "mysql.invalid", Port: 3307, Username: "mysql-user", Password: "offline-password", Ca: "ca-marker", Cert: "cert-marker", Key: "key-marker"},
		},
		{
			name: "missing source is rejected", sourceID: "mysql-source", schema: "inventory", command: "DELETE FROM items WHERE id=1", readErr: gorm.ErrRecordNotFound,
		},
		{
			name: "source read error rejects even populated destination", sourceID: "mysql-source", schema: "inventory", command: "DELETE FROM items WHERE id=1", readErr: errors.New("offline source read failed"),
			stored: model.CoreDataSource{SourceId: "mysql-source", DBType: 0, IP: "stale-mysql.invalid", Port: 3306},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stored, readErr = tc.stored, tc.readErr
			if stored.SourceId != "" {
				stored.Password = enc.Encrypt(model.C.General.SecretKey, "offline-password")
				if stored.Password == "" {
					t.Fatal("could not prepare encrypted password")
				}
			}
			beforeCalls, beforeReads := engineCalls.Load(), sourceReads
			// Client-supplied connection fields must never override the stored source.
			body, err := json.Marshal(map[string]any{"source_id": tc.sourceID, "data_base": tc.schema, "sql": tc.command, "source": map[string]any{"ip": "attacker.invalid"}, "connection": map[string]any{"kind": "attacker.invalid"}})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPut, "/api/fetch/test", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			var response struct {
				Code    int             `json:"code"`
				Text    string          `json:"text"`
				Payload []engine.Record `json:"payload"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if sourceReads != beforeReads+1 {
				t.Errorf("source reads=%d, want one handler source lookup", sourceReads-beforeReads)
			}
			if tc.readErr != nil {
				if response.Code != 5555 || response.Text == "" {
					t.Errorf("source read failure must return an explicit rejection: %s", rec.Body.String())
				}
				if got := engineCalls.Load() - beforeCalls; got != 0 {
					t.Errorf("source read failure reached engine Check %d times", got)
				}
				for len(requests) > 0 {
					<-requests
				}
				return
			}
			if response.Code != 1200 || len(response.Payload) != 1 || response.Payload[0].SQL != "engine-check-marker" {
				t.Errorf("engine reply not returned: %s", rec.Body.String())
			}
			if len(response.Payload) == 1 {
				record := response.Payload[0]
				if tc.want.Kind == "redis" && (record.Affected != 2 || record.AffectedKnown || record.AffectUnit != "key") {
					t.Errorf("Redis detection estimate lost: %+v", record)
				}
				if tc.want.Kind == "mysql" && record.AffectRows != 7 {
					t.Errorf("legacy MySQL detection count changed: %+v", record)
				}
			}
			if got := engineCalls.Load() - beforeCalls; got != 1 {
				t.Fatalf("engine Check calls=%d, want 1", got)
			}
			select {
			case got := <-requests:
				if !reflect.DeepEqual(got.Source, &tc.want) {
					t.Errorf("Check source mismatch for %s (stored identity/connection/credentials/TLS must be preserved)", tc.name)
				}
				if got.Sql != tc.command || got.Schema != tc.schema || got.Mode != "write" || got.Lang != "en" {
					t.Errorf("Check command/schema/mode/language changed: %+v", got)
				}
				if got.RuleSet == nil || (tc.want.Kind == "mongodb" && got.RuleSet.MongoMaxAffectRows != 37) || (tc.want.Kind == "redis" && got.RuleSet.RedisMaxWriteKeys != 37) || (tc.want.Kind == "mysql" && got.RuleSet.MaxAffectRows != 37) {
					t.Errorf("audit rule not forwarded: %+v", got.RuleSet)
				}
			default:
				t.Fatal("handler did not send a decodable Check request")
			}
		})
	}

	t.Run("auto detection checks the resolved permission before engine review", func(t *testing.T) {
		readErr = nil
		stored = model.CoreDataSource{EnvironmentTag: "test", SourceId: "mysql-source", IP: "mysql.invalid", Port: 3306, Username: "mysql-user", Password: enc.Encrypt(model.C.General.SecretKey, "offline-password")}
		dmlToken, err := factory.JwtAuth(factory.Token{Username: "submitter"})
		if err != nil {
			t.Fatal(err)
		}
		readToken, err := factory.JwtAuth(factory.Token{Username: "read_only"})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			sql              string
			example, allowed bool
		}{
			{"UPDATE t SET x=1 WHERE id=1", false, true},
			{"UPDATE t SET x=1 WHERE id=1", true, false},
			{"ALTER TABLE t ADD x INT", false, false},
			{"ALTER TABLE t ADD x INT", true, false},
			{"UPDATE t SET x=1;DROP TABLE t", false, false},
		} {
			before := engineCalls.Load()
			body, _ := json.Marshal(map[string]any{"source_id": stored.SourceId, "sql": tc.sql, "data_base": "inventory", "auto_detect": true, "needs_dba_input": tc.example, "kind": 1})
			req := httptest.NewRequest(http.MethodPut, "/api/fetch/test", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			auth := dmlToken
			stored.IsQuery = 0
			if strings.HasPrefix(tc.sql, "ALTER") {
				stored.IsQuery = 1
				auth = readToken
			}
			req.Header.Set("Authorization", "Bearer "+auth)
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			var response struct {
				Code    int
				Payload struct {
					Change struct {
						Type      int
						Operation string `json:"change_operation"`
						model.ChangeReview
					}
					Records []engine.Record
				}
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || (response.Code == 1200) != tc.allowed {
				t.Fatalf("%s: %v %s", tc.sql, err, rec.Body.String())
			}
			if tc.allowed && (response.Payload.Change.Type != 1 || response.Payload.Change.Operation != "UPDATE") {
				t.Fatalf("missing classification: %s", rec.Body.String())
			}
			if tc.example && !strings.Contains(rec.Body.String(), common.ExampleSubmissionDisabled) {
				t.Fatal("legacy requests must not return a classification-only result")
			}
			if tc.allowed {
				change := response.Payload.Change
				if !change.TestExempt || change.RiskLevel != 2 || !strings.Contains(string(change.RiskSnapshot), `"impact":"7"`) || strings.Contains(rec.Body.String(), `"review_rules"`) {
					t.Fatal(rec.Body.String())
				}
				if len(response.Payload.Records) != 1 || engineCalls.Load() != before+1 {
					t.Fatal("missing full engine review")
				}
				<-requests
			} else if engineCalls.Load() != before || len(response.Payload.Records) != 0 {
				t.Fatal("unauthorized or example SQL dispatched")
			}
		}
	})

	t.Run("split preview is ordered and never a review", func(t *testing.T) {
		readErr = nil
		devToken, err := factory.JwtAuth(factory.Token{Username: "proddev"})
		if err != nil {
			t.Fatal(err)
		}
		opsToken, err := factory.JwtAuth(factory.Token{Username: "ops"})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			env, auth string
			allowed   bool
		}{{"staging", token, true}, {"test", token, false}, {"production", token, true}, {"staging", opsToken, false}, {"production", opsToken, false}, {"production", devToken, true}} {
			env := tc.env
			stored = model.CoreDataSource{SourceId: "mysql-source", EnvironmentTag: env}
			before := engineCalls.Load()
			req := httptest.NewRequest(http.MethodPut, "/api/fetch/test", strings.NewReader(`{"source_id":"mysql-source","data_base":"inventory","auto_detect":true,"sql":"ALTER TABLE t ADD x INT;UPDATE t SET v='a;b' WHERE id=1; CREATE INDEX ix ON t(x);"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+tc.auth)
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			var got struct {
				Code    int
				Payload struct {
					Change *struct{}
					Split  []struct {
						SQL  string
						Type int
					}
				}
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || engineCalls.Load() != before || got.Payload.Change != nil {
				t.Fatalf("unexpected review: %s", rec.Body.String())
			}
			parts := got.Payload.Split
			if !tc.allowed {
				if got.Code == 1200 || len(parts) != 0 {
					t.Fatalf("unauthorized project accepted for %s", env)
				}
				continue
			}
			if got.Code != 1200 || len(parts) != 3 || parts[0].Type != 0 || parts[1].Type != 1 || parts[2].Type != 0 || parts[1].SQL != "UPDATE t SET v='a;b' WHERE id=1" {
				t.Fatal(rec.Body.String())
			}
		}
	})
}
