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
  localStorage.getItem(THEME_KEY) === 'dark' ? 'dark' : 'light',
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
  // 双主题共用 14px 字号、36px 控件高度和 8px 圆角，
  // 表格/卡片走紧凑内边距；颜色走语义 token，业务 CSS 不能再散落硬编码色值。
  const shared = {
    borderRadius: 8,
    fontSize: 14,
    controlHeight: 36,
    controlHeightSM: 28,
    controlHeightLG: 42,
    fontSizeHeading3: 20,
    fontSizeHeading4: 16,
    fontSizeHeading5: 14,
  };

  if (name === 'dark') {
    return {
      algorithm: theme.darkAlgorithm,
      token: {
        ...shared,
        colorPrimary: '#8AB4FF',
        colorInfo: '#8AB4FF',
        colorSuccess: '#3ECF8E',
        colorWarning: '#F5B74E',
        colorError: '#F87171',
        colorBgLayout: '#141A22',
        colorBgContainer: '#1B232E',
        colorBgElevated: '#232D3B',
        colorText: '#E6EDF7',
        colorTextSecondary: '#A7B6C9',
        colorTextPlaceholder: '#A7B6C9',
        colorBorder: '#485970',
        colorBorderSecondary: '#2B3543',
      },
      components: {
        Table: {
          headerBg: '#232D3B',
          headerColor: '#CBD5E1',
          rowHoverBg: '#263446',
          borderColor: '#2B3543',
          padding: 12,
        },
        Card: { headBg: '#232D3B', paddingLG: 20 },
        Menu: {
          itemSelectedBg: '#2D4B66',
          itemHoverBg: '#263446',
          itemColor: '#9FB3C8',
          itemSelectedColor: '#FFFFFF',
        },
        Tabs: {
          itemSelectedColor: '#8AB4FF',
          inkBarColor: '#8AB4FF',
          itemHoverColor: '#8AB4FF',
        },
        Transfer: { listHeaderBg: '#232D3B' },
      },
    };
  }
  return {
    algorithm: theme.defaultAlgorithm,
    token: {
      ...shared,
      colorPrimary: '#2563EB',
      colorInfo: '#2563EB',
      colorSuccess: '#15803D',
      colorWarning: '#B45309',
      colorError: '#DC2626',
      colorBgLayout: '#F5F7FA',
      colorBgContainer: '#FFFFFF',
      colorText: '#0F172A',
      colorTextSecondary: '#526277',
      colorTextPlaceholder: '#526277',
      colorBorder: '#CBD5E1',
      colorBorderSecondary: '#E2E8F0',
    },
    components: {
      Table: {
        headerBg: '#F8FAFC',
        headerColor: '#334155',
        rowHoverBg: '#EFF6FF',
        borderColor: '#E2E8F0',
        padding: 12,
      },
      Card: { headBg: '#F8FAFC', paddingLG: 20 },
      Menu: {
        itemSelectedBg: '#EAF1FF',
        itemHoverBg: '#EFF6FF',
        itemColor: '#526277',
        itemSelectedColor: '#2563EB',
      },
      Tabs: {
        itemSelectedColor: '#2563EB',
        inkBarColor: '#2563EB',
        itemHoverColor: '#2563EB',
      },
    },
  };
}

export const themeConfig = ref<ThemeConfig>(buildThemeConfig(isDark.value));
