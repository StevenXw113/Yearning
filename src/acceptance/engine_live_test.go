package acceptance_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"engine/api"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"github.com/vmihailenco/msgpack/v5"
	"golang.org/x/net/websocket"
)

type liveTarget struct {
	SourceID string `json:"source_id"`
	QueryID  string `json:"query_source_id"`
	Database string `json:"database"`
	OSC      bool   `json:"osc"`
}
type liveEvidence struct {
	Date     string   `json:"date"`
	Sources  int      `json:"connected_sources"`
	Orders   []string `json:"orders"`
	Checks   []string `json:"checks"`
	Complete bool     `json:"complete"`
}
type liveRun struct {
	t                               *testing.T
	url, actor, token, admin, nonce string
	http                            *http.Client
	evidence                        *liveEvidence
}

// Opt-in acceptance targets the deployed host and engine. Credentials stay in
// the ignored local configuration; evidence contains source IDs and outcomes.
func TestEngineOwnershipLive(t *testing.T) {
	config := os.Getenv("YEARNING_ACCEPTANCE_CONFIG")
	if config == "" {
		t.Skip("set YEARNING_ACCEPTANCE_CONFIG for deployed real-source acceptance")
	}
	model.DBNew(config)
	client, err := calls.Client()
	if err != nil {
		t.Fatal(err)
	}
	var sources []model.CoreDataSource
	if err := model.DB().Order("db_type,id").Find(&sources).Error; err != nil {
		t.Fatal(err)
	}
	for i := range sources {
		source := &sources[i]
		t.Run(source.SourceId, func(t *testing.T) {
			wire, err := calls.DataSourceToAPI(source)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			for _, operation := range []api.SourceOperation{api.SourceTest, api.SourceDatabases} {
				reply, err := client.Source(ctx, &api.SourceRequest{Version: 1, Operation: operation, Source: wire})
				if err != nil {
					t.Fatal(err)
				}
				if !reply.Ok {
					t.Fatal(reply.Error)
				}
				t.Log(wire.Kind, operation, reply.Names)
			}
		})
	}
	if t.Failed() {
		t.Fatal("datasource connectivity failed")
	}
	base := strings.TrimRight(os.Getenv("YEARNING_ACCEPTANCE_URL"), "/")
	if base == "" {
		t.Fatal("YEARNING_ACCEPTANCE_URL is required")
	}
	data, err := os.ReadFile(os.Getenv("YEARNING_ACCEPTANCE_TARGETS"))
	if err != nil {
		t.Fatal(err)
	}
	var targets []liveTarget
	if err := json.Unmarshal(data, &targets); err != nil || len(targets) == 0 {
		t.Fatal("invalid acceptance targets")
	}
	var random [5]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(random[:])
	actor := "engine_accept_" + nonce
	if err := model.CreateAccount(&model.CoreAccount{Username: actor, RealName: actor, Password: factory.DjangoEncrypt(nonce, string(factory.GetRandom())), IsRecorder: 2}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, table := range []any{&model.CoreGrained{}, &model.CoreAccount{}} {
			if err := model.DB().Where("username = ?", actor).Delete(table).Error; err != nil {
				t.Error(err)
			}
		}
		if err := model.DB().Where("group_id = ?", actor).Delete(&model.CoreRoleGroup{}).Error; err != nil {
			t.Error(err)
		}
	})
	var ids []string
	for _, source := range sources {
		ids = append(ids, source.SourceId)
	}
	grants := model.PermissionList{DDLSource: ids, DMLSource: ids, QuerySource: ids}
	if err := model.DB().Create(&model.CoreRoleGroup{Name: actor, GroupId: actor, Permissions: factory.JsonStringify(grants)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.DB().Model(&model.CoreGrained{}).Where("username = ?", actor).Update("group", factory.JsonStringify([]string{actor})).Error; err != nil {
		t.Fatal(err)
	}
	token, err := factory.JwtAuth(factory.Token{Username: actor, RealName: actor})
	if err != nil {
		t.Fatal(err)
	}
	admin, err := factory.JwtAuth(factory.Token{Username: "admin", RealName: "admin", IsRecord: true})
	if err != nil {
		t.Fatal(err)
	}
	evidence := &liveEvidence{Date: time.Now().Format(time.RFC3339), Sources: len(sources)}
	t.Cleanup(func() {
		evidence.Complete = !t.Failed()
		if path := os.Getenv("YEARNING_ACCEPTANCE_EVIDENCE"); path != "" {
			b, _ := json.MarshalIndent(evidence, "", "  ")
			if err := os.WriteFile(path, b, 0600); err != nil {
				t.Error(err)
			}
		}
	})
	for _, target := range targets {
		t.Run("workflow_"+target.SourceID, func(t *testing.T) {
			r := &liveRun{t: t, url: base, actor: actor, token: token, admin: admin, nonce: nonce, http: &http.Client{Timeout: 75 * time.Second}, evidence: evidence}
			var source model.CoreDataSource
			if err := model.DB().Where("source_id = ?", target.SourceID).First(&source).Error; err != nil {
				t.Fatal(err)
			}
			r.exercise(target, source.DBType)
		})
	}
}

func (r *liveRun) note(check string) {
	r.t.Helper()
	r.evidence.Checks = append(r.evidence.Checks, check)
	r.t.Log("PASS", check)
}

func (r *liveRun) call(token, path string, body any) {
	r.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		r.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, r.url+path, bytes.NewReader(b))
	if err != nil {
		r.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	response, err := r.http.Do(req)
	if err != nil {
		r.t.Fatal(path, err)
	}
	defer response.Body.Close()
	b, _ = io.ReadAll(io.LimitReader(response.Body, 1<<20))
	var reply struct {
		Code int    `json:"code"`
		Text string `json:"text"`
	}
	if response.StatusCode != 200 || json.Unmarshal(b, &reply) != nil || reply.Code != 1200 {
		r.t.Fatalf("%s: HTTP %d %s", path, response.StatusCode, b)
	}
}

func (r *liveRun) order(target liveTarget, sql string, kind int, method string) model.CoreSqlOrder {
	r.t.Helper()
	label := "engine-ownership-" + r.nonce + "-" + fmt.Sprint(len(r.evidence.Orders))
	r.call(r.token, "/api/v2/common/post", map[string]any{"source_id": target.SourceID, "data_base": target.Database, "sql": sql, "type": kind, "delay": "manual", "text": label, "ddl_method": method})
	var order model.CoreSqlOrder
	if err := model.DB().Where("text = ? AND username = ?", label, r.actor).First(&order).Error; err != nil {
		r.t.Fatal(err)
	}
	r.evidence.Orders = append(r.evidence.Orders, order.WorkId)
	if order.RequiresDBAApproval {
		r.call(r.admin, "/api/v2/audit/order/dba", map[string]any{"work_id": order.WorkId, "action": "approve", "reason": "Remove only the dedicated engine acceptance fixture"})
	}
	for n := 0; n < 8 && order.Status == model.OrderStatusAuditing; n++ {
		r.call(r.admin, "/api/v2/audit/order/state", map[string]any{"tp": "agree", "work_id": order.WorkId, "flag": order.CurrentStep})
		if err := model.DB().Where("work_id = ?", order.WorkId).First(&order).Error; err != nil {
			r.t.Fatal(err)
		}
	}
	if order.Status != model.OrderStatusWaiting {
		r.t.Fatalf("approval did not reach waiting: %s %d", order.WorkId, order.Status)
	}
	r.call(r.admin, "/api/v2/audit/order/state", map[string]any{"tp": "execute", "work_id": order.WorkId})
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if err := model.DB().Where("work_id = ?", order.WorkId).First(&order).Error; err != nil {
			r.t.Fatal(err)
		}
		if (order.Status != model.OrderStatusExecuting && !(order.Status == model.OrderStatusWaiting && (order.QueueState == "queued" || order.QueueState == "claimed"))) || time.Now().After(deadline) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	var records []model.CoreSqlRecord
	if err := model.DB().Where("work_id = ?", order.WorkId).Find(&records).Error; err != nil {
		r.t.Fatal(err)
	}
	if order.Status != model.OrderStatusFinished {
		r.t.Fatalf("execution %s status=%d records=%+v osc=%s", order.WorkId, order.Status, records, order.OSCInfo)
	}
	if len(records) == 0 {
		r.t.Fatal("execution evidence missing")
	}
	for _, record := range records {
		if record.ExecutionState != "succeeded" {
			r.t.Fatalf("execution evidence not successful: %+v", record)
		}
	}
	var workflow int64
	if err := model.DB().Model(&model.CoreWorkflowDetail{}).Where("work_id = ?", order.WorkId).Count(&workflow).Error; err != nil || workflow < 3 {
		r.t.Fatal("workflow evidence missing", err, workflow)
	}
	r.note("order " + order.WorkId + " execution and workflow evidence")
	return order
}

func (r *liveRun) connect(target liveTarget) *websocket.Conn {
	r.t.Helper()
	r.call(r.token, "/api/v2/query/post", map[string]any{"source_id": target.QueryID, "text": "engine-ownership-" + r.nonce})
	var approval model.CoreQueryOrder
	if err := model.DB().Where("username = ?", r.actor).Last(&approval).Error; err != nil {
		r.t.Fatal(err)
	}
	if approval.Status == 1 {
		r.call(r.admin, "/api/v2/audit/query/agreed", map[string]any{"work_id": approval.WorkId})
	}
	url := "ws" + strings.TrimPrefix(r.url, "http") + "/api/v2/query/results?source_id=" + target.QueryID
	cfg, err := websocket.NewConfig(url, r.url)
	if err != nil {
		r.t.Fatal(err)
	}
	cfg.Protocol = []string{r.token}
	cfg.Header.Set("Authorization", "Bearer "+r.token)
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		r.t.Fatal("query websocket", err)
	}
	return ws
}

type wsReply struct {
	Error   string             `msgpack:"error"`
	Status  bool               `msgpack:"status"`
	Results []*api.QueryResult `msgpack:"results"`
}

func (r *liveRun) query(ws *websocket.Conn, schema, sql string) wsReply {
	r.t.Helper()
	if err := ws.SetDeadline(time.Now().Add(70 * time.Second)); err != nil {
		r.t.Fatal(err)
	}
	b, _ := msgpack.Marshal(map[string]any{"sql": sql, "schema": schema, "type": 0})
	if err := websocket.Message.Send(ws, b); err != nil {
		r.t.Fatal(err)
	}
	if err := websocket.Message.Receive(ws, &b); err != nil {
		r.t.Fatal(err)
	}
	var reply wsReply
	if err := msgpack.Unmarshal(b, &reply); err != nil {
		r.t.Fatal(err)
	}
	return reply
}

func (r *liveRun) exercise(target liveTarget, kind int) {
	r.t.Helper()
	if target.QueryID == "" {
		target.QueryID = target.SourceID
	}
	object := "ea" + r.nonce[:8]
	value := r.nonce
	create, insert, read, cleanup, blocked := "", "", "", "", ""
	switch kind {
	case 0, 1, 4:
		create = "CREATE TABLE " + object + " (id INT NOT NULL PRIMARY KEY, note VARCHAR(10) NOT NULL)"
		if kind == 4 {
			create = "CREATE TABLE " + object + " (id INT NOT NULL, note VARCHAR(10) NOT NULL) DUPLICATE KEY(id) DISTRIBUTED BY HASH(id) BUCKETS 1 PROPERTIES(\"replication_num\"=\"1\")"
		}
		insert = "INSERT INTO " + object + " (id,note) VALUES (1,'" + value + "')"
		read = "SELECT id,note FROM " + object + " WHERE id=1"
		cleanup = "DROP TABLE " + object
		blocked = "DELETE FROM " + object + " WHERE id=1"
	case 2:
		create = `{"create":"` + object + `"}`
		insert = `{"insert":"` + object + `","documents":[{"_id":1,"note":"` + value + `"}]}`
		read = `{"find":"` + object + `","filter":{"_id":1},"limit":1}`
		cleanup = `{"drop":"` + object + `"}`
		blocked = insert
	case 3:
		object = "yearning:engine_acceptance:" + r.nonce
		insert = "SET " + object + " " + value + " PX 300000"
		read = "GET " + object
		cleanup = "DEL " + object
		blocked = insert
	default:
		r.t.Fatal("unsupported target kind")
	}
	created := false
	oscPrefix := ""
	r.t.Cleanup(func() {
		if !created {
			return
		}
		r.order(target, cleanup, map[bool]int{true: 1, false: 0}[kind == 3], "native")
		if oscPrefix != "" {
			r.order(target, "DROP TABLE IF EXISTS "+oscPrefix+"_del, "+oscPrefix+"_ghc, "+oscPrefix+"_gho, "+oscPrefix+"_pending, "+oscPrefix+"_committed", 0, "native")
		}
		var source model.CoreDataSource
		if err := model.DB().Where("source_id = ?", target.SourceID).First(&source).Error; err != nil {
			r.t.Fatal(err)
		}
		wire, err := calls.DataSourceToAPI(&source)
		if err != nil {
			r.t.Fatal(err)
		}
		client, err := calls.Client()
		if err != nil {
			r.t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if kind == 3 {
			reply, err := client.Read(ctx, &api.ReadRequest{Version: 1, Actor: r.actor, Source: wire, Schema: target.Database, SQL: "EXISTS " + object, RuleSet: &api.AuditRole{}, Limit: 10})
			if err != nil || !reply.Ok {
				r.t.Fatal("verify Redis cleanup", reply, err)
			}
			b, _ := json.Marshal(reply.Results)
			if !bytes.Contains(b, []byte(`"0"`)) && !bytes.Contains(b, []byte(`:0`)) {
				r.t.Fatalf("Redis fixture still exists: %s", b)
			}
		} else {
			reply, err := client.Source(ctx, &api.SourceRequest{Version: 1, Operation: api.SourceCollections, Source: wire, Database: target.Database})
			if err != nil || !reply.Ok {
				r.t.Fatal("verify fixture cleanup", reply, err)
			}
			for _, name := range reply.Names {
				if name == object || strings.HasPrefix(name, "_"+object+"_") {
					r.t.Fatal("fixture remains", name)
				}
			}
		}
		created = false
		r.note(fmt.Sprintf("%s dedicated fixture removed", target.SourceID))
	})
	if create != "" {
		r.order(target, create, 0, "native")
		created = true
	}
	r.order(target, insert, 1, "native")
	created = true
	if target.OSC {
		job := r.order(target, "ALTER TABLE "+object+" ADD COLUMN engine_x INT NULL", 0, "gh-ost")
		hash := sha256.Sum256([]byte(job.WorkId))
		oscPrefix = "_yosc_" + hex.EncodeToString(hash[:])[:32]
		var record model.CoreSqlRecord
		if err := model.DB().Where("work_id = ?", job.WorkId).First(&record).Error; err != nil || len(record.OSCReceipt) == 0 {
			r.t.Fatal("OSC durable receipt absent from platform audit")
		}
		client, err := calls.Client()
		if err != nil {
			r.t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		reply, err := client.OSC(ctx, &api.OSCRequest{Version: 1, Operation: "status", JobID: job.WorkId})
		cancel()
		if err != nil || reply == nil || !reply.Ok || reply.State != "succeeded" || reply.Evidence == "" || reply.Epoch < 1 {
			r.t.Fatal("OSC durable state differs from platform audit")
		}
		r.note("remote gh-ost migration")
	}
	ws := r.connect(target)
	defer ws.Close()
	var reply wsReply
	deadline := time.Now().Add(15 * time.Second)
	for {
		reply = r.query(ws, target.Database, read)
		if reply.Error != "" || reply.Status {
			r.t.Fatalf("query rejected: %+v", reply)
		}
		encoded, _ := json.Marshal(reply.Results)
		if bytes.Contains(encoded, []byte(value)) {
			break
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("query missing written value: %s", encoded)
		}
		time.Sleep(200 * time.Millisecond)
	}
	r.note(target.SourceID + " real write/read through host websocket")
	if rejected := r.query(ws, target.Database, blocked); rejected.Error == "" {
		r.t.Fatal("readonly websocket accepted a write")
	}
	r.note(target.SourceID + " readonly write rejection")
	var audits int64
	if err := model.DB().Model(&model.CoreQueryRecord{}).Where("work_id IN (SELECT work_id FROM core_query_orders WHERE username = ?)", r.actor).Where("`sql` = ?", read).Count(&audits).Error; err != nil || audits < 1 {
		r.t.Fatal("query audit missing", err)
	}
	r.note(target.SourceID + " host query audit persisted")
	// Keep the websocket open while withdrawing its committed datasource grant.
	var group model.CoreRoleGroup
	if err := model.DB().Where("group_id = ?", r.actor).First(&group).Error; err != nil {
		r.t.Fatal(err)
	}
	var grant model.PermissionList
	if err := json.Unmarshal(group.Permissions, &grant); err != nil {
		r.t.Fatal(err)
	}
	original := group.Permissions
	grant.QuerySource = nil
	if err := model.DB().Model(&group).Update("permissions", factory.JsonStringify(grant)).Error; err != nil {
		r.t.Fatal(err)
	}
	rejected := r.query(ws, target.Database, read)
	if err := model.DB().Model(&group).Update("permissions", original).Error; err != nil {
		r.t.Fatal(err)
	}
	if !rejected.Status && rejected.Error == "" {
		r.t.Fatal("open websocket ignored grant revocation")
	}
	r.note(target.SourceID + " open websocket grant revocation")
}
