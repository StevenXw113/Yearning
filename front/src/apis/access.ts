import { COMMON_URI, request, Res } from '@/config/request';

export const roleCatalog = [
  {
    value: 'tester',
    label: '测试',
    detail: '仅可查询 test 数据源，不可变更或导出。',
  },
  {
    value: 'developer',
    label: '开发',
    detail: '可查询和变更 test 数据，提交生产变更工单。',
  },
  {
    value: 'approver',
    label: '审批',
    detail: '审批或驳回分配给自己的变更工单，不能自审。',
  },
  {
    value: 'auditor',
    label: '审计',
    detail: '查看查询与变更的审计摘要，不含 SQL 和结果。',
  },
  {
    value: 'system_admin',
    label: '系统管理员',
    detail: '平台全部权限，包括成员授权、生产查询、数据源维护及生产变更执行。',
  },
] as const;
export type Role = (typeof roleCatalog)[number]['value'];
export const roleName = (role: Role) =>
  roleCatalog.find((r) => r.value === role)?.label;
export interface Access {
  roles: Role[];
  admin: boolean;
  other: { production_audit_tags: string[] };
}
export interface Settings {
  reason?: string;
  username: string;
  version: number;
  disabled: boolean;
  roles: Role[];
}
export const getAccess = () => request.get<Res<Access>>(`${COMMON_URI}/access`);
const endpoint = `${COMMON_URI}/manage/bindings`;
export const getRoles = (user: string) =>
  request.get<Res<Settings>>(endpoint, { params: { user } });
export const saveRoles = (settings: Settings) =>
  request.post<Res<unknown>>(endpoint, settings);
export interface AuditSummary {
  work_id: string;
  date: string;
  kind: string;
}
export const getAuditSummary = () =>
  request.get<Res<AuditSummary[]>>(`${COMMON_URI}/access/audit`);
