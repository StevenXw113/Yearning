import type { AssistantSource } from '@/apis/assistant';

// 只检查可明确识别的单表写入。复杂语句、最终授权和对象校验由服务端处理。
const target =
  /^\s*(?:insert\s+into|update|delete\s+from)\s+(?:(`[\w$-]+`|[\w$]+)\s*\.\s*)?(`[\w$-]+`|[\w$]+)(?=\s*\(|\s+(?:values?\b|set\b|where\b))/i;

export function optimizationIssue(
  sql: string,
  source: AssistantSource,
  database: string,
  tables: string[] | undefined,
) {
  if (source.kind !== 'mysql' && source.kind !== 'doris') return '';
  if (/^\s*(?:insert|update|delete)\b/i.test(sql) && !source.can_dml)
    return '当前数据源未授权 DML。请选择已授权的数据源，或联系管理员申请 DML 权限。';
  const match = target.exec(sql);
  if (!match) return '';
  const schema = match[1]?.replace(/`/g, '');
  const table = match[2].replace(/`/g, '');
  if (schema && schema.toLowerCase() !== database.toLowerCase())
    return `SQL 指定了库「${schema}」，与当前库不一致。请核对数据库选择。`;
  if (tables && !tables.includes(table))
    return `「${database}」的可见表中没有「${table}」。请核对数据库、表名大小写和表访问权限。`;
  return '';
}
