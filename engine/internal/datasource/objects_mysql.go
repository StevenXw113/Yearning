package datasource

import (
	"context"
	model "engine/internal/sourceconn"
	"fmt"
	"regexp"
	"strconv"
)

func (sqlEngine) ObjectTabs() []string {
	return []string{"fields", "indexes", "definition", "constraints", "overview"}
}
func (dorisEngine) ObjectTabs() []string {
	return []string{"fields", "indexes", "definition", "partitions", "properties"}
}

func (e sqlEngine) InspectObject(ctx context.Context, src *model.CoreDataSource, r ObjectRequest) (*ObjectDetail, error) {
	if err := objectSupported(e, r); err != nil {
		return nil, err
	}
	if r.Tab == "fields" || r.Tab == "indexes" {
		return objectStructure(ctx, e, src, r)
	}
	if r.Tab == "plan" {
		return inspectPlan(ctx, e, src, r)
	}
	db, err := sqlConnect(src, e.DBType())
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	db = db.WithContext(ctx)
	qualified := fmt.Sprintf("`%s`.`%s`", EscapeIdentifier(r.Database), EscapeIdentifier(r.Object))
	switch r.Tab {
	case "definition":
		detail, err := objectQuery(db, "SHOW CREATE TABLE "+qualified)
		if err != nil {
			return nil, err
		}
		return objectDefinition(detail)
	case "constraints":
		return objectQuery(db, `SELECT tc.CONSTRAINT_NAME AS name, tc.CONSTRAINT_TYPE AS type,
 k.COLUMN_NAME AS column_name, k.REFERENCED_TABLE_SCHEMA AS referenced_schema,
 k.REFERENCED_TABLE_NAME AS referenced_table, k.REFERENCED_COLUMN_NAME AS referenced_column,
 cc.CHECK_CLAUSE AS expression, rc.UPDATE_RULE AS on_update, rc.DELETE_RULE AS on_delete
 FROM information_schema.TABLE_CONSTRAINTS tc
 LEFT JOIN information_schema.KEY_COLUMN_USAGE k ON k.CONSTRAINT_SCHEMA=tc.CONSTRAINT_SCHEMA AND k.TABLE_NAME=tc.TABLE_NAME AND k.CONSTRAINT_NAME=tc.CONSTRAINT_NAME
 LEFT JOIN information_schema.CHECK_CONSTRAINTS cc ON cc.CONSTRAINT_SCHEMA=tc.CONSTRAINT_SCHEMA AND cc.CONSTRAINT_NAME=tc.CONSTRAINT_NAME
 LEFT JOIN information_schema.REFERENTIAL_CONSTRAINTS rc ON rc.CONSTRAINT_SCHEMA=tc.CONSTRAINT_SCHEMA AND rc.TABLE_NAME=tc.TABLE_NAME AND rc.CONSTRAINT_NAME=tc.CONSTRAINT_NAME
 WHERE tc.TABLE_SCHEMA=? AND tc.TABLE_NAME=? ORDER BY tc.CONSTRAINT_NAME,k.ORDINAL_POSITION`, r.Database, r.Object)
	case "overview":
		return objectQuery(db, `SELECT TABLE_TYPE AS object_type, ENGINE AS engine, TABLE_ROWS AS estimated_rows,
 DATA_LENGTH AS data_bytes, INDEX_LENGTH AS index_bytes, TABLE_COLLATION AS collation,
 CREATE_TIME AS created_at, UPDATE_TIME AS updated_at, TABLE_COMMENT AS comment
 FROM information_schema.TABLES WHERE TABLE_SCHEMA=? AND TABLE_NAME=?`, r.Database, r.Object)
	}
	return nil, fmt.Errorf("不支持的信息类型: %s", r.Tab)
}

func (e dorisEngine) InspectObject(ctx context.Context, src *model.CoreDataSource, r ObjectRequest) (*ObjectDetail, error) {
	if err := objectSupported(e, r); err != nil {
		return nil, err
	}
	if r.Tab == "fields" || r.Tab == "indexes" {
		return objectStructure(ctx, e, src, r)
	}
	if r.Tab == "plan" {
		return inspectPlan(ctx, e, src, r)
	}
	db, err := sqlConnect(src, e.DBType())
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	db = db.WithContext(ctx)
	qualified := fmt.Sprintf("`%s`.`%s`", EscapeIdentifier(r.Database), EscapeIdentifier(r.Object))
	if r.Tab == "partitions" {
		return objectQuery(db, "SHOW PARTITIONS FROM "+qualified)
	}
	detail, err := objectQuery(db, "SHOW CREATE TABLE "+qualified)
	if err != nil {
		return nil, err
	}
	detail, err = objectDefinition(detail)
	if err != nil || r.Tab == "definition" {
		return detail, err
	}
	return dorisProperties(detail.Text), nil
}

var dorisPropertyPair = regexp.MustCompile(`"((?:\\.|[^"\\])*)"\s*=\s*"((?:\\.|[^"\\])*)"`)
var dorisPropertiesBlock = regexp.MustCompile(`(?im)^\s*PROPERTIES\s*\(`)

func dorisProperties(definition string) *ObjectDetail {
	detail := &ObjectDetail{Rows: []map[string]any{}}
	block := dorisPropertiesBlock.FindStringIndex(definition)
	if block == nil {
		return detail
	}
	for _, pair := range dorisPropertyPair.FindAllStringSubmatch(definition[block[1]:], -1) {
		key, err := strconv.Unquote(`"` + pair[1] + `"`)
		if err != nil {
			key = pair[1]
		}
		value, err := strconv.Unquote(`"` + pair[2] + `"`)
		if err != nil {
			value = pair[2]
		}
		detail.Rows = append(detail.Rows, map[string]any{"property": key, "value": value})
	}
	return detail
}
