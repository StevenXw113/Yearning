<template>
  <a-form layout="inline" class="query-context">
    <a-form-item :label="$t('common.table.schema')">
      <a-select
        :value="commonStore.schema || undefined"
        style="width: min(240px, 48vw)"
        :placeholder="$t('query.schema.select')"
        :aria-label="$t('common.table.schema')"
        show-search
        :dropdown-match-select-width="false"
        @change="selected"
      >
        <a-select-option
          v-for="i in commonStore.schemaList"
          :key="i"
          :value="i"
          >{{ i }}</a-select-option
        >
      </a-select>
    </a-form-item>
  </a-form>
  <div class="editor_border">
    <Editor
      :redis-command="redis"
      ref="editor"
      :json-query="props.hbase"
      :container-id="props.id"
      is-query
      @change-content="checkEmpty"
      @get-values="getValues"
    >
      <template #actions>
        <a-button
          :title="t('query.favorites.selection')"
          @click="saveSelection"
        >
          <template #icon><StarOutlined /></template
          >{{ t('query.favorites.add') }}
        </a-button>
        <span v-if="!props.hbase" class="shortcut"
          ><kbd>{{ modifier }} + E</kbd> {{ t('query.shortcut') }}</span
        >
        <template v-else>
          <a-button :disabled="!empty" @click="example('get')"
            >Get JSON</a-button
          >
          <a-button :disabled="!empty" @click="example('scan')"
            >Scan JSON</a-button
          >
          <span>{{
            locale === 'en_US'
              ? 'Insert into an empty editor. Set the table, row range and columns before running.'
              : '空白编辑器可插入模板。请修改表名、行键范围和列后再执行。'
          }}</span>
        </template></template
      >
    </Editor>
  </div>
  <Table
    :key="String($route.query.source_id)"
    :id="id"
    ref="tbl"
    :height="300"
    @sent="(schema, sql) => emit('sent', schema, sql)"
  />
</template>

<script lang="ts" setup>
  import { useI18n } from 'vue-i18n';
  import Editor from '@/components/editor/editor.vue';
  import Table from './table.vue';
  import { StarOutlined } from '@ant-design/icons-vue';
  import { useCommonStore } from '@/store';
  import { App } from 'ant-design-vue';
  import { ref } from 'vue';

  const emit = defineEmits<{
    onChange: [];
    sent: [schema: string, sql: string];
    save: [schema: string, sql: string];
  }>();

  const props = defineProps<{
    id: string;
    hbase?: boolean;
    redis?: boolean;
  }>();

  const { t, locale } = useI18n();
  const { message } = App.useApp();
  const modifier = /Mac/.test(navigator.platform) ? 'Cmd' : 'Ctrl';
  const editor = ref<InstanceType<typeof Editor>>();
  const empty = ref(true);
  const checkEmpty = () => {
    if (props.hbase) empty.value = !editor.value?.GetValue().trim();
  };
  const example = (op: 'get' | 'scan') => {
    if (!editor.value || editor.value.GetValue().trim()) return;
    const key = { encoding: 'utf8', value: 'abc' };
    editor.value.ChangeEditorText(
      JSON.stringify(
        {
          op,
          table: 'events',
          ...(op === 'get' ? { row: key } : { prefix: key, limit: 10 }),
          columns: [
            { family: 'cf', qualifier: { encoding: 'utf8', value: 'q' } },
          ],
        },
        null,
        2,
      ),
    );
  };

  const commonStore = useCommonStore();

  const tbl = ref<InstanceType<typeof Table>>();
  const saveSelection = () => {
    const sql = editor.value?.selectedOrAll();
    if (!sql?.trim()) return message.warning(t('query.input.empty'));
    emit('save', commonStore.schema, sql);
  };
  defineExpose({
    id: props.id,
    insertQuery: (sql: string) => editor.value?.insertQuery(sql),
  });

  const selected = (schema: string) => {
    commonStore.SET_SCHEMA(schema);
    emit('onChange');
  };

  const getValues = (vl: string) => {
    if (commonStore.spinning) return;
    if (!vl.trim()) return message.warning(t('query.input.empty'));
    tbl.value?.runResults(commonStore.schema, vl);
  };
</script>

<style scoped>
  .query-context {
    gap: 12px;
    margin-bottom: 12px;
  }
  .shortcut {
    font-size: 13px;
    color: var(--ui-text-muted);
    margin-left: auto;
    align-self: center;
  }
  .shortcut kbd {
    font: inherit;
  }
  .query-context :deep(.ant-select-selection-placeholder) {
    color: var(--ui-text-muted);
  }
  @media (max-width: 767px) {
    .shortcut {
      display: none;
    }
  }
</style>
