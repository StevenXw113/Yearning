import { beforeEach, describe, expect, it, vi } from 'vitest';
import { getEngines } from '../engines';
import { DB_TYPES, dbTypeLabel, dbTypePort, loadDBTypes } from '../db';
import { request } from '@/config/request';

vi.mock('@/config/request', () => ({
  COMMON_URI: '/api/v2',
  request: { get: vi.fn() },
}));

describe('authenticated public engine catalog', () => {
  beforeEach(() => vi.clearAllMocks());

  it('requests capabilities through the existing authenticated fetch client', async () => {
    vi.mocked(request.get).mockResolvedValue({
      data: { code: 1200, payload: [] },
    });
    await getEngines();
    expect(request.get).toHaveBeenCalledWith('/api/v2/fetch/engines');
  });

  it('uses server IDs and names for source types, keeping only port defaults locally', async () => {
    vi.mocked(request.get).mockResolvedValue({
      data: {
        code: 1200,
        payload: [
          { db_type: 17, kind: 'mysql', name: 'Managed SQL' },
          { db_type: 29, kind: 'redis', name: 'Managed Redis' },
        ],
      },
    });
    await loadDBTypes();
    expect(DB_TYPES.value).toEqual([
      { value: 17, label: 'Managed SQL' },
      { value: 29, label: 'Managed Redis' },
    ]);
    expect(dbTypeLabel(29)).toBe('Managed Redis');
    expect(dbTypeLabel(999)).toBe('999');
    expect(dbTypePort(17, 1)).toBe(3306);
    expect(dbTypePort(29, 1)).toBe(6379);
    expect(dbTypePort(999, 1234)).toBe(1234);
  });
});
