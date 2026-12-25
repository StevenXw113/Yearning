package user

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"errors"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"time"
)

type directorySearch struct {
	Current int `json:"current"`
	Size    int `json:"pageSize"`
	Expr    struct {
		Keyword string `json:"keyword"`
		Status  string `json:"status"`
		Role    string `json:"role"`
	} `json:"expr"`
}

type member struct {
	ID          uint       `json:"id"`
	Username    string     `json:"username"`
	RealName    string     `json:"real_name"`
	Department  string     `json:"department"`
	Email       string     `json:"email"`
	Disabled    bool       `json:"disabled"`
	SSOUserID   string     `gorm:"column:sso_user_id" json:"sso_user_id"`
	LoginName   string     `json:"login_name"`
	LastLoginAt *time.Time `json:"last_login_at"`
	Roles       []string   `gorm:"-" json:"roles"`
}
type directoryPage struct {
	Data   []member         `json:"data"`
	Total  int64            `json:"page"`
	Counts map[string]int64 `json:"counts"`
}

func ListMembers(c yee.Context) error {
	var input directorySearch
	if c.Bind(&input) != nil {
		return c.JSON(200, common.ERR_COMMON_TEXT_MESSAGE("请核对查询条件"))
	}
	result, err := listMembers(model.DB(), input)
	if err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(200, common.SuccessPayload(result))
}

func listMembers(db *gorm.DB, input directorySearch) (directoryPage, error) {
	var result directoryPage
	if input.Current < 1 {
		input.Current = 1
	}
	if input.Size <= 0 || input.Size > 100 {
		input.Size = 20
	}
	e := input.Expr
	q := db.Model(&model.CoreMember{})
	if k := strings.TrimSpace(e.Keyword); k != "" {
		like := "%" + k + "%"
		q = q.Where("(login_name LIKE ? OR real_name LIKE ? OR sso_user_id LIKE ? OR department LIKE ?)", like, like, like, like)
	}
	if e.Role != "" && e.Role != permission.Tester {
		if !permission.ValidRole(e.Role) {
			return result, errors.New("无效角色")
		}
		exists := "EXISTS (SELECT 1 FROM core_member_roles r WHERE r.member_id=core_members.id AND BINARY r.role=?)"
		q = q.Where(exists, e.Role)
	}
	var stats struct{ Total, Disabled int64 }
	if err := q.Session(&gorm.Session{}).Select("COUNT(*) AS total,COALESCE(SUM(disabled),0) AS disabled").Scan(&stats).Error; err != nil {
		return result, err
	}
	result.Counts = map[string]int64{"all": stats.Total, "active": stats.Total - stats.Disabled, "disabled": stats.Disabled}
	switch e.Status {
	case "active":
		q = q.Where("disabled=false")
	case "disabled":
		q = q.Where("disabled=true")
	default:
		e.Status = "all"
	}
	result.Total = result.Counts[e.Status]
	if err := q.Select("id, username, real_name, email, department, disabled, login_name, sso_user_id, last_login_at").Order("id DESC").Offset((input.Current - 1) * input.Size).Limit(input.Size).Find(&result.Data).Error; err != nil {
		return result, err
	}
	if len(result.Data) == 0 {
		return result, nil
	}
	members := map[uint]*member{}
	ids := make([]uint, 0, len(result.Data))
	for i := range result.Data {
		m := &result.Data[i]
		m.Roles = permission.DefaultRoles()
		members[m.ID] = m
		ids = append(ids, m.ID)
	}
	var rows []model.CoreMemberRole
	if err := db.Where("member_id IN ?", ids).Order("role").Find(&rows).Error; err != nil {
		return result, err
	}
	for _, row := range rows {
		m := members[row.MemberID]
		if permission.ValidRole(row.Role) && row.Role != permission.Tester {
			m.Roles = append(m.Roles, row.Role)
		}
	}
	return result, nil
}

func Principals(c yee.Context) error {
	db := model.DB()
	names, err := permission.NewPermissionService(db).Candidates(permission.SystemAdmin)
	if err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	var rows []struct {
		Username string `json:"username"`
		RealName string `json:"real_name"`
	}
	if err := db.Model(&model.CoreMember{}).Select("username,real_name").Where("username IN ?", names).Order("real_name").Find(&rows).Error; err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(200, common.SuccessPayload(rows))
}

func RoleEvents(c yee.Context) error {
	var rows []struct {
		ID        uint       `json:"id"`
		Member    string     `json:"member"`
		Actor     string     `json:"actor"`
		Reason    string     `json:"reason"`
		Before    model.JSON `json:"before"`
		After     model.JSON `json:"after"`
		CreatedAt time.Time  `json:"created_at"`
	}
	q := model.DB().Table("core_member_role_events AS e").Joins("JOIN core_members m ON e.member_id=m.id").Joins("LEFT JOIN core_members a ON a.username=e.actor")
	if key := c.QueryParam("user"); key != "" {
		q = q.Where("m.username=?", key)
	}
	if raw := c.QueryParam("before"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return c.String(400, "")
		}
		q = q.Where("e.id < ?", id)
	}
	if err := q.Select("e.id, CONCAT(m.real_name,' · ',COALESCE(NULLIF(m.sso_user_id,''),m.login_name)) AS member, COALESCE(CONCAT(a.real_name,' · ',COALESCE(NULLIF(a.sso_user_id,''),a.login_name)),e.actor) AS actor,e.reason,e.before,e.after,e.created_at").Order("e.id DESC").Limit(50).Scan(&rows).Error; err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(200, common.SuccessPayload(rows))
}
