<template>
  <div class="form-grid">
    <a-form-item name="limit" :label="t('setting.adv.query.limit')">
      <a-input-number v-model:value="other.limit" :min="1" :precision="0" />
    </a-form-item>
    <a-form-item name="ex_query_time" :label="t('setting.adv.query.expire')">
      <a-input-number
        v-model:value="other.ex_query_time"
        :min="1"
        :precision="0"
        :addon-after="t('setting.adv.query.mins')"
      />
    </a-form-item>
  </div>
  <div class="policy-switches">
    <label v-for="key in switches" :key="key.field">
      <a-switch v-model:checked="other[key.field]" :aria-label="t(key.label)" />
      {{ t(key.label) }}
      <a-tooltip
        v-if="key.field === 'manual_execute'"
        :title="t('setting.adv.order.manual.tips')"
        ><InfoCircleOutlined
          tabindex="0"
          :aria-label="t('setting.adv.order.manual.tips')"
      /></a-tooltip>
    </label>
  </div>
  <a-form-item v-if="other.risk_policy" :label="t('order.risk.thresholds')">
    <div class="form-grid risk">
      <a-input-number
        v-model:value="other.risk_policy.high"
        :aria-label="t('order.risk.3')"
        :addon-before="t('order.risk.3')"
        :min="1"
        :max="other.risk_policy.critical - 1"
        :precision="0"
      />
      <a-input-number
        v-model:value="other.risk_policy.critical"
        :aria-label="t('order.risk.4')"
        :addon-before="t('order.risk.4')"
        :min="other.risk_policy.high + 1"
        :max="1000000000"
        :precision="0"
      />
    </div>
  </a-form-item>
  <div class="form-grid">
    <a-form-item
      v-for="field in fields"
      :key="field.key"
      :label="t(field.label)"
      :extra="
        field.key === 'production_audit_tags'
          ? t('setting.adv.production.tags.help')
          : undefined
      "
    >
      <div class="tag-entry">
        <a-input
          v-model:value="inputs[field.key]"
          :aria-label="t(field.label)"
          :placeholder="t(field.label + '.tips')"
          @press-enter.prevent="add(field.key)"
        />
        <a-button
          :disabled="!inputs[field.key].trim()"
          @click="add(field.key)"
          >{{ t('setting.add') }}</a-button
        >
      </div>
      <div v-if="other[field.key].length" class="tag-list">
        <span v-for="item in other[field.key]" :key="item"
          >{{ item }}
          <button
            type="button"
            :disabled="disabled"
            :aria-label="t('common.delete') + ' ' + item"
            @click="
              other[field.key] = other[field.key].filter((v) => v !== item)
            "
            ><CloseOutlined
          /></button>
        </span>
      </div>
    </a-form-item>
    <a-form-item :label="t('setting.adv.domain')" name="domain"
      ><a-input v-model:value="other.domain"
    /></a-form-item>
  </div>
</template>
<script setup lang="ts">
  import { reactive } from 'vue';
  import { useI18n } from 'vue-i18n';
  import { InfoCircleOutlined, CloseOutlined } from '@ant-design/icons-vue';
  import type { Other } from '@/apis/setting';
  const props = defineProps<{ disabled: boolean }>();
  const other = defineModel<Other>({ required: true });
  const { t } = useI18n();
  const switches = [
    { field: 'query', label: 'setting.adv.query.open' },
    { field: 'export', label: 'setting.adv.query.export' },
    { field: 'manual_execute', label: 'setting.adv.order.manual' },
  ] as const;
  const fields = [
    { key: 'idc', label: 'setting.adv.env' },
    { key: 'production_audit_tags', label: 'setting.adv.production.tags' },
  ] as const;
  const inputs = reactive({ idc: '', production_audit_tags: '' });
  function add(key: keyof typeof inputs) {
    const value = inputs[key].trim();
    if (!value || props.disabled) return;
    const tags = other.value[key];
    if (!tags.some((item) => item.toLowerCase() === value.toLowerCase()))
      tags.push(value);
    inputs[key] = '';
  }
</script>
<style scoped>
  .ant-input-number,
  :deep(.ant-input-number-group-wrapper) {
    width: 100%;
  }
  .policy-switches {
    display: flex;
    flex-wrap: wrap;
    gap: 16px 32px;
    margin: 4px 0 24px;
  }
  .policy-switches label {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    cursor: pointer;
  }
  .policy-switches .anticon {
    color: var(--ui-text-muted);
  }
  .risk {
    row-gap: 10px;
  }
  .tag-entry {
    display: flex;
    gap: 8px;
  }
  .tag-list {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 8px;
  }
  .tag-list > span {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding-inline-start: 8px;
    border-radius: 5px;
    background: var(--ui-surface-2);
    border: 1px solid var(--ui-border);
    color: var(--ui-text);
    overflow-wrap: anywhere;
    max-width: 100%;
    font-size: 13px;
  }
  .tag-list button {
    min-width: 28px;
    height: 28px;
    display: grid;
    place-items: center;
    background: none;
    border: 0;
    cursor: pointer;
    color: var(--ui-text-muted);
    font-size: 12px;
  }
  .tag-list button:hover {
    color: var(--ui-focus);
  }
</style>
