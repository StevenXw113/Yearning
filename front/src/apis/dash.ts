import { request, COMMON_URI } from '@/config/request';

export interface SourceRankEntry {
  source: string;
  count: number;
}

export interface DailyActivity {
  date: string;
  total_order: number;
  total_query: number;
}

export interface DashboardBanner {
  order: number;
  query: number;
  source: number;
  user: number;
  self_dml: number;
  self_ddl: number;
  self_query: number;
  self_audit: number;
  window_days: number;
  total_order: DailyActivity[] | null;
}

export function getBannerContext() {
  return request.get<{ payload: DashboardBanner | null }>(
    `${COMMON_URI}/dash/banner`,
  );
}

export function getTopContext() {
  return request.get<{ payload: SourceRankEntry[] | null }>(
    `${COMMON_URI}/dash/top`,
  );
}
