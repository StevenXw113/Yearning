import dayjs from 'dayjs';
import type { LocationQuery } from 'vue-router';
import type { OrderExpr } from '@/apis/orderPostApis';
import type { QueryExpr } from '@/apis/query';

const recentPicker = (query: LocationQuery) =>
  query.days === '30'
    ? [
        dayjs().subtract(29, 'day').startOf('day').format('YYYY-MM-DD HH:mm'),
        dayjs().endOf('day').format('YYYY-MM-DD HH:mm'),
      ]
    : undefined;

export const orderListFilters = (query: LocationQuery): OrderExpr => ({
  type: query.type === '0' ? 0 : query.type === '1' ? 1 : 2,
  status: query.status === '2' ? 2 : 8,
  text: '',
  username: '',
  work_id: '',
  picker: recentPicker(query),
});

export const queryListFilters = (query: LocationQuery): QueryExpr => ({
  status: 7,
  username: '',
  work_id:
    typeof query.work_id === 'string' && /^[0-9]{1,20}$/.test(query.work_id)
      ? query.work_id
      : '',
  export: 0,
  real_name: '',
  picker: recentPicker(query),
});
