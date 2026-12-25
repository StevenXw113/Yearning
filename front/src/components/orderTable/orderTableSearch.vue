<template>
  <form class="order-filters" role="search" @submit.prevent="search">
    <div class="main-filters">
      <label v-if="record"
        >{{ t('common.table.remark')
        }}<a-input
          ref="idField"
          v-model:value="draft.text"
          :placeholder="t('order.mine.description')"
          allow-clear
      /></label>
      <label v-else>
        {{ t('order.mine.id') }}
        <a-input
          ref="idField"
          v-model:value="draft.work_id"
          :placeholder="t('order.mine.idHint')"
          allow-clear
        />
      </label>
      <label>
        {{ t('common.table.state') }}
        <a-select v-model:value="draft.status" :options="states" />
      </label>
      <label>
        {{ t('order.change.type') }}
        <a-select v-model:value="draft.type" :options="types" />
      </label>
      <PeriodFilter
        v-show="!narrow || expanded || draft.picker?.length"
        v-model="draft.picker"
        :narrow="narrow"
      />
      <FilterActions
        v-model:expanded="expanded"
        :extra-count="extraCount"
        @reset="reset"
      />
    </div>
    <div
      v-show="expanded"
      class="more-filters"
      :class="{ 'audit-filters': audit }"
    >
      <label v-if="audit"
        >{{ t('common.table.post.user')
        }}<a-input v-model:value="draft.username" allow-clear
      /></label>
      <label v-if="!record"
        >{{ t('common.table.remark') }}
        <a-input
          v-model:value="draft.text"
          allow-clear
          :placeholder="t('order.mine.description')"
        />
      </label>
      <label v-if="!record"
        >{{ t('common.table.source') }}
        <a-select
          v-model:value="draft.source"
          show-search
          allow-clear
          :options="sources"
          :placeholder="t('order.state.all')"
        />
      </label>
      <label
        >{{ t('common.table.db_type') }}
        <a-select
          v-model:value="draft.change_engine"
          allow-clear
          :options="engines"
          :placeholder="t('order.state.all')"
        />
      </label>
      <label
        >{{ t('order.risk.title') }}
        <a-select
          v-model:value="draft.risk_level"
          allow-clear
          :options="risks"
          :placeholder="t('order.state.all')"
        />
      </label>
    </div>
  </form>
</template>

<script lang="ts" setup>
  import { computed, ref } from 'vue';
  import { useI18n } from 'vue-i18n';
  import FilterActions from '@/components/table/filterActions.vue';
  import PeriodFilter from '@/components/table/periodFilter.vue';
  import type { OrderExpr } from '@/apis/orderPostApis';
  import { orderListFilters } from '@/lib/orderListFilters';
  import { OrderState } from '@/types';

  const props = defineProps<{
    audit?: boolean;
    record?: boolean;
    initialExpr: OrderExpr;
    narrow: boolean;
    sources: { value: string }[];
    engines: { value: string }[];
  }>();
  const emit = defineEmits<{ search: [value: OrderExpr] }>();
  const { t } = useI18n();
  const idField = ref<{ focus: () => void }>();
  const expanded = ref(false);
  const draft = ref({ ...props.initialExpr });
  const extraCount = computed(() => {
    const { text, source, change_engine, risk_level } = draft.value;
    return [
      draft.value.username.trim(),
      !props.record && text.trim(),
      source,
      change_engine,
      risk_level,
    ].filter(Boolean).length;
  });
  const states = computed(() => [
    { value: 8, label: t('order.state.all') },
    { value: OrderState.AUDIT, label: t('order.state.audit') },
    { value: OrderState.WAIT, label: t('order.state.wait') },
    { value: OrderState.PROCESS, label: t('order.state.process') },
    { value: OrderState.SUCCESS, label: t('order.state.success') },
    { value: OrderState.REJECT, label: t('order.state.reject') },
    { value: OrderState.ERROR, label: t('order.state.error') },
    { value: OrderState.Undo, label: t('order.undo') },
    { value: OrderState.Terminate, label: t('order.terminate') },
  ]);
  const types = computed(() => [
    { value: 2, label: t('order.state.all') },
    ...(props.initialExpr.type === 0 ? [{ value: 0, label: 'DDL' }] : []),
    { value: 1, label: t('order.change.DATA') },
    { value: 4, label: t('order.change.SCHEMA') },
    { value: 3, label: t('order.change.ADMIN') },
  ]);
  const risks = computed(() =>
    [1, 2, 3, 4].map((value) => ({ value, label: t(`order.risk.${value}`) })),
  );
  const search = () => {
    const value = draft.value;
    // WebSocket 服务端复用查询对象，清除条件时必须发送明确的空值。
    emit('search', {
      ...value,
      work_id: value.work_id?.trim() || '',
      text: value.text.trim(),
      username: value.username.trim(),
      picker: value.picker?.map(String) || [],
      source: value.source || '',
      change_engine: value.change_engine || '',
      risk_level: value.risk_level || 0,
    });
  };
  const reset = () => {
    draft.value = orderListFilters({});
    search();
    idField.value?.focus();
  };
  defineExpose({ reset });
</script>

<style scoped>
  .order-filters {
    padding: 20px;
  }
  .main-filters,
  .more-filters {
    display: grid;
    grid-template-columns:
      minmax(172px, 1.4fr) minmax(128px, 1fr) minmax(156px, 1fr)
      minmax(364px, 2fr) auto;
    align-items: end;
    gap: 16px;
  }
  .more-filters {
    margin-top: 16px;
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
  @container orders (min-width:1051px) {
    .audit-filters {
      grid-template-columns: repeat(5, minmax(0, 1fr));
    }
  }
  label,
  .period {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 6px;
    font-weight: 500;
    color: var(--ui-text-muted);
  }
  @container orders (max-width:1260px) {
    .main-filters {
      grid-template-columns:
        minmax(126px, 1.3fr) minmax(92px, 1fr) minmax(120px, 1.1fr)
        minmax(324px, 2.4fr) auto;
      gap: 12px;
    }
  }
  @container orders (max-width:1050px) {
    .main-filters {
      grid-template-columns: repeat(6, minmax(0, 1fr));
    }
    .main-filters label {
      grid-column: span 2;
    }
    .period {
      grid-column: span 3;
    }
    .actions {
      grid-column: span 3;
      justify-content: flex-end;
    }
    .more-filters {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @container orders (max-width:780px) {
    .order-filters {
      padding: 16px;
    }
    .main-filters,
    .more-filters {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 12px;
    }
    .main-filters label {
      grid-column: span 1;
    }
    .main-filters > label:first-child,
    .period,
    .actions {
      grid-column: 1/-1;
    }
    .actions {
      justify-content: flex-start;
    }
  }
  @container orders (max-width:490px) {
    .more-filters {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
