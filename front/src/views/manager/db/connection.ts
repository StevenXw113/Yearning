import { onMounted, ref } from 'vue';
import {
  loadDBTypes,
  dbConnectionVersion,
  dbTypeKind,
  type Source,
  type RedisMode,
} from '@/apis/db';

export type SourceForm = Source & {
  ip: string;
  port: number;
  auth_database: string;
  redisMode?: RedisMode;
};

// Lists and forms use the same engine namespace; old Mongo/Redis IPs are stale.
export function sourceAddress(source: Source): string {
  const kind = dbTypeKind(source.db_type);
  if (kind === 'mongodb' || kind === 'redis') {
    const config = source.connection;
    if (config?.version !== 1 || config.kind !== kind) return '';
    return config.kind === 'mongodb'
      ? (config.mongodb?.address ?? '')
      : (config.redis?.address ?? '');
  }
  return kind ? (source.ip ?? '') : '';
}

export function sourceForm(
  source: Source,
  kind: string | undefined,
): SourceForm {
  const form: SourceForm = {
    ...source,
    ip: source.ip ?? '',
    port: source.port ?? 0,
    auth_database: '',
    redisMode: undefined,
  };
  // Safe list rows contain empty placeholders, not stored TLS values. Leave
  // untouched inputs absent; a later explicit empty input clears that field.
  for (const key of ['ca_file', 'cert', 'key_file'] as const) {
    if (form[key] === '') delete (form as Partial<Source>)[key];
  }
  if (kind === 'mongodb' || kind === 'redis' || kind === undefined) {
    form.ip = '';
    form.port = kind === 'mongodb' ? 27017 : 6379;
    const config = source.connection;
    if (config?.version === 1 && config.kind === kind) {
      if (config.kind === 'mongodb' && config.mongodb) {
        form.ip = config.mongodb.address;
        form.port = config.mongodb.port;
        form.auth_database = config.mongodb.auth_db;
      } else if (config.kind === 'redis' && config.redis) {
        form.ip = config.redis.address;
        form.port = config.redis.port;
        form.redisMode = config.redis.mode;
      }
    }
  }
  return form;
}

export function sourcePayload(
  form: SourceForm,
  kind: string | undefined,
): Source {
  const {
    redisMode,
    auth_database,
    ip,
    port,
    connection: _connection,
    redis_mode: _legacyMode,
    ...common
  } = form as SourceForm & { redis_mode?: unknown };
  if (kind === 'mongodb') {
    return {
      ...common,
      connection: {
        version: 1,
        kind,
        mongodb: { address: ip, port: port || 0, auth_db: auth_database },
      },
    };
  }
  if (kind === 'redis') {
    if (!redisMode) throw new Error('Redis mode required');
    return {
      ...common,
      connection: {
        version: 1,
        kind,
        redis: { address: ip, port: port || 0, mode: redisMode },
      },
    };
  }
  return { ...common, ip, port, auth_database };
}

export function connectionProblem(
  form: SourceForm,
  kind: string | undefined,
  locale: string,
): string {
  const english = locale === 'en_US';
  if (!kind) return english ? 'Unknown datasource engine.' : '未知数据源引擎。';
  if (kind !== 'mongodb' && kind !== 'redis') return '';
  if (dbConnectionVersion(form.db_type) !== 1)
    return english
      ? 'Unsupported connection configuration version.'
      : '不支持此引擎的连接配置版本。';
  if (
    !form.ip.trim() ||
    (kind === 'redis' &&
      !['standalone', 'cluster', 'proxy'].includes(form.redisMode ?? ''))
  ) {
    return kind === 'redis'
      ? english
        ? 'Configure the connection address and Redis mode before saving or testing.'
        : '请重新配置连接地址及 Redis 模式后再保存或测试。'
      : english
        ? 'Reconfigure the MongoDB connection address before saving or testing.'
        : '请重新配置 MongoDB 连接地址后再保存或测试。';
  }
  const credentialsError = english
    ? 'Use the username/password fields; URI credentials are not allowed.'
    : 'URI 不允许携带凭据，请使用用户名和密码字段。';
  if (form.ip.includes('@')) return credentialsError;
  if (form.ip.includes('://')) {
    // Mongo seeds may contain several host:port pairs. WHATWG URL rejects that
    // authority, so parse only its query here; the driver validates endpoints.
    const query = form.ip.split('?')[1]?.split('#')[0] ?? '';
    for (const key of new URLSearchParams(query).keys()) {
      const name = key.toLowerCase();
      if (
        /password|secret|token|credential/.test(name) ||
        name === 'authmechanismproperties'
      )
        return credentialsError;
    }
  }
  return '';
}

export function connectionFields(
  kind: string | undefined,
  locale: string,
  address = '',
) {
  const english = locale === 'en_US';
  const isMongo = kind === 'mongodb';
  const isRedis = kind === 'redis';
  return {
    isMongo,
    usesURI: isMongo && /^mongodb(?:\+srv)?:\/\//i.test(address.trim()),
    isRedis,
    catalogError: english
      ? 'Unable to load engine catalog.'
      : '引擎目录加载失败。',
    retry: english ? 'Retry' : '重试',
    reconfigure: english
      ? 'This datasource has no version 1 connection configuration. Reconfigure it before saving or testing.'
      : '此数据源缺少版本 1 连接配置，请重新配置后再保存或测试。',
    modeLabel: english ? 'Redis mode' : 'Redis 模式',
    modes: [
      { value: 'standalone', label: 'Standalone' },
      { value: 'cluster', label: 'Cluster' },
      {
        value: 'proxy',
        label: english
          ? 'Proxy (connection and read-only queries only)'
          : '代理（当前仅连接与只读查询）',
      },
    ],
    placeholder: isMongo
      ? 'mongodb://host1:27017,host2:27017/?replicaSet=rs0'
      : isRedis
        ? 'host1:6379,host2:6379'
        : '',
    hint: isMongo
      ? english
        ? 'Accepts mongodb:// or mongodb+srv:// URI, or comma-separated host:port seeds. Use the separate username/password fields for credentials; URI credentials are not allowed.'
        : '支持 mongodb://、mongodb+srv:// URI 或逗号分隔的 host:port seeds。凭据请填写在独立的用户名和密码字段中，URI 不允许携带凭据。'
      : isRedis
        ? english
          ? 'Comma-separated host:port seeds. Standalone: one node; Cluster: cluster seeds; Proxy: one proxy endpoint, currently limited to connection and read-only queries; work-order writes are unavailable. Select the mode explicitly.'
          : '支持逗号分隔的 host:port seeds。Standalone：单节点；Cluster：集群种子；Proxy：单个代理入口，当前仅连接与只读查询，不支持工单写入。请明确选择模式。'
        : '',
  };
}

export function useEngineCatalog() {
  const catalogLoading = ref(true);
  const catalogFailed = ref(false);
  let pending = Promise.resolve();
  const reloadCatalog = () => {
    pending = (async () => {
      catalogLoading.value = true;
      catalogFailed.value = false;
      try {
        await loadDBTypes();
      } catch {
        catalogFailed.value = true;
      } finally {
        catalogLoading.value = false;
      }
    })();
    return pending;
  };
  onMounted(reloadCatalog);
  return {
    catalogLoading,
    catalogFailed,
    reloadCatalog,
    waitForCatalog: () => pending,
  };
}
