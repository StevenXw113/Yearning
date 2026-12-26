<template>
  <PageHeader :title="$t('common.rule')" :back="false">
    <template v-if="compact && !loading" #extra>
      <label for="rule-type" class="type-label">{{ $t('ruleType') }}</label>
      <a-select
        id="rule-type"
        :aria-label="$t('ruleType')"
        :value="active"
        class="type-select"
        @update:value="changeTab"
      >
        <a-select-option
          v-for="item in catalog"
          :key="item.db_type"
          :value="item.db_type"
          >{{ item.name }}</a-select-option
        >
        <a-select-option value="text">{{ $t('ruleTextTab') }}</a-select-option>
      </a-select>
    </template>
  </PageHeader>
  <a-card class="rule-page">
    <a-alert
      v-if="!loading && !catalog.length"
      type="error"
      show-icon
      :message="$t('manifestUnavailable')"
    >
      <template #action
        ><a-button @click="load">{{
          $t('common.retryLoad')
        }}</a-button></template
      >
    </a-alert>
    <a-skeleton v-if="loading" active />
    <a-tabs
      v-else
      :active-key="active"
      @change="changeTab"
      destroy-inactive-tab-pane
      :animated="false"
    >
      <a-tab-pane v-for="item in catalog" :key="item.db_type" :tab="item.name">
        <Custom ref="panels" v-if="active === item.db_type" :manifest="item" />
      </a-tab-pane>
      <a-tab-pane key="text" :tab="$t('ruleTextTab')"><TextRules /></a-tab-pane>
    </a-tabs>
  </a-card>
</template>
<script setup lang="ts">
  import { onMounted, ref, shallowRef } from 'vue';
  import { useMediaQuery } from '@vueuse/core';
  import { onBeforeRouteLeave } from 'vue-router';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import { getRuleCatalog, type RuleManifest } from '@/apis/rules';
  import Custom from './custom.vue';
  import TextRules from './TextRules.vue';

  const compact = useMediaQuery('(max-width: 767px)');
  const catalog = shallowRef<RuleManifest[]>([]);
  const active = ref<number | string>();
  const panels = ref<InstanceType<typeof Custom>[]>([]);
  const canLeave = () => panels.value[0]?.canLeave() ?? true;
  onBeforeRouteLeave((to) => to.name === 'login' || canLeave());
  async function changeTab(key: string | number) {
    if (key !== active.value && (await canLeave())) active.value = key;
  }
  const loading = ref(true);
  async function load() {
    loading.value = true;
    try {
      const { data } = await getRuleCatalog();
      if (data.code === 1200)
        catalog.value = data.payload.filter(
          (m) =>
            m.scope === 'data_source' &&
            m.dialect &&
            Number.isInteger(m.db_type),
        );
    } catch {
      // 请求失败时仍保留文本规则管理和重试入口。
      catalog.value = [];
    } finally {
      active.value = catalog.value[0]?.db_type ?? 'text';
      loading.value = false;
    }
  }
  onMounted(load);
</script>
<style scoped>
  .type-label {
    position: absolute;
    clip-path: inset(50%);
    width: 1px;
    height: 1px;
    overflow: hidden;
  }
  .type-select {
    width: min(155px, 48vw);
  }
  .rule-page :deep(.ant-tabs-nav) {
    margin-bottom: 20px;
  }
  .rule-page :deep(.ant-card-body) {
    padding: 0 20px 4px;
  }
  @media (max-width: 767px) {
    .rule-page :deep(.ant-card-body) {
      padding: 12px 12px 4px;
    }
    .rule-page :deep(.ant-tabs-nav) {
      display: none;
    }
  }
</style>
