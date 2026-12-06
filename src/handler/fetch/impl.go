package fetch

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/cookieY/yee"
)

const ()

// checkSourcePerm 校验当前登录用户是否拥有该数据源的任意权限
func checkSourcePerm(c yee.Context, sourceId string) bool {
	user := new(factory.Token).JwtParse(c).Username
	return common.HasAnySourcePermission(user, sourceId)
}

// checkOrderPerm allows related users and authorized high-risk reviewers to view order details.
func checkOrderPerm(c yee.Context, workId string) bool {
	user := new(factory.Token).JwtParse(c).Username
	return common.CanViewOrder(workId, user)
}

// deny 数据源权限不足。ER_USER_NO_PERMISSION 文案里有两个 %s，
// 必须把用户名和数据源补进去，否则前端直接看到字面的 "user:%s没有该数据源(%s)权限"
func deny(c yee.Context, sourceId string) error {
	user := new(factory.Token).JwtParse(c).Username
	return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(
		fmt.Sprintf(i18n.DefaultLang.Load(i18n.ER_USER_NO_PERMISSION), user, sourceId)))
}

// denyOrder 与工单无关：文案不能说成「没有该数据源权限」，会把人往错误方向引
func denyOrder(c yee.Context) error {
	return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_NOT_RELATED)))
}

type userProfile struct {
	Department string `gorm:"type:varchar(50);" json:"department"`
	RealName   string `gorm:"type:varchar(50);" json:"real_name"`
	Username   string `gorm:"type:varchar(50);not null;index:user_idx" json:"username"`
	Email      string `gorm:"type:varchar(50);" json:"email"`
	MfaEnabled bool   `json:"mfa_enabled"`
}

type referOrder struct {
	Data model.CoreSqlOrder `json:"data"`
	SQLs string             `json:"sqls"`
	Tp   int                `json:"tp"`
}

type PageSizeRef struct {
	WorkId   string `json:"work_id"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
}

type _FetchBind struct {
	IDC      string             `json:"idc"`
	Tp       string             `json:"tp"`
	Source   string             `json:"source"`
	SourceId string             `json:"source_id"`
	DataBase string             `json:"data_base"`
	Table    string             `json:"table"`
	Rows     []common.FieldInfo `json:"rows"`
	Idx      []common.IndexInfo `json:"idx"`
	Hide     bool               `json:"hide"`
}

type advisorFrom struct {
	SourceID string   `json:"source_id"`
	Schema   string   `json:"data_base"`
	Tables   []string `json:"tables"`
	SQL      string   `json:"sql"`
	Desc     string   `json:"desc"`
	// Mongo 标记目标数据源是 MongoDB，用于挑选合适的提示词模板（不参与请求绑定）
	Mongo bool `json:"-"`
}

func (a *advisorFrom) Go() ([]string, error) {
	var source model.CoreDataSource
	if a.SourceID == "" {
		return nil, errors.New("数据源不存在或暂时不可用")
	}
	if err := model.DB().Where("source_id =?", a.SourceID).First(&source).Error; err != nil || source.SourceId == "" {
		return nil, errors.New("数据源不存在或暂时不可用")
	}
	adapter := dbengine.For(source.DBType)
	a.Mongo = adapter.Policy().DocumentModel
	return adapter.AdvisorTables(context.Background(), &source, a.Schema, a.Tables)
}

// FetchTableFieldsOrIndexes 通过公共引擎接口读取结构，保留现有前端契约。
func (u *_FetchBind) FetchTableFieldsOrIndexes() error {
	var source model.CoreDataSource
	if err := model.DB().Where("source_id =?", u.SourceId).First(&source).Error; err != nil {
		return err
	}
	adapter := dbengine.For(source.DBType)
	ctx := context.Background()
	fields, err := adapter.TableFields(ctx, &source, u.DataBase, u.Table)
	if err != nil {
		return err
	}
	indexes, err := adapter.TableIndexes(ctx, &source, u.DataBase, u.Table)
	if err != nil {
		return err
	}
	u.Rows = append([]common.FieldInfo{}, fields...)
	u.Idx = append([]common.IndexInfo{}, indexes...)
	return nil
}
