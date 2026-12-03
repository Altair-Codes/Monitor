import { computed, reactive } from 'vue'

const STORAGE_KEY = 'MONITOR_SEARCH_HISTORY'
const DEFAULT_MAX_ITEMS = 10

type HistoryStore = Record<string, string[]>

interface LastRecordedMeta {
  term: string
  time: number
}

function loadFromStorage(): HistoryStore {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return {}
    const parsed = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {}
    const clean: HistoryStore = {}
    for (const [key, list] of Object.entries(parsed)) {
      if (Array.isArray(list)) {
        clean[key] = list
          .filter((item): item is string => typeof item === 'string' && item.trim().length > 0)
          .map(item => item.trim())
      }
    }
    return clean
  } catch {
    return {}
  }
}

function saveToStorage(store: HistoryStore) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(store))
  } catch {
    // 忽略无痕模式或存储配额异常
  }
}

const sharedHistoryStore = reactive<HistoryStore>(loadFromStorage())
const lastRecordedMap = new Map<string, LastRecordedMeta>()

/**
 * 提供按模块分组隔离且持久化到 localStorage 的历史搜索管理能力。
 */
export function useSearchHistory(historyKey: string, maxItems = DEFAULT_MAX_ITEMS) {
  const history = computed<string[]>(() => sharedHistoryStore[historyKey] || [])

  const record = (raw: string, opts?: { replacePrefixWindowMs?: number }) => {
    const term = raw.trim()
    if (!term) return

    const prevList = [...(sharedHistoryStore[historyKey] || [])]
    const lowerTerm = term.toLowerCase()
    const now = Date.now()
    const lastMeta = lastRecordedMap.get(historyKey)

    let filtered = prevList.filter(item => item.toLowerCase() !== lowerTerm)

    // 短时间内连续输入同一词条时，自动替换先前停顿产生的前缀残词
    if (
      opts?.replacePrefixWindowMs &&
      lastMeta &&
      now - lastMeta.time <= opts.replacePrefixWindowMs &&
      lastMeta.term.toLowerCase() !== lowerTerm &&
      lowerTerm.startsWith(lastMeta.term.toLowerCase())
    ) {
      const prefixLower = lastMeta.term.toLowerCase()
      filtered = filtered.filter(item => item.toLowerCase() !== prefixLower)
    }

    const next = [term, ...filtered].slice(0, maxItems)
    sharedHistoryStore[historyKey] = next
    lastRecordedMap.set(historyKey, { term, time: now })
    saveToStorage(sharedHistoryStore)
  }

  const remove = (term: string) => {
    const prevList = sharedHistoryStore[historyKey] || []
    const lowerTerm = term.toLowerCase()
    sharedHistoryStore[historyKey] = prevList.filter(item => item.toLowerCase() !== lowerTerm)
    saveToStorage(sharedHistoryStore)
  }

  const clear = () => {
    sharedHistoryStore[historyKey] = []
    lastRecordedMap.delete(historyKey)
    saveToStorage(sharedHistoryStore)
  }

  return {
    history,
    record,
    remove,
    clear
  }
}
