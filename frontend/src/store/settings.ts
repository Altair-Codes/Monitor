import { defineStore } from 'pinia'
import { runThemeTransition } from '../utils/themeTransition'

export type DashboardViewMode = 'cards' | 'list' | 'cockpit'
export type ThemeMode = 'light' | 'dark' | 'system'
export type ResolvedTheme = 'light' | 'dark'

export interface GlobalSettingsState {
  hideSensitive: boolean
  groupByCategory: boolean
  dashboardViewMode: DashboardViewMode
  themeMode: ThemeMode
  resolvedTheme: ResolvedTheme
}

const SETTINGS_STORAGE_KEY = 'MONITOR_GLOBAL_SETTINGS'
const LEGACY_VIEW_MODE_KEY = 'MONITOR_DASHBOARD_VIEW_MODE'

let systemMediaQuery: MediaQueryList | null = null
let themeWatcherBound = false

function detectSystemTheme(): ResolvedTheme {
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
  }
  return 'light'
}

export function resolveThemeMode(mode: ThemeMode): ResolvedTheme {
  if (mode === 'light' || mode === 'dark') return mode
  return detectSystemTheme()
}

export function applyThemeToDOM(mode: ThemeMode): ResolvedTheme {
  const resolved = resolveThemeMode(mode)
  if (typeof document !== 'undefined') {
    const root = document.documentElement
    root.classList.toggle('dark', resolved === 'dark')
    root.dataset.theme = resolved
    root.dataset.themeMode = mode
    root.style.colorScheme = resolved
  }
  if (typeof window !== 'undefined') {
    const desktop = (window as any).__MONITOR_DESKTOP__
    if (desktop && typeof desktop.setAppearance === 'function') {
      try {
        desktop.setAppearance(mode, resolved)
      } catch {
        // 忽略旧版桌面外壳不支持的调用
      }
    }
  }
  return resolved
}

function loadInitialSettings(): GlobalSettingsState {
  let dashboardViewMode: DashboardViewMode = 'cards'
  const legacyMode = localStorage.getItem(LEGACY_VIEW_MODE_KEY)
  if (legacyMode === 'cards' || legacyMode === 'list' || legacyMode === 'cockpit') {
    dashboardViewMode = legacyMode
  }

  const defaults: GlobalSettingsState = {
    hideSensitive: false,
    groupByCategory: true,
    dashboardViewMode,
    themeMode: 'system',
    resolvedTheme: resolveThemeMode('system')
  }

  try {
    const raw = localStorage.getItem(SETTINGS_STORAGE_KEY)
    if (!raw) return defaults
    const parsed = JSON.parse(raw)
    const themeMode: ThemeMode =
      parsed.themeMode === 'light' || parsed.themeMode === 'dark' || parsed.themeMode === 'system'
        ? parsed.themeMode
        : 'system'
    return {
      hideSensitive: Boolean(parsed.hideSensitive),
      groupByCategory: parsed.groupByCategory === undefined ? true : Boolean(parsed.groupByCategory),
      dashboardViewMode:
        parsed.dashboardViewMode === 'cards' ||
        parsed.dashboardViewMode === 'list' ||
        parsed.dashboardViewMode === 'cockpit'
          ? parsed.dashboardViewMode
          : defaults.dashboardViewMode,
      themeMode,
      resolvedTheme: resolveThemeMode(themeMode)
    }
  } catch {
    return defaults
  }
}

export const useSettingsStore = defineStore('settings', {
  state: (): GlobalSettingsState => loadInitialSettings(),

  actions: {
    persist() {
      localStorage.setItem(
        SETTINGS_STORAGE_KEY,
        JSON.stringify({
          hideSensitive: this.hideSensitive,
          groupByCategory: this.groupByCategory,
          dashboardViewMode: this.dashboardViewMode,
          themeMode: this.themeMode
        })
      )
      localStorage.setItem(LEGACY_VIEW_MODE_KEY, this.dashboardViewMode)
    },

    initThemeSync() {
      this.resolvedTheme = applyThemeToDOM(this.themeMode)
      if (themeWatcherBound || typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        return
      }
      themeWatcherBound = true
      systemMediaQuery = window.matchMedia('(prefers-color-scheme: dark)')
      const handleChange = () => {
        if (this.themeMode === 'system') {
          const prevResolved = this.resolvedTheme
          const nextResolved = resolveThemeMode('system')
          runThemeTransition(
            () => {
              this.resolvedTheme = applyThemeToDOM('system')
            },
            {
              animate: prevResolved !== nextResolved,
              direction: nextResolved === 'dark' ? 'to-dark' : 'to-light'
            }
          )
        }
      }
      if (typeof systemMediaQuery.addEventListener === 'function') {
        systemMediaQuery.addEventListener('change', handleChange)
      } else if (typeof (systemMediaQuery as any).addListener === 'function') {
        ;(systemMediaQuery as any).addListener(handleChange)
      }
    },

    setThemeMode(mode: ThemeMode) {
      const prevResolved = this.resolvedTheme
      const nextResolved = resolveThemeMode(mode)
      this.themeMode = mode
      runThemeTransition(
        () => {
          this.resolvedTheme = applyThemeToDOM(mode)
        },
        {
          animate: prevResolved !== nextResolved,
          direction: nextResolved === 'dark' ? 'to-dark' : 'to-light'
        }
      )
      this.persist()
    },

    toggleHideSensitive() {
      this.hideSensitive = !this.hideSensitive
      this.persist()
    },

    setHideSensitive(val: boolean) {
      this.hideSensitive = val
      this.persist()
    },

    toggleGroupByCategory() {
      this.groupByCategory = !this.groupByCategory
      this.persist()
    },

    setGroupByCategory(val: boolean) {
      this.groupByCategory = val
      this.persist()
    },

    setDashboardViewMode(mode: DashboardViewMode) {
      this.dashboardViewMode = mode
      this.persist()
    },

    applyImportedSettings(partial?: Partial<GlobalSettingsState>) {
      if (!partial) return
      if (typeof partial.hideSensitive === 'boolean') {
        this.hideSensitive = partial.hideSensitive
      }
      if (typeof partial.groupByCategory === 'boolean') {
        this.groupByCategory = partial.groupByCategory
      }
      if (
        partial.dashboardViewMode === 'cards' ||
        partial.dashboardViewMode === 'list' ||
        partial.dashboardViewMode === 'cockpit'
      ) {
        this.dashboardViewMode = partial.dashboardViewMode
      }
      if (
        partial.themeMode === 'light' ||
        partial.themeMode === 'dark' ||
        partial.themeMode === 'system'
      ) {
        this.themeMode = partial.themeMode
        this.resolvedTheme = applyThemeToDOM(this.themeMode)
      }
      this.persist()
    },

    // ---- 全局敏感信息脱敏渲染器（开启隐私模式后全界面即时隐藏 IP/域名/账户/路径）----
    maskHost(host?: string, port?: number | string): string {
      if (!this.hideSensitive) {
        if (port !== undefined && port !== null && port !== '') {
          return `${host || '-'}:${port}`
        }
        return host || '-'
      }
      if (port !== undefined && port !== null && port !== '') {
        return '•••.•••.•••.•••:••'
      }
      return '•••.•••.•••.•••'
    },

    maskUser(user?: string): string {
      if (!this.hideSensitive) return user || '-'
      return '••••'
    },

    maskImage(image?: string): string {
      const val = (image || '').trim()
      if (!this.hideSensitive || !val) return val || '-'
      // 保留最后一层服务名与版本标签，隐藏内部仓库域名与组织前缀
      const slashIdx = val.lastIndexOf('/')
      if (slashIdx <= 0) return val
      return `•••/${val.slice(slashIdx + 1)}`
    },

    maskRepo(repo?: string): string {
      const val = (repo || '').trim()
      if (!this.hideSensitive || !val) return val || '-'
      if (val === '<none>') return val
      const slashIdx = val.lastIndexOf('/')
      if (slashIdx <= 0) return val
      return `•••/${val.slice(slashIdx + 1)}`
    },

    maskPath(p?: string): string {
      const val = (p || '').trim()
      if (!this.hideSensitive || !val) return val || '-'
      const slashIdx = val.lastIndexOf('/')
      if (slashIdx <= 0) return '•••'
      const tail = val.slice(slashIdx + 1)
      return tail ? `•••/${tail}` : '•••'
    },

    maskNetworkAddr(addr?: string): string {
      const val = (addr || '').trim()
      if (!this.hideSensitive || !val) return val || '-'
      return '•••.•••.•••.•••'
    },

    maskPorts(ports?: string): string {
      const val = (ports || '').trim()
      if (!this.hideSensitive || !val) return val || '-'
      // 把 IPv4 地址（如 0.0.0.0、172.18.x.x）替换为 •••.•••，保留端口号方便排查端口冲突
      return val.replace(/\b\d{1,3}(?:\.\d{1,3}){3}\b/g, '•••.•••.•••.•••')
    }
  }
})
