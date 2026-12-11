package personal

import (
	"Yearning-go/src/lib/metrics"
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestQueryExecutionMetricsAndLogsExcludeSensitiveErrors(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	beforeOK := metrics.QueryExecutionsTotal.With("mysql", "ok").Value()
	beforeError := metrics.QueryExecutionsTotal.With("mysql", "error").Value()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Go(func() {
			recordQueryExecution(0, time.Now(), nil)
			recordQueryExecution(0, time.Now(), errors.New("password=SENTINEL SELECT * FROM secret"))
		})
	}
	wg.Wait()
	if metrics.QueryExecutionsTotal.With("mysql", "ok").Value()-beforeOK != 32 || metrics.QueryExecutionsTotal.With("mysql", "error").Value()-beforeError != 32 {
		t.Fatal("query outcomes not counted exactly once")
	}
	if strings.Contains(output.String(), "SENTINEL") || strings.Contains(output.String(), "SELECT") {
		t.Fatal("query log leaked driver content")
	}
	if strings.Count(output.String(), "query_execution_completed") != 64 {
		t.Fatal("query completion logs missing")
	}
}
