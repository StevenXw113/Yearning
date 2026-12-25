<template>
  <form class="filter-bar" role="search" @submit.prevent="search">
    <label
      >{{ t('order.mine.id')
      }}<a-input
        v-model:value="expr.work_id"
        allow-clear
        :placeholder="t('order.mine.idHint')"
    /></label>
    <label
      >{{ t('common.table.state')
      }}<a-select v-model:value="expr.status" :options="states"
    /></label>
    <FilterActions
      v-model:expanded="expanded"
      :extra-count="
        [expr.username, expr.real_name, expr.picker?.length].filter(Boolean)
          .length
      "
      @reset="reset"
    />
    <div
      v-show="expanded || (narrow && expr.picker?.length)"
      class="query-extra"
    >
      <template v-if="expanded">
        <label
          >{{ t('order.query.table.username')
          }}<a-input v-model:value="expr.username" allow-clear
        /></label>
        <label
          >{{ t('order.query.table.real_name')
          }}<a-input v-model:value="expr.real_name" allow-clear
        /></label>
      </template>
      <PeriodFilter v-model="expr.picker" :narrow="narrow" />
    </div>
  </form>
</template>
<script lang="ts" setup>
  import type { QueryExpr } from '@/apis/query';
  import { ref, computed } from 'vue';
  import { useI18n } from 'vue-i18n';
  import { useMediaQuery } from '@vueuse/core';
  import FilterActions from '@/components/table/filterActions.vue';
  import PeriodFilter from '@/components/table/periodFilter.vue';
  import { queryListFilters } from '@/lib/orderListFilters';
  const { t } = useI18n();
  const props = defineProps<{ initialExpr: QueryExpr }>();
  const emit = defineEmits<{ search: [value: QueryExpr] }>();
  const narrow = useMediaQuery('(max-width: 780px)');
  const expanded = ref(Boolean(props.initialExpr.picker?.length));
  const expr = ref({ ...props.initialExpr });
  const states = computed(() => [
    { value: 7, label: t('common.all') },
    { value: 1, label: t('order.state.audit') },
    { value: 2, label: t('order.query.audit.state.process') },
    { value: 3, label: t('order.query.audit.state.done') },
    { value: 4, label: t('order.state.reject') },
  ]);
  const search = () =>
    emit('search', {
      ...expr.value,
      work_id: expr.value.work_id.trim(),
      username: expr.value.username.trim(),
      real_name: expr.value.real_name.trim(),
      picker: expr.value.picker?.map(String) || [],
    });
  const reset = () => {
    expr.value = queryListFilters({});
    search();
  };
</script>
<style scoped>
  .query-extra {
    grid-column: 1/-1;
    display: grid;
    grid-template-columns: 1fr 1fr minmax(360px, 2fr);
    gap: 16px;
  }
  @container (max-width:760px) {
    .query-extra {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 12px;
    }
    .query-extra .period {
      grid-column: 1/-1;
    }
  }
</style>
