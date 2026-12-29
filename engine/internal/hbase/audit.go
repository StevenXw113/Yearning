package hbase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"engine/api"
)

type denial struct{ id, reason string }

func (d *denial) Error() string { return d.id + "：" + d.reason }

// Evaluate the declared range, not the platform-clamped row count. Neither
// finding messages nor audit errors include keys, qualifiers or cell values.
func (c *command) audit(r api.HBaseRules, advisory bool) error {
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
	// A warning or observation must not hide a later blocking check.
	scan := c.row == nil
	for _, check := range []struct {
		hit        bool
		id, reason string
	}{
		{r.MaxColumns > 0 && len(c.columns) > r.MaxColumns, "HBaseMaxColumns", "投影列数超出规则上限"},
		{scan && r.ForbidScan, "HBaseForbidScan", "仅允许单行 Get"},
		{scan && r.RequireLimit && !c.explicitLimit, "HBaseRequireLimit", "Scan 必须显式指定 limit"},
		{scan && r.MaxScanRows > 0 && int(c.limit) > r.MaxScanRows, "HBaseMaxScanRows", "Scan 申请行数超出规则上限，请缩小 limit"},
		{scan && r.MinPrefixBytes > 0 && (!c.prefix || len(c.start) < r.MinPrefixBytes), "HBaseMinPrefixBytes", "必须使用满足最短字节数的前缀扫描"},
		{scan && r.MaxScanCells > 0 && int(c.limit)*len(c.columns) > r.MaxScanCells, "HBaseMaxScanCells", "Scan 申请单元格数超出规则上限，请缩小 limit 或减少投影列"},
	} {
		if !check.hit {
			continue
		}
		level := r.RuleLevels[check.id]
		if advisory && level != "observe" {
			level = "warn"
		}
		if level != "warn" && level != "observe" {
			d := &denial{check.id, check.reason}
			// Blocked reads expose only the error to the host. Wrap the denial so
			// its structured finding still carries just the blocking reason.
			if len(c.findings) > 0 {
				return fmt.Errorf("%w；%s", d, c.notes())
			}
			return d
		}
		c.findings = append(c.findings, api.Finding{
			RuleID: check.id, Version: "1", Category: "read", Level: level,
			Status: "FAIL", Action: strings.ToUpper(level), Message: check.reason,
		})
	}
	return nil
}

func (c *command) notes() string {
	notes := make([]string, 0, len(c.findings))
	for _, f := range c.findings {
		notes = append(notes, "["+f.RuleID+" "+f.Action+"] "+f.Message)
	}
	return strings.Join(notes, "；")
}

func Preflight(ctx context.Context, r *api.CheckRequest) *api.CheckReply {
	if r.Mode == "write" || r.Mode == "" {
		rec, err := reviewChange(ctx, r, nil)
		if err != nil {
			return blocked(err, "change", nil)
		}
		return &api.CheckReply{Ok: true, Records: []*api.Record{rec}}
	}
	if r.Mode != "query" {
		return &api.CheckReply{Error: api.HBaseReadOnly}
	}
	c, err := prepare(r.Source, r.Schema, r.Sql, r.RuleSet, 0)
	if err != nil {
		return blocked(err, "read", c.findings)
	}
	rec := &api.Record{Sql: r.Sql, Findings: c.findings, Error: c.notes()}
	for _, f := range c.findings {
		if f.Level == "warn" {
			rec.Level, rec.Status = 2, "警告"
		} else if rec.Level == 0 {
			rec.Level, rec.Status = 3, "观察"
		}
	}
	return &api.CheckReply{Ok: true, Records: []*api.Record{rec}}
}

func (d *denial) finding(category string) api.Finding {
	return api.Finding{
		RuleID: d.id, Version: "1", Category: category, Level: "error",
		Status: "FAIL", Action: "BLOCK", Message: d.reason,
	}
}

func blocked(err error, category string, prior []api.Finding) *api.CheckReply {
	reply := &api.CheckReply{Error: err.Error()}
	var d *denial
	if errors.As(err, &d) {
		reply.Records = []*api.Record{{Level: 1, Error: reply.Error, Findings: append(prior, d.finding(category))}}
	}
	return reply
}
