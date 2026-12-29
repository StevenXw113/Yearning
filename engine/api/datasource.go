package api

// SourceOperation is versioned independently from legacy query preflight.
type SourceOperation string

const (
	SourceValidate        SourceOperation = "validate"
	SourceTest            SourceOperation = "test"
	SourceDatabases       SourceOperation = "databases"
	SourceCollections     SourceOperation = "collections"
	SourceTreeDatabases   SourceOperation = "tree_databases"
	SourceTreeCollections SourceOperation = "tree_collections"
	SourceFields          SourceOperation = "fields"
	SourceCatalogFields   SourceOperation = "catalog_fields"
	SourcePreview         SourceOperation = "preview"
	SourceIndexes         SourceOperation = "indexes"
	SourceAdvisor         SourceOperation = "advisor"
	SourceHighlight       SourceOperation = "highlight"
	SourceInspect         SourceOperation = "inspect"
)
const SourceKeyDetail SourceOperation = "key_detail"

const DataSourceContractVersion = 1

type SourceRequest struct {
	Actor        string          `json:"actor,omitempty"`
	RuleSet      *AuditRole      `json:"rule_set,omitempty"`
	Version      int             `json:"version"`
	Operation    SourceOperation `json:"operation"`
	Source       *DataSource     `json:"source"`
	Database     string          `json:"database,omitempty"`
	Object       string          `json:"object,omitempty"`
	Tables       []string        `json:"tables,omitempty"`
	HideExcluded bool            `json:"hide_excluded"`
	IsField      bool            `json:"is_field"`
	Inspect      ObjectRequest   `json:"inspect"`
}
type SourceReply struct {
	Audit       string              `json:"audit,omitempty"`
	KeyDetail   map[string]any      `json:"key_detail,omitempty"`
	Ok          bool                `json:"ok"`
	Error       string              `json:"error"`
	Names       []string            `json:"names,omitempty"`
	Nodes       []map[string]any    `json:"nodes,omitempty"`
	Fields      []FieldInfo         `json:"fields,omitempty"`
	Indexes     []IndexInfo         `json:"indexes,omitempty"`
	Suggestions []map[string]string `json:"suggestions,omitempty"`
	Detail      *ObjectDetail       `json:"detail,omitempty"`
}

func (r *SourceReply) GetError() string {
	if r == nil {
		return "empty datasource reply"
	}
	return r.Error
}

type FieldInfo struct {
	Field      string  `gorm:"Column:Field" json:"field"`
	Type       string  `gorm:"Column:Type" json:"type"`
	Collation  string  `gorm:"Column:Collation" json:"collation"`
	Null       string  `gorm:"Column:Null" json:"null"`
	Key        string  `gorm:"Column:Key" json:"key"`
	Default    *string `gorm:"Column:Default" json:"default"`
	Extra      string  `gorm:"Column:Extra" json:"extra"`
	Privileges string  `gorm:"Column:Privileges" json:"privileges"`
	Comment    string  `gorm:"Column:Comment" json:"comment"`
}

// IndexInfo 索引的一行（前端「索引」契约：一个索引多行）。
// gorm 列名与 MySQL SHOW INDEX 的输出对齐。
type IndexInfo struct {
	Table      string `gorm:"Column:Table"`
	NonUnique  int    `gorm:"Column:Non_unique"`
	IndexName  string `gorm:"Column:Key_name"`
	Seq        int    `gorm:"Column:Seq_in_index"`
	ColumnName string `gorm:"Column:Column_name"`
	IndexType  string `gorm:"Column:Index_type"`
}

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
	Command string           `json:"command,omitempty"`
}

// AdvisoryOnly applies to configurable checks, never to syntax, scope or hard limits.
func (s *DataSource) AdvisoryOnly() bool {
	return s != nil && s.TestAdvisory && !s.Production && s.SourceID != ""
}
