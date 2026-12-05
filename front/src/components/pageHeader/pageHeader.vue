<template>
  <header class="page-header">
    <div class="page-header-main">
      <a-tooltip :title="$t('common.back')"
        ><a-button
          v-if="back"
          type="text"
          class="page-back"
          :aria-label="$t('common.back')"
          @click="goBack"
          ><template #icon><ArrowLeftOutlined /></template></a-button
      ></a-tooltip>
      <div class="page-heading"
        ><h1>{{ title }}</h1
        ><p v-if="subTitle">{{ subTitle }}</p></div
      >
    </div>
    <div v-if="$slots.extra" class="page-header-extra"
      ><slot name="extra"
    /></div>
  </header>
</template>
<script lang="ts" setup>
  import { ArrowLeftOutlined } from '@ant-design/icons-vue';
  import { useRouter } from 'vue-router';
  withDefaults(
    defineProps<{ title: string; subTitle?: string; back?: boolean }>(),
    { subTitle: '', back: true },
  );
  const router = useRouter();
  const goBack = () =>
    window.history.state?.back ? router.back() : router.push('/home/workplace');
</script>
<style scoped>
  .page-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 16px;
    margin-bottom: 24px;
  }
  .page-header-main {
    display: flex;
    align-items: flex-start;
    gap: 12px;
    min-width: 0;
    flex: 1;
  }
  .page-heading {
    min-width: 0;
  }
  .page-heading h1 {
    margin: 0;
    color: var(--ui-text);
    font-size: 24px;
    line-height: 1.4;
    font-weight: 650;
    letter-spacing: -0.5px;
    overflow-wrap: anywhere;
  }
  .page-heading p {
    margin: 6px 0 0;
    color: var(--ui-text-muted);
    font-size: 13px;
    line-height: 1.7;
  }
  .page-back.ant-btn {
    display: grid;
    place-items: center;
    flex-shrink: 0;
    width: 36px;
    height: 36px;
    margin-left: -8px;
    color: var(--ui-text-muted);
  }
  .page-header-extra {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  @media (max-width: 767px) {
    .page-header {
      margin-bottom: 20px;
    }
    .page-header-main {
      flex-basis: 100%;
    }
    .page-heading h1 {
      font-size: 21px;
    }
    .page-back.ant-btn {
      width: 44px;
      height: 44px;
    }
  }
</style>
