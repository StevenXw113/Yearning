package hbase

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strings"

	"engine/api"
)

type adminCommand struct {
	Op          string `json:"op"`
	Confirm     string `json:"confirm"`
	Table       string `json:"table,omitempty"`
	Family      string `json:"family,omitempty"`
	Versions    int    `json:"max_versions,omitempty"`
	TTL         int    `json:"ttl_seconds,omitempty"`
	Description string `json:"description,omitempty"`
	Principal   string `json:"principal,omitempty"`
	Action      string `json:"action,omitempty"`
	Enabled     *bool  `json:"enabled,omitempty"`
}

var errAdmin = errors.New("HBase 管理命令、参数或确认目标无效")

func listed(list, name string) bool {
	return name != "" && slices.Contains(strings.Split(list, ","), name)
}

func parseAdmin(text string, cfg *api.HBaseConnectionConfig, r api.HBaseRules) (adminCommand, string, error) {
	var c adminCommand
	var fields map[string]json.RawMessage
	if !decodeStrict(text, &c, 8192) || json.Unmarshal([]byte(text), &fields) != nil {
		return c, "", errAdmin
	}
	target, confirm := c.Table, cfg.Namespace+":"+c.Table
	grant := false
	count := 3 // op, confirm, table
	switch c.Op {
	case "drop_table":
		grant = r.AllowDropTable
	case "truncate_table":
		grant = r.AllowTruncateTable
	case "drop_family", "modify_family":
		if !familyName.MatchString(c.Family) || !listed(r.AllowedFamilies, c.Family) {
			return c, "", errAdmin
		}
		confirm += ":" + c.Family
		count, grant = 4, r.AllowDropFamily
		if c.Op == "modify_family" {
			if c.Versions < 1 || c.Versions > 10 || c.TTL < 60 || c.TTL > 31536000 {
				return c, "", errAdmin
			}
			count, grant = 6, r.AllowModifyFamily
		}
	case "grant", "revoke":
		if !listed(r.AllowedPrincipals, c.Principal) || (c.Action != "READ" && c.Action != "WRITE") {
			return c, "", errAdmin
		}
		count, grant = 5, c.Op == "grant" && r.AllowGrant || c.Op == "revoke" && r.AllowRevoke
		confirm += ":" + c.Principal + ":" + c.Action
	case "create_namespace", "modify_namespace", "drop_namespace":
		if !listed(r.AllowedNamespaces, cfg.Namespace) || cfg.Namespace == "default" {
			return c, "", errAdmin
		}
		target, confirm = "@namespace", "namespace:"+cfg.Namespace
		count, grant = 2, r.AllowDropNamespace
		if c.Op != "drop_namespace" {
			if strings.TrimSpace(c.Description) == "" || len(c.Description) > 256 {
				return c, "", errAdmin
			}
			count, grant = 3, c.Op == "create_namespace" && r.AllowCreateNamespace || c.Op == "modify_namespace" && r.AllowModifyNamespace
		}
	case "set_balancer", "set_normalizer":
		if !listed(r.AllowedClusters, cfg.ClusterID) || c.Enabled == nil {
			return c, "", errAdmin
		}
		target, confirm = "@cluster", "cluster:"+cfg.ClusterID
		grant = c.Op == "set_balancer" && r.AllowSetBalancer || c.Op == "set_normalizer" && r.AllowSetNormalizer
	default:
		return c, "", errAdmin
	}
	if target == c.Table && (!api.ValidHBaseTable(c.Table) || !listed(r.AllowedTables, c.Table) || len(c.Table) > 50) {
		return c, "", errAdmin
	}
	// Every branch requires all of its fields. An additional field, even a zero
	// value, must not be silently ignored or change the operation's scope.
	if len(fields) != count || c.Confirm != confirm || len(cfg.Namespace) > 50 {
		return c, "", errAdmin
	}
	if !grant {
		return c, "", &denial{"HBaseAdmin", "未授权管理操作：" + c.Op}
	}
	return c, target, nil
}

type adminState struct {
	Digest   string   `json:"digest"`
	Families []string `json:"families,omitempty"`
}

func (s adminState) validate(c adminCommand, r api.HBaseRules) error {
	if b, err := hex.DecodeString(s.Digest); err != nil || len(b) != 32 {
		return errGateway
	}
	if c.Table == "" {
		return nil
	}
	if len(s.Families) == 0 || len(s.Families) > 1000 {
		return errGateway
	}
	if c.Family != "" {
		if !slices.Contains(s.Families, c.Family) || (c.Op == "drop_family" && len(s.Families) < 2) {
			return errors.New("目标列族不存在或为最后一个列族")
		}
	} else {
		for _, f := range s.Families {
			if !listed(r.AllowedFamilies, f) {
				return &denial{"HBaseAllowedFamilies", "整表操作需要授权所有现有列族"}
			}
		}
	}
	return nil
}

func ProbeAdmin(ctx context.Context, c *api.HBaseConnectionConfig) error {
	_, err := withSocket(ctx, c, func(context.Context, net.Conn) (struct{}, error) { return struct{}{}, nil })
	return err
}

func reviewAdmin(ctx context.Context, r *api.CheckRequest, dispatch dispatchChange) (*api.Record, error) {
	cfg := r.Source.Connection.HBase
	if r.CommandCount > 1 {
		return nil, errAdmin
	}
	cmd, target, err := parseAdmin(r.Sql, cfg, r.RuleSet.HBaseRules)
	if err != nil {
		return nil, err
	}
	return withSocket(ctx, cfg, func(ctx context.Context, conn net.Conn) (*api.Record, error) {
		var state adminState
		if writeFrame(conn, cmd) != nil || readFrame(conn, &state) != nil {
			return nil, errors.New("HBase 无法取得管理对象证据，请核对状态、权限及网关操作白名单")
		}
		if err := state.validate(cmd, r.RuleSet.HBaseRules); err != nil {
			return nil, err
		}
		evidence, err := json.Marshal(struct {
			Cluster, Namespace, Target, Operation string
			State                                 adminState
		}{cfg.ClusterID, cfg.Namespace, cmd.Confirm, cmd.Op, state})
		if err != nil {
			return nil, err
		}
		rec := &api.Record{Sql: r.Sql, Schema: r.Schema, Table: target, AffectRows: 1, Findings: []api.Finding{{RuleID: "HBaseTarget", Version: "2", Status: "PASS", Category: "change", Evidence: evidence}}}
		if dispatch != nil {
			err = dispatch(ctx, rec, func() error {
				var receipt struct {
					Applied bool `json:"applied"`
				}
				if writeFrame(conn, map[string]string{"commit": state.Digest}) != nil || readFrame(conn, &receipt) != nil || !receipt.Applied {
					return errGateway
				}
				return nil
			})
		}
		return rec, err
	})
}
