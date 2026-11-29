// Package rediscommand validates the supported Redis command subset without I/O.
// Unsupported commands, subcommands and options are refused before execution.
// The supported subset covers basic strings, hashes, lists, sets, sorted sets,
// bitmaps, HyperLogLog, bounded stream reads and explicit read-only subcommands.
// Scripts, transactions, blocking commands, cross-DB writes, RESTORE and complex
// writes with unknown key positions are intentionally unsupported.
package rediscommand

import (
	"encoding/hex"
	"errors"
	"strings"
)

const (
	KindQuery = -1
	KindDDL   = 0
	KindDML   = 1
)

func Split(line string) ([]string, error) {
	var (
		args  []string
		cur   strings.Builder
		quote byte // 0 = 不在引号内
		has   bool // 当前参数是否已开始（用于区分空参数 "" 与无参数）
	)
	flush := func() {
		if has {
			args = append(args, cur.String())
			cur.Reset()
			has = false
		}
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote == 0 && (c == ' ' || c == '\t' || c == '\r' || c == '\n'):
			flush()
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
			has = true
		case quote != 0 && c == quote:
			quote = 0
		case quote == '"' && c == '\\' && i+1 < len(line):
			i++
			switch line[i] {
			case 'n':
				cur.WriteByte('\n')
			case 'r':
				cur.WriteByte('\r')
			case 't':
				cur.WriteByte('\t')
			case 'b':
				cur.WriteByte('\b')
			case 'a':
				cur.WriteByte('\a')
			case 'x':
				if i+2 >= len(line) {
					return nil, errors.New("invalid Redis hexadecimal escape: expected two hex digits")
				}
				v, err := hex.DecodeString(line[i+1 : i+3])
				if err != nil {
					return nil, errors.New("invalid Redis hexadecimal escape: expected two hex digits")
				}
				cur.WriteByte(v[0])
				i += 2
			default:
				cur.WriteByte(line[i])
			}
		case quote == '\'' && c == '\\' && i+1 < len(line) && (line[i+1] == '\'' || line[i+1] == '\\'):
			i++
			cur.WriteByte(line[i])
		default:
			cur.WriteByte(c)
			has = true
		}
	}
	if quote != 0 {
		return nil, errors.New("命令里的引号没有闭合")
	}
	flush()
	return args, nil
}

func CommandName(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return strings.ToUpper(args[0])
}

// Classify classifies a command name only. Subcommand families need ParseArgs;
// a bare family name never grants query access.
func Classify(name string) int {
	name = strings.ToUpper(strings.TrimSpace(name))
	if s, ok := commands[name]; ok {
		return s.kind
	}
	return KindDDL
}

func Validate(line string) (int, []string, error) {
	args, err := Split(line)
	if err != nil {
		return KindDDL, nil, err
	}
	c, err := ParseArgs(args)
	if err != nil {
		return Classify(CommandName(args)), args, err
	}
	return c.Kind, c.Args, nil
}

func Parse(line string) (*Command, error) {
	args, err := Split(line)
	if err != nil {
		return nil, err
	}
	return ParseArgs(args)
}

// IsReadCommand validates complete arguments, including subcommands and options.
func IsReadCommand(args ...string) bool {
	c, err := ParseArgs(args)
	return err == nil && c.Kind == KindQuery
}

// ReadCommandNames lists simple read command names; families require arguments.
func ReadCommandNames() []string {
	var out []string
	for n, s := range commands {
		if s.kind == KindQuery {
			out = append(out, n)
		}
	}
	return out
}

func WriteCommandNames() []string {
	var out []string
	for n, s := range commands {
		if s.kind == KindDML {
			out = append(out, n)
		}
	}
	return out
}

// KnownCommand reports names with supported forms, not authorization of a form.
func KnownCommand(name string) bool {
	name = strings.ToUpper(name)
	if _, ok := commands[name]; ok {
		return true
	}
	switch name {
	case "MEMORY", "OBJECT", "SLOWLOG", "LATENCY", "XINFO":
		return true
	}
	return false
}
