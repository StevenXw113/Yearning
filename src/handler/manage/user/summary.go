package user

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"errors"

	"github.com/cookieY/yee"
	"gorm.io/gorm"
)

// Summary access intentionally excludes SQL, results and user identities.
type auditSummary struct {
	WorkID string `json:"work_id"`
	Date   string `json:"date"`
	Kind   string `json:"kind"`
}

func AuditSummary(c yee.Context) error {
	actor := new(factory.Token).JwtParse(c).Username
	rows, err := auditSummaries(model.DB(), actor)
	if err != nil {
		return c.JSON(200, common.ERR_COMMON_TEXT_MESSAGE("无权查看审计摘要或记录不可用"))
	}
	return c.JSON(200, common.SuccessPayload(rows))
}
func auditSummaries(db *gorm.DB, actor string) ([]auditSummary, error) {
	if !permission.NewPermissionService(db).HasRole(actor, permission.Auditor) {
		return nil, errors.New("无审计权限")
	}
	rows := []auditSummary{}
	changes := db.Model(&model.CoreSqlOrder{}).Select("work_id, date, '变更' AS kind").Order("id DESC").Limit(100)
	queries := db.Model(&model.CoreQueryRecord{}).Select("work_id, time AS date, '查询' AS kind").Order("id DESC").Limit(100)
	err := db.Raw("(?) UNION ALL (?) ORDER BY date DESC, work_id DESC LIMIT 100", changes, queries).Scan(&rows).Error
	return rows, err
}
