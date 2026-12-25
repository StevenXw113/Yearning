import type { SplitPart } from '@/apis/orderPostApis';

// One navigation, memory only: never put change text into URLs or browser storage.
interface Draft {
  source: string;
  database: string;
  text: string;
  parts: SplitPart[];
  backup: number;
}
let draft: Draft | undefined;
export function setSplitDraft(value?: Draft) {
  draft = value;
}
export function takeSplitDraft() {
  const value = draft;
  draft = undefined;
  return value;
}

export function recoveryAdvice(dbType: number, type?: number) {
  switch (dbType) {
    case 0:
      return type === 0
        ? '变更前保存建表语句与数据快照，按原定义准备反向 DDL。'
        : '开启备份并确认 binlog 可用。执行后核对生成的回滚 SQL，再另行提单。';
    case 1:
      return '保留变更前快照和原始定义。必要时按时间点恢复到隔离库，比对后提交补偿 SQL。';
    case 2:
      return type === 0
        ? '保存原集合与索引定义，按原配置重建。'
        : '按文档 ID 核对前镜像和当前值，人工复核恢复计划后再补偿。';
    case 3:
      return '记录键类型、原值和过期时间。人工复核恢复计划，按剩余 TTL 恢复，避免覆盖新值。';
    case 4:
      return '先备份受影响的表或分区，保留原表结构与导入批次，必要时从备份恢复。';
    case 5:
      return '先创建表快照，记录行键、列族、时间戳与版本，按版本核对后恢复。';
    default:
      return '请在执行前确认备份和恢复步骤。';
  }
}

const sqlTemplates = [
  [
    '更新数据',
    'UPDATE {{table}} SET {{column}} = {{value}} WHERE id = {{id}};',
  ],
  ['新增字段', 'ALTER TABLE {{table}} ADD COLUMN {{column}} INT DEFAULT 0;'],
  ['创建索引', 'CREATE INDEX {{index}} ON {{table}} ({{column}});'],
];
export function templates(kind: string, access?: string): string[][] {
  switch (kind) {
    case 'mysql':
    case 'postgres':
      return sqlTemplates;
    case 'doris':
      return [
        sqlTemplates[1],
        ['插入数据', 'INSERT INTO {{table}} ({{column}}) VALUES ({{value}});'],
      ];
    case 'mongodb':
      return [
        [
          '插入文档',
          '{"insert":"{{collection}}","documents":[{"_id":"{{id}}","value":"{{value}}"}]}',
        ],
        [
          '更新文档',
          '{"update":"{{collection}}","updates":[{"q":{"_id":"{{id}}"},"u":{"$set":{"value":"{{value}}"}},"multi":false}]}',
        ],
      ];
    case 'redis':
      return [
        ['设置键值', 'SET {{key}} {{value}} EX {{seconds}}'],
        ['设置过期时间', 'EXPIRE {{key}} {{seconds}}'],
      ];
    case 'hbase':
      if (access === 'ddl')
        return [
          [
            '创建表',
            '{"op":"create_table","table":"{{table}}","family":"{{family}}","max_versions":3,"ttl_seconds":86400}',
          ],
        ];
      if (access === 'dml')
        return [
          [
            '写入版本',
            '{"op":"put","table":"{{table}}","row":{"encoding":"utf8","value":"{{row}}"},"family":"{{family}}","qualifier":{"encoding":"utf8","value":"{{column}}"},"timestamp":{{timestamp}},"value":{"encoding":"utf8","value":"{{value}}"}}',
          ],
        ];
      return [];
    default:
      return [];
  }
}
export const hasPlaceholders = (text: string) => /\{\{[a-z_]+\}\}/.test(text);
