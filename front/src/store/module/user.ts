import { defineStore } from 'pinia';
import { LoginRespPayload } from '@/types';

export interface userStore {
  account: LoginRespPayload;
}

export const useUserStore = defineStore('user', {
  state: (): userStore => ({
    account: {
      token: '',
      real_name: '',
      user: '',
      is_record: 2,
      rule: '',
    },
  }),
  actions: {
    clearSession() {
      this.$reset();
      sessionStorage.clear();
    },
    USER_STORE(vl: LoginRespPayload) {
      this.account = vl;
    },
  },
});
