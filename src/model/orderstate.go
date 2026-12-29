package model

// 工单状态机常量（core_sql_orders.status）。
//
// 与前端 front/src/types/contracts.generated.ts 的 OrderState 枚举一一对应，契约由
// src/archguard 的测试锁死：改动后运行 go generate ./tools/contracts。
// 放在 model 包（最底层）：audit → flow 已有依赖，常量放 audit 会让
// flow 反向引用成环；所有按状态操作工单的包统一引用此处，禁止裸值。
const (
	OrderStatusRejected  = 0 // 已驳回（前端 OrderState.REJECT）
	OrderStatusFinished  = 1 // 完成（SUCCESS）
	OrderStatusAuditing  = 2 // 审核中（AUDIT）
	OrderStatusExecuting = 3 // 执行中（PROCESS）
	OrderStatusFailed    = 4 // 失败（ERROR）
	OrderStatusWaiting   = 5 // 待执行（WAIT）
	OrderStatusUndo      = 6 // 已撤销（Undo；7 Terminate 为前端预留，后端未使用）
)

// OrderTerminalStatuses 终态集合：归档等批量操作只允许触碰这些状态。
var OrderTerminalStatuses = []int{OrderStatusRejected, OrderStatusFinished, OrderStatusFailed, OrderStatusUndo}

// Keep failed/rejected predecessors visible until no successor can still run.
const NoActiveBatch = `(batch_id = '' OR NOT EXISTS (SELECT 1 FROM core_sql_orders active WHERE active.batch_id = core_sql_orders.batch_id AND active.status IN (2,3,5)))`

// Never archive or permanently remove work that the queue may still resume.
var OrderProtectedQueueStates = []string{"queued", "sequenced", "claimed", "running", "unknown", "cancelling", "blocked"}
