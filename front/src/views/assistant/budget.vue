<template>
  <section class="budget-page">
    <header class="page-toolbar"
      ><div
        ><h1>AI 预算</h1
        ><p>统一管理助手 AI 调用额度，调用前预留，结束后结算。</p></div
      ><a-space
        ><RouterLink to="/admin/review-engine/providers"
          >Provider 配置</RouterLink
        ><a-button :loading="loading" @click="load">刷新</a-button></a-space
      ></header
    >
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      show-icon
      closable
      @close="error = ''"
    />
    <a-alert
      v-if="success"
      type="success"
      :message="success"
      show-icon
      closable
      @close="success = ''"
    />
    <a-alert
      v-if="info?.day.warning_triggered"
      type="warning"
      message="今日 AI 使用已触发预算告警阈值"
      show-icon
    />
    <div v-if="info" class="budget-stats"
      ><a-card size="small"
        ><a-statistic
          title="今日已结算"
          :value="info.day.spent_micros / 1e6"
          :precision="6"
          :suffix="form.currency" /></a-card
      ><a-card size="small"
        ><a-statistic
          title="已预留 / 待核算"
          :value="info.day.reserved_micros / 1e6"
          :precision="6"
          :suffix="form.currency" /></a-card
      ><a-card size="small"
        ><a-statistic
          title="当前单日上限"
          :value="info.config.daily_limit_micros / 1e6"
          :precision="2"
          :suffix="form.currency" /></a-card
    ></div>
    <a-card size="small" title="预算配置" :loading="loading">
      <a-form layout="vertical" class="budget-form" @finish="prepareSave">
        <div class="budget-grid">
          <a-form-item label="结算币种"
            ><a-select v-model:value="form.currency"
              ><a-select-option value="CNY">CNY</a-select-option
              ><a-select-option value="USD">USD</a-select-option></a-select
            ></a-form-item
          >
          <a-form-item label="每日预算上限"
            ><a-input-number v-model:value="dailyLimit" :min="0" :precision="6"
          /></a-form-item>
          <a-form-item label="告警阈值（%）"
            ><a-input-number
              v-model:value="form.warning_percent"
              :min="1"
              :max="100"
              :precision="0"
          /></a-form-item>
          <a-form-item label="预算日时区"
            ><a-input v-model:value="form.timezone" placeholder="Asia/Shanghai"
          /></a-form-item>
          <a-form-item label="USD 换算 CNY（1 USD =）"
            ><a-input-number
              v-model:value="exchangeRate"
              :min="0.000001"
              :precision="6"
          /></a-form-item>
          <a-form-item label="预算强制阻断"
            ><a-switch
              v-model:checked="form.enforced"
              checked-children="开启"
              un-checked-children="关闭"
          /></a-form-item>
        </div>
        <p class="budget-hint"
          >强制阻断开启后，额度不足的新 AI 请求返回
          2010。历史会话、草稿查看和现有人工审批执行不受影响。已有用量后不能修改结算币种及预算日时区。</p
        >
        <a-button type="primary" html-type="submit" :loading="saving">{{
          form.enforced ? '评估影响并保存' : '保存预算'
        }}</a-button>
      </a-form>
    </a-card>
    <a-card size="small" title="近期调用与待核算记录" class="usage-card"
      ><p class="budget-hint"
        >上游用量不明时保留预留额度，不代表已实际收费。请核对供应商用量后进行对账。</p
      ><a-table
        :columns="usageColumns"
        :data-source="info?.usage || []"
        size="small"
        :pagination="{ pageSize: 10 }"
        :scroll="{ x: 650 }"
        :row-key="(record: UsageRow) => record.id || String(record.created_at)"
        ><template #bodyCell="{ column, record }"
          ><template v-if="column.key === 'cost'">{{
            record.status === 'pending' || record.status === 'reserved'
              ? '待核算'
              : money(record.cost_micros, record.currency)
          }}</template
          ><template v-else-if="column.key === 'reserved'">{{
            money(record.reserved_micros, record.currency)
          }}</template
          ><template v-else-if="column.key === 'status'"
            ><a-tag
              :color="record.status === 'pending' ? 'orange' : undefined"
              >{{ statusLabel(record.status) }}</a-tag
            ></template
          ><template v-else-if="column.key === 'actions'"
            ><a-button
              v-if="canReconcile(record)"
              size="small"
              @click="startReconcile(record)"
              >对账</a-button
            ></template
          ></template
        ></a-table
      ></a-card
    >
    <a-modal
      v-model:open="confirmOpen"
      title="确认预算影响"
      :confirm-loading="saving"
      ok-text="确认启用并保存"
      @ok="confirmSave"
      ><a-alert type="warning" :message="impact" show-icon /><p
        class="confirmation-note"
        >确认令牌仅适用于本次配置；修改配置或令牌过期后需要重新评估。</p
      ></a-modal
    >
    <a-modal
      v-model:open="reconcileOpen"
      title="待核算调用对账"
      :confirm-loading="reconciling"
      :ok-text="reconcileToken ? '确认结算' : '评估结算影响'"
      @ok="confirmReconcile"
      ><label class="reconcile-label"
        >实际费用（{{ form.currency }}）<a-input-number
          v-model:value="reconcileCost"
          :min="0"
          :precision="6"
          @change="invalidateReconcile" /></label
      ><label class="reconcile-label"
        >对账依据<a-textarea
          v-model:value="reconcileReason"
          :rows="3"
          :maxlength="300"
          show-count
          placeholder="填写供应商账单或用量凭证说明，不要粘贴 SQL、密钥或业务数据"
          @change="invalidateReconcile" /></label
      ><a-alert
        v-if="reconcileImpact"
        type="warning"
        :message="reconcileImpact"
        show-icon /><a-alert
        v-if="reconcileError"
        type="error"
        :message="reconcileError"
        show-icon
    /></a-modal>
  </section>
</template>
<script setup lang="ts">
  import { onMounted, ref } from 'vue';
  import { RouterLink } from 'vue-router';
  import {
    getBudget,
    assessBudget,
    saveBudget,
    reconcileBudget,
    type AssistantBudget,
    type BudgetInfo,
  } from '@/apis/assistant';
  type UsageRow = BudgetInfo['usage'][number];
  const info = ref<BudgetInfo>();
  const form = ref<AssistantBudget>({
    revision: 0,
    currency: 'CNY',
    daily_limit_micros: 100000000,
    warning_percent: 80,
    enforced: false,
    timezone: 'Asia/Shanghai',
    usd_to_cny_micros: 7000000,
  });
  const dailyLimit = ref(100),
    exchangeRate = ref(7),
    loading = ref(false),
    saving = ref(false),
    error = ref(''),
    success = ref('');
  const confirmOpen = ref(false),
    impact = ref(''),
    pending = ref<AssistantBudget>();
  const reconcileOpen = ref(false),
    reconciling = ref(false),
    reconcileId = ref(''),
    reconcileCost = ref<number>(),
    reconcileReason = ref(''),
    reconcileToken = ref(''),
    reconcileImpact = ref(''),
    reconcileError = ref('');
  const usageColumns = [
    { title: '时间', dataIndex: 'created_at' },
    { title: 'Provider', dataIndex: 'provider_id' },
    { title: '输入 Token', dataIndex: 'input_tokens' },
    { title: '输出 Token', dataIndex: 'output_tokens' },
    { title: '实际费用', key: 'cost' },
    { title: '预留额度', key: 'reserved' },
    { title: '状态', key: 'status' },
    { title: '操作', key: 'actions' },
  ];
  const message = (err: unknown) =>
    err instanceof Error ? err.message : '请求失败';
  const money = (value?: number, currency: string = form.value.currency) =>
    value == null ? '—' : `${(value / 1e6).toFixed(6)} ${currency}`;
  const statusLabel = (status: string) =>
    (
      ({
        pending: '待核算',
        reserved: '已预留',
        settled: '已结算',
        reconciled: '已对账',
        released: '已释放',
      }) as Record<string, string>
    )[status] || status;
  const canReconcile = (row: UsageRow) =>
    row.status === 'pending' ||
    (row.status === 'reserved' &&
      !!row.created_at &&
      Date.now() - Date.parse(row.created_at) >= 600000);
  async function load() {
    loading.value = true;
    error.value = '';
    try {
      info.value = await getBudget();
      form.value = { ...info.value.config };
      dailyLimit.value = form.value.daily_limit_micros / 1e6;
      exchangeRate.value = form.value.usd_to_cny_micros / 1e6;
    } catch (err) {
      error.value = message(err);
    } finally {
      loading.value = false;
    }
  }
  async function prepareSave() {
    if (saving.value) return;
    error.value = '';
    success.value = '';
    if (
      !Number.isFinite(dailyLimit.value) ||
      dailyLimit.value < 0 ||
      !Number.isFinite(exchangeRate.value) ||
      exchangeRate.value <= 0
    ) {
      error.value = '请填写有效的预算金额和汇率';
      return;
    }
    const config = {
      ...form.value,
      daily_limit_micros: Math.round(dailyLimit.value * 1e6),
      usd_to_cny_micros: Math.round(exchangeRate.value * 1e6),
    };
    saving.value = true;
    try {
      if (config.enforced) {
        const assessment = await assessBudget(config);
        pending.value = { ...config, impact_token: assessment.impact_token };
        impact.value =
          assessment.impact || '启用后额度不足将阻止新的 AI 调用，请确认影响。';
        confirmOpen.value = true;
      } else {
        await saveBudget(config);
        await load();
        success.value = '预算配置已保存';
      }
    } catch (err) {
      error.value = message(err);
    } finally {
      saving.value = false;
    }
  }
  async function confirmSave() {
    if (!pending.value || saving.value) return;
    saving.value = true;
    try {
      await saveBudget(pending.value);
      confirmOpen.value = false;
      await load();
      success.value = '预算强制阻断配置已保存';
    } catch (err) {
      error.value = message(err);
      confirmOpen.value = false;
    } finally {
      saving.value = false;
    }
  }
  function invalidateReconcile() {
    reconcileToken.value = '';
    reconcileImpact.value = '';
  }
  function startReconcile(row: UsageRow) {
    reconcileId.value = row.id || '';
    reconcileCost.value = undefined;
    reconcileReason.value = '';
    reconcileError.value = '';
    invalidateReconcile();
    reconcileOpen.value = true;
  }
  async function confirmReconcile() {
    if (reconciling.value) return;
    reconcileError.value = '';
    if (
      !reconcileId.value ||
      reconcileReason.value.trim().length < 3 ||
      reconcileReason.value.trim().length > 300 ||
      typeof reconcileCost.value !== 'number' ||
      !Number.isFinite(reconcileCost.value) ||
      reconcileCost.value < 0
    ) {
      reconcileError.value = '请填写实际费用及 3–300 字的对账依据';
      return;
    }
    reconciling.value = true;
    try {
      const result = await reconcileBudget({
        usage_id: reconcileId.value,
        cost_micros: Math.round(reconcileCost.value * 1e6),
        reason: reconcileReason.value.trim(),
        assess: !reconcileToken.value,
        impact_token: reconcileToken.value || undefined,
      });
      if (!reconcileToken.value) {
        reconcileToken.value = result.impact_token || '';
        reconcileImpact.value =
          result.impact || '确认后将以实际费用结算并释放对应预留额度。';
      } else {
        reconcileOpen.value = false;
        await load();
        success.value = '对账已完成';
      }
    } catch (err) {
      reconcileError.value = message(err);
    } finally {
      reconciling.value = false;
    }
  }
  onMounted(load);
</script>
<style scoped>
  h1 {
    margin: 0 0 5px;
    font-size: 20px;
  }
  .page-toolbar p,
  .budget-hint,
  .confirmation-note {
    margin: 0;
    font-size: 12px;
    color: var(--ui-text-muted);
    line-height: 1.7;
  }
  .budget-page > :deep(.ant-alert) {
    margin-bottom: 12px;
  }
  .budget-stats {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 12px;
    margin-bottom: 12px;
  }
  .budget-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 0 16px;
  }
  .budget-form :deep(.ant-input-number) {
    width: 100%;
  }
  .budget-form :deep(.ant-form-item) {
    margin-bottom: 12px;
  }
  .budget-form .budget-hint {
    margin-bottom: 12px;
  }
  .usage-card {
    margin-top: 12px;
  }
  .usage-card .budget-hint {
    margin-bottom: 10px;
  }
  .confirmation-note {
    margin-top: 12px;
  }
  .reconcile-label {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-bottom: 12px;
    color: var(--ui-text-muted);
    font-size: 12px;
  }
  @media (max-width: 767px) {
    .budget-grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .budget-stats {
      grid-template-columns: 1fr;
    }
  }
</style>
