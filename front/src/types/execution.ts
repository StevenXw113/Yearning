export type ExecutionState =
  | 'not_started'
  | 'succeeded'
  | 'failed'
  | 'partial'
  | 'unknown'
  | 'rolled_back';
export type AffectUnit = 'row' | 'document' | 'key';

// 引擎按引擎类型统一填充执行状态与影响数量；这些字段为空的历史记录
// 展示时回退到旧的 state / affect_row。
export interface ExecutionRecord {
  sql_revision?: number;
  findings?: import('./index').AuditFinding[];
  plan?: unknown;
  sql: string;
  state: string;
  affect_row?: number;
  time?: string;
  error?: string;
  execution_state?: ExecutionState | '';
  affected?: number;
  affected_known?: boolean;
  affect_unit?: AffectUnit | '';
}

export interface RecoveryRecord {
  sql: string;
  recovery_plan?: string;
}
