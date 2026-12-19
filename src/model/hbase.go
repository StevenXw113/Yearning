package model

import (
	"errors"

	"engine/api"
)

const DBTypeHBase = api.DBTypeHBase

// ValidateHBase applies the same source policy at save and dispatch time.
func (s *CoreDataSource) ValidateHBase() error {
	if s == nil || s.DBType != DBTypeHBase || s.Port != 0 || ProductionAuditRequired(s) || s.IsQuery != 1 || s.RuleId != 0 || s.EnvironmentTag != "test" {
		return errors.New("HBase 必须为 test 环境只读源，使用内置查询约束")
	}
	return (&api.DataSource{Connection: s.Connection, Production: s.IsProduction, Ip: s.IP, Port: int32(s.Port), Username: s.Username, Password: s.Password, Ca: s.CAFile, Cert: s.Cert, Key: s.KeyFile, AuthDb: s.AuthDatabase}).ValidateHBase()
}
