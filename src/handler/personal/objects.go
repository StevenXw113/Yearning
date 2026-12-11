package personal

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"context"
	"github.com/cookieY/yee"
	"net/http"
	"time"
)

// Preview follows the query-page approval, audit, budgets and masking path.
func InspectSourceObject(c yee.Context, source *model.CoreDataSource, r dbengine.ObjectRequest) error {
	user := new(factory.Token).JwtParse(c).Username
	approval, ok := permitSourceQueryOrder(user, source.SourceId)
	if !ok {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("请先在数据查询页取得该数据源的查询权限"))
	}
	ctx, cancel := context.WithTimeout(c.Request().Context(), 15*time.Second)
	defer cancel()
	adapter := dbengine.For(source.DBType)
	start := time.Now()
	if r.Tab == "plan" {
		audit, err := checkQuerySide(ctx, source, r.Database, r.SQL)
		if err != nil {
			saveQueryRecord(approval, "EXPLAIN "+r.SQL, source.Source, r.Database, 0, err.Error())
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		detail, err := adapter.InspectObject(ctx, source, r)
		if err != nil {
			saveQueryRecord(approval, "EXPLAIN "+r.SQL, source.Source, r.Database, int(time.Since(start).Milliseconds()), err.Error())
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		if err := saveQueryRecord(approval, "EXPLAIN "+r.SQL, source.Source, r.Database, int(time.Since(start).Milliseconds()), audit); err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		return c.JSON(http.StatusOK, common.SuccessPayload(detail))
	}
	_, rules, err := factory.CheckDataSourceRuleSet(source)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	rep, err := dbengine.PreviewObject(ctx, source, r, user, engine.AuditRoleToAPI(rules))
	auditCommand := "PREVIEW " + r.Object
	if err != nil {
		saveQueryRecord(approval, auditCommand, source.Source, r.Database, int(time.Since(start).Milliseconds()), err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if rep.Detail == nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("预览未返回结果"))
	}
	if err := saveQueryRecord(approval, rep.Detail.Command, source.Source, r.Database, int(time.Since(start).Milliseconds()), rep.Audit); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(rep.Detail))
}
