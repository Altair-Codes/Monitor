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
        <span class="conn-badge" :class="connected ? 'is-ok' : 'is-off'">
          <span class="conn-dot"></span>
          {{ connected ? '已连接' : '连接已断开' }}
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
        <el-button size="small" type="primary" :disabled="connected" @click="initTerminal">重新连接</el-button>
      </div>
    </div>

    <div ref="terminalEl" class="xterm-wrapper"></div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { ElMessage } from 'element-plus'
import { Terminal } from 'xterm'
import { FitAddon } from 'xterm-addon-fit'
import 'xterm/css/xterm.css'
import { getTerminalWsUrl } from '../api'
import { useSettingsStore } from '../store/settings'
import {
  ENABLE_SHELL_COLORS_SNIPPET,
  loadSavedTerminalAutoColor,
  loadSavedTerminalFontSize,
  loadSavedTerminalTheme,
  saveTerminalAutoColor,
  saveTerminalFontSize,
  saveTerminalTheme,
  TERMINAL_THEMES,
  TerminalThemeId
} from '../utils/terminalTheme'

const settingsStore = useSettingsStore()

const props = defineProps<{
  serverId: string
  serverName?: string
  serverHost?: string
}>()

const containerEl = ref<HTMLElement | null>(null)
const terminalEl = ref<HTMLElement | null>(null)
const connected = ref(false)
const isFullscreen = ref(false)
const themeId = ref<TerminalThemeId>(loadSavedTerminalTheme())
const fontSize = ref<number>(loadSavedTerminalFontSize())
const autoColorEnabled = ref<boolean>(loadSavedTerminalAutoColor())
const ptyCols = ref(0)
const ptyRows = ref(0)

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
  term?.focus()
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
  clearAutoColorTimer()
  autoColorApplied = false
  if (ws) {
    ws.close()
    ws = null
  }

  if (!term && terminalEl.value) {
    term = new Terminal({
      cursorBlink: true,
      fontSize: fontSize.value,
      lineHeight: 1.32,
      scrollback: 5000,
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
  term?.writeln('\x1b[1;33m正在建立 SSH 会话连接...\x1b[0m')

  try {
    ws = new WebSocket(wsUrl)
  } catch (err: any) {
    term?.writeln(`\r\n\x1b[1;31m无法打开 WebSocket: ${err.message}\x1b[0m`)
    return
  }

  ws.onopen = () => {
    connected.value = true
    term?.writeln('\x1b[1;32mSSH 会话连接成功！（已启用 xterm-256color 鲜明配色与自适应尺寸）\x1b[0m\r\n')
    handleResize()
    window.setTimeout(handleResize, 90)
    if (autoColorEnabled.value) {
      scheduleAutoShellColors(650)
    }
    term?.focus()
  }

  ws.onmessage = (event) => {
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

  ws.onclose = () => {
    clearAutoColorTimer()
    connected.value = false
    term?.writeln('\r\n\x1b[1;33m[SSH 会话已结束]\x1b[0m')
  }

  ws.onerror = () => {
    clearAutoColorTimer()
    connected.value = false
    term?.writeln('\r\n\x1b[1;31m[WebSocket 连接异常，请确认本地 Bridge 是否启动且目标服务器网络可通]\x1b[0m')
  }
}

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

defineExpose({ fit: scheduleFit })

onMounted(() => {
  nextTick(() => {
    initTerminal()
    window.addEventListener('resize', scheduleFit)
  })
})

onBeforeUnmount(() => {
  clearAutoColorTimer()
  window.removeEventListener('resize', scheduleFit)
  if (fitRafId !== null) {
    cancelAnimationFrame(fitRafId)
    fitRafId = null
  }
  if (resizeObserver) {
    resizeObserver.disconnect()
    resizeObserver = null
  }
  if (ws) ws.close()
  if (term) term.dispose()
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
