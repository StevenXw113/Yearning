// Package assistantprovider owns guarded model transport and shared AI budgeting.
package assistantprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"time"

	"Yearning-go/src/lib/assistantcrypto"
	"Yearning-go/src/model"
)

type Error struct {
	Code int
	Text string
}

func (e *Error) Error() string { return e.Text }
func ErrorCode(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return 6004
}
func failure(code int, text string) error { return &Error{Code: code, Text: text} }

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type Result struct{ Content string }

// ValidateEndpoint checks configuration; every actual dial resolves and checks
// the addresses again, then dials that checked IP instead of resolving twice.
func ValidateEndpoint(raw, profile string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(raw) > 1000 {
		return failure(6003, "Provider 地址不合法")
	}
	if profile == "default" && u.Scheme != "https" {
		return failure(6003, "default 轨道必须使用公网 HTTPS")
	}
	if profile == "san" && u.Scheme != "https" && u.Scheme != "http" {
		return failure(6003, "san 轨道仅支持 HTTP 或 HTTPS")
	}
	if profile != "default" && profile != "san" {
		return failure(6003, "必须明确指定 default 或 san 轨道")
	}
	if a, err := netip.ParseAddr(u.Hostname()); err == nil && !allowedAddress(a, profile) {
		return failure(6003, "Provider 地址与隐私轨道不匹配")
	}
	return nil
}

func allowedAddress(a netip.Addr, profile string) bool {
	a = a.Unmap()
	if a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() {
		return false
	}
	if profile == "san" {
		return a.IsPrivate() || a.IsLoopback()
	}
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() {
		return false
	}
	// IsGlobalUnicast also includes shared, documentation and reserved ranges.
	for _, raw := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001::/32", "2001:db8::/32", "2002::/16"} {
		if netip.MustParsePrefix(raw).Contains(a) {
			return false
		}
	}
	return a.Is4() || netip.MustParsePrefix("2000::/3").Contains(a)
}

func guardedClient(p model.AssistantProvider) *http.Client {
	u, _ := url.Parse(p.BaseURL)
	t := &http.Transport{TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 60 * time.Second, MaxResponseHeaderBytes: 64 << 10, DisableKeepAlives: true, ForceAttemptHTTP2: true}
	t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || !strings.EqualFold(host, u.Hostname()) {
			return nil, failure(6003, "Provider 连接目标不匹配")
		}
		addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil || len(addrs) == 0 {
			return nil, failure(6003, "Provider 地址无法安全解析")
		}
		for _, a := range addrs {
			if !allowedAddress(a, p.Profile) {
				return nil, failure(6003, "Provider 解析地址被安全策略拒绝")
			}
		}
		dialer := net.Dialer{Timeout: 10 * time.Second}
		for _, a := range addrs {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(a.String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, failure(6004, "Provider 连接失败")
	}
	return &http.Client{Transport: t, Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type providerRequest struct {
	Model           string    `json:"model"`
	Messages        []Message `json:"messages"`
	MaxTokens       int       `json:"max_tokens"`
	Temperature     float64   `json:"temperature"`
	ReasoningEffort string    `json:"reasoning_effort,omitempty"`
}

type tokenUsage struct {
	PromptTokens             int64 `json:"prompt_tokens"`
	CompletionTokens         int64 `json:"completion_tokens"`
	PromptCacheHitTokens     int64 `json:"prompt_cache_hit_tokens"`
	PromptCacheMissTokens    int64 `json:"prompt_cache_miss_tokens"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	PromptTokensDetails      struct {
		CachedTokens     int64 `json:"cached_tokens"`
		CacheWriteTokens int64 `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
}

// Generate rebuilds the request for EACH target endpoint. The builder's privacy
// failure is terminal; it must never be bypassed by trying another Provider.
func Generate(ctx context.Context, build func(profile string) ([]Message, error)) (Result, error) {
	return generate(ctx, build, false)
}

// GenerateBrief caps reasoning for closed-code static advice; saved provider
// settings and token reservations still apply to every request.
func GenerateBrief(ctx context.Context, build func(profile string) ([]Message, error)) (Result, error) {
	return generate(ctx, build, true)
}

func requestReasoning(configured string, brief bool) string {
	if brief && (configured == "medium" || configured == "high" || configured == "xhigh") {
		return "low"
	}
	return configured
}

func generate(ctx context.Context, build func(profile string) ([]Message, error), brief bool) (Result, error) {
	var providers []model.AssistantProvider
	if err := model.DB().WithContext(ctx).Where("enabled = ?", true).Find(&providers).Error; err != nil {
		return Result{}, failure(6004, "无法读取 AI Provider 配置")
	}
	sort.Slice(providers, func(i, j int) bool {
		if providers[i].SelectionPriority == providers[j].SelectionPriority {
			return providers[i].ID < providers[j].ID
		}
		return providers[i].SelectionPriority < providers[j].SelectionPriority
	})
	if len(providers) == 0 {
		return Result{}, failure(6004, "请管理员配置并启用数据库 AI Provider")
	}
	if len(providers) > 3 {
		providers = providers[:3]
	}
	for _, p := range providers {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if err := ValidateEndpoint(p.BaseURL, p.Profile); err != nil {
			return Result{}, err
		}
		if p.MaxTokens < 1 || p.MaxTokens > 32768 || p.Temperature < 0 || p.Temperature > 2 {
			return Result{}, failure(6003, "Provider 生成参数无效")
		}
		messages, err := build(p.Profile)
		if err != nil {
			return Result{}, err
		}
		if len(messages) == 0 || len(messages) > 100 {
			return Result{}, failure(6006, "AI 请求超出上下文预算")
		}
		for _, m := range messages {
			if m.Role != "system" && m.Role != "user" && m.Role != "assistant" {
				return Result{}, failure(6003, "AI 消息角色无效")
			}
		}
		payload, err := json.Marshal(providerRequest{Model: p.Model, Messages: messages, MaxTokens: p.MaxTokens, Temperature: p.Temperature, ReasoningEffort: requestReasoning(p.ReasoningEffort, brief)})
		if err != nil || len(payload) > 256<<10 {
			return Result{}, failure(6006, "AI 请求超出上下文预算")
		}
		key := ""
		if len(p.KeyCipher) > 0 {
			plain, err := assistantcrypto.Open("provider-key:"+p.ID, p.KeyCipher)
			if err != nil {
				return Result{}, failure(6003, "Provider 凭据无法解密")
			}
			key = string(plain)
		}
		reservation, err := reserve(ctx, p, int64(len(payload))+64, time.Now())
		if err != nil {
			return Result{}, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.BaseURL, "/")+"/chat/completions", bytes.NewReader(payload))
		if err != nil {
			return Result{}, failure(6003, "Provider 请求地址无效")
		}
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		client := guardedClient(p)
		resp, err := client.Do(req)
		client.CloseIdleConnections()
		if err != nil {
			// A timeout or cancelled response does not prove the provider did not
			// charge: keep the reservation as pending rather than refund it.
			markPending(reservation.ID)
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
			var pe *Error
			if errors.As(err, &pe) && pe.Code == 6003 {
				return Result{}, pe
			}
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || readErr != nil || len(body) > 1<<20 {
			markPending(reservation.ID)
			if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 || readErr != nil {
				continue
			}
			return Result{}, failure(6004, "AI Provider 拒绝请求，请检查配置")
		}
		var out struct {
			Choices []struct {
				Message      Message `json:"message"`
				FinishReason string  `json:"finish_reason"`
			} `json:"choices"`
			Usage *tokenUsage `json:"usage"`
		}
		if json.Unmarshal(body, &out) != nil {
			markPending(reservation.ID)
			return Result{}, failure(6004, "AI Provider 响应格式不合法")
		}
		if err := settle(reservation, out.Usage); err != nil {
			return Result{}, err
		}
		if len(out.Choices) == 1 && strings.TrimSpace(out.Choices[0].Message.Content) == "" && out.Choices[0].FinishReason == "length" {
			return Result{}, failure(6004, "AI 模型已耗尽输出 Token 上限，请降低推理强度或提高 max_tokens 后重试")
		}
		if len(out.Choices) != 1 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
			return Result{}, failure(6004, "AI Provider 未返回有效内容")
		}
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{Content: out.Choices[0].Message.Content}, nil
	}
	return Result{}, failure(6004, "AI Provider 暂时不可用，请稍后重试")
}
