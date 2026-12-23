package hbase

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"engine/api"
	"engine/dba"
	mutation "engine/internal/hbasechange"
	wire "engine/internal/hbasethrift"
	"github.com/apache/thrift/lib/go/thrift"
)

// The Thrift profile accepts one mutation or additive schema RPC. No generic RPC,
// descriptor replacement, default timestamps or implicit delete scopes.
type change struct {
	Op        string   `json:"op"`
	Table     string   `json:"table"`
	Family    string   `json:"family"`
	Row       *encoded `json:"row"`
	Qualifier *encoded `json:"qualifier"`
	Value     *encoded `json:"value"`
	Timestamp *int64   `json:"timestamp"`
	Versions  *int32   `json:"max_versions"`
	TTL       *int32   `json:"ttl_seconds"`
}

type dispatchChange func(context.Context, *api.Record, func() error) error

type operation func(context.Context, mutation.Changes) error

var badChange = errors.New("HBase 只接受显式版本的单元格 put/delete_version 或指定版本数和 TTL 的 create_table/add_family")

func (c *change) plan(cfg *api.HBaseConnectionConfig, r api.HBaseRules) (operation, error) {
	if !api.ValidHBaseTable(c.Table) || !familyName.MatchString(c.Family) {
		return nil, badChange
	}
	if !slices.Contains(strings.Split(r.AllowedTables, ","), c.Table) {
		return nil, &denial{"HBaseAllowedTables", "变更表不在白名单中"}
	}
	if !slices.Contains(strings.Split(r.AllowedFamilies, ","), c.Family) {
		return nil, &denial{"HBaseAllowedFamilies", "变更列族不在白名单中"}
	}
	switch cfg.Access {
	case "dml":
		if (c.Op != "put" && c.Op != "delete_version") || c.Versions != nil || c.TTL != nil ||
			c.Timestamp == nil || *c.Timestamp <= 0 || *c.Timestamp > time.Now().UnixMilli() {
			return nil, badChange
		}
		row, e1 := c.Row.decode()
		q, e2 := c.Qualifier.decode()
		if e1 != nil || e2 != nil {
			return nil, badChange
		}
		table := []byte(cfg.Namespace + ":" + c.Table)
		if c.Op == "put" {
			if !r.AllowPut {
				return nil, &denial{"HBaseAllowPut", "未允许单元格写入"}
			}
			v, err := c.Value.decodeLimit(maxValue)
			if err != nil {
				return nil, badChange
			}
			put := &mutation.TPut{Row: row, ColumnValues: []*wire.TCell{{Family: []byte(c.Family), Qualifier: q, Value: v, Timestamp: c.Timestamp}}}
			return func(ctx context.Context, g mutation.Changes) error { return g.Put(ctx, table, put) }, nil
		}
		if c.Value != nil {
			return nil, badChange
		}
		if !r.AllowDeleteVersion {
			return nil, &denial{"HBaseAllowDeleteVersion", "未允许精确版本删除"}
		}
		// TDeleteType.DELETE_COLUMN = 0. Never rely on the upstream default (all versions).
		del := &mutation.TDelete{Row: row, Columns: []*mutation.TVersion{{Family: []byte(c.Family), Qualifier: q, Timestamp: *c.Timestamp}}, DeleteType: 0}
		return func(ctx context.Context, g mutation.Changes) error { return g.DeleteSingle(ctx, table, del) }, nil
	case "ddl":
		if c.Row != nil || c.Qualifier != nil || c.Value != nil || c.Timestamp != nil ||
			c.Versions == nil || *c.Versions < 1 || *c.Versions > 10 ||
			c.TTL == nil || *c.TTL < 60 || *c.TTL > 31536000 {
			return nil, badChange
		}
		name := &wire.TTableName{Ns: []byte(cfg.Namespace), Qualifier: []byte(c.Table)}
		family := &wire.TFamily{Name: []byte(c.Family), MaxVersions: c.Versions, TimeToLive: c.TTL}
		switch c.Op {
		case "create_table":
			if !r.AllowCreateTable {
				return nil, &denial{"HBaseAllowCreateTable", "未允许建表"}
			}
			return func(ctx context.Context, g mutation.Changes) error {
				return g.CreateTable(ctx, &wire.TDescriptor{TableName: name, Columns: []*wire.TFamily{family}}, nil)
			}, nil
		case "add_family":
			if !r.AllowAddFamily {
				return nil, &denial{"HBaseAllowAddFamily", "未允许新增列族"}
			}
			return func(ctx context.Context, g mutation.Changes) error { return g.AddColumnFamily(ctx, name, family) }, nil
		}
	}
	return nil, badChange
}

// Use the same connection for live evidence and dispatch. The write identity
// needs visibility of the target but never descriptor or data read privileges.
func reviewChange(ctx context.Context, r *api.CheckRequest, dispatch dispatchChange) (*api.Record, error) {
	if err := r.Source.ValidateHBase(); err != nil {
		return nil, err
	}
	cfg := r.Source.Connection.HBase
	if cfg.Access == "" {
		return nil, errors.New(api.HBaseReadOnly)
	}
	if cfg.Namespace != r.Schema {
		return nil, errNamespace
	}
	if err := api.ValidateRules("hbase", r.RuleSet); err != nil {
		return nil, err
	}
	if cfg.Access == "admin" {
		return reviewAdmin(ctx, r, dispatch)
	}
	var c change
	if !decodeStrict(r.Sql, &c, 128<<10) || r.CommandCount > 1 {
		return nil, badChange
	}
	op, err := c.plan(cfg, r.RuleSet.HBaseRules)
	if err != nil {
		return nil, err
	}
	return withTransport(ctx, cfg, func(ctx context.Context, t thrift.TTransport, p thrift.TProtocol) (*api.Record, error) {
		g := mutation.NewChangesClientProtocol(t, p, p)
		read := wire.NewGatewayClientProtocol(t, p, p)
		cluster, err := g.GetClusterId(ctx)
		if err != nil || (cfg.ClusterID != "" && cfg.ClusterID != cluster) || strings.TrimSpace(cluster) == "" || len(cluster) > 128 {
			return nil, errors.New("HBase 无法核对目标集群身份")
		}
		var families []*wire.TFamily
		switch c.Op {
		case "create_table":
			exists, err := g.TableExists(ctx, &wire.TTableName{Ns: []byte(cfg.Namespace), Qualifier: []byte(c.Table)})
			if err != nil {
				return nil, errGateway
			}
			if exists {
				return nil, errors.New("HBase 目标表已存在")
			}
		case "add_family":
			existing, err := describe(ctx, read, cfg.Namespace, c.Table)
			if err != nil {
				return nil, err
			}
			for _, f := range existing {
				if string(f.Name) == c.Family {
					return nil, errors.New("HBase 目标列族已存在")
				}
			}
			families = existing
		default:
			names, err := visibleTables(ctx, read, cfg.Namespace)
			if err != nil {
				return nil, err
			}
			if !slices.Contains(names, c.Table) {
				return nil, errors.New("HBase 写入目标不可见")
			}
		}
		evidence, err := json.Marshal(struct {
			Cluster, Namespace, Table, Family, Operation string
			Existing                                     []*wire.TFamily
		}{cluster, cfg.Namespace, c.Table, c.Family, c.Op, families})
		if err != nil {
			return nil, err
		}
		rec := &api.Record{Sql: r.Sql, Schema: r.Schema, Table: c.Table, Findings: []api.Finding{{RuleID: "HBaseTarget", Version: "1", Status: "PASS", Category: "change", Evidence: evidence}}}
		if c.Op == "put" || cfg.Access == "ddl" {
			rec.AffectRows = 1
		}
		if dispatch != nil {
			if err := dispatch(ctx, rec, func() error { return op(ctx, g) }); err != nil {
				return nil, err
			}
		}
		return rec, nil
	})
}

func Execute(ctx context.Context, r *api.ExecRequest) *api.ExecReply {
	order := r.Order
	rec := &api.Record{ExecutionState: "not_started", AffectedKnown: true, AffectUnit: "row", Status: "执行失败", Level: 1}
	fail := func(err error) *api.ExecReply {
		rec.Error = err.Error()
		return &api.ExecReply{ExecutionState: rec.ExecutionState, AffectedKnown: rec.AffectedKnown, AffectUnit: rec.AffectUnit, Error: rec.Error, Records: []*api.Record{rec}}
	}
	if err := r.Source.ValidateHBase(); err != nil {
		return fail(err)
	}
	if err := api.ValidateAuthorization(order, r.Source, r.RuleSet, r.Authorization, time.Now()); err != nil {
		return fail(err)
	}
	if order.WorkId == "" || order.SourceId == "" || order.SourceId != r.Source.SourceID ||
		strings.TrimSpace(order.Username) == "" || !dba.Valid(r.DBAApproval) || strings.TrimSpace(r.DBAApproval.Approver) == strings.TrimSpace(order.Username) ||
		order.Backup != 0 || !r.Source.Connection.HBase.Accepts(order.Type) {
		return fail(errors.New("HBase 变更类型、授权或工单信息不匹配"))
	}
	if order.Type == 0 {
		rec.AffectUnit = "object"
	}
	_, err := reviewChange(ctx, &api.CheckRequest{Source: r.Source, Schema: order.DataBase, Sql: order.Sql, RuleSet: r.RuleSet}, func(ctx context.Context, review *api.Record, op func() error) error {
		if (order.Table != "" && order.Table != review.Table) || r.Authorization.ObjectsHash != api.HBaseReviewHash([]*api.Record{review}) {
			return errors.New("HBase 目标结构已变化，请重新审批")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rec.Findings = review.Findings
		rec.Sql, rec.Table, rec.Schema = order.Sql, review.Table, review.Schema
		rec.ExecutionState = "unknown"
		rec.AffectedKnown = false
		if err := op(); err != nil {
			return err
		}
		rec.AffectRows = review.AffectRows
		return nil
	})
	if err != nil {
		if rec.ExecutionState == "unknown" {
			rec.AffectRows = 0
			return fail(errors.New("HBase 已尝试派发，结果未知，请人工核对，禁止自动重试"))
		}
		return fail(err)
	}
	rec.ExecutionState = "succeeded"
	rec.Status = "执行成功"
	rec.Level = 0
	// A delete marker does not prove a previous value existed.
	if rec.AffectRows == 1 {
		rec.AffectedKnown = true
		rec.Affected = 1
	}
	return &api.ExecReply{Ok: true, ExecutionState: rec.ExecutionState, AffectedKnown: rec.AffectedKnown, Affected: rec.Affected, AffectUnit: rec.AffectUnit, Records: []*api.Record{rec}}
}
