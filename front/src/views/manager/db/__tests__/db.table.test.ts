import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import CTable from '@/components/table/table.vue';
import { loadDBTypes } from '@/apis/db';
import { request } from '@/config/request';
import DBTable from '../dbTable.vue';

vi.mock('@/config/request', () => ({
  COMMON_URI: '/api/v2',
  request: { get: vi.fn(), put: vi.fn() },
}));
vi.mock('@/apis/rules', () => ({
  getCustomRulesList: vi.fn().mockResolvedValue({ data: { payload: [] } }),
}));
vi.mock('../dbModal.vue', () => ({ default: { template: '<div />' } }));

const cases = [
  {
    name: 'Mongo URI',
    db_type: 2,
    connection: {
      version: 1,
      kind: 'mongodb',
      mongodb: {
        address: 'mongodb://m1:27017,m2:27017/?replicaSet=rs0',
        port: 0,
        auth_db: 'admin',
      },
    },
    expected: 'mongodb://m1:27017,m2:27017/?replicaSet=rs0',
  },
  {
    name: 'Mongo seeds',
    db_type: 2,
    connection: {
      version: 1,
      kind: 'mongodb',
      mongodb: { address: 'm1:27017,m2:27018', port: 0, auth_db: '' },
    },
    expected: 'm1:27017,m2:27018',
  },
  {
    name: 'Redis seeds',
    db_type: 3,
    connection: {
      version: 1,
      kind: 'redis',
      redis: { address: 'r1:6379,r2:6380', port: 0, mode: 'cluster' },
    },
    expected: 'r1:6379,r2:6380',
  },
  {
    name: 'Redis standalone',
    db_type: 3,
    connection: {
      version: 1,
      kind: 'redis',
      redis: { address: 'redis.internal', port: 6379, mode: 'standalone' },
    },
    expected: 'redis.internal',
  },
  { name: 'legacy Mongo', db_type: 2, connection: null, expected: '—' },
  { name: 'legacy Redis', db_type: 3, connection: null, expected: '—' },
  {
    name: 'Mongo wrong kind',
    db_type: 2,
    connection: {
      version: 1,
      kind: 'redis',
      redis: { address: 'wrong.internal', port: 6379, mode: 'standalone' },
    },
    expected: '—',
  },
  {
    name: 'Redis unsupported version',
    db_type: 3,
    connection: {
      version: 2,
      kind: 'redis',
      redis: { address: 'future.internal', port: 6379, mode: 'standalone' },
    },
    expected: '—',
  },
  {
    name: 'MySQL',
    db_type: 0,
    connection: null,
    expected: 'old-mysql.internal',
  },
  {
    name: 'PostgreSQL',
    db_type: 1,
    connection: null,
    expected: 'old-postgres.internal',
  },
  {
    name: 'Doris',
    db_type: 4,
    connection: null,
    expected: 'old-doris.internal',
  },
];

enableAutoUnmount(afterEach);
beforeEach(async () => {
  vi.clearAllMocks();
  vi.mocked(request.get).mockResolvedValue({
    data: {
      payload: [
        { db_type: 0, kind: 'mysql', name: 'MySQL' },
        { db_type: 1, kind: 'postgres', name: 'PostgreSQL' },
        { db_type: 2, kind: 'mongodb', name: 'MongoDB', connection_version: 1 },
        { db_type: 3, kind: 'redis', name: 'Redis', connection_version: 1 },
        { db_type: 4, kind: 'doris', name: 'Doris' },
      ],
    },
  });
  await loadDBTypes();
  vi.mocked(request.put).mockResolvedValue({
    data: {
      payload: {
        page: cases.length,
        data: cases.map((entry, index) => ({
          ...entry,
          source: entry.name,
          source_id: String(index),
          ip: entry.expected.startsWith('old-')
            ? entry.expected
            : 'stale-legacy.internal',
          is_query: 2,
        })),
      },
    },
  });
});

async function showTable() {
  const wrapper = mount(DBTable, {
    global: {
      plugins: [Antd, i18n],
      components: { CTable },
      stubs: { DBTableSearch: true },
    },
  });
  await flushPromises();
  return wrapper;
}

describe('datasource list addresses', () => {
  it('shows typed Mongo/Redis addresses without legacy fallback and keeps SQL IPs', async () => {
    const wrapper = await showTable();
    const rows = wrapper.findAll('tbody tr.ant-table-row');
    expect(rows).toHaveLength(cases.length);
    cases.forEach((entry, index) => {
      expect
        .soft(rows[index].findAll('td')[3].text(), entry.name)
        .toBe(entry.expected);
    });
  });

  it('forwards address searches through the existing IP search parameter', async () => {
    const wrapper = await showTable();
    const expr = { source: '', ip: 'r2:6380', idc: '', is_query: -1 };
    wrapper.findComponent({ name: 'DBTableSearch' }).vm.$emit('search', expr);
    await flushPromises();
    expect(request.put).toHaveBeenLastCalledWith('/api/v2/manage/db', {
      expr,
      current: 1,
      pageSize: 10,
    });
  });
});
