package audit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/handler/manage/flow"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"

	"github.com/redis/go-redis/v9"
)

// Opt-in regression uses the current deployment and disposable test identities.
func TestBatchFailureReplayLive(t *testing.T) {
	base, config, address := os.Getenv("YEARNING_BATCH_TEST_URL"), os.Getenv("YEARNING_BATCH_TEST_CONFIG"), os.Getenv("YEARNING_BATCH_TEST_REDIS")
	if base == "" || config == "" || address == "" {
		t.Skip("set YEARNING_BATCH_TEST_URL/CONFIG/REDIS for dedicated real-source validation")
	}
	if !strings.HasPrefix(base, "http://127.0.0.1:") || !strings.HasPrefix(address, "127.0.0.1:") {
		t.Fatal("use the dedicated loopback validation deployment")
	}
	oldC, oldDB := model.C, model.DB()
	t.Cleanup(func() { model.C = oldC; model.UseDB(oldDB) })
	model.DBNew(config)
	nonce := fmt.Sprintf("%x", time.Now().UnixNano())
	devUser, dbaUser := "batch_dev_"+nonce, "batch_dba_"+nonce
	for _, name := range []string{devUser, dbaUser} {
		if err := model.CreateAccount(&model.CoreAccount{Username: name, RealName: name, Password: factory.DjangoEncrypt(nonce, string(factory.GetRandom()))}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			for _, table := range []any{&model.CoreGrained{}, &model.CoreAccount{}} {
				if err := model.DB().Where("username = ?", name).Delete(table).Error; err != nil {
					t.Error(err)
				}
			}
		})
	}
	tpl := model.CoreWorkflowTpl{Source: "batch-validation-" + nonce, Steps: factory.JsonStringify([]flow.Tpl{{Desc: "submit", Type: 0, Auditor: []string{devUser}}, {Desc: "approve", Type: 1, Auditor: []string{dbaUser}}})}
	if err := model.DB().Create(&tpl).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := model.DB().Delete(&tpl).Error; err != nil {
			t.Error(err)
		}
	})
	var source model.CoreDataSource
	if err := model.DB().Where("db_type = ? AND connection->>'$.redis.mode' = ?", 3, "standalone").First(&source).Error; err != nil {
		t.Fatal(err)
	}
	source.ID = 0
	source.SourceId, source.Source = "pv_batch_"+nonce, "batch-validation-"+nonce
	source.FlowID = int(tpl.ID)
	if err := model.DB().Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := model.DB().Delete(&source).Error; err != nil {
			t.Error(err)
		}
	})
	group := model.CoreRoleGroup{GroupId: "pv_batch_" + nonce, Name: "batch-validation-" + nonce, Permissions: factory.JsonStringify(model.PermissionList{DMLSource: []string{source.SourceId}})}
	if err := model.DB().Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := model.DB().Delete(&group).Error; err != nil {
			t.Error(err)
		}
	})
	if err := model.DB().Model(&model.CoreGrained{}).Where("username IN ?", []string{devUser, dbaUser}).Update("group", factory.JsonStringify([]string{group.GroupId})).Error; err != nil {
		t.Fatal(err)
	}

	type response struct {
		Code    int             `json:"code"`
		Payload json.RawMessage `json:"payload"`
	}
	client := &http.Client{Timeout: 60 * time.Second}
	call := func(token, method, path string, body any) response {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(method, strings.TrimRight(base, "/")+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var data response
		if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&data); err != nil {
			t.Fatalf("%s: invalid response (HTTP %d)", path, res.StatusCode)
		}
		if res.StatusCode != 200 || data.Code != 1200 {
			t.Fatalf("%s: HTTP %d business code %d", path, res.StatusCode, data.Code)
		}
		return data
	}
	dev, err := factory.JwtAuth(factory.Token{Username: devUser, RealName: devUser})
	if err != nil {
		t.Fatal(err)
	}
	dba, err := factory.JwtAuth(factory.Token{Username: dbaUser, RealName: dbaUser})
	if err != nil {
		t.Fatal(err)
	}
	prefix := "yearning:batch-validation:" + nonce + ":"

	items := []map[string]string{}
	for _, sql := range []string{"SET " + prefix + "value text", "LPUSH " + prefix + "value item", "SET " + prefix + "following should-not-run"} {
		items = append(items, map[string]string{"source_id": source.SourceId, "data_base": "db0", "sql": sql})
	}
	r := call(dev, "POST", "/api/v2/common/batch", map[string]any{"type": 1, "delay": "none", "text": "batch-validation-" + nonce, "items": items})
	var id string
	if err := json.Unmarshal(r.Payload, &id); err != nil || id == "" {
		t.Fatal("missing batch ID")
	}
	for i := 1; i <= 3; i++ {
		call(dba, "POST", "/api/v2/audit/order/state", map[string]any{"work_id": fmt.Sprintf("%s-%d", id, i), "tp": "agree", "flag": 1})
	}
	redisClient := redis.NewClient(&redis.Options{Addr: address, Password: os.Getenv("YEARNING_REDIS_TEST_PASSWORD")})
	defer redisClient.Close()
	defer func() {
		if err := redisClient.Del(context.Background(), prefix+"value", prefix+"following").Err(); err != nil {
			t.Errorf("clean batch fixtures: %v", err)
		}
	}()
	for attempt := 1; attempt <= 2; attempt++ {
		call(dba, "POST", "/api/v2/audit/order/batch", map[string]string{"batch_id": id})
		var orders []struct {
			Status uint `json:"status"`
		}
		deadline := time.Now().Add(45 * time.Second)
		for time.Now().Before(deadline) {
			r = call(dev, "GET", "/api/v2/common/batch?batch_id="+id, nil)
			if err := json.Unmarshal(r.Payload, &orders); err != nil {
				t.Fatal(err)
			}
			if len(orders) == 3 && orders[0].Status == 1 && orders[1].Status == 4 {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if len(orders) != 3 || orders[0].Status != 1 || orders[1].Status != 4 || orders[2].Status != 5 {
			t.Fatalf("attempt %d: failed dependency was bypassed in batch %s: %+v", attempt, id, orders)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		n, err := redisClient.Exists(ctx, prefix+"following").Result()
		cancel()
		if err != nil || n != 0 {
			t.Fatalf("attempt %d: following command ran or Redis verification failed", attempt)
		}
	}
	call(dba, "POST", "/api/v2/audit/order/kill", map[string]any{"work_id": fmt.Sprintf("%s-3", id)})
	t.Logf("batch %s retained; failure blocks both initial execution and replay", id)
}
