import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import BrandForm from '../brand.vue';
import { updateBrand, type Brand } from '@/apis/setting';
import { applyBranding, branding, defaultBrandIcon } from '@/config/branding';

vi.mock('@/apis/setting', () => ({ updateBrand: vi.fn() }));
enableAutoUnmount(afterEach);
const original: Brand = {
  product_name: 'Before',
  login_description: 'Description',
  logo: '',
  favicon: '',
};
const render = (loaded = true) =>
  mount(BrandForm, {
    attachTo: document.body,
    props: { brand: { ...original }, loaded },
    global: { plugins: [Antd, i18n] },
  });
beforeEach(() => {
  vi.clearAllMocks();
  i18n.global.locale.value = 'zh_CN';
  applyBranding(original);
});

describe('brand settings', () => {
  it('previews drafts without applying them to the live page', async () => {
    const w = render();
    await w.find('input').setValue('Draft');
    await w.findAll('.brand-actions button')[1].trigger('click');
    await flushPromises();
    expect(w.findComponent({ name: 'AModal' }).props('open')).toBe(true);
    expect(document.querySelector('.brand-impact')?.textContent).toContain(
      'Draft',
    );
    expect(document.title).toBe('Before');
    expect(updateBrand).not.toHaveBeenCalled();
  });

  it('saves normalized fields and applies the successful response', async () => {
    const w = render();
    const saved = {
      ...original,
      product_name: 'After',
      login_description: 'new description',
    };
    vi.mocked(updateBrand).mockResolvedValue({
      data: { code: 1200, payload: saved },
    } as never);
    await w.find('input').setValue(' After ');
    await w.find('textarea').setValue(' new description ');
    w.findComponent({ name: 'AForm' }).vm.$emit('finish');
    await flushPromises();
    expect(updateBrand).toHaveBeenCalledWith(saved);
    expect(w.emitted('update:brand')?.[0]).toEqual([saved]);
    expect(document.title).toBe('After');
    expect(w.find('.brand-feedback').text()).toContain(
      i18n.global.t('setting.brand.saved'),
    );
  });

  it.each(['rejected', 'network'])(
    'preserves the live brand after a %s save',
    async (kind) => {
      const w = render();
      if (kind === 'rejected')
        vi.mocked(updateBrand).mockResolvedValue({
          data: { code: 5555, text: 'save rejected' },
        } as never);
      else vi.mocked(updateBrand).mockRejectedValue(new Error('offline'));
      await w.find('input').setValue('After');
      w.findComponent({ name: 'AForm' }).vm.$emit('finish');
      await flushPromises();
      expect(document.title).toBe('Before');
      expect(w.emitted('update:brand')).toBeUndefined();
      expect(w.find('.brand-feedback').exists()).toBe(true);
    },
  );

  it('disables actions until settings load', () => {
    const w = render(false);
    expect(
      w
        .findAll('.brand-actions button')
        .every((b) => b.attributes('disabled') !== undefined),
    ).toBe(true);
  });

  it.each([
    { key: 'logo', name: 'logo.png', mime: 'image/png' },
    { key: 'logo', name: 'logo.jpg', mime: 'image/jpeg' },
    { key: 'favicon', name: 'favicon.png', mime: 'image/png' },
    { key: 'favicon', name: 'favicon.ico', mime: 'image/x-icon' },
  ] as const)(
    'reads $name into a draft and applies it only on save',
    async ({ key, name, mime }) => {
      const w = render();
      const upload = w.findAllComponents({ name: 'AUpload' })[
        key === 'logo' ? 0 : 1
      ];
      const hook = upload.props('beforeUpload') as (
        file: File,
      ) => Promise<boolean>;
      expect(
        await hook(new File(['image fixture'], name, { type: mime })),
      ).toBe(false);
      await flushPromises();
      const uri = w
        .findAll('.brand-image-preview img')
        [key === 'logo' ? 0 : 1].attributes('src');
      expect(uri).toMatch(new RegExp(`^data:${mime};base64,`));
      expect(branding[key]).toBe('');
      const saved = { ...original, [key]: uri };
      vi.mocked(updateBrand).mockResolvedValue({
        data: { code: 1200, payload: saved },
      } as never);
      w.findComponent({ name: 'AForm' }).vm.$emit('finish');
      await flushPromises();
      expect(branding[key]).toBe(uri);
    },
  );

  it.each([
    { key: 'logo', name: 'bad.svg', size: 10 },
    { key: 'logo', name: 'large.png', size: 256 * 1024 + 1 },
    { key: 'favicon', name: 'bad.jpg', size: 10 },
    { key: 'favicon', name: 'large.ico', size: 64 * 1024 + 1 },
    { key: 'logo', name: 'empty.png', size: 0 },
  ] as const)(
    'rejects $name ($key) before uploading',
    async ({ key, name, size }) => {
      const w = render();
      const upload = w.findAllComponents({ name: 'AUpload' })[
        key === 'logo' ? 0 : 1
      ];
      const hook = upload.props('beforeUpload') as (
        file: File,
      ) => Promise<boolean>;
      await hook(new File([new Uint8Array(size)], name));
      await flushPromises();
      expect(w.find('.brand-feedback').text()).toContain(
        i18n.global.t('setting.brand.imageError'),
      );
      expect(
        w
          .findAll('.brand-image-preview img')
          [key === 'logo' ? 0 : 1].attributes('src'),
      ).toBe(defaultBrandIcon);
      expect(updateBrand).not.toHaveBeenCalled();
    },
  );

  it('clears an image in the draft while preserving the saved image', async () => {
    const saved = { ...original, logo: 'data:image/png;base64,aWNvbg==' };
    const w = render();
    await w.setProps({ brand: saved });
    applyBranding(saved);
    await w
      .findAll('.brand-image-control')[0]
      .findAll('button')[1]
      .trigger('click');
    expect(w.find('.brand-image-preview img').attributes('src')).toBe(
      defaultBrandIcon,
    );
    expect(branding.logo).toBe(saved.logo);
  });
});
