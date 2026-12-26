import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  enableAutoUnmount,
  flushPromises,
  mount,
  type VueWrapper,
} from '@vue/test-utils';
import { createPinia } from 'pinia';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import { request } from '@/config/request';
import { getRuleSets } from '@/apis/rules';
import DBForm from '../dbForm.vue';
import DBModal from '../dbModal.vue';

vi.mock('@/config/request', () => ({
  COMMON_URI: '/api',
  request: { get: vi.fn(), post: vi.fn() },
}));
vi.mock('@/apis/rules', async original => ({
  ...await original<typeof import('@/apis/rules')>(),
  getRuleSets: vi.fn().mockResolvedValue({ data: { payload: [] } }),
}));
vi.mock('@/apis/flow', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/apis/flow')>()),
  getFlowProfile: vi
    .fn()
    .mockResolvedValue({ data: { payload: { steps: [] } } }),
}));
vi.mock('@/apis/source', () => ({
  querySchemaList: vi.fn().mockResolvedValue({ data: { payload: [] } }),
}));

const submitted: { url: unknown; body: unknown }[] = [];

const catalog = [
  { db_type: 0, kind: 'mysql', default_port: 3306, name: 'MySQL' },
  { db_type: 1, kind: 'postgres', default_port: 5432, name: 'PostgreSQL' },
  { db_type: 2, kind: 'mongodb', default_port: 27017, name: 'MongoDB' },
  { db_type: 3, kind: 'redis', default_port: 6379, name: 'Redis' },
  { db_type: 4, kind: 'doris', default_port: 9030, name: 'Doris' },
].map((engine) => ({
  ...engine,
  language: 'sql',
  resource: 'table',
  change_types: [0, 1],
  query: true,
  check: true,
  execute: true,
  indexes: true,
  recovery: 'none',
  affect_unit: 'row',
}));

// 目录请求与其它设置请求分开控制，避免表单额外的 getSettingInfo 影响一次性 mock。
let catalogResponse: () => Promise<unknown>;

function field(wrapper: VueWrapper, name: string) {
  return wrapper
    .findAllComponents({ name: 'AFormItem' })
    .find((item) => item.props('name') === name)!;
}

async function selectType(wrapper: VueWrapper, value: number) {
  const select = field(wrapper, 'db_type').findComponent({ name: 'ASelect' });
  await select.vm.$emit('update:value', value);
  await select.vm.$emit('change', value);
}

async function mountForm() {
  const wrapper = mount(DBForm, {
    global: { plugins: [createPinia(), Antd, i18n] },
  });
  await flushPromises();
  return wrapper;
}

enableAutoUnmount(afterEach);
beforeEach(() => {
  vi.clearAllMocks();
  catalogResponse = async () => ({ data: { code: 1200, payload: catalog } });
  vi.mocked(request.get).mockImplementation(async (url: unknown) => {
    if (String(url).includes('/fetch/engines')) return catalogResponse();
    return { data: { code: 1200, payload: { other: {} } } };
  });
  submitted.length = 0;
  vi.mocked(request.post).mockImplementation(async (url, body) => {
    submitted.push({ url, body: JSON.parse(JSON.stringify(body)) });
    return { data: { code: 1200 } };
  });
});

describe('source engine forms', () => {
  it('按注册目录选择新增类型、隔离同类型自定义集，切换类型回到 0', async () => {
    catalogResponse = async () => ({
      data: {
        code: 1200,
        payload: [
          ...catalog,
          { ...catalog[0], db_type: 87, kind: 'future', name: 'Future' },
        ],
      },
    });
    const item = {
      id: 88,
      version: 3,
      desc: 'Future custom',
      dialect: 'future',
      scope: 'data_source',
      definition: {
        dialect: 'future',
        scope: 'data_source',
        settings: {},
        rules: [],
      },
    };
    vi.mocked(getRuleSets, { partial: true }).mockResolvedValueOnce({
      data: {
        code: 1200,
        text: '',
        payload: [
          item,
          { ...item, id: 90, default_key: 'future', desc: 'hidden default' },
        ],
      },
    });
    const w = await mountForm();
    const ruleSelect = () =>
      w
        .findAllComponents({ name: 'AFormItem' })
        .find((f) => f.props('label') === i18n.global.t('common.rules'))!
        .getComponent({ name: 'ASelect' });
    await selectType(w, 87);
    expect(ruleSelect().props('value')).toBe(0);
    await ruleSelect().vm.$emit('update:value', 88);
    expect(ruleSelect().text()).toContain('Future custom');
    await ruleSelect().vm.$emit('update:value', 90);
    expect(ruleSelect().text()).not.toContain('hidden default');
    await selectType(w, 0);
    expect(ruleSelect().props('value')).toBe(0);
    await ruleSelect().vm.$emit('update:value', 88);
    expect(ruleSelect().text()).not.toContain('Future custom');
  });
  it('creates and edits a read-only HBase source without credentials or a change workflow', async () => {
    catalogResponse = async () => ({
      data: {
        code: 1200,
        payload: [
          ...catalog,
          {
            ...catalog[0],
            db_type: 5,
            kind: 'hbase',
            default_port: 9090,
            custom_rules_for_changes: true,
            name: 'HBase',
            language: 'json',
            execute: false,
            change_types: [],
            indexes: false,
          },
        ],
      },
    });
    const wrapper = await mountForm();
    await (
      wrapper.vm as unknown as { fill: (source: object) => Promise<void> }
    ).fill({
      db_type: 0,
      idc: 'lab',
      source: 'events',
      principal: 'admin',
      username: 'old',
      password: 'old',
      is_query: 2,
      flow_id: 1,
    });
    await selectType(wrapper, 5);
    expect(wrapper.text()).toContain('系统默认规则');
    for (const key of ['username', 'password', 'flow_id'])
      expect(field(wrapper, key)).toBeUndefined();
    expect(
      field(wrapper, 'is_query')
        .findComponent({ name: 'ARadioGroup' })
        .props('disabled'),
    ).toBe(true);
    for (const [name, value] of Object.entries({
      ip: 'gateway',
      hbaseNamespace: 'demo',
      hbaseProbeTable: 'events',
    })) {
      await field(wrapper, name)
        .findComponent({ name: 'AInput' })
        .vm.$emit('update:value', value);
    }
    await wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (b) =>
          b.text().replace(/\s/g, '') ===
          i18n.global.t('common.create').replace(/\s/g, ''),
      )!
      .trigger('click');
    await vi.waitFor(() => expect(request.post).toHaveBeenCalled());
    const created = (submitted[0].body as { db: Record<string, unknown> }).db;
    expect(created).toMatchObject({
      db_type: 5,
      rule_id: 0,
      is_query: 1,
      environment_tag: 'test',
      flow_id: 0,
      password: '',
      username: '',
      connection: {
        hbase: {
          address: 'gateway',
          port: 9090,
          namespace: 'demo',
          probe_table: 'events',
        },
      },
    });
    const policy = {
      id: 9,
      version: 1,
      desc: 'read rules',
      dialect: 'hbase',
      scope: 'data_source',
      definition: {
        dialect: 'hbase',
        scope: 'data_source',
        settings: {
          production_audit_required: false,
          audit_unavailable: '',
          execution_timeout_ms: 0,
          max_result_rows: 0,
          max_result_bytes: 0,
          max_affect_rows: 0,
        },
        rules: [
          { id: 'HBaseForceMask', enabled: true, level: 'error' as const },
        ],
      },
    };
    const modal = mount(DBModal, {
      props: {
        rules: [
          policy,
          { ...policy, id: 11, default_key: 'hbase', desc: 'system' },
          {
            id: 10,
            version: 1,
            desc: 'old',
            dialect: 'hbase',
            scope: 'data_source',
            definition: { ...policy.definition, dialect: 'other' },
          },
        ],
      },
      global: { plugins: [createPinia(), Antd, i18n] },
    });
    await (
      modal.vm as unknown as { fillInfo: (s: object) => Promise<void> }
    ).fillInfo({ ...created, source_id: 'hb', rule_id: 10 });
    await flushPromises();
    expect(field(modal, 'username')).toBeUndefined();
    await modal.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    expect(submitted).toHaveLength(1);
    await modal
      .getComponent({ name: 'ACollapse' })
      .vm.$emit('update:activeKey', ['advanced']);
    await flushPromises();
    const ruleSelect = modal
      .findAllComponents({ name: 'AFormItem' })
      .find((item) => item.props('label') === i18n.global.t('common.rules'))!
      .getComponent({ name: 'ASelect' });
    await ruleSelect.vm.$emit('update:value', 11);
    await modal.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    expect(submitted).toHaveLength(1);
    await ruleSelect.vm.$emit('update:value', 9);
    expect(ruleSelect.text()).toContain('read rules');
    await field(modal, 'hbaseProbeTable')
      .findComponent({ name: 'AInput' })
      .vm.$emit('update:value', 'other');
    await modal.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    expect(submitted[1].body).toMatchObject({
      tp: 'edit',
      db: {
        source_id: 'hb',
        rule_id: 9,
        connection: { hbase: { namespace: 'demo', probe_table: 'other' } },
      },
    });
  });
  it('creates PostgreSQL with an explicit database, TLS mode and separate credentials', async () => {
    const wrapper = await mountForm();
    (wrapper.vm as unknown as { fill: (source: object) => void }).fill({
      idc: 'test',
      source: 'postgres-business',
      db_type: 1,
      ip: 'stale-host',
      port: 1234,
      username: 'business_reader',
      password: "p a'ss\\word",
      is_query: 2,
      flow_id: 1,
      principal: 'admin',
      connection: {
        kind: 'postgres',
        postgres: {
          address: 'pg.internal',
          port: 5432,
          database: 'business',
          ssl_mode: 'verify-full',
        },
      },
    });
    await flushPromises();
    expect(field(wrapper, 'pgDatabase').text()).toContain('schema');
    expect(
      field(wrapper, 'pgDatabase')
        .findComponent({ name: 'AInput' })
        .props('value'),
    ).toBe('business');
    expect(
      field(wrapper, 'pgSSLMode')
        .findComponent({ name: 'ASelect' })
        .props('value'),
    ).toBe('verify-full');
    expect(field(wrapper, 'redisMode')).toBeUndefined();
    await wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (button) =>
          button.text().replace(/\s/g, '') ===
          i18n.global.t('common.create').replace(/\s/g, ''),
      )!
      .trigger('click');
    await vi.waitFor(() => expect(request.post).toHaveBeenCalled());
    const payload = (submitted[0].body as { db: Record<string, unknown> }).db;
    expect(payload).toMatchObject({
      username: 'business_reader',
      password: "p a'ss\\word",
      connection: {
        kind: 'postgres',
        postgres: {
          address: 'pg.internal',
          port: 5432,
          database: 'business',
          ssl_mode: 'verify-full',
        },
      },
    });
    for (const key of ['ip', 'port', 'pgDatabase', 'pgSSLMode'])
      expect(payload).not.toHaveProperty(key);
  });

  it('requires PostgreSQL reconfiguration and saves the edited database and TLS mode', async () => {
    const wrapper = mount(DBModal, {
      props: { rules: [] },
      global: { plugins: [createPinia(), Antd, i18n] },
    });
    await (
      wrapper.vm as unknown as { fillInfo: (source: object) => Promise<void> }
    ).fillInfo({
      db_type: 1,
      source_id: 'postgres-old',
      ip: 'stale-host',
      port: 1234,
      flow_id: 1,
      password: '',
      ca_file: '',
    });
    await flushPromises();
    expect(
      field(wrapper, 'ip').findComponent({ name: 'AInput' }).props('value'),
    ).toBe('');
    await wrapper.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    expect(request.post).not.toHaveBeenCalled();
    await field(wrapper, 'ip')
      .findComponent({ name: 'AInput' })
      .vm.$emit('update:value', 'new-pg.internal');
    await field(wrapper, 'pgDatabase')
      .findComponent({ name: 'AInput' })
      .vm.$emit('update:value', 'business');
    await field(wrapper, 'pgSSLMode')
      .findComponent({ name: 'ASelect' })
      .vm.$emit('update:value', 'require');
    await wrapper.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    const payload = (submitted[0].body as { db: Record<string, unknown> }).db;
    expect(payload).toMatchObject({
      source_id: 'postgres-old',
      password: '',
      connection: {
        kind: 'postgres',
        postgres: {
          address: 'new-pg.internal',
          port: 5432,
          database: 'business',
          ssl_mode: 'require',
        },
      },
    });
    expect(payload).not.toHaveProperty('ca_file');
    expect(payload).not.toHaveProperty('ip');
    expect(payload).not.toHaveProperty('port');
  });

  it('loads the public catalog and offers explicit Redis modes with seeds help', async () => {
    const wrapper = await mountForm();
    expect(request.get).toHaveBeenCalledWith('/api/fetch/engines');
    await selectType(wrapper, 4);
    expect(field(wrapper, 'db_type').text()).toContain('Doris');
    expect(field(wrapper, 'redisMode')).toBeUndefined();
    await selectType(wrapper, 3);
    const mode = field(wrapper, 'redisMode').findComponent({
      name: 'ASelect',
    });
    expect(mode.props('value')).toBe('standalone');
    expect(mode.props('options')).toEqual([
      { value: 'standalone', label: 'Standalone' },
      { value: 'cluster', label: 'Cluster' },
      { value: 'proxy', label: '代理（当前仅连接与只读查询）' },
    ]);
    expect(field(wrapper, 'ip').text()).toContain('seeds');
    expect(
      field(wrapper, 'port')
        .findComponent({ name: 'AInputNumber' })
        .props('value'),
    ).toBe(6379);
  });

  it.each([
    { mode: 'standalone', address: 'r1:6379' },
    { mode: 'cluster', address: 'r1:6379,r2:6380' },
    { mode: 'proxy', address: 'proxy:6379' },
  ])(
    'submits explicit Redis $mode mode with optional credentials and unchanged seeds',
    async ({ mode, address }) => {
      const wrapper = await mountForm();
      (wrapper.vm as unknown as { fill: (source: object) => void }).fill({
        idc: 'test',
        source: 'cache',
        ip: 'ignored-value',
        port: 1234,
        connection: {
          kind: 'redis',
          redis: { address, port: 6379, mode: 'standalone' },
        },
        username: '',
        password: '',
        is_query: 2,
        flow_id: 1,
        principal: 'admin',
        db_type: 3,
        rule_id: 0,
        auth_database: '',
      });
      await flushPromises();
      const modeSelect = field(wrapper, 'redisMode').findComponent({
        name: 'ASelect',
      });
      await modeSelect.vm.$emit('update:value', mode);
      await wrapper
        .findAllComponents({ name: 'AButton' })
        .find(
          (button) =>
            button.text().replace(/\s/g, '') ===
            i18n.global.t('common.create').replace(/\s/g, ''),
        )!
        .trigger('click');
      await vi.waitFor(() => expect(request.post).toHaveBeenCalled());
      expect(submitted).toContainEqual({
        url: '/api/manage/db',
        body: expect.objectContaining({
          tp: 'create',
          db: expect.objectContaining({
            connection: {
              kind: 'redis',
              redis: { address, port: 6379, mode },
            },
          }),
        }),
      });
      const payload = (submitted[0].body as { db: object }).db;
      expect(payload).not.toHaveProperty('redis_mode');
      expect(payload).not.toHaveProperty('ip');
      expect(payload).not.toHaveProperty('port');
    },
  );

  it('submits Mongo URI and auth database in connection with separate credentials', async () => {
    const wrapper = await mountForm();
    (wrapper.vm as unknown as { fill: (source: object) => void }).fill({
      idc: 'test',
      source: 'mongo',
      ip: 'ignored-value',
      port: 1234,
      connection: {
        kind: 'mongodb',
        mongodb: {
          address: 'mongodb+srv://cluster.example/app?authSource=admin',
          port: 0,
          auth_db: 'accounts',
        },
      },
      username: 'user',
      password: 'private-secret',
      is_query: 2,
      flow_id: 1,
      principal: 'admin',
      db_type: 2,
      rule_id: 0,
      auth_database: '',
    });
    await flushPromises();
    expect(field(wrapper, 'ip').text()).toContain('mongodb+srv://');
    expect(field(wrapper, 'ip').text()).toContain('seeds');
    expect(
      field(wrapper, 'port')
        .findComponent({ name: 'AInputNumber' })
        .props('disabled'),
    ).toBe(true);
    await wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (button) =>
          button.text().replace(/\s/g, '') ===
          i18n.global.t('common.create').replace(/\s/g, ''),
      )!
      .trigger('click');
    await vi.waitFor(() => expect(request.post).toHaveBeenCalled());
    expect(submitted).toContainEqual({
      url: '/api/manage/db',
      body: expect.objectContaining({
        tp: 'create',
        db: expect.objectContaining({
          db_type: 2,
          username: 'user',
          password: 'private-secret',
          connection: {
            kind: 'mongodb',
            mongodb: {
              address: 'mongodb+srv://cluster.example/app?authSource=admin',
              port: 0,
              auth_db: 'accounts',
            },
          },
        }),
      }),
    });
  });

  it.each([2, 3])(
    'blocks URI credentials for engine %s before a connection test',
    async (dbType) => {
      const wrapper = await mountForm();
      await selectType(wrapper, dbType);
      await field(wrapper, 'ip')
        .findComponent({ name: 'AInput' })
        .vm.$emit(
          'update:value',
          dbType === 2
            ? 'mongodb://user:private-secret@m1'
            : 'redis://user:private-secret@r1',
        );
      await wrapper
        .findAllComponents({ name: 'AButton' })
        .find(
          (button) =>
            button.text().replace(/\s/g, '') ===
            i18n.global.t('db.test').replace(/\s/g, ''),
        )!
        .trigger('click');
      await flushPromises();
      expect(request.post).not.toHaveBeenCalled();
      expect(
        wrapper
          .findAllComponents({ name: 'AAlert' })
          .some((alert) => String(alert.props('message')).includes('URI')),
      ).toBe(true);
    },
  );

  it.each([
    'user:secret@r1:6379',
    'redis://r1:6379?password=hidden',
    'mongodb://m1:27017/?authMechanismProperties=TOKEN:hidden',
  ])('blocks hidden credentials in %s', async (address) => {
    const wrapper = await mountForm();
    await selectType(wrapper, address.startsWith('mongodb') ? 2 : 3);
    await field(wrapper, 'ip')
      .findComponent({ name: 'AInput' })
      .vm.$emit('update:value', address);
    await wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (button) =>
          button.text().replace(/\s/g, '') ===
          i18n.global.t('db.test').replace(/\s/g, ''),
      )!
      .trigger('click');
    await flushPromises();
    expect(request.post).not.toHaveBeenCalled();
  });

  it('keeps MySQL port and required credentials', async () => {
    const wrapper = await mountForm();
    expect(
      field(wrapper, 'port')
        .findComponent({ name: 'AInputNumber' })
        .props('value'),
    ).toBe(3306);
    expect(field(wrapper, 'ip').props('extra')).toBe('');
    const form = wrapper.findComponent({ name: 'AForm' });
    await expect(
      form.vm.validateFields(['username', 'password']),
    ).rejects.toMatchObject({
      errorFields: expect.arrayContaining([
        expect.objectContaining({ name: ['username'] }),
        expect.objectContaining({ name: ['password'] }),
      ]),
    });
  });

  it.each(['standalone', 'cluster', 'proxy'])(
    'edits Redis %s using the canonical connection configuration',
    async (mode) => {
      const original = {
        db_type: 3,
        source_id: 'redis-id',
        flow_id: 1,
        ip: 'stale-host',
        port: 1234,
        redis_mode: 'proxy',
        connection: {
          kind: 'redis',
          redis: { address: 'r1:6379,r2:6380', port: 6379, mode },
        },
        exclude_db_list: '',
        insulate_word_list: '',
      };
      const wrapper = mount(DBModal, {
        props: { rules: [] },
        global: { plugins: [createPinia(), Antd, i18n] },
      });
      await (
        wrapper.vm as unknown as { fillInfo: (source: object) => Promise<void> }
      ).fillInfo(original);
      await flushPromises();
      expect(
        field(wrapper, 'ip').findComponent({ name: 'AInput' }).props('value'),
      ).toBe('r1:6379,r2:6380');
      expect(
        field(wrapper, 'redisMode')
          .findComponent({ name: 'ASelect' })
          .props('value'),
      ).toBe(mode);
      await field(wrapper, 'redisMode')
        .findComponent({ name: 'ASelect' })
        .vm.$emit('update:value', 'cluster');
      await wrapper.findComponent({ name: 'AModal' }).vm.$emit('ok');
      await flushPromises();
      expect(submitted).toContainEqual({
        url: '/api/manage/db',
        body: expect.objectContaining({
          tp: 'edit',
          db: expect.objectContaining({
            source_id: 'redis-id',
            connection: {
              kind: 'redis',
              redis: {
                address: 'r1:6379,r2:6380',
                port: 6379,
                mode: 'cluster',
              },
            },
          }),
        }),
      });
      const payload = (submitted[0].body as { db: object }).db;
      expect(payload).not.toHaveProperty('redis_mode');
      expect(payload).not.toHaveProperty('ip');
      expect(payload).not.toHaveProperty('port');
      expect(original.connection.redis.mode).toBe(mode);
    },
  );

  it.each([false, true])('drops the retired datasource execution policy (auto: %s)', async (auto) => {
    const wrapper = mount(DBModal, {
      props: { rules: [] },
      global: { plugins: [createPinia(), Antd, i18n] },
    });
    await (wrapper.vm as unknown as { fillInfo: (source: object) => Promise<void> }).fillInfo({
      db_type: 3, source_id: 'saved', source: 'prod', flow_id: 1,
      environment_tag: 'prod', is_query: 0, production_auto: auto,
      connection: { kind: 'redis', redis: { address: 'redis.internal', port: 6379, mode: 'standalone' } },
      password: '',
    });
    await flushPromises();
    expect(wrapper.findComponent({ name: 'AModal' }).text()).not.toContain('生产审批通过后');
    expect(wrapper.findAllComponents({ name: 'ARadioGroup' }).some((item) => item.text().includes('平台自动入队执行'))).toBe(false);
    await wrapper.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    expect(submitted[0].body).toMatchObject({ tp: 'edit' });
    expect(submitted[0].body).not.toHaveProperty('db.production_auto');
  });

  it('omits untouched TLS fields when editing a safe list row, including after opening TLS inputs', async () => {
    const wrapper = mount(DBModal, {
      props: { rules: [] },
      global: { plugins: [createPinia(), Antd, i18n] },
    });
    await (
      wrapper.vm as unknown as { fillInfo: (source: object) => Promise<void> }
    ).fillInfo({
      db_type: 3,
      source_id: 'saved',
      source: 'before',
      flow_id: 1,
      connection: {
        kind: 'redis',
        redis: { address: 'redis.internal', port: 6379, mode: 'standalone' },
      },
      password: '',
      ca_file: '',
      cert: '',
      key_file: '',
    });
    await flushPromises();
    await wrapper
      .findComponent({ name: 'ACollapse' })
      .vm.$emit('update:activeKey', ['advanced']);
    await flushPromises();
    await wrapper
      .findAllComponents({ name: 'ASwitch' })
      .find(
        (item) => item.props('checkedChildren') === i18n.global.t('db.ssl'),
      )!
      .vm.$emit('update:checked', true);
    await flushPromises();
    await field(wrapper, 'source')
      .findComponent({ name: 'AInput' })
      .vm.$emit('update:value', 'renamed');
    await wrapper.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    const payload = (submitted[0].body as { db: Record<string, unknown> }).db;
    expect(payload.source).toBe('renamed');
    expect(payload.source_id).toBe('saved');
    for (const key of ['ca_file', 'cert', 'key_file'])
      expect(payload).not.toHaveProperty(key);
  });

  it('submits deliberate TLS replacements and clears while leaving other fields absent', async () => {
    const wrapper = mount(DBModal, {
      props: { rules: [] },
      global: { plugins: [createPinia(), Antd, i18n] },
    });
    await (
      wrapper.vm as unknown as { fillInfo: (source: object) => Promise<void> }
    ).fillInfo({
      db_type: 3,
      source_id: 'saved',
      flow_id: 1,
      connection: {
        kind: 'redis',
        redis: { address: 'redis.internal', port: 6379, mode: 'standalone' },
      },
      password: '',
      ca_file: '',
      cert: '',
      key_file: '',
    });
    await flushPromises();
    await wrapper
      .findComponent({ name: 'ACollapse' })
      .vm.$emit('update:activeKey', ['advanced']);
    await flushPromises();
    await wrapper
      .findAllComponents({ name: 'ASwitch' })
      .find(
        (item) => item.props('checkedChildren') === i18n.global.t('db.ssl'),
      )!
      .vm.$emit('update:checked', true);
    await flushPromises();
    const inputs = wrapper.findAllComponents({ name: 'ATextarea' });
    await inputs[1].vm.$emit('update:value', 'replacement-cert');
    await inputs[2].vm.$emit('update:value', 'temporary');
    await inputs[2].vm.$emit('update:value', '');
    await wrapper.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    const payload = (submitted[0].body as { db: Record<string, unknown> }).db;
    expect(payload.cert).toBe('replacement-cert');
    expect(payload.key_file).toBe('');
    expect(payload).not.toHaveProperty('ca_file');
  });

  it('requires Redis records without connection config to be reconfigured without reading old fields', async () => {
    const wrapper = mount(DBModal, {
      props: { rules: [] },
      global: { plugins: [createPinia(), Antd, i18n] },
    });
    await (
      wrapper.vm as unknown as { fillInfo: (source: object) => Promise<void> }
    ).fillInfo({
      db_type: 3,
      source_id: 'stale',
      ip: 'do-not-use',
      port: 1234,
      redis_mode: 'cluster',
      flow_id: 1,
      exclude_db_list: '',
      insulate_word_list: '',
    });
    await flushPromises();
    expect(
      field(wrapper, 'ip').findComponent({ name: 'AInput' }).props('value'),
    ).toBe('');
    expect(
      field(wrapper, 'redisMode')
        .findComponent({ name: 'ASelect' })
        .props('value'),
    ).toBeUndefined();
    expect(
      wrapper
        .findAllComponents({ name: 'AAlert' })
        .some((alert) => String(alert.props('message')).includes('重新配置')),
    ).toBe(true);
    await wrapper.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    expect(request.post).not.toHaveBeenCalled();
    await field(wrapper, 'ip')
      .findComponent({ name: 'AInput' })
      .vm.$emit('update:value', 'proxy:6379');
    await field(wrapper, 'redisMode')
      .findComponent({ name: 'ASelect' })
      .vm.$emit('update:value', 'proxy');
    await wrapper.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    expect(submitted).toContainEqual({
      url: '/api/manage/db',
      body: expect.objectContaining({
        db: expect.objectContaining({
          connection: {
            kind: 'redis',
            redis: { address: 'proxy:6379', port: 6379, mode: 'proxy' },
          },
        }),
      }),
    });
  });

  it('shows Mongo URI/seeds help and auth database when editing', async () => {
    const wrapper = mount(DBModal, {
      props: { rules: [] },
      global: { plugins: [createPinia(), Antd, i18n] },
    });
    await (
      wrapper.vm as unknown as { fillInfo: (source: object) => Promise<void> }
    ).fillInfo({
      db_type: 2,
      ip: 'ignored-value',
      port: 1234,
      auth_database: 'ignored-value',
      connection: {
        kind: 'mongodb',
        mongodb: {
          address: 'mongodb://m1:27017,m2:27017/?replicaSet=rs0',
          port: 0,
          auth_db: 'business',
        },
      },
      source_id: 'mongo-id',
      flow_id: 1,
      exclude_db_list: '',
      insulate_word_list: '',
    });
    await flushPromises();
    expect(field(wrapper, 'redisMode')).toBeUndefined();
    expect(field(wrapper, 'ip').text()).toContain('seeds');
    expect(
      field(wrapper, 'auth_database')
        .findComponent({ name: 'AInput' })
        .props('value'),
    ).toBe('business');
    expect(
      field(wrapper, 'port')
        .findComponent({ name: 'AInputNumber' })
        .props('disabled'),
    ).toBe(true);
    await wrapper.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    expect(submitted).toContainEqual({
      url: '/api/manage/db',
      body: expect.objectContaining({
        tp: 'edit',
        db: expect.objectContaining({
          connection: {
            kind: 'mongodb',
            mongodb: {
              address: 'mongodb://m1:27017,m2:27017/?replicaSet=rs0',
              port: 0,
              auth_db: 'business',
            },
          },
        }),
      }),
    });
  });

  it('allows retry after catalog failure and blocks submitting unknown engine types', async () => {
    let attempts = 0;
    catalogResponse = async () => {
      attempts += 1;
      if (attempts === 1) throw new Error('catalog unavailable');
      return { data: { code: 1200, payload: catalog } };
    };
    const wrapper = await mountForm();
    const error = wrapper.findComponent({ name: 'AAlert' });
    expect(error.exists()).toBe(true);
    const create = wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (button) =>
          button.text().replace(/\s/g, '') ===
          i18n.global.t('common.create').replace(/\s/g, ''),
      )!;
    expect(create.props('disabled')).toBe(true);
    await error.findComponent({ name: 'AButton' }).trigger('click');
    await flushPromises();
    expect(
      vi
        .mocked(request.get)
        .mock.calls.filter((args) =>
          String(args[0]).includes('/fetch/engines'),
        ),
    ).toHaveLength(2);
    expect(wrapper.findComponent({ name: 'AAlert' }).exists()).toBe(false);
    expect(create.props('disabled')).toBe(false);
  });

  it('uses catalog kinds instead of fixed numbers for connection fields', async () => {
    catalogResponse = async () => ({
      data: {
        code: 1200,
        payload: [{ ...catalog[3], db_type: 33, name: 'Service Redis' }],
      },
    });
    const wrapper = await mountForm();
    await selectType(wrapper, 33);
    expect(field(wrapper, 'db_type').text()).toContain('Service Redis');
    expect(field(wrapper, 'redisMode').exists()).toBe(true);
    expect(
      field(wrapper, 'port')
        .findComponent({ name: 'AInputNumber' })
        .props('value'),
    ).toBe(6379);
  });

  it('submits the selected Redis mode for connection tests', async () => {
    const wrapper = await mountForm();
    await selectType(wrapper, 3);
    await field(wrapper, 'redisMode')
      .findComponent({ name: 'ASelect' })
      .vm.$emit('update:value', 'cluster');
    await field(wrapper, 'ip')
      .findComponent({ name: 'AInput' })
      .vm.$emit('update:value', 'r1:6379,r2:6380');
    await wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (button) =>
          button.text().replace(/\s/g, '') ===
          i18n.global.t('db.test').replace(/\s/g, ''),
      )!
      .trigger('click');
    await flushPromises();
    expect(submitted).toContainEqual({
      url: '/api/manage/db',
      body: expect.objectContaining({
        tp: 'test',
        db: expect.objectContaining({
          connection: {
            kind: 'redis',
            redis: { address: 'r1:6379,r2:6380', port: 6379, mode: 'cluster' },
          },
        }),
      }),
    });
  });

  it('restores connection fields after retrying an initially unavailable catalog', async () => {
    let attempts = 0;
    catalogResponse = async () => {
      attempts += 1;
      if (attempts === 1) throw new Error('catalog unavailable');
      return {
        data: { code: 1200, payload: [{ ...catalog[3], db_type: 33 }] },
      };
    };
    const wrapper = mount(DBModal, {
      props: { rules: [] },
      global: { plugins: [createPinia(), Antd, i18n] },
    });
    await (
      wrapper.vm as unknown as { fillInfo: (source: object) => Promise<void> }
    ).fillInfo({
      db_type: 33,
      ip: 'ignored-value',
      port: 1234,
      connection: {
        kind: 'redis',
        redis: { address: 'proxy:6379', port: 6379, mode: 'proxy' },
      },
      source_id: 'redis-id',
      flow_id: 1,
    });
    await wrapper
      .findComponent({ name: 'AAlert' })
      .findComponent({ name: 'AButton' })
      .trigger('click');
    await flushPromises();
    expect(
      field(wrapper, 'ip').findComponent({ name: 'AInput' }).props('value'),
    ).toBe('proxy:6379');
    expect(
      field(wrapper, 'redisMode')
        .findComponent({ name: 'ASelect' })
        .props('value'),
    ).toBe('proxy');
  });

  it('requires Mongo records without connection config to be configured without reading old auth database or address', async () => {
    const wrapper = mount(DBModal, {
      props: { rules: [] },
      global: { plugins: [createPinia(), Antd, i18n] },
    });
    await (
      wrapper.vm as unknown as { fillInfo: (source: object) => Promise<void> }
    ).fillInfo({
      db_type: 2,
      ip: 'stale-mongo',
      port: 1234,
      auth_database: 'stale-admin',
      source_id: 'mongo-id',
      flow_id: 1,
    });
    expect(
      field(wrapper, 'ip').findComponent({ name: 'AInput' }).props('value'),
    ).toBe('');
    expect(
      field(wrapper, 'auth_database')
        .findComponent({ name: 'AInput' })
        .props('value'),
    ).toBe('');
    await wrapper.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    expect(request.post).not.toHaveBeenCalled();
    expect(
      wrapper
        .findAllComponents({ name: 'AAlert' })
        .some((alert) => String(alert.props('message')).includes('重新配置')),
    ).toBe(true);
  });

  it('blocks editing while the engine catalog is unavailable', async () => {
    vi.mocked(request.get).mockRejectedValueOnce(
      new Error('catalog unavailable'),
    );
    const wrapper = mount(DBModal, {
      props: { rules: [] },
      global: { plugins: [createPinia(), Antd, i18n] },
    });
    await (
      wrapper.vm as unknown as { fillInfo: (source: object) => Promise<void> }
    ).fillInfo({
      db_type: 3,
      ip: 'cache',
      port: 6379,
      source_id: 'redis-id',
      flow_id: 1,
      exclude_db_list: '',
      insulate_word_list: '',
    });
    await flushPromises();
    expect(
      wrapper.findComponent({ name: 'AModal' }).props('okButtonProps'),
    ).toEqual({ disabled: true });
    await wrapper
      .findComponent({ name: 'AAlert' })
      .findComponent({ name: 'AButton' })
      .trigger('click');
    await flushPromises();
    expect(
      wrapper.findComponent({ name: 'AModal' }).props('okButtonProps'),
    ).toEqual({ disabled: false });
  });

  it('defaults the datasource type to the first catalog engine', async () => {
    catalogResponse = async () => ({
      data: {
        code: 1200,
        payload: [{ ...catalog[0], db_type: 17, name: 'Managed SQL' }],
      },
    });
    const wrapper = await mountForm();
    const select = field(wrapper, 'db_type').findComponent({ name: 'ASelect' });
    expect(select.props('value')).toBe(17);
    expect(
      field(wrapper, 'port')
        .findComponent({ name: 'AInputNumber' })
        .props('value'),
    ).toBe(3306);
  });

  it('blocks creating a datasource when the engine catalog is empty', async () => {
    catalogResponse = async () => ({ data: { code: 1200, payload: [] } });
    const wrapper = await mountForm();
    const create = wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (button) =>
          button.text().replace(/\s/g, '') ===
          i18n.global.t('common.create').replace(/\s/g, ''),
      )!;
    expect(create.props('disabled')).toBe(true);
    await create.trigger('click');
    await flushPromises();
    expect(request.post).not.toHaveBeenCalled();
  });

  it('refuses to save a datasource whose engine is missing from the catalog', async () => {
    const wrapper = mount(DBModal, {
      props: { rules: [] },
      global: { plugins: [createPinia(), Antd, i18n] },
    });
    await (
      wrapper.vm as unknown as { fillInfo: (source: object) => Promise<void> }
    ).fillInfo({
      db_type: 33,
      source_id: 'unknown-engine',
      ip: 'host',
      port: 3306,
      flow_id: 1,
      exclude_db_list: '',
      insulate_word_list: '',
    });
    await flushPromises();
    expect(
      wrapper.findComponent({ name: 'AModal' }).props('okButtonProps'),
    ).toEqual({ disabled: true });
    await wrapper.findComponent({ name: 'AModal' }).vm.$emit('ok');
    await flushPromises();
    expect(request.post).not.toHaveBeenCalled();
  });
});
