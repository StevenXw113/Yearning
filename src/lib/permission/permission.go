package permission

import (
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"gorm.io/gorm"
	"slices"
)

// PermissionService 提供权限相关的服务
type PermissionService struct {
	db *gorm.DB
}

type Control struct {
	User     string
	Kind     int
	WorkId   string
	SourceId string
}

// NewPermissionService 创建一个新的权限服务实例
func NewPermissionService(db *gorm.DB) *PermissionService {
	return &PermissionService{db: db}
}

func IsSuperUser(user string) bool {
	return NewPermissionService(model.DB()).HasRole(user, SystemAdmin)
}
func (p *PermissionService) CanViewRecords(user string) bool { return p.HasRole(user, SystemAdmin) }
func (p *PermissionService) CanPrepareSQL(user string) bool  { return p.HasRole(user, SystemAdmin) }

// Equal 检查用户对资源的权限
func (service *PermissionService) Equal(control *Control) bool {
	if control == nil || control.User == "" || control.SourceId == "" {
		return false
	}
	permissions := service.CreatePermissionList(control.User)
	// 检查权限
	switch control.Kind {
	case vars.DDL:
		return slices.Contains(permissions.DDLSource, control.SourceId)
	case vars.DML:
		return slices.Contains(permissions.DMLSource, control.SourceId)
	case vars.QUERY:
		return slices.Contains(permissions.QuerySource, control.SourceId)
	}

	return false
}
