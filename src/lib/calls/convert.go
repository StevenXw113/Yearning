package calls

import (
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/model"
	"errors"

	"engine/api"
)

// DataSourceToAPI constructs an engine request from a persisted source only.
// An empty stored password is valid; an unreadable ciphertext must stop dispatch.
func DataSourceToAPI(source *model.CoreDataSource) (*api.DataSource, error) {
	if source == nil {
		return nil, errors.New("数据源为空")
	}
	descriptor, ok := api.EngineByDBType(source.DBType)
	if !ok {
		return nil, errors.New("未注册的数据源类型")
	}
	// Validate the common transport shape without opening a native connection.
	switch descriptor.Kind {
	case "hbase":
		if err := source.ValidateHBase(); err != nil {
			return nil, err
		}
	case "mongodb", "redis", "postgres":
		if err := source.Connection.Validate(descriptor.Kind); err != nil {
			return nil, err
		}
	default:
		if source.Connection != nil {
			return nil, errors.New("该数据源类型不支持 connection 配置")
		}
	}
	password := ""
	if source.Password != "" {
		password = enc.Decrypt(model.C.General.SecretKey, source.Password)
		if password == "" {
			return nil, errors.New("数据源口令解密失败，请检查 SECRET_KEY 是否一致")
		}
	}
	return &api.DataSource{
		ExcludeDbList: source.ExcludeDbList, InsulateWordList: source.InsulateWordList,
		Production: model.ProtectedSource(source), TestAdvisory: model.TestChangeExempt(source),
		SourceID: source.SourceId, Connection: source.Connection, Kind: descriptor.Kind,
		Ip: source.IP, Port: int32(source.Port), Username: source.Username, Password: password,
		Ca: source.CAFile, Cert: source.Cert, Key: source.KeyFile, AuthDb: source.AuthDatabase,
	}, nil
}

// DataSourceKind 将数据源 DBType 映射为引擎方言标识。
// Yearning 约定：0=mysql、1=postgres、2=mongodb、3=redis、4=doris、5=hbase。
// SQL 侧使用目标数据库的原生校验与项目规则；其他数据源使用专属规则。
// 其余类型返回 unknown，由引擎拒绝。
func DataSourceKind(dbType int) string {
	descriptor, ok := api.EngineByDBType(dbType)
	if !ok {
		return "unknown"
	}
	return descriptor.Kind
}

// OrderToAPI 将本地工单转为引擎 proto 工单。
func OrderToAPI(o *model.CoreSqlOrder) *api.Order {
	if o == nil {
		return nil
	}
	return &api.Order{
		WorkId:      o.WorkId,
		Username:    o.Username,
		Status:      uint32(o.Status),
		Type:        int32(o.Type),
		Backup:      uint32(o.Backup),
		Idc:         o.IDC,
		Source:      o.Source,
		SourceId:    o.SourceId,
		DataBase:    o.DataBase,
		Table:       o.Table,
		Date:        o.Date,
		Sql:         o.SQL,
		Text:        o.Text,
		Assigned:    o.Assigned,
		Delay:       o.Delay,
		RealName:    o.RealName,
		ExecuteTime: o.ExecuteTime,
		CurrentStep: int32(o.CurrentStep),
		OscInfo:     o.OSCInfo,
		File:        o.File,
	}
}
