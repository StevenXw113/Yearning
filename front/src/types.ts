export type Role = 'admin' | 'member';
export type FlowKind = 'change_review' | 'query_access';

export interface User {
  username: string;
  real_name: string;
  role: Role;
  email?: string;
  department?: string;
}

export interface Identity extends User {
  admin_is_not_business_override: true;
}

export interface ApprovalStep {
  name: string;
  approvers: string[];
}

export interface Stage {
  name: string;
  source_id: string;
  database: string;
  rule_id: number;
  approval_steps: ApprovalStep[];
  executors: string[];
}

export interface Flow {
  id: number;
  name: string;
  description: string;
  kind: FlowKind;
  enabled: boolean;
  version: number;
  members: string[];
  stages: Stage[];
}

export interface Options {
  users: User[];
  sources: { source_id: string; source: string; db_type: number; is_query: number }[];
  rules: { id: number; name: string; dialect: string }[];
}

export const kindLabels: Record<FlowKind, string> = {
  change_review: '变更审批',
  query_access: '查询授权',
};

export const sourceTypeLabels: Record<number, string> = {
  0: 'MySQL', 1: 'PostgreSQL', 2: 'MongoDB', 3: 'Redis', 4: 'Doris',
};
