import { describe, it, expect } from 'vitest';
import {
  rule as rules,
  RULE_CATEGORIES,
  RULE_ENGINES,
  filterRules,
  categoryCounts,
  ruleEngines,
  ruleConfig,
  type RuleCategory,
} from '../rules';

// 规则分类契约:七类页签的数据面。分类是纯前端展示维度(不进存储、不影响引擎),
// 这里锁死:每条规则都归了类、没有空类、计数自洽、过滤正确。
describe('规则分类契约', () => {
  it('HBase 仅查询检查支持调整级别，安全策略保持固定，单独存入 hbase', () => {
    const policies = rules.filter((r) => r.type === 'HBase');
    expect(policies).toHaveLength(26);
    const audit = {};
    for (const r of policies) {
      expect(ruleEngines(r)).toEqual(['hbase']);
      if (r.category === 'query') {
        expect(r.fixedLevel).toBeUndefined();
        expect(r.level).toBe('error');
      } else {
        expect(r.fixedLevel).toBeTruthy();
      }
      const config = ruleConfig(audit, r.name);
      config[r.name] = r.tp === 0 ? true : r.tp === 1 ? r.maxValue : 'events';
    }
    expect(Object.keys(audit)).toEqual(['hbase']);
    expect(audit).toMatchObject({
      hbase: {
        HBaseMaxColumns: 16,
        HBaseMaxScanRows: 100,
        HBaseMinPrefixBytes: 4096,
        HBaseForceMask: true,
      },
    });
  });
  it('七类页签顺序与名单稳定', () => {
    expect(RULE_CATEGORIES.map((c) => c.key)).toEqual([
      'statement',
      'table',
      'column',
      'index',
      'naming',
      'system',
      'engine',
      'security',
      'write',
      'query',
    ]);
  });

  it('每条规则都归类,且没有空类(空类不该出现在页签上)', () => {
    const counts = categoryCounts(rules);
    let sum = 0;
    for (const c of RULE_CATEGORIES) {
      expect(counts[c.key], `分类 ${c.key} 不应为空`).toBeGreaterThan(0);
      sum += counts[c.key];
    }
    expect(sum).toBe(rules.length);
    expect(counts.all).toBe(rules.length);
  });

  it('每个引擎页签都有对应规则', () => {
    expect(RULE_ENGINES.map((engine) => engine.key)).toEqual([
      'mysql',
      'postgres',
      'mongo',
      'redis',
      'hbase',
      'doris',
    ]);
    for (const engine of RULE_ENGINES) {
      expect(
        rules.some((r) => ruleEngines(r).includes(engine.key)),
        engine.key,
      ).toBe(true);
    }
  });

  it('各引擎审核规则支持级别配置', () => {
    for (const name of [
      'DDLEnableDropTable',
      'DDLEnableDropDatabase',
      'DDLForbidTruncate',
      'MongoForbidDropCollection',
      'MongoForbidAdminCommand',
      'RedisForbidDangerous',
      'RedisForbidAdmin',
      'RedisForbidAclChange',
      'RedisForbidModuleChange',
      'RedisForbidReplica',
      'RedisForbidClusterChange',
      'RedisForbidMigration',
      'RedisForbidRename',
      'RedisCopyOverwrite',
      'RedisForbidScript',
      'RedisForbidScriptManagement',
      'DDLCheckTableComment',
      'DDLIndexNameSpec',
      'MongoCollectionPrefix',
      'RedisKeyPrefix',
      'DorisKeyModel',
    ]) {
      const rule = rules.find((r) => r.name === name);
      expect(rule, name).toBeDefined();
      expect(rule?.fixedLevel, name).toBeFalsy();
    }
  });

  it('所有引擎使用清晰名称和说明，规则编号独立于展示文案', () => {
    const postgres = rules.filter((r) => r.catalogRule);
    expect(postgres).toHaveLength(84);
    expect(new Set(postgres.map((r) => r.displayName)).size).toBe(84);
    for (const r of rules) {
      expect(r.displayName).toMatch(/[\u4e00-\u9fff]/);
      expect(r.displayName).not.toBe(r.name);
      expect(r.desc).not.toMatch(/\.desc$/);
      expect(r.desc).not.toMatch(/A\/M|M\/G|R\/M|；[AMGR]；/);
      expect(r.desc).toMatch(/[\u4e00-\u9fff]/);
    }
    expect(postgres.find((r) => r.name === 'PostgresSelectStar')).toMatchObject(
      {
        displayName: '通配字段查询检查',
        desc: expect.stringContaining('COUNT(*)'),
      },
    );
  });

  it('filterRules:all 返回全量,分类只含该类', () => {
    expect(filterRules(rules, 'all')).toEqual(rules);
    for (const c of RULE_CATEGORIES) {
      const got = filterRules(rules, c.key);
      expect(got.every((r) => r.category === c.key)).toBe(true);
      expect(got.length).toBe(categoryCounts(rules)[c.key]);
    }
  });

  it('代表性规则的归类抽查(SQL/Mongo/Redis/Doris 四个来源各抽)', () => {
    const want: Record<string, RuleCategory> = {
      DMLWhere: 'statement',
      DDLCheckTableComment: 'table',
      DDLMaxCharLength: 'column',
      DDLMaxKeyParts: 'index',
      MaxTableNameLen: 'naming',
      SupportCharset: 'system',
      MaxAffectRows: 'engine',
      MongoForbidDangerous: 'statement',
      MongoCollectionPrefix: 'naming',
      DorisKeyModel: 'table',
      RedisRequireTtl: 'system',
    };
    for (const [name, cat] of Object.entries(want)) {
      const r = rules.find((x) => x.name === name);
      expect(r, `规则 ${name} 应存在于名单`).toBeTruthy();
      expect(r!.category, `规则 ${name} 归类`).toBe(cat);
    }
  });
});
