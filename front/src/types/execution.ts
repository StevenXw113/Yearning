export type ExecutionState =
  'not_started' | 'succeeded' | 'failed' | 'partial' | 'unknown';
export type AffectUnit = 'row' | 'document' | 'key';

// New fields are optional so historical MySQL records keep their original display.
export interface ExecutionRecord {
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
