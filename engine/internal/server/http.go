package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"engine/api"
	"engine/governance"
	"engine/internal/server/emetrics"
)

// maxMsgSize 单条请求/响应上限:默认 HTTP 中间件 1MB 装不下长 INSERT 工单
// (大 VALUES 批次),放宽到 64MB;再大的工单本就该拆分提交。
const maxMsgSize = 64 << 20

// WriteTimeout starts before request body decoding. Allow one full PostgreSQL
// transaction plus admission/review, then separate time for the final receipt.
const (
	RequestReadTimeout      = 30 * time.Second
	postgresDispatchTimeout = api.MaxPostgresTimeoutMS*time.Millisecond + time.Minute
	ResponseWriteTimeout    = RequestReadTimeout + postgresDispatchTimeout + time.Minute
)

// bearerPrefix Bearer 方案前缀(大小写不敏感解析,见 bearerToken)。
const bearerPrefix = "bearer "

// NewHandler 构建引擎 HTTP 处理器:业务路由 + Bearer 令牌认证 + 计时埋点。
// 替代原 gRPC 骨架(EngineService/健康检查/认证与统计拦截器)。
//
// 认证语义与原 interceptor.go 一致:token 为空 = 不启用认证(纯内网部署
// 现状兼容);/healthz 豁免认证(容器探针不会携带令牌)。业务错误
// (Ok=false/Error 非空)走 200 + 业务体,HTTP 状态码只表达协议层失败。
func NewHandler(eng *Engine, token string) http.Handler {
	slots := make(chan struct{}, governance.HandlerLimit())
	controlSlots := make(chan struct{}, 2)
	h := &handler{eng: eng}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /osc", timed("OSC", func(w http.ResponseWriter, r *http.Request) {
		var req api.OSCRequest
		if !decode(w, r, &req) {
			return
		}
		reply(w, h.eng.OSC(r.Context(), &req), nil)
	}))
	mux.HandleFunc("POST /read", timed("Read", func(w http.ResponseWriter, r *http.Request) {
		var req api.ReadRequest
		if !decode(w, r, &req) {
			return
		}
		rep, err := h.eng.Read(r.Context(), &req)
		reply(w, rep, err)
	}))
	mux.HandleFunc("POST /source", timed("Source", func(w http.ResponseWriter, r *http.Request) {
		var req api.SourceRequest
		if !decode(w, r, &req) {
			return
		}
		reply(w, h.eng.Source(r.Context(), &req), nil)
	}))
	mux.HandleFunc("POST /check", timed("Check", h.check))
	mux.HandleFunc("POST /merge-alter-tables", timed("MergeAlterTables", h.mergeAlterTables))
	mux.HandleFunc("POST /exec", timed("Exec", h.exec))
	mux.HandleFunc("POST /query", timed("Query", h.query))
	mux.HandleFunc("GET /engines", func(w http.ResponseWriter, r *http.Request) { reply(w, api.Engines(), nil) })
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			mux.ServeHTTP(w, r)
			return
		}
		if token != "" && subtle.ConstantTimeCompare([]byte(bearerToken(r)), []byte(token)) != 1 {
			start := time.Now()
			writeError(w, http.StatusUnauthorized,
				"无效或缺失的引擎访问令牌(需 Header authorization: Bearer <token>)")
			observeRequest(rpcMethod(r.URL.Path), time.Since(start), http.StatusUnauthorized, true)
			return
		}
		available := slots
		if r.URL.Path == "/osc" {
			available = controlSlots
		}
		select {
		case available <- struct{}{}:
			defer func() { <-available }()
		default:
			writeError(w, http.StatusTooManyRequests, "资源繁忙：请求及响应槽位已满")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// handler 业务方法的薄壳:解码请求 → 调用实现 → 写回响应。
type handler struct{ eng *Engine }

func (h *handler) check(w http.ResponseWriter, r *http.Request) {
	var req api.CheckRequest
	if !decode(w, r, &req) {
		return
	}
	rep, err := h.eng.Check(r.Context(), &req)
	reply(w, rep, err)
}

func (h *handler) mergeAlterTables(w http.ResponseWriter, r *http.Request) {
	var req api.MergeAlterTablesRequest
	if !decode(w, r, &req) {
		return
	}
	rep, err := h.eng.MergeAlterTables(r.Context(), &req)
	reply(w, rep, err)
}

func (h *handler) exec(w http.ResponseWriter, r *http.Request) {
	var req api.ExecRequest
	if !decode(w, r, &req) {
		return
	}
	ctx := r.Context()
	if normalizeKind(req.Source.GetKind()) == "postgres" {
		var cancel context.CancelFunc
		limit := time.Now().Add(postgresDispatchTimeout)
		if req.DispatchDeadlineMS != 0 && req.DispatchDeadlineMS < limit.UnixMilli() {
			limit = time.UnixMilli(req.DispatchDeadlineMS)
		}
		if !limit.After(time.Now()) && req.Order != nil {
			reply(w, postgresNotStarted(req.Order.Sql, "平台执行时间预算不足，未派发"), nil)
			return
		}
		ctx, cancel = context.WithDeadline(ctx, limit)
		defer cancel()
	}
	rep, err := h.eng.Exec(ctx, &req)
	reply(w, rep, err)
}

func (h *handler) query(w http.ResponseWriter, r *http.Request) {
	var req api.QueryRequest
	if !decode(w, r, &req) {
		return
	}
	rep, err := h.eng.Query(r.Context(), &req)
	reply(w, rep, err)
}

// decode 请求体解码:64MB 上限 + JSON。失败即 400,不再进入业务逻辑。
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxMsgSize)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "请求体必须且只能包含一个 JSON 对象")
		return false
	}
	return true
}

// reply 业务响应:实现层返回 error 属内部失败(500);业务失败(审核不通过、
// 执行出错)由实现层以 rep.Ok=false / rep.Error 表达,照常 200 返回。
func reply(w http.ResponseWriter, rep any, err error) {
	if sw, ok := w.(*statusWriter); ok {
		sw.failed = err != nil || businessFailed(rep)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "引擎内部处理失败")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(rep); err != nil {
		if sw, ok := w.(*statusWriter); ok {
			sw.failed = true
		}
	}
}

func businessFailed(rep any) bool {
	var records []*api.Record
	switch v := rep.(type) {
	case *api.OSCReply:
		return v == nil || !v.Ok || v.Error != ""
	case *api.ReadReply:
		return v == nil || !v.Ok || v.Error != ""
	case *api.SourceReply:
		return v == nil || !v.Ok || v.Error != ""
	case *api.CheckReply:
		if v == nil || !v.Ok || v.Error != "" {
			return true
		}
		records = v.Records
	case *api.QueryReply:
		if v == nil || !v.Ok || v.Error != "" {
			return true
		}
		records = v.Records
	case *api.ExecReply:
		if v == nil || !v.Ok || v.Error != "" {
			return true
		}
		records = v.Records
	case *api.MergeAlterTablesReply:
		return v == nil || !v.Ok || v.Error != ""
	}
	for _, record := range records {
		if record != nil && record.Level == 1 {
			return true
		}
	}
	return false
}

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// timed 计时埋点:统计业务处理本身的耗时(认证通过之后,与原拦截器一致)。
type statusWriter struct {
	http.ResponseWriter
	code   int
	failed bool
}

func (s *statusWriter) WriteHeader(c int) {
	s.code = c
	s.ResponseWriter.WriteHeader(c)
}

func timed(method string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		defer func() {
			if recover() != nil {
				sw.failed = true
				writeError(sw, http.StatusInternalServerError, "引擎内部处理失败")
			}
			observeRequest(method, time.Since(start), sw.code, sw.failed)
		}()
		next(sw, r)
	}
}

func observeRequest(method string, duration time.Duration, status int, failed bool) {
	ok := status < http.StatusBadRequest && !failed
	emetrics.ObserveRPC(method, duration, ok)
	// Only bounded metadata is logged; SQL, credentials and database errors stay out.
	if ok {
		slog.Info("engine request completed", "method", method, "status", status, "result", "ok", "duration_ms", duration.Milliseconds())
	} else {
		slog.Warn("engine request failed", "method", method, "status", status, "result", "error", "duration_ms", duration.Milliseconds())
	}
}

func rpcMethod(path string) string {
	switch path {
	case "/check":
		return "Check"
	case "/query":
		return "Query"
	case "/exec":
		return "Exec"
	case "/merge-alter-tables":
		return "MergeAlterTables"
	default:
		return "Other"
	}
}

// bearerToken 从请求 Header 提取 Bearer 令牌;缺失或方案不符返回空。
func bearerToken(r *http.Request) string {
	v := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(v) > len(bearerPrefix) && strings.EqualFold(v[:len(bearerPrefix)], bearerPrefix) {
		return strings.TrimSpace(v[len(bearerPrefix):])
	}
	return ""
}
