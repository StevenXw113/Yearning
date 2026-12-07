import { reactive, readonly } from 'vue';
import type { Brand } from '@/apis/setting';

const state = reactive<Brand>({
  logo: '',
  favicon: '',
  product_name: 'Yearning',
  login_description: '',
});

export const defaultBrandIcon = import.meta.env.BASE_URL + 'icon.png';

export const branding = readonly(state);

export function applyBranding(brand?: Brand) {
  state.product_name = brand?.product_name?.trim() || 'Yearning';
  state.login_description = brand?.login_description || '';
  state.logo = brand?.logo || '';
  state.favicon = brand?.favicon || '';
  document.title = state.product_name;
  const icon =
    document.querySelector<HTMLLinkElement>('link[rel~="icon"]') ||
    document.createElement('link');
  icon.rel = 'icon';
  icon.href = state.favicon || defaultBrandIcon;
  icon.type = state.favicon
    ? state.favicon.slice(5, state.favicon.indexOf(';'))
    : 'image/png';
  if (!icon.parentNode) document.head.appendChild(icon);
}
