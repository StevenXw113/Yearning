package dbengine

import (
	"errors"
	"slices"

	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"engine/api"
)

// Change identifies the permission boundary separately from the user-facing category.
type Change struct {
	Type int `json:"type"`
	model.ChangeSummary
}

// ClassifyChange never replaces engine review or approval. Only a stored source
// can select the dialect, HBase profile and supported permission types.
func ClassifyChange(src *model.CoreDataSource, text string) (Change, error) {
	if src == nil {
		return Change{}, errors.New("数据源为空")
	}
	desc, ok := api.EngineByDBType(src.DBType)
	if !ok || !desc.Execute {
		return Change{}, errors.New("数据源不支持变更")
	}
	change, err := For(src.DBType).classifyChange(src, text)
	change.ChangeEngine = desc.Name
	if err != nil {
		return Change{}, err
	}
	if !slices.Contains(desc.ChangeTypes, int32(change.Type)) || change.ChangeOperation == "" {
		return Change{}, errors.New("无法识别变更类型")
	}
	if change.ChangeCategory == "" {
		change.ChangeCategory = "DATA"
		if change.Type == vars.DDL {
			change.ChangeCategory = "SCHEMA"
		}
	}
	return change, nil
}

func validateChangeType(e ChangeValidator, src *model.CoreDataSource, text string, orderType int) error {
	change, err := e.classifyChange(src, text)
	if err != nil {
		return err
	}
	return change.checkType(orderType)
}

func (c Change) checkType(expected int) error {
	if expected != c.Type {
		return errors.New("变更内容与工单 DDL/DML 类型不一致，请重新检测")
	}
	return nil
}

// BindChange discards any display fields supplied by the client. Never silently
// switch the permission type that was checked by the calling submission path.
func BindChange(order *model.CoreSqlOrder, src *model.CoreDataSource) error {
	change, err := ClassifyChange(src, order.SQL)
	if err != nil {
		return err
	}
	if err := change.checkType(order.Type); err != nil {
		return err
	}
	order.ChangeSummary = change.ChangeSummary
	return nil
}
