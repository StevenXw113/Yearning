package fetch

import (
	"net/http"

	"Yearning-go/src/handler/common"
	"engine/api"
	"github.com/cookieY/yee"
)

// FetchEngines exposes the shared catalog through the authenticated fetch API.
func FetchEngines(c yee.Context) error {
	return c.JSON(http.StatusOK, common.SuccessPayload(api.Engines()))
}
