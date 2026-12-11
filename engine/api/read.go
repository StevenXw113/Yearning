package api

// ReadRequest executes read-only commands. The actor and source are host-owned.
// This operation is never automatically replayed by the HTTP client.
type ReadRequest struct {
	Version int         `json:"version"`
	Actor   string      `json:"actor"`
	SQL     string      `json:"sql"`
	Schema  string      `json:"schema"`
	Source  *DataSource `json:"source"`
	RuleSet *AuditRole  `json:"rule_set"`
	Limit   uint64      `json:"limit"`
	Lang    string      `json:"lang"`
}
type QueryResult struct {
	Field      []map[string]any `json:"field" msgpack:"field"`
	Data       []map[string]any `json:"data" msgpack:"data"`
	NextCursor string           `json:"next_cursor,omitempty" msgpack:"-"`
}
type ReadReply struct {
	Ok        bool           `json:"ok"`
	Error     string         `json:"error"`
	Audit     string         `json:"audit"`
	Results   []*QueryResult `json:"results"`
	ScanPage  bool           `json:"scan_page"`
	Cursor    string         `json:"cursor"`
	HasMore   bool           `json:"has_more"`
	Truncated bool           `json:"truncated"`
}

func (r *ReadReply) GetError() string {
	if r == nil {
		return "empty query reply"
	}
	return r.Error
}
