import { request, COMMON_URI, Res } from '@/config/request';
import { AuditorList } from '@/types';

export interface Steps {
  desc: string;
  auditor: string[];
  type?: number;
  edit?: boolean;
}

export interface RespSteps {
  version?: number;
  production?: boolean;
  id: number;
  source: string;
  steps: Steps[];
}

export interface RespTPLs extends RespSteps {
  preset?: string;
  draft: boolean;
  bindings: number;
  production_bound: boolean;
}
export function isProductionFlow(
  source: { is_production?: boolean; environment_tag?: string },
  productionTags: string[],
  productionGateway = false,
) {
  const tag = source.environment_tag?.trim().toLowerCase();
  return (
    !!source.is_production ||
    productionGateway ||
    (!!tag &&
      (['production', 'pre-production', 'prod'].includes(tag) ||
        productionTags.some((t) => t.trim().toLowerCase() === tag)))
  );
}

export function availableFlows(rows: RespTPLs[], production: boolean) {
  return rows.filter((t) => !t.draft && !!t.production === production);
}

export function createFlow(args: RespSteps) {
  return request.post(`${COMMON_URI}/manage/tpl`, args);
}

export function getFlowProfile(id: number) {
  return request.put<Res<RespSteps>>(`${COMMON_URI}/manage/tpl`, { id: id });
}

export function getFlowList() {
  return request.get<Res<RespTPLs[]>>(`${COMMON_URI}/manage/tpl?tp=flow`);
}

export function getFlowUsers() {
  return request.get<Res<(AuditorList & { system_admin: boolean })[]>>(
    `${COMMON_URI}/manage/tpl?tp=user`,
  );
}

export function deleteFlow(id: number) {
  return request.delete(`${COMMON_URI}/manage/tpl?id=${id}`);
}
