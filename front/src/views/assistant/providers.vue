<template>
  <section class="provider-page">
    <header class="page-toolbar"
      ><div
        ><h1>AI Provider</h1
        ><p>配置 OpenAI 兼容模型、隐私轨道与参考计价。数值越小越优先。</p></div
      ><a-space
        ><RouterLink to="/admin/review-engine/ai-budget">AI 预算</RouterLink
        ><a-button type="primary" @click="edit()"
          >新增 Provider</a-button
        ></a-space
      ></header
    >
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      closable
      show-icon
      @close="error = ''"
    />
    <a-table
      :columns="columns"
      :data-source="providers"
      :loading="loading"
      row-key="id"
      size="small"
      :scroll="{ x: 850 }"
      :pagination="false"
    >
      <template #bodyCell="{ column, record }">
        <template v-if="column.key === 'profile'"
          ><a-tag :color="record.profile === 'san' ? 'green' : 'blue'">{{
            record.profile
          }}</a-tag></template
        >
        <template v-else-if="column.key === 'enabled'"
          ><a-tag :color="record.enabled ? 'green' : undefined">{{
            record.enabled ? '启用' : '停用'
          }}</a-tag></template
        >
        <template v-else-if="column.key === 'key'">{{
          record.has_api_key ? '已配置' : '未配置'
        }}</template>
        <template v-else-if="column.key === 'actions'"
          ><a-space
            ><a-button size="small" @click="edit(record)">编辑</a-button
            ><a-popconfirm
              title="删除此 Provider？正在进行的调用可能仍在使用它。"
              @confirm="remove(record)"
              ><a-button size="small" danger>删除</a-button></a-popconfirm
            ></a-space
          ></template
        >
      </template>
    </a-table>
    <a-modal
      v-model:open="open"
      :title="form.id ? '编辑 Provider' : '新增 Provider'"
      :width="900"
      :confirm-loading="saving"
      :mask-closable="false"
      ok-text="保存配置"
      @ok="save"
    >
      <a-alert
        v-if="formError"
        type="error"
        :message="formError"
        show-icon
        class="form-error"
      />
      <a-form layout="vertical" size="small" class="provider-form">
        <div class="form-grid">
          <a-form-item label="名称" required
            ><a-input
              v-model:value="form.name"
              :maxlength="100"
              placeholder="例如 cloud-primary"
          /></a-form-item>
          <a-form-item label="隐私轨道" required
            ><a-select v-model:value="form.profile"
              ><a-select-option value="default"
                >default · 外发前匿名化</a-select-option
              ><a-select-option value="san"
                >san · 可信内网原生上下文</a-select-option
              ></a-select
            ></a-form-item
          >
          <a-form-item label="选择优先级"
            ><a-input-number
              v-model:value="form.selection_priority"
              :min="0"
              :max="10000"
              :precision="0"
          /></a-form-item>
          <a-form-item label="Base URL" required class="span-two"
            ><a-input
              v-model:value="form.base_url"
              placeholder="https://模型网关/v1"
          /></a-form-item>
          <a-form-item label="Model Name" required
            ><a-input v-model:value="form.model" placeholder="填写实际模型标识"
          /></a-form-item>
          <a-form-item label="API Key" class="span-two"
            ><a-input-password
              v-model:value="form.api_key"
              autocomplete="new-password"
              :placeholder="
                form.has_api_key
                  ? '已配置，留空保持原值'
                  : '输入 API Key，保存后不回显'
              "
            /><a-checkbox
              v-if="form.has_api_key"
              v-model:checked="form.clear_api_key"
              >清除已保存的 API Key</a-checkbox
            ></a-form-item
          >
          <a-form-item label="状态"
            ><a-switch
              v-model:checked="form.enabled"
              checked-children="启用"
              un-checked-children="停用"
          /></a-form-item>
          <a-form-item label="Temperature"
            ><a-input-number
              v-model:value="form.temperature"
              :min="0"
              :max="2"
              :step="0.1"
          /></a-form-item>
          <a-form-item label="最大输出 Token"
            ><a-input-number
              v-model:value="form.max_tokens"
              :min="1"
              :max="32768"
              :precision="0"
          /></a-form-item>
          <a-form-item label="推理强度"
            ><a-select v-model:value="form.reasoning_effort"
              ><a-select-option value="">不发送此参数</a-select-option
              ><a-select-option value="low">low</a-select-option
              ><a-select-option value="medium">medium</a-select-option
              ><a-select-option value="high">high</a-select-option></a-select
            ></a-form-item
          >
        </div>
        <a-alert
          :type="form.profile === 'san' ? 'warning' : 'info'"
          :message="
            form.profile === 'san'
              ? 'san 仅允许可信内网端点，可能接收真实结构信息。模型名称不会自动赋予信任；回退公网时必须重新匿名化。'
              : 'default 强制公网 HTTPS；完整请求匿名化并校验后才会发送。'
          "
        />
        <div class="price-heading"
          ><strong>参考计价</strong
          ><a-button size="small" @click="addPrice">新增生效时段</a-button></div
        >
        <p class="price-hint"
          >价格单位：所选币种 / 百万 Token。免费内网模型请显式填
          0。跨午夜的时段分成两条，结束时间不包含在区间内。</p
        >
        <div v-for="(price, index) in prices" :key="index" class="price-card">
          <div class="price-grid">
            <label
              >生效日期<a-input
                v-model:value="price.effective_date"
                type="date"
            /></label>
            <label
              >时区<a-input
                v-model:value="price.timezone"
                placeholder="Asia/Shanghai"
            /></label>
            <label
              >币种<a-select v-model:value="price.currency"
                ><a-select-option value="CNY">CNY</a-select-option
                ><a-select-option value="USD">USD</a-select-option></a-select
              ></label
            >
            <label
              >开始时间<a-input v-model:value="price.start" type="time"
            /></label>
            <label
              >结束时间<a-input v-model:value="price.end" placeholder="24:00"
            /></label>
            <label
              >普通输入<a-input-number
                v-model:value="price.input"
                :min="0"
                :precision="6"
            /></label>
            <label
              >输出<a-input-number
                v-model:value="price.output"
                :min="0"
                :precision="6"
            /></label>
            <label
              >缓存读取<a-input-number
                v-model:value="price.cached"
                :min="0"
                :precision="6"
            /></label>
            <label
              >缓存写入<a-input-number
                v-model:value="price.write"
                :min="0"
                :precision="6"
            /></label>
          </div>
          <a-button
            size="small"
            type="text"
            danger
            @click="prices.splice(index, 1)"
            >移除此时段</a-button
          >
        </div>
        <p v-if="form.plan_hash" class="plan-hash"
          >配置指纹：{{ form.plan_hash }}</p
        >
      </a-form>
    </a-modal>
  </section>
</template>
<script setup lang="ts">
  import { onMounted, ref } from 'vue';
  import { RouterLink } from 'vue-router';
  import {
    listProviders,
    saveProvider,
    removeProvider,
    type AssistantProvider,
    type ProviderPrice,
  } from '@/apis/assistant';
  interface PriceForm {
    effective_date: string;
    timezone: string;
    start: string;
    end: string;
    currency: 'CNY' | 'USD';
    input: number | undefined;
    output: number | undefined;
    cached: number | undefined;
    write: number | undefined;
  }
  const defaults = (): AssistantProvider => ({
    id: '',
    revision: 0,
    name: '',
    base_url: '',
    model: '',
    profile: 'default',
    enabled: false,
    selection_priority: 1,
    temperature: 0.1,
    max_tokens: 4096,
    reasoning_effort: '',
    api_key: '',
    clear_api_key: false,
    prices: [],
  });
  const providers = ref<AssistantProvider[]>([]),
    form = ref<AssistantProvider>(defaults()),
    prices = ref<PriceForm[]>([]);
  const loading = ref(false),
    saving = ref(false),
    open = ref(false),
    error = ref(''),
    formError = ref('');
  const columns = [
    { title: '名称', dataIndex: 'name' },
    { title: '模型', dataIndex: 'model' },
    { title: '轨道', key: 'profile' },
    { title: '优先级', dataIndex: 'selection_priority' },
    { title: '状态', key: 'enabled' },
    { title: 'API Key', key: 'key' },
    { title: '操作', key: 'actions' },
  ];
  const message = (err: unknown) =>
    err instanceof Error ? err.message : '请求失败';
  const time = (minutes: number) =>
    `${Math.floor(minutes / 60)
      .toString()
      .padStart(2, '0')}:${(minutes % 60).toString().padStart(2, '0')}`;
  function minute(value: string) {
    if (!/^(?:[01]\d|2[0-3]):[0-5]\d$|^24:00$/.test(value))
      throw new Error('时间格式为 HH:mm，结束时间可以填写 24:00');
    const [hours, minutes] = value.split(':').map(Number);
    return hours * 60 + minutes;
  }
  function localDate() {
    const date = new Date();
    return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`;
  }
  function priceMicros(value: number | undefined) {
    if (typeof value !== 'number' || !Number.isFinite(value) || value < 0)
      throw new Error('请填写全部参考单价；免费模型请明确填写 0');
    const micros = Math.round(value * 1e6);
    if (!Number.isSafeInteger(micros)) throw new Error('参考单价超出支持范围');
    return micros;
  }
  function addPrice() {
    prices.value.push({
      effective_date: localDate(),
      timezone: 'Asia/Shanghai',
      start: '00:00',
      end: '24:00',
      currency: 'CNY',
      input: undefined,
      output: undefined,
      cached: undefined,
      write: undefined,
    });
  }
  function edit(provider?: AssistantProvider) {
    form.value = provider
      ? { ...provider, api_key: '', clear_api_key: false }
      : defaults();
    prices.value = (provider?.prices || []).map((price) => ({
      effective_date: price.effective_date,
      timezone: price.timezone,
      start: time(price.start_minute),
      end: time(price.end_minute),
      currency: price.currency,
      input: price.input_micros / 1e6,
      output: price.output_micros / 1e6,
      cached: price.cached_input_micros / 1e6,
      write: price.cache_write_micros / 1e6,
    }));
    if (!prices.value.length) addPrice();
    formError.value = '';
    open.value = true;
  }
  async function load() {
    loading.value = true;
    try {
      providers.value = await listProviders();
    } catch (err) {
      error.value = message(err);
    } finally {
      loading.value = false;
    }
  }
  async function save() {
    if (saving.value) return;
    formError.value = '';
    try {
      if (
        !form.value.name.trim() ||
        !form.value.base_url.trim() ||
        !form.value.model.trim()
      )
        throw new Error('请填写名称、Base URL 和模型名称');
      if (form.value.api_key && form.value.clear_api_key)
        throw new Error('填写新 Key 与清除 Key 不能同时选择');
      if (form.value.enabled && !prices.value.length)
        throw new Error('启用 Provider 前请至少配置一个参考计价时段');
      const encoded: ProviderPrice[] = prices.value.map((price) => {
        const start = minute(price.start),
          end = minute(price.end);
        if (start >= end) throw new Error('计价时段开始时间必须早于结束时间');
        if (!price.effective_date || !price.timezone.trim())
          throw new Error('请填写计价生效日期和时区');
        return {
          effective_date: price.effective_date,
          timezone: price.timezone,
          start_minute: start,
          end_minute: end,
          currency: price.currency,
          input_micros: priceMicros(price.input),
          output_micros: priceMicros(price.output),
          cached_input_micros: priceMicros(price.cached),
          cache_write_micros: priceMicros(price.write),
        };
      });
      saving.value = true;
      await saveProvider({ ...form.value, prices: encoded });
      open.value = false;
      await load();
    } catch (err) {
      formError.value = message(err);
    } finally {
      saving.value = false;
    }
  }
  async function remove(provider: AssistantProvider) {
    try {
      await removeProvider(provider.id, provider.revision);
      await load();
    } catch (err) {
      error.value = message(err);
    }
  }
  onMounted(load);
</script>
<style scoped>
  h1 {
    margin: 0 0 5px;
    font-size: 20px;
  }
  .page-toolbar p {
    margin: 0;
    font-size: 12px;
    color: var(--ui-text-muted);
  }
  .provider-page > :deep(.ant-alert) {
    margin-bottom: 12px;
  }
  .form-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 0 12px;
  }
  .span-two {
    grid-column: span 2;
  }
  .provider-form :deep(.ant-form-item) {
    margin-bottom: 12px;
  }
  .provider-form :deep(.ant-input-number) {
    width: 100%;
  }
  .form-error {
    margin-bottom: 12px;
  }
  .price-heading {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin: 16px 0 6px;
  }
  .price-hint,
  .plan-hash {
    color: var(--ui-text-muted);
    font-size: 12px;
    overflow-wrap: anywhere;
  }
  .price-card {
    border: 1px solid var(--ui-border);
    padding: 10px;
    border-radius: 6px;
    margin-bottom: 8px;
    background: var(--ui-surface-2);
  }
  .price-grid {
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: 8px;
  }
  .price-grid label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 12px;
    color: var(--ui-text-muted);
  }
  @media (max-width: 767px) {
    .form-grid,
    .price-grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .span-two {
      grid-column: span 2;
    }
  }
</style>
