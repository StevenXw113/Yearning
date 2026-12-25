package acceptance_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/engine"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"Yearning-go/src/router"
	"engine/api"
	"engine/ruleset"
	"github.com/cookieY/yee"
)

// Opt-in: real engine review and HTTP submission, without executing submitted changes.
func TestChangeSubmissionLive(t *testing.T) {
	config, targetsJSON := os.Getenv("YEARNING_ACCEPTANCE_CONFIG"), os.Getenv("YEARNING_CHANGE_SUBMISSION_TARGETS")
	if config == "" || targetsJSON == "" {
		t.Skip("set YEARNING_ACCEPTANCE_CONFIG and YEARNING_CHANGE_SUBMISSION_TARGETS for dedicated test sources")
	}
	var targets []struct {
		SourceID string `json:"source_id"`
		Database string `json:"database"`
	}
	if err := json.Unmarshal([]byte(targetsJSON), &targets); err != nil || len(targets) == 0 {
		t.Fatal("invalid submission test targets")
	}
	model.DBNew(config)
	meta := model.DB()
	var active int64
	if err := meta.Model(&model.CoreSqlOrder{}).Where("status = ?", model.OrderStatusExecuting).Count(&active).Error; err != nil || active != 0 {
		t.Fatal("requires an idle test platform")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	var random [6]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	nonce := "submission_" + hex.EncodeToString(random[:])
	app := yee.New()
	router.AddRouter(app)
	server := httptest.NewServer(app)
	t.Cleanup(server.Close)
	base := strings.TrimRight(os.Getenv("YEARNING_ACCEPTANCE_URL"), "/")
	if base == "" {
		base = server.URL
	}
	token, err := factory.JwtAuth(factory.Token{Username: "admin", RealName: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(path string, body any) (int, string) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := (&http.Client{Timeout: 45 * time.Second}).Do(req)
		if err != nil {
			t.Fatal("platform request failed:", err)
		}
		defer res.Body.Close()
		var reply struct {
			Code int    `json:"code"`
			Text string `json:"text"`
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&reply); err != nil || res.StatusCode != http.StatusOK {
			t.Fatal("invalid platform response")
		}
		return reply.Code, reply.Text
	}
	for _, target := range targets {
		var original model.CoreDataSource
		if err := meta.Where("source_id = ?", target.SourceID).First(&original).Error; err != nil {
			t.Fatal("test source not found")
		}
		if original.IsProduction || original.EnvironmentTag != "test" || target.Database == "" {
			t.Fatal("requires explicitly selected non-production test sources and databases")
		}
		adapter := dbengine.For(original.DBType)
		kind := adapter.Kind()
		t.Run(kind, func(t *testing.T) {
			wire, err := calls.DataSourceToAPI(&original)
			if err != nil {
				t.Fatal("stored connection invalid")
			}
			if err := adapter.TestConnection(ctx, &original, wire.Password); err != nil {
				t.Fatal("real test source connection failed:", err)
			}
			name := nonce + "_probe"
			role := engine.AuditRole{MaxTableNameLen: 64}
			orderType := 0
			var valid, blocked, marker string
			switch kind {
			case "postgres":
				// Dedicated syntax/type-boundary review; this is not runtime-capability acceptance.
				role.PostgresRules = api.PostgresRules{RuleEnabled: map[string]bool{"PostgresSyntaxValidation": true, "PostgresObjectResolution": true, "PostgresWritePredicate": true, "PostgresExtensionAuthorization": true}}
				valid = "CREATE TABLE " + name + " (id integer PRIMARY KEY)"
				blocked = "CREATE TABLE " + name + " (id integer,)"
				marker = "PostgresSyntaxValidation"
			case "doris":
				role.DorisBucketLimit = 1
				role.RuleLevel = map[string]string{"DorisBucketLimit": "error"}
				valid = "CREATE TABLE " + name + " (id INT) ENGINE=OLAP DUPLICATE KEY(id) DISTRIBUTED BY HASH(id) BUCKETS 1 PROPERTIES (\"replication_num\"=\"1\")"
				blocked = strings.Replace(valid, "BUCKETS 1", "BUCKETS 2", 1)
				marker = "BUCKETS"
			case "mongodb":
				orderType = 1
				role.MongoCollectionPrefix = "allowed_"
				role.MongoRules.RuleLevel = map[string]string{"MongoCollectionPrefix": "error"}
				valid = fmt.Sprintf(`{"insert":"allowed_%s","documents":[{"value":1}]}`, name)
				blocked = fmt.Sprintf(`{"insert":"%s","documents":[{"value":1}]}`, name)
				marker = "allowed_"
			case "redis":
				orderType = 1
				role.RedisKeyPrefix = "allowed:"
				valid, blocked = "SET allowed:"+name+" value EX 60", "SET "+name+" value EX 60"
				marker = "allowed:"
			default:
				t.Fatal("this suite covers postgres, doris, mongodb and redis; MySQL has its TIMESTAMP matrix")
			}
			rule := model.CoreRules{Desc: nonce + "_" + kind, Dialect: kind, Scope: "data_source", AuditRole: factory.JsonStringify(role)}
			if kind == "mongodb" {
				def := ruleset.MongoDefinitionFromAPI(engine.AuditRoleToAPI(&role))
				ruleset.EnforceMongoDBAApprovalRules(&def)
				rule.Definition, rule.AuditRole = factory.JsonStringify(def), nil
			}
			if err := meta.Create(&rule).Error; err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := meta.Delete(&rule).Error; err != nil {
					t.Error("remove test rule:", err)
				}
			})
			source := original
			source.EnvironmentTag = "integration" // Review-only fixture: never schedule business writes.
			source.ID, source.SourceId, source.Source = 0, nonce+"_"+kind, nonce
			source.RuleId = int(rule.ID)
			if err := meta.Create(&source).Error; err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := meta.Where("source_id = ?", source.SourceId).Delete(&model.CoreDataSource{}).Error; err != nil {
					t.Error("remove test source:", err)
				}
			})
			before, err := adapter.ListCollections(ctx, &source, target.Database)
			if err != nil {
				t.Fatal("read initial target objects:", err)
			}
			for _, tc := range []struct {
				name, command, wantError string
				wrongType                bool
			}{
				{name: "valid", command: valid},
				{name: "ordinary blocker", command: blocked, wantError: marker},
				{name: "type mismatch", command: valid, wrongType: true, wantError: "类型"},
			} {
				for _, batch := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/batch_%t", tc.name, batch), func(t *testing.T) {
						label := fmt.Sprintf("%s_%s_%s_%t", nonce, kind, tc.name, batch)
						tp := orderType
						if tc.wrongType {
							tp = 1 - tp
						}
						path := "/api/v2/common/post"
						body := map[string]any{"source_id": source.SourceId, "data_base": target.Database, "sql": tc.command, "type": tp, "delay": "manual", "text": label, "requires_dba_approval": true, "dba_approval_status": "approved", "dba_approver": "forged-client"}
						wantOrders := 1
						if batch {
							path, wantOrders = "/api/v2/common/batch", 2
							body = map[string]any{"type": tp, "delay": "manual", "text": label, "items": []map[string]any{
								{"source_id": source.SourceId, "data_base": target.Database, "sql": valid},
								{"source_id": source.SourceId, "data_base": target.Database, "sql": tc.command},
							}}
						}
						code, text := call(path, body)
						var orders []model.CoreSqlOrder
						if err := meta.Where("source_id = ? AND text = ?", source.SourceId, label).Find(&orders).Error; err != nil {
							t.Fatal(err)
						}
						t.Cleanup(func() {
							for _, order := range orders {
								if code, text := call("/api/v2/audit/order/state", map[string]any{"work_id": order.WorkId, "tp": "undo"}); code != 1200 {
									t.Error("withdraw test order:", text)
								}
							}
						})
						if tc.wantError != "" {
							if code == 1200 || !strings.Contains(text, tc.wantError) || len(orders) != 0 {
								t.Fatalf("invalid submission crossed boundary: code=%d orders=%d text=%s", code, len(orders), text)
							}
							return
						}
						if code != 1200 || len(orders) != wantOrders {
							t.Fatalf("valid submission rejected: code=%d orders=%d text=%s", code, len(orders), text)
						}
						for _, order := range orders {
							var records, workflows int64
							if err := meta.Model(&model.CoreSqlRecord{}).Where("work_id = ?", order.WorkId).Count(&records).Error; err != nil {
								t.Fatal(err)
							}
							if err := meta.Model(&model.CoreWorkflowDetail{}).Where("work_id = ?", order.WorkId).Count(&workflows).Error; err != nil {
								t.Fatal(err)
							}
							if order.TestExempt || order.Status != model.OrderStatusAuditing || order.Delay != "manual" || order.QueueState != "" || order.RiskLevel == 0 || len(order.ReviewRules) == 0 || records != 0 || workflows != 1 || order.DBAApprover != "" || order.RequiresDBAApproval && order.DBAApprovalStatus != "pending" {
								t.Fatal("submission persisted inconsistent approval or execution evidence")
							}
						}
					})
				}
			}
			after, err := adapter.ListCollections(ctx, &source, target.Database)
			if err != nil {
				t.Fatal("read final target objects:", err)
			}
			for _, objects := range [][]string{before, after} {
				for _, object := range objects {
					if strings.Contains(object, nonce) {
						t.Fatal("submission review created a target table, collection or key")
					}
				}
			}
		})
	}
}
