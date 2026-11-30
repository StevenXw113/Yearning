<template>
  <a-modal
    v-model:open="is_open"
    :title="$t('db.edit.title')"
    width="1000px"
    :ok-text="$t('common.save')"
    :ok-button-props="{ disabled: formBlocked }"
    @ok="editDB"
  >
    <a-alert
      v-if="catalogFailed"
      type="error"
      :message="connection.catalogError"
    >
      <template #action
        ><a-button size="small" @click="retryCatalog">{{
          connection.retry
        }}</a-button></template
      >
    </a-alert>
    <a-alert
      v-if="needsConfiguration"
      type="warning"
      :message="connection.reconfigure"
    />
    <a-alert v-if="connectionError" type="error" :message="connectionError" />
    <a-row>
      <a-col :span="15">
        <a-form :model="dbForm" v-bind="layout">
          <a-form-item :label="$t('common.table.env')" name="idc">
            <a-select v-model:value="dbForm.idc">
              <a-select-option v-for="i in idc" :key="i" :value="i"
                >{{ i }}
              </a-select-option>
            </a-select>
          </a-form-item>
          <a-form-item :label="$t('common.table.name')" name="source">
            <a-input v-model:value="dbForm.source"></a-input>
          </a-form-item>
          <a-form-item :label="$t('common.table.db_type')">
            {{ dbTypeLabel(dbForm.db_type) }}
          </a-form-item>
          <a-form-item :label="$t('db.environment.tag')">
            <a-auto-complete
              v-model:value="dbForm.environment_tag"
              style="width: 100%"
              :options="productionTagOptions"
              :placeholder="$t('db.environment.tag.tips')"
            />
          </a-form-item>
          <a-form-item
            v-if="connection.isRedis"
            :label="connection.modeLabel"
            name="redisMode"
          >
            <a-select
              v-model:value="dbForm.redisMode"
              :options="connection.modes"
            />
            <div style="color: #8c8c8c; font-size: 12px; margin-top: 4px">
              {{ $t('db.redis.mode.tips') }}
            </div>
          </a-form-item>
          <a-form-item
            :label="$t('db.addr')"
            name="ip"
            :extra="connection.hint"
          >
            <a-input
              v-model:value="dbForm.ip"
              :placeholder="connection.placeholder"
            ></a-input>
          </a-form-item>
          <a-form-item :label="$t('db.port')" name="port">
            <a-input-number
              v-model:value="dbForm.port"
              :disabled="connection.usesURI"
            ></a-input-number>
          </a-form-item>
          <a-form-item :label="$t('user.username')" name="username">
            <a-input v-model:value="dbForm.username"></a-input>
          </a-form-item>
          <a-form-item :label="$t('common.password')" name="password">
            <a-input-password
              v-model:value="dbForm.password"
            ></a-input-password>
          </a-form-item>
          <a-form-item
            v-if="connection.isMongo"
            :label="$t('db.authDatabase')"
            name="auth_database"
          >
            <a-input
              v-model:value="dbForm.auth_database"
              :placeholder="$t('db.authDatabaseTips')"
            />
          </a-form-item>
          <template v-if="connection.isPostgres">
            <a-form-item
              :label="connection.databaseLabel"
              name="pgDatabase"
              :extra="connection.databaseHint"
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
          <a-form-item :label="$t('db.kind')">
            <a-switch
              v-model:checked="checked"
              :checked-children="$t('db.ssl')"
              :un-checked-children="$t('user.password')"
            />
          </a-form-item>
          <template v-if="checked">
            <a-form-item :label="$t('db.ssl.ca')">
              <a-textarea v-model:value="dbForm.ca_file" :rows="5"></a-textarea>
            </a-form-item>
            <a-form-item :label="$t('db.ssl.certificate')">
              <a-textarea v-model:value="dbForm.cert" :rows="5"></a-textarea>
            </a-form-item>
            <a-form-item :label="$t('db.ssl.key')">
              <a-textarea
                v-model:value="dbForm.key_file"
                :rows="5"
              ></a-textarea>
            </a-form-item>
          </template>
          <a-form-item :label="$t('common.table.type')" name="is_query">
            <a-radio-group v-model:value="dbForm.is_query" name="radioGroup">
              <a-radio :value="2">{{ $t('db.rw') }}</a-radio>
              <a-radio :value="0">{{ $t('db.w') }}</a-radio>
              <a-radio :value="1">{{ $t('db.r') }}</a-radio>
            </a-radio-group>
          </a-form-item>
          <a-form-item :label="$t('menu.manage.flow')">
            <a-select v-model:value="dbForm.flow_id" @change="mergeFlow">
              <a-select-option v-for="i in flow" :key="i.id" :value="i.id"
                >{{ i.source }}
              </a-select-option>
            </a-select>
          </a-form-item>
          <a-form-item :label="$t('db.principal')" name="principal">
            <a-select
              v-model:value="dbForm.principal"
              style="width: 100%"
              show-search
              :options="
                principalList.map((item) => ({
                  label: item.username,
                  value: item.username,
                }))
              "
            >
            </a-select>
          </a-form-item>
          <a-form-item :label="$t('db.excluded.schema')">
            <a-select
              v-model:value="excludeDB"
              mode="multiple"
              show-search
              style="width: 100%"
              :max-tag-count="6"
            >
              <a-select-option v-for="i in schemaList" :key="i" :value="i"
                >{{ i }}
              </a-select-option>
            </a-select>
          </a-form-item>
          <a-form-item :label="$t('db.excluded.field')">
            <a-select
              v-model:value="insulateWord"
              mode="tags"
              style="width: 100%"
              placeholder="Tags Mode"
              :max-tag-count="6"
            ></a-select>
          </a-form-item>
          <a-form-item :label="$t('common.rules')">
            <a-select v-model:value="dbForm.rule_id" style="width: 100%">
              <a-select-option :key="-1" :value="0">{{
                $t('db.global')
              }}</a-select-option>
              <a-select-option
                v-for="i in compatibleRules"
                :key="i.id"
                :value="i.id"
                >{{ i.desc }}
              </a-select-option>
            </a-select>
          </a-form-item>
          <!-- Redis：诊断命令默认不放行，避免查询页读到实例配置或其它业务执行信息 -->
          <a-form-item v-if="connection.isRedis" :label="$t('db.allow.diag')">
            <a-switch v-model:checked="dbForm.allow_diag_commands" />
            <div style="color: #8c8c8c; font-size: 12px; margin-top: 4px">
              {{ $t('db.allow.diag.tips') }}
            </div>
          </a-form-item>
          <!-- 生产标记：审核侧对生产写入给出「补影响面/回滚」提示 -->
          <a-form-item :label="$t('db.is.production')">
            <a-switch v-model:checked="dbForm.is_production" />
          </a-form-item>
          <a-form-item :label="$t('common.action')">
            <a-button
              type="primary"
              ghost
              :loading="loading"
              :disabled="formBlocked"
              @click="checkConn"
              >{{ $t('db.test') }}
            </a-button>
          </a-form-item>
        </a-form>
      </a-col>
      <a-col :span="8" offset="1">
        <a-steps direction="vertical" size="small" :current="0">
          <a-step v-for="i in steps" :key="i.desc" :title="i.desc">
            <template #description>
              <a-tag v-for="k in i.auditor" :key="k" color="#108ee9">{{
                k
              }}</a-tag>
            </template>
          </a-step>
        </a-steps>
      </a-col>
    </a-row>
  </a-modal>
</template>

<script lang="ts" setup>
  import { getFlowProfile, Steps } from '@/apis/flow';
  import CommonMixins from '@/mixins/common';
  import { ref, computed, onMounted } from 'vue';
  import { useI18n } from 'vue-i18n';
  import {
    connectionFields,
    sourceForm,
    sourcePayload,
    connectionProblem,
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
  import { CustomRule, isRuleSetCompatibleWithDBType } from '@/apis/rules';
  import { getSettingInfo } from '@/apis/setting';

  const props = defineProps<{
    rules: CustomRule[];
  }>();

  // 编辑保存成功后通知父组件(刷新列表),替代原全局 EventBus('postOk')
  const emit = defineEmits<{ edited: [] }>();

  const { is_open, turnState, layout } = CommonMixins();

  const { locale } = useI18n();
  const { catalogLoading, catalogFailed, reloadCatalog, waitForCatalog } =
    useEngineCatalog();
  const needsConfiguration = ref(false);
  const connectionError = ref('');

  const checked = ref(false);

  const commonStore = useCommonStore();

  const loading = ref(false);

  const idc = computed(() => {
    return commonStore.idc;
  });

  const flow = computed(() => {
    return commonStore.flow;
  });

  const steps = ref([] as Steps[]);

  const principalList = computed(() => commonStore.principal);

  const productionTags = ref<string[]>([]);

  const productionTagOptions = computed(() =>
    productionTags.value.map((tag) => ({ value: tag })),
  );

  const compatibleRules = computed(() =>
    (props.rules || []).filter((item) =>
      isRuleSetCompatibleWithDBType(item, dbForm.value.db_type),
    ),
  );

  onMounted(async () => {
    const { data } = await getSettingInfo();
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

  const mergeFlow = async (vl: number) => {
    const { data } = await getFlowProfile(vl);
    steps.value = data.payload.steps;
  };

  const editDB = async () => {
    if (catalogLoading.value || catalogFailed.value) return;
    connectionError.value = connectionProblem(
      dbForm.value,
      dbTypeKind(dbForm.value.db_type),
      locale.value,
    );
    if (connectionError.value) return;
    dbForm.value.exclude_db_list = excludeDB.value.join(',');
    dbForm.value.insulate_word_list = insulateWord.value.join(',');
    await createSource({
      db: sourcePayload(dbForm.value, dbTypeKind(dbForm.value.db_type)),
      tp: 'edit',
    });
    turnState();
    emit('edited');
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
        (kind === 'mongodb' || kind === 'redis' || kind === 'postgres') &&
        (!pendingSource.connection || pendingSource.connection.kind !== kind);
      // 目录里仍没有这个引擎：按未知引擎提示，保存按钮保持禁用。
      connectionError.value = kind
        ? ''
        : connectionProblem(dbForm.value, kind, locale.value);
    }
  };

  const fillInfo = async (vl: Source) => {
    pendingSource = vl;
    await waitForCatalog();
    const kind = dbTypeKind(vl.db_type);
    dbForm.value = sourceForm(vl, kind);
    needsConfiguration.value =
      (kind === 'mongodb' || kind === 'redis' || kind === 'postgres') &&
      (!vl.connection || vl.connection.kind !== kind);
    // 目录里没有这个引擎：不猜类型，按未知引擎拒绝保存。
    connectionError.value = kind
      ? ''
      : connectionProblem(dbForm.value, kind, locale.value);
    turnState();
    excludeDB.value = (dbForm.value.exclude_db_list ?? '').split(',');
    insulateWord.value = (dbForm.value.insulate_word_list ?? '')
      .split(',')
      .map((i: string) => i.trim())
      .filter(Boolean);
    if (!needsConfiguration.value && !catalogFailed.value && kind)
      fetchSchema();
    const { data } = await getFlowProfile(dbForm.value.flow_id);
    steps.value = data.payload.steps;
  };

  const checkConn = async () => {
    if (catalogLoading.value || catalogFailed.value) return;
    connectionError.value = connectionProblem(
      dbForm.value,
      dbTypeKind(dbForm.value.db_type),
      locale.value,
    );
    if (connectionError.value) return;
    loading.value = true;
    try {
      await createSource({
        db: sourcePayload(dbForm.value, dbTypeKind(dbForm.value.db_type)),
        tp: 'test',
      });
    } finally {
      loading.value = false;
    }
  };

  defineExpose({
    fillInfo,
  });
</script>
