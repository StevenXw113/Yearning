<template>
  <PageHeader title="成员与授权" />
  <a-tabs v-model:activeKey="active" @change="changeTab">
    <a-tab-pane key="members" tab="成员列表">
      <p class="hint"
        >企业成员首次统一登录后自动建档，系统管理员可设置角色与平台状态。常驻本地管理员的角色固定，密码可在个人资料中修改。</p
      >
      <UserTable @history="showHistory" />
    </a-tab-pane>
    <a-tab-pane key="events" tab="授权记录">
      <div class="toolbar">
        <a-tag v-if="filter" closable @close="showHistory()"
          >{{ filter.real_name }} ·
          {{ filter.sso_user_id || filter.login_name }}</a-tag
        >
        <span v-else>全部成员的角色与平台状态变更</span>
        <a-button :loading="busy" @click="load(false)">刷新</a-button>
      </div>
      <a-alert
        v-if="failed"
        type="error"
        message="无法读取授权记录，请重试。"
        show-icon
      />
      <a-table
        :columns="columns"
        :data-source="events"
        row-key="id"
        :pagination="false"
        :loading="busy"
        :scroll="{ x: 940 }"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'time'">{{
            new Date(record.created_at).toLocaleString()
          }}</template>
          <template v-if="column.key === 'actor'">{{
            record.actor === 'local-admin-bootstrap'
              ? '本地管理员初始化'
              : record.actor === 'local-config'
                ? '主机配置'
                : record.actor === 'bootstrap'
                  ? '首次初始化'
                  : record.actor === 'offline-recovery'
                    ? '管理员恢复'
                    : record.actor
          }}</template>
          <template v-if="column.key === 'diff'"
            ><div class="previous">{{ description(record.before) }}</div
            ><div>{{ description(record.after) }}</div></template
          >
        </template>
      </a-table>
      <a-button v-if="more" block :loading="busy" @click="load(true)"
        >加载更早记录</a-button
      >
    </a-tab-pane>
  </a-tabs>
</template>
<script lang="ts" setup>
  import { ref } from 'vue';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import UserTable from './userTable.vue';
  import {
    getMemberEvents,
    type UserTableData,
    type MemberEvent,
  } from '@/apis/user';
  import { roleName } from '@/apis/access';
  const columns = [
    { key: 'time', title: '变更时间', width: 184 },
    { dataIndex: 'member', title: '成员' },
    { key: 'diff', title: '变更前 / 变更后', width: 276 },
    { key: 'actor', title: '操作人' },
    { dataIndex: 'reason', title: '原因' },
  ];
  const active = ref('members'),
    filter = ref<UserTableData>(),
    events = ref<MemberEvent[]>([]),
    busy = ref(false),
    failed = ref(false),
    more = ref(false);
  let serial = 0;
  function description(s: MemberEvent['before']) {
    return [
      s.disabled ? '已停用' : '已启用',
      ...(s.roles ?? []).map(roleName),
    ].join(' · ');
  }
  function showHistory(row?: UserTableData) {
    filter.value = row;
    active.value = 'events';
    void load(false);
  }
  function changeTab(key: string | number) {
    if (key === 'events') showHistory();
  }
  async function load(append: boolean) {
    const n = ++serial;
    busy.value = true;
    failed.value = false;
    if (!append) {
      events.value = [];
      more.value = false;
    }
    try {
      const { data } = await getMemberEvents(
        append ? events.value[events.value.length - 1]?.id : undefined,
        filter.value?.username,
      );
      if (n !== serial) return;
      if (data.code !== 1200) throw new Error();
      const rows = data.payload || [];
      events.value.push(...rows);
      more.value = rows.length === 50;
    } catch {
      if (n === serial) failed.value = true;
    } finally {
      if (n === serial) busy.value = false;
    }
  }
</script>
<style scoped>
  .hint,
  .toolbar,
  .previous {
    color: var(--ui-text-muted);
  }
  .hint,
  .toolbar {
    margin-bottom: 16px;
  }
  .toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .previous {
    margin-bottom: 4px;
    font-size: 12px;
  }
</style>
