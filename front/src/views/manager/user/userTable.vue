<template>
  <section class="directory" aria-label="成员目录">
    <div class="view-tabs" role="group" aria-label="平台状态和刷新">
      <button
        v-for="tab in tabs"
        :key="tab.id"
        type="button"
        :aria-pressed="filters.status === tab.id"
        @click="selectStatus(tab.id)"
      >
        {{ tab.name }} <span>{{ counts[tab.id] ?? '–' }}</span>
      </button>
      <a-button
        title="刷新成员和角色"
        class="reload"
        type="text"
        aria-label="刷新成员列表"
        :loading="loading"
        @click="reload"
        ><template #icon><ReloadOutlined /></template
      ></a-button>
    </div>
    <form class="tools" role="search" @submit.prevent="search">
      <a-input
        ref="keywordInput"
        v-model:value="filters.keyword"
        allow-clear
        :placeholder="filtered ? '搜索成员' : '搜索姓名、SSO 账号或成员 ID'"
        title="搜索姓名、SSO 账号或成员 ID"
        aria-label="搜索成员"
        @change="scheduleSearch"
        @press-enter="submitSearch"
        ><template #prefix><SearchOutlined /></template
      ></a-input>
      <a-select
        v-model:value="filters.role"
        placeholder="角色"
        aria-label="已分配角色"
        allow-clear
        show-search
        option-filter-prop="label"
        :options="roleOptions"
        @change="search"
      />
      <a-button v-if="filtered" type="link" class="reset" @click="clearFilters"
        >清除筛选</a-button
      >
    </form>
    <a-spin :spinning="loading" :delay="180">
      <div class="grid headings"
        ><span>成员 / 账号</span><span>最近登录</span><span>角色</span
        ><span>平台状态</span><span>操作</span></div
      >
      <a-alert v-if="failed" type="error" show-icon message="成员列表加载失败"
        ><template #action
          ><a-button size="small" @click="refresh">重试</a-button></template
        ></a-alert
      >
      <a-empty
        v-else-if="!rows.length && !loading"
        class="empty"
        :description="filtered ? '没有符合条件的成员' : '暂无成员'"
      >
        <a-button v-if="filtered" @click="clearFilters">清除筛选</a-button>
      </a-empty>
      <article
        v-for="row in rows"
        :key="row.id"
        class="grid member"
        :aria-label="row.login_name"
        :inert="loading"
      >
        <div class="identity">
          <a-avatar aria-hidden="true" :size="38" class="avatar">{{
            Array.from(row.real_name || row.username)[0]?.toUpperCase()
          }}</a-avatar>
          <div
            ><div class="name"
              ><strong>{{ row.real_name || row.username }}</strong
              ><span v-if="row.username === store.account.user" class="self"
                >当前账号</span
              ></div
            ><small
              >{{ row.login_name }}
              <span v-if="row.username !== 'local_admin'" class="origin"
                >SSO · {{ row.sso_user_id }}</span
              ></small
            ></div
          >
        </div>
        <div class="contact"
          ><span>{{
            row.last_login_at
              ? new Date(row.last_login_at).toLocaleString()
              : '—'
          }}</span></div
        >
        <div class="rights">
          <div class="chips">
            <span
              v-for="role in visibleRoles(row)"
              :key="role"
              :class="{ 'admin-role': role === 'system_admin' }"
              >{{ roleName(role) }}</span
            >
          </div>
          <small v-if="row.disabled">账号停用，权限不生效</small>
          <small v-else-if="row.roles.includes('system_admin')"
            >平台全部权限</small
          >
          <small v-else-if="row.roles.length === 1">默认仅可查询 test</small>
        </div>
        <div class="state"
          ><a-badge
            :status="row.disabled ? 'default' : 'success'"
            :text="row.disabled ? '已停用' : '已启用'"
        /></div>
        <div class="actions">
          <a-button
            v-if="
              row.username !== store.account.user &&
              row.username !== 'local_admin'
            "
            size="small"
            type="link"
            @click="roles?.open(row.username, row.real_name || row.login_name)"
            >设置角色</a-button
          >

          <a-button type="link" size="small" @click="emit('history', row)"
            >授权记录</a-button
          >
        </div>
      </article>
    </a-spin>
    <footer v-if="!failed && total > 0"
      ><span role="status"
        >{{ filtered ? '筛选结果：' : '共 ' }}{{ total }} 位成员</span
      ><a-pagination
        :current="current"
        :page-size="pageSize"
        :total="total"
        :page-size-options="['10', '20', '50', '100']"
        :disabled="loading"
        show-size-changer
        :show-less-items="true"
        size="small"
        @change="changePage"
    /></footer>
  </section>
  <AccountRoles ref="roles" @changed="refresh" />
</template>
<script setup lang="ts">
  import { computed, ref, reactive, onMounted, onBeforeUnmount } from 'vue';
  import { SearchOutlined, ReloadOutlined } from '@ant-design/icons-vue';
  import { getUserList, type UserExpr, type UserTableData } from '@/apis/user';
  const emit = defineEmits<{ history: [row: UserTableData] }>();
  import { roleCatalog, roleName } from '@/apis/access';
  const roleOptions = roleCatalog.map(({ label, value }) => ({ label, value }));
  import { useUserStore } from '@/store';
  import AccountRoles from './AccountRoles.vue';
  const store = useUserStore();
  const tabs = [
    { id: 'all', name: '全部成员' },
    { id: 'active', name: '已启用' },
    { id: 'disabled', name: '已停用' },
  ];
  const filters = reactive<UserExpr>({ keyword: '', status: 'all' });
  const filtered = computed(
    () => !!(filters.keyword || filters.role || filters.status !== 'all'),
  );
  const rows = ref<UserTableData[]>([]),
    counts = ref<Record<string, number>>({});
  const roles = ref<InstanceType<typeof AccountRoles>>();
  const total = ref(0),
    current = ref(1),
    pageSize = ref(20),
    loading = ref(false),
    failed = ref(false);
  let generation = 0,
    timer: ReturnType<typeof setTimeout>;
  function visibleRoles(row: UserTableData) {
    if (row.username === 'local_admin' && row.roles.includes('system_admin')) {
      return row.roles.filter((role) => role !== 'tester');
    }
    return row.roles;
  }
  async function refresh() {
    clearTimeout(timer);
    const id = ++generation;
    loading.value = true;
    failed.value = false;
    try {
      const { data } = await getUserList({
        current: current.value,
        pageSize: pageSize.value,
        expr: { ...filters, keyword: filters.keyword.trim() },
      });
      if (id !== generation) return;
      if (data.code !== 1200) throw new Error('directory');
      total.value = data.payload.page;
      counts.value = data.payload.counts;
      const last = Math.max(1, Math.ceil(total.value / pageSize.value));
      if (current.value > last) {
        current.value = last;
        await refresh();
        return;
      }
      rows.value = data.payload.data || [];
    } catch {
      if (id === generation) {
        failed.value = true;
        rows.value = [];
        total.value = 0;
        counts.value = {};
      }
    } finally {
      if (id === generation) loading.value = false;
    }
  }
  function search() {
    current.value = 1;
    void refresh();
  }
  function submitSearch(event: KeyboardEvent) {
    if (event.isComposing) return;
    event.preventDefault();
    search();
  }
  function scheduleSearch(event: Event) {
    if ((event as InputEvent)?.isComposing) return;
    clearTimeout(timer);
    // 输入变化时立即让上一页的在途响应失效，不等防抖结束。
    generation++;
    current.value = 1;
    loading.value = true;
    timer = setTimeout(search, 260);
  }
  function selectStatus(status: string) {
    if (filters.status === status) return;
    filters.status = status;
    search();
  }
  const keywordInput = ref<{ focus(): void }>();
  function clearFilters() {
    reset();
    keywordInput.value?.focus();
  }
  function reset() {
    Object.assign(filters, {
      keyword: '',
      role: undefined,
      status: 'all',
    });
    search();
  }
  function changePage(page: number, size: number) {
    current.value = size === pageSize.value ? page : 1;
    pageSize.value = size;
    void refresh();
  }
  function reload() {
    void refresh();
  }
  onMounted(reload);
  onBeforeUnmount(() => {
    clearTimeout(timer);
    generation++;
  });
  defineExpose({ refresh, reset });
</script>
<style scoped>
  .directory {
    background: var(--ui-surface);
    border: 1px solid var(--ui-border);
    border-radius: var(--ui-radius);
    overflow: hidden;
    color: var(--ui-text);
    container-type: inline-size;
  }
  .view-tabs,
  .tools,
  footer,
  .identity,
  .chips,
  .name {
    display: flex;
    align-items: center;
  }
  .view-tabs {
    gap: 26px;
    border-bottom: 1px solid var(--ui-border);
    padding: 0 22px;
    flex-wrap: wrap;
  }
  .view-tabs button[aria-pressed] {
    font: inherit;
    font-weight: 500;
    padding: 17px 0 15px;
    border: 0;
    border-bottom: 2px solid transparent;
    color: var(--ui-text-muted);
    background: none;
    white-space: nowrap;
    cursor: pointer;
  }
  .view-tabs button[aria-pressed='true'] {
    color: var(--ui-focus);
    border-color: currentColor;
  }
  .view-tabs button[aria-pressed] span {
    font-size: 13px;
    margin-left: 4px;
    font-variant-numeric: tabular-nums;
  }
  .view-tabs button[aria-pressed]:hover {
    color: var(--ui-focus);
  }
  .view-tabs button[aria-pressed]:focus-visible {
    outline-offset: -3px;
  }
  .reload {
    margin-left: auto;
    color: var(--ui-text-muted);
  }
  .tools {
    gap: 10px;
    padding: 18px 22px;
    flex-wrap: wrap;
  }
  .tools > .ant-input-affix-wrapper {
    flex: 1;
    min-width: 220px;
    max-width: 400px;
  }
  .tools > .ant-select {
    width: 152px;
  }
  .tools > .ant-select:last-of-type {
    width: 180px;
  }
  .reset {
    padding-inline: 4px;
  }
  .grid {
    display: grid;
    grid-template-columns:
      minmax(0, 1.15fr) minmax(0, 1.2fr) minmax(0, 1fr)
      92px 174px;
    gap: 16px;
    align-items: center;
    padding: 15px 22px;
    overflow-wrap: anywhere;
    border-bottom: 1px solid var(--ui-border);
  }
  .headings {
    background: var(--ui-surface-2);
    font-size: 13px;
    color: var(--ui-text-muted);
    padding-block: 11px;
  }
  .headings span:last-child {
    text-align: center;
  }
  .member:hover,
  .member:focus-within {
    background: var(--ui-row-hover);
  }
  .identity {
    gap: 12px;
  }
  .name {
    gap: 3px 8px;
    flex-wrap: wrap;
  }
  .self {
    font-size: 12px;
    white-space: nowrap;
  }
  .identity > div,
  .contact,
  .chips span,
  .name strong {
    min-width: 0;
  }
  .avatar {
    flex-shrink: 0;
    color: var(--ui-focus);
    background: var(--ui-accent-soft);
    font-weight: 600;
  }
  small,
  .self,
  footer {
    color: var(--ui-text-muted);
    font-size: 13px;
  }
  small {
    display: block;
    margin-top: 4px;
  }
  .origin {
    white-space: nowrap;
    padding-left: 6px;
    border-left: 1px solid var(--ui-border);
    margin-left: 4px;
  }
  .chips {
    flex-wrap: wrap;
    gap: 4px;
  }
  .chips span {
    font-size: 12px;
    padding: 2px 7px;
    border-radius: 4px;
    background: var(--ui-surface-2);
    border: 1px solid var(--ui-border);
  }
  .chips .admin-role {
    color: var(--ui-focus);
    background: var(--ui-accent-soft);
    border-color: transparent;
  }
  .actions {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    align-items: center;
    gap: 6px;
  }
  .actions .ant-btn {
    height: 34px;
    padding-inline: 4px;
    width: 100%;
  }
  .actions .ant-btn-text {
    color: var(--ui-text-muted);
  }
  .actions .ant-btn:hover {
    background: var(--ui-accent-soft);
    color: var(--ui-focus);
  }
  .empty {
    margin: 45px 0;
  }
  footer {
    padding: 16px 22px;
    gap: 14px;
    justify-content: space-between;
    flex-wrap: wrap;
  }
  @container (max-width: 890px) {
    .headings {
      display: none;
    }
    .member {
      grid-template-columns: minmax(0, 1fr) auto;
      gap: 8px 12px;
    }
    .state {
      grid-column: 2;
      grid-row: 1;
      text-align: right;
    }
    .contact {
      grid-column: 1/-1;
      display: flex;
      flex-wrap: wrap;
      align-items: baseline;
      gap: 4px 10px;
      font-size: 13px;
    }
    .contact small {
      margin-top: 0;
    }
    .tools,
    .member,
    footer {
      padding: 14px 16px;
    }
    .view-tabs {
      padding: 0 16px;
      gap: 18px;
    }
    .tools > .ant-select,
    .tools > .ant-select:last-of-type {
      width: 138px;
    }
    .actions {
      display: flex;
      gap: 6px;
    }
    .actions .ant-btn {
      height: 40px;
      width: auto;
      min-width: 40px;
      padding-inline: 8px;
    }
    .chips button {
      min-height: 36px;
      min-width: 36px;
    }
  }
  @container (max-width: 660px) {
    .tools {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 8px;
    }
    .tools > .ant-input-affix-wrapper {
      grid-area: 1/1/2/-1;
      min-width: 0;
      max-width: none;
    }
    .tools:has(.reset) > .ant-input-affix-wrapper {
      margin-right: 72px;
      width: calc(100% - 72px);
    }
    .tools .reset {
      grid-area: 1/2;
      justify-self: end;
    }
    .tools > .ant-select,
    .tools > .ant-select:last-of-type {
      width: 100%;
    }
    .view-tabs {
      justify-content: space-between;
      gap: 4px;
      padding: 0 12px;
    }
    .reload {
      margin-left: 0;
    }
  }
  @container (max-width: 460px) {
    .view-tabs button[aria-pressed] {
      display: grid;
      gap: 2px;
      padding: 10px 0 8px;
      flex: 1;
      font-size: 13px;
    }
    .view-tabs button[aria-pressed] span {
      margin: 0;
      line-height: 1.35;
      font-weight: 600;
      font-size: 14px;
      overflow-wrap: anywhere;
      white-space: normal;
    }
    .view-tabs {
      align-items: stretch;
      gap: 2px;
      padding: 0 6px;
    }
    .reload {
      align-self: center;
    }
    .tools,
    .member,
    footer {
      padding: 12px;
    }
    .member {
      gap: 8px;
    }
    .identity {
      gap: 8px;
    }
    .rights,
    .actions {
      grid-column: 1/-1;
    }
    .actions {
      justify-content: flex-end;
      margin: -4px 0 -6px;
    }
    .actions .ant-btn {
      height: 44px;
      min-width: 44px;
    }
    footer {
      gap: 8px;
    }
  }
</style>
