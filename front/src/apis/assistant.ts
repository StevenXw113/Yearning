import { ref } from 'vue';
import { request, Res } from '@/config/request';
import { pinia, useUserStore } from '@/store';

const base = '/api/v4/ai-assistant';
export type AssistantTask = 'platform_help' | 'sql_generate' | 'sql_optimize';
export type Operation = 'select' | 'insert' | 'update' | 'delete' | 'ddl';
export interface AssistantSource {
  source_id: string;
  source: string;
  db_type: number;
  kind: 'mysql' | 'postgres' | 'mongodb' | 'redis' | 'doris';
  supported: boolean;
  can_query: boolean;
  can_dml: boolean;
  can_ddl: boolean;
}
export interface Field {
  field: string;
  type: string;
  null: string;
  default: string | null;
  extra: string;
  comment: string;
}
export interface Metadata {
  databases?: string[];
  tables?: string[];
  fields?: Field[];
  indexes?: unknown[];
  flow_id?: number;
}
export interface Session {
  id: string;
  title: string;
  updated_at: string;
  rounds: number;
}
export interface TurnResult {
  answer: string;
  needs_input?: string[];
  missing_fields?: string[];
  operation?: Operation;
  citations?: { title: string; path: string; version: string }[];
  warnings?: string[];
  draft_id?: string;
}
export interface AssistantMessage {
  id: string | number;
  role: 'user' | 'assistant';
  content: string;
  created_at: string;
  result?: TurnResult;
}
export interface Draft {
  id: string;
  revision: number;
  sql_hmac: string;
  sql: string;
  source_id: string;
  data_base: string;
  table: string;
  flow_id: number;
  operation: Operation;
  submitted_work_id?: string;
}
export interface SessionDetail {
  session: Session;
  messages: AssistantMessage[];
  drafts: Pick<Draft, 'id' | 'revision' | 'sql_hmac' | 'submitted_work_id'>[];
}
export interface TurnInput {
  task: AssistantTask;
  message: string;
  source_id: string;
  data_base: string;
  table: string;
  operation: Operation;
  sql: string;
  explain: string;
  values: Record<string, string | null>;
  filters: Record<string, string | null>;
  select_columns: string[];
}

export const activeAssistantSession = ref('');
export const assistantIsAdmin = ref(false);

export function createSubmissionKey(): string {
  if (typeof globalThis.crypto?.randomUUID === 'function')
    return globalThis.crypto.randomUUID();
  if (!globalThis.crypto?.getRandomValues)
    throw new Error('当前浏览器不支持安全生成提单标识，请更换浏览器');
  const bytes = globalThis.crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = Array.from(bytes, (byte) =>
    byte.toString(16).padStart(2, '0'),
  ).join('');
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

function assistantError(code: number, text?: string) {
  return Object.assign(new Error(text || '助手请求失败 (' + code + ')'), {
    code,
  });
}

async function payload<T>(pending: Promise<{ data: Res<T> }>): Promise<T> {
  const { data } = await pending;
  if (data.code !== 1200) throw assistantError(data.code, data.text);
  return data.payload;
}
const local = { feedback: 'local' as const };
const sessionPath = (id: string) =>
  `${base}/sessions/${encodeURIComponent(id)}`;
const draftPath = (session: string, id: string) =>
  `${sessionPath(session)}/drafts/${encodeURIComponent(id)}`;

export const getAssistantSources = async () => {
  const result = await payload(
    request.get<
      Res<{ sources: AssistantSource[]; dialects: string[]; is_admin: boolean }>
    >(`${base}/sources`, local),
  );
  return result;
};
export const getAssistantMetadata = (
  source_id: string,
  data_base = '',
  table = '',
) =>
  payload(
    request.get<Res<Metadata>>(`${base}/metadata`, {
      ...local,
      params: { source_id, data_base, table },
    }),
  );
export const listSessions = () =>
  payload(request.get<Res<Session[]>>(`${base}/sessions`, local));
export const createSession = () =>
  payload(request.post<Res<Session>>(`${base}/sessions`, {}, local));
export const getSession = (id: string) =>
  payload(request.get<Res<SessionDetail>>(sessionPath(id), local));
export const deleteSession = (id: string) =>
  payload(request.delete<Res<unknown>>(sessionPath(id), local));
export const clearSession = (id: string) =>
  payload(request.post<Res<unknown>>(`${sessionPath(id)}/clear`, {}, local));
export const stopSession = (id: string) =>
  payload(request.post<Res<unknown>>(`${sessionPath(id)}/stop`, {}, local));
export const revealDraft = (session: string, id: string) =>
  payload(request.get<Res<Draft>>(draftPath(session, id), local));
export const reviseDraft = (session: string, draft: Draft, sql: string) =>
  payload(
    request.post<Res<Draft>>(
      `${draftPath(session, draft.id)}/revisions`,
      {
        revision: draft.revision,
        sql_hmac: draft.sql_hmac,
        sql,
      },
      local,
    ),
  );
export const submitDraft = (
  session: string,
  draft: Draft,
  title: string,
  key: string,
  needs_dba_input: boolean,
) =>
  payload(
    request.post<
      Res<{ work_id: string; display_number: string; path: string }>
    >(
      `${draftPath(session, draft.id)}/submit`,
      {
        revision: draft.revision,
        sql_hmac: draft.sql_hmac,
        title,
        flow_id: draft.flow_id,
        needs_dba_input,
      },
      { ...local, headers: { 'Idempotency-Key': key } },
    ),
  );

export async function sendAssistantTurn(
  session: string,
  input: TurnInput,
  onPhase: (phase: string) => void,
  signal: AbortSignal,
): Promise<void> {
  const token = useUserStore(pinia).account?.token;
  const response = await fetch(`${sessionPath(session)}/messages`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify(input),
    signal,
  });
  if (
    !response.ok ||
    !response.headers.get('content-type')?.includes('text/event-stream')
  ) {
    const data = await response.json().catch(() => null);
    throw assistantError(data?.code || response.status, data?.text);
  }
  if (!response.body) throw new Error('助手未返回响应');
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  try {
    for (;;) {
      const { value, done } = await reader.read();
      buffer += decoder
        .decode(value || new Uint8Array(), { stream: !done })
        .replace(/\r\n/g, '\n');
      let end: number;
      while ((end = buffer.indexOf('\n\n')) !== -1) {
        const frame = buffer.slice(0, end);
        buffer = buffer.slice(end + 2);
        const text = frame
          .split('\n')
          .filter((line) => line.startsWith('data:'))
          .map((line) => line.slice(5).trimStart())
          .join('\n');
        if (!text) continue;
        if (text === '[DONE]') return;
        const event = JSON.parse(text) as {
          phase?: string;
          code?: number;
          text?: string;
          done?: boolean;
        };
        if (event.code && event.code !== 1200)
          throw assistantError(event.code, event.text);
        if (event.phase) onPhase(event.phase);
        if (event.done) return;
      }
      if (done) throw new Error('连接已中断，请刷新会话确认生成结果');
    }
  } finally {
    await reader.cancel().catch(() => undefined);
    reader.releaseLock();
  }
}

export interface ProviderPrice {
  effective_date: string;
  timezone: string;
  start_minute: number;
  end_minute: number;
  currency: 'CNY' | 'USD';
  input_micros: number;
  output_micros: number;
  cached_input_micros: number;
  cache_write_micros: number;
}
export interface AssistantProvider {
  id: string;
  revision: number;
  name: string;
  base_url: string;
  model: string;
  profile: 'default' | 'san';
  enabled: boolean;
  selection_priority: number;
  temperature: number;
  max_tokens: number;
  reasoning_effort: string;
  api_key?: string;
  clear_api_key?: boolean;
  has_api_key?: boolean;
  plan_hash?: string;
  prices: ProviderPrice[];
}
export interface AssistantBudget {
  revision: number;
  currency: 'CNY' | 'USD';
  daily_limit_micros: number;
  warning_percent: number;
  enforced: boolean;
  timezone: string;
  usd_to_cny_micros: number;
  impact_token?: string;
}
export interface BudgetInfo {
  config: AssistantBudget;
  day: {
    spent_micros: number;
    reserved_micros: number;
    warning_triggered: boolean;
  };
  usage: {
    id?: string;
    created_at?: string;
    provider_id?: string;
    input_tokens?: number;
    output_tokens?: number;
    cost_micros?: number;
    reserved_micros?: number;
    currency?: string;
    updated_at?: string;
    reconciled_by?: string;
    reconciled_at?: string;
    status?: string;
  }[];
}
export const listProviders = () =>
  payload(
    request.get<Res<AssistantProvider[]>>(`${base}/admin/providers`, local),
  );
export const saveProvider = (provider: AssistantProvider) =>
  payload(
    request.post<Res<AssistantProvider>>(
      `${base}/admin/providers`,
      provider,
      local,
    ),
  );
export const removeProvider = (id: string, revision: number) =>
  payload(
    request.delete<Res<unknown>>(
      `${base}/admin/providers/${encodeURIComponent(id)}`,
      { ...local, params: { revision } },
    ),
  );
export const getBudget = () =>
  payload(request.get<Res<BudgetInfo>>(`${base}/admin/budget`, local));
export const assessBudget = (budget: AssistantBudget) =>
  payload(
    request.post<Res<{ impact_token: string; impact?: string }>>(
      `${base}/admin/budget/assess`,
      budget,
      local,
    ),
  );
export const saveBudget = (budget: AssistantBudget) =>
  payload(
    request.post<Res<AssistantBudget>>(`${base}/admin/budget`, budget, local),
  );
export const reconcileBudget = (input: {
  usage_id: string;
  cost_micros: number;
  reason: string;
  assess: boolean;
  impact_token?: string;
}) =>
  payload(
    request.post<Res<{ impact_token?: string; impact?: string }>>(
      `${base}/admin/budget/reconcile`,
      input,
      local,
    ),
  );
