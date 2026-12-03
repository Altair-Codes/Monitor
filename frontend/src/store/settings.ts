import { defineStore } from 'pinia'

export type DashboardViewMode = 'cards' | 'list' | 'cockpit'

export interface GlobalSettingsState {
  hideSensitive: boolean
  groupByCategory: boolean
  dashboardViewMode: DashboardViewMode
}

const SETTINGS_STORAGE_KEY = 'MONITOR_GLOBAL_SETTINGS'
const LEGACY_VIEW_MODE_KEY = 'MONITOR_DASHBOARD_VIEW_MODE'

function loadInitialSettings(): GlobalSettingsState {
  let dashboardViewMode: DashboardViewMode = 'cards'
  const legacyMode = localStorage.getItem(LEGACY_VIEW_MODE_KEY)
  if (legacyMode === 'cards' || legacyMode === 'list' || legacyMode === 'cockpit') {
    dashboardViewMode = legacyMode
  }

  const defaults: GlobalSettingsState = {
    hideSensitive: false,
    groupByCategory: true,
    dashboardViewMode
  }

  try {
    const raw = localStorage.getItem(SETTINGS_STORAGE_KEY)
    if (!raw) return defaults
    const parsed = JSON.parse(raw)
    return {
      hideSensitive: Boolean(parsed.hideSensitive),
      groupByCategory: parsed.groupByCategory === undefined ? true : Boolean(parsed.groupByCategory),
      dashboardViewMode:
        parsed.dashboardViewMode === 'cards' ||
        parsed.dashboardViewMode === 'list' ||
        parsed.dashboardViewMode === 'cockpit'
          ? parsed.dashboardViewMode
          : defaults.dashboardViewMode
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
          dashboardViewMode: this.dashboardViewMode
        })
      )
      localStorage.setItem(LEGACY_VIEW_MODE_KEY, this.dashboardViewMode)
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
