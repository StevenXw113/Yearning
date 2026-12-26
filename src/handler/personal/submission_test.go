package personal

import (
	"Yearning-go/internal/handlertest"
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/lib/calls"
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/assistantcrypto"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	jsonv2 "encoding/json/v2"
	"engine/api"
	"engine/ruleset"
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

func submissionPolicy(t *testing.T, dialect string, role *api.AuditRole) model.CoreRules {
	t.Helper()
	d, err := ruleset.FromRole(ruleset.Dialect(dialect), role)
	if err != nil {
		t.Fatal(err)
	}
	data, err := jsonv2.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return model.CoreRules{Desc: "submission " + dialect, DefaultKey: &dialect, Version: 1, Scope: "data_source", Dialect: dialect, Definition: data}
}

func TestChangeSubmissionAudit(t *testing.T) {
	oldGeneral, oldLogger := model.C.General, model.DefaultLogger
	t.Cleanup(func() {
		model.C.General = oldGeneral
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
		input := &api.AuditRole{MaxAffectRows: 37}
		switch sourceCase.kind {
		case "postgres":
			input = &api.AuditRole{PostgresRules: api.PostgresRules{PostgresMaxAffectRows: 37}}
		case "mongodb":
			input = &api.AuditRole{MongoRules: api.MongoRules{MongoMaxAffectRows: 37}}
		case "redis":
			input = &api.AuditRole{RedisRules: api.RedisRules{RedisMaxWriteKeys: 37}}
		}
		policy := submissionPolicy(t, sourceCase.kind, input)
		policy.ID = 7
		for _, tc := range []struct {
			name, command, wantError        string
			reply                           *api.CheckReply
			status                          int
			custom                          []model.CoreCustomRule
			customErr, ruleErr              bool
			noRule, sample                  bool
			queryType                       bool
			wrongType                       bool
			laterItem, testSource, mixedEnv bool
		}{
			{name: "timestamp 1067", wantError: "1067", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 1, Error: "1067 - Invalid default value for 'modified_time'"}}}},
			{name: "native check unavailable", wantError: "source unavailable", reply: &api.CheckReply{Error: "source unavailable"}},
			{name: "top-level error with ok", wantError: "source unavailable", reply: &api.CheckReply{Ok: true, Error: "source unavailable", Records: []*api.Record{{}}}},
			{name: "engine transport failure", status: http.StatusUnauthorized, wantError: "引擎"},
			{name: "nil reply", wantError: "审核"},
			{name: "missing records", wantError: "审核", reply: &api.CheckReply{Ok: true}},
			{name: "nil record", wantError: "审核", reply: &api.CheckReply{Ok: true, Records: []*api.Record{nil}}},
			{name: "critical finding", wantError: "critical marker", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 0, Error: "critical marker"}}}},
			{name: "drop error after warning", command: "DROP TABLE fixture", wantError: "ordinary marker", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 2, Error: "warning marker"}, {Level: 1, Error: "ordinary marker"}}}},
			{name: "custom error", wantError: "custom blocker", custom: []model.CoreCustomRule{{Name: "custom blocker", Pattern: "fixture|_test_ts", Level: "error", Enabled: 1}}, reply: &api.CheckReply{Ok: true, Records: []*api.Record{{}}}},
			{name: "custom rules read failure", customErr: true, wantError: "custom rules unavailable", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{}}}},
			{name: "missing source rule", ruleErr: true, wantError: "规则集"},
			{name: "missing type default", noRule: true, wantError: "规则"},
			{name: "query type cannot bypass change audit", queryType: true, wantError: "变更工单类型"},
			{name: "change type mismatch", wrongType: true, wantError: "类型"},
			{name: "high risk change type mismatch", command: "DROP TABLE fixture", wrongType: true, wantError: "类型"},
			{name: "test source after production item", laterItem: true, mixedEnv: true, wantError: "第 2 条明细: 该数据源仅支持单库工单"},
			{name: "later batch item rejected atomically", laterItem: true, wantError: "later blocker", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 1, Error: "later blocker"}}}},
			{name: "test requests immediate execution", testSource: true, reply: &api.CheckReply{Ok: true, Records: []*api.Record{{AffectRows: 10000}}}},
			{name: "test retains engine blockers", testSource: true, wantError: "blocked", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 1, Error: "blocked"}}}},
			{name: "valid SQL", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{}}}},
			{name: "warning", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 2, Error: "warning marker"}}}},
			{name: "observation", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 3, Error: "observe marker"}}}},
			{name: "custom warning", custom: []model.CoreCustomRule{{Name: "custom warning", Pattern: "fixture|_test_ts", Level: "warning", Enabled: 1}}, reply: &api.CheckReply{Ok: true, Records: []*api.Record{{}}}},
			{name: "drop with warning follows normal workflow", command: "DROP TABLE fixture", reply: &api.CheckReply{Ok: true, Records: []*api.Record{{}, {Level: 2, Error: "warning marker"}}}},
			{name: "legacy example submission rejected", sample: true, wantError: common.ExampleSubmissionDisabled},
		} {
			isSQL := sourceCase.kind != "mongodb" && sourceCase.kind != "redis"
			if tc.testSource && tc.wantError == "" && sourceCase.kind == "postgres" {
				tc.wantError = "缺少对象审核摘要"
			}
			entries := []string{"prepare"}
			if tc.wantError != "" {
				entries = []string{"single", "batch"}
				if isSQL && !tc.wrongType {
					entries = append(entries, "assistant")
				}
			}
			if tc.queryType || tc.wrongType || tc.sample {
				entries = []string{"single", "batch", "prepare"}
			}
			if tc.testSource && tc.wantError == "" {
				entries = append(entries, "batch")
			}
			if tc.laterItem {
				entries = []string{"batch"}
			}
			for _, entry := range entries {
				t.Run(sourceCase.kind+"/"+tc.name+"/"+entry, func(t *testing.T) {
					source := model.CoreDataSource{SourceId: "submission-source", DBType: sourceCase.dbType, Connection: sourceCase.connection, FlowID: 1, IP: "stored-source.invalid", Port: 3307, Username: "stored-user", Password: enc.Encrypt(model.C.General.SecretKey, "fixture-password")}
					if tc.testSource {
						source.EnvironmentTag = "test"
						source.FlowID = 0
					}
					if tc.ruleErr {
						source.RuleId = 99
					}
					sourceReads := 0
					querySecurityDB(t, func(tx *gorm.DB) {
						switch dest := tx.Statement.Dest.(type) {
						case *[]model.CoreMemberRole:
							*dest = []model.CoreMemberRole{{Role: "system_admin"}}
							tx.RowsAffected = 1
						case *model.CoreMember:
							*dest = model.CoreMember{ID: 1, Username: "admin", RoleVersion: 1}
						case *[]model.CoreDataSource:
							*dest = []model.CoreDataSource{{ID: 1, SourceId: source.SourceId, EnvironmentTag: "test", IsQuery: 2}, {ID: 2, SourceId: "second-source", EnvironmentTag: "test", IsQuery: 2}}
						case *[]string:
							if tx.Statement.Table == "core_members" {
								*dest = []string{"reviewer"}
								break
							}
							*dest = []string{source.SourceId}
							if tc.mixedEnv {
								*dest = append(*dest, "second-source")
							}
						case *model.CoreDataSource:
							*dest = source
							sourceReads++
							if tc.mixedEnv && sourceReads == 2 {
								dest.SourceId = "second-source"
								dest.EnvironmentTag = " Test "
							}
						case *model.CoreWorkflowTpl:
							if tc.testSource {
								t.Fatal("test source read approval template")
							}
							*dest = workflow
						case *model.CoreRules:
							if tc.noRule || tc.ruleErr {
								tx.AddError(gorm.ErrRecordNotFound)
								return
							}
							*dest = policy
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
					app.Use(handlertest.Claims)
					orderType := sourceCase.orderType
					if tc.command != "" && sourceCase.kind == "mongodb" {
						orderType = 0
					}
					order := model.CoreSqlOrder{SourceId: source.SourceId, DataBase: sourceCase.database, SQL: command, Type: orderType, TxMode: 1, NeedsDBAInput: tc.sample, SQLReady: true, SQLRevision: 7, SQLApprovedRevision: 7, SQLPreparedBy: "client"}
					order.ChangeReview = model.ChangeReview{TestExempt: !tc.testSource, RiskLevel: 1, RiskSnapshot: model.JSON(`{"forged":true}`)}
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
						items := []batchItem{{SourceId: source.SourceId, DataBase: order.DataBase, SQL: command, LegacyExample: tc.sample}}
						if tc.laterItem {
							items = append(items, items[0])
							if tc.mixedEnv {
								items[1].SourceId = "second-source"
							}
						}
						body = batchOrderReq{Type: order.Type, TxMode: 1, Items: items}
					case "assistant":
						app.POST("/post", func(c yee.Context) error {
							steps := []byte(workflow.Steps)
							if tc.testSource {
								steps = []byte("no-workflow")
							}
							_, err := CreateAssistantOrder(c, model.DB(), AssistantOrderRequest{SourceID: source.SourceId, Database: order.DataBase, SQL: command, FlowID: uint(source.FlowID), FlowHMAC: assistantcrypto.MAC("flow-snapshot", steps)})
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
					if entry == "batch" && tc.testSource {
						if reply.Code == 1200 || !strings.Contains(reply.Text, "仅支持单库工单") || writes != 0 || exchange.calls.Load() != 0 {
							t.Fatalf("test source entered a project: %s", response.Body.String())
						}
						return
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
						if tc.laterItem && !tc.mixedEnv {
							checkCount = 2
						}
						for range checkCount {
							select {
							case got := <-exchange.requests:
								if got.Sql != command || got.Schema != order.DataBase || got.Mode != "write" || got.Source == nil || got.Source.Kind != sourceCase.kind || got.Source.SourceID != source.SourceId || got.Source.Ip != source.IP || got.Source.Password != "fixture-password" || !reflect.DeepEqual(got.Source.Connection, source.Connection) || got.RuleSet == nil || got.RuleSet.DmlTransaction != (entry != "batch" || (orderType == 1 && (source.DBType == 0 || source.DBType == model.DBTypePostgreSQL))) {
									t.Error("submission did not forward stored source, SQL, database and transaction rules")
								} else if got.RuleSet.MaxAffectRows != input.MaxAffectRows || got.RuleSet.PostgresMaxAffectRows != input.PostgresMaxAffectRows || got.RuleSet.MongoMaxAffectRows != input.MongoMaxAffectRows || got.RuleSet.RedisMaxWriteKeys != input.RedisMaxWriteKeys {
									t.Error("submission did not forward the dialect policy")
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
					if tc.wantError == "" && entry == "prepare" {
						if order.SQLReady || order.SQLRevision != 0 || order.SQLApprovedRevision != 0 || order.SQLPreparedBy != "" {
							t.Error("submission accepted client revision evidence")
						}
						if order.TestExempt != tc.testSource || strings.Contains(string(order.RiskSnapshot), "forged") || order.RiskLevel < 2 || len(order.ReviewRules) == 0 {
							t.Fatalf("untrusted review: %s", order.RiskSnapshot)
						}
						if tc.testSource && (order.Status != model.OrderStatusWaiting || order.Delay != "none" || order.Assigned != "admin" || order.QueueState != "" || order.QueueStep != 0) {
							t.Fatal("test order not ready for immediate execution")
						}
						if !tc.testSource && (order.Status != model.OrderStatusAuditing || order.Assigned != "reviewer") {
							t.Fatal("workflow lost")
						}
					}
				})
			}
		}
	}
}

func TestPostgresTestReviewBoundToFinalWorkID(t *testing.T) {
	oldGeneral := model.C.General
	defer func() { model.C.General = oldGeneral; activeSubmission.Store(nil) }()
	model.C.General.SecretKey = "offline-submission-regression-secret"
	model.C.General.RpcAddr = autoTaskEngineURL
	model.C.General.RpcTLSCA, model.C.General.RpcTLSCert, model.C.General.RpcTLSKey = "", "", ""
	policy := submissionPolicy(t, "postgres", &api.AuditRole{PostgresRules: api.PostgresRules{PostgresMaxAffectRows: 50}})
	src := model.CoreDataSource{SourceId: "test-source", EnvironmentTag: "test", DBType: model.DBTypePostgreSQL, Username: "app", Password: enc.Encrypt(model.C.General.SecretKey, "fixture-password"), Connection: &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: "db.invalid", Port: 5432, Database: "app", SSLMode: "disable"}}}
	order := &model.CoreSqlOrder{ID: 1, SourceId: src.SourceId, Type: 1, Username: "dev", DataBase: "public", SQL: "UPDATE orders SET amount=3 WHERE id=42", Status: model.OrderStatusWaiting, Delay: "none"}
	querySecurityDB(t, func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *model.CoreRules:
			*dest = policy
		case *model.CoreGlobalConfiguration:
			dest.ID = 1
		case *model.CoreSqlOrder:
			*dest = *order
		case *[]model.CoreSqlOrder, *[]model.CoreSqlRecord:
		case *model.CoreDataSource:
			*dest = src
		case *[]model.CoreCustomRule:
		default:
			t.Fatalf("unexpected query %T", dest)
		}
		tx.RowsAffected = 1
	})
	if err := model.DB().Callback().Update().Replace("gorm:update", func(tx *gorm.DB) { tx.RowsAffected = 1 }); err != nil {
		t.Fatal(err)
	}
	var queued bool
	if err := model.DB().Callback().Create().Replace("gorm:create", func(tx *gorm.DB) {
		detail, ok := tx.Statement.Dest.(*model.CoreWorkflowDetail)
		if !ok || detail.WorkId != order.WorkId || detail.Username != order.Username {
			t.Fatal("unexpected queue audit")
		}
		queued = true
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	exchange := &submissionExchange{requests: make(chan api.CheckRequest, 2), reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Findings: []api.Finding{{RuleID: "PostgresObjectResolution", Status: "PASS", Evidence: json.RawMessage(`{"name":"orders"}`)}}}}}}
	activeSubmission.Store(exchange)
	if err := audit.CheckChange(t.Context(), order, &src); err != nil {
		t.Fatal(err)
	}
	order.WorkId = "123-1"
	original := order.SQL
	order.SQL += " "
	if err := queueAutoTask(model.DB(), order, 0); err == nil {
		t.Fatal("modified SQL accepted")
	}
	order.SQL = original
	if err := queueAutoTask(model.DB(), order, 0); err != nil {
		t.Fatal(err)
	}
	var auth api.ExecutionAuthorization
	if err := json.Unmarshal(order.ExecutionAuthorization, &auth); err != nil {
		t.Fatal(err)
	}
	request := <-exchange.requests
	if err := api.ValidateAuthorization(calls.OrderToAPI(order), request.Source, request.RuleSet, &auth, time.Now()); err != nil {
		t.Fatal(err)
	}
	if exchange.calls.Load() != 1 || !queued || auth.ApprovedBy != "system:test-policy" {
		t.Fatal("unexpected network or execution intent")
	}
}
