package personal

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"context"
	"github.com/cookieY/yee"
	"net/http"
	"strconv"
	"strings"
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
		audit, err := checkQuerySide(source, r.Database, r.SQL)
		if err != nil {
			saveQueryRecord(approval, "EXPLAIN "+r.SQL, source.Source, r.Database, 0, err.Error())
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		detail, err := adapter.InspectObject(ctx, source, r)
		if err != nil {
			saveQueryRecord(approval, "EXPLAIN "+r.SQL, source.Source, r.Database, int(time.Since(start).Milliseconds()), err.Error())
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		saveQueryRecord(approval, "EXPLAIN "+r.SQL, source.Source, r.Database, int(time.Since(start).Milliseconds()), audit)
		return c.JSON(http.StatusOK, common.SuccessPayload(detail))
	}
	detail, err := adapter.InspectObject(ctx, source, r)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if detail.Command == "" {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("该引擎不支持值预览"))
	}
	audit, err := checkQuerySide(source, r.Database, detail.Command)
	if err != nil {
		saveQueryRecord(approval, detail.Command, source.Source, r.Database, 0, err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	budget, err := loadRedisQueryBudget()
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if budget.MaxRows > 100 {
		budget.MaxRows = 100
	}
	if budget.MaxBytes > 256<<10 {
		budget.MaxBytes = 256 << 10
	}
	var client model.RedisConn
	defer func() {
		if client != nil {
			client.Close()
		}
	}()
	getClient := func(ctx context.Context, db int) (model.RedisConn, error) {
		client, err = source.ConnectRedisContext(ctx, db)
		return client, err
	}
	result, err := runRedisCommandWithContextBudget(getClient, r.Database, detail.Command, source.InsulateWordList, budget)
	if err != nil {
		saveQueryRecord(approval, detail.Command, source.Source, r.Database, int(time.Since(start).Milliseconds()), err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	page := redisQueryResponse(result, detail.Command, false, 0, audit)
	detail.Rows = result.Data
	if detail.Rows == nil {
		detail.Rows = []map[string]any{}
	}
	if page.ScanPage {
		detail.Cursor = page.Cursor
		detail.More = page.HasMore
	}
	if strings.HasPrefix(detail.Command, "LRANGE ") && len(result.Data) == 50 {
		offset, _ := strconv.ParseUint(r.Cursor, 10, 32)
		detail.Cursor = strconv.FormatUint(offset+50, 10)
		detail.More = true
	}
	if strings.HasPrefix(detail.Command, "GETRANGE ") {
		length, lenErr := client.StrLen(ctx, r.Object).Result()
		if lenErr == nil {
			offset, _ := strconv.ParseInt(r.Cursor, 10, 64)
			detail.More = offset+4096 < length
			if detail.More {
				detail.Cursor = strconv.FormatInt(offset+4096, 10)
			}
		}
	}
	if strings.HasPrefix(detail.Command, "XRANGE ") && len(result.Data) == 50 && result.NextCursor != "" {
		detail.Cursor = result.NextCursor
		detail.More = true
	}
	saveQueryRecord(approval, detail.Command, source.Source, r.Database, int(time.Since(start).Milliseconds()), audit)
	return c.JSON(http.StatusOK, common.SuccessPayload(detail))
}
