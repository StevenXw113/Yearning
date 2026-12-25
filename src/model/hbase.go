package model

import (
	"Yearning-go/src/engine"
	"encoding/json"
	"errors"

	"engine/api"
)

const DBTypeHBase = api.DBTypeHBase

// ValidateHBase applies the same source policy at save and dispatch time.
func (s *CoreDataSource) ValidateHBase() error {
	if s == nil || s.DBType != DBTypeHBase || s.Port != 0 || (s.EnvironmentTag != "test" && s.EnvironmentTag != "production") || s.IsProduction != (s.EnvironmentTag == "production") || ProductionAuditRequired(s) != s.IsProduction {
		return errors.New("HBase 仅允许 test 或启用强制审核的 production 环境，生产标志必须一致")
	}
	err := (&api.DataSource{Connection: s.Connection, Production: s.IsProduction, Ip: s.IP, Port: int32(s.Port), Username: s.Username, Password: s.Password, Ca: s.CAFile, Cert: s.Cert, Key: s.KeyFile, AuthDb: s.AuthDatabase}).ValidateHBase()
	if err != nil {
		return err
	}
	if s.Connection.HBase.Access == "" {
		if s.IsQuery != 1 {
			return errors.New("HBase 只读源禁止变更")
		}
	} else if s.IsQuery != 0 || s.RuleId <= 0 || (!TestChangeExempt(s) && s.FlowID <= 0) {
		return errors.New("HBase 变更源须使用专用规则集且禁止同时查询，生产变更还须配置审批流")
	}
	return nil
}

// HBaseRole is shared by import, save, binding and dispatch. A named policy
// must not silently degrade to the global/default profile.
func (r *CoreRules) HBaseRole() (*engine.AuditRole, error) {
	if r.Dialect != "hbase" || len(r.Definition) > 0 || (r.Scope != "" && r.Scope != "data_source") {
		return nil, errors.New("HBase 仅支持 hbase 方言的数据源规则集")
	}
	var role engine.AuditRole
	if err := json.Unmarshal(r.AuditRole, &role); err != nil {
		return nil, err
	}
	if role.HBaseRules == (api.HBaseRules{}) {
		return nil, errors.New("HBase 专用规则集至少需要一条生效规则")
	}
	return &role, nil
}
