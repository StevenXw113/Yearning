import { request, COMMON_URI, Res } from '@/config/request';

export interface UserExpr {
  keyword: string;

  status: string;
  role?: string;
}
export interface UserTableData {
  username: string;
  id: number;
  department: string;
  real_name: string;
  email: string;
  disabled: boolean;
  login_name: string;
  sso_user_id: string;
  last_login_at?: string;
  roles: import('./access').Role[];
}

export interface UserResp {
  counts: Record<string, number>;
  data: UserTableData[];
  page: number;
}

export function getUserInfo() {
  return request.get(`${COMMON_URI}/fetch/userinfo`);
}

export function getUserList(params: {
  current: number;
  pageSize: number;
  expr: UserExpr;
}) {
  return request.put<Res<UserResp>>(`${COMMON_URI}/manage/members`, params);
}

export function updateUserPrincipal() {
  return request.get(`${COMMON_URI}/manage/members/principals`);
}
export interface MemberEvent {
  id: number;
  member: string;
  actor: string;
  reason: string;
  created_at: string;
  before: Pick<import('./access').Settings, 'roles' | 'disabled'>;
  after: MemberEvent['before'];
}
export const getMemberEvents = (before?: number, user?: string) =>
  request.get<Res<MemberEvent[]>>(`${COMMON_URI}/manage/members/events`, {
    params: { before, user },
  });
