<template>
  <div>
    <div style="margin-left: 2%">
      <a-space>
        <span class="fff">{{ Version }}</span>
        <a-button
          v-if="is_register"
          type="dashed"
          ghost
          size="small"
          @click="is_open = true"
        >
          {{ $t('user.form.title') }}
        </a-button>
      </a-space>
    </div>
    <video id="v1" autoplay loop muted>
      <source src="../../assets/login/1.mp4" type="video/mp4" />
    </video>

    <div class="login_container">
      <login-form></login-form>
    </div>

    <a-modal v-model:open="is_open" :title="$t('user.form.title')">
      <template #footer></template>
      <Register
        ref="register"
        :is-manager="false"
        @registered="is_open = false"
      ></Register>
    </a-modal>
  </div>
</template>

<script lang="ts" setup>
  import LoginForm from '@/views/login/login-form.vue';
  import { ref, onMounted } from 'vue';
  import { Version } from '@/config/vars';
  import CommonMixin from '@/mixins/common';
  import Register from '@/components/user/registerForm.vue';
  import { systemRegisterState } from '@/apis/loginApi';

  const is_register = ref(false);

  const register = ref();

  const { is_open } = CommonMixin();

  onMounted(async () => {
    const { data } = await systemRegisterState();
    is_register.value = data.payload.reg;
  });
</script>

<style scoped>
  .ant-btn.ant-btn-background-ghost {
    color: #fff;
    border-color: #fff;
  }

  .login_container {
    position: absolute;
    margin-top: 10%;
    margin-left: 40%;
  }

  .hero {
    display: flex;
    z-index: 0;
    margin-top: 17%;
    gap: 1rem;
    color: aliceblue;
    font-size: 20px;
  }

  video {
    position: fixed;
    right: 0px;
    bottom: 0px;
    min-width: 100%;
    min-height: 100%;
    height: auto;
    width: auto;

    z-index: -11;
  }

  source {
    min-width: 100%;
    min-height: 100%;
    height: auto;
    width: auto;
  }
</style>
