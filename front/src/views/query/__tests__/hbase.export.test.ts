import { describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { encode } from '@msgpack/msgpack';
import Antd from 'ant-design-vue';
import { utils } from 'xlsx';
import i18n from '@/lang';
import Results from '../table.vue';

const { socket, save } = vi.hoisted(() => ({
  socket: {
    send: vi.fn(),
    ws: Object.assign(new EventTarget(), { readyState: 1 }),
  },
  save: vi.fn(),
}));
vi.mock('@/store', () => ({
  useCommonStore: () => ({
    sock: socket,
    SET_SPINNING: vi.fn(),
    SET_DISABLED_SPINNING: vi.fn(),
  }),
}));
vi.mock(import('xlsx'), async (original) => ({
  ...(await original()),
  writeFile: save,
}));

describe('HBase 查询结果导出', () => {
  it('按当前回包切换权限，导出的内容保持脱敏', async () => {
    const wrapper = mount(Results, {
      props: { height: 300, id: 'hbase' },
      global: { plugins: [Antd, i18n] },
    });
    const cell = {
      row_key: '******',
      family: 'cf',
      qualifier: '******',
      value: '******',
      value_encoding: 'masked',
    };
    const field = Object.keys(cell).map((key) => ({
      title: key,
      dataIndex: key,
    }));
    const receive = async (allowed: boolean) => {
      wrapper.vm.runResults('demo', '{"op":"get"}');
      const msg = encode({
        export: allowed,
        error: '',
        results: [{ field, data: [cell] }],
      });
      socket.ws.dispatchEvent(
        new MessageEvent('message', { data: new Blob([Uint8Array.from(msg)]) }),
      );
      await flushPromises();
    };
    await receive(false);
    expect(wrapper.find('button.ant-btn').exists()).toBe(false);
    await receive(true);
    await wrapper.get('button.ant-btn').trigger('click');
    await vi.waitFor(() => expect(save).toHaveBeenCalledOnce());
    expect(utils.sheet_to_json(save.mock.calls[0][0].Sheets.Sheet1)).toEqual([
      cell,
    ]);
    await receive(false);
    expect(wrapper.find('button.ant-btn').exists()).toBe(false);
    wrapper.unmount();
  });
});
