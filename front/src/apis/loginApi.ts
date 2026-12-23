import { request } from '@/config/request';

export interface LoginForm {
  username: string;
  password: string;
}

export function signIn(login: LoginForm) {
  return request.post('/login', login);
}

export function systemRegisterState() {
  return request.get('/fetch');
}

export function systemLang() {
  return request.get('/lang');
}

export type LoginProvider = 'sso' | 'oidc';

export function getLoginState(provider: LoginProvider) {
  return request.get(`/${provider}/state`, { feedback: 'local' });
}

export function getLoginSession(provider: LoginProvider) {
  return request.post(`/${provider}/session`, {}, { feedback: 'local' });
}

export function ssoLogout() {
  return request.post('/sso/logout', {}, { feedback: 'local' });
}
