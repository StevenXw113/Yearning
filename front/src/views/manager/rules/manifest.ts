import i18n from '@/lang';
import {
  type RuleManifest,
  type RuleManifestRule,
  type RuleSetRule,
} from '@/apis/rules';

export const levelsFor = (meta: RuleManifestRule) =>
  meta.allowed_levels?.length
    ? meta.allowed_levels
    : (['error', 'warn', 'observe'] as const);

export function initialRule(meta: RuleManifestRule): RuleSetRule {
  return {
    id: meta.id,
    enabled: Boolean(meta.inverted),
    level: meta.default_level ?? 'error',
    ...(meta.default_params && { params: meta.default_params }),
  };
}

export function sameRule(a: RuleSetRule, b: RuleSetRule) {
  return (
    a.enabled === b.enabled &&
    a.level === b.level &&
    JSON.stringify(a.params) === JSON.stringify(b.params)
  );
}

export function manifestIssue(
  manifest: RuleManifest,
  rules: RuleSetRule[],
  systemDefault = false,
): { message: string; id?: string } | undefined {
  const { t } = i18n.global;
  const catalog = new Map(manifest.rules.map((meta) => [meta.id, meta]));
  const selected = new Map(rules.map((rule) => [rule.id, rule]));
  if (selected.size !== rules.length) return { message: t('manifestInvalid') };
  for (const { id, level, enabled, params } of rules) {
    const meta = catalog.get(id);
    if (!meta || !levelsFor(meta).includes(level))
      return { id, message: `${id}: ${t('manifestInvalid')}` };
    if (systemDefault && enabled && meta.effect === 'permission')
      return { id, message: id + ': ' + t('manifestDefaultPermission') };
    const missing =
      enabled && meta.requires?.filter((key) => !selected.get(key)?.enabled);
    if (missing && missing.length)
      return {
        id,
        message: `${id}: ${t('manifestRequires')} ${missing.join(', ')}`,
      };
    if (!enabled && !params) continue;
    if (meta.param_type === 'none') {
      if (params) return { id, message: `${id}: ${t('manifestInvalid')}` };
      continue;
    }
    const key = meta.param_key;
    const value = key && params?.[key];
    if (
      !key ||
      !params ||
      Object.keys(params).length !== 1 ||
      (meta.param_type === 'int'
        ? typeof value !== 'number' ||
          !Number.isSafeInteger(value) ||
          value < (meta.min ?? 0) ||
          (meta.max != null && value > meta.max)
        : typeof value !== 'string' || !value.trim())
    ) {
      return { id, message: `${id}: ${t('manifestParameter')} ${key ?? ''}` };
    }
    if (meta.effect === 'allowlist' && typeof value === 'string') {
      const names = value.split(',');
      if (
        names.length > 100 ||
        new Set(names).size !== names.length ||
        names.some((name) => !/^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$/.test(name))
      ) {
        return { id, message: id + ': ' + t('manifestListInvalid') };
      }
    }
  }
  return manifest.require_enabled && !rules.some((rule) => rule.enabled)
    ? { message: t('manifestEmpty') }
    : undefined;
}
