import { request, COMMON_URI, Res } from '@/config/request';
import { computed, ref } from 'vue';
import { getEngines, type EngineDescriptor } from './engines';

export type RedisMode = 'standalone' | 'cluster' | 'proxy';

export type ConnectionConfig =
  | {
      kind: 'hbase';
      hbase: {
        access?: 'ddl' | 'dml' | 'admin';
        cluster_id?: string;
        address: string;
        port: number;
        namespace: string;
        probe_table: string;
        transport: 'buffered' | 'mtls';
        protocol: 'binary' | 'admin-v1';
        auth_mode: 'simple' | 'kerberos';
      };
      mongodb?: never;
      redis?: never;
      postgres?: never;
    }
  | {
      hbase?: never;
      kind: 'mongodb';
      mongodb: { address: string; port: number; auth_db: string };
      redis?: never;
      postgres?: never;
    }
  | {
      kind: 'redis';
      redis: { address: string; port: number; mode: RedisMode };
      hbase?: never;
      mongodb?: never;
      postgres?: never;
    }
  | {
      kind: 'postgres';
      postgres: {
        address: string;
        port: number;
        database: string;
        ssl_mode: 'disable' | 'require' | 'verify-full';
      };
      hbase?: never;
      mongodb?: never;
      redis?: never;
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
  // Redis：查询页是否允许诊断命令（SLOWLOG/LATENCY/DUMP/COMMAND/INFO 全量），默认 false
  allow_diag_commands?: boolean;
  // Redis 部署形态（旧字段）：新配置统一写入 connection.redis.mode
  redis_mode?: string;
  // 是否生产数据源：审核侧对生产写入给出「补影响面/回滚」提示
  is_production?: boolean;
  // 环境标签：production / pre-production 等命中全局生产审核标签后强制审核
  environment_tag?: string;
}

// 引擎 ID、名称和能力由公共目录提供；端口只是表单的连接默认值。
const engines = ref<EngineDescriptor[]>([]);
const defaultPorts: Record<string, number> = {
  mysql: 3306,
  postgres: 5432,
  mongodb: 27017,
  redis: 6379,
  doris: 9030,
  hbase: 9090,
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

// 目录描述符：所有引擎相关的判断都走这里。目录缺项（未加载或服务端没发布该引擎）
// 时返回 undefined，调用方按「未知引擎」处理，不假设任何一种引擎。
export const dbTypeDescriptor = (value: number): EngineDescriptor | undefined =>
  engines.value.find((engine) => engine.db_type === Number(value));

export const dbTypeLabel = (value: number) =>
  dbTypeDescriptor(value)?.name ?? String(value);

export const dbTypeKind = (value: number) => dbTypeDescriptor(value)?.kind;

// 规则集 dialect 直接取目录里的 kind：各引擎使用同一套映射，目录缺项时返回空串，
// 由调用方按「未知引擎」拒绝绑定，不再默认 MySQL。
export const dbTypeDialect = (value: number): string => dbTypeKind(value) ?? '';

export const dbTypePort = (value: number, fallback: number) =>
  defaultPorts[dbTypeKind(value) ?? ''] ?? fallback;

// 目录为空：表单没有可选引擎，不能选型也不能提交。
export const dbCatalogEmpty = computed(() => engines.value.length === 0);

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
