<template>
  <a-modal
    v-model:open="is_open"
    :title="$t('db.edit.title')"
    :width="680"
    centered
    wrap-class-name="source-editor-modal"
    :ok-text="$t('common.save')"
    :ok-button-props="{ disabled: formBlocked }"
    :confirm-loading="saving"
    :closable="!saving"
    :mask-closable="!saving"
    :keyboard="!saving"
    @ok="editDB"
  >
    <p class="source-editor-intro">{{ copy.intro }}</p>
    <div class="source-editor-scroll">
      <a-alert
        v-if="catalogFailed"
        type="error"
        :message="connection.catalogError"
      >
        <template #action>
          <a-button size="small" @click="retryCatalog">{{
            connection.retry
          }}</a-button>
        </template>
      </a-alert>
      <a-alert
        v-if="needsConfiguration"
        type="warning"
        :message="connection.reconfigure"
      />
      <a-alert v-if="connectionError" type="error" :message="connectionError" />
      <a-form
        :model="dbForm"
        layout="vertical"
        size="small"
        :colon="false"
        class="source-editor-form"
      >
        <div class="source-editor-grid">
          <a-form-item :label="$t('common.table.name')" name="source" required>
            <a-input v-model:value="dbForm.source" :maxlength="50" />
          </a-form-item>
          <a-form-item :label="$t('common.table.db_type')" name="db_type">
            <a-input
              :value="dbTypeLabel(dbForm.db_type)"
              readonly
              class="source-editor-readonly"
            />
          </a-form-item>
          <a-form-item :label="$t('common.table.env')" name="idc">
            <a-select v-model:value="dbForm.idc">
              <a-select-option v-for="i in idc" :key="i" :value="i">{{
                i
              }}</a-select-option>
            </a-select>
          </a-form-item>
          <a-form-item
            v-if="!connection.isHBase"
            :label="$t('db.environment.tag')"
          >
            <a-auto-complete
              v-model:value="dbForm.environment_tag"
              :options="productionTagOptions"
              :placeholder="$t('db.environment.tag.tips')"
            />
          </a-form-item>
          <a-form-item
            v-if="connection.isRedis"
            :label="connection.modeLabel"
            name="redisMode"
            class="source-editor-wide"
          >
            <a-select
              v-model:value="dbForm.redisMode"
              :options="connection.modes"
            />
            <div class="source-editor-help">{{ $t('db.redis.mode.tips') }}</div>
          </a-form-item>
          <a-form-item
            :label="$t('db.addr')"
            name="ip"
            :extra="connection.hint"
            required
          >
            <a-input
              v-model:value="dbForm.ip"
              :placeholder="connection.placeholder"
            />
          </a-form-item>
          <a-form-item
            :label="$t('db.port')"
            name="port"
            :required="!connection.usesURI"
          >
            <a-input-number
              v-model:value="dbForm.port"
              :disabled="connection.usesURI"
              :min="0"
              :max="65535"
              :precision="0"
            />
          </a-form-item>
          <template v-if="connection.isHBase">
            <a-form-item :label="$t('common.table.type')" name="hbaseAccess">
              <a-select v-model:value="dbForm.hbaseAccess" disabled>
                <a-select-option value="">Get / Scan</a-select-option>
                <a-select-option value="dml"
                  >DML · put / delete_version</a-select-option
                >
                <a-select-option value="ddl"
                  >DDL · create_table / add_family</a-select-option
                >
                <a-select-option value="admin"
                  >Admin · DDL / ACL / Namespace / Cluster</a-select-option
                ></a-select
              ></a-form-item
            >
            <a-form-item label="Gateway" name="hbaseSecurity" required>
              <a-select v-model:value="dbForm.hbaseSecurity" disabled>
                <a-select-option
                  value="test"
                  :disabled="dbForm.hbaseAccess === 'admin'"
                  >Test · Thrift2</a-select-option
                >
                <a-select-option value="mtls">Test · mTLS</a-select-option>
                <a-select-option value="production"
                  >Production · mTLS + Kerberos</a-select-option
                >
              </a-select></a-form-item
            >
            <a-form-item
              v-if="dbForm.hbaseSecurity && dbForm.hbaseSecurity !== 'test'"
              label="Cluster ID"
              name="hbaseCluster"
              required
              ><a-input v-model:value="dbForm.hbaseCluster"
            /></a-form-item>
            <a-form-item label="Namespace" name="hbaseNamespace" required
              ><a-input
                v-model:value="dbForm.hbaseNamespace"
                placeholder="demo"
            /></a-form-item>
            <a-form-item
              v-if="dbForm.hbaseAccess !== 'admin'"
              :label="connection.probeLabel"
              name="hbaseProbeTable"
              required
              ><a-input
                v-model:value="dbForm.hbaseProbeTable"
                placeholder="events"
            /></a-form-item>
          </template>
          <template v-if="connection.isPostgres">
            <a-form-item
              :label="connection.databaseLabel"
              name="pgDatabase"
              :extra="connection.databaseHint"
              required
            >
              <a-input
                v-model:value="dbForm.pgDatabase"
                placeholder="postgres"
              />
            </a-form-item>
            <a-form-item :label="connection.sslModeLabel" name="pgSSLMode">
              <a-select
                v-model:value="dbForm.pgSSLMode"
                :options="connection.sslModes"
              />
            </a-form-item>
          </template>
        </div>

        <h3 class="source-editor-section">{{ copy.credentials }}</h3>
        <div class="source-editor-grid">
          <a-form-item
            v-if="!connection.isHBase"
            :label="$t('user.username')"
            name="username"
          >
            <a-input v-model:value="dbForm.username" autocomplete="off" />
          </a-form-item>
          <a-form-item
            v-if="!connection.isHBase"
            :label="$t('common.password')"
            name="password"
          >
            <a-input-password
              v-model:value="dbForm.password"
              :placeholder="copy.passwordHint"
              autocomplete="new-password"
            />
          </a-form-item>
          <a-form-item
            v-if="connection.isMongo"
            :label="$t('db.authDatabase')"
            name="auth_database"
            class="source-editor-wide"
          >
            <a-input
              v-model:value="dbForm.auth_database"
              :placeholder="$t('db.authDatabaseTips')"
            />
          </a-form-item>
        </div>

        <h3 class="source-editor-section">{{ copy.access }}</h3>
        <div class="source-editor-grid">
          <a-form-item
            :label="$t('common.table.type')"
            name="is_query"
            class="source-editor-wide"
          >
            <a-radio-group
              :disabled="connection.isHBase"
              v-model:value="dbForm.is_query"
              name="radioGroup"
            >
              <a-radio :value="2">{{ $t('db.rw') }}</a-radio>
              <a-radio :value="0">{{ $t('db.w') }}</a-radio>
              <a-radio :value="1">{{ $t('db.r') }}</a-radio>
            </a-radio-group>
          </a-form-item>
          <a-form-item
            v-if="!optionalFlow && (!connection.isHBase || dbForm.hbaseAccess)"
            :label="$t('menu.manage.flow')"
          >
            <a-select v-model:value="dbForm.flow_id" @change="mergeFlow">
              <a-select-option v-for="i in flow" :key="i.id" :value="i.id">{{
                i.source
              }}</a-select-option>
            </a-select>
          </a-form-item>
          <a-form-item :label="$t('db.principal')" name="principal">
            <a-select
              v-model:value="dbForm.principal"
              show-search
              :options="
                principalList.map((item) => ({
                  label: item.username,
                  value: item.username,
                }))
              "
            />
          </a-form-item>
        </div>
        <a-collapse
          v-if="!optionalFlow && steps.length"
          ghost
          size="small"
          class="source-editor-flow"
        >
          <a-collapse-panel key="flow" :header="copy.flowPreview">
            <a-steps direction="vertical" size="small" :current="0">
              <a-step v-for="i in steps" :key="i.desc" :title="i.desc">
                <template #description>
                  <a-tag v-for="k in i.auditor" :key="k">{{ k }}</a-tag>
                </template>
              </a-step>
            </a-steps>
          </a-collapse-panel>
        </a-collapse>

        <a-collapse
          v-model:active-key="advancedPanels"
          ghost
          class="source-editor-advanced"
        >
          <a-collapse-panel key="advanced" :header="copy.advanced">
            <div class="source-editor-grid">
              <a-form-item
                :label="$t('common.rules')"
                class="source-editor-wide"
              >
                <a-select v-model:value="dbForm.rule_id">
                  <a-select-option
                    :key="-1"
                    :value="0"
                    :disabled="requiresCustomPolicy(dbForm)"
                    >{{
                      $t(
                        requiresCustomPolicy(dbForm)
                          ? 'selectCustomPolicy'
                          : 'ruleTypeDefault',
                      )
                    }}</a-select-option
                  >
                  <a-select-option
                    v-for="i in compatibleRules"
                    :key="i.id"
                    :value="i.id"
                    >{{ i.desc }}</a-select-option
                  >
                </a-select>
              </a-form-item>
              <a-form-item
                :label="$t('db.excluded.schema')"
                class="source-editor-wide"
              >
                <a-select
                  v-model:value="excludeDB"
                  mode="multiple"
                  show-search
                  :max-tag-count="3"
                >
                  <a-select-option
                    v-for="i in schemaList"
                    :key="i"
                    :value="i"
                    >{{ i }}</a-select-option
                  >
                </a-select>
              </a-form-item>
              <a-form-item
                :label="$t('db.excluded.field')"
                class="source-editor-wide"
              >
                <a-select
                  v-model:value="insulateWord"
                  mode="tags"
                  :max-tag-count="3"
                />
              </a-form-item>
              <a-form-item
                v-if="!connection.isHBase"
                :label="$t('db.is.production')"
              >
                <a-switch v-model:checked="dbForm.is_production" />
              </a-form-item>
              <a-form-item
                v-if="connection.isRedis"
                :label="$t('db.allow.diag')"
                :extra="$t('db.allow.diag.tips')"
              >
                <a-switch v-model:checked="dbForm.allow_diag_commands" />
              </a-form-item>
              <a-form-item
                v-if="!connection.isHBase"
                :label="$t('db.kind')"
                class="source-editor-wide"
              >
                <a-switch
                  v-model:checked="checked"
                  :checked-children="$t('db.ssl')"
                  :un-checked-children="$t('user.password')"
                />
              </a-form-item>
              <template v-if="checked && !connection.isHBase">
                <a-form-item
                  :label="$t('db.ssl.ca')"
                  class="source-editor-wide"
                >
                  <a-textarea
                    v-model:value="dbForm.ca_file"
                    :rows="3"
                    spellcheck="false"
                  />
                </a-form-item>
                <a-form-item
                  :label="$t('db.ssl.certificate')"
                  class="source-editor-wide"
                >
                  <a-textarea
                    v-model:value="dbForm.cert"
                    :rows="3"
                    spellcheck="false"
                  />
                </a-form-item>
                <a-form-item
                  :label="$t('db.ssl.key')"
                  class="source-editor-wide"
                >
                  <a-textarea
                    v-model:value="dbForm.key_file"
                    :rows="3"
                    spellcheck="false"
                  />
                </a-form-item>
              </template>
            </div>
          </a-collapse-panel>
        </a-collapse>
      </a-form>
    </div>
    <template #footer>
      <div class="source-editor-footer">
        <a-button
          :loading="loading"
          :disabled="formBlocked || saving"
          @click="checkConn"
          >{{ $t('db.test') }}</a-button
        >
        <a-space :size="8">
          <a-button :disabled="saving" @click="is_open = false">{{
            $t('common.cancel')
          }}</a-button>
          <a-button
            type="primary"
            :loading="saving"
            :disabled="formBlocked || loading"
            @click="editDB"
            >{{ $t('common.save') }}</a-button
          >
        </a-space>
      </div>
    </template>
  </a-modal>
</template>

<script lang="ts" setup>
  import {
    availableFlows,
    getFlowProfile,
    isProductionFlow,
    Steps,
  } from '@/apis/flow';
  import CommonMixins from '@/mixins/common';
  import { ref, computed, onMounted } from 'vue';
  import { useI18n } from 'vue-i18n';
  import {
    connectionFields,
    sourceForm,
    sourcePayload,
    connectionProblem,
    requiresCustomPolicy,
    type SourceForm,
    useEngineCatalog,
  } from './connection';
  import { useCommonStore } from '@/store';
  import {
    createSource,
    dbCatalogEmpty,
    dbTypeDescriptor,
    dbTypeKind,
    dbTypeLabel,
    Source,
  } from '@/apis/db';
  import { querySchemaList } from '@/apis/source';
  import { RuleSet, canBindRuleSet } from '@/apis/rules';
  import { getAccess } from '@/apis/access';

  const props = defineProps<{
    rules: RuleSet[];
  }>();

  // 编辑保存成功后通知父组件(刷新列表),替代原全局 EventBus('postOk')
  const emit = defineEmits<{ edited: [] }>();

  const { is_open, turnState } = CommonMixins();

  const { locale } = useI18n();
  const { catalogLoading, catalogFailed, reloadCatalog, waitForCatalog } =
    useEngineCatalog();
  const needsConfiguration = ref(false);
  const connectionError = ref('');

  const checked = ref(false);
  const saving = ref(false);
  const advancedPanels = ref<string[]>([]);
  const copy = computed(() =>
    locale.value === 'en_US'
      ? {
          intro:
            'Configure the connection and access settings. Credentials are never shown after saving; leave the password blank to keep it.',
          credentials: 'Connection credentials',
          passwordHint: 'Leave blank to keep the saved password',
          access: 'Access and approval',
          flowPreview: 'View approval workflow',
          advanced: 'Advanced settings · certificates, rules and exclusions',
        }
      : {
          intro:
            '配置数据库连接与访问方式。凭据保存后不回显；密码留空沿用已有配置。',
          credentials: '连接凭据',
          passwordHint: '留空沿用已保存的密码',
          access: '访问与审批',
          flowPreview: '查看审批流程',
          advanced: '高级设置 · 证书、规则与访问限制',
        },
  );

  const commonStore = useCommonStore();

  const loading = ref(false);

  const idc = computed(() => {
    return commonStore.idc;
  });

  const productionSource = computed(() =>
    isProductionFlow(
      dbForm.value,
      productionTags.value,
      connection.value.isHBase && dbForm.value.hbaseSecurity === 'production',
    ),
  );
  const flow = computed(() =>
    availableFlows(commonStore.flow, productionSource.value),
  );

  const steps = ref([] as Steps[]);

  const principalList = computed(() => commonStore.principal);

  const productionTags = ref<string[]>([]);

  const productionTagOptions = computed(() =>
    productionTags.value.map((tag) => ({ value: tag })),
  );

  const compatibleRules = computed(() =>
    (props.rules || []).filter((item) =>
      canBindRuleSet(item, dbForm.value.db_type),
    ),
  );

  onMounted(async () => {
    const { data } = await getAccess();
    productionTags.value = Array.isArray(
      data.payload.other?.production_audit_tags,
    )
      ? data.payload.other.production_audit_tags
      : ['production', 'pre-production'];
  });

  let dbForm = ref({
    idc: '',
    source: '',
    ip: '',
    port: 0,
    password: '',
    username: '',
    is_query: 2,
    flow_id: 0,
    source_id: '',
    exclude_db_list: '',
    insulate_word_list: '',
    rule_id: 0,
    redisMode: 'standalone',
    pgDatabase: '',
    pgSSLMode: 'disable',
    environment_tag: '',
    allow_diag_commands: false,
    is_production: false,
    db_type: -1,
  } as SourceForm);

  // 当前数据源的引擎描述符：目录缺项时为 undefined（未知引擎，不对任何引擎写死特例）。
  const engine = computed(() => dbTypeDescriptor(dbForm.value.db_type));

  // 目录没加载、加载失败、目录为空，或数据源的引擎不在目录里：都不能保存/测试。
  const formBlocked = computed(
    () =>
      catalogLoading.value ||
      catalogFailed.value ||
      dbCatalogEmpty.value ||
      !engine.value,
  );

  const connection = computed(() =>
    connectionFields(
      dbTypeKind(dbForm.value.db_type),
      locale.value,
      dbForm.value.ip,
    ),
  );

  const schemaList = ref<string[]>([]);

  const excludeDB = ref<string[]>([]);

  const insulateWord = ref<string[]>([]);

  const optionalFlow = computed(
    () =>
      dbForm.value.is_query === 1 ||
      (dbForm.value.environment_tag?.trim().toLowerCase() === 'test' &&
        !isProductionFlow(
          dbForm.value,
          productionTags.value,
          connection.value.isHBase &&
            dbForm.value.hbaseSecurity === 'production',
        )),
  );
  const mergeFlow = async (vl: number) => {
    if (!vl) {
      steps.value = [];
      return;
    }
    const { data } = await getFlowProfile(vl);
    steps.value = data.payload.steps;
  };

  const editDB = async () => {
    if (formBlocked.value || saving.value || loading.value) return;
    connectionError.value = connectionProblem(
      dbForm.value,
      dbTypeKind(dbForm.value.db_type),
      locale.value,
      compatibleRules.value,
    );
    if (connectionError.value) return;
    dbForm.value.exclude_db_list = excludeDB.value.join(',');
    dbForm.value.insulate_word_list = insulateWord.value.join(',');
    saving.value = true;
    try {
      const { data } = await createSource({
        db: sourcePayload(dbForm.value, dbTypeKind(dbForm.value.db_type)),
        tp: 'edit',
      });
      if (data.code !== 1200) {
        connectionError.value = data.text;
        return;
      }
      is_open.value = false;
      emit('edited');
    } finally {
      saving.value = false;
    }
  };

  const fetchSchema = async () => {
    const { data } = await querySchemaList(dbForm.value.source_id);
    schemaList.value = data.payload;
  };

  let pendingSource: Source | undefined;
  const retryCatalog = async () => {
    await reloadCatalog();
    if (!catalogFailed.value && pendingSource) {
      const kind = dbTypeKind(pendingSource.db_type);
      dbForm.value = sourceForm(pendingSource, kind);
      needsConfiguration.value =
        (kind === 'hbase' ||
          kind === 'mongodb' ||
          kind === 'redis' ||
          kind === 'postgres') &&
        (!pendingSource.connection || pendingSource.connection.kind !== kind);
      // 目录里仍没有这个引擎：按未知引擎提示，保存按钮保持禁用。
      connectionError.value = kind
        ? ''
        : connectionProblem(dbForm.value, kind, locale.value);
    }
  };

  const fillInfo = async (vl: Source) => {
    pendingSource = vl;
    advancedPanels.value = [];
    checked.value = false;
    await waitForCatalog();
    const kind = dbTypeKind(vl.db_type);
    dbForm.value = sourceForm(vl, kind);
    needsConfiguration.value =
      (kind === 'hbase' ||
        kind === 'mongodb' ||
        kind === 'redis' ||
        kind === 'postgres') &&
      (!vl.connection || vl.connection.kind !== kind);
    // 目录里没有这个引擎：不猜类型，按未知引擎拒绝保存。
    connectionError.value = kind
      ? ''
      : connectionProblem(dbForm.value, kind, locale.value);
    turnState();
    excludeDB.value = (dbForm.value.exclude_db_list ?? '')
      .split(',')
      .map((item) => item.trim())
      .filter(Boolean);
    insulateWord.value = (dbForm.value.insulate_word_list ?? '')
      .split(',')
      .map((i: string) => i.trim())
      .filter(Boolean);
    if (!needsConfiguration.value && !catalogFailed.value && kind)
      fetchSchema();
    steps.value = [];
    if (optionalFlow.value || !dbForm.value.flow_id) return;
    const { data } = await getFlowProfile(dbForm.value.flow_id);
    steps.value = data.payload.steps;
  };

  const checkConn = async () => {
    if (formBlocked.value || saving.value || loading.value) return;
    connectionError.value = connectionProblem(
      dbForm.value,
      dbTypeKind(dbForm.value.db_type),
      locale.value,
      compatibleRules.value,
    );
    if (connectionError.value) return;
    loading.value = true;
    try {
      const { data } = await createSource({
        db: sourcePayload(dbForm.value, dbTypeKind(dbForm.value.db_type)),
        tp: 'test',
      });
      if (data.code !== 1200) connectionError.value = data.text;
    } finally {
      loading.value = false;
    }
  };

  defineExpose({
    fillInfo,
  });
</script>

<style scoped>
  .source-editor-intro {
    margin: 0 24px 16px 0;
    color: var(--ui-text-muted);
    font-size: 12px;
    line-height: 1.65;
  }
  .source-editor-scroll {
    max-height: min(58vh, 520px);
    overflow-y: auto;
    overscroll-behavior: contain;
    padding-right: 12px;
    scrollbar-gutter: stable;
  }
  .source-editor-scroll > :deep(.ant-alert) {
    margin-bottom: 12px;
  }
  .source-editor-grid {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    column-gap: 12px;
  }
  .source-editor-wide {
    grid-column: 1 / -1;
  }
  .source-editor-section {
    margin: 6px 0 12px;
    padding-top: 12px;
    border-top: 1px solid var(--ui-border);
    color: var(--ui-text);
    font-size: 13px;
    font-weight: 600;
  }
  .source-editor-form :deep(.ant-form-item) {
    min-width: 0;
    margin-bottom: 12px;
  }
  .source-editor-form :deep(.ant-form-item-label) {
    padding-bottom: 4px;
  }
  .source-editor-form :deep(.ant-form-item-label > label) {
    height: auto;
    color: var(--ui-text);
    font-size: 12px;
    line-height: 18px;
  }
  .source-editor-form :deep(.ant-form-item-extra),
  .source-editor-help {
    min-height: 0;
    padding-top: 4px;
    color: var(--ui-text-muted);
    font-size: 12px;
    line-height: 1.5;
    overflow-wrap: anywhere;
  }
  .source-editor-form :deep(.ant-input),
  .source-editor-form :deep(.ant-input-affix-wrapper),
  .source-editor-form :deep(.ant-input-number),
  .source-editor-form :deep(.ant-select-selector) {
    min-height: 32px;
    border-radius: 5px;
    font-size: 13px;
  }
  .source-editor-form :deep(.ant-select),
  .source-editor-form :deep(.ant-input-number),
  .source-editor-form :deep(.ant-auto-complete) {
    width: 100%;
  }
  .source-editor-form :deep(.ant-select-single .ant-select-selection-item),
  .source-editor-form
    :deep(.ant-select-single .ant-select-selection-placeholder) {
    line-height: 30px;
  }
  .source-editor-form :deep(.ant-input-affix-wrapper .ant-input) {
    min-height: 22px;
  }
  .source-editor-readonly {
    background: var(--ui-surface-2);
    color: var(--ui-text-muted);
  }
  .source-editor-flow {
    margin: -4px 0 12px;
  }
  .source-editor-advanced {
    border-top: 1px solid var(--ui-border);
  }
  .source-editor-flow :deep(.ant-collapse-header),
  .source-editor-advanced :deep(.ant-collapse-header) {
    padding: 10px 0 !important;
    font-size: 12px;
  }
  .source-editor-flow :deep(.ant-collapse-content-box),
  .source-editor-advanced :deep(.ant-collapse-content-box) {
    padding: 0 !important;
  }
  .source-editor-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  :global(.source-editor-modal .ant-modal) {
    max-width: calc(100vw - 32px);
    padding-bottom: 0;
  }
  :global(.source-editor-modal .ant-modal-content) {
    padding: 24px;
    border-radius: 10px;
  }
  :global(.source-editor-modal .ant-modal-header) {
    margin-bottom: 8px;
  }
  :global(.source-editor-modal .ant-modal-title) {
    font-size: 14px;
    line-height: 22px;
  }
  :global(.source-editor-modal .ant-modal-footer) {
    margin-top: 16px;
    padding-top: 12px;
    border-top: 1px solid var(--ui-border);
  }
  @media (max-width: 560px) {
    .source-editor-grid {
      grid-template-columns: minmax(0, 1fr);
    }
    :global(.source-editor-modal .ant-modal-content) {
      padding: 20px 16px 16px;
    }
    .source-editor-scroll {
      max-height: 55vh;
      padding-right: 6px;
    }
  }
</style>
