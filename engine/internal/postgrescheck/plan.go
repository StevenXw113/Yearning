package postgrescheck

import (
	"encoding/json"
	"engine/api"
	"fmt"
	"math"
)

// Plan preserves native JSON and measures the largest individual node. Parent
// and child costs are never added, nor are output estimates called scan counts.
type Plan struct {
	Nodes       []map[string]any
	Raw         json.RawMessage
	OutputRows  float64
	MaxNodeRows float64
	TotalCost   float64
}

func ParsePlan(raw []byte) (Plan, error) {
	var roots []struct{ Plan map[string]any }
	p := Plan{Raw: append(json.RawMessage(nil), raw...)}
	if len(raw) > 1024*1024 {
		return p, fmt.Errorf("plan exceeds 1 MiB")
	}
	if err := json.Unmarshal(raw, &roots); err != nil {
		return p, err
	}
	if len(roots) != 1 || roots[0].Plan == nil {
		return p, fmt.Errorf("missing plan root")
	}
	number := func(m map[string]any, key string) (float64, error) {
		n, ok := m[key].(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return 0, fmt.Errorf("missing/invalid %s", key)
		}
		return n, nil
	}
	var err error
	if p.TotalCost, err = number(roots[0].Plan, "Total Cost"); err != nil {
		return p, err
	}
	if p.OutputRows, err = number(roots[0].Plan, "Plan Rows"); err != nil {
		return p, err
	}
	var visit func(map[string]any, int) error
	visit = func(node map[string]any, depth int) error {
		if depth > 128 {
			return fmt.Errorf("plan nesting exceeds budget")
		}
		n, err := number(node, "Plan Rows")
		if err != nil {
			return err
		}
		if n > p.MaxNodeRows {
			p.MaxNodeRows = n
		}
		p.Nodes = append(p.Nodes, node)
		if children, ok := node["Plans"]; ok {
			list, ok := children.([]any)
			if !ok {
				return fmt.Errorf("invalid Plans")
			}
			for _, v := range list {
				child, ok := v.(map[string]any)
				if !ok {
					return fmt.Errorf("invalid plan node")
				}
				if err := visit(child, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	err = visit(roots[0].Plan, 0)
	return p, err
}

func (p Plan) Findings(cfg api.PostgresRules) []api.Finding {
	var out []api.Finding
	for _, budget := range []struct {
		id, unit string
		actual   float64
		limit    int
	}{
		{"PostgresUpstreamCost", "estimated_output_rows", p.MaxNodeRows, cfg.PostgresMaxPlanRows},
		{"PostgresScanCost", "planner_cost_units", p.TotalCost, cfg.PostgresMaxPlanCost},
	} {
		if budget.limit <= 0 || budget.actual <= float64(budget.limit) {
			continue
		}
		f := Finding(budget.id, "query", "HIT", "WARN", "", "执行计划超过实例规则预算；估算不等于实际扫描/修改行数或耗时")
		actual, limit := budget.actual, float64(budget.limit)
		f.Actual, f.Threshold, f.Unit, f.Estimated, f.Source = &actual, &limit, budget.unit, true, "EXPLAIN JSON"
		out = append(out, f)
	}
	out = append(out, p.StructuralFindings(cfg)...)
	return ApplyPolicy(out, cfg)
}

func (p Plan) StructuralFindings(cfg api.PostgresRules) []api.Finding {
	var out []api.Finding
	emit := func(id, status, action, reason, message string, actual, limit float64, unit string) {
		f := Finding(id, "query", status, action, reason, message)
		f.Source = "EXPLAIN JSON"
		f.Estimated = true
		f.Actual = &actual
		f.Threshold = &limit
		f.Unit = unit
		out = append(out, f)
	}
	val := func(n map[string]any, k string) float64 { v, _ := n[k].(float64); return v }
	seen := map[string]bool{}
	for _, n := range p.Nodes {
		typ, _ := n["Node Type"].(string)
		rows := val(n, "Plan Rows")
		width := val(n, "Plan Width")
		cost := val(n, "Total Cost")
		if typ == "Foreign Scan" {
			emit("PostgresRemoteRead", "HIT", "DENY", "REMOTE_COST_UNKNOWN", "本地计划不能证明远端成本，外部扫描需专项能力", rows, 0, "estimated_output_rows")
			seen["PostgresRemoteRead"] = true
		}
		if typ == "Seq Scan" || typ == "Bitmap Heap Scan" || typ == "Index Scan" {
			if cfg.PostgresMaxPlanCost > 0 && cost > float64(cfg.PostgresMaxPlanCost) {
				seen["PostgresScanCost"] = true
				emit("PostgresScanCost", "HIT", "WARN", "", "访问计划超过实例成本门槛；节点名称本身不构成违规", cost, float64(cfg.PostgresMaxPlanCost), "planner_cost_units")
			}
			if filter, ok := n["Filter"].(string); ok && filter != "" && n["Index Cond"] == nil {
				emit("PostgresIndexPredicate", "HIT", "WARN", "", "存在残余过滤且未见索引条件；表达式、类型转换、操作符及表达式索引需联合评审", rows, 0, "estimated_output_rows")
				seen["PostgresIndexPredicate"] = true
			}
		}
		if typ == "Nested Loop" || typ == "Hash Join" || typ == "Merge Join" {
			children, _ := n["Plans"].([]any)
			if len(children) >= 2 {
				left, _ := children[0].(map[string]any)
				right, _ := children[1].(map[string]any)
				largest := max(val(left, "Plan Rows"), val(right, "Plan Rows"))
				ratio := cfg.PostgresMaxJoinExpansion
				if ratio > 0 && largest > 0 && rows > largest*float64(ratio) {
					emit("PostgresJoinExpansion", "HIT", "REQUIRE_APPROVAL", "", "JOIN 估算输出相对输入显著膨胀，请转批量评审", rows, largest*float64(ratio), "estimated_output_rows")
					seen["PostgresJoinExpansion"] = true
				}
			}
			if typ == "Nested Loop" && cfg.PostgresMaxPlanCost > 0 && cost > float64(cfg.PostgresMaxPlanCost) {
				emit("PostgresRepeatedPlanWork", "HIT", "WARN", "", "高代价 Nested Loop 需结合外层规模和内层访问评估重复计算", cost, float64(cfg.PostgresMaxPlanCost), "planner_cost_units")
				seen["PostgresRepeatedPlanWork"] = true
			}
		}
		if n["Parent Relationship"] == "SubPlan" && cfg.PostgresMaxPlanCost > 0 && cost > float64(cfg.PostgresMaxPlanCost) {
			emit("PostgresRepeatedPlanWork", "HIT", "WARN", "", "SubPlan 可能重复计算；非执行计划不能确认真实 loops", cost, float64(cfg.PostgresMaxPlanCost), "planner_cost_units")
			seen["PostgresRepeatedPlanWork"] = true
		}
		if typ == "Sort" || typ == "Hash" || typ == "Aggregate" || typ == "WindowAgg" || typ == "Materialize" {
			bytes := rows * width
			if cfg.PostgresMaxIntermediateBytes > 0 && bytes > float64(cfg.PostgresMaxIntermediateBytes) {
				emit("PostgresIntermediateResult", "HIT", "WARN", "", "中间集估算规模超过预算；不声称发生实际溢写或准确内存占用", bytes, float64(cfg.PostgresMaxIntermediateBytes), "estimated_payload_bytes")
				seen["PostgresIntermediateResult"] = true
			}
		}
		if typ == "Append" || typ == "Merge Append" {
			if cfg.PostgresMaxPlanRows > 0 && rows > float64(cfg.PostgresMaxPlanRows) {
				emit("PostgresPartitionPruning", "HIT", "WARN", "RUNTIME_PRUNING_UNCERTAIN", "分区/追加子计划绝对规模较大，运行时可能进一步裁剪", rows, float64(cfg.PostgresMaxPlanRows), "estimated_output_rows")
				seen["PostgresPartitionPruning"] = true
			}
		}
	}
	if cfg.PostgresMaxResultBytes > 0 {
		root := p.Nodes[0]
		bytes := p.OutputRows * val(root, "Plan Width")
		if bytes > float64(cfg.PostgresMaxResultBytes) {
			emit("PostgresPagination", "HIT", "WARN", "", "结果负载估算超过预算，宽字段及 TOAST 风险仍需实际返回字节限制", bytes, float64(cfg.PostgresMaxResultBytes), "estimated_payload_bytes")
			seen["PostgresPagination"] = true
		}
	}
	for _, id := range []string{"PostgresScanCost", "PostgresIndexPredicate", "PostgresJoinExpansion", "PostgresRepeatedPlanWork", "PostgresIntermediateResult", "PostgresPartitionPruning", "PostgresPagination", "PostgresRemoteRead", "PostgresUpstreamCost"} {
		if seen[id] {
			continue
		}
		if id == "PostgresScanCost" && cfg.PostgresMaxPlanCost == 0 || id == "PostgresJoinExpansion" && cfg.PostgresMaxJoinExpansion == 0 || id == "PostgresIntermediateResult" && cfg.PostgresMaxIntermediateBytes == 0 || (id == "PostgresPartitionPruning" || id == "PostgresUpstreamCost") && cfg.PostgresMaxPlanRows == 0 {
			emit(id, "NOT_APPLICABLE", "ALLOW", "THRESHOLD_NOT_CONFIGURED", "实例未发布该性能门槛，保留计划证据，不据此声称性能已验收", 0, 0, "")
		} else {
			emit(id, "PASS", "ALLOW", "", "已按原生计划节点及实例策略检查，未命中配置条件", 0, 0, "")
		}
	}
	return out
}
