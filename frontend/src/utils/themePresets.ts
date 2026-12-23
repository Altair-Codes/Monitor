export type ThemeAppearance = 'dark' | 'light'

export interface ThemePresetMeta {
  id: string
  name: string
  subtitle: string
  appearance: ThemeAppearance
  pairedId: string
  swatches: {
    sidebar: string
    canvas: string
    card: string
    accent1: string
    accent2: string
    accent3: string
  }
}

export const DEFAULT_DARK_PRESET_ID = 'gitpulse-dark'
export const DEFAULT_LIGHT_PRESET_ID = 'gitpulse-light'

export const THEME_PRESETS: ThemePresetMeta[] = [
  // 20 Dark Themes
  {
    id: "gitpulse-dark",
    name: "GitPulse 暗夜",
    subtitle: "默认 Linear 风格深石板灰",
    appearance: "dark",
    pairedId: "gitpulse-light",
    swatches: {
      sidebar: "#1a1c22",
      canvas: "#202229",
      card: "#272a33",
      accent1: "#34d399",
      accent2: "#4c9aff",
      accent3: "#f59e0b",
    },
  },
  {
    id: "github-dark",
    name: "GitHub Dark",
    subtitle: "经典 GitHub 深邃蓝黑",
    appearance: "dark",
    pairedId: "github-light",
    swatches: {
      sidebar: "#0d1117",
      canvas: "#0d1117",
      card: "#161b22",
      accent1: "#3fb950",
      accent2: "#58a6ff",
      accent3: "#d29922",
    },
  },
  {
    id: "idea-darcula",
    name: "IDEA Darcula",
    subtitle: "JetBrains 经典暖炭灰",
    appearance: "dark",
    pairedId: "idea-light",
    swatches: {
      sidebar: "#2b2b2b",
      canvas: "#2b2b2b",
      card: "#3c3f41",
      accent1: "#6a8759",
      accent2: "#6897bb",
      accent3: "#cc7832",
    },
  },
  {
    id: "dracula",
    name: "Dracula 德古拉",
    subtitle: "经典深紫极客夜",
    appearance: "dark",
    pairedId: "quiet-light",
    swatches: {
      sidebar: "#21222c",
      canvas: "#282a36",
      card: "#313444",
      accent1: "#50fa7b",
      accent2: "#bd93f9",
      accent3: "#ff79c6",
    },
  },
  {
    id: "sublime-monokai",
    name: "Sublime Monokai",
    subtitle: "Sublime Text 标志性暖炭黑",
    appearance: "dark",
    pairedId: "ayu-light",
    swatches: {
      sidebar: "#1e1f1c",
      canvas: "#272822",
      card: "#32342c",
      accent1: "#a6e22e",
      accent2: "#66d9ef",
      accent3: "#f92672",
    },
  },
  {
    id: "tokyo-night",
    name: "Tokyo Night",
    subtitle: "现代蓝紫午夜霓虹",
    appearance: "dark",
    pairedId: "tokyo-night-day",
    swatches: {
      sidebar: "#16161e",
      canvas: "#1a1b26",
      card: "#24283b",
      accent1: "#9ece6a",
      accent2: "#7aa2f7",
      accent3: "#bb9af7",
    },
  },
  {
    id: "one-dark-pro",
    name: "One Dark Pro",
    subtitle: "VS Code 经典深灰蓝",
    appearance: "dark",
    pairedId: "one-light",
    swatches: {
      sidebar: "#21252b",
      canvas: "#282c34",
      card: "#2f343f",
      accent1: "#98c379",
      accent2: "#61afef",
      accent3: "#e5c07b",
    },
  },
  {
    id: "catppuccin-mocha",
    name: "Catppuccin Mocha",
    subtitle: "柔和马卡龙深摩卡夜",
    appearance: "dark",
    pairedId: "catppuccin-latte",
    swatches: {
      sidebar: "#181825",
      canvas: "#1e1e2e",
      card: "#262639",
      accent1: "#a6e3a1",
      accent2: "#89b4fa",
      accent3: "#f9e2af",
    },
  },
  {
    id: "nord-dark",
    name: "Nord 极光暗夜",
    subtitle: "北欧冷峻冰川极光灰蓝",
    appearance: "dark",
    pairedId: "nord-light",
    swatches: {
      sidebar: "#272c36",
      canvas: "#2e3440",
      card: "#3b4252",
      accent1: "#a3be8c",
      accent2: "#88c0d0",
      accent3: "#ebcb8b",
    },
  },
  {
    id: "gruvbox-dark",
    name: "Gruvbox Dark",
    subtitle: "经典复古暖棕护眼暗色",
    appearance: "dark",
    pairedId: "gruvbox-light",
    swatches: {
      sidebar: "#1d2021",
      canvas: "#282828",
      card: "#32302f",
      accent1: "#b8bb26",
      accent2: "#83a598",
      accent3: "#fabd2f",
    },
  },
  {
    id: "solarized-dark",
    name: "Solarized Dark",
    subtitle: "经典深青蓝护眼低疲劳暗色",
    appearance: "dark",
    pairedId: "solarized-light",
    swatches: {
      sidebar: "#00212b",
      canvas: "#002b36",
      card: "#073642",
      accent1: "#2aa198",
      accent2: "#268bd2",
      accent3: "#b58900",
    },
  },
  {
    id: "rose-pine",
    name: "Rosé Pine",
    subtitle: "低饱和松木玫瑰幽雅暗夜",
    appearance: "dark",
    pairedId: "rose-pine-dawn",
    swatches: {
      sidebar: "#191724",
      canvas: "#1f1d2e",
      card: "#26233a",
      accent1: "#9ccfd8",
      accent2: "#c4a7e7",
      accent3: "#f6c177",
    },
  },
  {
    id: "kanagawa-wave",
    name: "Kanagawa 浮世绘",
    subtitle: "葛饰北斋浪花深靛暖炭夜",
    appearance: "dark",
    pairedId: "kanagawa-lotus",
    swatches: {
      sidebar: "#16161d",
      canvas: "#1f1f28",
      card: "#2a2a37",
      accent1: "#98bb6c",
      accent2: "#7e9cd8",
      accent3: "#e6c384",
    },
  },
  {
    id: "everforest-dark",
    name: "Everforest 暮林",
    subtitle: "柔和苔藓绿低蓝光护眼深色",
    appearance: "dark",
    pairedId: "everforest-light",
    swatches: {
      sidebar: "#272e33",
      canvas: "#2d353b",
      card: "#343f44",
      accent1: "#a7c080",
      accent2: "#7fbbb3",
      accent3: "#dbbc7f",
    },
  },
  {
    id: "night-owl",
    name: "Night Owl 夜枭",
    subtitle: "深海夜航高辨识蓝青暗色",
    appearance: "dark",
    pairedId: "night-owl-light",
    swatches: {
      sidebar: "#01111d",
      canvas: "#011627",
      card: "#0b253a",
      accent1: "#22da6e",
      accent2: "#82aaff",
      accent3: "#ecc48d",
    },
  },
  {
    id: "ayu-mirage",
    name: "Ayu Mirage 幻影",
    subtitle: "现代轻盈深蓝灰与琥珀点缀",
    appearance: "dark",
    pairedId: "ayu-light",
    swatches: {
      sidebar: "#1a1f29",
      canvas: "#1f2430",
      card: "#252b38",
      accent1: "#bae67e",
      accent2: "#73d0ff",
      accent3: "#ffcc66",
    },
  },
  {
    id: "material-ocean",
    name: "Material Ocean",
    subtitle: "极深海洋高对比 Material 暗夜",
    appearance: "dark",
    pairedId: "material-lighter",
    swatches: {
      sidebar: "#090b10",
      canvas: "#0f111a",
      card: "#181c2a",
      accent1: "#c3e88d",
      accent2: "#82aaff",
      accent3: "#ffcb6b",
    },
  },
  {
    id: "catppuccin-macchiato",
    name: "Catppuccin Macchiato",
    subtitle: "浓郁玛奇朵柔和靛蓝深色",
    appearance: "dark",
    pairedId: "iceberg-light",
    swatches: {
      sidebar: "#1e2030",
      canvas: "#24273a",
      card: "#2c3047",
      accent1: "#a6da95",
      accent2: "#8aadf4",
      accent3: "#eed49f",
    },
  },
  {
    id: "vesper-dark",
    name: "Vesper 暮光琥珀",
    subtitle: "极简纯黑底与温暖薄荷琥珀",
    appearance: "dark",
    pairedId: "flexoki-light",
    swatches: {
      sidebar: "#101010",
      canvas: "#141414",
      card: "#1c1c1c",
      accent1: "#99ffe4",
      accent2: "#a0a0a0",
      accent3: "#ffc799",
    },
  },
  {
    id: "synthwave-84",
    name: "SynthWave '84",
    subtitle: "复古赛博霓虹紫红午夜",
    appearance: "dark",
    pairedId: "blossom-light",
    swatches: {
      sidebar: "#201730",
      canvas: "#262335",
      card: "#2f2a42",
      accent1: "#72f1b8",
      accent2: "#36f9f6",
      accent3: "#fede5d",
    },
  },

  // 20 Light Themes
  {
    id: "gitpulse-light",
    name: "GitPulse 晨曦",
    subtitle: "原生 macOS 极简冷白",
    appearance: "light",
    pairedId: "gitpulse-dark",
    swatches: {
      sidebar: "#f1f3f6",
      canvas: "#fcfcfd",
      card: "#ffffff",
      accent1: "#10b981",
      accent2: "#2563eb",
      accent3: "#d97706",
    },
  },
  {
    id: "github-light",
    name: "GitHub Light",
    subtitle: "经典 GitHub 清爽纯白",
    appearance: "light",
    pairedId: "github-dark",
    swatches: {
      sidebar: "#f6f8fa",
      canvas: "#ffffff",
      card: "#ffffff",
      accent1: "#1a7f37",
      accent2: "#0969da",
      accent3: "#9a6700",
    },
  },
  {
    id: "idea-light",
    name: "IDEA IntelliJ Light",
    subtitle: "JetBrains 经典浅灰工作台",
    appearance: "light",
    pairedId: "idea-darcula",
    swatches: {
      sidebar: "#ebecf0",
      canvas: "#f7f8fa",
      card: "#ffffff",
      accent1: "#208a3c",
      accent2: "#3574f0",
      accent3: "#c27d0e",
    },
  },
  {
    id: "solarized-light",
    name: "Solarized Light",
    subtitle: "经典羊皮纸护眼暖白",
    appearance: "light",
    pairedId: "solarized-dark",
    swatches: {
      sidebar: "#eee8d5",
      canvas: "#fdf6e3",
      card: "#fffdf6",
      accent1: "#2aa198",
      accent2: "#268bd2",
      accent3: "#b58900",
    },
  },
  {
    id: "one-light",
    name: "Atom One Light",
    subtitle: "清爽中性浅灰开发工作台",
    appearance: "light",
    pairedId: "one-dark-pro",
    swatches: {
      sidebar: "#eaeaea",
      canvas: "#fafafa",
      card: "#ffffff",
      accent1: "#50a14f",
      accent2: "#4078f2",
      accent3: "#c18401",
    },
  },
  {
    id: "catppuccin-latte",
    name: "Catppuccin Latte",
    subtitle: "柔和拿铁清爽粉彩浅色",
    appearance: "light",
    pairedId: "catppuccin-mocha",
    swatches: {
      sidebar: "#e6e9ef",
      canvas: "#eff1f5",
      card: "#fafbfe",
      accent1: "#40a02b",
      accent2: "#1e66f5",
      accent3: "#df8e1d",
    },
  },
  {
    id: "tokyo-night-day",
    name: "Tokyo Night Day",
    subtitle: "东京晴日清透冷蓝白",
    appearance: "light",
    pairedId: "tokyo-night",
    swatches: {
      sidebar: "#d5d6db",
      canvas: "#e1e2e7",
      card: "#eef0f5",
      accent1: "#587539",
      accent2: "#2e7de9",
      accent3: "#8c6c3e",
    },
  },
  {
    id: "nord-light",
    name: "Nord Snow Storm",
    subtitle: "北欧雪暴清冽冰蓝浅灰",
    appearance: "light",
    pairedId: "nord-dark",
    swatches: {
      sidebar: "#e5e9f0",
      canvas: "#eceff4",
      card: "#f7f9fc",
      accent1: "#4f8a5b",
      accent2: "#5e81ac",
      accent3: "#b8842d",
    },
  },
  {
    id: "gruvbox-light",
    name: "Gruvbox Light",
    subtitle: "复古暖米黄高对比护眼纸张",
    appearance: "light",
    pairedId: "gruvbox-dark",
    swatches: {
      sidebar: "#ebdbb2",
      canvas: "#fbf1c7",
      card: "#fdf6dc",
      accent1: "#79740e",
      accent2: "#076678",
      accent3: "#b57614",
    },
  },
  {
    id: "rose-pine-dawn",
    name: "Rosé Pine Dawn",
    subtitle: "低饱和松木晨露暖雅浅色",
    appearance: "light",
    pairedId: "rose-pine",
    swatches: {
      sidebar: "#f2e9e1",
      canvas: "#faf4ed",
      card: "#fffaf3",
      accent1: "#286983",
      accent2: "#907aa9",
      accent3: "#ea9d34",
    },
  },
  {
    id: "everforest-light",
    name: "Everforest 晨林",
    subtitle: "淡雅羊皮纸与自然青苔护眼浅色",
    appearance: "light",
    pairedId: "everforest-dark",
    swatches: {
      sidebar: "#efebd4",
      canvas: "#fdf6e3",
      card: "#fffbf0",
      accent1: "#8da101",
      accent2: "#3a94c5",
      accent3: "#dfa000",
    },
  },
  {
    id: "kanagawa-lotus",
    name: "Kanagawa 莲纸",
    subtitle: "和风浮世绘宣纸暖白浅色",
    appearance: "light",
    pairedId: "kanagawa-wave",
    swatches: {
      sidebar: "#e7dba0",
      canvas: "#f2ecbc",
      card: "#faf5d7",
      accent1: "#6f894e",
      accent2: "#4d699b",
      accent3: "#de9800",
    },
  },
  {
    id: "ayu-light",
    name: "Ayu Light 晴空",
    subtitle: "明快清爽极简纯白与暖橘点缀",
    appearance: "light",
    pairedId: "ayu-mirage",
    swatches: {
      sidebar: "#f3f4f5",
      canvas: "#fafafa",
      card: "#ffffff",
      accent1: "#6cbf43",
      accent2: "#399ee6",
      accent3: "#f2ae49",
    },
  },
  {
    id: "night-owl-light",
    name: "Night Owl Light",
    subtitle: "通透明净蓝白高对比浅色",
    appearance: "light",
    pairedId: "night-owl",
    swatches: {
      sidebar: "#f0f0f0",
      canvas: "#fbfbfb",
      card: "#ffffff",
      accent1: "#2aa298",
      accent2: "#4876d6",
      accent3: "#c96765",
    },
  },
  {
    id: "material-lighter",
    name: "Material Lighter",
    subtitle: "经典 Material 柔和冷白",
    appearance: "light",
    pairedId: "material-ocean",
    swatches: {
      sidebar: "#eef0f2",
      canvas: "#fafafa",
      card: "#ffffff",
      accent1: "#91b859",
      accent2: "#6182b8",
      accent3: "#f6a434",
    },
  },
  {
    id: "github-soft-light",
    name: "GitHub 柔灰浅色",
    subtitle: "防刺眼柔和中灰白工作台",
    appearance: "light",
    pairedId: "github-dark",
    swatches: {
      sidebar: "#eaedf1",
      canvas: "#f3f5f8",
      card: "#fbfcfd",
      accent1: "#1a7f37",
      accent2: "#0969da",
      accent3: "#9a6700",
    },
  },
  {
    id: "quiet-light",
    name: "Quiet Light 静谧紫白",
    subtitle: "经典淡薰衣草极简浅色",
    appearance: "light",
    pairedId: "dracula",
    swatches: {
      sidebar: "#edeaf2",
      canvas: "#f5f5f5",
      card: "#ffffff",
      accent1: "#448c27",
      accent2: "#7a3e9d",
      accent3: "#aa3731",
    },
  },
  {
    id: "flexoki-light",
    name: "Flexoki 纸墨",
    subtitle: "纸质书卷暖白高对比护眼",
    appearance: "light",
    pairedId: "vesper-dark",
    swatches: {
      sidebar: "#f2f0e5",
      canvas: "#fffcf0",
      card: "#ffffff",
      accent1: "#66800b",
      accent2: "#205ea6",
      accent3: "#ad8301",
    },
  },
  {
    id: "blossom-light",
    name: "Sakura 樱雪浅色",
    subtitle: "柔雾樱花微粉清雅明亮风",
    appearance: "light",
    pairedId: "synthwave-84",
    swatches: {
      sidebar: "#f6edf2",
      canvas: "#fdf8fa",
      card: "#ffffff",
      accent1: "#2f855a",
      accent2: "#805ad5",
      accent3: "#d53f8c",
    },
  },
  {
    id: "iceberg-light",
    name: "Iceberg 冰川浅蓝",
    subtitle: "凛冽通透冰蓝低噪专业浅色",
    appearance: "light",
    pairedId: "catppuccin-macchiato",
    swatches: {
      sidebar: "#dfe3ed",
      canvas: "#e8e9ec",
      card: "#f5f6f9",
      accent1: "#668e3d",
      accent2: "#2d539e",
      accent3: "#c57339",
    },
  },
]

export const DARK_THEME_PRESETS: ThemePresetMeta[] = THEME_PRESETS.filter(
  (p) => p.appearance === 'dark'
)

export const LIGHT_THEME_PRESETS: ThemePresetMeta[] = THEME_PRESETS.filter(
  (p) => p.appearance === 'light'
)

export function isValidThemePresetId(id?: string | null): id is string {
  if (!id) return false
  return THEME_PRESETS.some((p) => p.id === id)
}

export function getDefaultPresetId(appearance: ThemeAppearance): string {
  return appearance === 'dark' ? DEFAULT_DARK_PRESET_ID : DEFAULT_LIGHT_PRESET_ID
}

export function findThemePreset(
  id?: string | null,
  fallbackAppearance: ThemeAppearance = 'dark'
): ThemePresetMeta {
  if (id) {
    const matched = THEME_PRESETS.find((p) => p.id === id)
    if (matched) return matched
  }
  const fallbackId = getDefaultPresetId(fallbackAppearance)
  return THEME_PRESETS.find((p) => p.id === fallbackId) ?? THEME_PRESETS[0]
}

export function resolvePresetForAppearance(
  appearance: ThemeAppearance,
  currentPresetId?: string | null,
  darkPresetId?: string | null,
  lightPresetId?: string | null
): ThemePresetMeta {
  if (isValidThemePresetId(currentPresetId)) {
    const current = findThemePreset(currentPresetId, appearance)
    if (current.appearance === appearance) {
      return current
    }
  }

  const rememberedId = appearance === 'dark' ? darkPresetId : lightPresetId
  if (isValidThemePresetId(rememberedId)) {
    const remembered = findThemePreset(rememberedId, appearance)
    if (remembered.appearance === appearance) {
      return remembered
    }
  }

  if (isValidThemePresetId(currentPresetId)) {
    const current = findThemePreset(currentPresetId, appearance)
    const paired = findThemePreset(current.pairedId, appearance)
    if (paired.appearance === appearance) {
      return paired
    }
  }

  return findThemePreset(getDefaultPresetId(appearance), appearance)
}
