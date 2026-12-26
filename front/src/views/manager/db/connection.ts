import { onMounted, ref } from 'vue';
import {
  loadDBTypes,
  dbTypeKind,
  dbTypeDescriptor,
  dbTypePort,
  type Source,
  type RedisMode,
} from '@/apis/db';

export type SourceForm = Source & {
  ip: string;
  port: number;
  auth_database: string;
  hbaseAccess?: '' | 'ddl' | 'dml' | 'admin';
  hbaseSecurity?: 'test' | 'mtls' | 'production';
  hbaseCluster?: string;
  hbaseNamespace?: string;
  hbaseProbeTable?: string;
  redisMode?: RedisMode;
  pgDatabase?: string;
  pgSSLMode?: 'disable' | 'require' | 'verify-full';
};

// Lists and forms use the engine namespace; legacy addresses are not a fallback.
export function sourceAddress(source: Source): string {
  const kind = dbTypeKind(source.db_type);
  if (
    kind === 'hbase' ||
    kind === 'mongodb' ||
    kind === 'redis' ||
    kind === 'postgres'
  ) {
    const config = source.connection;
    if (!config || config.kind !== kind) return '';
    if (config.kind === 'hbase') return config.hbase?.address ?? '';
    if (config.kind === 'postgres') return config.postgres.address;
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
    rule_id: source.rule_id ?? 0,
    ip: source.ip ?? '',
    port: source.port ?? 0,
    auth_database: '',
    redisMode: undefined,
    pgDatabase: '',
    pgSSLMode: 'disable',
  };
  // Safe list rows contain empty placeholders, not stored TLS values. Leave
  // untouched inputs absent; a later explicit empty input clears that field.
  for (const key of ['ca_file', 'cert', 'key_file'] as const) {
    if (form[key] === '') delete (form as Partial<Source>)[key];
  }
  // 连接配置只属于目录里声明了连接形态的引擎（MongoDB / Redis / PostgreSQL / HBase）；
  // 其它引擎用地址/端口字段，目录缺项时保持原样，由调用方按未知引擎拒绝提交。
  if (
    kind === 'hbase' ||
    kind === 'mongodb' ||
    kind === 'redis' ||
    kind === 'postgres'
  ) {
    form.ip = '';
    form.port = dbTypePort(source.db_type, 0);
    const config = source.connection;
    if (config && config.kind === kind) {
      if (config.kind === 'hbase' && config.hbase) {
        form.ip = config.hbase.address;
        form.port = config.hbase.port;
        form.hbaseAccess = config.hbase.access ?? '';
        form.hbaseSecurity =
          config.hbase.auth_mode === 'kerberos'
            ? 'production'
            : config.hbase.transport === 'mtls'
              ? 'mtls'
              : 'test';
        form.hbaseCluster = config.hbase.cluster_id;
        form.hbaseNamespace = config.hbase.namespace;
        form.hbaseProbeTable = config.hbase.probe_table;
      } else if (config.kind === 'mongodb' && config.mongodb) {
        form.ip = config.mongodb.address;
        form.port = config.mongodb.port;
        form.auth_database = config.mongodb.auth_db;
      } else if (config.kind === 'redis' && config.redis) {
        form.ip = config.redis.address;
        form.port = config.redis.port;
        form.redisMode = config.redis.mode;
      } else if (config.kind === 'postgres' && config.postgres) {
        form.ip = config.postgres.address;
        form.port = config.postgres.port;
        form.pgDatabase = config.postgres.database;
        form.pgSSLMode = config.postgres.ssl_mode;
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
    hbaseAccess,
    hbaseSecurity,
    hbaseCluster,
    hbaseNamespace,
    hbaseProbeTable,
    redisMode,
    pgDatabase,
    pgSSLMode,
    auth_database,
    ip,
    port,
    ...common
  } = form as SourceForm & { redis_mode?: unknown };
  // Only the selected engine may populate connection fields in the payload.
  delete common.connection;
  delete common.redis_mode;
  // Drop stale policy values from rows cached before the workflow upgrade.
  Reflect.deleteProperty(common, 'production_auto');
  if (kind === 'hbase') {
    return {
      ...common,
      username: '',
      password: '',
      ca_file: '',
      cert: '',
      key_file: '',
      is_query: hbaseAccess ? 0 : 1,
      is_production: hbaseSecurity === 'production',
      environment_tag: hbaseSecurity === 'production' ? 'production' : 'test',
      rule_id: common.rule_id ?? 0,
      flow_id:
        hbaseAccess && hbaseSecurity === 'production' ? common.flow_id : 0,
      connection: {
        kind,
        hbase: {
          ...(hbaseAccess ? { access: hbaseAccess } : {}),
          address: ip,
          port,
          namespace: hbaseNamespace ?? '',
          probe_table: hbaseAccess === 'admin' ? '' : (hbaseProbeTable ?? ''),
          ...(hbaseSecurity && hbaseSecurity !== 'test'
            ? { cluster_id: hbaseCluster }
            : {}),
          transport:
            hbaseSecurity && hbaseSecurity !== 'test' ? 'mtls' : 'buffered',
          protocol: hbaseAccess === 'admin' ? 'admin-v1' : 'binary',
          auth_mode: hbaseSecurity === 'production' ? 'kerberos' : 'simple',
        },
      },
    };
  }
  if (kind === 'postgres') {
    return {
      ...common,
      connection: {
        kind,
        postgres: {
          address: ip,
          port: port || 0,
          database: pgDatabase ?? '',
          ssl_mode: pgSSLMode ?? 'disable',
        },
      },
    };
  }
  if (kind === 'mongodb') {
    return {
      ...common,
      connection: {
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
        kind,
        redis: { address: ip, port: port || 0, mode: redisMode },
      },
    };
  }
  return { ...common, ip, port, auth_database };
}

export function requiresCustomPolicy(form: SourceForm): boolean {
  const descriptor = dbTypeDescriptor(form.db_type);
  if (descriptor?.kind === 'hbase' || !descriptor)
    return Boolean(form.hbaseAccess);
  return descriptor.custom_rules_for_changes && form.is_query !== 1;
}

export function connectionProblem(
  form: SourceForm,
  kind: string | undefined,
  locale: string,
  compatibleRules?: readonly { id?: number }[],
): string {
  const english = locale === 'en_US';
  if (requiresCustomPolicy(form) && !form.rule_id)
    return english
      ? 'Select a dedicated custom rule set.'
      : '请选择专用自定义规则集。';
  if (!kind) return english ? 'Unknown datasource engine.' : '未知数据源引擎。';
  if (
    form.rule_id &&
    compatibleRules &&
    !compatibleRules.some((rule) => rule.id === form.rule_id)
  )
    return english
      ? 'Select a rule set for this data source type.'
      : '请选择当前数据源类型的规则集。';
  if (kind === 'hbase') {
    const secure =
      form.hbaseSecurity === 'mtls' || form.hbaseSecurity === 'production';
    if (
      (form.hbaseAccess === 'admin' && !secure) ||
      (secure &&
        !/^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$/.test(form.hbaseCluster ?? ''))
    )
      return english
        ? 'Admin requires mTLS. Enter the pinned cluster ID for secure gateways.'
        : '管理源必须使用 mTLS；安全网关须填写绑定的集群 ID。';

    if (
      form.hbaseAccess &&
      form.hbaseSecurity === 'production' &&
      !form.flow_id
    )
      return english ? 'Select a production workflow.' : '请选择生产审批流程。';
    if (
      !form.ip ||
      /[\s/@?=#\\]/.test(form.ip) ||
      !Number.isInteger(form.port) ||
      form.port < 1 ||
      form.port > 65535 ||
      !/^[A-Za-z0-9_]{1,128}$/.test(form.hbaseNamespace ?? '') ||
      form.hbaseNamespace?.toLowerCase() === 'hbase' ||
      (form.hbaseAccess !== 'admin' &&
        !/^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$/.test(form.hbaseProbeTable ?? ''))
    )
      return english
        ? 'Enter a Thrift2 host, port, non-system namespace and unqualified probe table.'
        : '请填写 Thrift2 主机、端口、非系统命名空间及不含命名空间的探测表名。';
    return '';
  }
  if (kind !== 'mongodb' && kind !== 'redis' && kind !== 'postgres') return '';
  if (
    kind === 'postgres' &&
    (!form.ip.trim() ||
      !form.pgDatabase?.trim() ||
      !form.port ||
      !['disable', 'require', 'verify-full'].includes(form.pgSSLMode ?? ''))
  ) {
    return english
      ? 'Configure the PostgreSQL host, port, database and TLS mode.'
      : '请配置 PostgreSQL 地址、端口、连接数据库和 TLS 模式。';
  }
  if (
    kind === 'postgres' &&
    (/[\s/@?=#\\]/.test(form.ip) || form.ip.includes('://'))
  ) {
    return english
      ? 'Enter a PostgreSQL hostname or IP; use the separate database and credentials fields.'
      : 'PostgreSQL 地址请填写主机名或 IP，数据库和凭据使用独立字段。';
  }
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
  const isPostgres = kind === 'postgres';
  return {
    isHBase: kind === 'hbase',
    probeLabel: english ? 'Probe table' : '探测表',
    isMongo,
    isPostgres,
    databaseLabel: english ? 'Connection database' : '连接数据库',
    databaseHint: english
      ? 'The actual PostgreSQL database. The schema is selected in queries and work orders.'
      : '填写实际 PostgreSQL database；查询和工单中再选择 schema。',
    sslModeLabel: english ? 'TLS mode' : 'TLS 模式',
    sslModes: [
      { value: 'disable', label: english ? 'Disabled' : '不启用' },
      {
        value: 'require',
        label: english
          ? 'Required (encryption only)'
          : '加密连接（不校验证书）',
      },
      {
        value: 'verify-full',
        label: english ? 'Verify certificate and hostname' : '校验证书和主机名',
      },
    ],
    usesURI: isMongo && /^mongodb(?:\+srv)?:\/\//i.test(address.trim()),
    isRedis,
    catalogError: english
      ? 'Unable to load engine catalog.'
      : '引擎目录加载失败。',
    retry: english ? 'Retry' : '重试',
    reconfigure: english
      ? 'This datasource has no connection configuration. Reconfigure it before saving or testing.'
      : '此数据源缺少连接配置，请重新配置后再保存或测试。',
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
    hint:
      kind === 'hbase'
        ? english
          ? 'Use separate gateways for read, DML, DDL and Admin. Production requires mTLS and Kerberos. Changes require a dedicated rule set and approval workflow.'
          : '查询、DML、DDL 和管理按用途独立授权。生产须使用 mTLS 与 Kerberos，变更须配置专用规则集和审批流。'
        : isMongo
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
