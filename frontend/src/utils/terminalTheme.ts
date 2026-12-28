import type { ITheme } from 'xterm'

export type TerminalThemeId = 'vivid-dark' | 'tokyo-night' | 'crisp-light'

export interface TerminalThemePreset {
  id: TerminalThemeId
  label: string
  shellBg: string
  toolbarBg: string
  borderColor: string
  titleColor: string
  mutedColor: string
  theme: ITheme
}

export const TERMINAL_THEMES: Record<TerminalThemeId, TerminalThemePreset> = {
  'vivid-dark': {
    id: 'vivid-dark',
    label: '极客炫彩 (深色)',
    shellBg: '#131722',
    toolbarBg: '#1b2232',
    borderColor: '#2b354b',
    titleColor: '#e2e8f0',
    mutedColor: '#94a3b8',
    theme: {
      background: '#131722',
      foreground: '#e6edf3',
      cursor: '#60a5fa',
      cursorAccent: '#131722',
      selectionBackground: 'rgba(88, 166, 255, 0.32)',
      black: '#484f58',
      red: '#ff7b72',
      green: '#56d364',
      yellow: '#e3b341',
      blue: '#58a6ff',
      magenta: '#d2a8ff',
      cyan: '#39c5cf',
      white: '#d0d7de',
      brightBlack: '#6e7681',
      brightRed: '#ffa198',
      brightGreen: '#7ee787',
      brightYellow: '#f2cc60',
      brightBlue: '#79c0ff',
      brightMagenta: '#e2c5ff',
      brightCyan: '#56d4dd',
      brightWhite: '#ffffff'
    }
  },
  'tokyo-night': {
    id: 'tokyo-night',
    label: '午夜蓝调',
    shellBg: '#1a1b26',
    toolbarBg: '#24283b',
    borderColor: '#333b56',
    titleColor: '#c0caf5',
    mutedColor: '#7aa2f7',
    theme: {
      background: '#1a1b26',
      foreground: '#c0caf5',
      cursor: '#7aa2f7',
      cursorAccent: '#1a1b26',
      selectionBackground: 'rgba(122, 162, 247, 0.3)',
      black: '#414868',
      red: '#f7768e',
      green: '#9ece6a',
      yellow: '#e0af68',
      blue: '#7aa2f7',
      magenta: '#bb9af7',
      cyan: '#7dcfff',
      white: '#c0caf5',
      brightBlack: '#565f89',
      brightRed: '#ff899d',
      brightGreen: '#b9f27c',
      brightYellow: '#ff9e64',
      brightBlue: '#89b4fa',
      brightMagenta: '#c7a9ff',
      brightCyan: '#89ddff',
      brightWhite: '#ffffff'
    }
  },
  'crisp-light': {
    id: 'crisp-light',
    label: '明亮浅色 (白底蓝字)',
    shellBg: '#ffffff',
    toolbarBg: '#f1f5f9',
    borderColor: '#cbd5e1',
    titleColor: '#0f172a',
    mutedColor: '#475569',
    theme: {
      background: '#ffffff',
      foreground: '#1e293b',
      cursor: '#2563eb',
      cursorAccent: '#ffffff',
      selectionBackground: 'rgba(37, 99, 235, 0.18)',
      black: '#1e293b',
      red: '#dc2626',
      green: '#15803d',
      yellow: '#b45309',
      blue: '#1d4ed8',
      magenta: '#7e22ce',
      cyan: '#0e7490',
      white: '#64748b',
      brightBlack: '#475569',
      brightRed: '#ef4444',
      brightGreen: '#16a34a',
      brightYellow: '#d97706',
      brightBlue: '#2563eb',
      brightMagenta: '#9333ea',
      brightCyan: '#0891b2',
      brightWhite: '#0f172a'
    }
  }
}

const STORAGE_THEME_KEY = 'monitor_terminal_theme_v1'
const STORAGE_FONT_KEY = 'monitor_terminal_fontsize_v1'
const STORAGE_AUTO_COLOR_KEY = 'monitor_terminal_auto_color_v1'
const STORAGE_BG_KEEP_MINUTES_KEY = 'monitor_terminal_bg_keep_minutes_v1'
const STORAGE_SIDEBAR_OPEN_KEY = 'monitor_terminal_sidebar_open_v1'
const STORAGE_SIDEBAR_WIDTH_KEY = 'monitor_terminal_sidebar_width_v1'
const STORAGE_AUTO_WRAP_KEY = 'monitor_terminal_auto_wrap_v1'

export const TERMINAL_BG_KEEP_OPTIONS = [3, 5, 10, 15, 30] as const
export const DEFAULT_TERMINAL_BG_KEEP_MINUTES = 5
export const DEFAULT_TERMINAL_SIDEBAR_WIDTH = 340
export const MIN_TERMINAL_SIDEBAR_WIDTH = 260
export const MAX_TERMINAL_SIDEBAR_WIDTH = 560

export function loadSavedTerminalTheme(): TerminalThemeId {
  try {
    const val = localStorage.getItem(STORAGE_THEME_KEY) as TerminalThemeId | null
    if (val && val in TERMINAL_THEMES) return val
  } catch {
    // 忽略本地存储读取异常
  }
  return 'vivid-dark'
}

export function saveTerminalTheme(id: TerminalThemeId): void {
  try {
    localStorage.setItem(STORAGE_THEME_KEY, id)
  } catch {
    // 忽略存储写入异常
  }
}

export function loadSavedTerminalFontSize(): number {
  try {
    const num = Number(localStorage.getItem(STORAGE_FONT_KEY))
    if (Number.isFinite(num) && num >= 12 && num <= 20) return num
  } catch {
    // 忽略存储异常
  }
  return 14
}

export function saveTerminalFontSize(size: number): void {
  try {
    localStorage.setItem(STORAGE_FONT_KEY, String(size))
  } catch {
    // 忽略存储异常
  }
}

// 默认开启（更新升级后默认自动启用彩色命令，仅在用户显式关闭并记忆时返回 false）
export function loadSavedTerminalAutoColor(): boolean {
  try {
    const val = localStorage.getItem(STORAGE_AUTO_COLOR_KEY)
    if (val === 'false' || val === '0') return false
  } catch {
    // 忽略存储读取异常
  }
  return true
}

export function saveTerminalAutoColor(enabled: boolean): void {
  try {
    localStorage.setItem(STORAGE_AUTO_COLOR_KEY, enabled ? 'true' : 'false')
  } catch {
    // 忽略存储写入异常
  }
}

export function loadSavedTerminalBgKeepMinutes(): number {
  try {
    const num = Number(localStorage.getItem(STORAGE_BG_KEEP_MINUTES_KEY))
    if ((TERMINAL_BG_KEEP_OPTIONS as readonly number[]).includes(num)) {
      return num
    }
  } catch {
    // 忽略存储读取异常
  }
  return DEFAULT_TERMINAL_BG_KEEP_MINUTES
}

export function saveTerminalBgKeepMinutes(minutes: number): void {
  try {
    localStorage.setItem(STORAGE_BG_KEEP_MINUTES_KEY, String(minutes))
  } catch {
    // 忽略存储写入异常
  }
}

export function loadSavedTerminalSidebarOpen(): boolean {
  try {
    const val = localStorage.getItem(STORAGE_SIDEBAR_OPEN_KEY)
    if (val === 'false' || val === '0') return false
    if (val === 'true' || val === '1') return true
  } catch {
    // 忽略存储读取异常
  }
  return true
}

export function saveTerminalSidebarOpen(open: boolean): void {
  try {
    localStorage.setItem(STORAGE_SIDEBAR_OPEN_KEY, open ? 'true' : 'false')
  } catch {
    // 忽略存储写入异常
  }
}

export function loadSavedTerminalSidebarWidth(): number {
  try {
    const num = Number(localStorage.getItem(STORAGE_SIDEBAR_WIDTH_KEY))
    if (
      Number.isFinite(num) &&
      num >= MIN_TERMINAL_SIDEBAR_WIDTH &&
      num <= MAX_TERMINAL_SIDEBAR_WIDTH
    ) {
      return Math.round(num)
    }
  } catch {
    // 忽略存储读取异常
  }
  return DEFAULT_TERMINAL_SIDEBAR_WIDTH
}

export function saveTerminalSidebarWidth(width: number): void {
  try {
    const clamped = Math.max(
      MIN_TERMINAL_SIDEBAR_WIDTH,
      Math.min(MAX_TERMINAL_SIDEBAR_WIDTH, Math.round(width))
    )
    localStorage.setItem(STORAGE_SIDEBAR_WIDTH_KEY, String(clamped))
  } catch {
    // 忽略存储写入异常
  }
}

export function loadSavedTerminalAutoWrap(): boolean {
  try {
    const val = localStorage.getItem(STORAGE_AUTO_WRAP_KEY)
    if (val === 'false' || val === '0') return false
  } catch {
    // 忽略存储读取异常
  }
  return true
}

export function saveTerminalAutoWrap(enabled: boolean): void {
  try {
    localStorage.setItem(STORAGE_AUTO_WRAP_KEY, enabled ? 'true' : 'false')
  } catch {
    // 忽略存储写入异常
  }
}

export function resolveUserHomeDir(username?: string): string {
  const clean = (username || '').trim()
  if (!clean) return '/'
  if (clean === 'root') return '/root'
  return `/home/${clean}`
}

export function normalizePosixPath(rawPath: string): string {
  const trimmed = rawPath.trim()
  if (!trimmed) return '/'
  const collapsed = trimmed.replace(/\/{2,}/g, '/')
  if (collapsed.length > 1 && collapsed.endsWith('/')) {
    return collapsed.slice(0, -1)
  }
  return collapsed.startsWith('/') ? collapsed : `/${collapsed}`
}

export function quotePosixShellArg(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`
}

// 从终端输出流（OSC 7 序列或常见 Shell 提示符）提取当前绝对工作目录
export function extractTerminalCwd(chunk: string, fallbackHomeDir: string): string | null {
  if (!chunk) return null

  // 1. 优先识别标准 OSC 7 (file://host/path)
  const osc7Regex = /\x1b\]7;file:\/\/[^/\x07\x1b]*(\/[^\x07\x1b]*)(?:\x07|\x1b\\)/g
  let oscMatch: RegExpExecArray | null = null
  let lastOscPath: string | null = null
  while ((oscMatch = osc7Regex.exec(chunk)) !== null) {
    try {
      lastOscPath = normalizePosixPath(decodeURIComponent(oscMatch[1]))
    } catch {
      lastOscPath = normalizePosixPath(oscMatch[1])
    }
  }
  if (lastOscPath) {
    return lastOscPath
  }

  // 2. 剥离 ANSI 转义序列后解析最后一行常见提示符 (如 root@host:/var/log# / ubuntu@host:~/app$)
  const cleaned = chunk
    .replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g, '')
    .replace(/\x1b\[[0-9;?]*[ -/]*[@-~]/g, '')
    .replace(/\x1b[@-Z\\-_]/g, '')
    .replace(/\r/g, '')

  const lines = cleaned.split('\n')
  for (let i = lines.length - 1; i >= 0; i--) {
    const line = lines[i].trim()
    if (!line) continue

    const promptMatch = line.match(
      /^(?:\([^)]+\)\s*)?([A-Za-z0-9._-]+)@[A-Za-z0-9._-]+:(~(?:\/[^\r\n#$%>]*)?|\/[^\r\n#$%>]*)\s*[#$%>]\s*$/
    )
    if (!promptMatch) {
      return null
    }
    const promptUser = promptMatch[1]
    const rawDir = promptMatch[2].trim()
    if (rawDir === '~' || rawDir.startsWith('~/')) {
      const home = promptUser === 'root'
        ? '/root'
        : (promptUser ? `/home/${promptUser}` : (fallbackHomeDir || '/'))
      const suffix = rawDir === '~' ? '' : rawDir.slice(1)
      return normalizePosixPath(`${home}${suffix}`)
    }
    if (rawDir.startsWith('/')) {
      return normalizePosixPath(rawDir)
    }
    return null
  }
  return null
}

// 兼容极简系统/容器未默认开启 ls 彩色与彩色提示符时的自动/手动着色命令（前置空格兼容 bash 忽略历史记录）
export const ENABLE_SHELL_COLORS_SNIPPET =
  " shopt -s checkwinsize 2>/dev/null; export CLICOLOR=1; alias ls='ls --color=auto' ll='ls -la --color=auto' grep='grep --color=auto'; export PS1='\\[\\e[1;36m\\]\\u\\[\\e[0m\\]@\\[\\e[1;32m\\]\\h\\[\\e[0m\\]:\\[\\e[1;34m\\]\\w\\[\\e[0m\\]\\$ '\n"
