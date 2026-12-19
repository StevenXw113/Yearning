import { request, COMMON_URI, type Res } from '@/config/request';
import type { EngineDescriptor } from '@/types/contracts.generated';

export type { EngineDescriptor };

export function getEngines() {
  return request.get<Res<EngineDescriptor[]>>(`${COMMON_URI}/fetch/engines`);
}
