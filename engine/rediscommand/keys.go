package rediscommand

import "strings"

// AffectedKeys returns only confirmed write targets of a validated command.
// Call Validate or Parse first: nil does not imply an invalid command is safe.
func AffectedKeys(args []string) []string {
	c, err := ParseArgs(args)
	if err != nil {
		return nil
	}
	return c.AffectedKeys
}

func dedup(in []string) []string {
	seen := make(map[string]bool, len(in))
	var out []string
	for _, k := range in {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// Quote 把命令参数按 redis-cli 的规则加引号。
//
// 它与 Split 是互逆的：Rollback 生成的回滚命令必须能被 Split 原样解析回来，
// 否则键名里有空格/引号时回滚就会打偏。只在必要时加引号，保持可读。
func Quote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\r\n\"'\\") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteByte(s[i])
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(s[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}

// QuoteAll 批量加引号并用空格连接
func QuoteAll(items []string) string {
	parts := make([]string, 0, len(items))
	for _, s := range items {
		parts = append(parts, Quote(s))
	}
	return strings.Join(parts, " ")
}

// CommandText 把参数拼回一行命令（用于把命令写进工单明细）
func CommandText(args []string) string {
	return QuoteAll(args)
}
