package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"engine/api"
)

// startHTTPTest 起一个真实 HTTP 引擎服务(随机端口),返回 base URL 与关闭函数。
func startHTTPTest(t *testing.T, token string) (string, func()) {
	t.Helper()
	srv := httptest.NewServer(NewHandler(NewEngine(), token))
	return srv.URL, srv.Close
}

// postJSON 向引擎发送业务请求,返回响应与原始 body。
func postJSON(t *testing.T, cli *http.Client, url, token string, v any) (*http.Response, []byte) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rep, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer rep.Body.Close()
	body, err := io.ReadAll(rep.Body)
	if err != nil {
		t.Fatal(err)
	}
	return rep, body
}

// TestEngineHTTPWire 全方法线缆端到端:JSON 进出,业务语义与旧 gRPC 版一致。
func TestEngineHTTPWire(t *testing.T) {
	src := nativeTestSource(t, "mysql")
	base, stop := startHTTPTest(t, "")
	defer stop()
	cli := &http.Client{Timeout: 10 * time.Second}

	// Check 已实现,应返回 Ok=true 且对合法 SQL 拆分出记录。
	rep, body := postJSON(t, cli, base+"/check", "", &api.CheckRequest{Source: src, Schema: "native_audit",
		Sql: "SELECT 1; SELECT 2", RuleSet: &api.AuditRole{}})
	if rep.StatusCode != http.StatusOK {
		t.Fatalf("Check status=%d body=%s", rep.StatusCode, body)
	}
	var ck api.CheckReply
	if err := json.Unmarshal(body, &ck); err != nil {
		t.Fatalf("decode CheckReply: %v", err)
	}
	if !ck.Ok || len(ck.Records) != 2 {
		t.Fatalf("Check unexpected: ok=%v records=%d body=%s", ck.Ok, len(ck.Records), body)
	}

	// MergeAlterTables:同表 ALTER 合并。
	rep, body = postJSON(t, cli, base+"/merge-alter-tables", "",
		&api.MergeAlterTablesRequest{Sqls: "ALTER TABLE t ADD a INT; ALTER TABLE t ADD b INT"})
	var mg api.MergeAlterTablesReply
	_ = json.Unmarshal(body, &mg)
	if rep.StatusCode != http.StatusOK || !mg.Ok || mg.Sql == "" {
		t.Fatalf("MergeAlterTables unexpected: status=%d body=%s", rep.StatusCode, body)
	}

	// Exec:空工单/无数据源应返回 Ok=false 且不 panic(业务错误走 200+Ok=false)。
	rep, body = postJSON(t, cli, base+"/exec", "",
		&api.ExecRequest{Order: &api.Order{Sql: "SELECT 1"}, RuleSet: &api.AuditRole{}, Source: &api.DataSource{Kind: "mysql", Ip: "", Port: 3306}})
	var ex api.ExecReply
	_ = json.Unmarshal(body, &ex)
	if rep.StatusCode != http.StatusOK || ex.Ok {
		t.Fatalf("Exec unexpected: status=%d ok=%v body=%s", rep.StatusCode, ex.Ok, body)
	}

	// Query:合法 SQL 拆出语句。
	rep, body = postJSON(t, cli, base+"/query", "",
		&api.QueryRequest{Kind: "mysql",
			Source: src, Schema: "native_audit", Sql: "SELECT 1; SELECT 2", InsulateWordList: "phone,email"})
	var qr api.QueryReply
	_ = json.Unmarshal(body, &qr)
	if rep.StatusCode != http.StatusOK || !qr.Ok || len(qr.Records) != 2 {
		t.Fatalf("Query unexpected: status=%d ok=%v records=%d body=%s", rep.StatusCode, qr.Ok, len(qr.Records), body)
	}

	// 方法不匹配 → 405(Go 1.22 method routing 默认行为)。
	res, err := http.Get(base + "/check")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /check 应 405, got %d", res.StatusCode)
	}
}

// TestAuthHTTPEndToEnd 令牌链路端到端:
//   - 业务方法无令牌/错令牌 → 401;对令牌 → 到达业务逻辑
//   - /healthz 不带令牌仍可用(容器探针不会携带令牌)
func TestAuthHTTPEndToEnd(t *testing.T) {
	base, stop := startHTTPTest(t, "s3cret-token")
	defer stop()
	cli := &http.Client{Timeout: 10 * time.Second}

	// 无令牌 → 401
	rep, _ := postJSON(t, cli, base+"/check", "", &api.CheckRequest{Source: &api.DataSource{Kind: "mysql"},
		Sql: "SELECT 1", RuleSet: &api.AuditRole{}})
	if rep.StatusCode != http.StatusUnauthorized {
		t.Fatalf("无令牌应 401, got %d", rep.StatusCode)
	}
	// 错令牌 → 401
	rep, _ = postJSON(t, cli, base+"/check", "wrong", &api.CheckRequest{Source: &api.DataSource{Kind: "mysql"},
		Sql: "SELECT 1", RuleSet: &api.AuditRole{}})
	if rep.StatusCode != http.StatusUnauthorized {
		t.Fatalf("错令牌应 401, got %d", rep.StatusCode)
	}
	// 对令牌 → 到达业务逻辑(200,业务结果非认证错误)
	rep, body := postJSON(t, cli, base+"/check", "s3cret-token", &api.CheckRequest{Source: &api.DataSource{Kind: "mysql"},
		Sql: "SELECT 1", RuleSet: &api.AuditRole{}})
	if rep.StatusCode != http.StatusOK {
		t.Fatalf("对令牌应到达业务逻辑, got %d body=%s", rep.StatusCode, body)
	}
	// 健康检查豁免:探针不带令牌
	res, err := http.Get(base + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("健康检查应豁免认证, got %d", res.StatusCode)
	}
}

// TestAuthHTTPDisabled 令牌为空(未启用认证)时全部放行——纯内网部署的现状兼容。
func TestAuthHTTPDisabled(t *testing.T) {
	base, stop := startHTTPTest(t, "")
	defer stop()
	cli := &http.Client{Timeout: 10 * time.Second}
	rep, body := postJSON(t, cli, base+"/check", "", &api.CheckRequest{Source: &api.DataSource{Kind: "mysql"},
		Sql: "SELECT 1", RuleSet: &api.AuditRole{}})
	if rep.StatusCode != http.StatusOK {
		t.Fatalf("未启用认证时不应拒绝: %d body=%s", rep.StatusCode, body)
	}
}

// TestBearerTokenHTTP 解析形态:Bearer 前缀大小写不敏感、无前缀视为缺失。
func TestBearerTokenHTTP(t *testing.T) {
	header := func(v string) *http.Request {
		req, _ := http.NewRequest(http.MethodPost, "/", nil)
		if v != "" {
			req.Header.Set("Authorization", v)
		}
		return req
	}
	if got := bearerToken(header("bearer  abc ")); got != "abc" {
		t.Fatalf("小写 bearer 也应解析: %q", got)
	}
	if got := bearerToken(header("Bearer abc")); got != "abc" {
		t.Fatalf("标准形态应解析: %q", got)
	}
	if got := bearerToken(header("raw-token")); got != "" {
		t.Fatalf("无 Bearer 前缀应视为缺失: %q", got)
	}
	if got := bearerToken(header("")); got != "" {
		t.Fatalf("无 Header 应返回空: %q", got)
	}
}

// TestBodySizeLimit 消息上限:超过 64MB 的请求体在解码层被拒(400),
// 不允许超大工单把引擎内存打爆。
func TestBodySizeLimit(t *testing.T) {
	base, stop := startHTTPTest(t, "")
	defer stop()
	cli := &http.Client{Timeout: 30 * time.Second}

	huge := &api.CheckRequest{Source: &api.DataSource{Kind: "mysql"},
		Sql: strings.Repeat("a", 65<<20), RuleSet: &api.AuditRole{}}
	b, err := json.Marshal(huge)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, base+"/check", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	rep, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer rep.Body.Close()
	if rep.StatusCode != http.StatusBadRequest {
		t.Fatalf("超限请求体应 400, got %d", rep.StatusCode)
	}
}

func TestPostgresHTTPBudgetReservesReceiptTime(t *testing.T) {
	registry := newEngineRegistry()
	called := false
	registry.register(engineHandler{kind: "postgres", check: func(context.Context, *api.CheckRequest) (*api.CheckReply, error) { return nil, nil }, exec: func(_ *Engine, ctx context.Context, _ *api.ExecRequest) (*api.ExecReply, error) {
		called = true
		end, ok := ctx.Deadline()
		left := time.Until(end)
		if !ok || left <= api.MaxPostgresTimeoutMS*time.Millisecond || left+RequestReadTimeout >= ResponseWriteTimeout {
			t.Fatalf("invalid execution budget: %v", left)
		}
		return &api.ExecReply{Ok: true, ExecutionState: "succeeded"}, nil
	}})
	src := &api.DataSource{Kind: "postgres"}
	role := &api.AuditRole{}
	role.PostgresMaxTransactionMS = api.MaxPostgresTimeoutMS
	body, err := json.Marshal(api.ExecRequest{Source: src, RuleSet: role, Order: &api.Order{Sql: "fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	NewHandler(&Engine{registry: registry}, "").ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/exec", bytes.NewReader(body)))
	if !called || w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "succeeded") {
		t.Fatalf("missing receipt: %s", w.Body.String())
	}
}

func TestExpiredPostgresBudgetDoesNotDispatch(t *testing.T) {
	req := api.ExecRequest{Source: &api.DataSource{Kind: "postgres"}, Order: &api.Order{Sql: "fixture"}, DispatchDeadlineMS: time.Now().Add(-time.Second).UnixMilli()}
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	NewHandler(&Engine{registry: newEngineRegistry()}, "").ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/exec", bytes.NewReader(body)))
	var result api.ExecReply
	if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.ExecutionState != "not_started" || result.Ok {
		t.Fatalf("unexpected reply: %v %s", err, w.Body.String())
	}
}
