import { request, COMMON_URI, Res } from '@/config/request';

export interface Timeline {
  production?: boolean;
  desc: string;
  auditor: string[];
  type: number;
}

export interface ISource {
  test_exempt?: boolean;
  batch_allowed?: boolean;
  source: string;
  source_id: string;
  idc?: string;
  // 数据源类型：0 mysql / 1 PostgreSQL / 2 mongodb / 3 redis / 4 Doris（fetch/source 会返回）
  db_type?: number;
  access?: 'dml' | 'ddl' | 'admin';
}

export interface IKindCount {
  dml: number;
  ddl: number;
  query: number;
}

export function querySourceList(type: string, idc?: string) {
  return request.get<Res<ISource[] | IKindCount>>(
    `${COMMON_URI}/fetch/source`,
    {
      params: {
        tp: type,
        idc: idc,
      },
    },
  );
}

export function queryIDCList() {
  return request.get<Res<string[]>>(`${COMMON_URI}/fetch/idc`);
}

export function querySchemaList(
  source_id: string,
  hide?: boolean,
  feedback?: 'local',
) {
  return request.get<Res<string[]>>(`${COMMON_URI}/fetch/base`, {
    feedback,
    params: {
      source_id: source_id,
      hide: hide,
    },
  });
}

export function queryTableList(
  source_id: string,
  schema: string,
  local = false,
  signal?: AbortSignal,
) {
  return request.get<Res<string[]>>(`${COMMON_URI}/fetch/table`, {
    feedback: local ? 'local' : undefined,
    signal,
    params: {
      source_id: source_id,
      data_base: schema,
    },
  });
}

export function queryTimeline(
  source_id: string,
  work_id: string,
  needs_dba_input = false,
) {
  return request.get<Res<Timeline[]>>(`${COMMON_URI}/fetch/timeline`, {
    params: {
      source_id: source_id,
      work_id: work_id,
      needs_dba_input,
    },
  });
}

export function queryHighlight(
  source_id: string,
  isField: boolean,
  schema?: string,
) {
  return request.get<Res<[]>>(`${COMMON_URI}/fetch/highlight`, {
    params: {
      source_id: source_id,
      is_field: isField,
      schema: schema,
    },
  });
}
