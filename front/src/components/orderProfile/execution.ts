import type { ExecutionRecord } from '@/types/execution';

const states = {
  not_started: '未开始',
  succeeded: '执行成功',
  failed: '执行失败',
  partial: '部分完成',
  unknown: '结果未知',
  rolled_back: '事务已回滚',
};
const units = { row: '行', document: '个文档', key: '个键' };

export function executionStateText(record: ExecutionRecord): string {
  return record.execution_state
    ? states[record.execution_state] || '结果未知'
    : record.state;
}

export function affectedText(record: ExecutionRecord): string {
  // 引擎统一按引擎类型填充执行状态与影响数量（行/文档/键）。字段为空的历史记录
  // 回退到旧的 affect_row 显示；数量未知一律显示「未知」。
  const hasContract =
    Boolean(record.execution_state) ||
    Boolean(record.affect_unit) ||
    record.affected_known === true;
  if (!hasContract) return String(record.affect_row ?? 0);
  if (record.affected_known !== true || record.affected === undefined)
    return '未知';
  const unit = record.affect_unit && units[record.affect_unit];
  return unit ? record.affected + ' ' + unit : record.affected + '（单位未知）';
}

export function executionStateColor(record: ExecutionRecord): string {
  if (!record.execution_state)
    return record.state === '已执行' ? 'green' : 'red';
  switch (record.execution_state) {
    case 'succeeded':
      return 'green';
    case 'failed':
      return 'red';
    case 'partial':
      return 'orange';
    default:
      return 'default';
  }
}

export const recoveryReviewNotice =
  'manual_review 恢复计划仅供人工核对，是恢复候选，不代表数据已恢复，也不保证事务性或并发安全恢复。24 小时有效期仅供人工审核参考，不是安全恢复保证；服务端未提供恢复执行审批 API。后续操作需人工核对现场并按组织流程审批，不会自动执行。';
