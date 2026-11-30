package archguard

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func normalizeEOL(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

func TestSQLPolicyManifest(t *testing.T) {
	root := moduleRoot(t)
	src, err := os.ReadFile(filepath.Join(root, "internal/server/rules.go"))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(root, "RULES.md"))
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?:add|number|list|naming|commentRequired)\("([A-Z][A-Z0-9_]+)"`).FindAllStringSubmatch(string(src), -1) {
		used[m[1]] = true
	}
	listed := map[string]bool{}
	for _, m := range regexp.MustCompile("(?m)^\\| `([A-Z][A-Z0-9_]+)` ").FindAllStringSubmatch(string(manifest), -1) {
		listed[m[1]] = true
	}
	if missing := missingFrom(listed, used); len(missing) > 0 {
		t.Errorf("undocumented SQL policies: %v", missing)
	}
	if stale := missingFrom(used, listed); len(stale) > 0 {
		t.Errorf("stale SQL policies: %v", stale)
	}
	if len(used) != 28 {
		t.Errorf("expected 28 SQL policies, got %d", len(used))
	}
}

func missingFrom(have, want map[string]bool) []string {
	var out []string
	for n := range want {
		if !have[n] {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}
