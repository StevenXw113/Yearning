package permission

import (
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"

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

// CanViewRecords reads current account privileges so old sessions cannot retain revoked access.
func (service *PermissionService) CanViewRecords(user string) bool {
	if service == nil || service.db == nil || user == "" {
		return false
	}
	var account model.CoreAccount
	if err := service.db.Select("is_recorder").Where("username = ?", user).First(&account).Error; err != nil {
		return false
	}
	return account.IsRecorder == 1 || IsSuperUser(user)
}

// SuperUser 内置超级管理员用户名：始终拥有全部权限，与配置无关。
const SuperUser = "admin"

// superUsers 解析后的超管名单（惰性：首次调用 IsSuperUser 时从
// [General].SuperUsers 解析一次——配置进程内不热更，原子替换保并发读）。
// 不在 model.initConfig 里回调注入：permission 已依赖 model，反向调用成环。
var (
	superUsers     atomic.Value // map[string]struct{}
	superUsersOnce sync.Once
)

func superUserSet() map[string]struct{} {
	superUsersOnce.Do(func() {
		list := map[string]struct{}{SuperUser: {}}
		for _, name := range strings.Split(model.C.General.SuperUsers, ",") {
			if name = strings.TrimSpace(name); name != "" {
				list[name] = struct{}{}
			}
		}
		superUsers.Store(list)
	})
	v, _ := superUsers.Load().(map[string]struct{})
	return v
}

// IsSuperUser 判断是否为超级管理员：内置 admin + [General].SuperUsers 配置名单。
// 此前硬编码单账号 admin，多管理员/管理分层无法表达。
func IsSuperUser(user string) bool {
	_, found := superUserSet()[user]
	return found
}

// CreatePermissionListFromGroups 从组ID列表创建一个合并的权限列表
func (service *PermissionService) CreatePermissionListFromGroups(groupIDs []string) *model.PermissionList {
	combinedPermissions := new(model.PermissionList)
	if service == nil || service.db == nil {
		return combinedPermissions
	}

	for _, groupID := range groupIDs {
		var coreRoleGroup model.CoreRoleGroup
		var permissions model.PermissionList

		// 查询数据库中的角色组
		if err := service.db.Where("group_id = ?", groupID).First(&coreRoleGroup).Error; err != nil {
			slog.Warn("permission_read_failed", "stage", "role_group")
			return new(model.PermissionList)
		}

		// 将权限数据解码到权限列表中
		if err := coreRoleGroup.Permissions.UnmarshalToJSON(&permissions); err != nil {
			slog.Warn("permission_read_failed", "stage", "role_json")
			return new(model.PermissionList)
		}

		// 合并权限列表
		appendPermissions(combinedPermissions, &permissions)
	}

	// 去除重复的权限
	removeDuplicatePermissions(combinedPermissions)

	return combinedPermissions
}

// InvalidateAll is retained for existing write callers. Permission reads now use
// the database directly so committed revocations also apply across instances.
func InvalidateAll() {}

// loadPermissionList 实际查库组装权限列表（原 CreatePermissionList 主体）。
func (service *PermissionService) loadPermissionList(user string) *model.PermissionList {
	if service == nil || service.db == nil || user == "" {
		return new(model.PermissionList)
	}
	if IsSuperUser(user) {
		var ids []string
		if err := service.db.Model(model.CoreDataSource{}).Pluck("source_id", &ids).Error; err != nil {
			slog.Warn("permission_read_failed", "stage", "sources")
			return new(model.PermissionList)
		}
		return &model.PermissionList{DDLSource: ids, DMLSource: ids, QuerySource: ids, DBAApproval: true}
	}
	var grained model.CoreGrained
	var roleGroups []string
	// 查询数据库中的精细权限
	if err := service.db.Model(model.CoreGrained{}).Where("username = ?", user).First(&grained).Error; err != nil {
		slog.Warn("permission_read_failed", "stage", "user_groups")
		return new(model.PermissionList)
	}
	// 解码组信息
	if err := grained.Group.UnmarshalToJSON(&roleGroups); err != nil {
		slog.Warn("permission_read_failed", "stage", "user_json")
		return new(model.PermissionList)
	}
	return service.CreatePermissionListFromGroups(roleGroups)
}

// CreatePermissionList reads current datasource grants without process-local caching.
func (service *PermissionService) CreatePermissionList(user string) *model.PermissionList {
	return service.loadPermissionList(user)
}

// CanApproveDBA uses administrator-controlled group grants, never profile fields.
func (service *PermissionService) CanApproveDBA(user string) bool {
	return user != "" && (IsSuperUser(user) || service.CreatePermissionList(user).DBAApproval)
}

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

// appendPermissions 将源权限列表中的权限追加到目标权限列表中
func appendPermissions(target, source *model.PermissionList) {
	target.DBAApproval = target.DBAApproval || source.DBAApproval
	target.DDLSource = append(target.DDLSource, source.DDLSource...)
	target.DMLSource = append(target.DMLSource, source.DMLSource...)
	target.QuerySource = append(target.QuerySource, source.QuerySource...)
}

// removeDuplicatePermissions 移除权限列表中的重复项
func removeDuplicatePermissions(permissionList *model.PermissionList) {
	permissionList.DDLSource = unique(permissionList.DDLSource)
	permissionList.DMLSource = unique(permissionList.DMLSource)
	permissionList.QuerySource = unique(permissionList.QuerySource)
}

// unique 保序去重
func unique(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
