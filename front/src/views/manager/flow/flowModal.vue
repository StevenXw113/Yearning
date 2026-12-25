<template>
  <a-modal
    v-if="draft"
    open
    :width="660"
    :title="draft.id ? '编辑流程' : '新增流程'"
    :mask-closable="false"
    ok-text="保存流程"
    :confirm-loading="saving"
    :ok-button-props="{ disabled: invalid }"
    @ok="save"
    @cancel="!saving && (draft = undefined)"
  >
    <a-form layout="vertical">
      <a-form-item label="流程名称" required
        ><a-input
          v-model:value="draft.source"
          :maxlength="50"
          placeholder="例如：订单库生产变更"
      /></a-form-item>
      <a-form-item label="适用场景">
        <a-radio-group
          :value="!!draft.production"
          :disabled="!!draft.id"
          @change="changeKind($event.target.value)"
          ><a-radio-button :value="false">通用变更</a-radio-button
          ><a-radio-button :value="true"
            >生产标准变更</a-radio-button
          ></a-radio-group
        >
      </a-form-item>
      <a-alert
        v-if="draft.production"
        type="info"
        show-icon
        message="开发提交，审批角色任一合格成员通过后，由独立的系统管理员安排执行。"
      />
      <div class="nodes">
        <section v-for="(step, index) in draft.steps" :key="index">
          <span class="number">{{ index + 1 }}</span>
          <div class="node">
            <div class="row">
              <b>{{
                !index
                  ? '提交'
                  : draft.production
                    ? '审批'
                    : step.type === 1
                      ? '终审执行'
                      : '审批'
              }}</b>
              <a-input
                v-model:value="step.desc"
                :aria-label="`节点 ${index + 1} 名称`"
                :maxlength="100"
                :disabled="draft.production"
                placeholder="节点名称"
              />
              <template v-if="index && step.type === 0">
                <a-button
                  type="text"
                  :disabled="index === 1"
                  aria-label="上移"
                  @click="move(index, -1)"
                  ><ArrowUpOutlined
                /></a-button>
                <a-button
                  type="text"
                  :disabled="index === draft.steps.length - 2"
                  aria-label="下移"
                  @click="move(index, 1)"
                  ><ArrowDownOutlined
                /></a-button>
                <a-button
                  type="text"
                  danger
                  aria-label="移除节点"
                  @click="draft.steps.splice(index, 1)"
                  ><DeleteOutlined
                /></a-button>
              </template>
            </div>
            <template v-if="index">
              <p>{{
                !draft.production && step.type === 1
                  ? '系统管理员审批并执行'
                  : '审批角色 · 任一人通过'
              }}</p>
              <a-select
                v-model:value="step.auditor"
                mode="multiple"
                allow-clear
                show-search
                option-filter-prop="label"
                :aria-label="`节点 ${index + 1} 处理人`"
                :options="
                  !draft.production && step.type === 1
                    ? users.filter((user) => user.admin)
                    : users
                "
                placeholder="可选：限定处理人，留空表示全部合格成员"
              />
            </template>
          </div>
        </section>
      </div>
      <a-button
        v-if="!draft.production"
        block
        type="dashed"
        :disabled="draft.steps.length >= 7"
        @click="addReview"
        >添加审批节点</a-button
      >
      <p v-else class="ending">审批通过 → 系统管理员立即执行或定时执行</p>
    </a-form>
  </a-modal>
</template>
<script setup lang="ts">
  import { computed, ref } from 'vue';
  import {
    ArrowUpOutlined,
    ArrowDownOutlined,
    DeleteOutlined,
  } from '@ant-design/icons-vue';
  import {
    getFlowUsers,
    createFlow,
    type RespSteps,
    type Steps,
  } from '@/apis/flow';
  const emit = defineEmits(['success']);
  const draft = ref<RespSteps>();
  const saving = ref(false);
  const users = ref<{ value: string; label: string; admin?: boolean }[]>([]);
  function defaults(production: boolean): Steps[] {
    return [
      { desc: production ? '开发提交' : '提交申请', auditor: [], type: -1 },
      {
        desc: production ? '变更审批' : '审批并执行',
        type: 1,
        auditor: [],
      },
    ];
  }
  function changeKind(production: boolean) {
    if (!draft.value) return;
    draft.value.production = production;
    draft.value.steps = defaults(production);
  }
  async function open(row?: RespSteps, copy = false) {
    draft.value = {
      id: copy ? 0 : row?.id || 0,
      version: copy ? 0 : row?.version || 0,
      source: copy ? `${row?.source} · 副本` : row?.source || '',
      production: !!row?.production,
      steps:
        row?.steps?.map((s) => ({
          desc: s.desc,
          type: s.type,
          auditor: [...(s.auditor || [])],
        })) || defaults(false),
    };
    const { data } = await getFlowUsers();
    if (data.code === 1200)
      users.value = data.payload.map((u) => ({
        value: u.username,
        admin: u.system_admin,
        label: u.real_name ? `${u.real_name} · ${u.username}` : u.username,
      }));
  }
  const invalid = computed(
    () =>
      !draft.value?.source.trim() ||
      draft.value.steps.length < 2 ||
      draft.value.steps.some((s) => !s.desc.trim()),
  );
  function addReview() {
    const steps = draft.value!.steps;
    steps.splice(steps.length - 1, 0, {
      desc: `审批 ${steps.length - 1}`,
      type: 0,
      auditor: [],
    });
  }
  function move(i: number, delta: number) {
    const rows = draft.value!.steps;
    const [step] = rows.splice(i, 1);
    rows.splice(i + delta, 0, step);
  }
  async function save() {
    if (!draft.value || invalid.value || saving.value) return;
    saving.value = true;
    try {
      const { data } = await createFlow(draft.value);
      if (data.code === 1200) {
        draft.value = undefined;
        emit('success');
      }
    } finally {
      saving.value = false;
    }
  }
  defineExpose({ open });
</script>
<style scoped>
  .nodes {
    margin: 20px 0;
  }
  .nodes section,
  .row {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .nodes section {
    align-items: flex-start;
    margin-bottom: 16px;
    gap: 12px;
  }
  .number {
    display: grid;
    place-items: center;
    width: 26px;
    height: 26px;
    margin-top: 3px;
    border-radius: 50%;
    background: var(--ui-accent-soft);
    color: var(--ui-focus);
    font-variant-numeric: tabular-nums;
  }
  .node {
    flex: 1;
    min-width: 0;
  }
  .row b {
    font-weight: 500;
    min-width: 60px;
  }
  .row input {
    flex: 1;
    min-width: 60px;
  }
  .row button {
    padding: 0 4px;
  }
  .assignment {
    margin-top: 10px;
    font-size: 13px;
  }
  .node small {
    display: block;
    margin-top: 5px;
    color: var(--ui-text-muted);
    line-height: 1.5;
  }
  .node .ant-select {
    width: 100%;
    margin-top: 8px;
  }
  .ending {
    margin-left: 38px;
    color: var(--ui-text-muted);
  }
</style>
