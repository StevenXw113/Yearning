package service

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/cookieY/yee"
	"github.com/cookieY/yee/middleware"
)

// corsMiddleware 保留未配置时的兼容策略。显式配置的列表不得退回通配模式。
func corsMiddleware(raw string) (yee.HandlerFunc, error) {
	if raw == "" || strings.TrimSpace(raw) == "*" {
		return middleware.Cors(), nil
	}
	var origins []string
	for i, item := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(item)
		if origin == "" {
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
			u.User != nil || strings.ContainsAny(origin, "*?#") || (u.Path != "" && u.Path != "/") {
			return nil, fmt.Errorf("CorsOrigins 第 %d 项应为 HTTP(S) 来源（协议、主机和可选端口）", i+1)
		}
		origins = append(origins, strings.TrimSuffix(origin, "/"))
	}
	if len(origins) == 0 {
		return nil, fmt.Errorf("CorsOrigins 列表中没有有效来源")
	}
	return middleware.CorsWithConfig(middleware.CORSConfig{Origins: origins}), nil
}
