import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  getRuleCatalog,
  getRuleSets,
  addRules,
  updateRules,
  deleteRules,
  getRuleHistory,
  rollbackRule,
  exportRuleSet,
  getCustomRuleList,
  saveCustomRule,
  deleteCustomRule,
  importRuleSet,
  canBindRuleSet,
} from '@/apis/rules';
import { loadDBTypes } from '@/apis/db';
import { COMMON_URI, request } from '@/config/request';

vi.mock('@/config/request', () => ({
  COMMON_URI: '/api',
  request: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() },
}));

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
        { db_type: 87, kind: 'future', name: 'Future' },
      ],
    },
  });
  await loadDBTypes();
});

describe('数据源规则集绑定', () => {
  it.each([
    [0, 'mysql'],
    [1, 'postgres'],
    [2, 'mongodb'],
    [3, 'redis'],
    [4, 'doris'],
    [5, 'hbase'],
    [87, 'future'],
  ] as const)('%s 只接收目录中同方言自定义集', (type, dialect) => {
    const item = {
      id: 8,
      scope: 'data_source',
      dialect,
      definition: {
        dialect,
        scope: 'data_source',
        settings: {},
        rules: [{ id: 'rule', level: 'warn' as const, enabled: true }],
      },
    };
    expect(canBindRuleSet(item, type)).toBe(true);
    expect(canBindRuleSet({ ...item, default_key: '' }, type)).toBe(true);
    for (const patch of [
      { definition: undefined },
      { id: 0 },
      { dialect: '' },
      { scope: 'global' },
      { default_key: dialect },
      { definition: { ...item.definition, dialect: 'wrong' } },
      { definition: { ...item.definition, scope: 'global' } },
    ]) {
      expect(canBindRuleSet({ ...item, ...patch }, type)).toBe(false);
    }
    expect(canBindRuleSet(item, (type + 1) % 6)).toBe(false);
    expect(canBindRuleSet(item, 888)).toBe(false);
  });
});

it('目录、规则集、历史和文本规则按资源与 HTTP 方法调用', async () => {
  const root = COMMON_URI + '/manage/';
  const sets = root + 'rule-sets';
  const text = root + 'text-rules';
  const policy = {
    dialect: 'future',
    desc: 'test',
    scope: 'data_source' as const,
    definition: {
      dialect: 'future',
      scope: 'data_source',
      settings: {},
      rules: [],
    },
  };
  const item = { ...policy, id: 9, version: 4 };
  await getRuleCatalog();
  expect(request.get).toHaveBeenLastCalledWith(root + 'rule-catalog');
  await getRuleSets();
  expect(request.get).toHaveBeenLastCalledWith(sets);
  await addRules(policy);
  expect(request.post).toHaveBeenLastCalledWith(sets, policy);
  await updateRules(item);
  expect(request.put).toHaveBeenLastCalledWith(sets, item);
  await deleteRules({ id: 9, version: 4 });
  expect(request.delete).toHaveBeenLastCalledWith(sets, {
    data: { id: 9, version: 4 },
  });
  await getRuleHistory(9);
  expect(request.get).toHaveBeenLastCalledWith(sets + '/history', {
    params: { rule_id: 9 },
  });
  await rollbackRule({ id: 32, version: 4 });
  expect(request.post).toHaveBeenLastCalledWith(sets + '/rollback', {
    id: 32,
    version: 4,
  });
  await exportRuleSet(9);
  expect(request.get).toHaveBeenLastCalledWith(sets + '/export', {
    params: { rule_id: 9 },
  });
  await importRuleSet('copy', '{}', 'future');
  expect(request.post).toHaveBeenLastCalledWith(
    sets + '/import',
    '{}',
    expect.objectContaining({
      params: { desc: 'copy', target_dialect: 'future' },
    }),
  );
  await getCustomRuleList();
  expect(request.get).toHaveBeenLastCalledWith(text);
  const entry = {
    name: 'text',
    desc: '',
    pattern: 'drop',
    level: 'warning' as const,
    enabled: 1,
  };
  await saveCustomRule(entry);
  expect(request.put).toHaveBeenLastCalledWith(text, entry);
  await deleteCustomRule({ id: 21 });
  expect(request.delete).toHaveBeenLastCalledWith(text, { data: { id: 21 } });
});

it('向严格导入接口发送原文，保留重复键和首尾空白', async () => {
  const raw = '  {"dialect":"hbase","rules":[],"rules":[]}\n';
  await importRuleSet('check', raw, 'hbase');
  const [, body, config] = vi.mocked(request.post).mock.lastCall!;
  expect(body).toBe(raw);
  expect(config?.params).toEqual({ desc: 'check', target_dialect: 'hbase' });
  expect(config?.transformRequest).toBeTypeOf('function');
  expect((config!.transformRequest as (text: string) => string)(raw)).toBe(raw);
});
