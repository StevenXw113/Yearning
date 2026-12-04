package fetch_test

import (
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
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"Yearning-go/src/router"
	"engine/api"

	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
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
	if r.Method != http.MethodPost || r.URL.Path != "/v1/check" {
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
	oldGeneral, oldLogger, oldDB, oldRule := model.C.General, model.DefaultLogger, model.DB(), model.GloRole.Load()
	t.Cleanup(func() {
		model.C.General, model.DefaultLogger = oldGeneral, oldLogger
		model.UseDB(oldDB)
		model.GloRole.Store(oldRule)
		permission.InvalidateAll()
	})
	model.C.General.RpcAddr = checkEngineServer.URL
	model.C.General.RpcToken = "offline-check-token"
	model.C.General.RpcTLSCA, model.C.General.RpcTLSCert, model.C.General.RpcTLSKey, model.C.General.RpcTLSServerName = "", "", "", ""
	model.C.General.SecretKey = "offline-handler-regression-secret"
	model.C.General.Lang = "en"
	model.DefaultLogger = yeelogger.DefaultLogger
	model.GloRole.Store(&engine.AuditRole{MaxAffectRows: 37})
	i18n.MakeBuild(i18n.CN)

	var stored model.CoreDataSource
	var readErr error
	var sourceReads int
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: checkNoSQL{t}, SkipInitializeWithVersion: true}), &gorm.Config{
		DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *[]string:
			*dest = []string{"mongo-source", "redis-source", "mysql-source"}
			tx.RowsAffected = 3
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
	permission.InvalidateAll()
	token, err := factory.JwtAuth(factory.Token{Username: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	app := yee.New()
	router.AddRouter(app)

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
			req := httptest.NewRequest(http.MethodPut, "/api/v2/fetch/test", strings.NewReader(string(body)))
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
				if got.RuleSet == nil || got.RuleSet.MaxAffectRows != 37 {
					t.Errorf("audit rule not forwarded: %+v", got.RuleSet)
				}
			default:
				t.Fatal("handler did not send a decodable Check request")
			}
		})
	}
}
