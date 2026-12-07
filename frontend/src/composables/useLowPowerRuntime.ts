import { ref, computed } from 'vue'
import { getRuntimeStats, trimRuntimeMemory, RuntimeStatsPayload } from '../api'

export interface DesktopMemoryStats {
  platform?: string
  shellBytes?: number
  coreBytes?: number
  totalBytes?: number
}

const DEFAULT_BUDGET_BYTES = 100 * 1024 * 1024

const runtimeStats = ref<RuntimeStatsPayload | null>(null)
const desktopMem = ref<DesktopMemoryStats | null>(null)
const checking = ref(false)
const isHiddenPaused = ref(typeof document !== 'undefined' ? document.hidden : false)

let visibilityBound = false
let hiddenTrimTimer: ReturnType<typeof setTimeout> | null = null
let activeSubscribers = 0

const formatMB = (bytes: number): string => {
  if (!bytes || bytes <= 0) return '0.0 MB'
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

const queryDesktopMemory = async (trim: boolean): Promise<DesktopMemoryStats | null> => {
  if (typeof window === 'undefined') return null
  const desktop = (window as any).__MONITOR_DESKTOP__
  if (!desktop) return null
  try {
    if (trim && typeof desktop.trimMemory === 'function') {
      const res = await desktop.trimMemory()
      if (res && typeof res === 'object') return res as DesktopMemoryStats
    }
    if (typeof desktop.getMemoryStats === 'function') {
      const res = await desktop.getMemoryStats()
      if (res && typeof res === 'object') return res as DesktopMemoryStats
    }
  } catch {
    // 忽略旧版原生壳不支持的调用
  }
  return null
}

const refreshRuntimeStats = async (doTrim = false): Promise<void> => {
  if (checking.value) return
  checking.value = true
  try {
    const [apiRes, nativeRes] = await Promise.allSettled([
      doTrim ? trimRuntimeMemory() : getRuntimeStats(),
      queryDesktopMemory(doTrim)
    ])
    if (apiRes.status === 'fulfilled' && apiRes.value?.data) {
      runtimeStats.value = apiRes.value.data
    }
    if (nativeRes.status === 'fulfilled' && nativeRes.value) {
      desktopMem.value = nativeRes.value
    }
  } finally {
    checking.value = false
  }
}

const bindGlobalVisibilityTrim = () => {
  if (visibilityBound || typeof document === 'undefined') return
  visibilityBound = true
  document.addEventListener('visibilitychange', () => {
    isHiddenPaused.value = document.hidden
    if (document.hidden) {
      if (hiddenTrimTimer) clearTimeout(hiddenTrimTimer)
      // 隐藏后台持续 2.5 秒以上自动清理可重建缓存并回收空闲 SSH 连接，零后台消耗
      hiddenTrimTimer = setTimeout(() => {
        hiddenTrimTimer = null
        if (document.hidden && activeSubscribers > 0) {
          refreshRuntimeStats(true)
        }
      }, 2500)
    } else if (hiddenTrimTimer) {
      clearTimeout(hiddenTrimTimer)
      hiddenTrimTimer = null
    }
  })
}

export function useLowPowerRuntime() {
  const mountSubscriber = (autoLoad = true) => {
    activeSubscribers++
    bindGlobalVisibilityTrim()
    if (autoLoad && !runtimeStats.value) {
      refreshRuntimeStats(false)
    }
  }

  const unmountSubscriber = () => {
    if (activeSubscribers > 0) activeSubscribers--
  }

  const budgetBytes = computed(() => runtimeStats.value?.budgetBytes || DEFAULT_BUDGET_BYTES)

  const coreBytes = computed(() => {
    const nativeCore = desktopMem.value?.coreBytes || 0
    if (nativeCore > 0) return nativeCore
    return runtimeStats.value?.coreFootprintBytes || runtimeStats.value?.heapInuseBytes || 0
  })

  const shellBytes = computed(() => desktopMem.value?.shellBytes || 0)

  const totalBytes = computed(() => {
    const nativeTotal = desktopMem.value?.totalBytes || 0
    if (nativeTotal > 0) return nativeTotal
    return coreBytes.value
  })

  const totalMBText = computed(() => formatMB(totalBytes.value))
  const coreMBText = computed(() => formatMB(coreBytes.value))
  const shellMBText = computed(() => formatMB(shellBytes.value))
  const heapMBText = computed(() => formatMB(runtimeStats.value?.heapAllocBytes || 0))
  const isWithinBudget = computed(() => totalBytes.value === 0 || totalBytes.value < budgetBytes.value)

  const activeSshConns = computed(() => {
    const pool = runtimeStats.value?.sshPool
    if (!pool) return 0
    return (pool.activeConnections || 0) + (pool.idleConnections || 0)
  })

  const savedServerCalls = computed(() => {
    const pool = runtimeStats.value?.sshPool
    if (!pool) return 0
    return (pool.coalescedHits || 0) + (pool.cacheHits || 0)
  })

  const version = computed(() => runtimeStats.value?.version || '1.0.0')

  return {
    runtimeStats,
    desktopMem,
    checking,
    isHiddenPaused,
    budgetBytes,
    totalBytes,
    totalMBText,
    coreMBText,
    shellMBText,
    heapMBText,
    isWithinBudget,
    activeSshConns,
    savedServerCalls,
    version,
    mountSubscriber,
    unmountSubscriber,
    refreshRuntimeStats
  }
}
