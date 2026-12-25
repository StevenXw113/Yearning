export function isBlockingAuditRecord(record: { level: number }): boolean {
  return record.level === 1;
}
