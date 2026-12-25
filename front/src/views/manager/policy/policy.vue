<template>
  <PageHeader title="审计摘要"
    ><template #extra
      ><a-button :loading="loading" @click="load">刷新</a-button></template
    ></PageHeader
  >
  <a-card title="最近 100 条查询与变更">
    <a-alert
      v-if="failed"
      type="error"
      message="无法读取审计摘要，请确认账号具备审计角色。"
      show-icon
    />
    <a-table
      v-else
      :loading="loading"
      :data-source="rows"
      :pagination="{ pageSize: 20 }"
      :columns="columns"
      row-key="key"
    />
  </a-card>
</template>
<script setup lang="ts">
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import { onMounted, ref } from 'vue';
  import { getAuditSummary, type AuditSummary } from '@/apis/access';
  const rows = ref<(AuditSummary & { key: number })[]>([]),
    failed = ref(false),
    loading = ref(false);
  const columns = [
    { title: '时间', dataIndex: 'date' },
    { title: '类型', dataIndex: 'kind' },
    {
      title: '工单号',
      dataIndex: 'work_id',
      customRender: ({ text }: { text: string }) => text || '—',
    },
  ];
  async function load() {
    loading.value = true;
    failed.value = false;
    rows.value = [];
    try {
      const { data } = await getAuditSummary();
      if (data.code !== 1200) throw new Error();
      rows.value = data.payload.map((row, key) => ({ ...row, key }));
    } catch {
      failed.value = true;
    } finally {
      loading.value = false;
    }
  }
  onMounted(load);
</script>
