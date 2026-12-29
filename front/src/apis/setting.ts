import { COMMON_URI, request, Res } from '@/config/request';

export interface Message {
  web_hook: string;
  key: string;
  host: string;
  ssl: boolean;
  port: number;
  user: string;
  password: string;
  to_user: string;
  mail: boolean;
  ding: boolean;
}

export interface Other {
  risk_policy?: import('@/types').RiskPolicy;
  limit: number;
  idc: string[];
  query: boolean;
  ex_query_time: number;
  export: boolean;

  // 人工执行：末级审批通过后停在「等待执行」，由人工点「执行」触发
  manual_execute: boolean;
  domain: string;
  // 命中这些环境标签的数据源进入生产强制审核（默认 production / pre-production）
  production_audit_tags: string[];
}

export interface Brand {
  logo: string;
  favicon: string;
  product_name: string;
  login_description: string;
}

export interface Settings {
  brand: Brand;
  message: Message;
  other: Other;
}

export interface DeleteOrder {
  date: string[];
  tp: boolean;
}

export function getSettingInfo() {
  return request.get<Res<Settings>>(`${COMMON_URI}/manage/setting`);
}

export type NotificationChannel = 'ding' | 'mail';
export type NotificationMode = 'saved' | 'draft';
export function testMessageHook(
  channel: NotificationChannel,
  config: { mode: 'saved' } | { mode: 'draft'; message: Partial<Message> },
) {
  return request.put<Res<{ state: 'queued' | 'accepted' }>>(
    `${COMMON_URI}/manage/setting?test=${channel}`,
    config,
    { feedback: 'local', timeout: 15000 },
  );
}

export function updateSettingInfo(
  params: Pick<Settings, 'message'> | Pick<Settings, 'other'>,
) {
  return request.post<Res<void>>(`${COMMON_URI}/manage/setting`, params, {
    feedback: 'local',
  });
}

export function updateBrand(params: Brand) {
  return request.post<Res<Brand>>(
    `${COMMON_URI}/manage/setting/brand`,
    params,
    {
      feedback: 'local',
    },
  );
}

export interface CleanupCounts {
  matched: number;
  skipped: number;
}

export function previewOrderCleanup(args: DeleteOrder) {
  return request.post<Res<CleanupCounts>>(
    `${COMMON_URI}/manage/setting/cleanup/preview`,
    args,
  );
}

export function deleteOrderRecords(args: DeleteOrder) {
  return request.delete<Res<CleanupCounts>>(`${COMMON_URI}/manage/setting`, {
    data: args,
  });
}

export interface OIDCSettings {
  auto_login: boolean;
  enable: boolean;
  display_name: string;
  issuer: string;
  client_id: string;
  redirect_uri: string;
  auth_method: 'client_secret_basic' | 'client_secret_post';
  scopes: string;
}

export interface OIDCProviderState {
  settings: OIDCSettings;
  active: boolean;
  pending: boolean;
  lock: '' | 'deployment' | 'sso' | 'no_local_admin';
  secret_configured: boolean;
  trusted_issuer: string;
}

export function getOIDCProvider() {
  return request.get<Res<OIDCProviderState>>(
    `${COMMON_URI}/manage/setting/oidc`,
    {
      feedback: 'local',
    },
  );
}

export function saveOIDCProvider(settings: OIDCSettings) {
  return request.post<Res<OIDCProviderState>>(
    `${COMMON_URI}/manage/setting/oidc`,
    settings,
    { feedback: 'local' },
  );
}
