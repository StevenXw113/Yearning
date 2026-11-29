package engine

import "errors"

// CheckExecutionRetry requires positive evidence that no command was started.
// Legacy, missing and uncertain results must be reconciled before another dispatch.
func CheckExecutionRetry(states []string) error {
	if len(states) == 0 {
		return errors.New("非 MySQL 工单没有未开始执行的记录，禁止重试或跳过，请人工核对执行结果")
	}
	for _, state := range states {
		if state != "not_started" {
			return errors.New("非 MySQL 工单可能已经写入，仅全部记录为 not_started 时允许重试或跳过，请人工核对执行结果")
		}
	}
	return nil
}
