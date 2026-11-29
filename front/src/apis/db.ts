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

// 数据源类型取值（与后端 db_type 对齐）：模板与规则集映射里不要再写魔法数。
// 展示名称仍来自动态目录，未列出的类型不能靠这里的常量伪造。
export const DBType = {
  MySQL: 0,
  PostgreSQL: 1,
  MongoDB: 2,
  Redis: 3,
  Doris: 4,
} as const;

export const dbTypePort = (value: number, fallback: number) =>
  defaultPorts[dbTypeKind(value) ?? ''] ?? fallback;

// 规则集 dialect 与数据源类型的稳定映射，用于绑定前预过滤。
export const dbTypeDialect = (value: number): string => {
  switch (Number(value)) {
    case DBType.PostgreSQL:
      return 'postgres';
    case DBType.MongoDB:
      return 'mongodb';
    case DBType.Redis:
      return 'redis';
    case DBType.Doris:
      return 'doris';
    default:
      return 'mysql';
  }
};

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
