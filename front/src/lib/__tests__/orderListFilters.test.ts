import { afterEach, describe, expect, it, vi } from 'vitest';
import { orderListFilters, queryListFilters } from '../orderListFilters';

afterEach(() => vi.useRealTimers());
describe('homepage order links', () => {
  it('uses exactly 30 calendar dates including today for both lists', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 10, 30, 14, 30));
    const picker = ['2026-11-01 00:00', '2026-11-30 23:59'];
    expect(orderListFilters({ type: '0', days: '30' })).toMatchObject({
      type: 0,
      picker,
    });
    expect(orderListFilters({ type: '1', days: '30' })).toMatchObject({
      type: 1,
      picker,
    });
    expect(orderListFilters({ status: '2', days: '30' })).toMatchObject({
      status: 2,
      picker,
    });
    expect(queryListFilters({ scope: 'mine', days: '30' })).toMatchObject({
      status: 7,
      picker,
    });
  });
  it('only accepts a single numeric query order number', () => {
    expect(queryListFilters({ scope: 'mine', work_id: '123' }).work_id).toBe(
      '123',
    );
    for (const work_id of [['1', '2'], '%', '1-2', ' 22'])
      expect(queryListFilters({ work_id }).work_id).toBe('');
  });
  it('keeps ordinary list defaults and ignores unsupported link parameters', () => {
    expect(orderListFilters({})).toMatchObject({
      type: 2,
      status: 8,
      picker: undefined,
    });
    expect(
      orderListFilters({ type: ['1', '0'], status: 'abc', days: '999' }),
    ).toMatchObject({ type: 2, status: 8, picker: undefined });
    expect(queryListFilters({})).toMatchObject({
      status: 7,
      username: '',
      picker: undefined,
    });
  });
});
