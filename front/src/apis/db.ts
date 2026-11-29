import { request, COMMON_URI, Res } from '@/config/request';
import { computed, ref } from 'vue';
import { getEngines, type EngineDescriptor } from './engines';

export type RedisMode = 'standalone' | 'cluster' | 'proxy';

export type ConnectionConfig =
  | {
      version: 1;
      kind: 'mongodb';
      mongodb: { address: string; port: number; auth_db: string };
      redis?: never;
    }
  | {
      version: 1;
      kind: 'redis';
      redis: { address: string; port: number; mode: RedisMode };
      mongodb?: never;
    };

export interface Source {
  idc: string;
  source: string;
  ip?: string;
  port?: number;
  username: string;
  password: string;
  is_query: number;
  flow_id: number;
  source_id: string;
  exclude_db_list: string;
  insulate_word_list: string;
  principal: string;
  ca_file: string;
  cert: string;
  key_file: string;
  rule_id: number;
  db_type: number;
  connection?: ConnectionConfig | null;
  // 列表接口返回的自增主键（新增/编辑请求不带）
  id?: number;
  // 历史 SQL 字段；MongoDB 使用 connection.mongodb.auth_db。
  auth_database?: string;
}

// 引擎 ID、名称和能力由公共目录提供；端口只是表单的连接默认值。
const engines = ref<EngineDescriptor[]>([]);
const defaultPorts: Record<string, number> = {
  mysql: 3306,
  postgres: 5432,
  mongodb: 27017,
  redis: 6379,
  doris: 9030,
};

export const DB_TYPES = computed(() =>
  engines.value.map((engine) => ({
    value: engine.db_type,
    label: engine.name,
  })),
);

export async function loadDBTypes() {
  const { data } = await getEngines();
  engines.value = data.payload;
}

export const dbTypeLabel = (value: number) =>
  engines.value.find((engine) => engine.db_type === Number(value))?.name ??
  String(value);

export const dbTypeKind = (value: number) =>
  engines.value.find((engine) => engine.db_type === Number(value))?.kind;

export const dbConnectionVersion = (value: number) =>
  engines.value.find((engine) => engine.db_type === Number(value))
    ?.connection_version;

export const dbTypePort = (value: number, fallback: number) =>
  defaultPorts[dbTypeKind(value) ?? ''] ?? fallback;

export interface DBParams {
  page: number;
  find: DBExpr;
}

export interface DBExpr {
  idc: string;
  source: string;
  ip: string;
  is_query: number;
}

export interface DBResp {
  data: Source[];
  page: number;
}

export interface RequestDB {
  tp: string;
  db: Source[] | Source;
  encrypt?: boolean;
}

export function getSourceList(args: DBParams) {
  return request.put<Res<DBResp>>(`${COMMON_URI}/manage/db`, args);
}

export function deleteSource(id: string) {
  return request.delete(`${COMMON_URI}/manage/db?source_id=${id}`);
}

export function createSource(args: RequestDB) {
  return request.post(`${COMMON_URI}/manage/db`, args);
}
