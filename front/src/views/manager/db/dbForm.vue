<template>
  <!-- 标签与输入框同排（antd 默认横向布局）；不给标签设固定宽度，长标签自动撑开，不会被输入框截断 -->
  <a-alert v-if="catalogFailed" type="error" :message="connection.catalogError">
    <template #action
      ><a-button @click="reloadCatalog">{{
        connection.retry
      }}</a-button></template
    >
  </a-alert>
  <a-alert v-if="connectionError" type="error" :message="connectionError" />
  <a-form
    ref="formRef"
    class="source-create-form"
    layout="vertical"
    :model="dbForm"
    :rules="rules"
  >
    <a-form-item :label="$t('common.table.env')" class="field-half" name="idc">
      <a-select
        v-model:value="dbForm.idc"
        :placeholder="$t('common.check.env')"
      >
        <a-select-option v-for="i in idc" :key="i" :value="i">{{
          i
        }}</a-select-option>
      </a-select>
    </a-form-item>
    <a-form-item
      :label="$t('common.table.db_type')"
      class="field-half"
      name="db_type"
    >
      <a-select
        v-model:value="dbForm.db_type"
        :loading="catalogLoading"
        :disabled="catalogLoading || catalogFailed || dbCatalogEmpty"
        @change="onTypeChange"
      >
        <a-select-option
          v-for="i in DB_TYPES"
          :key="i.value"
          :value="i.value"
          >{{ i.label }}</a-select-option
        >
      </a-select>
    </a-form-item>
    <a-form-item
      v-if="!connection.isHBase"
      class="field-half"
      :label="$t('db.environment.tag')"
    >
      <a-auto-complete
        v-model:value="dbForm.environment_tag"
        style="width: 100%"
        :options="productionTagOptions"
        :placeholder="$t('db.environment.tag.tips')"
      />
    </a-form-item>
    <a-form-item class="field-half" :label="$t('common.rules')">
      <!-- 新建时即可指定规则集,与编辑弹窗对齐;0 = 全局规则 -->
      <a-select v-model:value="dbForm.rule_id" style="width: 100%">
        <a-select-option :key="-1" :value="0">{{
          $t('db.global')
        }}</a-select-option>
        <a-select-option
          v-for="i in compatibleRuleSets"
          :key="i.id"
          :value="i.id"
          >{{ i.desc }}
        </a-select-option>
      </a-select>
    </a-form-item>
    <a-form-item :label="$t('common.table.name')" name="source">
      <a-input
        v-model:value="dbForm.source"
        :placeholder="$t('db.check.name')"
      ></a-input>
    </a-form-item>
    <a-form-item
      v-if="connection.isRedis"
      :label="connection.modeLabel"
      name="redisMode"
    >
      <a-select v-model:value="dbForm.redisMode" :options="connection.modes" />
    </a-form-item>
    <a-form-item :label="$t('db.addr')" name="ip" :extra="connection.hint">
      <a-input
        v-model:value="dbForm.ip"
        :placeholder="connection.placeholder"
      ></a-input>
    </a-form-item>
    <a-form-item :label="$t('db.port')" class="field-half" name="port">
      <a-input-number
        v-model:value="dbForm.port"
        :disabled="connection.usesURI"
      ></a-input-number>
    </a-form-item>
    <template v-if="connection.isHBase">
      <a-form-item :label="$t('common.table.type')" name="hbaseAccess">
        <a-select
          v-model:value="dbForm.hbaseAccess"
          @change="
            dbForm.is_query = dbForm.hbaseAccess ? 0 : 1;
            if (
              dbForm.hbaseAccess === 'admin' &&
              dbForm.hbaseSecurity === 'test'
            )
              dbForm.hbaseSecurity = 'mtls';
          "
        >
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
        <a-select v-model:value="dbForm.hbaseSecurity">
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
        ><a-input v-model:value="dbForm.hbaseNamespace" placeholder="demo"
      /></a-form-item>
      <a-form-item
        v-if="dbForm.hbaseAccess !== 'admin'"
        :label="connection.probeLabel"
        name="hbaseProbeTable"
        required
        ><a-input v-model:value="dbForm.hbaseProbeTable" placeholder="events"
      /></a-form-item>
    </template>
    <template v-if="connection.isPostgres">
      <a-form-item
        :label="connection.databaseLabel"
        name="pgDatabase"
        :extra="connection.databaseHint"
      >
        <a-input v-model:value="dbForm.pgDatabase" placeholder="postgres" />
      </a-form-item>
      <a-form-item :label="connection.sslModeLabel" name="pgSSLMode">
        <a-select
          v-model:value="dbForm.pgSSLMode"
          :options="connection.sslModes"
        />
      </a-form-item>
    </template>
    <a-form-item v-if="!connection.isHBase" :label="$t('db.kind')">
      <a-switch
        v-model:checked="checked"
        :checked-children="$t('db.ssl')"
        :un-checked-children="$t('user.password')"
      />
    </a-form-item>
    <template v-if="checked && !connection.isHBase">
      <a-form-item :label="$t('db.ssl.ca')">
        <a-button @click="open.ca = true">
          {{ $t('db.upload') }}
        </a-button>
      </a-form-item>
      <a-form-item :label="$t('db.ssl.certificate')">
        <a-button @click="open.cert = true">
          {{ $t('db.upload') }}
        </a-button>
      </a-form-item>
      <a-form-item :label="$t('db.ssl.key')">
        <a-button @click="open.key = true">
          {{ $t('db.upload') }}
        </a-button>
      </a-form-item>
    </template>
    <a-form-item
      v-if="!connection.isHBase"
      :label="$t('user.username')"
      class="field-half"
      name="username"
    >
      <a-input v-model:value="dbForm.username"></a-input>
    </a-form-item>
    <a-form-item
      v-if="!connection.isHBase"
      :label="$t('user.password')"
      class="field-half"
      name="password"
    >
      <a-input-password v-model:value="dbForm.password"></a-input-password>
    </a-form-item>
    <a-form-item
      v-if="connection.isMongo"
      :label="$t('db.authDatabase')"
      name="auth_database"
    >
      <a-input
        v-model:value="dbForm.auth_database"
        :placeholder="$t('db.authDatabaseTips')"
      ></a-input>
    </a-form-item>
    <a-form-item
      v-if="!optionalFlow && (!connection.isHBase || dbForm.hbaseAccess)"
      :label="$t('menu.manage.flow')"
      class="field-half"
      name="flow_id"
    >
      <a-select v-model:value="dbForm.flow_id">
        <a-select-option v-for="i in flow" :key="i.id" :value="i.id">{{
          i.source
        }}</a-select-option>
      </a-select>
    </a-form-item>
    <a-form-item
      :label="$t('db.principal')"
      class="field-half"
      name="principal"
    >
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
    <a-form-item :label="$t('common.table.type')" name="is_query">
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
    <a-form-item class="source-form-actions">
      <a-space>
        <a-button
          type="default"
          :loading="loading"
          :disabled="formBlocked"
          @click="checkConn"
          >{{ $t('db.test') }}
        </a-button>
        <a-button
          type="primary"
          :disabled="formBlocked"
          :loading="creating"
          @click="createSource"
          >{{ $t('common.create') }}</a-button
        >
        <a-button @click="resetFields">{{ $t('common.reset') }} </a-button>
      </a-space>
    </a-form-item>
  </a-form>
  <ssl_model
    v-model:open="open.ca"
    title="CA"
    @save="
      (text: string) => {
        dbForm.ca_file = text;
        open.ca = false;
      }
    "
  ></ssl_model>
  <ssl_model
    v-model:open="open.cert"
    title="Cert"
    @save="
      (text: string) => {
        dbForm.cert = text;
        open.cert = false;
      }
    "
  ></ssl_model>
  <ssl_model
    v-model:open="open.key"
    title="KeyFile"
    @save="
      (text: string) => {
        dbForm.key_file = text;
        open.key = false;
      }
    "
  ></ssl_model>
</template>

<script lang="ts" setup>
  import { ref, computed, reactive, onMounted, watch } from 'vue';
  import {
    DB_TYPES,
    dbCatalogEmpty,
    dbTypeDescriptor,
    dbTypeKind,
    dbTypePort,
    Source,
    createSource as cs,
  } from '@/apis/db';
  import {
    connectionFields,
    sourceForm,
    sourcePayload,
    connectionProblem,
    type SourceForm,
    useEngineCatalog,
  } from './connection';
  import {
    getCustomRulesList,
    isRuleSetCompatibleWithDBType,
    type CustomRule,
  } from '@/apis/rules';
  import { availableFlows, isProductionFlow } from '@/apis/flow';
  import { getAccess } from '@/apis/access';
  import { useCommonStore } from '@/store';
  import { RuleObject } from 'ant-design-vue/es/form';
  import { useI18n } from 'vue-i18n';
  import ssl_model from './sslModal.vue';

  const { t, locale } = useI18n();

  const { catalogLoading, catalogFailed, reloadCatalog, waitForCatalog } =
    useEngineCatalog();
  const connectionError = ref('');

  // 新建数据源成功后通知父组件(由其刷新列表),替代原全局 EventBus('postOk')
  const emit = defineEmits<{ created: [] }>();

  const checked = ref(false);

  // 规则集选项(与编辑弹窗同源 getCustomRulesList);0 = 全局规则
  const ruleSets = ref([] as CustomRule[]);
  const productionTags = ref<string[]>([]);

  const optionalFlow = computed(
    () =>
      dbForm.value.is_query === 1 ||
      (dbForm.value.environment_tag?.trim().toLowerCase() === 'test' &&
        !isProductionFlow(
          dbForm.value,
          productionTags.value,
          connection.value.isHBase && dbForm.value.hbaseSecurity === 'production',
        )),
  );
  const productionTagOptions = computed(() =>
    productionTags.value.map((tag) => ({ value: tag })),
  );

  const compatibleRuleSets = computed(() =>
    ruleSets.value.filter((item) =>
      isRuleSetCompatibleWithDBType(item, dbForm.value.db_type),
    ),
  );

  onMounted(async () => {
    const [rulesRes, settingRes] = await Promise.all([
      getCustomRulesList(),
      getAccess(),
    ]);
    ruleSets.value = rulesRes.data.payload;
    productionTags.value = Array.isArray(
      settingRes.data.payload.other?.production_audit_tags,
    )
      ? settingRes.data.payload.other.production_audit_tags
      : ['production', 'pre-production'];
  });

  const open = reactive({
    ca: false,
    cert: false,
    key: false,
  });

  const commonStore = useCommonStore();

  const regExp_Name = (_rule: RuleObject, value: string) => {
    let pPattern = new RegExp(
      "[`~!@#$^&*()={}':;',\\[\\]<>/?~！@#￥……&*（）——{}【】‘；：”“'。，、？]",
    );
    if (pPattern.test(value)) {
      return Promise.reject(t('db.exp.name'));
    } else {
      return Promise.resolve();
    }
  };

  const regExp_password = (_rule: RuleObject, value: string) => {
    let pPattern = new RegExp('[`?？^$]');
    if (pPattern.test(value)) {
      return Promise.reject(t('db.exp.password'));
    } else {
      return Promise.resolve();
    }
  };

  const rules = computed(() => ({
    idc: [{ required: true, message: t('db.check.env'), trigger: 'change' }],
    source: [
      { required: true, message: t('db.check.name'), trigger: 'blur' },
      { validator: regExp_Name, trigger: 'blur' },
    ],
    ip: [{ required: true, message: t('db.check.addr'), trigger: 'blur' }],
    username:
      connection.value.isHBase ||
      connection.value.isRedis ||
      connection.value.isMongo
        ? []
        : [
            {
              required: true,
              message: t('db.check.username'),
              trigger: 'blur',
            },
          ],
    port: [
      {
        required: !connection.value.usesURI,
        message: t('db.check.port'),
        trigger: 'blur',
        type: 'number',
      },
    ],
    flow_id:
      (connection.value.isHBase && !dbForm.value.hbaseAccess) ||
      optionalFlow.value
        ? []
        : [{ required: true, message: t('db.check.flow'), trigger: 'change' }],
    principal: [
      { required: true, message: t('db.check.principal'), trigger: 'change' },
    ],
    redisMode: [{ required: connection.value.isRedis, trigger: 'change' }],
    pgDatabase: [
      {
        required: connection.value.isPostgres,
        message: connection.value.databaseLabel,
        trigger: 'blur',
      },
    ],
    password:
      connection.value.isHBase ||
      connection.value.isRedis ||
      connection.value.isMongo ||
      connection.value.isPostgres
        ? []
        : [
            {
              required: true,
              message: t('db.check.password'),
              trigger: 'blur',
            },
            { validator: regExp_password, trigger: 'blur' },
          ],
  }));

  const loading = ref(false);
  const creating = ref(false);

  const principalList = computed(() => commonStore.principal);

  const idc = computed(() => {
    return commonStore.idc;
  });

  const flow = computed(() => {
    const production = isProductionFlow(
      dbForm.value,
      productionTags.value,
      connection.value.isHBase && dbForm.value.hbaseSecurity === 'production',
    );
    return availableFlows(commonStore.flow, production);
  });

  // 未选类型时的占位：目录加载后会替换成目录里的引擎。
  const NO_ENGINE = -1;

  const dbForm = ref({
    idc: '',
    source: '',
    ip: '',
    port: 0,
    password: '',
    username: '',
    is_query: 2,
    flow_id: null as any,
    principal: '',
    ca_file: '',
    cert: '',
    key_file: '',
    db_type: NO_ENGINE,
    redisMode: 'standalone',
    pgDatabase: '',
    pgSSLMode: 'disable',
    auth_database: '',
    rule_id: 0,
    environment_tag: '',
  } as SourceForm);

  // 当前选中的引擎描述符：目录缺项时为 undefined（未知引擎，不对任何引擎写死特例）。
  const engine = computed(() => dbTypeDescriptor(dbForm.value.db_type));

  // 目录没加载、加载失败、目录为空，或当前类型不在目录里：都不能选型/提交。
  const formBlocked = computed(
    () =>
      catalogLoading.value ||
      catalogFailed.value ||
      dbCatalogEmpty.value ||
      !engine.value,
  );

  let filled = false;

  // 引擎类型由公共目录决定：默认落在目录里的第一个引擎，服务端可以给任意 db_type，
  // 前端不写死某个引擎的 id。已填入既有数据源时不覆盖。
  watch(
    DB_TYPES,
    (list) => {
      if (!list.length || filled) return;
      if (!list.some((item) => item.value === dbForm.value.db_type)) {
        dbForm.value.db_type = list[0].value;
      }
      if (!dbForm.value.port) {
        dbForm.value.port = dbTypePort(dbForm.value.db_type, 0);
      }
    },
    { immediate: true },
  );

  const connection = computed(() =>
    connectionFields(
      dbTypeKind(dbForm.value.db_type),
      locale.value,
      dbForm.value.ip,
    ),
  );

  // 切换类型时带出该类型的默认端口（端口来自目录里的 kind）
  const onTypeChange = (v: number) => {
    dbForm.value.port = dbTypePort(v, dbForm.value.port);
    if (dbTypeKind(v) === 'hbase') {
      checked.value = false;
      Object.assign(dbForm.value, {
        is_query: 1,
        environment_tag: 'test',
        rule_id: 0,
        flow_id: null,
        username: '',
        password: '',
        ca_file: '',
        cert: '',
        key_file: '',
        auth_database: '',
        ip: '',
      });
    }
    dbForm.value.hbaseAccess = '';
    dbForm.value.hbaseSecurity = 'test';
    dbForm.value.hbaseCluster = '';
    dbForm.value.hbaseNamespace = '';
    dbForm.value.hbaseProbeTable = '';
    dbForm.value.redisMode = 'standalone';
    dbForm.value.pgDatabase = '';
    dbForm.value.pgSSLMode = 'disable';
    dbForm.value.connection = undefined;
    connectionError.value = '';
    // 类型切换后旧规则集可能不再兼容，先回到全局规则，避免提交后才被后端拒绝。
    if (
      dbForm.value.rule_id !== 0 &&
      !isRuleSetCompatibleWithDBType(
        ruleSets.value.find((item) => item.id === dbForm.value.rule_id) || {
          dialect: '',
          audit_role: {},
        },
        v,
      )
    ) {
      dbForm.value.rule_id = 0;
    }
  };

  const formRef = ref();

  const resetFields = () => {
    formRef.value.resetFields();
    connectionError.value = '';
    checked.value = false;
    Object.assign(dbForm.value, {
      environment_tag: '',
      rule_id: 0,
      ca_file: '',
      cert: '',
      key_file: '',
      connection: undefined,
    });
    if (!DB_TYPES.value.some((type) => type.value === dbForm.value.db_type))
      dbForm.value.db_type = DB_TYPES.value[0]?.value ?? NO_ENGINE;
    onTypeChange(dbForm.value.db_type);
    dbForm.value.port = dbTypePort(dbForm.value.db_type, 0);
  };

  const fill = async (vl: Source) => {
    filled = true;
    await waitForCatalog();
    dbForm.value = sourceForm(vl, dbTypeKind(vl.db_type));
    connectionError.value = '';
  };

  const createSource = async () => {
    if (formBlocked.value || creating.value) return;
    connectionError.value = connectionProblem(
      dbForm.value,
      dbTypeKind(dbForm.value.db_type),
      locale.value,
    );
    if (connectionError.value) return;
    try {
      await formRef.value.validate();
    } catch {
      return;
    }
    creating.value = true;
    try {
      const { data } = await cs({
        db: sourcePayload(dbForm.value, dbTypeKind(dbForm.value.db_type)),
        tp: 'create',
      });
      if (data.code !== 1200) {
        connectionError.value = data.text;
        return;
      }
      emit('created');
      resetFields();
    } catch {
      connectionError.value = t('db.create.failed');
    } finally {
      creating.value = false;
    }
  };

  const checkConn = async () => {
    if (formBlocked.value || loading.value) return;
    connectionError.value = connectionProblem(
      dbForm.value,
      dbTypeKind(dbForm.value.db_type),
      locale.value,
    );
    if (connectionError.value) return;
    loading.value = true;
    try {
      const { data } = await cs({
        db: sourcePayload(dbForm.value, dbTypeKind(dbForm.value.db_type)),
        tp: 'test',
      });
      if (data.code !== 1200) connectionError.value = data.text;
    } catch {
      connectionError.value = t('db.connection.failed');
    } finally {
      loading.value = false;
    }
  };

  defineExpose({
    fill,
  });
</script>

<style scoped>
  .source-create-form {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    column-gap: 16px;
  }
  .source-create-form > :deep(.ant-form-item) {
    grid-column: span 2;
  }
  .source-create-form > :deep(.field-half) {
    grid-column: span 1;
  }
  .source-form-actions {
    position: sticky;
    bottom: -24px;
    z-index: 1;
    padding: 16px 0 8px;
    margin: 0 -2px;
    background: var(--ui-surface);
    border-top: 1px solid var(--ui-border);
  }
  @media (max-width: 479px) {
    .source-create-form > :deep(.field-half) {
      grid-column: span 2;
    }
  }

  :deep(.ant-form-item) {
    margin-bottom: 20px;
  }
  :deep(.ant-form-item-label > label) {
    font-size: 13px;
    font-weight: 500;
  }
  :deep(.ant-input-number) {
    width: 100%;
  }
  :deep(.ant-alert) {
    margin-bottom: 16px;
  }
</style>
