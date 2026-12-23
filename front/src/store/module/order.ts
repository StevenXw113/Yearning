import { defineStore } from 'pinia';
import { OrderTableData } from '@/types';

export interface orderStore {
  order: OrderTableData;
  history: string[];
}

export const useOrderStore = defineStore('order', {
  state: (): orderStore => ({
    order: {} as OrderTableData,
    history: [],
  }),
  actions: {
    ORDER_STORE(vl: OrderTableData) {
      this.order = vl;
    },
    SET_ORDER_STATUS(vl: number) {
      this.order.status = vl;
    },
    SET_QUERY_HISTORY(vl: string) {
      if (vl === '') return;
      if (this.history.length >= 100) this.history.pop();
      this.history.unshift(vl);
    },
  },
});
