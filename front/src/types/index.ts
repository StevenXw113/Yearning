import type { AffectUnit } from './execution';

// 公共引用的type

export interface LoginRespPayload {
  token: string;
  real_name: string;
  rule: string;
  user: string;
  is_record: number;
}

export enum OrderState {
  REJECT = 0,
  SUCCESS,
  AUDIT,
  PROCESS,
  ERROR,
  WAIT,
  Undo,
  Terminate,
}

export enum QueryState {
  AUDIT = 1,
  PROCESS,
  DONE,
  REJECT,
}

export interface OrderTableData {
  queue_state?: string;
  queue_reason?: string;
  queue_actor?: string;
  queue_after?: string;
  queue_at?: number;
  work_id: string;
  username: string;
  text: string;
  backup: number;
  date: string;
  real_name: string;
  executor: string;
  status: number;
  type: number;
  delay: string;
  source: string;
  idc: string;
  data_base: string;
  table: string;
  execute_time: string;
  assigned: string;
  current_step: number;
  relevant: [];
  source_id?: string;
  // 工单级事务模式（1=开启）：执行时强制 DML 走事务
  tx_mode?: number;
  ddl_method?: 'native' | 'gh-ost';
  needs_dba_input?: boolean;
  sql_ready?: boolean;
  sql_revision?: number;
  sql_prepared_by?: string;
  sql_approved_revision?: number;
  // 各引擎高危操作的 DBA 特批记录。
  requires_dba_approval?: boolean;
  dba_approval_status?: 'none' | 'pending' | 'approved' | 'rejected';
  dba_approver?: string;
  dba_approval_reason?: string;
  dba_approval_time?: string;
  sql?: string;
  file?: string;
  tables?: string[];
  // 项目级工单（批量）批次号：同批次子工单在前端折叠为一个项目行
  batch_id?: string;
  // 前端聚合出的项目行标记（非后端字段）
  isProject?: boolean;
}

export interface OrderItem {
  type: string | number;
  idc: string;
  source: string;
  source_id: string;
  data_base: string;
  table: string;
  tables: string[];
  delay: string;
  text: string;
  backup: number;
  // 工单级事务模式（1=开启）：仅对 SQL 类数据源的 DML 生效，执行时强制走事务
  tx_mode?: number;
  ddl_method?: 'native' | 'gh-ost';
  needs_dba_input?: boolean;
  sql_ready?: boolean;
  sql_revision?: number;
  sql_prepared_by?: string;
  sql_approved_revision?: number;
  // 各引擎高危操作的 DBA 特批记录。
  requires_dba_approval?: boolean;
  dba_approval_status?: 'none' | 'pending' | 'approved' | 'rejected';
  dba_approver?: string;
  dba_approval_reason?: string;
  dba_approval_time?: string;
  sql?: string;
  // 上传 SQL 文件时记录的文件名，随工单保存便于追溯
  file?: string;
  relevant: string[];
}

export interface AuditFinding {
  rule_id: string;
  version: string;
  category: string;
  status: 'PASS' | 'HIT' | 'UNKNOWN' | 'NOT_APPLICABLE';
  action: 'DENY' | 'REQUIRE_APPROVAL' | 'WARN' | 'OBSERVE' | 'ALLOW';
  reason?: string;
  message: string;
  source?: string;
  evidence?: unknown;
  evidence_time?: string;
  actual?: number;
  threshold?: number;
  estimated?: boolean;
  unit?: string;
}

export interface SQLTesting {
  findings?: AuditFinding[];
  plan?: unknown;
  doris_findings?: {
    rule_id: string;
    status: 'PASS' | 'HIT' | 'UNKNOWN' | 'NOT_APPLICABLE';
    reason?: string;
    risk?: string;
    action?: 'DENY' | 'REQUIRE_APPROVAL' | 'WARN' | 'ALLOW';
    message: string;
  }[];
  requires_dba_approval?: boolean;
  status: number;
  level: number;
  error: string;
  sql: string;
  affect_rows: number | string;
  affected?: number;
  affected_known?: boolean;
  affect_unit?: AffectUnit | '';
}

export interface AuditorList {
  username: string;
  real_name: string;
}

export interface LabelInValue {
  label: string;
  value: string;
}

export interface Clip {
  title: string;
  desc: string;
}

export interface CommonPage<T> {
  expr: T;
  current: number;
  page_size: number;
}
