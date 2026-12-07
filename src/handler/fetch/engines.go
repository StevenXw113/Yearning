package fetch

import (
	"net/http"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/dbengine"
	"engine/api"
	"github.com/cookieY/yee"
)

// FetchEngines exposes the shared catalog through the authenticated fetch API.
func FetchEngines(c yee.Context) error {
	type descriptor struct {
		api.EngineDescriptor
		OnlineSchemaChange bool     `json:"online_schema_change"`
		ObjectTabs         []string `json:"object_tabs"`
		Explain            bool     `json:"explain"`
	}
	var engines []descriptor
	for _, engine := range api.Engines() {
		adapter := dbengine.For(engine.DBType)
		engines = append(engines, descriptor{engine, adapter.Policy().OnlineSchemaChange, adapter.ObjectTabs(), adapter.Policy().Query == dbengine.FlavorSQL})
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(engines))
}
