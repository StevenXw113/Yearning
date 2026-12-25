<template>
  <a-drawer
    :open="!!username"
    :title="`设置角色 · ${label}`"
    :width="480"
    :closable="!saving"
    :mask-closable="!saving"
    :keyboard="!saving"
    @close="close"
  >
    <a-spin :spinning="loading">
      <a-alert v-if="error" type="error" :message="error" show-icon
        ><template #action
          ><a-button size="small" @click="open(username, label)"
            >重新加载</a-button
          ></template
        ></a-alert
      >
      <template v-if="draft">
        <div class="status"
          ><strong>平台状态</strong
          ><a-switch
            :checked="!draft.disabled"
            checked-children="已启用"
            un-checked-children="已停用"
            :disabled="saving"
            @change="draft.disabled = !$event"
        /></div>
        <p>每位成员默认属于测试角色。其他角色可多选，权限叠加。</p>
        <a-checkbox-group
          v-model:value="draft.roles"
          :disabled="saving"
          class="options"
        >
          <a-checkbox
            v-for="role in roleCatalog"
            :key="role.value"
            :value="role.value"
            :disabled="role.value === 'tester' || saving"
            class="option"
          >
            <strong>{{ role.label }}</strong
            ><a-tag v-if="role.value === 'tester'" style="margin-left: 8px"
              >默认</a-tag
            >
            <small>{{ role.detail }}</small>
          </a-checkbox>
        </a-checkbox-group>
        <p class="preview"><strong>生效权限：</strong>{{ preview }}</p>
        <p v-if="diff" class="diff">{{ diff }}</p>
        <a-form-item label="变更原因" required
          ><a-textarea
            v-model:value="draft.reason"
            placeholder="说明授权、撤权或停用原因"
            :maxlength="256"
            :rows="2"
            :disabled="saving"
        /></a-form-item>
        <a-alert
          v-if="draft.disabled"
          show-icon
          type="warning"
          message="停用后，成员无法访问平台，已分配的角色保留。"
        />
        <a-alert
          v-else-if="draft.roles.includes('system_admin')"
          show-icon
          type="warning"
          message="该成员将拥有平台全部权限，包括为其他成员分配角色。"
        />
      </template>
    </a-spin>
    <template #footer
      ><a-space style="display: flex; justify-content: flex-end"
        ><a-button :disabled="saving" @click="close">取消</a-button
        ><a-button
          type="primary"
          :loading="saving"
          :disabled="!draft?.reason?.trim() || !diff || loading"
          @click="save"
          >保存设置</a-button
        ></a-space
      ></template
    >
  </a-drawer>
</template>
<script setup lang="ts">
  import { computed, ref } from 'vue';
  import { Modal } from 'ant-design-vue';
  const label = ref('');
  const original = ref<Settings>();
  import {
    getRoles,
    saveRoles,
    roleCatalog,
    type Settings,
  } from '@/apis/access';
  const emit = defineEmits(['changed']);
  const username = ref(''),
    draft = ref<Settings>(),
    loading = ref(false),
    saving = ref(false),
    error = ref('');
  const preview = computed(() => {
    const member = draft.value;
    if (!member || member.disabled) return '无';
    if (member.roles.includes('system_admin'))
      return '平台全部权限（含生产查询、执行及成员授权）';
    const permissions = ['test 查询'];
    if (member.roles.includes('developer'))
      permissions.push('test 变更', '生产提单');
    if (member.roles.includes('approver')) permissions.push('变更审批');
    if (member.roles.includes('auditor')) permissions.push('审计摘要');
    return permissions.join('、');
  });
  const diff = computed(() => {
    const old = original.value,
      next = draft.value;
    if (!old || !next) return '';
    const changes: string[] = [];
    if (old.disabled !== next.disabled)
      changes.push(next.disabled ? '停用成员' : '恢复访问');
    for (const role of roleCatalog) {
      const has = next.roles.includes(role.value);
      if (has !== old.roles.includes(role.value))
        changes.push((has ? '新增' : '移除') + role.label);
    }
    return changes.join(' · ');
  });
  let revision = 0;
  function close() {
    if (!saving.value) {
      revision++;
      username.value = '';
      draft.value = undefined;
    }
  }
  async function open(user: string, display = user) {
    if (saving.value) return;
    const request = ++revision;
    username.value = user;
    label.value = display;
    draft.value = undefined;
    loading.value = true;
    error.value = '';
    try {
      const { data } = await getRoles(user);
      if (request !== revision) return;
      if (data.code !== 1200 || data.payload.username !== user)
        throw new Error();
      original.value = data.payload;
      draft.value = {
        ...data.payload,
        reason: '',
        roles: [...data.payload.roles],
      };
    } catch {
      if (request === revision) error.value = '角色读取失败，请重试。';
    } finally {
      if (request === revision) loading.value = false;
    }
  }
  async function save() {
    if (!draft.value?.reason?.trim() || !diff.value || saving.value) return;
    if (
      (!original.value?.roles.includes('system_admin') ||
        original.value?.disabled) &&
      draft.value.roles.includes('system_admin')
    ) {
      const current = revision;
      Modal.confirm({
        title: `授予 ${label.value} 系统管理员权限？`,
        content: '该成员将可访问生产数据、执行变更并调整其他成员权限。',
        okText: '确认授权',
        cancelText: '取消',
        onOk: () => (current === revision ? persist() : undefined),
      });
      return;
    }
    await persist();
  }
  async function persist() {
    if (!draft.value || saving.value) return;
    saving.value = true;
    error.value = '';
    try {
      const { data } = await saveRoles(draft.value);
      if (data.code !== 1200) {
        error.value = data.text || '保存失败，请重新加载后重试。';
        return;
      }
      username.value = '';
      draft.value = undefined;
      emit('changed');
    } catch {
      error.value = '保存失败，请核对平台状态。';
    } finally {
      saving.value = false;
    }
  }
  defineExpose({ open });
</script>
<style scoped>
  .preview,
  .diff {
    line-height: 1.65;
    margin: 12px 0;
  }
  .diff {
    color: var(--ui-focus);
  }
  .status {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin: 4px 0 20px;
  }
  p,
  small {
    color: var(--ui-text-muted);
    font-size: 13px;
    line-height: 1.6;
  }
  .options {
    display: grid;
    gap: 10px;
    margin: 16px 0;
  }
  .options .option {
    margin: 0;
    padding: 14px;
    align-items: baseline;
    border: 1px solid var(--ui-border);
    border-radius: 8px;
  }
  .option:has(:checked) {
    background: var(--ui-accent-soft);
    border-color: var(--ui-focus);
  }
  .option small {
    display: block;
    margin-top: 4px;
  }
</style>
