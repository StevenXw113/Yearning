// Package archguard 主程序的架构护栏测试（对齐引擎侧 internal/archguard 的思路）：
// 用测试锁死跨端契约与代码纪律，违反即 go test 失败，而不是上线后踩坑。
package archguard

import (
	"os"
	"strings"
	"testing"

	"Yearning-go/src/model"
)

// The generator test detects stale output. Pin the existing wire values separately
// so regenerating after an accidental renumbering cannot silently migrate data.
func TestOrderStateEnumContract(t *testing.T) {
	states := [...]int{model.OrderStatusRejected, model.OrderStatusFinished, model.OrderStatusAuditing, model.OrderStatusExecuting, model.OrderStatusFailed, model.OrderStatusWaiting, model.OrderStatusUndo}
	for value, got := range states {
		if got != value {
			t.Errorf("stored order status %d changed to %d", value, got)
		}
	}
	data, err := os.ReadFile("../../front/src/types/contracts.generated.ts")
	if err != nil {
		t.Fatal(err)
	}
	const wire = `export enum OrderState {
  REJECT = 0,
  SUCCESS = 1,
  AUDIT = 2,
  PROCESS = 3,
  ERROR = 4,
  WAIT = 5,
  Undo = 6,
  Terminate = 7,
}`
	if !strings.Contains(strings.ReplaceAll(string(data), "\r\n", "\n"), wire) {
		t.Fatal("published OrderState contract changed")
	}
}

// TestOrderTerminalStatusesMatchesEnum 终态集合必须全部落在契约状态区间内，
// 且不得包含非终态（审核/执行/等待）——归档白名单的安全底座。
func TestOrderTerminalStatusesMatchesEnum(t *testing.T) {
	allowed := map[int]bool{
		model.OrderStatusRejected: true, model.OrderStatusFinished: true,
		model.OrderStatusFailed: true, model.OrderStatusUndo: true,
	}
	for _, s := range model.OrderTerminalStatuses {
		if !allowed[s] {
			t.Errorf("OrderTerminalStatuses 含非终态 %d（会把进行中的工单归档/误杀）", s)
		}
		delete(allowed, s)
	}
	if len(allowed) != 0 || len(model.OrderTerminalStatuses) != 4 {
		t.Errorf("终态应为 4 个（驳回/完成/失败/撤销），实际 %v", model.OrderTerminalStatuses)
	}
}
