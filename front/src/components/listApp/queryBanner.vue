<template>
  <a-result status="info" :title="$t('query.banner.title')">
    <template #extra>
      <a-button key="console" type="primary" @click="go">{{
        $t('common.enter')
      }}</a-button>
      <a-button key="buy" @click="router.go(-1)">{{
        $t('common.back')
      }}</a-button>
    </template>

    <div class="desc">
      <p>
        {{ $t('query.banner.attion.1') }}
      </p>
      <p>
        {{ $t('query.banner.attion.2') }}
      </p>
      <p>
        {{ $t('query.banner.attion.3') }}
      </p>
      <p>
        {{ $t('query.banner.attion.4') }}
      </p>
    </div>
  </a-result>
</template>

<script lang="ts" setup>
  import router from '@/router';

  defineProps<{
    isExport: boolean;
    type: string;
  }>();

  const emit = defineEmits(['enter']);

  const go = () => {
    emit('enter');
  };
</script>
