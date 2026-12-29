import axios, { AxiosInstance } from 'axios';
import { antdFeedback } from '@/config/antdApp';
import { pinia, useUserStore } from '@/store';

import router from '@/router';
import i18n from '@/lang';

declare module 'axios' {
  interface AxiosRequestConfig {
    feedback?: 'local';
  }
}

interface Res<T> {
  code: number;
  text: string;
  payload: T;
}

const { t } = i18n.global;

const COMMON_URI = '/api';

const request: AxiosInstance = axios.create({
  timeout: 200000,
  headers: {
    'Content-Type': 'application/json',
  },
});

// 延迟取实例，避免 store、API 和路由循环导入时 Pinia 尚未初始化。
const userStore = () => useUserStore(pinia);

const errorHandler = (error: {
  response: { data: { message: string; error?: string }; status: number };
  config?: { feedback?: string };
}) => {
  if (error.response) {
    if (error.response.status === 401) {
      // A passive poll cannot rotate OIDC tokens. Keep the pair for the next user action.
      if (error.response.data?.error === 'activity_required')
        return Promise.reject(error);
      // 先清除失效凭据，避免路由守卫再次放行。
      const user = userStore();
      if (user.account?.token) user.clearSession();
      antdFeedback.notification.error({
        message: t('common.session.title'),
        description: t('common.session.desc'),
      });
      if (router.currentRoute.value.name !== 'login') {
        router.replace({
          name: 'login',
          query: { returnTo: router.currentRoute.value.fullPath },
        });
      }
      return Promise.reject(error);
    }
    if (error.config?.feedback === 'local') return Promise.reject(error);
    const data = error.response.data;
    antdFeedback.notification.error({
      message: t('common.session.state') + `:${error.response.status}`,
      description: data.message,
    });
  }
  return Promise.reject(error);
};

const responseInject = (res: Res<never>) => {
  if (res.text !== '' && res.code === 1200) {
    antdFeedback.notification.info({
      message: t('common.session.state') + ':1200',
      description: res.text,
    });
  }

  if (res.code > 1200) {
    antdFeedback.notification.error({
      message: t('common.session.state') + `:${res.code}`,
      description: res.text,
    });
  }
};

// Consume a recent trusted interaction once; timer requests alone never renew SSO.
let activityUntil = 0;
const markActivity = (event: Event) => {
  if (event.isTrusted && document.visibilityState === 'visible') {
    activityUntil = Date.now() + 3000;
  }
};
if (typeof window !== 'undefined') {
  window.addEventListener('pointerdown', markActivity, true);
  window.addEventListener('keydown', markActivity, true);
}

request.interceptors.request.use((config) => {
  // 每个请求都从 store 实时取 token，避免模块加载时快照到失效/空凭据
  const token = userStore().account?.token;
  if (token) {
    config.headers.set('Authorization', 'Bearer ' + token);
    if (
      token.startsWith('sso.') &&
      config.url?.startsWith(`${COMMON_URI}/`) &&
      activityUntil > Date.now()
    ) {
      config.headers.set('X-Yearning-Activity', '1');
      activityUntil = 0;
    }
  }
  return config;
}, errorHandler);

request.interceptors.response.use((response) => {
  if (response.config.feedback !== 'local') responseInject(response.data);
  return response;
}, errorHandler);

export { request, COMMON_URI, Res };
