import { defineStore } from 'pinia';

export interface menuStore {
  selectedKey: string[];
  activeKey: string;
}

export const useMenuStore = defineStore('menu', {
  state: (): menuStore => ({
    selectedKey: ['/home'],
    activeKey: 'change',
  }),
  actions: {
    CHANGE_SELECTED(vl: string[]) {
      this.selectedKey = vl;
    },
    CHANGE_ACTIVE_TABS(vl: string) {
      this.activeKey = vl;
    },
  },
});
