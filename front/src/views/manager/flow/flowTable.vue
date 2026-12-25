<template>
  <div class="toolbar">
    <a-input
      v-model:value="keyword"
      placeholder="搜索流程名称"
      aria-label="搜索流程名称"
      allow-clear
      style="max-width: 300px"
      ><template #prefix><SearchOutlined /></template
    ></a-input>
    <a-button type="primary" @click="editor?.open()"
      ><template #icon><PlusOutlined /></template>新增流程</a-button
    >
  </div>
  <p class="hint"
    >test
    数据源免审，无需绑定流程。生产流程由系统管理员绑定，已绑定生产源的流程请复制后修改。</p
  >
  <a-table
    :data-source="filtered"
    row-key="id"
    :loading="loading"
    :scroll="{ x: 850 }"
    :pagination="{ hideOnSinglePage: true }"
  >
    <a-table-column title="流程名称" :width="210"
      ><template #default="{ record }"
        ><strong>{{ record.source }}</strong
        ><div class="meta"
          >{{ record.preset ? '预置' : '自定义' }} ·
          {{ record.production ? '生产专用' : '通用' }} · v{{
            record.version
          }}</div
        ></template
      ></a-table-column
    >
    <a-table-column title="处理顺序"
      ><template #default="{ record }"
        ><div class="steps"
          ><template v-for="(step, i) in record.steps" :key="i"
            ><RightOutlined v-if="i" class="separator" /><a-tooltip
              :title="!i ? '提交人' : assignment(step, record.production)"
            >
              <span
                >{{ step.desc
                }}<small v-if="i" class="meta">{{
                  assignment(step, record.production)
                }}</small></span
              ></a-tooltip
            ></template
          ><template v-if="record.production"
            ><RightOutlined class="separator" /><span
              >系统管理员立即执行或定时执行</span
            ></template
          ></div
        ></template
      ></a-table-column
    >
    <a-table-column title="绑定源" data-index="bindings" :width="80" />
    <a-table-column title="状态" :width="108"
      ><template #default="{ record }"
        ><a-badge
          :status="
            record.draft
              ? 'warning'
              : record.production_bound
                ? 'processing'
                : 'success'
          "
          :text="
            record.draft
              ? '待配置'
              : record.production_bound
                ? '生产在用'
                : '可使用'
          " /></template
    ></a-table-column>
    <a-table-column title="操作" :width="178" fixed="right"
      ><template #default="{ record }">
        <a-button
          v-if="!record.production_bound"
          size="small"
          type="link"
          @click="editor?.open(record)"
          >编辑</a-button
        >
        <a-button
          type="link"
          size="small"
          @click="editor?.open(record, true)"
          >{{ record.production_bound ? '复制为新版本' : '复制' }}</a-button
        >
        <a-popconfirm
          v-if="!record.preset && !record.bindings"
          title="确认删除此流程？"
          @confirm="remove(record.id)"
          ><a-button type="link" danger size="small"
            >删除</a-button
          ></a-popconfirm
        >
      </template></a-table-column
    >
  </a-table>
  <FlowModal ref="editor" @success="saved" />
</template>
<script setup lang="ts">
  import { computed, onMounted, ref } from 'vue';
  import {
    SearchOutlined,
    PlusOutlined,
    RightOutlined,
  } from '@ant-design/icons-vue';
  import FlowModal from './flowModal.vue';
  import {
    deleteFlow,
    getFlowList,
    type Steps,
    type RespTPLs,
  } from '@/apis/flow';
  function assignment(step: Steps, production: boolean) {
    const scope = !production && step.type === 1 ? '系统管理员' : '审批角色';
    return [scope, step.auditor?.join('、')].filter(Boolean).join(' · ');
  }
  const rows = ref<RespTPLs[]>([]),
    keyword = ref(''),
    loading = ref(false),
    editor = ref<InstanceType<typeof FlowModal>>();
  const filtered = computed(() =>
    rows.value.filter((r) =>
      r.source.toLowerCase().includes(keyword.value.trim().toLowerCase()),
    ),
  );
  async function load() {
    loading.value = true;
    try {
      const { data } = await getFlowList();
      if (data.code === 1200) rows.value = data.payload;
    } finally {
      loading.value = false;
    }
  }
  function saved() {
    keyword.value = '';
    void load();
  }
  async function remove(id: number) {
    if ((await deleteFlow(id)).data.code === 1200) await load();
  }
  onMounted(load);
</script>
<style scoped>
  .toolbar,
  .steps {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .toolbar {
    justify-content: space-between;
  }
  .steps {
    gap: 7px;
    flex-wrap: wrap;
    overflow-wrap: anywhere;
  }
  .meta,
  .hint,
  .separator {
    color: var(--ui-text-muted);
  }
  .steps small {
    display: block;
  }
  .meta {
    font-size: 12px;
    margin-top: 5px;
  }
  .hint {
    margin: 14px 0 18px;
    font-size: 13px;
  }
  .separator {
    font-size: 10px;
  }
</style>
