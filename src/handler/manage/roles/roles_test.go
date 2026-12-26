package roles

import (
	"testing"

	"Yearning-go/src/model"
)

// TestMergeRuleSetRefs 规则集列表引用可见:把 core_data_sources 的引用行
// 聚合进规则集列表(引用数 + 引用方名单),让管理员改规则集前看清影响面。
func TestMergeRuleSetRefs(t *testing.T) {
	rules := []model.CoreRules{
		{ID: 1, Desc: "严格模式"},
		{ID: 2, Desc: "宽松模式"},
	}

	t.Run("引用聚合:计数与名单", func(t *testing.T) {
		rows := []ruleSetRefRow{
			{RuleID: 1, Source: "prod-a"},
			{RuleID: 1, Source: "prod-b"},
			{RuleID: 2, Source: "dev"},
		}
		got := mergeRuleSetRefs(rules, rows)
		if got[0].RefCount != 2 || got[0].RefSources[0] != "prod-a" || got[0].RefSources[1] != "prod-b" {
			t.Errorf("规则集1引用聚合错误: %d %v", got[0].RefCount, got[0].RefSources)
		}
		if got[1].RefCount != 1 {
			t.Errorf("规则集2引用数错误: %d", got[1].RefCount)
		}
	})

	t.Run("无引用:计数为0,名单是空数组而非null", func(t *testing.T) {
		got := mergeRuleSetRefs(rules, nil)
		if got[0].RefCount != 0 {
			t.Errorf("应无引用: %d", got[0].RefCount)
		}
		if got[0].RefSources == nil || len(got[0].RefSources) != 0 {
			t.Errorf("RefSources 应为空数组(序列化成[]而非null): %v", got[0].RefSources)
		}
	})

	t.Run("悬空引用(指向已删规则集)忽略,输出保持规则集原顺序", func(t *testing.T) {
		rows := []ruleSetRefRow{
			{RuleID: 99, Source: "ghost"},
			{RuleID: 2, Source: "dev"},
		}
		got := mergeRuleSetRefs(rules, rows)
		if got[0].ID != 1 || got[1].ID != 2 {
			t.Fatalf("输出应保持输入顺序: %v %v", got[0].ID, got[1].ID)
		}
		if got[0].RefCount != 0 {
			t.Errorf("悬空引用不应计入: %d", got[0].RefCount)
		}
		if got[1].RefCount != 1 {
			t.Errorf("有效引用应计入: %d", got[1].RefCount)
		}
	})

	t.Run("空规则集返回空列表", func(t *testing.T) {
		got := mergeRuleSetRefs(nil, []ruleSetRefRow{{RuleID: 1, Source: "x"}})
		if len(got) != 0 {
			t.Errorf("应返回空列表: %v", got)
		}
	})
}

func TestDefaultRuleReferences(t *testing.T) {
	h, m := "hbase", "mysql"
	rows := mergeRuleSetRefs([]model.CoreRules{{ID: 5, Dialect: h, DefaultKey: &h}, {ID: 6, Dialect: m, DefaultKey: &m}, {ID: 10, Dialect: h}}, []ruleSetRefRow{{DBType: model.DBTypeHBase, Source: "read"}, {DBType: 0, Source: "orders"}, {RuleID: 10, DBType: model.DBTypeHBase, Source: "write"}})
	for i, source := range []string{"read", "orders", "write"} {
		if rows[i].RefCount != 1 || rows[i].RefSources[0] != source {
			t.Fatal(rows)
		}
	}
}

func TestDefaultPolicyCannotBeForged(t *testing.T) {
	d := "hbase"
	row := model.CoreRules{ID: 5, Version: 2, Dialect: d, Scope: "data_source", DefaultKey: &d, Desc: "HBase"}
	for _, patch := range []func(*model.CoreRules){func(p *model.CoreRules) { p.Dialect = "mysql" }, func(p *model.CoreRules) { p.Version = 1 }, func(p *model.CoreRules) { p.DefaultKey = &d }, func(p *model.CoreRules) { p.Desc = "rename" }} {
		next := row
		next.DefaultKey = nil
		patch(&next)
		if err := prepareRuleUpdate(&row, &next); err == nil {
			t.Fatal("accepted invalid edit", next)
		}
	}
	next := row
	next.DefaultKey = nil
	if err := prepareRuleUpdate(&row, &next); err != nil || next.DefaultKey == nil || *next.DefaultKey != d || next.Version != 3 {
		t.Fatal(err, next)
	}
}
func TestRejectCrossDialectImport(t *testing.T) {
	if _, err := parseRuleSetImport([]byte(`{"dialect":"mysql","scope":"data_source","rules":[{"id":"DMLWhere","enabled":true,"level":"error"}]}`), "redis"); err == nil {
		t.Fatal("wrong target")
	}
}
