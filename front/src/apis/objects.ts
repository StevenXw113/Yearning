import { request, COMMON_URI, type Res } from '@/config/request';

export interface ObjectRequest {
  source_id: string;
  data_base: string;
  object: string;
  tab: string;
  sql?: string;
  cursor?: string;
}

export interface ObjectDetail {
  rows: Record<string, unknown>[];
  text?: string;
  sampled?: number;
  more?: boolean;
  cursor?: string;
}

export function inspectObject(body: ObjectRequest, signal?: AbortSignal) {
  return request.put<Res<ObjectDetail>>(`${COMMON_URI}/fetch/object`, body, {
    signal,
    feedback: 'local',
  });
}
