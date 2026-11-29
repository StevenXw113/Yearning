import { request, COMMON_URI, type Res } from '@/config/request';

export interface EngineDescriptor {
  connection_version: number;
  rules_version: number;
  db_type: number;
  kind: string;
  name: string;
  language: string;
  resource: string;
  change_types: number[];
  query: boolean;
  check: boolean;
  execute: boolean;
  indexes: boolean;
  recovery: string;
  affect_unit: string;
}

export function getEngines() {
  return request.get<Res<EngineDescriptor[]>>(`${COMMON_URI}/fetch/engines`);
}
