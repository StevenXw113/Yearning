package audit

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"engine/api"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	hostengine "Yearning-go/src/engine"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"github.com/go-sql-driver/mysql"
	driver "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Real engine writes and a separate disposable metadata database establish that
// losing the response or any audit write cannot authorize another dispatch.
func TestExecutionPersistenceFaultsLive(t *testing.T) {
	config, dsn, path := os.Getenv("YEARNING_FAULT_CONFIG"), os.Getenv("YEARNING_OSC_TEST_DSN"), os.Getenv("YEARNING_FAULT_WORKFLOW_TARGETS")
	if config == "" || dsn == "" || path == "" {
		t.Skip("dedicated deployment, MySQL metadata DSN and explicit fault targets required")
	}
	model.DBNew(config)
	i18n.MakeBuild(i18n.CN)
	client, err := calls.Client()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var targets []struct {
		SourceID string `json:"source_id"`
		Database string `json:"database"`
	}
	if json.Unmarshal(raw, &targets) != nil || len(targets) == 0 {
		t.Fatal("invalid fault workflow targets")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid private metadata DSN")
	}
	cfg.DBName = ""
	cfg.MultiStatements = false
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	namespace := fmt.Sprintf("fault_meta_%d", time.Now().UnixNano())
	if _, err = admin.Exec("CREATE DATABASE " + namespace); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE " + namespace)
	cfg.DBName = namespace
	db, err := gorm.Open(driver.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err = db.AutoMigrate(&model.CoreSqlOrder{}, &model.CoreSqlRecord{}, &model.CoreWorkflowDetail{}, &model.CoreRollback{}); err != nil {
		t.Fatal(err)
	}
	previous := workOrderDB
	workOrderDB = func() *gorm.DB { return db }
	defer func() { workOrderDB = previous }()
	for _, target := range targets {
		t.Run(target.SourceID, func(t *testing.T) {
			var source model.CoreDataSource
			if err := model.DB().Where("source_id=?", target.SourceID).First(&source).Error; err != nil {
				t.Fatal(err)
			}
			if source.EnvironmentTag != "test" || source.IsProduction {
				t.Fatal("fault tests require an explicit non-production test source")
			}
			wire, err := calls.DataSourceToAPI(&source)
			if err != nil {
				t.Fatal(err)
			}
			_, role, err := factory.CheckDataSourceRuleSet(&source)
			if err != nil {
				t.Fatal(err)
			}
			rules := hostengine.AuditRoleToAPI(role)
			name := fmt.Sprintf("faultw_%d", time.Now().UnixNano())
			request := func(t *testing.T, text string, kind int32) *api.ExecRequest {
				order := &api.Order{WorkId: name, SourceId: source.SourceId, DataBase: target.Database, Sql: text, Type: kind, Username: "fault_requester"}
				req := &api.ExecRequest{Source: wire, Order: order, RuleSet: rules, DBAApproval: &api.DBAApproval{Approved: true, Approver: "fault_dba", Reason: "isolated fault fixture"}}
				if source.DBType == model.DBTypePostgreSQL {
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					review, err := client.Check(ctx, &api.CheckRequest{Source: wire, Schema: target.Database, Sql: text, Mode: "write", RuleSet: rules})
					if err != nil || review == nil || !review.Ok {
						t.Fatal("PostgreSQL review unavailable")
					}
					now := time.Now().UTC()
					req.Authorization = &api.ExecutionAuthorization{Digest: api.ApprovalDigest(order, wire, rules), ApprovedBy: "fault_reviewer", ApprovedAt: now, ExpiresAt: now.Add(time.Hour), ObjectsHash: api.PostgresReviewHash(review.Records)}
				}
				return req
			}
			execute := func(t *testing.T, req *api.ExecRequest) *api.ExecReply {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				reply, err := client.Exec(ctx, req)
				if err != nil || reply == nil {
					t.Fatal("real engine execution unavailable")
				}
				if !reply.Ok || reply.ExecutionState != "succeeded" {
					t.Fatalf("fixture execution state=%s error=%s", reply.ExecutionState, reply.Error)
				}
				return reply
			}
			var create, cleanup string
			switch source.DBType {
			case 0, model.DBTypePostgreSQL:
				create = "CREATE TABLE " + name + "(id INT PRIMARY KEY,v INT NOT NULL)"
				cleanup = "DROP TABLE " + name
			case model.DBTypeDoris:
				create = "CREATE TABLE " + name + "(id INT,v INT) DUPLICATE KEY(id) DISTRIBUTED BY HASH(id) BUCKETS 1 PROPERTIES(\"replication_num\"=\"1\")"
				cleanup = "DROP TABLE " + name
			case model.DBTypeMongoDB:
				create = fmt.Sprintf(`{"create":%q}`, name)
				cleanup = fmt.Sprintf(`{"drop":%q}`, name)
			case model.DBTypeRedis:
			default:
				t.Fatal("unsupported source")
			}
			if create != "" {
				execute(t, request(t, create, 0))
				t.Cleanup(func() { execute(t, request(t, cleanup, 0)) })
			}
			for index, scenario := range []string{"guard_failure", "lost_response", "result_write_failure", "audit_write_failure", "claim_competition", "engine_exit_before_dispatch", "engine_exit_after_commit"} {
				t.Run(scenario, func(t *testing.T) {
					if strings.HasPrefix(scenario, "engine_exit_") && os.Getenv("YEARNING_FAULT_ENGINE_BINARY") == "" {
						t.Skip("set YEARNING_FAULT_ENGINE_BINARY for isolated engine process exits")
					}
					id := index + 1
					command := fmt.Sprintf("INSERT INTO %s (id,v) VALUES(%d,1)", name, id)
					query := fmt.Sprintf("SELECT count(*) AS n FROM %s WHERE id=%d", name, id)
					if source.DBType == model.DBTypeMongoDB {
						command = fmt.Sprintf(`{"insert":%q,"documents":[{"_id":%d,"v":1}]}`, name, id)
						query = fmt.Sprintf(`{"find":%q,"filter":{"_id":%d},"limit":2}`, name, id)
					}
					if source.DBType == model.DBTypeRedis {
						key := fmt.Sprintf("yearning:%s:%d", name, id)
						command = "INCR " + key
						query = "GET " + key
						t.Cleanup(func() { execute(t, request(t, "DEL "+key, 1)) })
					}
					order := model.CoreSqlOrder{WorkId: fmt.Sprintf("%s_%d", name, id), SourceId: source.SourceId, DataBase: target.Database, SQL: command, Status: model.OrderStatusExecuting, Type: 1}
					if err := db.Create(&order).Error; err != nil {
						t.Fatal(err)
					}
					trigger := func(table, operation string) {
						sql := "CREATE TRIGGER injected_fault BEFORE " + operation + " ON " + table + " FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='isolated fault injection'"
						if err := db.Exec(sql).Error; err != nil {
							t.Fatal(err)
						}
						t.Cleanup(func() {
							if err := db.Exec("DROP TRIGGER IF EXISTS injected_fault").Error; err != nil {
								t.Error(err)
							}
						})
					}
					var marker *model.CoreSqlRecord
					if scenario == "guard_failure" {
						trigger("core_sql_records", "INSERT")
						if _, err := prepareExecution(db, &order, source.DBType, rules); err == nil {
							t.Fatal("guard storage failure authorized dispatch")
						}
						FinalizeExecution(order.WorkId, errors.New("guard failed"))
					} else {
						if scenario == "claim_competition" {
							var mutex sync.Mutex
							var wg sync.WaitGroup
							winners := 0
							for range 12 {
								wg.Go(func() {
									copy := order
									candidate, err := prepareExecution(db, &copy, source.DBType, rules)
									if err == nil {
										mutex.Lock()
										marker = candidate
										winners++
										mutex.Unlock()
									}
								})
							}
							wg.Wait()
							if winners != 1 {
								t.Fatalf("guard competition winners=%d", winners)
							}
						} else {
							marker, err = prepareExecution(db, &order, source.DBType, rules)
							if err != nil {
								t.Fatal(err)
							}
						}
						var reply *api.ExecReply
						if strings.HasPrefix(scenario, "engine_exit_") {
							runFaultEngineProcess(t, request(t, command, 1), scenario == "engine_exit_after_commit")
						} else {
							reply = execute(t, request(t, command, 1))
						}
						var runErr error
						switch scenario {
						case "lost_response", "engine_exit_before_dispatch", "engine_exit_after_commit":
							runErr = errors.New("response lost after committed write")
							if err := persistExecution(db, &order, "fault_test", nil, runErr, true, marker); err != nil {
								t.Fatal(err)
							}
						case "result_write_failure", "audit_write_failure":
							if scenario == "result_write_failure" {
								trigger("core_sql_records", "UPDATE")
							} else {
								trigger("core_workflow_details", "INSERT")
							}
							runErr = persistExecution(db, &order, "fault_test", reply, nil, false, marker)
							if runErr == nil {
								t.Fatal("audit storage failure reported success")
							}
						default:
							if err := persistExecution(db, &order, "fault_test", reply, nil, false, marker); err != nil {
								t.Fatal(err)
							}
						}
						FinalizeExecution(order.WorkId, runErr)
						if _, err := prepareExecution(db, &order, source.DBType, rules); err == nil {
							t.Fatal("finished or uncertain write authorized replay")
						}
					}
					var current model.CoreSqlOrder
					var records []model.CoreSqlRecord
					var history int64
					if err := db.First(&current, "work_id=?", order.WorkId).Error; err != nil {
						t.Fatal(err)
					}
					if err := db.Where("work_id=?", order.WorkId).Find(&records).Error; err != nil {
						t.Fatal(err)
					}
					if err := db.Model(&model.CoreWorkflowDetail{}).Where("work_id=?", order.WorkId).Count(&history).Error; err != nil {
						t.Fatal(err)
					}
					wantStatus := uint(model.OrderStatusFailed)
					wantHistory := int64(0)
					wantState := "unknown"
					if scenario == "claim_competition" {
						wantStatus = model.OrderStatusFinished
						wantHistory = 1
						wantState = "succeeded"
					}
					if current.Status != wantStatus || history != wantHistory {
						t.Fatalf("metadata mismatch status=%d audit=%d", current.Status, history)
					}
					if scenario != "guard_failure" && (len(records) != 1 || records[0].ExecutionState != wantState || records[0].AttemptState != wantState) {
						t.Fatal("attempt and record state diverged")
					}
					reply, err := client.Read(context.Background(), &api.ReadRequest{Version: 1, Actor: "fault_test", Source: wire, Schema: target.Database, SQL: query, RuleSet: rules, Limit: 2})
					if err != nil || reply == nil || !reply.Ok || len(reply.Results) != 1 {
						t.Fatal("read target evidence failed")
					}
					expected := 1
					if scenario == "guard_failure" || scenario == "engine_exit_before_dispatch" {
						expected = 0
					}
					actual := -1
					if source.DBType == model.DBTypeMongoDB {
						actual = len(reply.Results[0].Data)
					} else {
						for _, row := range reply.Results[0].Data {
							for _, value := range row {
								if n, err := strconv.Atoi(fmt.Sprint(value)); err == nil {
									actual = n
								}
							}
						}
						if source.DBType == model.DBTypeRedis && actual == -1 && expected == 0 {
							actual = 0
						}
					}
					if actual != expected {
						t.Fatalf("target value=%d expected=%d", actual, expected)
					}
				})
			}
		})
	}
}

// Kill only a new loopback engine owned by this test. Shared deployment PIDs are
// never used; both exit windows must retain the already committed host guard.
func runFaultEngineProcess(t *testing.T, request *api.ExecRequest, afterCommit bool) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	command := exec.Command(os.Getenv("YEARNING_FAULT_ENGINE_BINARY"), "-addr", address)
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "ENGINE_AUTH_TOKEN=") && !strings.HasPrefix(variable, "ENGINE_OSC_DSN=") && !strings.HasPrefix(variable, "ENGINE_OSC_KEY=") {
			command.Env = append(command.Env, variable)
		}
	}
	if err := command.Start(); err != nil {
		t.Fatal("start isolated engine process")
	}
	stopped := false
	stop := func() {
		if !stopped {
			_ = command.Process.Kill()
			_ = command.Wait()
			stopped = true
		}
	}
	t.Cleanup(stop)
	client := &http.Client{Timeout: 30 * time.Second}
	deadline := time.Now().Add(10 * time.Second)
	for {
		reply, err := client.Get("http://" + address + "/healthz")
		if err == nil {
			reply.Body.Close()
			if reply.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("isolated engine did not become healthy")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !afterCommit {
		stop()
	}
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Post("http://"+address+"/v1/exec", "application/json", bytes.NewReader(data))
	if !afterCommit {
		if err == nil {
			response.Body.Close()
			t.Fatal("stopped engine accepted dispatch")
		}
		return
	}
	if err != nil {
		t.Fatal("isolated engine real write failed")
	}
	defer response.Body.Close()
	var outcome api.ExecReply
	if json.NewDecoder(response.Body).Decode(&outcome) != nil || !outcome.Ok || outcome.ExecutionState != "succeeded" {
		t.Fatal("isolated engine did not confirm the fixture write")
	}
	stop() // Drop the received outcome before the host's result transaction.
}
