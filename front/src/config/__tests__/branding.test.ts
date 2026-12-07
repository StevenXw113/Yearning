import { beforeEach, describe, expect, it } from 'vitest';
import { applyBranding, branding, defaultBrandIcon } from '../branding';

beforeEach(() => {
  document.head
    .querySelectorAll('link[rel~="icon"]')
    .forEach((node) => node.remove());
  applyBranding();
});

describe('public branding', () => {
  it('applies the name, description and both independent images', () => {
    const brand = {
      product_name: '  品牌验收  ',
      login_description: '测试描述',
      logo: 'data:image/png;base64,bG9nbw==',
      favicon: 'data:image/x-icon;base64,aWNvbg==',
    };
    applyBranding(brand);
    expect(document.title).toBe('品牌验收');
    expect(branding.logo).toBe(brand.logo);
    expect(branding.login_description).toBe(brand.login_description);
    const icon =
      document.head.querySelector<HTMLLinkElement>('link[rel="icon"]')!;
    expect(icon.getAttribute('href')).toBe(brand.favicon);
    expect(icon.type).toBe('image/x-icon');
  });

  it('reuses the favicon node and restores defaults when images are cleared', () => {
    const icon = document.head.querySelector('link[rel="icon"]');
    applyBranding({
      product_name: '',
      login_description: '',
      logo: '',
      favicon: '',
    });
    expect(document.title).toBe('Yearning');
    expect(document.head.querySelectorAll('link[rel~="icon"]')).toHaveLength(1);
    expect(document.head.querySelector('link[rel="icon"]')).toBe(icon);
    expect(icon?.getAttribute('href')).toBe(defaultBrandIcon);
    expect(icon?.getAttribute('type')).toBe('image/png');
  });
});
