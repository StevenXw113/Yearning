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

	"github.com/redis/go-redis/v9"
)

// Opt-in regression through real HTTP routes and Redis. All test data is retained.
func TestBatchFailureReplayLive(t *testing.T) {
	base, statePath, accountsPath, address := os.Getenv("YEARNING_BATCH_TEST_URL"), os.Getenv("YEARNING_BATCH_TEST_STATE"), os.Getenv("YEARNING_BATCH_TEST_ACCOUNTS"), os.Getenv("YEARNING_BATCH_TEST_REDIS")
	if base == "" || statePath == "" || accountsPath == "" || address == "" {
		t.Skip("set YEARNING_BATCH_TEST_URL/STATE/ACCOUNTS/REDIS for the retained real-source fixture")
	}
	var state struct {
		Run, Dev, DBA, Prefix string
		Sources               []string
	}
	var accounts struct{ Password string }
	for path, dst := range map[string]any{statePath: &state, accountsPath: &accounts} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, dst); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.HasPrefix(state.Run, "FT-Batch-") || len(state.Sources) != 4 || state.Prefix == "" {
		t.Fatal("expected a dedicated FT-Batch fixture with four source IDs")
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
	login := func(user string) string {
		r := call("", "POST", "/login", map[string]string{"username": user, "password": accounts.Password})
		var p struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(r.Payload, &p); err != nil || p.Token == "" {
			t.Fatal("test account login failed")
		}
		return p.Token
	}
	dev, dba := login(state.Dev), login(state.DBA)
	prefix := fmt.Sprintf("%sregression:%d:", state.Prefix, time.Now().UnixNano())
	items := []map[string]string{}
	for _, sql := range []string{"SET " + prefix + "value text", "LPUSH " + prefix + "value item", "SET " + prefix + "following should-not-run"} {
		items = append(items, map[string]string{"source_id": state.Sources[3], "data_base": "db0", "sql": sql})
	}
	r := call(dev, "POST", "/api/v2/common/batch", map[string]any{"type": 1, "delay": "none", "text": state.Run + " failure replay regression", "items": items})
	var id string
	if err := json.Unmarshal(r.Payload, &id); err != nil || id == "" {
		t.Fatal("missing batch ID")
	}
	for i := 1; i <= 3; i++ {
		call(dba, "POST", "/api/v2/audit/order/state", map[string]any{"work_id": fmt.Sprintf("%s-%d", id, i), "tp": "agree", "flag": 1})
	}
	redisClient := redis.NewClient(&redis.Options{Addr: address})
	defer redisClient.Close()
	for attempt := 1; attempt <= 2; attempt++ {
		call(dba, "POST", "/api/v2/audit/order/batch", map[string]string{"batch_id": id})
		r = call(dev, "GET", "/api/v2/common/batch?batch_id="+id, nil)
		var orders []struct {
			Status uint `json:"status"`
		}
		if err := json.Unmarshal(r.Payload, &orders); err != nil {
			t.Fatal(err)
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
	t.Logf("batch %s retained; failure blocks both initial execution and replay", id)
}
