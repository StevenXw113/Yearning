import { COMMON_URI, request, Res } from '@/config/request';
import { Dayjs } from 'dayjs';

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
  force: string;
  query: boolean;
  ex_query_time: number;
  query_expire: Dayjs[];
  overdue: Dayjs[];
  export: boolean;

  // 人工执行：末级审批通过后停在「等待执行」，由人工点「执行」触发
  manual_execute: boolean;
  close_ai: string;
  proxy: string;
  domain: string;
  // 命中这些环境标签的数据源进入生产强制审核（默认 production / pre-production）
  production_audit_tags: string[];
}

export interface AI {
  base_url: string;
  api_key: string;
  frequency_penalty: number;
  max_tokens: number;
  presence_penalty: number;
  temperature: number;
  top_p: number;
  model: string;
  advisor_prompt: string;
  sql_gen_prompt: string;
  sql_agent_prompt: string;
  // MongoDB 数据源专用提示词，留空则用后端内置默认
  mongo_advisor_prompt: string;
  mongo_sql_gen_prompt: string;
  proxy_url: string;
  // 接入协议：openai（OpenAI 兼容，含 Ollama/DeepSeek 等，默认）/ anthropic（Claude Messages API）
  protocol: string;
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
  ai: AI;
}

export interface DeleteOrder {
  date: string[];
  tp: boolean;
}

export function getSettingInfo() {
  return request.get<Res<Settings>>(`${COMMON_URI}/manage/setting`);
}

export function testMessageHook(tp: string, testArgs: Settings) {
  return request.put(`${COMMON_URI}/manage/setting?test=${tp}`, testArgs);
}

export function updateSettingInfo(params: Settings) {
  return request.post(`${COMMON_URI}/manage/setting`, params);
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

export function deleteOrderRecords(args: DeleteOrder) {
  return request.delete(`${COMMON_URI}/manage/setting`, {
    data: args,
  });
}
