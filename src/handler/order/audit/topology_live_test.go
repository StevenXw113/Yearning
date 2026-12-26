package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"engine/api"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"github.com/go-sql-driver/mysql"
	driver "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// The controller accepts only containers in a separate disposable Compose project.
// Target operations go through the real engine; metadata uses a new isolated MySQL database.
func TestExecutionTopologyLive(t *testing.T) {
	path := os.Getenv("YEARNING_TOPOLOGY_TARGET")
	if path == "" {
		t.Skip("explicit disposable topology target required")
	}
	var target struct {
		Kind        string          `json:"kind"`
		Source      *api.DataSource `json:"source"`
		OldSource   *api.DataSource `json:"old_source"`
		Database    string          `json:"database"`
		EngineURL   string          `json:"engine_url"`
		ControlPath string          `json:"control_path"`
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &target) != nil || target.Source == nil || target.OldSource == nil {
		t.Fatal("invalid protected topology target")
	}
	endpoint, err := url.Parse(target.EngineURL)
	if err != nil || endpoint.Scheme != "http" || endpoint.Hostname() != "127.0.0.1" {
		t.Fatal("disposable loopback engine required")
	}
	kind := map[string]int{"mysql": 0, "postgres": model.DBTypePostgreSQL, "mongodb": model.DBTypeMongoDB, "doris": model.DBTypeDoris}[target.Kind]
	if target.Source.Kind != target.Kind || !strings.HasSuffix(target.ControlPath, "run.py") {
		t.Fatal("topology controller identity mismatch")
	}
	cfg, err := mysql.ParseDSN(os.Getenv("YEARNING_OSC_TEST_DSN"))
	if err != nil || cfg.Addr != "127.0.0.1:13306" {
		t.Fatal("dedicated loopback metadata MySQL required")
	}
	namespace := fmt.Sprintf("topology_meta_%d", time.Now().UnixNano())
	cfg.DBName, cfg.MultiStatements = namespace, false
	// GORM needs the database to exist before migrating its tables.
	adminConfig := *cfg
	adminConfig.DBName = "mysql"
	admin, err := gorm.Open(driver.Open(adminConfig.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("open isolated metadata administrator")
	}
	adminPool, _ := admin.DB()
	defer adminPool.Close()
	if err := admin.Exec("CREATE DATABASE " + namespace).Error; err != nil {
		t.Fatal("create isolated metadata database")
	}
	defer func() {
		if err := admin.Exec("DROP DATABASE " + namespace).Error; err != nil {
			t.Error("remove isolated metadata database")
		}
	}()
	db, err := gorm.Open(driver.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("open isolated metadata")
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err := db.AutoMigrate(&model.CoreSqlOrder{}, &model.CoreSqlRecord{}, &model.CoreWorkflowDetail{}, &model.CoreRollback{}); err != nil {
		t.Fatal("migrate isolated metadata")
	}
	i18n.MakeBuild(i18n.CN)
	previous := workOrderDB
	workOrderDB = func() *gorm.DB { return db }
	defer func() { workOrderDB = previous }()
	name := fmt.Sprintf("topology_%d", time.Now().UnixNano())
	client := &http.Client{Timeout: 40 * time.Second}
	rpc := func(base, method string, request, reply any) error {
		data, err := json.Marshal(request)
		if err != nil {
			return err
		}
		response, err := client.Post(base+method, "application/json", bytes.NewReader(data))
		if err != nil {
			return errors.New("engine response unavailable")
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return errors.New("engine HTTP failure")
		}
		return json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(reply)
	}
	template := &api.AuditRole{}
	if target.Kind == "postgres" {
		template.PostgresRules = api.PostgresRules{RuleEnabled: map[string]bool{"PostgresSyntaxValidation": true, "PostgresObjectResolution": true}, RuleLevel: map[string]string{}}
	}
	policy := executionPolicy(t, target.Kind, template)
	_, rules, err := dbengine.ResolveDefinition(kind, &policy)
	if err != nil {
		t.Fatal(err)
	}
	var staleApproval *api.ExecutionAuthorization
	request := func(t *testing.T, source *api.DataSource, command string, orderType int32, id string) *api.ExecRequest {
		req := &api.ExecRequest{Source: source, RuleSet: rules,
			Order: &api.Order{WorkId: id, SourceId: "topology", DataBase: target.Database, Sql: command, Type: orderType, Username: "topology_requester"}}
		if target.Kind == "postgres" {
			if staleApproval != nil && id == name+"_3" {
				req.Authorization = staleApproval
				return req
			}
			var review api.CheckReply
			if err := rpc(target.EngineURL, "/check", &api.CheckRequest{Source: source, Schema: target.Database, Sql: command, Mode: "write", RuleSet: rules}, &review); err != nil || !review.Ok {
				t.Fatalf("review failed: %v %s", err, review.Error)
			}
			now := time.Now().UTC()
			req.Authorization = &api.ExecutionAuthorization{Digest: api.ApprovalDigest(req.Order, source, rules), ApprovedBy: "topology_reviewer", ApprovedAt: now, ExpiresAt: now.Add(time.Hour), ObjectsHash: api.PostgresReviewHash(review.Records)}
		}
		return req
	}
	executeFixture := func(t *testing.T, source *api.DataSource, command string) {
		var outcome api.ExecReply
		if err := rpc(target.EngineURL, "/exec", request(t, source, command, 0, name), &outcome); err != nil || !outcome.Ok {
			t.Fatalf("engine failed: %v %s", err, outcome.Error)
		}
	}
	create, drop := "CREATE TABLE "+name+"(id INT PRIMARY KEY,v INT NOT NULL)", "DROP TABLE "+name
	if target.Kind == "doris" {
		create = "CREATE TABLE " + name + "(id INT,v INT) DUPLICATE KEY(id) DISTRIBUTED BY HASH(id) BUCKETS 1 PROPERTIES(\"replication_num\"=\"3\")"
	} else if target.Kind == "mongodb" {
		create, drop = fmt.Sprintf(`{"create":%q}`, name), fmt.Sprintf(`{"drop":%q}`, name)
	}
	executeFixture(t, target.Source, create)
	current := target.Source
	t.Cleanup(func() {
		if !t.Failed() {
			executeFixture(t, current, drop)
		}
	})
	control := func(t *testing.T, action string) *api.DataSource {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		output, err := exec.CommandContext(ctx, "python3", target.ControlPath, "control", action, name).CombinedOutput()
		if err != nil {
			t.Fatalf("control failed: %s %s", action, strings.ReplaceAll(string(output), target.Source.Password, "<redacted>"))
		}
		var result struct {
			Source *api.DataSource `json:"source"`
			Old    string          `json:"old"`
			New    string          `json:"new"`
		}
		if json.Unmarshal(output, &result) != nil {
			t.Fatalf("control failed: invalid %s evidence", action)
		}
		if action == "failover" {
			if result.Source == nil || result.New == "" || result.New == result.Old {
				t.Fatal("control failed: leadership did not change")
			}
			t.Logf("topology evidence kind=%s old=%s promoted=%s", target.Kind, result.Old, result.New)
		}
		return result.Source
	}
	insert := func(id int) string {
		if target.Kind == "mongodb" {
			return fmt.Sprintf(`{"insert":%q,"documents":[{"_id":%d,"v":1}],"writeConcern":{"w":"majority"}}`, name, id)
		}
		return fmt.Sprintf("INSERT INTO %s (id,v) VALUES(%d,1)", name, id)
	}
	verify := func(t *testing.T, id, expected int) {
		query := fmt.Sprintf("SELECT count(*) AS n FROM %s WHERE id=%d", name, id)
		if target.Kind == "mongodb" {
			query = fmt.Sprintf(`{"find":%q,"filter":{"_id":%d},"limit":2}`, name, id)
		}
		var reply api.ReadReply
		if err := rpc(target.EngineURL, "/read", &api.ReadRequest{Version: 1, Actor: "topology_verifier", Source: current, Schema: target.Database, SQL: query, RuleSet: rules, Limit: 2}, &reply); err != nil || !reply.Ok || len(reply.Results) != 1 {
			t.Fatalf("rpc failed: read evidence %v %s", err, reply.Error)
		}
		n := -1
		if target.Kind == "mongodb" {
			n = len(reply.Results[0].Data)
		} else {
			for _, row := range reply.Results[0].Data {
				for _, value := range row {
					n, _ = strconv.Atoi(fmt.Sprint(value))
				}
			}
		}
		if n != expected {
			t.Fatalf("target mismatch id=%d actual=%d expected=%d", id, n, expected)
		}
	}
	runOrder := func(t *testing.T, id int, source *api.DataSource, base, wantState string) {
		order := model.CoreSqlOrder{WorkId: fmt.Sprintf("%s_%d", name, id), SQL: insert(id), SourceId: "topology", DataBase: target.Database, Username: "topology_requester", Type: 1, Status: model.OrderStatusExecuting}
		if err := db.Create(&order).Error; err != nil {
			t.Fatal("create isolated work order")
		}
		marker, err := prepareExecution(db, &order, kind, &policy, rules)
		if err != nil {
			t.Fatal("create durable execution guard")
		}
		var reply api.ExecReply
		req := request(t, source, order.SQL, 1, order.WorkId)
		// A stopped old PostgreSQL endpoint cannot be re-reviewed. Reuse the content
		// approval captured while it was alive; the engine still validates the digest.
		rpcErr := rpc(base, "/exec", req, &reply)
		var outcome *api.ExecReply
		if rpcErr == nil {
			outcome = &reply
			if !reply.Ok {
				rpcErr = errors.New(reply.Error)
			}
		}
		if wantState == "succeeded" && (rpcErr != nil || !reply.Ok || reply.ExecutionState != "succeeded") {
			t.Fatalf("engine failed: state=%s %v", reply.ExecutionState, rpcErr)
		}
		if wantState == "unknown" && outcome != nil {
			t.Fatal("unexpected success: lost response reached platform")
		}
		if wantState == "not_started" {
			if outcome == nil || outcome.Ok || (outcome.ExecutionState != "not_started" && outcome.ExecutionState != "unknown") {
				t.Fatalf("state mismatch stale endpoint=%s %v", reply.ExecutionState, rpcErr)
			}
			// A conservative unknown is safe even when the controller knows the old
			// endpoint is stopped. Only engine evidence may authorize a new dispatch.
			wantState = outcome.ExecutionState
		}
		if err := persistExecution(db, &order, "topology_executor", outcome, rpcErr, outcome == nil, marker); err != nil {
			t.Fatal("persist topology execution evidence")
		}
		FinalizeExecution(order.WorkId, rpcErr)
		var stored model.CoreSqlOrder
		var records []model.CoreSqlRecord
		var audits int64
		if db.First(&stored, "work_id=?", order.WorkId).Error != nil || db.Where("work_id=?", order.WorkId).Find(&records).Error != nil || db.Model(&model.CoreWorkflowDetail{}).Where("work_id=?", order.WorkId).Count(&audits).Error != nil {
			t.Fatal("read platform evidence")
		}
		status, count := uint(model.OrderStatusFailed), int64(0)
		if wantState == "succeeded" {
			status, count = model.OrderStatusFinished, 1
		}
		if stored.Status != status || audits != count || len(records) != 1 || records[0].ExecutionState != wantState || records[0].AttemptState != wantState {
			t.Fatalf("state mismatch record/attempt/audit: expected=%s records=%d audit=%d status=%d", wantState, len(records), audits, stored.Status)
		}
		if wantState != "not_started" {
			if _, err := prepareExecution(db, &order, kind, &policy, rules); err == nil {
				t.Fatal("guard permitted replay after confirmed or unknown write")
			}
		}
	}
	t.Run("acknowledged_before_failover", func(t *testing.T) { runOrder(t, 1, current, target.EngineURL, "succeeded"); verify(t, 1, 1) })
	var dispatches atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dispatches.Add(1)
		response, err := client.Post(target.EngineURL+r.URL.Path, "application/json", r.Body)
		if err == nil {
			defer response.Body.Close()
			var reply api.ExecReply
			if json.NewDecoder(response.Body).Decode(&reply) != nil || !reply.Ok {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			connection, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				connection.Close() // Drop the real successful HTTP reply before platform persistence.
				return
			}
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	t.Run("committed_response_lost", func(t *testing.T) { runOrder(t, 2, current, proxy.URL, "unknown"); verify(t, 2, 1) })
	if dispatches.Load() != 1 {
		t.Fatal("guard permitted multiple lost-response dispatches")
	}
	// Capture a valid stale-node approval before terminating its endpoint.
	if target.Kind == "postgres" {
		staleApproval = request(t, target.OldSource, insert(3), 1, name+"_3").Authorization
	}
	if t.Failed() {
		return
	}
	control(t, "sync")
	current = control(t, "failover")
	t.Run("committed_data_survives", func(t *testing.T) { verify(t, 1, 1); verify(t, 2, 1); verify(t, 3, 0) })
	t.Run("stopped_old_endpoint", func(t *testing.T) { runOrder(t, 3, target.OldSource, target.EngineURL, "not_started"); verify(t, 3, 0) })
	t.Run("new_operation_after_promotion", func(t *testing.T) {
		runOrder(t, 4, current, target.EngineURL, "succeeded")
		verify(t, 4, 1)
		verify(t, 2, 1)
	})
	if target.Kind == "doris" {
		control(t, "backend_outage")
		t.Run("one_backend_unavailable", func(t *testing.T) {
			runOrder(t, 5, current, target.EngineURL, "succeeded")
			verify(t, 5, 1)
			verify(t, 2, 1)
		})
	}
	control(t, "restore")
	t.Run("former_primary_rejoins", func(t *testing.T) { verify(t, 1, 1); verify(t, 2, 1); verify(t, 3, 0); verify(t, 4, 1) })
	t.Run("unknown_stays_guarded_after_failover", func(t *testing.T) {
		var order model.CoreSqlOrder
		var record model.CoreSqlRecord
		id := name + "_2"
		if db.First(&order, "work_id=?", id).Error != nil || db.First(&record, "work_id=?", id).Error != nil || record.ExecutionState != "unknown" || record.AttemptState != "unknown" || record.AffectedKnown {
			t.Fatal("state mismatch unknown evidence changed during topology recovery")
		}
		if _, err := prepareExecution(db, &order, kind, &policy, rules); err == nil {
			t.Fatal("guard permitted replay after topology recovery")
		}
		verify(t, 2, 1)
	})
}
