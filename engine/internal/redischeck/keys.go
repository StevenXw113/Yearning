package redischeck

import (
	"engine/rediscommand"
	"strings"
)

func commandKeys(args []string) (src, dst []string, ok bool) {
	c, err := rediscommand.ParseArgs(args)
	if err != nil {
		return nil, nil, false
	}
	return c.SourceKeys, c.DestinationKeys, true
}

// allKeys 源键 + 目标键（去重）：键规范类规则用
func allKeys(src, dst []string) []string {
	seen := make(map[string]struct{}, len(src)+len(dst))
	out := make([]string, 0, len(src)+len(dst))
	for _, group := range [][]string{src, dst} {
		for _, k := range group {
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
			out = append(out, k)
		}
	}
	return out
}

// splitPatterns 拆分配置里的多个匹配规则：逗号、分号、空白都算分隔符
func splitPatterns(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// globMatch 简化的通配匹配：* 任意串、? 单字符，其余按字面量（大小写敏感）。
func globMatch(pattern, s string) bool {
	var (
		pi, si int
		star   = -1
		match  int
	)
	for si < len(s) {
		switch {
		case pi < len(pattern) && (pattern[pi] == '?' || pattern[pi] == s[si]):
			pi++
			si++
		case pi < len(pattern) && pattern[pi] == '*':
			star = pi
			match = si
			pi++
		case star >= 0:
			pi = star + 1
			match++
			si = match
		default:
			return false
		}
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}

// matchAny 是否命中任意一条匹配规则
func matchAny(patterns []string, key string) bool {
	for _, p := range patterns {
		if globMatch(p, key) {
			return true
		}
	}
	return false
}
