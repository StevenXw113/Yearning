import i18n from '@/lang';
import { OrderState, QueryState } from '@/types';
import {
  CheckCircleOutlined,
  SyncOutlined,
  CloseCircleOutlined,
} from '@ant-design/icons-vue';
// @ts-ignore
const { t } = i18n.global;

export const StateUsage = (state: number) => {
  switch (state) {
    case OrderState.PROCESS:
      return {
        color: '#408B9B',
        title: t('order.state.process'),
        icon: SyncOutlined,
        isEnd: false,
      };
    case OrderState.WAIT:
      return {
        color: '#408B9B',
        title: t('order.state.wait'),
        icon: SyncOutlined,
        isEnd: false,
      };
    case OrderState.AUDIT:
      return {
        color: '#408B9B',
        title: t('order.state.audit'),
        icon: SyncOutlined,
        isEnd: false,
      };
    case OrderState.SUCCESS:
      return {
        color: '#43A687',
        title: t('order.state.success'),
        icon: CheckCircleOutlined,
        isEnd: true,
      };
    case OrderState.REJECT:
      return {
        color: '#EA495F',
        title: t('order.state.reject'),
        icon: CloseCircleOutlined,
        isEnd: true,
      };
    case OrderState.ERROR:
      return {
        color: '#EA495F',
        title: t('order.state.error'),
        icon: CloseCircleOutlined,
        isEnd: true,
      };
    case OrderState.Undo:
      return {
        color: '#EA495F',
        title: t('order.undo'),
        icon: CloseCircleOutlined,
        isEnd: true,
      };
    case OrderState.Terminate:
      return {
        color: '#EA495F',
        title: t('order.terminate'),
        icon: CloseCircleOutlined,
        isEnd: true,
      };
    default:
      return {};
  }
};

export function changeStatus(props: {
  state: number;
  queueState?: string;
  needsDbaInput?: boolean;
  sqlReady?: boolean;
}) {
  const state = StateUsage(props.state);
  if (props.queueState === 'unknown')
    return { ...state, title: t('order.queue.unknown') };
  if (props.queueState === 'blocked')
    return { ...state, title: t('order.queue.blocked') };
  if (
    props.state === OrderState.WAIT &&
    ['queued', 'sequenced', 'claimed'].includes(props.queueState ?? '')
  )
    return { ...state, title: t('order.queue.waiting') };
  if (
    props.state === OrderState.WAIT &&
    props.needsDbaInput &&
    !props.sqlReady
  ) {
    return { ...state, title: t('order.example.waiting') };
  }
  return state;
}

export const StateQueryUsage = (state: number) => {
  switch (state) {
    case QueryState.AUDIT:
      return {
        color: '#408B9B',
        title: t('order.state.audit'),
        icon: SyncOutlined,
      };
    case QueryState.PROCESS:
      return {
        color: '#408B9B',
        title: t('order.query.audit.state.process'),
        icon: SyncOutlined,
      };
    case QueryState.DONE:
      return {
        color: '#EA495F',
        title: t('order.query.audit.state.done'),
        icon: CloseCircleOutlined,
      };
    case QueryState.REJECT:
      return {
        color: '#EA495F',
        title: t('order.state.reject'),
        icon: CloseCircleOutlined,
      };
    default:
      return {};
  }
};

// MongoDB 工单使用命令首字段的值作为集合名。
export function mongoCollection(text: string): string {
  try {
    const command = JSON.parse(text);
    const name = command[Object.keys(command)[0]];
    return typeof name === 'string' ? name : '';
  } catch {
    return '';
  }
}

// 拖放可绕过文件选择器的 accept 限制，读取时仍须校验。
const SQL_FILE_EXT = ['.sql', '.txt'];
const MAX_SQL_FILE_SIZE = 10 * 1024 * 1024;

export const readSQLFile = async (file: File): Promise<string> => {
  if (!SQL_FILE_EXT.some((ext) => file.name.toLowerCase().endsWith(ext))) {
    throw new Error(t('order.apply.upload.type'));
  }
  if (file.size > MAX_SQL_FILE_SIZE) {
    throw new Error(t('order.apply.upload.tooLarge'));
  }
  let text: string;
  try {
    text = await file.text();
  } catch {
    throw new Error(t('order.apply.upload.failed'));
  }
  // 文本文件不应含 NUL 字节：改名伪装成 .sql 的二进制文件在这里被拦下
  if (text.includes('\u0000')) {
    throw new Error(t('order.apply.upload.binary'));
  }
  return text;
};

export const checkSchema = () => {
  // 开发环境同样走 Vite 的 WebSocket 代理，局域网客户端使用当前站点地址。
  const scheme = document.location.protocol === 'https:' ? 'wss://' : 'ws://';
  return `${scheme}${document.location.host}`;
};
