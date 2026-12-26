import { describe, expect, it } from 'vitest';
import { manifestIssue } from '../manifest';
import {
  isDefinition,
  type RuleManifest,
  type RuleSetRule,
} from '@/apis/rules';
const catalog: RuleManifest = {
  name: 'New',
  db_type: 37,
  dialect: 'new',
  scope: 'data_source',
  rules: [
    {
      id: 'extension',
      name: 'Extension',
      desc: '',
      category: 'extra',
      modes: [],
      param_type: 'int',
      param_key: 'size',
      min: 0,
      max: 50,
      default_level: 'warn',
      production_recommended: false,
      safety_baseline: false,
    },
  ],
};
const rule: RuleSetRule = {
  id: 'extension',
  enabled: true,
  level: 'observe',
  params: { size: 0 },
};

const manifestProblem = (...args: Parameters<typeof manifestIssue>) =>
  manifestIssue(...args)?.message ?? '';

describe('统一目录契约', () => {
  it('未限制级别时允许选择观察；显式级别和参数范围不能绕过', () => {
    expect(manifestProblem(catalog, [rule])).toBe('');
    expect(
      manifestProblem(
        {
          ...catalog,
          rules: [{ ...catalog.rules[0], allowed_levels: ['error'] }],
        },
        [rule],
      ),
    ).toBeTruthy();
    expect(
      manifestProblem(catalog, [{ ...rule, params: { size: 51 } }]),
    ).toBeTruthy();
    expect(manifestProblem(catalog, [rule, rule])).toBeTruthy();
    expect(manifestProblem(catalog, [{ ...rule, id: 'unknown' }])).toBeTruthy();
  });
  it('仅依据目录声明校验启用数和默认集权限', () => {
    expect(manifestProblem(catalog, [])).toBe('');
    expect(
      manifestProblem({ ...catalog, require_enabled: true }, []),
    ).toContain('请至少启用');
    const permissions: RuleManifest = {
      ...catalog,
      rules: [{ ...catalog.rules[0], effect: 'permission' }],
    };
    expect(manifestProblem(permissions, [rule], true)).toContain('危险操作');
    expect(manifestProblem(permissions, [rule], false)).toBe('');
  });
  it('文件只允许当前方言的 Definition，不接受保存请求外包或元数据', () => {
    const def = {
      dialect: 'new',
      scope: 'data_source',
      settings: {},
      rules: [rule],
    };
    expect(isDefinition(def, 'new')).toBe(true);
    for (const bad of [
      null,
      [],
      { definition: def },
      { ...def, id: 7 },
      { ...def, rules: [{ ...rule, reason: 'removed' }] },
      { ...def, settings: null },
      { ...def, dialect: 'other' },
      { ...def, scope: 'global' },
    ])
      expect(isDefinition(bad, 'new')).toBe(false);
  });
});
