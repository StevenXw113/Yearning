package metrics

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestLabeledCounter 同一 label 组合累加、不同组合独立计数。
func TestLabeledCounter(t *testing.T) {
	lc := newLabeledCounter("test_total", "type", "result")
	lc.With("dml", "success").Inc()
	lc.With("dml", "success").Add(2)
	lc.With("dml", "failed").Inc()
	if got := lc.With("dml", "success").Value(); got != 3 {
		t.Fatalf("dml/success 应为 3: %d", got)
	}
	if got := lc.With("dml", "failed").Value(); got != 1 {
		t.Fatalf("dml/failed 应为 1: %d", got)
	}
}

// TestLatencyRecorder 耗时记录：count/sum/max/last 的基本语义。
func TestLatencyRecorder(t *testing.T) {
	var l LatencyRecorder
	l.Observe(100 * time.Millisecond)
	l.Observe(300 * time.Millisecond)
	if l.Count() != 2 {
		t.Fatalf("count 应为 2: %d", l.Count())
	}
	if l.Sum() < 0.399 || l.Sum() > 0.401 {
		t.Fatalf("sum 应约 0.4: %f", l.Sum())
	}
	if l.Max() < 0.299 || l.Max() > 0.301 {
		t.Fatalf("max 应约 0.3: %f", l.Max())
	}
	if l.Last() < 0.299 || l.Last() > 0.301 {
		t.Fatalf("last 应约 0.3: %f", l.Last())
	}
}

// TestRenderPrometheus 输出骨架：每个声明的指标都有 HELP/TYPE/样本行，
// label 组合正确渲染且输出稳定（排序）。
func TestRenderPrometheus(t *testing.T) {
	before := OrdersTotal.With("dml", "success").Value()
	OrdersTotal.With("dml", "success").Add(7)
	OrdersTotal.With("dml", "failed").Inc()
	EngineRPCTotal.With("Exec", "ok").Add(5)
	EngineUnavailableTotal.Inc()
	OrderExecDuration.Observe(250 * time.Millisecond)

	out := RenderPrometheus()
	for _, want := range []string{
		`# TYPE yearning_orders_total counter`,
		fmt.Sprintf(`yearning_orders_total{type="dml",result="success"} %d`, before+7),
		`yearning_orders_total{type="dml",result="failed"}`,
		`yearning_engine_rpc_total{method="Exec",result="ok"}`,
		`yearning_engine_unavailable_total`,
		`yearning_order_exec_duration_seconds_count`,
		`yearning_order_exec_duration_seconds_sum`,
		`yearning_engine_healthy`,
		`yearning_process_uptime_seconds`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("输出缺少 %q:\n%s", want, out)
		}
	}
	for _, name := range []string{"yearning_orders_total", "yearning_engine_rpc_total"} {
		if strings.Count(out, "# TYPE "+name+" counter\n") != 1 || strings.Count(out, "# HELP "+name+" ") != 1 {
			t.Errorf("duplicate metric family declaration: %s", name)
		}
	}
}

func TestConcurrentCountersAndScrapes(t *testing.T) {
	lc := newLabeledCounter("test_total", "result")
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 32; i++ {
		wg.Go(func() {
			<-start
			for j := 0; j < 100; j++ {
				lc.With("ok").Inc()
				EngineRPCTotal.With("Query", "ok").Inc()
				_ = RenderPrometheus()
			}
		})
	}
	close(start)
	wg.Wait()
	if got := lc.With("ok").Value(); got != 3200 {
		t.Fatalf("concurrent increments lost: %d", got)
	}
}

func TestLatencyGaugesHaveMetadata(t *testing.T) {
	out := RenderPrometheus()
	for _, family := range []string{"yearning_order_exec_duration_seconds", "yearning_engine_rpc_duration_seconds", "yearning_http_request_duration_seconds", "yearning_query_execution_duration_seconds"} {
		for _, suffix := range []string{"_max", "_last"} {
			name := family + suffix
			if !strings.Contains(out, "# HELP "+name+" ") || !strings.Contains(out, "# TYPE "+name+" gauge\n") {
				t.Errorf("standalone duration gauge missing HELP/TYPE: %s", name)
			}
		}
	}
}
