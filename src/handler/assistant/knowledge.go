package assistant

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/vars"
)

type citation struct {
	Title   string `json:"title"`
	Path    string `json:"path"`
	Version string `json:"version"`
}
type turnResult struct {
	Answer     string     `json:"answer"`
	NeedsInput []string   `json:"needs_input,omitempty"`
	Citations  []citation `json:"citations,omitempty"`
	Warnings   []string   `json:"warnings,omitempty"`
	DraftID    string     `json:"draft_id,omitempty"`
	Operation  string     `json:"operation,omitempty"`
}

type helpArticle struct {
	title, path, body string
	words             []string
	// Each group requires all its terms, allowing questions such as 用户怎么添加.
	patterns [][]string
	admin    bool
	codes    []string
}

func platformHelp(user, message string) (turnResult, error) {
	if !inSQLScope(message) {
		return turnResult{}, fail(6001)
	}
	lower := normalizeHelpText(message)
	best, bestScore := -1, 0
	for i, a := range platformArticles {
		score := helpMatchScore(lower, a)
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		if strings.Contains(lower, "yearning") || strings.Contains(lower, "平台") {
			return turnResult{
				Answer:    "当前版本知识库尚未覆盖这项平台操作。请补充页面名称、操作步骤及脱敏后的完整报错；不要提供密码、API Key 或业务数据。可先从工作台确认功能入口。",
				Citations: []citation{{Title: "平台工作台", Path: "/home/workplace", Version: vars.Version}},
			}, nil
		}
		return turnResult{}, fail(6001)
	}
	a := platformArticles[best]
	if a.admin && !permission.IsSuperUser(user) {
		return turnResult{Answer: "该操作需要平台管理员处理。请联系管理员，并说明需要完成的平台配置；当前账号不会显示后台配置指南和入口。"}, nil
	}
	result := turnResult{Answer: a.body}
	if a.path != "" {
		result.Citations = []citation{{Title: a.title, Path: a.path, Version: vars.Version}}
	}
	return result, nil
}

func normalizeHelpText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return unicode.ToLower(r)
	}, s)
}

func helpMatchScore(message string, a helpArticle) int {
	for _, code := range a.codes {
		if containsHelpTerm(message, code) {
			return 1000 // An explicit error code takes precedence over generic topics.
		}
	}
	score := 0
	for _, word := range a.words {
		word = normalizeHelpText(word)
		if containsHelpTerm(message, word) {
			score = max(score, utf8.RuneCountInString(word))
		}
	}
	for _, pattern := range a.patterns {
		length, matched := 0, true
		for _, term := range pattern {
			term = normalizeHelpText(term)
			if !containsHelpTerm(message, term) {
				matched = false
				break
			}
			length += utf8.RuneCountInString(term)
		}
		if matched {
			score = max(score, length)
		}
	}
	return score
}

func containsHelpTerm(message, term string) bool {
	if term == "" {
		return false
	}
	// Chinese labels often include optional spaces around SQL and error codes.
	for _, r := range term {
		if r > 127 {
			message = strings.ReplaceAll(message, " ", "")
			term = strings.ReplaceAll(term, " ", "")
			break
		}
	}
	wordByte := func(c byte) bool {
		return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_'
	}
	for offset := 0; offset < len(message); {
		i := strings.Index(message[offset:], term)
		if i < 0 {
			return false
		}
		i += offset
		end := i + len(term)
		if (!wordByte(term[0]) || i == 0 || !wordByte(message[i-1])) &&
			(!wordByte(term[len(term)-1]) || end == len(message) || !wordByte(message[end])) {
			return true
		}
		offset = end
	}
	return false
}
