import type { IRedisKeyDetail } from '@/apis/query';

export interface Preview {
  schema: string;
  title: string;
  sql: string;
  redis?: IRedisKeyDetail;
}
