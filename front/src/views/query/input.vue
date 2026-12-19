<template>
  <a-form layout="inline" class="query-context">
    <a-form-item :label="$t('common.table.source')">
      <span>{{ commonStore.queryInfo.source }}</span>
    </a-form-item>
    <a-form-item :label="$t('common.table.schema')">
      <a-select
        v-model:value="schema"
        style="width: 200px"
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
  <Editor
    ref="editor"
    :json-query="props.hbase"
    :container-id="props.id"
    is-query
    @change-content="checkEmpty"
    @get-values="getValues"
  >
    <template v-if="props.hbase" #actions>
      <a-button :disabled="!empty" @click="example('get')">Get JSON</a-button>
      <a-button :disabled="!empty" @click="example('scan')">Scan JSON</a-button>
      <span>{{
        locale === 'en_US'
          ? 'Insert into an empty editor. Set the table, row range and columns before running.'
          : '空白编辑器可插入模板。请修改表名、行键范围和列后再执行。'
      }}</span>
    </template>
  </Editor>
  <br />
  <Table :id="id" ref="tbl" :height="300"></Table>
</template>

<script lang="ts" setup>
  import { useI18n } from 'vue-i18n';
  import Editor from '@/components/editor/editor.vue';
  import Table from './table.vue';
  import { useOrderStore, useCommonStore } from '@/store';
  import { computed, ref } from 'vue';

  const emit = defineEmits(['onChange']);

  const props = defineProps<{
    id: string;
    hbase?: boolean;
  }>();

  const { locale } = useI18n();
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

  const orderStore = useOrderStore();
  const commonStore = useCommonStore();

  const tbl = ref();

  const schema = computed({
    get() {
      return commonStore.schema;
    },
    set(v: string) {
      commonStore.SET_SCHEMA(v);
    },
  });

  const selected = () => {
    emit('onChange');
  };

  const getValues = (vl: string) => {
    orderStore.SET_QUERY_HISTORY(vl);
    tbl.value.runResults(schema.value, vl);
  };
</script>

<style scoped>
  .query-context {
    gap: 12px;
    margin-bottom: 16px;
  }
</style>
