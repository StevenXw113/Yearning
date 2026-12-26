<template>
  <!-- 自定义审核规则：内置规则编译在引擎里，这里补文本层正则检查 -->
  <section>
    <div class="page-toolbar"
      ><h2 class="section-title">{{ $t('customRule') }}</h2>
      <a-button type="primary" @click="openRule()">{{
        $t('customRuleAdd')
      }}</a-button>
    </div>
    <div class="text-filter">
      <a-input
        class="text-search"
        v-model:value="keyword"
        allow-clear
        :placeholder="t('ruleTextSearch')"
        :aria-label="t('ruleTextSearch')"
        ><template #prefix><SearchOutlined /></template
      ></a-input>
      <span role="status" v-if="!loading && !failed">{{
        t('ruleMatches', { count: filtered.length, total: ruleList.length })
      }}</span>
    </div>
    <a-alert v-if="failed" :message="t('ruleLoadFailed')" show-icon type="error"
      ><template #action
        ><a-button @click="getRuleList">{{
          t('common.retryLoad')
        }}</a-button></template
      ></a-alert
    >
    <a-table
      v-else
      row-key="id"
      :loading="loading"
      :scroll="compact ? undefined : { x: 820 }"
      bordered
      size="small"
      :columns="ruleCol"
      :data-source="filtered"
      :pagination="{ pageSize: 10, hideOnSinglePage: true }"
    >
      <template #emptyText
        ><a-empty
          :description="t(keyword.trim() ? 'ruleNoMatches' : 'ruleTextEmpty')"
          ><a-button v-if="keyword.trim()" @click="keyword = ''">{{
            t('ruleClearFilters')
          }}</a-button></a-empty
        ></template
      >
      <template #bodyCell="{ column, record }">
        <template v-if="compact"
          ><strong>{{ record.name }}</strong
          ><p>{{ record.desc }}</p></template
        >
        <template v-if="compact || column.dataIndex === 'pattern'">
          <code>{{ record.pattern }}</code>
        </template>
        <div
          v-if="compact || column.dataIndex === 'level'"
          :class="{ severity: compact }"
        >
          {{
            record.level === 'warning'
              ? $t('customRuleLevelWarn')
              : $t('customRuleLevelError')
          }}
        </div>
        <template v-if="compact || column.dataIndex === 'enabled'">
          <a-switch
            :checked="record.enabled === 1"
            :loading="toggling.has(record.id)"
            :aria-label="record.name"
            @change="(v: boolean) => toggleRule(record, v)"
          />
        </template>
        <template v-if="compact || column.dataIndex === 'action'">
          <a-button
            :class="{ edit: compact }"
            size="small"
            :disabled="toggling.has(record.id)"
            @click="openRule(record)"
          >
            {{ $t('common.edit') }}
          </a-button>
          <a-popconfirm
            :disabled="toggling.has(record.id)"
            :title="$t('customRuleDeleteConfirm')"
            @confirm="removeRule(record.id)"
          >
            <a-button
              :disabled="toggling.has(record.id)"
              type="primary"
              size="small"
              danger
              ghost
              style="margin-left: 8px"
            >
              {{ $t('common.delete') }}
            </a-button>
          </a-popconfirm>
        </template>
      </template>
    </a-table>
  </section>

  <a-modal
    v-model:open="ruleOpen"
    :title="ruleForm.id ? $t('customRuleEdit') : $t('customRuleAdd')"
    :confirm-loading="saving"
    :closable="!saving"
    :mask-closable="!saving"
    :keyboard="!saving"
    :cancel-button-props="{ disabled: saving }"
    @ok="saveRule"
  >
    <a-form layout="vertical">
      <a-form-item :label="$t('customRuleName')" required>
        <a-input v-model:value="ruleForm.name" />
      </a-form-item>
      <a-form-item
        :label="$t('customRulePattern')"
        :tooltip="$t('customRuleHelp')"
        required
      >
        <a-input
          v-model:value="ruleForm.pattern"
          :placeholder="'\\bdrop\\s+table\\b'"
        />
      </a-form-item>
      <a-form-item :label="$t('customRuleLevel')">
        <a-radio-group v-model:value="ruleForm.level">
          <a-radio value="error">{{ $t('customRuleLevelError') }}</a-radio>
          <a-radio value="warning">{{ $t('customRuleLevelWarn') }}</a-radio>
        </a-radio-group>
      </a-form-item>
      <a-form-item :label="$t('customRuleDesc')">
        <a-input v-model:value="ruleForm.desc" />
      </a-form-item>
      <a-form-item :label="$t('customRuleEnabled')">
        <a-switch v-model:checked="ruleEnabled" />
      </a-form-item>
    </a-form>
  </a-modal>
</template>
<script setup lang="ts">
  import { computed, onMounted, reactive, ref } from 'vue';
  import { useI18n } from 'vue-i18n';
  import { SearchOutlined } from '@ant-design/icons-vue';
  import { useMediaQuery } from '@vueuse/core';
  import { App } from 'ant-design-vue';
  import {
    getCustomRuleList,
    saveCustomRule,
    deleteCustomRule,
    type CustomRuleItem,
  } from '@/apis/rules';
  const { t } = useI18n();
  const { message } = App.useApp();
  // ---- 自定义审核规则（正则文本规则） ----
  const ruleList = ref<CustomRuleItem[]>([]);

  const ruleOpen = ref(false);
  const keyword = ref('');
  const loading = ref(false);
  const saving = ref(false);
  const failed = ref(false);
  const toggling = ref(new Set<number>());
  const filtered = computed(() => {
    const query = keyword.value.trim().toLowerCase();
    return ruleList.value.filter((item) =>
      [item.name, item.pattern, item.desc]
        .join(' ')
        .toLowerCase()
        .includes(query),
    );
  });

  const emptyRule = (): CustomRuleItem => ({
    name: '',
    desc: '',
    pattern: '',
    level: 'error',
    enabled: 1,
  });

  const ruleForm = reactive<CustomRuleItem>(emptyRule());

  const ruleEnabled = computed({
    get: () => ruleForm.enabled === 1,
    set: (v: boolean) => (ruleForm.enabled = v ? 1 : 0),
  });

  const compact = useMediaQuery('(max-width:767px)');
  const ruleCol = computed(() =>
    compact.value
      ? [{ title: t('customRule'), dataIndex: 'name' }]
      : [
          { title: t('customRuleName'), dataIndex: 'name', width: 180 },
          { title: t('customRulePattern'), dataIndex: 'pattern' },
          { title: t('customRuleLevel'), dataIndex: 'level', width: 100 },
          { title: t('customRuleEnabled'), dataIndex: 'enabled', width: 90 },
          { title: t('common.action'), dataIndex: 'action', width: 190 },
        ],
  );

  const getRuleList = async () => {
    loading.value = true;
    failed.value = false;
    try {
      const { data } = await getCustomRuleList();
      if (data.code !== 1200) failed.value = true;
      else ruleList.value = data.payload ?? [];
    } catch {
      failed.value = true;
    } finally {
      loading.value = false;
    }
  };

  const openRule = (record?: CustomRuleItem) => {
    Object.assign(
      ruleForm,
      record ? { ...record } : { ...emptyRule(), id: undefined },
    );
    ruleOpen.value = true;
  };

  const saveRule = async () => {
    if (saving.value) return;
    saving.value = true;
    try {
      const { data } = await saveCustomRule({ ...ruleForm });
      if (data.code !== 1200) return;
      message.success(t('customRuleSaved'));
      ruleOpen.value = false;
      await getRuleList();
    } finally {
      saving.value = false;
    }
  };

  const toggleRule = async (record: CustomRuleItem, v: boolean) => {
    if (!record.id || toggling.value.has(record.id)) return;
    toggling.value.add(record.id);
    try {
      const { data } = await saveCustomRule({ ...record, enabled: v ? 1 : 0 });
      if (data.code !== 1200) return;
      record.enabled = v ? 1 : 0;
    } finally {
      toggling.value.delete(record.id);
    }
  };

  const removeRule = async (id?: number) => {
    const { data } = await deleteCustomRule({ id });
    if (data.code !== 1200) return;
    message.success(t('customRuleDeleted'));
    getRuleList();
  };

  onMounted(getRuleList);
</script>
<style scoped>
  .text-filter {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 10px 16px;
    margin-bottom: 16px;
    color: var(--ui-text-muted);
  }
  .text-filter .text-search {
    width: min(100%, 380px);
  }
  .severity {
    margin: 8px 0;
    color: var(--ui-text-muted);
  }
  .edit {
    margin-left: 16px;
  }
  code {
    overflow-wrap: anywhere;
  }
</style>
