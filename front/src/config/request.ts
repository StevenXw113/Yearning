import axios, { AxiosInstance } from 'axios';
import { antdFeedback } from '@/config/antdApp';
import { pinia, useUserStore } from '@/store';

// 惰性取实例：本模块处于 store→apis→request→router→store 的循环依赖链上，
// 顶层立即 useUserStore(pinia) 在部分加载顺序下（如测试环境）会读到未初始化的
// pinia；拦截器只在请求时执行，届时必然已初始化。
const userStore = () => useUserStore(pinia);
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

const COMMON_URI = '/api/v2';

const request: AxiosInstance = axios.create({
  timeout: 200000,
  headers: {
    'Content-Type': 'application/json',
  },
});

// 会话失效后统一清理本地凭据，避免残留的失效 token 导致页面反复跳登录/死循环
const resetSession = () => {
  userStore().USER_STORE({
    token: '',
    real_name: '',
    user: '',
    rule: '',
    is_record: 2,
  });
  sessionStorage.clear();
};

const errorHandler = (error: {
  response: { data: { message: string }; status: number };
  config?: { feedback?: string };
}) => {
  if (error.response) {
    if (error.response.status === 401) {
      // 若仍持有失效凭据，先清理，避免“跳登录后守卫仍放行 → 再次 401”的死循环
      if (userStore().account?.token) {
        resetSession();
      }
      antdFeedback.notification.error({
        message: t('common.session.title'),
        description: t('common.session.desc'),
      });
      if (router.currentRoute.value.name !== 'login') {
        router.replace('/login');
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

request.interceptors.request.use((config) => {
  // 每个请求都从 store 实时取 token，避免模块加载时快照到失效/空凭据
  const token = userStore().account?.token;
  if (token) {
    config.headers.set('Authorization', 'Bearer ' + token);
    // 供同源内嵌页（如 AI 聊天 iframe）读取，避免把 JWT 放进 URL
    sessionStorage.setItem('yrn_jwt', token);
  }
  return config;
}, errorHandler);

request.interceptors.response.use((response) => {
  if (response.config.feedback !== 'local') responseInject(response.data);
  return response;
}, errorHandler);

export { request, COMMON_URI, Res };
