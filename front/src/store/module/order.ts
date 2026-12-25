import { defineStore } from 'pinia';
import { OrderTableData } from '@/types';

export interface QueryEntry {
  sql: string;
  sourceId: string;
  source: string;
  schema: string;
  createdAt: number;
  title?: string;
}

export interface orderStore {
  order: OrderTableData;
  history: QueryEntry[];
  historyOwner: string;
}

export const useOrderStore = defineStore('order', {
  state: (): orderStore => ({
    order: {} as OrderTableData,
    history: [],
    historyOwner: '',
  }),
  actions: {
    ORDER_STORE(vl: OrderTableData) {
      this.order = vl;
    },
    SET_ORDER_STATUS(vl: number) {
      this.order.status = vl;
    },
    SET_QUERY_HISTORY(entry: QueryEntry, owner: string) {
      if (!entry.sql.trim() || !owner) return;
      // 升级前的字符串历史没有账号信息，不与当前用户的记录混用。
      if (this.historyOwner !== owner) {
        this.history = [];
        this.historyOwner = owner;
      }
      this.history.unshift(entry);
      this.history.splice(100);
    },
  },
});
