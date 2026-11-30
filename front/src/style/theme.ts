import { ref } from 'vue';
import { theme } from 'ant-design-vue';
import type { ThemeConfig as AntdThemeConfig } from 'ant-design-vue/es/config-provider/context';

// antd-vue 4 的主题体系：CSS-in-JS token + algorithm 运行时切换。
// 原 v3 是两份完整 less（antd.dark.less/antd.less + 变量覆盖）构建期切换。
// 业务 CSS（框架配色等）在 base.less 里以 :root[data-theme] CSS 变量承载，
// antd 组件的差异在这里用 token 承载；两者由同一个 isDark 驱动。

export type ThemeName = 'dark' | 'light';

const THEME_KEY = 'theme';

export const isDark = ref<ThemeName>(
  (localStorage.getItem(THEME_KEY) as ThemeName) || 'dark',
);

export function applyTheme(name: ThemeName) {
  isDark.value = name;
  localStorage.setItem(THEME_KEY, name);
  document.documentElement.dataset.theme = name;
  themeConfig.value = buildThemeConfig(name);
}

export function toggleTheme() {
  applyTheme(isDark.value === 'dark' ? 'light' : 'dark');
}

// 原 theme.less / light.less 的 antd 变量覆盖 → token 映射。
// 两主题共有的差异写进 token；仅暗色特有的写进 algorithm 分支。
// components 级 token 的类型声明在 antd-vue 4 中过宽（键名被并入 AliasToken 检查），
// 运行时按组件名 PascalCase 生效；这里收窄为 ThemeConfig 后断言。
type ThemeConfig = Omit<AntdThemeConfig, 'components'> & {
  components?: Record<string, Record<string, string | number>>;
};

function buildThemeConfig(name: ThemeName): ThemeConfig {
  // Data-Dense Dashboard: 双主题共用 13px 基准字号、32px 控件高度、6px 圆角，
  // 表格/卡片走紧凑内边距；颜色走语义 token，业务 CSS 不能再散落硬编码色值。
  const shared = {
    borderRadius: 6,
    fontSize: 13,
    controlHeight: 32,
    fontSizeHeading3: 20,
    fontSizeHeading4: 16,
    fontSizeHeading5: 14,
  };

  if (name === 'dark') {
    return {
      algorithm: theme.darkAlgorithm,
      token: {
        ...shared,
        colorPrimary: '#6EA8D8',
        colorInfo: '#6EA8D8',
        colorSuccess: '#3ECF8E',
        colorWarning: '#F5A524',
        colorError: '#F87171',
        colorBgLayout: '#141A22',
        colorBgContainer: '#1B232E',
        colorBgElevated: '#232D3B',
        colorText: '#E6EDF7',
        colorTextSecondary: '#9FB3C8',
        colorBorder: '#334155',
        colorBorderSecondary: '#2B3543',
      },
      components: {
        Table: {
          headerBg: '#232D3B',
          headerColor: '#CBD5E1',
          rowHoverBg: '#263446',
          borderColor: '#2B3543',
          cellPaddingBlock: 8,
          cellPaddingInline: 12,
        },
        Card: { headBg: '#232D3B', bodyPadding: 16 },
        Menu: {
          itemSelectedBg: '#2D4B66',
          itemHoverBg: '#263446',
          itemColor: '#9FB3C8',
          itemSelectedColor: '#FFFFFF',
        },
        Tabs: {
          itemSelectedColor: '#F5A524',
          inkBarColor: '#F5A524',
          itemHoverColor: '#F5A524',
        },
        Transfer: { listHeaderBg: '#232D3B' },
      },
    };
  }
  return {
    algorithm: theme.defaultAlgorithm,
    token: {
      ...shared,
      colorPrimary: '#1E40AF',
      colorInfo: '#1E40AF',
      colorSuccess: '#15803D',
      colorWarning: '#B45309',
      colorError: '#DC2626',
      colorBgLayout: '#F1F5F9',
      colorBgContainer: '#FFFFFF',
      colorText: '#0F172A',
      colorTextSecondary: '#475569',
      colorBorder: '#CBD5E1',
      colorBorderSecondary: '#E2E8F0',
    },
    components: {
      Table: {
        headerBg: '#F8FAFC',
        headerColor: '#334155',
        rowHoverBg: '#EFF6FF',
        borderColor: '#E2E8F0',
        cellPaddingBlock: 8,
        cellPaddingInline: 12,
      },
      Card: { headBg: '#F8FAFC', bodyPadding: 16 },
      Menu: {
        itemSelectedBg: '#DBEAFE',
        itemHoverBg: '#EFF6FF',
        itemColor: '#475569',
        itemSelectedColor: '#1E40AF',
      },
      Tabs: {
        itemSelectedColor: '#1E40AF',
        inkBarColor: '#1E40AF',
        itemHoverColor: '#1E40AF',
      },
    },
  };
}

export const themeConfig = ref<ThemeConfig>(buildThemeConfig(isDark.value));
