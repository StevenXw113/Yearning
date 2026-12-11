package acceptance_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/handler/manage/flow"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"github.com/redis/go-redis/v9"
)

func TestPersistentQueueEntrypointsLive(t *testing.T) {
	config, base, address := os.Getenv("YEARNING_ACCEPTANCE_CONFIG"), os.Getenv("YEARNING_ACCEPTANCE_URL"), os.Getenv("YEARNING_REDIS_TEST_ADDR")
	if config == "" || address == "" {
		t.Skip("dedicated deployment and Redis required")
	}
	if !strings.HasPrefix(base, "http://127.0.0.1:") || !strings.HasPrefix(address, "127.0.0.1:") {
		t.Fatal("dedicated loopback deployment required")
	}
	model.DBNew(config)
	nonce := fmt.Sprintf("%x", time.Now().UnixNano())
	actor := "pv008_queue_" + nonce
	if err := model.CreateAccount(&model.CoreAccount{Username: actor, RealName: actor, Password: factory.DjangoEncrypt(nonce, string(factory.GetRandom()))}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		model.DB().Where("username = ?", actor).Delete(&model.CoreGrained{})
		model.DB().Where("username = ?", actor).Delete(&model.CoreAccount{})
	}()
	tpl := model.CoreWorkflowTpl{Source: actor, Steps: factory.JsonStringify([]flow.Tpl{{Desc: "submit", Type: 0, Auditor: []string{actor}}, {Desc: "approve", Type: 1, Auditor: []string{"admin"}}})}
	if err := model.DB().Create(&tpl).Error; err != nil {
		t.Fatal(err)
	}
	defer model.DB().Delete(&tpl)
	var src model.CoreDataSource
	if err := model.DB().Where("db_type = 3 AND connection->>'$.redis.mode' = 'standalone'").First(&src).Error; err != nil {
		t.Fatal(err)
	}
	src.ID, src.SourceId, src.Source, src.FlowID = 0, actor, actor, int(tpl.ID)
	if err := model.DB().Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	defer model.DB().Delete(&src)
	group := model.CoreRoleGroup{GroupId: actor, Name: actor, Permissions: factory.JsonStringify(model.PermissionList{DMLSource: []string{src.SourceId}})}
	if err := model.DB().Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	defer model.DB().Delete(&group)
	if err := model.DB().Model(&model.CoreGrained{}).Where("username = ?", actor).Update("group", factory.JsonStringify([]string{actor})).Error; err != nil {
		t.Fatal(err)
	}
	token, err := factory.JwtAuth(factory.Token{Username: actor, RealName: actor})
	if err != nil {
		t.Fatal(err)
	}
	admin, err := factory.JwtAuth(factory.Token{Username: "admin", RealName: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	r := &liveRun{t: t, url: base, actor: actor, token: token, admin: admin, nonce: nonce, http: &http.Client{Timeout: 30 * time.Second}, evidence: &liveEvidence{}}
	rc := redis.NewClient(&redis.Options{Addr: address, Password: os.Getenv("YEARNING_REDIS_TEST_PASSWORD")})
	defer rc.Close()
	var keys []string
	defer func() {
		if len(keys) > 0 {
			rc.Del(context.Background(), keys...)
		}
	}()
	load := func(o *model.CoreSqlOrder) {
		t.Helper()
		if err := model.DB().Where("work_id = ?", o.WorkId).First(o).Error; err != nil {
			t.Fatal(err)
		}
	}
	submit := func(label, delay string, approve bool) model.CoreSqlOrder {
		t.Helper()
		key := "yearning:pv008-queue:" + nonce + ":" + label
		keys = append(keys, key)
		r.call(token, "/api/v2/common/post", map[string]any{"source_id": src.SourceId, "data_base": "db0", "sql": "INCR " + key, "type": 1, "delay": delay, "text": actor + label, "table": actor})
		var o model.CoreSqlOrder
		if err := model.DB().Where("text = ? AND username = ?", actor+label, actor).First(&o).Error; err != nil {
			t.Fatal(err)
		}
		if approve {
			r.call(admin, "/api/v2/audit/order/state", map[string]any{"tp": "agree", "work_id": o.WorkId, "flag": o.CurrentStep})
			load(&o)
		}
		return o
	}
	verify := func(o *model.CoreSqlOrder, key string) {
		t.Helper()
		deadline := time.Now().Add(40 * time.Second)
		for time.Now().Before(deadline) {
			load(o)
			if o.Status == model.OrderStatusFinished && o.QueueState == "done" {
				break
			}
			if o.QueueState == "blocked" || o.QueueState == "unknown" {
				t.Fatalf("execution blocked: %s %s", o.QueueState, o.QueueReason)
			}
			time.Sleep(150 * time.Millisecond)
		}
		if o.Status != model.OrderStatusFinished || o.QueueState != "done" {
			t.Fatalf("queue not finished: status=%d queue=%s reason=%s", o.Status, o.QueueState, o.QueueReason)
		}
		value, err := rc.Get(t.Context(), key).Int()
		if err != nil || value != 1 {
			t.Fatalf("expected exactly one actual mutation: value=%d err=%v", value, err)
		}
		var records []model.CoreSqlRecord
		if err = model.DB().Where("work_id = ?", o.WorkId).Find(&records).Error; err != nil || len(records) != 1 || records[0].ExecutionState != "succeeded" {
			t.Fatal("target and durable execution evidence disagree")
		}
		var history int64
		if err = model.DB().Model(&model.CoreWorkflowDetail{}).Where("work_id = ? AND action LIKE ?", o.WorkId, "%持久执行队列%").Count(&history).Error; err != nil || history != 1 {
			t.Fatal("durable queue audit missing or duplicated")
		}
	}
	t.Run("final approval immediate", func(t *testing.T) { o := submit("immediate", "none", true); verify(&o, keys[len(keys)-1]) })
	t.Run("scheduled after host restart", func(t *testing.T) {
		script := os.Getenv("YEARNING_QUEUE_RESTART_SCRIPT")
		if script == "" {
			t.Skip("explicit host restart script required")
		}
		o := submit("restart", time.Now().Add(time.Hour).Format("2006-01-02 15:04"), true)
		if o.QueueState != "queued" {
			t.Fatal("scheduled intent not durable")
		}
		if n, err := rc.Exists(t.Context(), keys[len(keys)-1]).Result(); err != nil || n != 0 {
			t.Fatal("future task dispatched early")
		}
		shell := os.Getenv("YEARNING_QUEUE_RESTART_SHELL")
		if shell == "" {
			shell = "pwsh.exe"
		}
		command := exec.CommandContext(t.Context(), shell, "-NoProfile", "-NonInteractive", "-File", script)
		if err := command.Run(); err != nil {
			t.Fatalf("dedicated host restart failed: %v", err)
		}
		load(&o)
		if o.QueueState != "queued" {
			t.Fatal("host restart lost waiting intent")
		}
		r.call(admin, "/api/v2/audit/order/scheduled", map[string]any{"work_id": o.WorkId, "delay": time.Now().Add(-time.Minute).Format("2006-01-02 15:04")})
		verify(&o, keys[len(keys)-1])
	})
	t.Run("cancel queued schedule", func(t *testing.T) {
		o := submit("cancel", time.Now().Add(time.Hour).Format("2006-01-02 15:04"), true)
		r.call(admin, "/api/v2/audit/order/kill", map[string]any{"work_id": o.WorkId})
		load(&o)
		if o.QueueState != "cancelled" || o.Status != model.OrderStatusFailed {
			t.Fatal("queued cancellation not persisted")
		}
		if n, err := rc.Exists(t.Context(), keys[len(keys)-1]).Result(); err != nil || n != 0 {
			t.Fatal("cancelled task changed real target")
		}
	})
	t.Run("automatic submit transaction and disabled configuration", func(t *testing.T) {
		task := model.CoreAutoTask{Name: actor, SourceId: src.SourceId, DataBase: "db0", Table: actor, Status: 1, Affectrow: 1, TaskId: actor}
		if err := model.DB().Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		defer model.DB().Delete(&task)
		o := submit("auto", "manual", false)
		verify(&o, keys[len(keys)-1])
		if o.QueueActor != "AutoTask Robot" || o.CurrentStep != 2 {
			t.Fatal("automatic workflow did not finish through shared queue")
		}
		if err := model.DB().Model(&task).Update("status", 0).Error; err != nil {
			t.Fatal(err)
		}
		o = submit("disabled", "manual", false)
		if o.QueueState != "" || o.Status != model.OrderStatusAuditing {
			t.Fatal("disabled task bypassed approval")
		}
		r.call(admin, "/api/v2/audit/order/kill", map[string]any{"work_id": o.WorkId})
	})
	t.Log("actual Redis INCR exactly once; immediate, scheduled restart, cancel and automatic entries share durable queue and audit")
}
