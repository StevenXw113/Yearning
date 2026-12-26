import { COMMON_URI, Res, request } from '@/config/request';
import { AxiosPromise } from 'axios';
import { dbTypeDialect } from './db';

export type RuleSetLevel = 'error' | 'warn' | 'observe';

export type RuleSetSettings = Record<string, number | boolean | string>;

export interface RuleSetting {
  key: string;
  name: string;
  i18n?: string;
  min: number;
  max: number;
}

export interface RuleSetRule {
  id: string;
  enabled: boolean;
  level: RuleSetLevel;
  params?: Record<string, unknown>;
}

export interface RuleSetDefinition {
  dialect: string;
  scope: string;
  settings: RuleSetSettings;
  rules: RuleSetRule[];
}

export interface RuleManifestRule {
  id: string;
  effect?:
    | 'allow'
    | 'finding'
    | 'setting'
    | 'constraint'
    | 'prohibition'
    | 'permission'
    | 'allowlist'
    | 'enforcement';
  inverted?: boolean;
  allowed_levels?: RuleSetLevel[];
  requires?: string[];
  min?: number;
  max?: number;
  unit?: string;
  name: string;
  desc: string;
  category: string;
  modes: string[];
  param_type: 'none' | 'int' | 'string';
  param_key?: string;
  default_params?: Record<string, unknown>;
  default_level: RuleSetLevel;
  safety_baseline: boolean;
  production_recommended: boolean;
}

export interface RuleManifest {
  db_type: number;
  name: string;
  dialect: string;
  scope: string;
  rules: RuleManifestRule[];
  settings?: RuleSetting[];
  require_enabled?: boolean;
}

export interface RuleSet {
  default_key?: string;
  version: number;
  id: number;
  desc: string;
  definition: RuleSetDefinition;
  dialect: string;
  scope: string;
  // 列表接口追加的引用面字段;新增/更新请求不带
  ref_count?: number;
  ref_sources?: string[];
}

type RuleWrite = {
  desc: string;
  dialect: string;
  scope: 'data_source';
  definition: RuleSetDefinition;
};

const ruleSets = COMMON_URI + '/manage/rule-sets';
const textRules = COMMON_URI + '/manage/text-rules';

export function getRuleSets(): AxiosPromise<Res<RuleSet[]>> {
  return request.get(ruleSets);
}

export function updateRules(
  params: RuleWrite & Pick<RuleSet, 'id' | 'version'>,
): AxiosPromise {
  return request.put(ruleSets, params);
}

export function addRules(params: RuleWrite): AxiosPromise<Res<RuleSet>> {
  return request.post(ruleSets, params);
}

// 删除规则集：被数据源引用时后端会拒绝并说明是哪些数据源
export function deleteRules(params: {
  id: number;
  version: number;
}): AxiosPromise {
  return request.delete(ruleSets, { data: params });
}

export function getRuleCatalog(): AxiosPromise<Res<RuleManifest[]>> {
  return request.get(COMMON_URI + '/manage/rule-catalog');
}

export function exportRuleSet(rule_id: number) {
  return request.get<Res<RuleSetDefinition>>(`${ruleSets}/export`, {
    params: { rule_id },
  });
}

export function importRuleSet(
  desc: string,
  raw: string,
  targetDialect: string,
): AxiosPromise<Res<RuleSet>> {
  return request.post(`${ruleSets}/import`, raw, {
    // 文件原文交给服务端严格解析，保留重复键。
    transformRequest: (text: string) => text,
    params: { desc, target_dialect: targetDialect },
  });
}

// 导入、导出只接受 Definition 本身。校验外形后仍由服务端严格解析原文。
export function isDefinition(
  value: unknown,
  dialect: string,
): value is RuleSetDefinition {
  if (!value || typeof value !== 'object') return false;
  const def = value as RuleSetDefinition;
  return (
    def.dialect === dialect &&
    def.scope === 'data_source' &&
    Object.keys(def).every((key) =>
      ['dialect', 'scope', 'settings', 'rules'].includes(key),
    ) &&
    !!def.settings &&
    typeof def.settings === 'object' &&
    !Array.isArray(def.settings) &&
    Array.isArray(def.rules) &&
    def.rules.every(
      (rule) =>
        !!rule &&
        typeof rule.id === 'string' &&
        typeof rule.enabled === 'boolean' &&
        typeof rule.level === 'string' &&
        Object.keys(rule).every((key) =>
          ['id', 'enabled', 'level', 'params'].includes(key),
        ),
    )
  );
}

// 数据源以 0 跟随类型默认。只有明确声明方言的自定义集才可按 ID 绑定。
export function canBindRuleSet(
  item: Partial<
    Pick<RuleSet, 'id' | 'scope' | 'dialect' | 'definition' | 'default_key'>
  >,
  dbType: number,
): boolean {
  const dialect = dbTypeDialect(dbType);
  if (
    !dialect ||
    item.dialect !== dialect ||
    item.scope !== 'data_source' ||
    item.default_key ||
    !item.id ||
    item.id <= 0
  )
    return false;
  return isDefinition(item.definition, dialect);
}

// ---- 自定义审核规则（用户配置的文本规则，与内置规则并存） ----
export interface CustomRuleItem {
  id?: number;
  name: string;
  desc: string;
  // 正则（Go RE2），对提交的 SQL 文本做匹配
  pattern: string;
  level: 'error' | 'warning';
  enabled: number;
}

export function getCustomRuleList(): AxiosPromise<Res<CustomRuleItem[]>> {
  return request.get(textRules);
}

export function saveCustomRule(
  params: CustomRuleItem,
): AxiosPromise<Res<unknown>> {
  return request.put(textRules, params);
}

export function deleteCustomRule(params: {
  id?: number;
}): AxiosPromise<Res<unknown>> {
  return request.delete(textRules, { data: params });
}

export interface RuleHistory {
  can_rollback: boolean;
  id: number;
  rule_id: number;
  operator: string;
  note: string;
  created_at: string;
}

// 类型默认和自定义的历史都按实际规则集 ID 查询。
export function getRuleHistory(
  rule_id: number,
): AxiosPromise<Res<RuleHistory[]>> {
  return request.get(ruleSets + '/history', { params: { rule_id } });
}

// 回滚到某条历史记录的变更前状态，返回恢复后的规则集。
export function rollbackRule(params: {
  id: number;
  version: number;
}): AxiosPromise<Res<RuleSet>> {
  return request.post(ruleSets + '/rollback', params);
}
