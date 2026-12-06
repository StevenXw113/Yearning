import { OrderState } from '@/types';

export type DBAApprovalStatus = 'none' | 'pending' | 'approved' | 'rejected';

interface DBAStatusInput {
  requires_dba_approval?: boolean;
  dba_approval_status?: DBAApprovalStatus;
}

// 特批结果单独展示并进入工单审批；普通错误仍阻止提交。
export function isBlockingAuditRecord(record: {
  level: number;
  requires_dba_approval?: boolean;
}): boolean {
  return record.level === 1 && record.requires_dba_approval !== true;
}

interface DBAStatusMeta {
  textKey: string;
  color: 'default' | 'orange' | 'green' | 'red';
}

export function dbaStatusMeta(status?: DBAApprovalStatus): DBAStatusMeta {
  switch (status) {
    case 'pending':
      return { textKey: 'order.dba.pending', color: 'orange' };
    case 'approved':
      return { textKey: 'order.dba.approved', color: 'green' };
    case 'rejected':
      return { textKey: 'order.dba.rejected', color: 'red' };
    default:
      return { textKey: 'order.dba.none', color: 'default' };
  }
}

export function shouldShowDBAStatus(order: DBAStatusInput): boolean {
  return order.requires_dba_approval === true;
}

export function canReviewDBAApproval(
  routeType: string,
  order: DBAStatusInput & { status?: number },
  canApprove: boolean,
): boolean {
  return (
    canApprove === true &&
    routeType === 'audit' &&
    order.requires_dba_approval === true &&
    (order.status === OrderState.AUDIT ||
      order.status === OrderState.WAIT ||
      order.status === OrderState.ERROR) &&
    (order.dba_approval_status === 'none' ||
      order.dba_approval_status === 'pending')
  );
}
