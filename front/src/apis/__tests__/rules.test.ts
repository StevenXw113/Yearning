import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  buildMongoRuleSetDefinition,
  isRuleSetCompatibleWithDBType,
  updateMongoRuleSetDefinition,
  mongoRuleIdsFromAuditRole,
  type RuleSetSettings,
} from '@/apis/rules';
import { loadDBTypes } from '@/apis/db';
import { request } from '@/config/request';

vi.mock('@/config/request', () => ({
  COMMON_URI: '/api/v2',
  request: { get: vi.fn() },
}));

// 引擎 id 由公共目录下发：这里的 db_type 只是目录夹具，前端代码不写死。
const DBType = {
  MySQL: 0,
  PostgreSQL: 1,
  MongoDB: 2,
  Redis: 3,
  Doris: 4,
  HBase: 5,
} as const;

beforeEach(async () => {
  vi.mocked(request.get).mockResolvedValue({
    data: {
      code: 1200,
      payload: [
        { db_type: 0, kind: 'mysql', name: 'MySQL' },
        { db_type: 1, kind: 'postgres', name: 'PostgreSQL' },
        { db_type: 2, kind: 'mongodb', name: 'MongoDB' },
        { db_type: 3, kind: 'redis', name: 'Redis' },
        { db_type: 4, kind: 'doris', name: 'Doris' },
        { db_type: 5, kind: 'hbase', name: 'HBase' },
      ],
    },
  });
  await loadDBTypes();
});

describe('MongoDB 规则集', () => {
  it('稳定 ID 使用 mongo.* 命名空间', () => {
    const ids = mongoRuleIdsFromAuditRole({
      MongoForbidMultiWrite: true,
      MongoForbidDropCollection: true,
      MongoForbidAdminCommand: true,
    });
    expect(ids).toContain('mongo.multi_write');
    expect(ids).toContain('mongo.collection.drop');
    expect(ids).toContain('mongo.collection.rename');
    expect(ids).toContain('mongo.account.privilege');
  });

  it('DBA 硬底线不受普通开关影响', () => {
    const def = buildMongoRuleSetDefinition({
      MongoForbidDropCollection: false,
      MongoForbidAdminCommand: false,
    });
    const ids = def.rules.filter((r) => r.enabled).map((r) => r.id);
    expect(ids).toContain('mongo.collection.drop');
    expect(ids).toContain('mongo.collection.rename');
    expect(ids).toContain('mongo.account.privilege');
    expect(def.dialect).toBe('mongodb');
    expect(def.scope).toBe('data_source');
    expect(def).not.toHaveProperty('schema_version');
  });

  it('规则集按数据源类型预过滤', () => {
    expect(
      isRuleSetCompatibleWithDBType(
        { dialect: 'mongodb', audit_role: { MongoForbidMultiWrite: true } } as any,
        DBType.MongoDB,
      ),
    ).toBe(true);
    expect(
      isRuleSetCompatibleWithDBType(
        { dialect: 'mysql', audit_role: {} } as any,
        DBType.MongoDB,
      ),
    ).toBe(false);
    expect(
      isRuleSetCompatibleWithDBType(
        { dialect: 'postgres', audit_role: {} } as any,
        DBType.PostgreSQL,
      ),
    ).toBe(true);
  });

  it('updates an existing MongoDB definition without losing unknown or disabled state', () => {
    const updated = updateMongoRuleSetDefinition(
      {
        dialect: 'mongodb',
        dialects: ['mongodb'],
        scope: 'data_source',
        settings: {
          max_affect_rows: 1,
          future_setting: 'keep',
        } as RuleSetSettings & { future_setting: string },
        rules: [
          {
            id: 'mongo.future_rule',
            enabled: true,
            level: 'warn',
            reason: 'future',
          },
          {
            id: 'mongo.multi_write',
            enabled: false,
            level: 'warn',
            reason: 'keep disabled',
          },
          {
            id: 'mongo.collection.drop',
            enabled: false,
            level: 'error',
          },
          {
            id: 'mongo.large_in_list',
            enabled: true,
            level: 'warn',
            params: { max_items: 50, future_param: 'keep' },
          },
        ],
      },
      {
        MongoMaxAffectRows: 100,
        MongoLargeInList: 0,
        MongoForbidMultiWrite: false,
        MongoForbidDropCollection: false,
      },
    );

    expect((updated.settings as RuleSetSettings & { future_setting?: string }).future_setting).toBe('keep');
    expect(updated.settings.max_affect_rows).toBe(100);
    expect(updated.rules.some((rule) => rule.id === 'mongo.future_rule')).toBe(true);
    expect(updated.rules.find((rule) => rule.id === 'mongo.multi_write')?.enabled).toBe(false);
    expect(updated.rules.find((rule) => rule.id === 'mongo.collection.drop')?.enabled).toBe(true);
    expect(updated.rules.find((rule) => rule.id === 'mongo.collection.rename')?.enabled).toBe(true);
    expect(updated.rules.find((rule) => rule.id === 'mongo.account.privilege')?.enabled).toBe(true);
    expect(updated.rules.find((rule) => rule.id === 'mongo.large_in_list')?.params).toEqual({
      future_param: 'keep',
    });
  });

  it('keeps SQL rule sets compatible with MySQL and PostgreSQL only', () => {
    const sqlRuleSet = { dialect: '', audit_role: { DDLForbidTruncate: true } } as any;
    expect(isRuleSetCompatibleWithDBType(sqlRuleSet, DBType.MySQL)).toBe(true);
    expect(isRuleSetCompatibleWithDBType(sqlRuleSet, DBType.PostgreSQL)).toBe(true);
    expect(isRuleSetCompatibleWithDBType(sqlRuleSet, DBType.MongoDB)).toBe(false);
  });

  it('rejects explicit dialect metadata that disagrees with rule content', () => {
    expect(
      isRuleSetCompatibleWithDBType(
        { dialect: 'mysql', audit_role: { MongoForbidMultiWrite: true } } as any,
        DBType.MySQL,
      ),
    ).toBe(false);
  });

  it('identifies and isolates Redis and Doris rule sets', () => {
    const redisRuleSet = {
      dialect: '',
      audit_role: { RedisForbidDebug: true },
    } as any;
    expect(isRuleSetCompatibleWithDBType(redisRuleSet, DBType.Redis)).toBe(true);
    expect(isRuleSetCompatibleWithDBType(redisRuleSet, DBType.MongoDB)).toBe(false);
    const dorisWithSQL = {
      dialect: '',
      audit_role: { DorisRequireDistribution: true, DDLForbidTruncate: true },
    } as any;
    expect(isRuleSetCompatibleWithDBType(dorisWithSQL, DBType.Doris)).toBe(true);
    expect(isRuleSetCompatibleWithDBType(dorisWithSQL, DBType.MySQL)).toBe(false);
  });

  it('rejects mixed dialects', () => {
    expect(
      isRuleSetCompatibleWithDBType(
        {
          dialect: '',
          audit_role: { MongoForbidMultiWrite: true, DDLForbidTruncate: true },
        } as any,
        DBType.MongoDB,
      ),
    ).toBe(false);
    expect(
      isRuleSetCompatibleWithDBType(
        {
          dialect: '',
          audit_role: { RedisForbidDebug: true, DorisRequireDistribution: true },
        } as any,
        DBType.Redis,
      ),
    ).toBe(false);
  });
});

it('HBase 仅绑定显式同方言且非空的规则集', () => {
  const policy = {dialect: 'hbase', audit_role: {hbase: {HBaseRequireLimit: true}}};
  expect(isRuleSetCompatibleWithDBType(policy, DBType.HBase)).toBe(true);
  expect(isRuleSetCompatibleWithDBType(policy, DBType.MySQL)).toBe(false);
  for (const item of [{...policy, dialect: ''}, {...policy, dialect: 'redis'}, {...policy, audit_role: {}}]) {
    expect(isRuleSetCompatibleWithDBType(item, DBType.HBase)).toBe(false);
  }
});
