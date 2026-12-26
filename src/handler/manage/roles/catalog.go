package roles

import (
	"encoding/json"
	"fmt"
	"net/http"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"engine/api"
	"engine/ruleset"
	"github.com/cookieY/yee"
)

type catalogEntry struct {
	DBType int    `json:"db_type"`
	Name   string `json:"name"`
	ruleset.Manifest
}

// The engine registry is also the UI's type registry. A missing manifest is a
// configuration error, not a reason to silently hide a data source type.
func ruleCatalog() ([]catalogEntry, error) {
	engines := api.Engines()
	result := make([]catalogEntry, 0, len(engines))
	for _, e := range engines {
		m, err := ruleset.ManifestFor(ruleset.Dialect(e.Kind))
		if err != nil {
			return nil, err
		}
		entry := catalogEntry{DBType: e.DBType, Name: e.Name, Manifest: m}
		result = append(result, entry)
	}
	return result, nil
}

func SuperRuleCatalog(c yee.Context) error {
	catalog, err := ruleCatalog()
	if err != nil {
		return ruleError(c, err)
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(catalog))
}

// Validate the actual bytes (including duplicate keys) before canonicalizing.
// The empty rules array must never round-trip as JSON null.
func normalizeDataSourceRuleSet(row *model.CoreRules) error {
	def, err := ruleSetExportFromRule(row)
	if err != nil {
		return err
	}
	row.Definition, err = json.Marshal(def)
	return err
}

func ruleSetExportFromRule(row *model.CoreRules) (*ruleset.Definition, error) {
	if row == nil {
		return nil, fmt.Errorf("规则集不存在")
	}
	e, ok := api.EngineByKind(row.Dialect)
	if !ok || e.Kind != row.Dialect {
		return nil, fmt.Errorf("未知审核类型 %q", row.Dialect)
	}
	def, _, err := dbengine.ResolveDefinition(e.DBType, row)
	if err != nil {
		return nil, err
	}
	return def, nil
}
