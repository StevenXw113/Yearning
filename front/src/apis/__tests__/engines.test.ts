import { beforeEach, describe, expect, it, vi } from 'vitest';
import { getEngines } from '../engines';
import {
  DB_TYPES,
  dbTypeKind,
  dbTypeLabel,
  dbTypePort,
  loadDBTypes,
} from '../db';
import { request } from '@/config/request';

vi.mock('@/config/request', () => ({
  COMMON_URI: '/api',
  request: { get: vi.fn() },
}));

describe('authenticated public engine catalog', () => {
  beforeEach(() => vi.clearAllMocks());

  it('requests capabilities through the existing authenticated fetch client', async () => {
    vi.mocked(request.get).mockResolvedValue({
      data: { code: 1200, payload: [] },
    });
    await getEngines();
    expect(request.get).toHaveBeenCalledWith('/api/fetch/engines');
  });

  it('uses server IDs, names and default ports for new source types', async () => {
    vi.mocked(request.get).mockResolvedValue({
      data: {
        code: 1200,
        payload: [
          {
            db_type: 17,
            kind: 'future',
            name: 'Managed SQL',
            default_port: 4581,
          },
          {
            db_type: 29,
            kind: 'redis',
            name: 'Managed Redis',
            default_port: 6379,
          },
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
    expect(dbTypePort(17, 1)).toBe(4581);
    expect(dbTypePort(29, 1)).toBe(6379);
    expect(dbTypePort(999, 1234)).toBe(1234);
  });

  it('accepts engine descriptors without catalog version fields', async () => {
    vi.mocked(request.get).mockResolvedValue({
      data: {
        code: 1200,
        payload: [{ db_type: 2, kind: 'mongodb', name: 'MongoDB' }],
      },
    });
    await loadDBTypes();
    expect(DB_TYPES.value).toEqual([{ value: 2, label: 'MongoDB' }]);
    expect(dbTypeKind(2)).toBe('mongodb');
  });

  it('publishes every engine kind carried by the catalog', async () => {
    vi.mocked(request.get).mockResolvedValue({
      data: {
        code: 1200,
        payload: [
          { db_type: 0, kind: 'mysql', name: 'MySQL' },
          { db_type: 1, kind: 'postgres', name: 'PostgreSQL' },
          { db_type: 2, kind: 'mongodb', name: 'MongoDB' },
          { db_type: 3, kind: 'redis', name: 'Redis' },
          { db_type: 4, kind: 'doris', name: 'Doris' },
        ],
      },
    });
    await loadDBTypes();
    expect(DB_TYPES.value.map((item) => item.label)).toEqual([
      'MySQL',
      'PostgreSQL',
      'MongoDB',
      'Redis',
      'Doris',
    ]);
    expect(dbTypeKind(4)).toBe('doris');
  });
});
