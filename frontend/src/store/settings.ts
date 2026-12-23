import { defineStore } from 'pinia'
import { runThemeTransition, type ThemeTransitionDirection } from '../utils/themeTransition'
import {
  type ThemePresetMeta,
  findThemePreset,
  getDefaultPresetId,
  isValidThemePresetId,
  resolvePresetForAppearance
} from '../utils/themePresets'

export type DashboardViewMode = 'cards' | 'list' | 'cockpit'
export type ThemeMode = 'light' | 'dark' | 'system'
export type ResolvedTheme = 'light' | 'dark'

export interface GlobalSettingsState {
  hideSensitive: boolean
  groupByCategory: boolean
  dashboardViewMode: DashboardViewMode
  themeMode: ThemeMode
  resolvedTheme: ResolvedTheme
  themePreset: string
  darkPresetId: string | null
  lightPresetId: string | null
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

export function applyThemeToDOM(
  mode: ThemeMode,
  presetId?: string | null
): { resolved: ResolvedTheme; preset: ThemePresetMeta } {
  const resolved = resolveThemeMode(mode)
  const candidate = isValidThemePresetId(presetId) ? findThemePreset(presetId, resolved) : null
  const preset =
    candidate && candidate.appearance === resolved
      ? candidate
      : findThemePreset(getDefaultPresetId(resolved), resolved)

  if (typeof document !== 'undefined') {
    const root = document.documentElement
    root.classList.toggle('dark', resolved === 'dark')
    root.dataset.theme = resolved
    root.dataset.themePreset = preset.id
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
  return { resolved, preset }
}

function normalizeRememberedPreset(id: unknown, appearance: ResolvedTheme): string | null {
  if (typeof id !== 'string' || !isValidThemePresetId(id)) return null
  const meta = findThemePreset(id, appearance)
  return meta.appearance === appearance ? meta.id : null
}

function loadInitialSettings(): GlobalSettingsState {
  let dashboardViewMode: DashboardViewMode = 'cards'
  const legacyMode = localStorage.getItem(LEGACY_VIEW_MODE_KEY)
  if (legacyMode === 'cards' || legacyMode === 'list' || legacyMode === 'cockpit') {
    dashboardViewMode = legacyMode
  }

  const initialResolved = resolveThemeMode('system')
  const defaults: GlobalSettingsState = {
    hideSensitive: false,
    groupByCategory: true,
    dashboardViewMode,
    themeMode: 'system',
    resolvedTheme: initialResolved,
    themePreset: getDefaultPresetId(initialResolved),
    darkPresetId: null,
    lightPresetId: null
  }

  try {
    const raw = localStorage.getItem(SETTINGS_STORAGE_KEY)
    if (!raw) return defaults
    const parsed = JSON.parse(raw)
    const themeMode: ThemeMode =
      parsed.themeMode === 'light' || parsed.themeMode === 'dark' || parsed.themeMode === 'system'
        ? parsed.themeMode
        : 'system'
    const resolvedTheme = resolveThemeMode(themeMode)
    const darkPresetId = normalizeRememberedPreset(parsed.darkPresetId, 'dark')
    const lightPresetId = normalizeRememberedPreset(parsed.lightPresetId, 'light')
    const savedPreset = typeof parsed.themePreset === 'string' ? parsed.themePreset : null
    const resolvedPreset = resolvePresetForAppearance(
      resolvedTheme,
      savedPreset,
      darkPresetId,
      lightPresetId
    )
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
      resolvedTheme,
      themePreset: resolvedPreset.id,
      darkPresetId,
      lightPresetId
    }
  } catch {
    return defaults
  }
}

export const useSettingsStore = defineStore('settings', {
  state: (): GlobalSettingsState => loadInitialSettings(),

  getters: {
    currentThemePresetMeta(state): ThemePresetMeta {
      return findThemePreset(state.themePreset, state.resolvedTheme)
    },
    pairedThemePresetMeta(state): ThemePresetMeta {
      const current = findThemePreset(state.themePreset, state.resolvedTheme)
      const oppositeAppearance: ResolvedTheme = current.appearance === 'dark' ? 'light' : 'dark'
      return findThemePreset(current.pairedId, oppositeAppearance)
    }
  },

  actions: {
    persist() {
      localStorage.setItem(
        SETTINGS_STORAGE_KEY,
        JSON.stringify({
          hideSensitive: this.hideSensitive,
          groupByCategory: this.groupByCategory,
          dashboardViewMode: this.dashboardViewMode,
          themeMode: this.themeMode,
          themePreset: this.themePreset,
          darkPresetId: this.darkPresetId,
          lightPresetId: this.lightPresetId
        })
      )
      localStorage.setItem(LEGACY_VIEW_MODE_KEY, this.dashboardViewMode)
    },

    initThemeSync() {
      const initial = resolvePresetForAppearance(
        resolveThemeMode(this.themeMode),
        this.themePreset,
        this.darkPresetId,
        this.lightPresetId
      )
      const applied = applyThemeToDOM(this.themeMode, initial.id)
      this.resolvedTheme = applied.resolved
      this.themePreset = applied.preset.id
      if (themeWatcherBound || typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        return
      }
      themeWatcherBound = true
      systemMediaQuery = window.matchMedia('(prefers-color-scheme: dark)')
      const handleChange = () => {
        if (this.themeMode === 'system') {
          const prevResolved = this.resolvedTheme
          const nextResolved = resolveThemeMode('system')
          const nextPreset = resolvePresetForAppearance(
            nextResolved,
            this.themePreset,
            this.darkPresetId,
            this.lightPresetId
          )
          runThemeTransition(
            () => {
              const res = applyThemeToDOM('system', nextPreset.id)
              this.resolvedTheme = res.resolved
              this.themePreset = res.preset.id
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
      const prevPreset = this.themePreset
      const nextResolved = resolveThemeMode(mode)
      const nextPreset = resolvePresetForAppearance(
        nextResolved,
        this.themePreset,
        this.darkPresetId,
        this.lightPresetId
      )
      this.themeMode = mode

      const polarityChanged = prevResolved !== nextResolved
      const presetChanged = prevPreset !== nextPreset.id
      const direction: ThemeTransitionDirection = polarityChanged
        ? nextResolved === 'dark'
          ? 'to-dark'
          : 'to-light'
        : 'preset-swap'

      runThemeTransition(
        () => {
          const res = applyThemeToDOM(mode, nextPreset.id)
          this.resolvedTheme = res.resolved
          this.themePreset = res.preset.id
        },
        {
          animate: polarityChanged || presetChanged,
          direction
        }
      )
      this.persist()
    },

    setThemePreset(presetId: string) {
      const meta = findThemePreset(presetId, this.resolvedTheme)
      const prevResolved = this.resolvedTheme
      const prevPreset = this.themePreset
      const nextMode: ThemeMode = meta.appearance

      this.themeMode = nextMode
      if (meta.appearance === 'dark') {
        this.darkPresetId = meta.id
      } else {
        this.lightPresetId = meta.id
      }

      const polarityChanged = prevResolved !== meta.appearance
      const presetChanged = prevPreset !== meta.id
      const direction: ThemeTransitionDirection = polarityChanged
        ? meta.appearance === 'dark'
          ? 'to-dark'
          : 'to-light'
        : 'preset-swap'

      runThemeTransition(
        () => {
          const res = applyThemeToDOM(nextMode, meta.id)
          this.resolvedTheme = res.resolved
          this.themePreset = res.preset.id
        },
        {
          animate: polarityChanged || presetChanged,
          direction
        }
      )
      this.persist()
    },

    switchToPairedPreset() {
      const current = findThemePreset(this.themePreset, this.resolvedTheme)
      this.setThemePreset(current.pairedId)
    },

    resetThemeToDefault() {
      const prevPreset = this.themePreset
      const defaultId = getDefaultPresetId(this.resolvedTheme)
      this.darkPresetId = null
      this.lightPresetId = null

      runThemeTransition(
        () => {
          const res = applyThemeToDOM(this.themeMode, defaultId)
          this.resolvedTheme = res.resolved
          this.themePreset = res.preset.id
        },
        {
          animate: prevPreset !== defaultId,
          direction: 'preset-swap'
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
      let shouldApplyTheme = false
      if (
        partial.themeMode === 'light' ||
        partial.themeMode === 'dark' ||
        partial.themeMode === 'system'
      ) {
        this.themeMode = partial.themeMode
        shouldApplyTheme = true
      }
      if ('darkPresetId' in partial) {
        const nextDark = normalizeRememberedPreset(partial.darkPresetId, 'dark')
        if (nextDark || partial.darkPresetId === null) {
          this.darkPresetId = nextDark
          shouldApplyTheme = true
        }
      }
      if ('lightPresetId' in partial) {
        const nextLight = normalizeRememberedPreset(partial.lightPresetId, 'light')
        if (nextLight || partial.lightPresetId === null) {
          this.lightPresetId = nextLight
          shouldApplyTheme = true
        }
      }
      if (typeof partial.themePreset === 'string' && isValidThemePresetId(partial.themePreset)) {
        const meta = findThemePreset(partial.themePreset)
        if (meta.appearance === 'dark' && !('darkPresetId' in partial)) {
          this.darkPresetId = meta.id
        } else if (meta.appearance === 'light' && !('lightPresetId' in partial)) {
          this.lightPresetId = meta.id
        }
        this.themePreset = meta.id
        shouldApplyTheme = true
      }
      if (shouldApplyTheme) {
        const resolved = resolveThemeMode(this.themeMode)
        const targetPreset = resolvePresetForAppearance(
          resolved,
          this.themePreset,
          this.darkPresetId,
          this.lightPresetId
        )
        const res = applyThemeToDOM(this.themeMode, targetPreset.id)
        this.resolvedTheme = res.resolved
        this.themePreset = res.preset.id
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
