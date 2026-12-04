package server

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"engine/api"
	"engine/internal/server/emetrics"
)

func rpcMetric(method, result string) int {
	prefix := fmt.Sprintf("engine_rpc_total{method=%q,result=%q} ", method, result)
	for _, line := range strings.Split(emetrics.Render(), "\n") {
		if strings.HasPrefix(line, prefix) {
			n, _ := strconv.Atoi(strings.TrimPrefix(line, prefix))
			return n
		}
	}
	return 0
}

func TestHTTPObservabilityInvalidRepeatedAndConcurrentRequests(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	h := NewHandler(NewEngine(), "valid-token")
	const secret = "password-sentinel-should-not-be-logged"
	cases := []struct {
		name, path, token, body, method, result string
		status                                  int
	}{
		{"invalid-json", "/v1/check", "valid-token", `{"sql":"` + secret + `",`, "Check", "error", 400},
		{"multiple-json", "/v1/check", "valid-token", `{} {"password":"` + secret + `"}`, "Check", "error", 400},
		{"trailing-garbage", "/v1/check", "valid-token", `{} ` + secret, "Check", "error", 400},
		{"unauthorized", "/v1/check", secret, `{}`, "Check", "error", 401},
		{"business-failure", "/v1/exec", "valid-token", `{}`, "Exec", "error", 200},
		{"blocked-record", "/v1/query", "valid-token", `{"kind":"mysql","sql":"DELETE FROM t WHERE secret='` + secret + `'","source":{"kind":"mysql"}}`, "Query", "error", 200},
		{"success", "/v1/merge-alter-tables", "valid-token", `{"sqls":"SELECT 1"}`, "MergeAlterTables", "ok", 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := rpcMetric(tc.method, tc.result)
			run := func() {
				r := httptest.NewRequest(http.MethodPost, tc.path+"?ignored="+secret, strings.NewReader(tc.body))
				r.Header.Set("Authorization", "Bearer "+tc.token)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != tc.status {
					t.Errorf("status = %d, want %d", w.Code, tc.status)
				}
			}
			for range 3 {
				run()
			}
			var workers sync.WaitGroup
			for range 32 {
				workers.Go(run)
			}
			workers.Wait()
			if got := rpcMetric(tc.method, tc.result) - before; got != 35 {
				t.Errorf("metric increments = %d, want 35", got)
			}
		})
	}
	if got := logs.String(); strings.Contains(got, secret) || strings.Contains(got, "DELETE FROM") || strings.Contains(got, "valid-token") {
		t.Fatal("request logs disclosed credentials, query text or URL parameters")
	}
	if lines := strings.Count(logs.String(), "\n"); lines != len(cases)*35 {
		t.Fatalf("completion logs = %d, want %d", lines, len(cases)*35)
	}
}

func TestBusinessFailureDistinguishesBlockingErrorsFromWarnings(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reply  any
		failed bool
	}{
		{"missing reply", (*api.ExecReply)(nil), true},
		{"audit blocked", &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 1}}}, true},
		{"audit warning", &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 2, Error: "warning"}}}, false},
		{"execution failed", &api.ExecReply{Ok: false}, true},
		{"execution warning", &api.ExecReply{Ok: true, Records: []*api.Record{{Error: "rollback backup unavailable"}}}, false},
		{"query blocked", &api.QueryReply{Ok: true, Records: []*api.Record{nil, {Level: 1}}}, true},
		{"query failed", &api.QueryReply{Ok: true, Error: "query failed"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := businessFailed(tc.reply); got != tc.failed {
				t.Fatalf("failed = %v, want %v", got, tc.failed)
			}
		})
	}
}

func TestDecodeAcceptsOnlyOneJSONValue(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"sql":"SELECT 1"}`, true},
		{"{} \n\t\r", true},
		{"", false},
		{"{", false},
		{`{} {}`, false},
		{`{} null`, false},
		{`{} trailing`, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			var req api.QueryRequest
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/v1/query", strings.NewReader(tc.body))
			if got := decode(w, r, &req); got != tc.ok {
				t.Fatalf("decode = %v, want %v", got, tc.ok)
			}
		})
	}
}
