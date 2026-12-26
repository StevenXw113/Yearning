import { COMMON_URI, request } from '@/config/request';

export function getPublicBranding() {
  return request.get('/fetch');
}

export function systemLang() {
  return request.get('/lang');
}

export function getLoginState() {
  return request.get('/sso/state', { feedback: 'local' });
}
export function getLoginSession() {
  return request.post('/sso/session', {}, { feedback: 'local' });
}

export function ssoLogout() {
  return request.post('/sso/logout', {}, { feedback: 'local' });
}

export function localAdminLogin(username: string, password: string) {
  return request.post(
    '/sso/local/login',
    { username, password },
    { feedback: 'local' },
  );
}
export function localAdminLogout() {
  return request.post('/sso/local/logout', {}, { feedback: 'local' });
}
export function changeLocalPassword(
  currentPassword: string,
  newPassword: string,
) {
  return request.post(
    `${COMMON_URI}/local-admin/password`,
    { currentPassword, newPassword },
    { feedback: 'local' },
  );
}
