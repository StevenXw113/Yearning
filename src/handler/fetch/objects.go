package fetch

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/handler/personal"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"context"
	"github.com/cookieY/yee"
	"net/http"
	"time"
)

func FetchObjectInfo(c yee.Context) error {
	var r dbengine.ObjectRequest
	if err := c.Bind(&r); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("对象请求格式错误"))
	}
	if r.SourceID == "" || !checkSourcePerm(c, r.SourceID) {
		return deny(c, r.SourceID)
	}
	var source model.CoreDataSource
	if err := model.DB().Where("source_id = ?", r.SourceID).First(&source).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("数据源不存在或不可用"))
	}
	if r.Tab == "preview" || r.Tab == "plan" {
		return personal.InspectSourceObject(c, &source, r)
	}
	ctx, cancel := context.WithTimeout(c.Request().Context(), 15*time.Second)
	defer cancel()
	detail, err := dbengine.For(source.DBType).InspectObject(ctx, &source, r)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(detail))
}
