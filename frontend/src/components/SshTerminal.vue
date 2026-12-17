<template>
  <div
    ref="containerEl"
    class="terminal-container"
    :class="{ fullscreen: isFullscreen }"
    :style="{
      background: activePreset.shellBg,
      borderColor: activePreset.borderColor
    }"
  >
    <div
      class="terminal-toolbar"
      :style="{
        background: activePreset.toolbarBg,
        borderBottomColor: activePreset.borderColor
      }"
    >
      <div class="left">
        <span class="term-title" :style="{ color: activePreset.titleColor }">
          Web SSH 终端: {{ serverName }} ({{ settingsStore.maskHost(serverHost) }})
        </span>
        <span class="conn-badge" :class="connected ? 'is-ok' : bgTimeoutClosed ? 'is-timeout' : 'is-off'">
          <span class="conn-dot"></span>
          {{ connected ? '已连接' : bgTimeoutClosed ? '超时已关闭' : '连接已断开' }}
        </span>
        <span v-if="ptySizeText" class="pty-size tabular-nums" :style="{ color: activePreset.mutedColor }">
          {{ ptySizeText }}
        </span>
      </div>

      <div class="right">
        <el-button
          size="small"
          :type="autoColorEnabled ? 'success' : 'default'"
          plain
          :title="
            autoColorEnabled
              ? '已开启自动彩色命令（打开或重连终端时自动激活彩色 ls 与提示符；点击可关闭并记住）'
              : '已关闭自动彩色命令（已记住；点击重新开启，若当前已连接将立即启用）'
          "
          @click="toggleAutoShellColors"
        >
          {{ autoColorEnabled ? '彩色命令: 开' : '彩色命令: 关' }}
        </el-button>

        <el-select
          v-model="bgKeepMinutes"
          size="small"
          style="width: 146px;"
          title="切换到其他菜单时保持 SSH 会话不断开，超时未返回则自动关闭释放资源"
          @change="handleBgKeepMinutesChange"
        >
          <el-option
            v-for="m in bgKeepOptions"
            :key="m"
            :label="m === 5 ? `⏱ 离开保留 ${m} 分钟 (推荐)` : `⏱ 离开保留 ${m} 分钟`"
            :value="m"
          />
        </el-select>

        <el-select v-model="themeId" size="small" style="width: 138px;" @change="handleThemeChange">
          <el-option
            v-for="preset in themeList"
            :key="preset.id"
            :label="preset.label"
            :value="preset.id"
          />
        </el-select>

        <div class="font-stepper" :style="{ borderColor: activePreset.borderColor }">
          <button type="button" class="step-btn" :style="{ color: activePreset.titleColor }" title="缩小字号" @click="adjustFontSize(-1)">A-</button>
          <span class="step-val tabular-nums" :style="{ color: activePreset.mutedColor }">{{ fontSize }}px</span>
          <button type="button" class="step-btn" :style="{ color: activePreset.titleColor }" title="放大字号" @click="adjustFontSize(1)">A+</button>
        </div>

        <el-button size="small" @click="handleClear">清屏</el-button>
        <el-button size="small" @click="toggleFullscreen">{{ isFullscreen ? '还原' : '全屏' }}</el-button>
        <el-button size="small" type="primary" :disabled="connected" :loading="connecting" @click="initTerminal">重新连接</el-button>
      </div>
    </div>

    <div
      v-if="showTimeoutBanner && !connected"
      class="bg-timeout-banner"
      :class="{ 'is-light': themeId === 'crisp-light' }"
    >
      <span class="bg-timeout-text">
        ⏱ 您离开终端超过 {{ bgClosedMinutes }} 分钟，上次 SSH 会话已于 {{ bgClosedAtText }} 自动关闭以释放服务器资源（下方历史输出已保留）。
      </span>
      <div class="bg-timeout-actions">
        <el-button size="small" type="primary" :loading="connecting" @click="initTerminal">
          ⚡️ 重新连接
        </el-button>
        <button type="button" class="bg-timeout-close" title="关闭提醒" @click="showTimeoutBanner = false">✕</button>
      </div>
    </div>

    <div ref="terminalEl" class="xterm-wrapper"></div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { ElMessage } from 'element-plus'
import { Terminal } from 'xterm'
import { FitAddon } from 'xterm-addon-fit'
import 'xterm/css/xterm.css'
import { getTerminalWsUrl } from '../api'
import { useSettingsStore } from '../store/settings'
import {
  DEFAULT_TERMINAL_BG_KEEP_MINUTES,
  ENABLE_SHELL_COLORS_SNIPPET,
  loadSavedTerminalAutoColor,
  loadSavedTerminalBgKeepMinutes,
  loadSavedTerminalFontSize,
  loadSavedTerminalTheme,
  saveTerminalAutoColor,
  saveTerminalBgKeepMinutes,
  saveTerminalFontSize,
  saveTerminalTheme,
  TERMINAL_BG_KEEP_OPTIONS,
  TERMINAL_THEMES,
  TerminalThemeId
} from '../utils/terminalTheme'

export interface TerminalSessionState {
  connected: boolean
  bgRemainingSeconds: number
  bgTimeoutClosed: boolean
  bgTimeoutMinutes: number
}

const settingsStore = useSettingsStore()

const props = withDefaults(defineProps<{
  serverId: string
  serverName?: string
  serverHost?: string
  active?: boolean
}>(), {
  serverName: '',
  serverHost: '',
  active: true
})

const emit = defineEmits<{
  'session-state-change': [state: TerminalSessionState]
}>()

const containerEl = ref<HTMLElement | null>(null)
const terminalEl = ref<HTMLElement | null>(null)
const connected = ref(false)
const connecting = ref(false)
const isFullscreen = ref(false)
const themeId = ref<TerminalThemeId>(loadSavedTerminalTheme())
const fontSize = ref<number>(loadSavedTerminalFontSize())
const autoColorEnabled = ref<boolean>(loadSavedTerminalAutoColor())
const bgKeepMinutes = ref<number>(loadSavedTerminalBgKeepMinutes())
const bgRemainingSeconds = ref(0)
const bgTimeoutClosed = ref(false)
const bgClosedMinutes = ref(DEFAULT_TERMINAL_BG_KEEP_MINUTES)
const bgClosedAtText = ref('')
const showTimeoutBanner = ref(false)
const pendingTimeoutNotice = ref(false)
const ptyCols = ref(0)
const ptyRows = ref(0)

const bgKeepOptions = TERMINAL_BG_KEEP_OPTIONS
const themeList = Object.values(TERMINAL_THEMES)
const activePreset = computed(() => TERMINAL_THEMES[themeId.value] || TERMINAL_THEMES['vivid-dark'])
const ptySizeText = computed(() => (ptyCols.value > 0 && ptyRows.value > 0 ? `${ptyCols.value} × ${ptyRows.value}` : ''))

let term: Terminal | null = null
let fitAddon: FitAddon | null = null
let ws: WebSocket | null = null
let resizeObserver: ResizeObserver | null = null
let fitRafId: number | null = null
let autoColorTimer: number | null = null
let autoColorApplied = false
let bgKeepTimer: number | null = null
let bgDeadlineAt = 0
let closingByBgTimeout = false
let refocusTimer: number | null = null

const emitSessionState = () => {
  emit('session-state-change', {
    connected: connected.value,
    bgRemainingSeconds: bgRemainingSeconds.value,
    bgTimeoutClosed: bgTimeoutClosed.value,
    bgTimeoutMinutes: bgClosedMinutes.value
  })
}

const formatClockTime = (date: Date): string => {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

const stopBgKeepTimer = () => {
  if (bgKeepTimer !== null) {
    window.clearInterval(bgKeepTimer)
    bgKeepTimer = null
  }
  bgDeadlineAt = 0
  bgRemainingSeconds.value = 0
}

const closeDueToBackgroundTimeout = () => {
  stopBgKeepTimer()
  if (!connected.value && !connecting.value && !ws) {
    emitSessionState()
    return
  }

  clearAutoColorTimer()
  bgTimeoutClosed.value = true
  bgClosedMinutes.value = bgKeepMinutes.value
  bgClosedAtText.value = formatClockTime(new Date())
  showTimeoutBanner.value = true
  pendingTimeoutNotice.value = true
  connected.value = false
  connecting.value = false

  term?.writeln(
    `\r\n\x1b[1;33m[离开终端超过 ${bgClosedMinutes.value} 分钟，已于 ${bgClosedAtText.value} 自动关闭 SSH 会话以释放服务器资源]\x1b[0m`
  )

  closingByBgTimeout = true
  const oldWs = ws
  ws = null
  if (oldWs) {
    oldWs.onopen = null
    oldWs.onmessage = null
    oldWs.onclose = null
    oldWs.onerror = null
    oldWs.close()
  }
  closingByBgTimeout = false
  emitSessionState()
}

const startBgKeepTimer = () => {
  if (props.active !== false || (!connected.value && !connecting.value)) {
    stopBgKeepTimer()
    emitSessionState()
    return
  }

  if (bgKeepTimer !== null) {
    window.clearInterval(bgKeepTimer)
    bgKeepTimer = null
  }

  bgDeadlineAt = Date.now() + bgKeepMinutes.value * 60 * 1000
  bgRemainingSeconds.value = bgKeepMinutes.value * 60
  emitSessionState()

  bgKeepTimer = window.setInterval(() => {
    if (props.active !== false || (!connected.value && !connecting.value)) {
      stopBgKeepTimer()
      emitSessionState()
      return
    }
    const remain = Math.ceil((bgDeadlineAt - Date.now()) / 1000)
    if (remain <= 0) {
      closeDueToBackgroundTimeout()
    } else {
      bgRemainingSeconds.value = remain
      emitSessionState()
    }
  }, 1000)
}

const triggerPendingTimeoutNoticeIfNeeded = () => {
  if (props.active && pendingTimeoutNotice.value) {
    pendingTimeoutNotice.value = false
    ElMessage.warning({
      message: `您离开终端已超过 ${bgClosedMinutes.value} 分钟，上次 SSH 会话已于 ${bgClosedAtText.value} 自动关闭，点击「重新连接」可开启新会话`,
      duration: 6000,
      showClose: true
    })
  }
}

const handleBgKeepMinutesChange = (minutes: number) => {
  saveTerminalBgKeepMinutes(minutes)
  if (props.active === false && (connected.value || connecting.value)) {
    startBgKeepTimer()
  }
  ElMessage.info(`已设置离开终端后保留连接 ${minutes} 分钟`)
}

const clearAutoColorTimer = () => {
  if (autoColorTimer !== null) {
    window.clearTimeout(autoColorTimer)
    autoColorTimer = null
  }
}

const applyShellColors = () => {
  if (!ws || ws.readyState !== WebSocket.OPEN) return false
  autoColorApplied = true
  clearAutoColorTimer()
  ws.send(ENABLE_SHELL_COLORS_SNIPPET)
  if (props.active) {
    term?.focus()
  }
  return true
}

const scheduleAutoShellColors = (delayMs: number) => {
  clearAutoColorTimer()
  autoColorTimer = window.setTimeout(() => {
    autoColorTimer = null
    if (autoColorEnabled.value && !autoColorApplied) {
      applyShellColors()
    }
  }, delayMs)
}

const sendResize = (cols: number, rows: number) => {
  ptyCols.value = cols
  ptyRows.value = rows
  if (ws && ws.readyState === WebSocket.OPEN && cols > 0 && rows > 0) {
    ws.send(JSON.stringify({ type: 'resize', cols, rows }))
  }
}

const handleResize = () => {
  if (!fitAddon || !term || !terminalEl.value) return
  if (terminalEl.value.clientWidth <= 0 || terminalEl.value.clientHeight <= 0) return
  fitAddon.fit()
  sendResize(term.cols, term.rows)
}

const scheduleFit = () => {
  if (fitRafId !== null) cancelAnimationFrame(fitRafId)
  fitRafId = requestAnimationFrame(() => {
    fitRafId = null
    handleResize()
  })
}

const initTerminal = () => {
  stopBgKeepTimer()
  clearAutoColorTimer()
  bgTimeoutClosed.value = false
  showTimeoutBanner.value = false
  pendingTimeoutNotice.value = false
  autoColorApplied = false

  if (ws) {
    const oldWs = ws
    ws = null
    oldWs.onopen = null
    oldWs.onmessage = null
    oldWs.onclose = null
    oldWs.onerror = null
    oldWs.close()
  }

  if (!term && terminalEl.value) {
    term = new Terminal({
      cursorBlink: true,
      fontSize: fontSize.value,
      lineHeight: 1.32,
      scrollback: 2000,
      minimumContrastRatio: 4.5,
      fontFamily: 'SF Mono, Menlo, Monaco, Consolas, "Courier New", monospace',
      theme: activePreset.value.theme
    })
    fitAddon = new FitAddon()
    term.loadAddon(fitAddon)
    term.open(terminalEl.value)
    handleResize()

    term.onData((data) => {
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(data)
      }
    })

    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => {
        scheduleFit()
      })
      if (containerEl.value) resizeObserver.observe(containerEl.value)
      resizeObserver.observe(terminalEl.value)
    }
  }

  const wsUrl = getTerminalWsUrl(props.serverId)
  connecting.value = true
  connected.value = false
  emitSessionState()
  term?.writeln('\x1b[1;33m正在建立 SSH 会话连接...\x1b[0m')

  let currentWs: WebSocket
  try {
    currentWs = new WebSocket(wsUrl)
    ws = currentWs
  } catch (err: any) {
    connecting.value = false
    emitSessionState()
    term?.writeln(`\r\n\x1b[1;31m无法打开 WebSocket: ${err.message}\x1b[0m`)
    return
  }

  currentWs.onopen = () => {
    if (ws !== currentWs) return
    connecting.value = false
    connected.value = true
    term?.writeln('\x1b[1;32mSSH 会话连接成功！（已启用 xterm-256color 鲜明配色与自适应尺寸）\x1b[0m\r\n')
    handleResize()
    window.setTimeout(handleResize, 90)
    if (autoColorEnabled.value) {
      scheduleAutoShellColors(650)
    }
    if (props.active) {
      term?.focus()
    } else {
      startBgKeepTimer()
    }
    emitSessionState()
  }

  currentWs.onmessage = (event) => {
    if (ws !== currentWs) return
    term?.write(event.data)
    if (
      autoColorEnabled.value &&
      !autoColorApplied &&
      typeof event.data === 'string' &&
      /[#$%>]\s*(?:\x1b\[[0-9;]*[mK])?\s*$/.test(event.data)
    ) {
      scheduleAutoShellColors(120)
    }
  }

  currentWs.onclose = () => {
    if (ws !== currentWs) return
    ws = null
    clearAutoColorTimer()
    connecting.value = false
    connected.value = false
    if (!closingByBgTimeout) {
      stopBgKeepTimer()
      term?.writeln('\r\n\x1b[1;33m[SSH 会话已结束]\x1b[0m')
    }
    emitSessionState()
  }

  currentWs.onerror = () => {
    if (ws !== currentWs) return
    clearAutoColorTimer()
    connecting.value = false
    connected.value = false
    stopBgKeepTimer()
    term?.writeln('\r\n\x1b[1;31m[WebSocket 连接异常，请确认本地 Bridge 是否启动且目标服务器网络可通]\x1b[0m')
    emitSessionState()
  }
}

watch(
  () => props.active,
  (isActive) => {
    if (!isActive) {
      if (isFullscreen.value) {
        isFullscreen.value = false
      }
      if (connected.value || connecting.value) {
        startBgKeepTimer()
      }
      return
    }

    if (bgDeadlineAt > 0 && Date.now() >= bgDeadlineAt) {
      closeDueToBackgroundTimeout()
    } else {
      stopBgKeepTimer()
      emitSessionState()
    }

    triggerPendingTimeoutNoticeIfNeeded()

    if (refocusTimer !== null) {
      window.clearTimeout(refocusTimer)
      refocusTimer = null
    }
    nextTick(() => {
      scheduleFit()
      refocusTimer = window.setTimeout(() => {
        refocusTimer = null
        handleResize()
        if (connected.value) {
          term?.focus()
        }
      }, 60)
    })
  }
)

const handleThemeChange = (val: TerminalThemeId) => {
  saveTerminalTheme(val)
  if (term) {
    term.options.theme = (TERMINAL_THEMES[val] || TERMINAL_THEMES['vivid-dark']).theme
  }
}

const adjustFontSize = (delta: number) => {
  const next = Math.min(20, Math.max(12, fontSize.value + delta))
  if (next === fontSize.value) return
  fontSize.value = next
  saveTerminalFontSize(next)
  if (term) {
    term.options.fontSize = next
    nextTick(scheduleFit)
  }
}

const toggleAutoShellColors = () => {
  const next = !autoColorEnabled.value
  autoColorEnabled.value = next
  saveTerminalAutoColor(next)
  if (next) {
    if (applyShellColors()) {
      ElMessage.success('已开启彩色命令并立即应用（已记住，后续打开默认开启）')
    } else {
      ElMessage.success('已开启自动彩色命令（已记住，连接后自动应用）')
    }
  } else {
    clearAutoColorTimer()
    ElMessage.info('已关闭自动彩色命令（已记住，新打开或重连终端时不再自动启用）')
  }
}

const toggleFullscreen = () => {
  isFullscreen.value = !isFullscreen.value
  nextTick(scheduleFit)
  window.setTimeout(handleResize, 80)
  term?.focus()
}

const handleClear = () => {
  term?.clear()
}

defineExpose({
  fit: scheduleFit,
  focus: () => term?.focus()
})

onMounted(() => {
  nextTick(() => {
    initTerminal()
    window.addEventListener('resize', scheduleFit)
  })
})

onBeforeUnmount(() => {
  stopBgKeepTimer()
  clearAutoColorTimer()
  if (refocusTimer !== null) {
    window.clearTimeout(refocusTimer)
    refocusTimer = null
  }
  window.removeEventListener('resize', scheduleFit)
  if (fitRafId !== null) {
    cancelAnimationFrame(fitRafId)
    fitRafId = null
  }
  if (resizeObserver) {
    resizeObserver.disconnect()
    resizeObserver = null
  }
  if (ws) {
    const oldWs = ws
    ws = null
    oldWs.onopen = null
    oldWs.onmessage = null
    oldWs.onclose = null
    oldWs.onerror = null
    oldWs.close()
  }
  if (term) {
    term.dispose()
    term = null
  }
})
</script>

<style scoped>
.terminal-container {
  display: flex;
  flex-direction: column;
  flex: 1;
  width: 100%;
  height: 100%;
  min-height: 360px;
  border-radius: 10px;
  overflow: hidden;
  border: 1px solid #2b354b;
  transition: background 0.16s ease, border-color 0.16s ease;
}

.terminal-container.fullscreen {
  position: fixed;
  inset: 12px;
  z-index: 2200;
  width: auto;
  height: auto;
  box-shadow: 0 20px 60px rgba(0, 0, 0, 0.45);
}

.terminal-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 12px;
  padding: 8px 14px;
  border-bottom: 1px solid #2b354b;
  flex-shrink: 0;
}

.left,
.right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.term-title {
  font-size: 13px;
  font-weight: 600;
}

.conn-badge {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 2px 9px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 600;
}

.conn-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}

.conn-badge.is-ok {
  background: rgba(34, 197, 94, 0.16);
  color: #4ade80;
}

.conn-badge.is-ok .conn-dot {
  background: #22c55e;
}

.conn-badge.is-off {
  background: rgba(239, 68, 68, 0.16);
  color: #f87171;
}

.conn-badge.is-off .conn-dot {
  background: #ef4444;
}

.conn-badge.is-timeout {
  background: rgba(245, 158, 11, 0.18);
  color: #fbbf24;
}

.conn-badge.is-timeout .conn-dot {
  background: #f59e0b;
}

.bg-timeout-banner {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  padding: 7px 14px;
  background: rgba(245, 158, 11, 0.14);
  border-bottom: 1px solid rgba(245, 158, 11, 0.35);
  color: #fde68a;
  font-size: 12px;
  flex-shrink: 0;
}

.bg-timeout-banner.is-light {
  background: rgba(245, 158, 11, 0.12);
  border-bottom-color: rgba(217, 119, 6, 0.3);
  color: #92400e;
}

.bg-timeout-text {
  line-height: 1.45;
  font-weight: 500;
}

.bg-timeout-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.bg-timeout-close {
  border: none;
  background: transparent;
  color: inherit;
  opacity: 0.75;
  cursor: pointer;
  padding: 2px 6px;
  font-size: 12px;
  border-radius: 4px;
}

.bg-timeout-close:hover {
  opacity: 1;
  background: rgba(148, 163, 184, 0.2);
}

.pty-size {
  font-size: 11.5px;
  font-family: 'SF Mono', Menlo, Consolas, monospace;
}

.font-stepper {
  display: inline-flex;
  align-items: center;
  border: 1px solid #334155;
  border-radius: 6px;
  overflow: hidden;
  height: 24px;
}

.step-btn {
  border: none;
  background: transparent;
  padding: 0 7px;
  height: 100%;
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
}

.step-btn:hover {
  background: rgba(148, 163, 184, 0.18);
}

.step-val {
  font-size: 11px;
  padding: 0 5px;
}

.xterm-wrapper {
  flex: 1;
  min-height: 0;
  width: 100%;
  padding: 8px 10px;
  box-sizing: border-box;
  overflow: hidden;
}
</style>
