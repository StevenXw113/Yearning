package osc

import (
	"engine/api"
	"errors"
	"regexp"
	"strings"
)

var alterStmt = regexp.MustCompile("(?is)^alter\\s+table\\s+(?:`([\\w$]+)`|([\\w$]+))\\s+(.+)$")

func Plan(req *api.OSCRequest) (string, string, error) {
	if req == nil || req.Version != api.DataSourceContractVersion || req.Execution == nil || req.Execution.Order == nil || req.Execution.Source == nil {
		return "", "", errors.New("OSC 请求不完整")
	}
	order, src := req.Execution.Order, req.Execution.Source
	if src.Kind != "mysql" || order.Type != 0 || order.SourceId != src.SourceID || req.JobID != order.WorkId || order.DataBase == "" {
		return "", "", errors.New("OSC 仅支持匹配的 MySQL DDL 工单")
	}
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(order.Sql), ";"))
	match := alterStmt.FindStringSubmatch(text)
	if match == nil || !safeOSCAlter(strings.TrimSpace(match[3])) {
		return "", "", errors.New("OSC 仅支持单条安全的 ALTER TABLE 列及索引变更")
	}
	return match[1] + match[2], strings.TrimSpace(match[3]), nil
}
