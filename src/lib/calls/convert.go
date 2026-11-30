package calls

import (
	"Yearning-go/src/model"

	"engine/api"
)

// DataSourceKind 将数据源 DBType 映射为引擎方言标识。
// Yearning 约定：0=mysql、1=postgres、2=mongodb、3=redis、4=doris。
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
