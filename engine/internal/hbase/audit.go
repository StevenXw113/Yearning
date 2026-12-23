package hbase

import (
	"context"
	"errors"
	"slices"
	"strings"

	"engine/api"
)

type denial struct{ id, reason string }

func (d *denial) Error() string { return d.id + "：" + d.reason }

// Evaluate the declared range, not the platform-clamped row count. Neither
// finding messages nor audit errors include keys, qualifiers or cell values.
func (c command) audit(r api.HBaseRules) error {
	if r.AllowedTables != "" && !slices.Contains(strings.Split(r.AllowedTables, ","), c.table) {
		return &denial{"HBaseAllowedTables", "表不在查询白名单中"}
	}
	if r.AllowedFamilies != "" {
		allowed := strings.Split(r.AllowedFamilies, ",")
		for _, col := range c.columns {
			if !slices.Contains(allowed, string(col.Family)) {
				return &denial{"HBaseAllowedFamilies", "列族不在查询白名单中"}
			}
		}
	}
	if r.MaxColumns > 0 && len(c.columns) > r.MaxColumns {
		return &denial{"HBaseMaxColumns", "投影列数超出规则上限"}
	}
	if c.row != nil {
		return nil
	}
	switch {
	case r.ForbidScan:
		return &denial{"HBaseForbidScan", "仅允许单行 Get"}
	case r.RequireLimit && !c.explicitLimit:
		return &denial{"HBaseRequireLimit", "Scan 必须显式指定 limit"}
	case r.MaxScanRows > 0 && int(c.limit) > r.MaxScanRows:
		return &denial{"HBaseMaxScanRows", "Scan 申请行数超出规则上限，请缩小 limit"}
	case r.MinPrefixBytes > 0 && (!c.prefix || len(c.start) < r.MinPrefixBytes):
		return &denial{"HBaseMinPrefixBytes", "必须使用满足最短字节数的前缀扫描"}
	}
	return nil
}

func Preflight(ctx context.Context, r *api.CheckRequest) *api.CheckReply {
	if r.Mode == "write" || r.Mode == "" {
		rec, err := reviewChange(ctx, r, nil)
		if err != nil {
			return blocked(err, "change")
		}
		return &api.CheckReply{Ok: true, Records: []*api.Record{rec}}
	}
	if r.Mode != "query" {
		return &api.CheckReply{Error: api.HBaseReadOnly}
	}
	_, err := prepare(r.Source, r.Schema, r.Sql, r.RuleSet, 0)
	if err == nil {
		return &api.CheckReply{Ok: true, Records: []*api.Record{{Sql: r.Sql}}}
	}
	return blocked(err, "read")
}
func blocked(err error, category string) *api.CheckReply {
	reply := &api.CheckReply{Error: err.Error()}
	var d *denial
	if errors.As(err, &d) {
		finding := api.Finding{
			RuleID: d.id, Version: "1", Category: category, Level: "error",
			Status: "FAIL", Action: "BLOCK", Message: d.reason,
		}
		reply.Records = []*api.Record{{Level: 1, Error: d.Error(), Findings: []api.Finding{finding}}}
	}
	return reply
}
