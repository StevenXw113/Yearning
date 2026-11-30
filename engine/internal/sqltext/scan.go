// Package sqltext extracts statement boundaries and policy facts. Syntax is
// validated by the target database, never by this lexer.
package sqltext

import (
	"fmt"
	"strings"
	"unicode"
)

type Dialect string

const (
	MySQL    Dialect = "mysql"
	Postgres Dialect = "postgres"
)

type Options struct {
	Dialect            Dialect
	NoBackslashEscapes bool
	ANSIQuotes         bool
	EscapeStrings      bool
}

type Token struct {
	Text              string
	Start, End, Depth int
	Quoted, Literal   bool
	FoldName          bool
}

func (t Token) Is(s string) bool { return !t.Quoted && !t.Literal && strings.EqualFold(t.Text, s) }

func Scan(text string, o Options) ([]Token, error) {
	var out []Token
	depth := 0
	for i := 0; i < len(text); {
		start := i
		c := text[i]
		if o.Dialect == Postgres && (c == 'U' || c == 'u') && i+2 < len(text) && text[i+1] == '&' && (text[i+2] == '"' || text[i+2] == '\'') {
			return nil, fmt.Errorf("审核暂不支持 Unicode 转义引号，请使用普通字符串或标识符")
		}
		if c <= ' ' {
			i++
			continue
		}
		if c == '-' && i+1 < len(text) && text[i+1] == '-' && (o.Dialect == Postgres || i+2 == len(text) || text[i+2] <= ' ') || c == '#' && o.Dialect != Postgres {
			for i < len(text) && text[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(text) && text[i+1] == '*' {
			if o.Dialect != Postgres && i+2 < len(text) && (text[i+2] == '!' || text[i+2] == 'M') {
				return nil, fmt.Errorf("不支持可执行注释，请展开后提交")
			}
			i += 2
			nesting := 1
			for i < len(text) && nesting > 0 {
				if i+1 < len(text) && text[i:i+2] == "*/" {
					nesting--
					i += 2
				} else if o.Dialect == Postgres && i+1 < len(text) && text[i:i+2] == "/*" {
					nesting++
					i += 2
				} else {
					i++
				}
			}
			if nesting != 0 {
				return nil, fmt.Errorf("未闭合的块注释")
			}
			continue
		}
		if c == '$' && o.Dialect == Postgres {
			j := i + 1
			for j < len(text) && (text[j] == '_' || text[j] >= 'a' && text[j] <= 'z' || text[j] >= 'A' && text[j] <= 'Z' || j > i+1 && text[j] >= '0' && text[j] <= '9') {
				j++
			}
			if j < len(text) && text[j] == '$' {
				tag := text[i : j+1]
				end := strings.Index(text[j+1:], tag)
				if end < 0 {
					return nil, fmt.Errorf("未闭合的 dollar quote")
				}
				i = j + 1 + end + len(tag)
				out = append(out, Token{Text: text[start:i], Start: start, End: i, Depth: depth, Literal: true})
				continue
			}
		}
		if c == '\'' || c == '"' || c == '`' {
			i++
			closed := false
			literal := c == '\'' || c == '"' && o.Dialect != Postgres && !o.ANSIQuotes
			escape := literal && (o.Dialect != Postgres && !o.NoBackslashEscapes || o.Dialect == Postgres && (o.EscapeStrings || start > 0 && (text[start-1] == 'e' || text[start-1] == 'E') && (start < 2 || !word(text[start-2]))))
			for i < len(text) {
				if escape && text[i] == '\\' {
					i += 2
					continue
				}
				if text[i] == c {
					i++
					if i < len(text) && text[i] == c {
						i++
						continue
					}
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, fmt.Errorf("未闭合的引号")
			}
			out = append(out, Token{Text: text[start:i], Start: start, End: i, Depth: depth, Quoted: !literal, Literal: literal})
			continue
		}
		if c == ')' {
			depth--
			if depth < 0 {
				return nil, fmt.Errorf("括号不匹配")
			}
		}
		if word(c) {
			for i < len(text) && word(text[i]) {
				i++
			}
		} else {
			i++
		}
		out = append(out, Token{Text: text[start:i], Start: start, End: i, Depth: depth, FoldName: o.Dialect == Postgres})
		if c == '(' {
			depth++
		}
	}
	if depth != 0 {
		return nil, fmt.Errorf("括号不匹配")
	}
	return out, nil
}

func word(c byte) bool {
	return c >= 128 || c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func Split(text string, o Options) ([]string, error) {
	t, err := Scan(text, o)
	if err != nil {
		return nil, err
	}
	var out []string
	start := 0
	nonempty := false
	for _, tok := range t {
		if tok.Is(";") && tok.Depth == 0 {
			if nonempty {
				out = append(out, strings.TrimSpace(text[start:tok.Start]))
			}
			start = tok.End
			nonempty = false
		} else {
			nonempty = true
		}
	}
	if nonempty {
		out = append(out, strings.TrimSpace(text[start:]))
	}
	return out, nil
}

func SplitMySQL(text string) ([]string, error) { return Split(text, Options{Dialect: MySQL}) }

// CheckLexical checks only quoting, comments and delimiters, never SQL grammar.
func CheckLexical(text string) error { _, err := Scan(text, Options{Dialect: MySQL}); return err }

func Name(t Token) string {
	if t.Quoted && len(t.Text) >= 2 {
		q := t.Text[:1]
		return strings.ReplaceAll(t.Text[1:len(t.Text)-1], q+q, q)
	}
	if t.FoldName {
		return strings.ToLower(t.Text)
	}
	return t.Text
}

func Identifier(t Token) bool {
	if t.Literal || t.Text == "" {
		return false
	}
	if t.Quoted {
		return true
	}
	return t.Text[0] == '_' || unicode.IsLetter([]rune(t.Text)[0])
}

// Command skips CTE bodies, whose tokens have a greater depth.
func Command(t []Token) string {
	if len(t) == 0 {
		return ""
	}
	if !t[0].Is("WITH") {
		return strings.ToUpper(t[0].Text)
	}
	for _, v := range t {
		if v.Depth == 0 && !v.Quoted && !v.Literal {
			if v.Is("WITH") || v.Is("RECURSIVE") {
				continue
			}
			if v.Is("SELECT") || v.Is("UPDATE") || v.Is("DELETE") || v.Is("INSERT") || v.Is("REPLACE") || v.Is("MERGE") {
				return strings.ToUpper(v.Text)
			}
		}
	}
	if len(t) > 0 {
		return strings.ToUpper(t[0].Text)
	}
	return ""
}

func Find(t []Token, word string, depth int) int {
	for i, v := range t {
		if v.Depth == depth && v.Is(word) {
			return i
		}
	}
	return -1
}

func Has(t []Token, words ...string) bool {
	for i := range t {
		if Match(t, i, words...) {
			return true
		}
	}
	return false
}

func Match(t []Token, i int, words ...string) bool {
	if i+len(words) > len(t) {
		return false
	}
	for j, w := range words {
		if !t[i+j].Is(w) {
			return false
		}
	}
	return true
}

func Groups(t []Token, depth int) [][]Token {
	var out [][]Token
	start := 0
	for i, v := range t {
		if v.Depth == depth && v.Is(",") {
			out = append(out, t[start:i])
			start = i + 1
		}
	}
	if start < len(t) {
		out = append(out, t[start:])
	}
	return out
}
