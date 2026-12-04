import type { Flow, Identity, Options, Role, User } from '../types';

const tokenKey = 'yearning.v4.token';

export const session = {
  token: () => sessionStorage.getItem(tokenKey) ?? '',
  save: (token: string) => sessionStorage.setItem(tokenKey, token),
  clear: () => sessionStorage.removeItem(tokenKey),
};

interface Envelope<T> { code: number; payload: T; text?: string }

export class ApiError extends Error {
  constructor(message: string, public status: number) { super(message); }
}

async function request<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  const token = session.token();
  if (token && path.startsWith('/api/')) headers.Authorization = `Bearer ${token}`;
  let response: Response;
  try {
    response = await fetch(path, {
      method, headers, body: body === undefined ? undefined : JSON.stringify(body),
      credentials: 'same-origin', cache: 'no-store', signal: AbortSignal.timeout(30_000),
    });
  } catch {
    throw new ApiError('无法连接服务器，请检查网络后重试。', 0);
  }
  if (response.status === 401) {
    session.clear();
    window.dispatchEvent(new Event('yearning:session-expired'));
  }
  let result: Envelope<T>;
  try { result = await response.json() as Envelope<T>; }
  catch { throw new ApiError(`服务器未返回有效数据（${response.status}）。`, response.status); }
  if (!response.ok || result.code !== 1200) {
    throw new ApiError(result.text || (typeof result.payload === 'string' ? result.payload : '') || `请求失败（${response.status}）`, response.status);
  }
  return result.payload;
}

export interface LoginResult { token?: string; mfa_required?: boolean; ticket?: string }

export const api = {
  login: (username: string, password: string) => request<LoginResult>('/api/v4/auth/login', 'POST', { username, password }),
  mfa: (ticket: string, code: string) => request<LoginResult>('/api/v4/auth/mfa', 'POST', { ticket, code }),
  oidcState: () => request<{ enabled: boolean; authUrl?: string }>('/api/v4/auth/oidc/state'),
  me: () => request<Identity>('/api/v4/me'),
  flows: () => request<Flow[]>('/api/v4/flows'),
  flow: (id: number) => request<Flow>(`/api/v4/flows/${id}`),
  saveFlow: (flow: Flow) => request<Flow>(flow.id ? `/api/v4/flows/${flow.id}` : '/api/v4/flows', flow.id ? 'PUT' : 'POST', flow),
  archiveFlow: (flow: Flow) => request<unknown>(`/api/v4/flows/${flow.id}?version=${flow.version}`, 'DELETE'),
  options: () => request<Options>('/api/v4/options'),
  users: () => request<User[]>('/api/v4/users'),
  setRole: (username: string, role: Role) => request<Pick<User, 'username' | 'role'>>(`/api/v4/users/${encodeURIComponent(username)}/role`, 'PUT', { role }),
  sources: () => request<Source[]>('/api/v4/sources'),
  saveSource: (source: SourceInput, id?: string) => request<Source>(id ? `/api/v4/sources/${encodeURIComponent(id)}` : '/api/v4/sources', id ? 'PUT' : 'POST', source),
  deleteSource: (id: string) => request<unknown>(`/api/v4/sources/${encodeURIComponent(id)}`, 'DELETE'),
  rules: () => request<Rule[]>('/api/v4/rules'),
  saveRule: (rule: RuleInput, id?: number) => request<Rule>(id ? `/api/v4/rules/${id}` : '/api/v4/rules', id ? 'PUT' : 'POST', rule),
  deleteRule: (id: number) => request<unknown>(`/api/v4/rules/${id}`, 'DELETE'),
  saveUser: (user: UserInput, username?: string) => request<User>(username ? `/api/v4/users/${encodeURIComponent(username)}` : '/api/v4/users', username ? 'PUT' : 'POST', username ? { real_name: user.real_name, email: user.email, department: user.department, ...(user.password ? { password: user.password } : {}) } : user),
  deleteUser: (username: string) => request<unknown>(`/api/v4/users/${encodeURIComponent(username)}`, 'DELETE'),
};

export interface SourceInput {
  source: string; idc: string; db_type: number; is_query: number; ip: string; port: number; username: string;
  password?: string; connection?: Record<string, unknown>; auth_database?: string; environment_tag?: string;
  is_production?: boolean; ca_file?: string; cert?: string; key_file?: string;
}
export interface Source extends Omit<SourceInput, 'password' | 'ca_file' | 'cert' | 'key_file'> {
  source_id: string; has_password?: boolean; has_tls?: boolean;
}
export interface RuleInput { name: string; dialect: string; audit_role: Record<string, unknown>; definition?: Record<string, unknown> }
export interface Rule extends RuleInput { id: number }
export interface UserInput { username: string; real_name: string; email: string; department: string; password?: string }

export function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : '操作未完成，请重试。';
}
