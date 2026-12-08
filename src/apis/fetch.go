package apis

import (
	"Yearning-go/src/handler/assistant"
	"Yearning-go/src/handler/fetch"
	"github.com/cookieY/yee"
	"net/http"
)

func FetchResourceForGet(y yee.Context) (err error) {
	tp := y.Params("tp")
	switch tp {
	case "engines":
		return fetch.FetchEngines(y)
	case "userinfo":
		return fetch.FetchUserInfo(y)
	case "order_state":
		return fetch.FetchOrderState(y)
	case "detail":
		return fetch.FetchOrderDetailList(y)
	case "roll":
		return fetch.FetchOrderDetailRollSQL(y)
	case "timeline":
		return fetch.FetchAuditSteps(y)
	case "sql":
		return fetch.FetchSQLInfo(y)
	case "idc":
		return fetch.FetchIDC(y)
	case "source":
		return fetch.FetchSource(y)
	case "is_query":
		return fetch.FetchIsQueryAudit(y)
	case "query_status":
		return fetch.FetchQueryStatus(y)
	case "base":
		return fetch.FetchBase(y)
	case "highlight":
		return fetch.FetchHighLight(y)
	case "table":
		return fetch.FetchTable(y)
	case "fields":
		return fetch.FetchTableInfo(y)
	case "steps":
		return fetch.FetchStepsProfile(y)
	case "groups":
		return fetch.FetchUserGroups(y)
	case "comment":
		return fetch.FetchOrderComment(y)
	}
	return y.JSON(http.StatusOK, "Illegal")
}

func FetchResourceForPut(y yee.Context) (err error) {
	tp := y.Params("tp")
	switch tp {
	case "object":
		return fetch.FetchObjectInfo(y)
	case "test":
		return fetch.FetchSQLTest(y)
	case "merge":
		return fetch.FetchMergeDDL(y)
	case "advisor":
		return assistant.LegacyUnavailable(y)
	case "text2sql":
		return assistant.LegacyUnavailable(y)
	}
	return y.JSON(http.StatusOK, "Illegal")
}

func FetchResourceForPost(y yee.Context) (err error) {
	tp := y.Params("tp")
	switch tp {
	case "comment":
		return fetch.PostOrderComment(y)
	}
	return y.JSON(http.StatusOK, "Illegal")
}

func YearningFetchApis() yee.RestfulAPI {
	return yee.RestfulAPI{
		Post: FetchResourceForPost,
		Get:  FetchResourceForGet,
		Put:  FetchResourceForPut,
	}
}
