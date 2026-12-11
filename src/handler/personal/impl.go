package personal

import (
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/metrics"
	"engine/api"
	"log/slog"
	"time"
)

type QueryDeal struct {
	Ref struct {
		Type     int    `msgpack:"type"`
		Sql      string `msgpack:"sql"`
		Schema   string `msgpack:"schema"`
		SourceId string `json:"source_id"`
	}
}
type Query = api.QueryResult

func recordQueryExecution(dbType int, start time.Time, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	}
	kind := calls.DataSourceKind(dbType)
	elapsed := time.Since(start)
	metrics.QueryExecutionsTotal.With(kind, result).Inc()
	metrics.QueryExecutionDuration.Observe(elapsed)
	if err != nil {
		slog.Warn("query_execution_completed", "engine", kind, "result", result, "duration_ms", elapsed.Milliseconds())
	} else {
		slog.Info("query_execution_completed", "engine", kind, "result", result, "duration_ms", elapsed.Milliseconds())
	}
}
