package common

import "Yearning-go/src/lib/dbengine"

type PageList[T any] struct {
	Current  int    ` json:"current"`
	PageSize int    `json:"pageSize"`
	Expr     Search `json:"expr"`
	Page     int64  `json:"page"`
	Data     T      `json:"data"`
	startAt  int
	endAt    int
	sel      string
	order    string
}

type Search struct {
	RiskLevel    int      `json:"risk_level"`
	ChangeEngine string   `json:"change_engine"`
	Picker       []string `json:"picker"`
	Valve        bool     `json:"valve"`
	Text         string   `json:"text"`
	Explain      string   `json:"explain"`
	WorkId       string   `json:"work_id"`
	Type         int      `json:"type"`
	Status       int      `json:"status"`
	IDC          string   `json:"idc"`
	Source       string   `json:"source"`
	Username     string   `json:"username"`
	Dept         string   `json:"dept"`
	RealName     string   `json:"real_name"`
	Rule         string   `json:"rule"`
	Email        string   `json:"email"`
	IP           string   `json:"ip"`
	IsQuery      int      `json:"is_query"`
}

// Old clients must not silently submit placeholder SQL as an executable change.
const ExampleSubmissionDisabled = "已取消示例工单，请填写完整变更内容后重新检测并提交"

type SQLTest struct {
	AutoDetect    bool   `json:"auto_detect"`
	LegacyExample bool   `json:"needs_dba_input"`
	SourceId      string `json:"source_id"`
	SQL           string `json:"sql"`
	Database      string `json:"data_base"`
	Kind          int    `json:"kind"`
	WorkId        string `json:"work_id"`
}

type QueryOrder struct {
	SourceId string `json:"source_id"`
	Export   uint   `json:"export"`
	Text     string `json:"text"`
	WorkId   string `json:"work_id"`
	Tp       string `json:"tp"`
}

type FieldInfo = dbengine.FieldInfo

type IndexInfo = dbengine.IndexInfo

type Resp struct {
	Payload interface{} `json:"payload"`
	Code    int         `json:"code"`
	Text    string      `json:"text"`
}

const (
	Pong = "pong"
)
