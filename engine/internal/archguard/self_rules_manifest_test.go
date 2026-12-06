package archguard

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"engine/api"
	"engine/internal/customrules"
	"engine/internal/dorischeck"
	"engine/internal/mongocheck"
	"engine/internal/redischeck"
)

// selfRulesManifestName 是自研规则的清单文件（engine/SELF_RULES.md），
// SQL 策略另见 RULES.md。
const selfRulesManifestName = "SELF_RULES.md"

// selfRuleGroups 是清单里小节的固定顺序。
var selfRuleGroups = []string{
	"SQL 侧 · internal/customrules",
	"MongoDB 侧 · internal/mongocheck",
	"Redis 侧 · internal/redischeck",
	"Doris 侧 · internal/dorischeck",
	"执行期限制 · 非静态审核",
}

// mongoExecOnly 是 Mongo 侧「不参与静态审核、但同样是规则集里一项」的开关：
// 引擎只透传配置，判定发生在主程序（执行期限制，静态审核拿不到命中数）。
var mongoExecOnly = map[string]string{
	"MongoMaxAffectRows": "单次 update / delete 允许命中的文档数上限（0 = 不限），由主程序抓取前镜像时判定",
}

// selfRuleRe 匹配清单里 "- `NAME` — 开关：" 形式的条目。
var selfRuleRe = regexp.MustCompile("(?m)^- `([^`]+)` — 开关：")

// selfRule 一条自研规则在清单里的登记项。
type selfRule struct {
	Group    string   // 小节标题
	Name     string   // 规则名
	Switches []string // 对应 api.AuditRole 里的开关字段名
	Desc     string   // 说明
}

// TestSelfRulesManifest 核对 engine/SELF_RULES.md 与代码里真实存在的自研规则是否一致。
//
// 目的是让「自研规则」也有清单可查：新增/删除/改名一条规则而不更新清单，测试会失败。
// 数据直接来自各规则注册表，所以注册的规则一定出现在对应分组中。
//
// 更新：UPDATE_SELF_RULES_MANIFEST=1 go test ./internal/archguard -run TestSelfRule
func TestSelfRulesManifest(t *testing.T) {
	rules := scanSelfRules(t)
	want := renderSelfRulesManifest(rules)
	path := filepath.Join(moduleRoot(t), selfRulesManifestName)

	got, err := os.ReadFile(path)
	// 换行按检出策略可能不同（Windows 上 CRLF），只比内容
	if err != nil || normalizeEOL(string(got)) != want {
		if os.Getenv("UPDATE_SELF_RULES_MANIFEST") == "1" {
			if werr := os.WriteFile(path, []byte(want), 0o644); werr != nil {
				t.Fatalf("写入 %s 失败: %v", selfRulesManifestName, werr)
			}
			t.Logf("已更新 %s：%d 条自研规则", selfRulesManifestName, len(rules))
			return
		}
		if err != nil {
			t.Fatalf("读取 %s 失败: %v（首次生成请跑 UPDATE_SELF_RULES_MANIFEST=1 go test ./internal/archguard -run TestSelfRule）", selfRulesManifestName, err)
		}
		onDisk := parseSelfRulesManifest(string(got))
		current := map[string]bool{}
		for _, r := range rules {
			current[r.Name] = true
		}
		added := missingFrom(onDisk, current)
		removed := missingFrom(current, onDisk)
		if len(added) > 0 {
			t.Errorf("代码里有但清单未登记的自研规则（新增规则后请更新清单）: %v", added)
		}
		if len(removed) > 0 {
			t.Errorf("清单里有但代码中已不存在的自研规则（删除/改名后请更新清单）: %v", removed)
		}
		if len(added) == 0 && len(removed) == 0 {
			t.Errorf("%s 内容与预期不同（可能是开关或说明变化），请审阅 diff", selfRulesManifestName)
		}
	}
}

// TestSelfRuleSwitchesExistInAuditRole 核对每条自研规则的开关都真实存在于 api.AuditRole。
//
// 这条护栏挡的是一类静默失效：规则写好了、代码也跑了，但开关名与 proto 字段名不一致——
// 规则页里配不出来，rule_levels 里的级别也取不到（引擎按字段名查 map），
// 结果规则要么永远不生效、要么永远按默认 error 拦截，两种都很难从页面上看出来。
func TestSelfRuleSwitchesExistInAuditRole(t *testing.T) {
	fields := auditRoleFields(t)
	for _, r := range scanSelfRules(t) {
		if len(r.Switches) == 0 {
			t.Errorf("自研规则 %q 没有登记任何开关", r.Name)
			continue
		}
		for _, sw := range r.Switches {
			if !hasField(fields, sw) {
				t.Errorf("自研规则 %q 的开关 %q 不在 api.AuditRole 里：规则页配不出来，rule_levels 的级别也无处安放", r.Name, sw)
			}
		}
	}
}

// TestMongoSwitchesAreImplemented 反向核对：AuditRole 里每个 Mongo* 开关都必须有实现。
//
// 加了开关却忘了写规则（或写了规则却登记错名字），页面会多出一个勾了也不起作用的开关，
// 这里让它变成测试失败。
func TestMongoSwitchesAreImplemented(t *testing.T) {
	covered := map[string]bool{}
	for _, r := range mongocheck.All() {
		covered[normSwitch(r.Name())] = true
	}
	for name := range mongoExecOnly {
		covered[normSwitch(name)] = true
	}
	found := 0
	for _, name := range auditRoleFields(t) {
		if !strings.HasPrefix(strings.ToLower(name), "mongo") {
			continue
		}
		found++
		if !covered[normSwitch(name)] {
			t.Errorf("api.AuditRole 有 %q，但引擎侧没有实现：请写一条 mongocheck 规则（静态审核）或登记进 mongoExecOnly（执行期限制）", name)
		}
	}
	if found == 0 {
		t.Error("未在 AuditRole 里找到任何 Mongo* 开关，proto 生成物可能有问题")
	}
}

// TestMongoConfigCoversAllSwitches 核对 proto 里每个 Mongo* 开关都能被 mongocheck.Config 取到。
//
// 挡的是「加了 proto 字段 + 前端开关，忘了在 Config 里加字段」这一类静默失效：
// 页面勾得动、规则集存得下，但引擎读不到，规则永远不生效。
// 执行期限制（mongoExecOnly）不参与静态审核，Config 里不需要它。
func TestMongoConfigCoversAllSwitches(t *testing.T) {
	cfg := mongocheck.Config{}
	checked := 0
	for _, name := range auditRoleFields(t) {
		if !strings.HasPrefix(strings.ToLower(name), "mongo") {
			continue
		}
		if _, execOnly := mongoExecOnlyByName(name); execOnly {
			continue
		}
		checked++
		if !cfg.Has(name) {
			t.Errorf("api.AuditRole 的 %q 在 mongocheck.Config 里没有对应字段：规则读不到它，开关会变成「勾了不生效」", name)
		}
	}
	if checked == 0 {
		t.Error("未在 AuditRole 里找到任何参与静态审核的 Mongo* 开关")
	}
}

// TestMongoRuleDefaultLevels 核对规则自带的默认级别：
// 取值必须合法，且安全类规则必须默认拦截——安全类降成 warn/observe 意味着
// 「默认不拦」，那种降级只能由使用者在规则集里显式配置，不能写死在代码里。
func TestMongoRuleDefaultLevels(t *testing.T) {
	for _, r := range mongocheck.All() {
		lv := r.DefaultLevel()
		if !mongocheck.ValidLevel(lv) {
			t.Errorf("规则 %q 的默认级别非法: %q", r.Name(), lv)
			continue
		}
		if r.Category() == mongocheck.CategorySecurity && lv != mongocheck.LevelError {
			t.Errorf("安全类规则 %q 的默认级别是 %q，必须是 error", r.Name(), lv)
		}
	}
}

// TestMongoRulesHaveFrontendEntries 核对每条引擎规则都能在规则页配出来。
//
// 规则页的开关列表（rules.ts）与文案（两个语言的 i18n）是前端**静态**维护的，
// 引擎加了规则而前端没加，页面上就找不到这个开关——用户以为没这条规则。
// 这是跨语言的核对，只能扫文本，但足够挡住「加了引擎规则忘了前端」。
func TestMongoRulesHaveFrontendEntries(t *testing.T) {
	root := filepath.Join(moduleRoot(t), "..")
	rulesTS := readFile(t, filepath.Join(root, "front/src/views/manager/rules/rules.ts"))
	langs := map[string]string{
		"zh-cn": readFile(t, filepath.Join(root, "front/src/lang/zh-cn/rule/index.ts")),
		"en-us": readFile(t, filepath.Join(root, "front/src/lang/en-us/rule/index.ts")),
	}
	for _, r := range mongocheck.All() {
		if !strings.Contains(rulesTS, "'"+r.Name()+"'") {
			t.Errorf("规则 %q 不在 front/src/views/manager/rules/rules.ts 里：规则页配不出这个开关", r.Name())
		}
		for lang, content := range langs {
			if !strings.Contains(content, r.Name()+":") {
				t.Errorf("规则 %q 缺少 %s 文案（front/src/lang/%s/rule/index.ts）", r.Name(), lang, lang)
			}
		}
	}
}

// TestRedisRulesHaveFrontendEntries 核对每条 Redis 规则在规则页里都有开关与文案。
// 少了文案或开关，规则页就配不出这一条——引擎侧再正确也用不上。
func TestRedisRulesHaveFrontendEntries(t *testing.T) {
	root := filepath.Join(moduleRoot(t), "..")
	rulesTS := readFile(t, filepath.Join(root, "front/src/views/manager/rules/rules.ts"))
	langs := map[string]string{
		"zh-cn": readFile(t, filepath.Join(root, "front/src/lang/zh-cn/rule/index.ts")),
		"en-us": readFile(t, filepath.Join(root, "front/src/lang/en-us/rule/index.ts")),
	}
	for _, r := range redischeck.All() {
		if !strings.Contains(rulesTS, "'"+r.Name()+"'") {
			t.Errorf("规则 %q 不在 front/src/views/manager/rules/rules.ts 里：规则页配不出这个开关", r.Name())
		}
		for lang, content := range langs {
			if !strings.Contains(content, r.Name()+":") {
				t.Errorf("规则 %q 缺少 %s 文案（front/src/lang/%s/rule/index.ts）", r.Name(), lang, lang)
			}
		}
	}
}

// mongoExecOnlyByName 归一化匹配 mongoExecOnly 里的开关名
func mongoExecOnlyByName(name string) (string, bool) {
	for k := range mongoExecOnly {
		if normSwitch(k) == normSwitch(name) {
			return k, true
		}
	}
	return "", false
}

// readFile 读文件，失败即测试失败（护栏读不到文件等于没护栏）
func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return string(b)
}

// TestRedisSwitchesAreImplemented 反向核对：AuditRole 里每个 Redis* 开关都必须有实现。
//
// 与 Mongo 侧不同的是，Redis 的 15 个开关全都是静态审核规则（没有执行期例外），
// 所以这里的判据更直接：proto 字段名归一化后应当等于某条规则的 Name。
func TestRedisSwitchesAreImplemented(t *testing.T) {
	covered := map[string]bool{}
	for _, r := range redischeck.All() {
		covered[normSwitch(r.Name())] = true
	}
	found := 0
	for _, name := range auditRoleFields(t) {
		if !strings.HasPrefix(strings.ToLower(name), "redis") {
			continue
		}
		found++
		if !covered[normSwitch(name)] {
			t.Errorf("api.AuditRole 有 %q，但 redischeck 里没有同名规则：规则页勾了不会生效", name)
		}
	}
	if found == 0 {
		t.Error("未在 AuditRole 里找到任何 Redis* 开关，proto 生成物可能有问题")
	}
	if found != len(redischeck.All()) {
		t.Errorf("AuditRole 的 Redis 开关有 %d 个，redischeck 注册了 %d 条规则，两者应一一对应",
			found, len(redischeck.All()))
	}
}

// TestDorisSwitchesAreImplemented 反向核对：AuditRole 里每个 Doris* 开关都必须有实现。
func TestDorisSwitchesAreImplemented(t *testing.T) {
	covered := map[string]bool{}
	for _, r := range dorischeck.All() {
		covered[normSwitch(r.Name())] = true
	}
	found := 0
	for _, name := range auditRoleFields(t) {
		if !strings.HasPrefix(strings.ToLower(name), "doris") {
			continue
		}
		found++
		if !covered[normSwitch(name)] {
			t.Errorf("api.AuditRole 有 %q，但 dorischeck 里没有同名规则：规则页勾了不会生效", name)
		}
	}
	if found == 0 {
		t.Error("未在 AuditRole 里找到任何 Doris* 开关，proto 生成物可能有问题")
	}
	if found != len(dorischeck.All()) {
		t.Errorf("AuditRole 的 Doris 开关有 %d 个，dorischeck 注册了 %d 条规则，两者应一一对应",
			found, len(dorischeck.All()))
	}
}

// TestDorisConfigCoversAllSwitches 核对 proto 里每个 Doris* 开关都能被 dorischeck.Config 取到。
func TestDorisConfigCoversAllSwitches(t *testing.T) {
	cfg := dorischeck.Config{}
	checked := 0
	for _, name := range auditRoleFields(t) {
		if !strings.HasPrefix(strings.ToLower(name), "doris") {
			continue
		}
		checked++
		if !cfg.Has(name) {
			t.Errorf("api.AuditRole 的 %q 在 dorischeck.Config 里没有对应字段：规则读不到它，开关会变成「勾了不生效」", name)
		}
	}
	if checked == 0 {
		t.Error("未在 AuditRole 里找到任何参与静态审核的 Doris* 开关")
	}
}

// TestDorisRuleDefaultLevels 核对规则自带的默认级别：取值合法，安全类必须 error。
func TestDorisRuleDefaultLevels(t *testing.T) {
	rulesTS := readFile(t, filepath.Join(moduleRoot(t), "..", "front/src/views/manager/rules/rules.ts"))
	for _, r := range dorischeck.All() {
		lv := r.DefaultLevel()
		if !dorischeck.ValidLevel(lv) {
			t.Errorf("规则 %q 的默认级别非法: %q", r.Name(), lv)
			continue
		}
		if r.Category() == dorischeck.CategorySecurity && lv != dorischeck.LevelError {
			t.Errorf("安全类规则 %q 的默认级别是 %q，必须是 error", r.Name(), lv)
		}
		block, ok := ruleRowIn(rulesTS, r.Name())
		if !ok || declaredLevel(block) != string(lv) {
			t.Errorf("规则 %q 的前端默认级别必须与引擎 %q 一致", r.Name(), lv)
		}
	}
}

// TestDorisRulesHaveFrontendEntries 核对每条 Doris 规则在规则页里都有开关与文案。
func TestDorisRulesHaveFrontendEntries(t *testing.T) {
	root := filepath.Join(moduleRoot(t), "..")
	rulesTS := readFile(t, filepath.Join(root, "front/src/views/manager/rules/rules.ts"))
	langs := map[string]string{
		"zh-cn": readFile(t, filepath.Join(root, "front/src/lang/zh-cn/rule/index.ts")),
		"en-us": readFile(t, filepath.Join(root, "front/src/lang/en-us/rule/index.ts")),
	}
	for _, r := range dorischeck.All() {
		if !strings.Contains(rulesTS, "'"+r.Name()+"'") {
			t.Errorf("规则 %q 不在 front/src/views/manager/rules/rules.ts 里：规则页配不出这个开关", r.Name())
		}
		for lang, content := range langs {
			if !strings.Contains(content, r.Name()+":") {
				t.Errorf("规则 %q 缺少 %s 文案（front/src/lang/%s/rule/index.ts）", r.Name(), lang, lang)
			}
		}
	}
}

// auditRoleFields returns rule leaves, including the explicitly nested engine configurations.
func auditRoleFields(t *testing.T) []string {
	t.Helper()
	var out []string
	var visit func(reflect.Type)
	visit = func(st reflect.Type) {
		for i := 0; i < st.NumField(); i++ {
			f := st.Field(i)
			if f.Anonymous && f.Type.Kind() == reflect.Struct {
				visit(f.Type)
				continue
			}
			tag := strings.Split(f.Tag.Get("json"), ",")[0]
			if tag == "" {
				tag = f.Name
			}
			out = append(out, tag)
		}
	}
	visit(reflect.TypeOf(api.AuditRole{}))
	if len(out) == 0 {
		t.Fatal("AuditRole has no rule fields")
	}
	return out
}

func TestRuleConfigNamespaces(t *testing.T) {
	role := reflect.TypeOf(api.AuditRole{})
	for _, tc := range []struct {
		field, namespace string
		typ              reflect.Type
	}{
		{"MongoRules", "mongodb", reflect.TypeOf(api.MongoRules{})},
		{"RedisRules", "redis", reflect.TypeOf(api.RedisRules{})},
	} {
		f, ok := role.FieldByName(tc.field)
		if !ok || !f.Anonymous || f.Type != tc.typ || f.Tag.Get("json") != tc.namespace {
			t.Fatalf("%s must embed its typed config under %s", tc.field, tc.namespace)
		}
		levels, ok := tc.typ.FieldByName("RuleLevels")
		if !ok || levels.Tag.Get("json") != "rule_levels" {
			t.Errorf("%s lacks its own rule_levels", tc.namespace)
		}
		if tc.typ.NumField() < 2 {
			t.Errorf("%s has no rule fields", tc.namespace)
		}
	}
}

// normSwitch 规范化开关名后比较：Go/前端侧写 PascalCase（MongoForbidEmptyFilter），
// 线缆字段名是 snake_case（mongo_forbid_empty_filter），两者只是命名风格不同。
func normSwitch(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "_", ""))
}

// hasField 判断开关是否存在于字段列表，命名风格不敏感。
func hasField(fields []string, name string) bool {
	want := normSwitch(name)
	for _, f := range fields {
		if normSwitch(f) == want {
			return true
		}
	}
	return false
}

// scanSelfRules 收集全部自研规则：customrules 读注册表，mongocheck 读规则表，
// 再加上不参与静态审核的执行期限制开关。
func scanSelfRules(t *testing.T) []selfRule {
	t.Helper()
	var out []selfRule

	all := customrules.All()
	if len(all) == 0 {
		t.Fatal("未扫描到任何 customrules 规则：init 注册是否被移除了？")
	}
	for _, r := range all {
		d, ok := r.(customrules.Describable)
		if !ok {
			t.Errorf("自研规则 %q 未实现 customrules.Describable：清单登记不了它的开关", r.Name())
			continue
		}
		out = append(out, selfRule{
			Group:    selfRuleGroups[0],
			Name:     r.Name(),
			Switches: d.Switches(),
			Desc:     d.Desc(),
		})
	}

	mongoRules := mongocheck.All()
	if len(mongoRules) == 0 {
		t.Fatal("未扫描到任何 mongocheck 规则：注册表是不是空了（每条规则都应在 init 里 Register）？")
	}
	for _, r := range mongoRules {
		// Mongo 规则的规则名就是开关字段名（也是 rule_levels 的 key）
		out = append(out, selfRule{
			Group:    selfRuleGroups[1],
			Name:     r.Name(),
			Switches: []string{r.Name()},
			Desc:     r.Desc(),
		})
	}

	redisRules := redischeck.All()
	if len(redisRules) == 0 {
		t.Fatal("未扫描到任何 redischeck 规则：init 注册是否被移除了？")
	}
	for _, r := range redisRules {
		// Redis 规则的规则名同样是 AuditRole 字段名（也是 rule_levels 的 key）
		out = append(out, selfRule{
			Group:    selfRuleGroups[2],
			Name:     r.Name(),
			Switches: []string{r.Name()},
			Desc:     r.Desc(),
		})
	}

	dorisRules := dorischeck.All()
	if len(dorisRules) == 0 {
		t.Fatal("未扫描到任何 dorischeck 规则：init 注册是否被移除了？")
	}
	for _, r := range dorisRules {
		// Doris 规则的规则名同样是 AuditRole 字段名（也是 rule_levels 的 key）
		out = append(out, selfRule{
			Group:    selfRuleGroups[3],
			Name:     r.Name(),
			Switches: []string{r.Name()},
			Desc:     r.Desc(),
		})
	}

	for name, desc := range mongoExecOnly {
		out = append(out, selfRule{
			Group:    selfRuleGroups[4],
			Name:     name,
			Switches: []string{name},
			Desc:     desc,
		})
	}

	groupIdx := func(g string) int {
		for i, n := range selfRuleGroups {
			if n == g {
				return i
			}
		}
		return len(selfRuleGroups)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return groupIdx(out[i].Group) < groupIdx(out[j].Group)
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// parseSelfRulesManifest 提取清单里登记的全部规则名。
func parseSelfRulesManifest(content string) map[string]bool {
	out := map[string]bool{}
	for _, m := range selfRuleRe.FindAllStringSubmatch(content, -1) {
		out[m[1]] = true
	}
	return out
}

// renderSelfRulesManifest 生成清单内容。
func renderSelfRulesManifest(rules []selfRule) string {
	var b strings.Builder
	b.WriteString("# 自研审核规则清单（自动生成，勿手改）\n\n")
	b.WriteString("本文件由 `internal/archguard/self_rules_manifest_test.go` 生成并核对：\n\n")
	b.WriteString("- 在 `engine/` 目录更新（POSIX shell）：`UPDATE_SELF_RULES_MANIFEST=1 go test ./internal/archguard -run TestSelfRule`\n")
	b.WriteString("- 核对：`go test ./internal/archguard -run TestSelfRule`（CI 每次都会跑）\n\n")
	b.WriteString("Windows 更新命令及维护要求见[文档维护规范](../docs/DOCUMENTATION.md)。\n\n")
	b.WriteString("本清单登记项目维护的通用 SQL、MongoDB、Redis 与 Doris 规则：\n\n")
	b.WriteString("- `internal/customrules`：SQL 通用策略。\n")
	b.WriteString("- `internal/mongocheck`、`internal/redischeck`、`internal/dorischeck`：各引擎注册规则。\n\n")
	b.WriteString("高危操作由 `dba` 包独立分类并要求特批；下方历史开关与描述不代表可以关闭特批。\n")
	b.WriteString("普通规则继续按审核级别处理，特批不豁免普通 error。范围见[DBA 特批策略](../docs/engine-refactor/dba-approval.md)。\n\n")
	b.WriteString("每条规则的开关都必须在 `api.AuditRole` 里存在：否则规则页配不出来、\n")
	b.WriteString("`rule_levels` 里的级别也取不到（引擎按字段名查 map）。这条由\n")
	b.WriteString("`TestSelfRuleSwitchesExistInAuditRole` 核对，反方向由 `TestMongoSwitchesAreImplemented` 兜住。\n\n")
	b.WriteString("SQL 方言策略清单见 [RULES.md](RULES.md)。\n")

	for _, g := range selfRuleGroups {
		var items []selfRule
		for _, r := range rules {
			if r.Group == g {
				items = append(items, r)
			}
		}
		b.WriteString("\n## " + g + "（" + strconv.Itoa(len(items)) + " 条）\n\n")
		if len(items) == 0 {
			b.WriteString("（暂无）\n")
			continue
		}
		for _, r := range items {
			quoted := make([]string, 0, len(r.Switches))
			for _, sw := range r.Switches {
				quoted = append(quoted, "`"+sw+"`")
			}
			b.WriteString("- `" + r.Name + "` — 开关：" + strings.Join(quoted, "、") + "；" + r.Desc + "\n")
		}
	}
	return b.String()
}
