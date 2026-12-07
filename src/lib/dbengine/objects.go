package dbengine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"Yearning-go/src/model"
	"gorm.io/gorm"
)

type ObjectRequest struct {
	SourceID string `json:"source_id"`
	Database string `json:"data_base"`
	Object   string `json:"object"`
	Tab      string `json:"tab"`
	SQL      string `json:"sql"`
	Cursor   string `json:"cursor"`
}

type ObjectDetail struct {
	Rows    []map[string]any `json:"rows"`
	Text    string           `json:"text,omitempty"`
	Sampled int              `json:"sampled,omitempty"`
	More    bool             `json:"more,omitempty"`
	Cursor  string           `json:"cursor,omitempty"`
	Command string           `json:"-"`
}

func objectRows(value any) (*ObjectDetail, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	detail := &ObjectDetail{Rows: []map[string]any{}}
	if string(encoded) != "null" {
		err = json.Unmarshal(encoded, &detail.Rows)
	}
	return detail, err
}

func objectStructure(ctx context.Context, e Engine, src *model.CoreDataSource, r ObjectRequest) (*ObjectDetail, error) {
	if r.Tab == "fields" {
		rows, err := e.TableFields(ctx, src, r.Database, r.Object)
		if err != nil {
			return nil, err
		}
		return objectRows(rows)
	}
	rows, err := e.TableIndexes(ctx, src, r.Database, r.Object)
	if err != nil {
		return nil, err
	}
	return objectRows(rows)
}

// Results are bounded independently of catalog size; business rows never pass here.
func objectQuery(db *gorm.DB, query string, args ...any) (*ObjectDetail, error) {
	rows, err := db.Raw(query, args...).Rows()
	if err != nil {
		return nil, err
	}
	return scanObjectRows(rows)
}

func scanObjectRows(rows *sql.Rows) (*ObjectDetail, error) {
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	detail := &ObjectDetail{Rows: []map[string]any{}}
	for rows.Next() {
		if len(detail.Rows) == 500 {
			detail.More = true
			break
		}
		values, pointers := make([]any, len(columns)), make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(columns))
		for i, k := range columns {
			if b, ok := values[i].([]byte); ok {
				values[i] = string(b)
			}
			row[k] = values[i]
		}
		detail.Rows = append(detail.Rows, row)
	}
	return detail, rows.Err()
}

func objectSupported(e Engine, r ObjectRequest) error {
	if !slices.Contains(e.ObjectTabs(), r.Tab) && !(r.Tab == "plan" && e.Policy().Query == FlavorSQL) {
		return errors.New("该引擎不支持此对象信息")
	}
	if r.Database == "" || (r.Tab != "plan" && r.Object == "") {
		return errors.New("请选择数据库和对象")
	}
	return nil
}

func (rejected) ObjectTabs() []string { return []string{} }
func (rejected) InspectObject(context.Context, *model.CoreDataSource, ObjectRequest) (*ObjectDetail, error) {
	return nil, errors.New("未注册的数据源类型")
}

func objectDefinition(detail *ObjectDetail) (*ObjectDetail, error) {
	if len(detail.Rows) == 0 {
		return nil, errors.New("对象不存在或无查看权限")
	}
	for key, value := range detail.Rows[0] {
		if strings.HasPrefix(strings.ToLower(key), "create ") {
			detail.Text = fmt.Sprint(value)
			detail.Rows = []map[string]any{}
			return detail, nil
		}
	}
	return nil, errors.New("数据源未返回对象定义")
}
