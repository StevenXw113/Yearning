import { reactive, ref } from 'vue';
import i18n from '@/lang';
// @ts-ignore
const { t } = i18n.global;

export default function () {
  const is_open = ref(false);

  function close() {
    is_open.value = false;
  }

  function open() {
    is_open.value = true;
  }

  const pagination = reactive({
    pageSize: 15,
    pageCount: 1,
    current: 1,
  });

  const checkStepState = (type: number) => {
    if (type === -1) {
      return t('common.step.commit');
    } else if (type === 0) {
      return t('common.step.audit');
    } else if (type === 1) {
      return t('common.step.execute');
    } else {
      return t('common.step.done');
    }
  };

  const turnState = () => {
    is_open.value = !is_open.value;
  };

  const layout = {
    labelCol: { span: 5 },
    wrapperCol: { span: 19 },
  };

  return {
    pagination,
    is_open,
    open,
    close,
    turnState,
    layout,
    checkStepState,
  };
}
