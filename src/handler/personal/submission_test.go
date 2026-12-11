package personal

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"Yearning-go/src/engine"
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/assistantcrypto"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"engine/api"
	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/gorm"
)

type submissionExchange struct {
	reply    *api.CheckReply
	replies  []*api.CheckReply
	status   int
	requests chan api.CheckRequest
	calls    atomic.Int32
}

var activeSubmission atomic.Pointer[submissionExchange]

func serveSubmissionCheck(w http.ResponseWriter, r *http.Request) {
	current := activeSubmission.Load()
	if current == nil {
		http.Error(w, "unexpected check", http.StatusUnauthorized)
		return
	}
	var request api.CheckRequest
	if json.NewDecoder(r.Body).Decode(&request) != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	current.requests <- request
	index := int(current.calls.Add(1)) - 1
	if current.status != 0 {
		w.WriteHeader(current.status)
		return
	}
	reply := current.reply
	if index < len(current.replies) {
		reply = current.replies[index]
	}
	_ = json.NewEncoder(w).Encode(reply)
}

func TestChangeSubmissionAudit(t *testing.T) {
	oldGeneral, oldRules, oldLogger := model.C.General, model.GloRole.Load(), model.DefaultLogger
	t.Cleanup(func() {
		model.C.General = oldGeneral
		model.GloRole.Store(oldRules)
		model.DefaultLogger = oldLogger
		activeSubmission.Store(nil)
	})
	i18n.MakeBuild(i18n.CN)
	model.DefaultLogger = yeelogger.DefaultLogger
	model.C.General.SecretKey = "offline-submission-regression-secret"
	model.C.General.RpcAddr = autoTaskEngineURL
	model.C.General.RpcTLSCA, model.C.General.RpcTLSCert, model.C.General.RpcTLSKey = "", "", ""
	token, err := factory.JwtAuth(factory.Token{Username: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	workflow := model.CoreWorkflowTpl{ID: 1, Steps: model.JSON(`[{"auditor":["submitter"]},{"auditor":["reviewer"]}]`)}
	for _, sourceCase := range []struct {
		kind, command, highRisk, database string
		dbType, orderType                 int
		connection                        *api.ConnectionConfig
	}{
		{kind: "mysql", dbType: 0, command: "CREATE TEMPORARY TABLE _test_ts (modified_time TIMESTAMP DEFAULT NULL)", highRisk: "DROP TABLE fixture", database: "inventory"},
		{kind: "postgres", dbType: model.DBTypePostgreSQL, command: "CREATE TABLE fixture (id integer)", highRisk: "DROP TABLE fixture", database: "app", connection: &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: "stored-postgres.invalid", Port: 5433, Database: "inventory", SSLMode: "disable"}}},
		{kind: "doris", dbType: model.DBTypeDoris, command: "CREATE TABLE fixture (id INT) DISTRIBUTED BY HASH(id) BUCKETS 1", highRisk: "DROP TABLE fixture", database: "inventory"},
		{kind: "mongodb", dbType: model.DBTypeMongoDB, orderType: 1, command: `{"insert":"fixture","documents":[{"value":1}]}`, highRisk: `{"drop":"fixture"}`, database: "inventory", connection: &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: "stored-mongo.invalid", Port: 27018, AuthDB: "admin"}}},
		{kind: "redis", dbType: model.DBTypeRedis, orderType: 1, command: "SET fixture value EX 60", highRisk: "RENAME fixture target", database: "db3", connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "stored-redis.invalid", Port: 6380, Mode: "standalone"}}},
	} {
		for _, tc := range []struct {
			name, command, wantError string
			reply                    *api.CheckReply
			status                   int
			custom                   []model.CoreCustomRule
			customErr, ruleErr       bool
			noRule, sample           bool
			queryType                bool
			wrongType                bool
			laterItem                bool
		}{
			{name: "timestamp 1067", wantError: "1067", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 1, Error: "1067 - Invalid default value for 'modified_time'"}}}},
			{name: "native check unavailable", wantError: "source unavailable", reply: &api.CheckReply{Error: "source unavailable"}},
			{name: "top-level error with ok", wantError: "source unavailable", reply: &api.CheckReply{Ok: true, Error: "source unavailable", Records: []*api.Record{{}}}},
			{name: "engine transport failure", status: http.StatusUnauthorized, wantError: "引擎"},
			{name: "nil reply", wantError: "审核"},
			{name: "missing records", wantError: "审核", reply: &api.CheckReply{Ok: true}},
			{name: "nil record", wantError: "审核", reply: &api.CheckReply{Ok: true, Records: []*api.Record{nil}}},
			{name: "critical finding", wantError: "critical marker", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 0, Error: "critical marker"}}}},
			{name: "ordinary error with DBA requirement", command: "DROP TABLE fixture", wantError: "ordinary marker", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 1, Error: "DBA marker", RequiresDBAApproval: true}, {Level: 1, Error: "ordinary marker"}}}},
			{name: "custom error", wantError: "custom blocker", custom: []model.CoreCustomRule{{Name: "custom blocker", Pattern: "fixture|_test_ts", Level: "error", Enabled: 1}}, reply: &api.CheckReply{Ok: true, Records: []*api.Record{{}}}},
			{name: "custom rules read failure", customErr: true, wantError: "custom rules unavailable", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{}}}},
			{name: "missing source rule", ruleErr: true, wantError: "规则集"},
			{name: "missing global rule", noRule: true, wantError: "规则"},
			{name: "query type cannot bypass change audit", queryType: true, wantError: "变更工单类型"},
			{name: "change type mismatch", wrongType: true, wantError: "类型"},
			{name: "high risk change type mismatch", command: "DROP TABLE fixture", wrongType: true, wantError: "类型"},
			{name: "later batch item rejected atomically", laterItem: true, wantError: "later blocker", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 1, Error: "later blocker"}}}},
			{name: "valid SQL", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{}}}},
			{name: "warning", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 2, Error: "warning marker"}}}},
			{name: "observation", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 3, Error: "observe marker"}}}},
			{name: "custom warning", custom: []model.CoreCustomRule{{Name: "custom warning", Pattern: "fixture|_test_ts", Level: "warning", Enabled: 1}}, reply: &api.CheckReply{Ok: true, Records: []*api.Record{{}}}},
			{name: "DBA approval remains available", command: "DROP TABLE fixture", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{}, {Level: 1, Error: "DBA marker", RequiresDBAApproval: true}}}},
			{name: "sample remains unexecutable", sample: true},
		} {
			isSQL := sourceCase.kind != "mongodb" && sourceCase.kind != "redis"
			if tc.sample && !isSQL {
				tc.wantError = "仅 SQL 数据源"
			}
			entries := []string{"prepare"}
			if tc.wantError != "" {
				entries = []string{"single", "batch"}
				if isSQL && !tc.wrongType {
					entries = append(entries, "assistant")
				}
			}
			if tc.queryType || tc.wrongType {
				entries = []string{"single", "batch", "prepare"}
			}
			if tc.laterItem {
				entries = []string{"batch"}
			}
			for _, entry := range entries {
				t.Run(sourceCase.kind+"/"+tc.name+"/"+entry, func(t *testing.T) {
					model.GloRole.Store(&engine.AuditRole{MaxAffectRows: 37})
					if tc.noRule {
						model.GloRole.Store(nil)
					}
					source := model.CoreDataSource{SourceId: "submission-source", DBType: sourceCase.dbType, Connection: sourceCase.connection, FlowID: 1, IP: "stored-source.invalid", Port: 3307, Username: "stored-user", Password: enc.Encrypt(model.C.General.SecretKey, "fixture-password")}
					if tc.ruleErr {
						source.RuleId = 99
					}
					querySecurityDB(t, func(tx *gorm.DB) {
						switch dest := tx.Statement.Dest.(type) {
						case *[]string:
							*dest = []string{source.SourceId}
						case *model.CoreDataSource:
							*dest = source
						case *model.CoreWorkflowTpl:
							*dest = workflow
						case *model.CoreRules:
							tx.AddError(gorm.ErrRecordNotFound)
						case *[]model.CoreCustomRule:
							*dest = tc.custom
							if tc.customErr {
								tx.AddError(errors.New("custom rules unavailable"))
							}
						default:
							tx.AddError(errors.New("unexpected metadata read"))
						}
						tx.RowsAffected = 1
					})
					writes := 0
					if err := model.DB().Callback().Create().Replace("gorm:create", func(tx *gorm.DB) {
						writes++
						tx.AddError(errors.New("unexpected persistence"))
					}); err != nil {
						t.Fatal(err)
					}
					command := tc.command
					if command == "" {
						command = sourceCase.command
					} else {
						command = sourceCase.highRisk
					}
					exchange := &submissionExchange{reply: tc.reply, status: tc.status, requests: make(chan api.CheckRequest, 4)}
					if tc.laterItem {
						exchange.replies = []*api.CheckReply{{Ok: true, Records: []*api.Record{{}}}, tc.reply}
					}
					activeSubmission.Store(exchange)
					app := yee.New()
					app.Use(factory.JwtMiddleware(model.JwtSigningKey()))
					orderType := sourceCase.orderType
					if tc.command != "" && sourceCase.kind == "mongodb" {
						orderType = 0
					}
					order := model.CoreSqlOrder{SourceId: source.SourceId, DataBase: sourceCase.database, SQL: command, Type: orderType, TxMode: 1, NeedsDBAInput: tc.sample, SQLReady: true, SQLRevision: 7, RequiresDBAApproval: true, DBAApprovalStatus: "approved", DBAApprover: "forged-client"}
					if tc.queryType {
						order.Type = 2
					}
					if tc.wrongType {
						order.Type = 1 - orderType
					}
					body := any(order)
					switch entry {
					case "single":
						app.POST("/post", sqlOrderPost)
					case "batch":
						app.POST("/post", BatchOrderPost)
						items := []batchItem{{SourceId: source.SourceId, DataBase: order.DataBase, SQL: command, NeedsDBAInput: tc.sample}}
						if tc.laterItem {
							items = append(items, items[0])
						}
						body = batchOrderReq{Type: order.Type, TxMode: 1, Items: items}
					case "assistant":
						app.POST("/post", func(c yee.Context) error {
							_, err := CreateAssistantOrder(c, model.DB(), AssistantOrderRequest{SourceID: source.SourceId, Database: order.DataBase, SQL: command, FlowID: 1, FlowHMAC: assistantcrypto.MAC("flow-snapshot", workflow.Steps)})
							if err != nil {
								return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
							}
							return c.JSON(http.StatusOK, common.SuccessPayload(nil))
						})
					default:
						app.POST("/post", func(c yee.Context) error {
							_, err := prepareSQLOrder(model.DB(), &order, c)
							if err != nil {
								return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
							}
							return c.JSON(http.StatusOK, common.SuccessPayload(nil))
						})
					}
					encoded, err := json.Marshal(body)
					if err != nil {
						t.Fatal(err)
					}
					request := httptest.NewRequest(http.MethodPost, "/post", bytes.NewReader(encoded))
					request.Header.Set("Content-Type", "application/json")
					request.Header.Set("Authorization", "Bearer "+token)
					response := httptest.NewRecorder()
					app.ServeHTTP(response, request)
					var reply struct {
						Code int    `json:"code"`
						Text string `json:"text"`
					}
					if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil {
						t.Fatal(err)
					}
					if tc.wantError == "" {
						if reply.Code != 1200 {
							t.Fatalf("valid submission rejected: %s", response.Body.String())
						}
					} else if reply.Code == 1200 || !strings.Contains(reply.Text, tc.wantError) {
						t.Errorf("wanted %q before persistence, got %s", tc.wantError, response.Body.String())
					}
					if writes != 0 {
						t.Errorf("rejected submission attempted %d metadata writes", writes)
					}
					wantCheck := !tc.sample && !tc.noRule && !tc.ruleErr && !tc.queryType && !tc.wrongType
					if wantCheck {
						checkCount := 1
						if tc.laterItem {
							checkCount = 2
						}
						for range checkCount {
							select {
							case got := <-exchange.requests:
								if got.Sql != command || got.Schema != order.DataBase || got.Mode != "write" || got.Source == nil || got.Source.Kind != sourceCase.kind || got.Source.SourceID != source.SourceId || got.Source.Ip != source.IP || got.Source.Password != "fixture-password" || !reflect.DeepEqual(got.Source.Connection, source.Connection) || got.RuleSet == nil || got.RuleSet.MaxAffectRows != 37 || !got.RuleSet.DmlTransaction {
									t.Error("submission did not forward stored source, SQL, database and transaction rules")
								}
							default:
								t.Error("submission bypassed engine audit")
							}
						}
						if len(exchange.requests) != 0 {
							t.Error("submission repeated engine audit")
						}
					} else if len(exchange.requests) != 0 {
						t.Error("unexpected engine audit")
					}
					if tc.sample && tc.wantError == "" && (order.SQLReady || order.SQLRevision != 0 || order.Delay != "manual") {
						t.Error("sample accepted client readiness or became executable")
					}
					if tc.wantError == "" && entry == "prepare" {
						wantDBA := tc.command != "" || sourceCase.kind == "postgres"
						if order.RequiresDBAApproval != wantDBA || wantDBA && order.DBAApprovalStatus != "pending" || order.DBAApprover != "" {
							t.Error("submission did not derive DBA requirements from the stored source and command")
						}
					}
				})
			}
		}
	}
}
