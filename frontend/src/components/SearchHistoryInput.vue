<template>
  <div ref="wrapRef" class="search-history-input">
    <el-popover
      placement="bottom-start"
      :visible="popoverVisible"
      :width="popoverWidth"
      :show-arrow="false"
      :offset="6"
      teleported
      popper-class="search-history-popper"
    >
      <template #reference>
        <div class="search-input-shell">
          <el-input
            ref="inputRef"
            :model-value="modelValue"
            :size="size"
            :placeholder="placeholder"
            :clearable="clearable"
            @update:model-value="handleInput"
            @focus="handleFocus"
            @blur="handleBlur"
            @clear="handleClear"
            @keydown.enter="handleEnter"
            @keydown.esc="closePopover"
          >
            <template #prefix>
              <AppIcon name="search" :size="13" class="search-prefix-icon" />
            </template>
            <template v-if="history.length > 0" #suffix>
              <button
                type="button"
                class="history-trigger-btn tabular-nums"
                :class="{ active: isOpen }"
                title="查看最近搜索历史"
                @mousedown.prevent="togglePopover"
              >
                <AppIcon name="clock" :size="12" />
                <span>{{ history.length }}</span>
              </button>
            </template>
          </el-input>
        </div>
      </template>

      <div class="history-panel" @mousedown.prevent>
        <div class="history-panel-header">
          <span class="history-panel-title">
            <AppIcon name="clock" :size="12" />
            <span>历史搜索</span>
          </span>
          <button
            type="button"
            class="history-clear-btn"
            @mousedown.prevent="handleClearAll"
          >
            清空
          </button>
        </div>

        <div class="history-items-list">
          <div
            v-for="item in filteredHistory"
            :key="item"
            class="history-item-row"
            @mousedown.prevent="selectItem(item)"
          >
            <div class="history-item-main" :title="item">
              <AppIcon name="clock" :size="12" class="item-clock-icon" />
              <span class="history-item-text">
                <template v-for="(seg, idx) in splitHighlight(item)" :key="idx">
                  <mark v-if="seg.match" class="history-highlight">{{ seg.text }}</mark>
                  <span v-else>{{ seg.text }}</span>
                </template>
              </span>
            </div>
            <button
              type="button"
              class="history-delete-btn"
              title="删除该条历史"
              @mousedown.prevent.stop="remove(item)"
            >
              <AppIcon name="close" :size="11" />
            </button>
          </div>
        </div>
      </div>
    </el-popover>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, nextTick, onBeforeUnmount } from 'vue'
import type { ElInput } from 'element-plus'
import AppIcon from './AppIcon.vue'
import { useSearchHistory } from '../composables/useSearchHistory'
import { MULTI_SEARCH_DELIMITER_RE, parseSearchTerms } from '../utils/searchMatcher'

const props = withDefaults(
  defineProps<{
    modelValue: string
    historyKey: string
    placeholder?: string
    size?: 'large' | 'default' | 'small'
    clearable?: boolean
    maxItems?: number
  }>(),
  {
    placeholder: '搜索...',
    size: 'small',
    clearable: true,
    maxItems: 10
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'select', value: string): void
  (e: 'search', value: string): void
}>()

const wrapRef = ref<HTMLElement | null>(null)
const inputRef = ref<InstanceType<typeof ElInput> | null>(null)
const isFocused = ref(false)
const isOpen = ref(false)
const popoverWidth = ref(260)

let debounceTimer: ReturnType<typeof setTimeout> | null = null

const { history, record, remove, clear } = useSearchHistory(props.historyKey, props.maxItems)

function getMultiQueryContext(raw: string) {
  let lastDelimIdx = -1
  for (let i = raw.length - 1; i >= 0; i--) {
    if (MULTI_SEARCH_DELIMITER_RE.test(raw[i])) {
      lastDelimIdx = i
      break
    }
  }
  if (lastDelimIdx < 0) {
    return {
      hasDelimiter: false,
      prefixWithDelim: '',
      enteredTerms: [] as string[],
      activeSegment: raw.trim()
    }
  }
  return {
    hasDelimiter: true,
    prefixWithDelim: raw.slice(0, lastDelimIdx + 1),
    enteredTerms: parseSearchTerms(raw.slice(0, lastDelimIdx)),
    activeSegment: raw.slice(lastDelimIdx + 1).trim()
  }
}

const sanitizeRecordTerm = (raw: string): string => {
  return raw.trim().replace(/[、,，;；|\s]+$/g, '').trim()
}

const queryContext = computed(() => getMultiQueryContext(props.modelValue))

const filteredHistory = computed(() => {
  const { hasDelimiter, enteredTerms, activeSegment } = queryContext.value
  let base = history.value
  if (hasDelimiter && enteredTerms.length > 0) {
    const enteredSet = new Set(enteredTerms)
    base = base.filter(item => !enteredSet.has(item.toLowerCase()))
  }
  const seg = activeSegment.toLowerCase()
  if (!seg) return base
  return base.filter(item => item.toLowerCase().includes(seg))
})

const popoverVisible = computed(() => {
  return isOpen.value && isFocused.value && filteredHistory.value.length > 0
})

const syncPopoverWidth = () => {
  const w = wrapRef.value?.getBoundingClientRect().width || 0
  popoverWidth.value = Math.max(Math.round(w), 260)
}

const clearDebounce = () => {
  if (debounceTimer) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
}

const handleInput = (val: string) => {
  emit('update:modelValue', val)
  nextTick(() => {
    if (!isOpen.value && isFocused.value && filteredHistory.value.length > 0) {
      isOpen.value = true
    }
  })

  clearDebounce()
  const ctx = getMultiQueryContext(val)
  const clean = sanitizeRecordTerm(val)
  if (clean.length >= 2 && (!ctx.hasDelimiter || ctx.activeSegment.length >= 1)) {
    debounceTimer = setTimeout(() => {
      record(clean, { replacePrefixWindowMs: 5000 })
    }, 1400)
  }
}

const handleFocus = () => {
  isFocused.value = true
  syncPopoverWidth()
  if (filteredHistory.value.length > 0) {
    isOpen.value = true
  }
}

const handleBlur = () => {
  clearDebounce()
  const clean = sanitizeRecordTerm(props.modelValue)
  if (clean.length >= 1) {
    record(clean, { replacePrefixWindowMs: 5000 })
  }
  isFocused.value = false
  isOpen.value = false
}

const handleEnter = () => {
  clearDebounce()
  const clean = sanitizeRecordTerm(props.modelValue)
  if (clean.length >= 1) {
    record(clean, { replacePrefixWindowMs: 5000 })
  }
  isOpen.value = false
  emit('search', props.modelValue)
}

const handleClear = () => {
  clearDebounce()
  emit('update:modelValue', '')
  if (history.value.length > 0) {
    syncPopoverWidth()
    isFocused.value = true
    isOpen.value = true
    inputRef.value?.focus()
  }
}

const closePopover = () => {
  isOpen.value = false
}

const togglePopover = () => {
  syncPopoverWidth()
  if (!isFocused.value) {
    inputRef.value?.focus()
    isFocused.value = true
    isOpen.value = true
    return
  }
  isOpen.value = !isOpen.value
}

const selectItem = (item: string) => {
  clearDebounce()
  const { hasDelimiter, prefixWithDelim } = queryContext.value
  const nextValue = hasDelimiter ? `${prefixWithDelim}${item}` : item
  emit('update:modelValue', nextValue)
  emit('select', nextValue)
  emit('search', nextValue)
  record(nextValue, hasDelimiter ? { replacePrefixWindowMs: 5000 } : undefined)
  isOpen.value = false
}

const handleClearAll = () => {
  clear()
  isOpen.value = false
}

function splitHighlight(text: string): Array<{ text: string; match: boolean }> {
  const kw = queryContext.value.activeSegment
  if (!kw) return [{ text, match: false }]

  const lowerText = text.toLowerCase()
  const lowerKw = kw.toLowerCase()
  const idx = lowerText.indexOf(lowerKw)
  if (idx < 0) return [{ text, match: false }]

  const parts: Array<{ text: string; match: boolean }> = []
  if (idx > 0) {
    parts.push({ text: text.slice(0, idx), match: false })
  }
  parts.push({ text: text.slice(idx, idx + kw.length), match: true })
  if (idx + kw.length < text.length) {
    parts.push({ text: text.slice(idx + kw.length), match: false })
  }
  return parts
}

onBeforeUnmount(() => {
  clearDebounce()
})
</script>

<style scoped>
.search-history-input {
  display: inline-block;
  width: 100%;
}

.search-input-shell {
  width: 100%;
}

.search-prefix-icon {
  color: var(--ink-muted);
}

.history-trigger-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  height: 18px;
  padding: 0 5px;
  margin-right: 2px;
  border: 1px solid var(--border-hairline);
  border-radius: 999px;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  font-size: 11px;
  font-weight: 500;
  line-height: 1;
  cursor: pointer;
  transition: all 0.15s ease;
}

.history-trigger-btn:hover,
.history-trigger-btn.active {
  color: var(--accent-primary);
  border-color: var(--accent-border, rgba(0, 113, 227, 0.35));
  background: var(--accent-soft, rgba(0, 113, 227, 0.08));
}

.history-panel {
  display: flex;
  flex-direction: column;
}

.history-panel-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 2px 4px 8px;
  border-bottom: 1px solid var(--border-hairline);
}

.history-panel-title {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--ink-secondary);
}

.history-clear-btn {
  border: none;
  background: transparent;
  padding: 2px 6px;
  border-radius: var(--radius-sm);
  font-size: 11.5px;
  color: var(--ink-muted);
  cursor: pointer;
  transition: all 0.14s ease;
}

.history-clear-btn:hover {
  color: var(--status-danger, #d93829);
  background: var(--status-danger-bg, rgba(217, 56, 41, 0.08));
}

.history-items-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding-top: 6px;
  max-height: 240px;
  overflow-y: auto;
}

.history-item-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 8px;
  border-radius: var(--radius-sm);
  cursor: pointer;
  transition: background-color 0.12s ease;
}

.history-item-row:hover {
  background: var(--bg-subtle);
}

.history-item-main {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  flex: 1;
}

.item-clock-icon {
  color: var(--ink-muted);
  flex-shrink: 0;
}

.history-item-text {
  font-size: 12.5px;
  color: var(--ink-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.history-highlight {
  background: rgba(0, 113, 227, 0.14);
  color: var(--accent-primary);
  border-radius: 3px;
  padding: 0 2px;
}

.history-delete-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border: none;
  border-radius: 50%;
  background: transparent;
  color: var(--ink-muted);
  opacity: 0;
  cursor: pointer;
  flex-shrink: 0;
  transition: all 0.12s ease;
}

.history-item-row:hover .history-delete-btn {
  opacity: 1;
}

.history-delete-btn:hover {
  background: var(--bg-surface);
  color: var(--ink-primary);
}
</style>

<style>
.el-popover.search-history-popper {
  padding: 10px 10px 8px !important;
  border-radius: var(--radius-md, 10px) !important;
  border: 1px solid var(--border-hairline, #e5e7eb) !important;
  background: var(--bg-surface, #ffffff) !important;
  box-shadow: 0 12px 28px rgba(15, 23, 42, 0.12) !important;
}
</style>
