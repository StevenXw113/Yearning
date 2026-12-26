<template>
  <div ref="root" class="manifest">
    <a-alert
      v-if="restrictPermissions"
      type="info"
      show-icon
      :message="t('manifestDefaultPermission')"
    />
    <div class="rule-filters"
      ><div class="filters">
        <a-input
          class="rule-search"
          v-model:value="keyword"
          allow-clear
          :aria-label="t('ruleSearchTips')"
          :placeholder="t('ruleSearchTips')"
          ><template #prefix><SearchOutlined /></template
        ></a-input>
        <label class="rule-label" for="filter-category">{{
          t('ruleAllCategories')
        }}</label>
        <a-select
          id="filter-category"
          v-model:value="category"
          class="category-filter"
          data-testid="manifest-category"
          :options="categories"
          :aria-label="t('ruleAllCategories')"
        />
        <label class="rule-label" v-if="modes.length > 1" for="filter-mode">{{
          t('manifestMode')
        }}</label>
        <a-select
          id="filter-mode"
          v-if="modes.length > 1"
          data-testid="manifest-mode"
          v-model:value="mode"
          :options="modes"
          :aria-label="t('manifestMode')"
        />
        <label class="rule-label" v-if="editable" for="filter-state">{{
          t('ruleAllStates')
        }}</label>
        <a-select
          id="filter-state"
          v-if="editable"
          v-model:value="status"
          data-testid="manifest-status"
          :options="statuses"
          :aria-label="t('ruleAllStates')"
        />
        <a-checkbox v-model:checked="onlyRecommended">{{
          t('manifestRecommended')
        }}</a-checkbox>
      </div>
      <div class="results">
        <span role="status"
          >{{ t('ruleMatches', { count: matchedCount, total: catalog.length })
          }}<template v-if="editable">
            · {{ t('ruleEnabledCount', { count: enabledCount }) }}</template
          ></span
        >
        <a-button
          v-if="filtered"
          type="link"
          size="small"
          data-testid="clear-filters"
          @click="clearFilters"
          >{{ t('ruleClearFilters') }}</a-button
        >
      </div>
    </div>
    <a-empty v-if="!groups.length" :description="t('ruleNoMatches')" />
    <section v-for="group in groups" :key="group.key">
      <button
        type="button"
        class="group-header"
        :data-group="group.key"
        :aria-expanded="!collapsed.has(group.key)"
        @click="toggleGroup(group.key)"
      >
        <span class="group-title"
          ><RightOutlined :rotate="collapsed.has(group.key) ? 0 : 90" />
          {{ group.label }} <span>{{ group.items.length }}</span></span
        >
        <span v-if="!collapsed.has(group.key)" class="column-title">{{
          t('ruleDescription')
        }}</span>
      </button>
      <template v-if="!collapsed.has(group.key)">
        <article
          v-for="{ meta, name, desc, rule, levels, param } in group.items"
          :key="meta.id"
          :data-rule-id="meta.id"
          tabindex="-1"
          :class="{ changed: changed?.has(meta.id) }"
        >
          <div class="identity">
            <strong>{{ name }}</strong>
            <span v-if="meta.production_recommended" class="recommend">{{
              t('manifestRecommended')
            }}</span>
            <span v-if="meta.safety_baseline">{{ t('manifestBaseline') }}</span>
            <span v-if="changed?.has(meta.id)" class="modified">{{
              t('ruleChanged')
            }}</span>
          </div>
          <div class="info">
            <a-tooltip
              v-if="desc"
              :title="desc"
              :trigger="['hover', 'focus']"
              placement="topLeft"
            >
              <span class="description" tabindex="0">{{ desc }}</span>
            </a-tooltip>
            <div v-if="meta.requires?.length">
              {{ t('manifestRequires') }}
              <button
                v-for="id in meta.requires"
                :key="id"
                class="inline-action dependency"
                type="button"
                @click="locate(id)"
              >
                <ExclamationCircleOutlined
                  v-if="editable && !selected.get(id)?.enabled"
                />
                {{ id }}
              </button>
            </div>
          </div>
          <div class="controls">
            <div class="switch-row">
              <div class="effect">
                <a-switch
                  v-if="editable"
                  :aria-label="name"
                  :checked="rule.enabled"
                  :disabled="
                    restrictPermissions && meta.effect === 'permission'
                  "
                  @update:checked="
                    (enabled: boolean) => change(rule, { enabled })
                  "
                />
                <span>{{
                  meta.effect
                    ? localized(`manifestEffect.${meta.effect}`, meta.effect)
                    : t('customRuleEnabled')
                }}</span>
              </div>
              <label
                v-if="editable && levels.length > 1"
                class="rule-label"
                :for="`level-${meta.id}`"
                >{{ name }} {{ t('ruleLevelTitle') }}</label
              >
              <a-select
                :id="`level-${meta.id}`"
                v-if="editable && levels.length > 1"
                :aria-label="`${name} ${t('ruleLevelTitle')}`"
                :value="rule.level"
                :options="levels"
                @update:value="(level: RuleSetLevel) => change(rule, { level })"
              />
              <span v-else class="fixed-level">{{
                levels.map((item) => item.label).join(' / ')
              }}</span>
            </div>
            <div v-if="meta.param_key" class="parameter">
              <label :for="`param-${meta.id}`">
                {{ meta.param_key }}
                <span v-if="meta.min != null || meta.max != null">
                  ({{ meta.min ?? 0 }}–{{ meta.max ?? '∞' }})</span
                >
                {{
                  meta.unit
                    ? localized(`manifestUnit.${meta.unit}`, meta.unit)
                    : ''
                }}
              </label>
              <template v-if="editable">
                <a-input-number
                  v-if="meta.param_type === 'int'"
                  :id="`param-${meta.id}`"
                  :value="param as number"
                  :min="meta.min ?? 0"
                  :max="meta.max"
                  :step="1"
                  @update:value="
                    (v: number | null) => setParam(rule, meta.param_key!, v)
                  "
                />
                <a-input
                  v-else
                  :id="`param-${meta.id}`"
                  :value="param as string"
                  @update:value="
                    (v: string) => setParam(rule, meta.param_key!, v)
                  "
                />
              </template>
            </div>
          </div>
        </article>
      </template>
    </section>
  </div>
</template>

<script setup lang="ts">
  import { computed, nextTick, ref, watch } from 'vue';
  import {
    RightOutlined,
    ExclamationCircleOutlined,
    SearchOutlined,
  } from '@ant-design/icons-vue';
  import { useI18n } from 'vue-i18n';
  import type { RuleManifest, RuleSetLevel, RuleSetRule } from '@/apis/rules';
  import { initialRule, levelsFor, sameRule } from './manifest';

  const props = defineProps<{
    manifest: RuleManifest;
    systemDefault?: boolean;
    modelValue?: RuleSetRule[];
    changed?: Set<string>;
  }>();
  const emit = defineEmits<{ 'update:modelValue': [rules: RuleSetRule[]] }>();
  const { t, te } = useI18n();
  const keyword = ref('');
  const category = ref('all');
  const status = ref('all');
  const statuses = computed(() => [
    { value: 'all', label: t('ruleAllStates') },
    { value: 'enabled', label: t('ruleOn') },
    { value: 'disabled', label: t('ruleOff') },
    ...(props.changed ? [{ value: 'changed', label: t('ruleChanged') }] : []),
  ]);
  const onlyRecommended = ref(false);
  const editable = computed(() => props.modelValue !== undefined);
  const selected = computed(
    () => new Map(props.modelValue?.map((rule) => [rule.id, rule])),
  );
  const root = ref<HTMLElement>();
  function clearFilters() {
    keyword.value = '';
    mode.value = category.value = status.value = 'all';
    onlyRecommended.value = false;
  }
  async function locate(id: string) {
    const meta = props.manifest.rules.find((item) => item.id === id);
    if (!meta) return;
    if (
      !groups.value.some((group) =>
        group.items.some((item) => item.meta.id === id),
      )
    )
      clearFilters();
    await nextTick();
    collapsed.value.delete(meta.category);
    await nextTick();
    const target = Array.from(
      root.value?.querySelectorAll('article') ?? [],
    ).find((el) => el.dataset.ruleId === id);
    target?.focus({ preventScroll: true });
    target?.scrollIntoView?.({ block: 'center' });
  }
  defineExpose({ locate });

  const localized = (key: string, fallback: string) =>
    te(key) ? t(key) : fallback;
  const restrictPermissions = computed(
    () =>
      props.systemDefault &&
      props.manifest.rules.some((meta) => meta.effect === 'permission'),
  );
  const mode = ref('all');
  const modes = computed(() => [
    { label: t('manifestMode'), value: 'all' },
    ...Array.from(
      new Set(props.manifest.rules.flatMap((meta) => meta.modes ?? [])),
      (value) => ({ value, label: localized('manifestModes.' + value, value) }),
    ),
  ]);
  const categories = computed(() => {
    const counts = new Map<string, number>();
    for (const meta of props.manifest.rules) counts.set(meta.category, 0);
    for (const { meta } of candidates.value)
      counts.set(meta.category, counts.get(meta.category)! + 1);
    return [
      {
        value: 'all',
        label: t('ruleAllCategories'),
      },
      ...Array.from(counts, ([value, count]) => ({
        value,
        label: categoryName(value) + ' (' + count + ')',
      })),
    ];
  });
  const categoryName = (key: string) =>
    localized('manifestCategory.' + key, key);
  // 大目录初次仅挂载第一组。检索覆盖所有组；折叠仅影响渲染，不参与校验或保存。
  const collapsed = ref(new Set<string>());
  const filtered = computed(
    () =>
      Boolean(keyword.value.trim()) ||
      category.value !== 'all' ||
      mode.value !== 'all' ||
      status.value !== 'all' ||
      onlyRecommended.value,
  );
  function resetGroups() {
    // 滚动中调整吸顶筛选时，从首条匹配项重新开始阅读。
    if (root.value && root.value.getBoundingClientRect().top < 56) {
      root.value.scrollIntoView?.({ block: 'start' });
    }
    collapsed.value = new Set<string>();
    if (props.manifest.rules.length > 60 && !filtered.value) {
      for (const key of categories.value.slice(2))
        collapsed.value.add(key.value);
    }
  }

  function toggleGroup(key: string) {
    if (!collapsed.value.delete(key)) collapsed.value.add(key);
  }

  // 只在清单或语言变化时重建翻译与搜索索引；编辑参数不重新翻译整份清单。
  const catalog = computed(() => {
    const labels = {
      error: t('ruleLevelError'),
      warn: t('ruleLevelWarn'),
      observe: t('ruleLevelObserve'),
    };
    return props.manifest.rules.map((meta) => {
      const name = localized(meta.id + '.name', meta.name);
      const desc = localized(meta.id + '.desc', meta.desc);
      const text = [
        meta.id,
        name,
        desc,
        meta.param_key,
        meta.name,
        meta.desc,
        categoryName(meta.category),
      ]
        .join(' ')
        .toLowerCase();
      const levels = levelsFor(meta).map((value) => ({
        value,
        label: labels[value],
      }));
      const initial = initialRule(meta);
      return { meta, name, desc, text, levels, initial };
    });
  });
  const candidates = computed(() => {
    const query = keyword.value.trim().toLowerCase();
    return catalog.value
      .filter(
        ({ meta, text }) =>
          (mode.value === 'all' || meta.modes?.includes(mode.value)) &&
          (!onlyRecommended.value || meta.production_recommended) &&
          (status.value === 'all' ||
            (status.value === 'changed'
              ? props.changed?.has(meta.id)
              : Boolean(
                  selected.value.get(meta.id)?.enabled ?? meta.inverted,
                ) ===
                (status.value === 'enabled'))) &&
          (!query || text.includes(query)),
      )
      .map((item) => {
        const rule = selected.value.get(item.meta.id) ?? item.initial;
        const param = item.meta.param_key && rule.params?.[item.meta.param_key];
        return { ...item, rule, param };
      });
  });
  watch([keyword, category, mode, status, onlyRecommended], resetGroups, {
    immediate: true,
  });
  const groups = computed(() => {
    const matches = candidates.value.filter(
      ({ meta }) =>
        category.value === 'all' || meta.category === category.value,
    );
    const byCategory = new Map<string, typeof matches>();
    for (const item of matches) {
      const key = item.meta.category;
      if (!byCategory.has(key)) byCategory.set(key, []);
      byCategory.get(key)!.push(item);
    }
    return Array.from(byCategory, ([key, items]) => ({
      key,
      label: categoryName(key),
      items,
    }));
  });

  const matchedCount = computed(() =>
    groups.value.reduce((n, g) => n + g.items.length, 0),
  );
  const enabledCount = computed(() =>
    groups.value.reduce(
      (n, g) => n + g.items.filter((item) => item.rule.enabled).length,
      0,
    ),
  );
  // Only touched rules enter the Definition. Filtering and disabling never drop edits.
  const stored = new Set(props.modelValue?.map((item) => item.id));
  function change(rule: RuleSetRule, patch: Partial<RuleSetRule>) {
    if (!props.modelValue) return;
    if (
      restrictPermissions.value &&
      patch.enabled &&
      props.manifest.rules.some(
        (meta) => meta.id === rule.id && meta.effect === 'permission',
      )
    )
      return;
    const next = { ...rule, ...patch };
    const rules = [...props.modelValue];
    const index = rules.findIndex((item) => item.id === rule.id);
    // 恢复到目录初始值时还原缺省状态，不把未配置项写入定义。
    if (
      !stored.has(rule.id) &&
      sameRule(
        next,
        catalog.value.find((item) => item.meta.id === rule.id)!.initial,
      )
    ) {
      if (index < 0) return;
      rules.splice(index, 1);
    } else if (index < 0) rules.push(next);
    else rules[index] = next;
    emit('update:modelValue', rules);
  }
  function setParam(
    rule: RuleSetRule,
    key: string,
    value: string | number | null,
  ) {
    change(rule, {
      params: value == null || value === '' ? undefined : { [key]: value },
    });
  }
</script>

<style scoped>
  .rule-label {
    position: absolute;
    clip-path: inset(50%);
    width: 1px;
    height: 1px;
    overflow: hidden;
    white-space: nowrap;
  }
  .manifest {
    scroll-margin-top: var(--rules-top, 0px);
    container-type: inline-size;
    min-width: 0;
  }
  .filters,
  .results,
  .identity,
  .switch-row,
  .group-title {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .rule-filters {
    background: var(--ui-surface);
    z-index: 4;
  }
  .filters {
    padding-top: 10px;
  }
  @media (max-width: 991px) {
    .rule-label {
      position: absolute;
      clip-path: inset(50%);
      width: 1px;
      height: 1px;
      overflow: hidden;
      white-space: nowrap;
    }
    .manifest {
      --rules-top: 56px;
    }
  }
  @media (min-height: 650px) {
    @container (min-width: 821px) {
      .rule-filters {
        position: sticky;
        top: var(--rules-top, 0px);
      }
    }
  }
  .filters .rule-search {
    flex: 1 1 230px;
    min-width: 0;
  }
  .rule-search :deep(.ant-input-prefix) {
    color: var(--ui-text-muted);
    margin-right: 8px;
  }
  .filters :deep(.ant-select) {
    width: 144px;
    min-width: 0;
  }
  @container (min-width:681px) {
    .filters .category-filter {
      width: 180px;
    }
  }
  .results {
    min-height: 42px;
    color: var(--ui-text-muted);
    font-variant-numeric: tabular-nums;
    font-size: 13px;
  }
  .group-header,
  article {
    display: grid;
    grid-template-columns: clamp(180px, 23%, 300px) minmax(0, 1fr) auto;
    align-items: center;
    gap: 16px;
  }
  .group-header {
    text-align: left;
    width: 100%;
    padding: 10px 12px;
    background: var(--ui-surface-2);
    border: 0;
    border-radius: 6px;
    color: var(--ui-text);
    font: inherit;
    font-weight: 600;
  }
  .group-title span:last-child,
  .column-title {
    color: var(--ui-text-muted);
    font-weight: 400;
  }
  .group-header:hover,
  article:hover {
    background: var(--ui-row-hover);
  }
  article {
    content-visibility: auto;
    contain-intrinsic-size: auto 53px;
    padding: 8px 12px;
    overflow-wrap: anywhere;
    scroll-margin-block: 175px 110px;
  }
  article + article {
    border-top: 1px solid var(--ui-border);
  }
  article.changed {
    background: var(--ui-accent-soft);
  }
  article:focus {
    outline: 2px solid var(--ui-focus);
    outline-offset: -2px;
  }
  .info,
  .controls {
    min-width: 0;
  }
  .identity {
    min-height: 36px;
    gap: 4px 8px;
    font-size: 12px;
    color: var(--ui-text-muted);
  }
  .identity strong {
    font-size: 15px;
    font-weight: 600;
    color: var(--ui-text);
  }
  .modified,
  .inline-action {
    color: var(--ui-focus);
  }
  .recommend {
    color: var(--ui-chart-secondary);
  }
  .description {
    display: block;
    color: var(--ui-text-muted);
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .inline-action {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    min-height: 26px;
    padding: 0;
    border: 0;
    background: none;
    font: inherit;
    overflow-wrap: anywhere;
  }
  .inline-action:hover {
    text-decoration: underline;
  }
  .dependency {
    margin-right: 8px;
    max-width: 100%;
  }
  .controls {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 6px;
    max-width: 480px;
  }
  .switch-row {
    min-height: 36px;
    gap: 16px;
    justify-content: flex-end;
  }
  .effect {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 108px;
  }
  .switch-row :deep(.ant-select),
  .fixed-level {
    width: 130px;
  }
  .fixed-level {
    text-align: center;
  }
  .parameter {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 12px;
    color: var(--ui-text-muted);
    font-size: 13px;
  }
  .parameter :deep(.ant-input-number) {
    width: 130px;
  }
  @container (max-width: 820px) {
    .column-title {
      display: none;
    }
    .group-header,
    article {
      grid-template-columns: minmax(0, 1fr);
      gap: 6px;
    }
    .info:empty {
      display: none;
    }
    .description {
      white-space: normal;
    }
    .identity {
      min-height: 0;
    }
    .controls {
      max-width: none;
    }
    .switch-row,
    .parameter {
      justify-content: flex-start;
      gap: 10px;
    }
    .effect {
      min-width: 0;
    }
    .filters .rule-search {
      flex-basis: 100%;
    }
    .filters :deep(.ant-select) {
      flex: auto;
    }
  }
  @container (max-width: 680px) {
    article {
      padding: 12px 6px;
    }
    .inline-action {
      min-height: 34px;
    }
    .filters :deep(.ant-select) {
      width: calc(50% - 4px);
      flex: none;
    }
    .switch-row :deep(.ant-select),
    .fixed-level {
      width: 115px;
    }
  }
</style>
