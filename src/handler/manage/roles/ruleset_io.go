package roles

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/model"
	"engine/ruleset"
	"github.com/cookieY/yee"
)

func requestedRuleID(c yee.Context) (uint, error) {
	id, err := strconv.ParseUint(c.QueryParam("rule_id"), 10, 32)
	if err != nil || id == 0 {
		return 0, errors.New("rule_id 非法")
	}
	return uint(id), nil
}

func SuperRuleSetExport(c yee.Context) error {
	id, err := requestedRuleID(c)
	if err != nil {
		return ruleError(c, err)
	}
	row, err := loadRuleSetRecord(id)
	if err != nil {
		return ruleError(c, err)
	}
	def, err := ruleSetExportFromRule(row)
	if err != nil {
		return ruleError(c, err)
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(def))
}

func SuperRuleSetImport(c yee.Context) error {
	raw, err := readRuleJSON(c)
	if err != nil {
		return ruleError(c, err)
	}
	row, err := parseRuleSetImport(raw, c.QueryParam("target_dialect"))
	if err != nil {
		return ruleError(c, err)
	}
	row.Desc = c.QueryParam("desc")
	return createCustomPolicy(c, row, "导入规则集")
}

func readRuleJSON(c yee.Context) ([]byte, error) {
	return io.ReadAll(http.MaxBytesReader(c.Response(), c.Request().Body, 2<<20))
}

// An export contains only the definition. Import never restores the ID,
// version, default ownership or data-source bindings from the file.
func parseRuleSetImport(raw []byte, target string) (*model.CoreRules, error) {
	row := &model.CoreRules{Dialect: target, Scope: string(ruleset.ScopeDataSource), Definition: raw}
	if err := normalizeDataSourceRuleSet(row); err != nil {
		return nil, err
	}
	return row, nil
}
