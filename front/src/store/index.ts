import { createPinia } from 'pinia';

// 路由守卫和拦截器等非 setup 代码需显式传入该实例。
export const pinia = createPinia();

export { useUserStore } from './module/user';
export { useMenuStore } from './module/menu';
export { useOrderStore } from './module/order';
export { useCommonStore } from './module/common';
