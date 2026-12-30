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

        <el-button
          size="small"
          :type="autoWrapEnabled ? 'success' : 'default'"
          plain
          :title="
            autoWrapEnabled
              ? '已开启自动换行（终端框缩窄或展开右侧目录栏时默认自动启用，按可视列宽自动折行）'
              : '已关闭自动换行（超长行横向滚动查看；当终端框被缩窄时将自动启用换行）'
          "
          @click="toggleAutoWrap"
        >
          {{ autoWrapEnabled ? '自动换行: 开' : '自动换行: 关' }}
        </el-button>

        <el-button
          size="small"
          :type="sidebarOpen ? 'primary' : 'default'"
          plain
          :title="sidebarOpen ? '收起右侧目录查询与上传栏' : '展开右侧目录查询与上传栏（双栏模式）'"
          @click="toggleSidebar"
        >
          <AppIcon name="folder" :size="12" style="margin-right: 4px;" />
          {{ sidebarOpen ? '隐藏目录栏' : '目录与上传' }}
        </el-button>

        <el-button
          size="small"
          :disabled="!connected"
          title="将剪贴板文本粘贴到终端光标处（Windows 亦支持 Ctrl+V / Ctrl+Shift+V / Shift+Insert / 右键粘贴）"
          @click="handlePasteFromClipboard"
        >
          粘贴
        </el-button>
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

    <div class="terminal-split-body" :class="{ 'is-resizing': isResizingSidebar }">
      <div
        ref="terminalPaneEl"
        class="terminal-main-pane"
        @contextmenu.prevent="handleTerminalContextMenu"
      >
        <div ref="xtermScrollEl" class="xterm-scroll-shell" :class="{ 'is-nowrap': !autoWrapEnabled }">
          <div ref="terminalEl" class="xterm-wrapper" :class="{ 'is-nowrap': !autoWrapEnabled }"></div>
        </div>
      </div>

      <teleport to="body">
        <div
          v-if="contextMenu.visible"
          class="terminal-context-menu"
          :style="{ left: `${contextMenu.x}px`, top: `${contextMenu.y}px` }"
          @mousedown.stop
          @contextmenu.prevent
        >
          <button
            type="button"
            class="ctx-item"
            :disabled="!contextMenu.hasSelection"
            @click="handleContextCopy"
          >
            <span>复制选区</span>
            <span class="ctx-shortcut">{{ shortcutCopyLabel }}</span>
          </button>
          <button
            type="button"
            class="ctx-item"
            :disabled="!connected"
            @click="handleContextPaste"
          >
            <span>粘贴</span>
            <span class="ctx-shortcut">{{ shortcutPasteLabel }}</span>
          </button>
          <div class="ctx-sep" />
          <button type="button" class="ctx-item" @click="handleContextSelectAll">
            <span>全选缓冲区</span>
            <span class="ctx-shortcut"></span>
          </button>
          <button type="button" class="ctx-item" @click="handleContextClear">
            <span>清屏</span>
            <span class="ctx-shortcut"></span>
          </button>
        </div>
      </teleport>

      <div
        v-if="sidebarOpen"
        class="split-resizer"
        :style="{ backgroundColor: activePreset.borderColor }"
        title="左右拖拽调整终端与目录栏宽度（双击恢复默认宽度）"
        @mousedown="startSidebarResize"
        @dblclick="resetSidebarWidth"
      ></div>

      <TerminalDirSidebar
        v-if="sidebarOpen"
        :server-id="serverId"
        :server-user="serverUser"
        :active="active"
        :connected="connected"
        :terminal-cwd="terminalCwd"
        :theme-id="themeId"
        :preset="activePreset"
        :style="{ width: `${effectiveSidebarWidth}px` }"
        @close="setSidebarOpen(false)"
        @cd-terminal="handleSidebarCd"
        @insert-path="handleSidebarInsertPath"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { ElMessage } from 'element-plus'
import { Terminal } from 'xterm'
import { FitAddon } from 'xterm-addon-fit'
import 'xterm/css/xterm.css'
import AppIcon from './AppIcon.vue'
import TerminalDirSidebar from './TerminalDirSidebar.vue'
import { getTerminalWsUrl } from '../api'
import { useSettingsStore } from '../store/settings'
import {
  attachTerminalClipboard,
  isMacPlatform,
  pasteClipboardIntoTerminal,
  writeTerminalClipboardText
} from '../utils/terminalClipboard'
import {
  DEFAULT_TERMINAL_BG_KEEP_MINUTES,
  DEFAULT_TERMINAL_SIDEBAR_WIDTH,
  ENABLE_SHELL_COLORS_SNIPPET,
  extractTerminalCwd,
  loadSavedTerminalAutoColor,
  loadSavedTerminalAutoWrap,
  loadSavedTerminalBgKeepMinutes,
  loadSavedTerminalFontSize,
  loadSavedTerminalSidebarOpen,
  loadSavedTerminalSidebarWidth,
  loadSavedTerminalTheme,
  MAX_TERMINAL_SIDEBAR_WIDTH,
  MIN_TERMINAL_SIDEBAR_WIDTH,
  quotePosixShellArg,
  resolveUserHomeDir,
  saveTerminalAutoColor,
  saveTerminalAutoWrap,
  saveTerminalBgKeepMinutes,
  saveTerminalFontSize,
  saveTerminalSidebarOpen,
  saveTerminalSidebarWidth,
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
  serverUser?: string
  active?: boolean
}>(), {
  serverName: '',
  serverHost: '',
  serverUser: '',
  active: true
})

const emit = defineEmits<{
  'session-state-change': [state: TerminalSessionState]
}>()

const NARROW_TERMINAL_WIDTH_PX = 960

const containerEl = ref<HTMLElement | null>(null)
const terminalPaneEl = ref<HTMLElement | null>(null)
const xtermScrollEl = ref<HTMLElement | null>(null)
const terminalEl = ref<HTMLElement | null>(null)
const connected = ref(false)
const connecting = ref(false)
const isFullscreen = ref(false)
const themeId = ref<TerminalThemeId>(loadSavedTerminalTheme())
const fontSize = ref<number>(loadSavedTerminalFontSize())
const autoColorEnabled = ref<boolean>(loadSavedTerminalAutoColor())
const autoWrapEnabled = ref<boolean>(loadSavedTerminalAutoWrap())
const sidebarOpen = ref<boolean>(loadSavedTerminalSidebarOpen())
const sidebarWidth = ref<number>(loadSavedTerminalSidebarWidth())
const containerWidth = ref<number>(0)
const isResizingSidebar = ref<boolean>(false)
const terminalCwd = ref<string>('')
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
const defaultHomeDir = computed(() => resolveUserHomeDir(props.serverUser))
const effectiveSidebarWidth = computed(() => {
  const cw = containerWidth.value
  if (cw <= 0) return sidebarWidth.value
  const maxAllowed = Math.max(240, Math.min(MAX_TERMINAL_SIDEBAR_WIDTH, Math.floor(cw - 320)))
  return Math.max(240, Math.min(sidebarWidth.value, maxAllowed))
})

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
let lastPaneWidth = 0
let promptTailBuffer = ''
let stopSidebarResizeListeners: (() => void) | null = null
let disposeClipboardHandlers: (() => void) | null = null

const shortcutCopyLabel = isMacPlatform() ? '⌘C' : 'Ctrl+C'
const shortcutPasteLabel = isMacPlatform() ? '⌘V' : 'Ctrl+V'

const contextMenu = ref({
  visible: false,
  x: 0,
  y: 0,
  hasSelection: false
})

const closeContextMenu = () => {
  if (contextMenu.value.visible) {
    contextMenu.value.visible = false
  }
}

const handleTerminalContextMenu = (ev: MouseEvent) => {
  const menuW = 168
  const menuH = 148
  const maxX = Math.max(8, window.innerWidth - menuW - 8)
  const maxY = Math.max(8, window.innerHeight - menuH - 8)
  contextMenu.value = {
    visible: true,
    x: Math.min(ev.clientX, maxX),
    y: Math.min(ev.clientY, maxY),
    hasSelection: Boolean(term?.hasSelection())
  }
}

const handlePasteFromClipboard = async () => {
  await pasteClipboardIntoTerminal(term, {
    isConnected: () => connected.value,
    onError: (msg) => ElMessage.warning(msg)
  })
}

const handleContextCopy = async () => {
  const text = term?.getSelection() || ''
  closeContextMenu()
  if (text) {
    const ok = await writeTerminalClipboardText(text)
    if (ok) {
      ElMessage.success({ message: '已复制选中文本', duration: 1400 })
    }
    term?.clearSelection()
  }
  term?.focus()
}

const handleContextPaste = async () => {
  closeContextMenu()
  await handlePasteFromClipboard()
}

const handleContextSelectAll = () => {
  closeContextMenu()
  term?.selectAll()
  term?.focus()
}

const handleContextClear = () => {
  closeContextMenu()
  term?.clear()
  term?.focus()
}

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

const ensureXtermWraparoundMode = () => {
  if (term && term.buffer.active.type === 'normal') {
    // 确保 xterm DECAWM 自动折行模式处于开启状态，不干扰 vim/htop 等 alternate 屏幕
    term.write('\x1b[?7h')
  }
}

const enableAutoWrapOnShrink = () => {
  if (!autoWrapEnabled.value) {
    autoWrapEnabled.value = true
    saveTerminalAutoWrap(true)
  }
  if (xtermScrollEl.value) {
    xtermScrollEl.value.scrollLeft = 0
  }
  ensureXtermWraparoundMode()
}

const handleResize = () => {
  if (!fitAddon || !term || !terminalEl.value) return
  if (terminalEl.value.clientWidth <= 0 || terminalEl.value.clientHeight <= 0) return
  const prevCols = term.cols
  if (autoWrapEnabled.value) {
    ensureXtermWraparoundMode()
  }
  fitAddon.fit()
  if (autoWrapEnabled.value && term.cols < prevCols) {
    ensureXtermWraparoundMode()
  }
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
  promptTailBuffer = ''

  if (sidebarOpen.value) {
    enableAutoWrapOnShrink()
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

    disposeClipboardHandlers?.()
    disposeClipboardHandlers = attachTerminalClipboard(term, terminalEl.value, {
      isConnected: () => connected.value,
      onCopied: () => ElMessage.success({ message: '已复制选中文本', duration: 1200 }),
      onPasteError: (msg) => ElMessage.warning(msg)
    })

    term.onData((data) => {
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(data)
      }
    })

    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => {
        if (containerEl.value) {
          containerWidth.value = containerEl.value.clientWidth
        }
        const paneWidth = terminalPaneEl.value?.clientWidth || 0
        if (paneWidth > 0) {
          const shrankSignificantly = lastPaneWidth > 0 && paneWidth < lastPaneWidth - 24
          const isNarrowPane = paneWidth < NARROW_TERMINAL_WIDTH_PX
          if ((shrankSignificantly || isNarrowPane) && !autoWrapEnabled.value) {
            enableAutoWrapOnShrink()
            nextTick(scheduleFit)
          }
          lastPaneWidth = paneWidth
        }
        scheduleFit()
      })
      if (containerEl.value) {
        containerWidth.value = containerEl.value.clientWidth
        resizeObserver.observe(containerEl.value)
      }
      if (terminalPaneEl.value) {
        lastPaneWidth = terminalPaneEl.value.clientWidth
        if (lastPaneWidth > 0 && lastPaneWidth < NARROW_TERMINAL_WIDTH_PX) {
          enableAutoWrapOnShrink()
        }
        resizeObserver.observe(terminalPaneEl.value)
      }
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
    if (typeof event.data === 'string') {
      promptTailBuffer = (promptTailBuffer + event.data).slice(-600)
      if (!term || term.buffer.active.type === 'normal') {
        const detectedCwd = extractTerminalCwd(promptTailBuffer, defaultHomeDir.value)
        if (detectedCwd && detectedCwd !== terminalCwd.value) {
          terminalCwd.value = detectedCwd
        }
      }
      if (
        autoColorEnabled.value &&
        !autoColorApplied &&
        /[#$%>]\s*(?:\x1b\[[0-9;]*[mK])?\s*$/.test(event.data)
      ) {
        scheduleAutoShellColors(120)
      }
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

const toggleAutoWrap = () => {
  const next = !autoWrapEnabled.value
  autoWrapEnabled.value = next
  saveTerminalAutoWrap(next)
  if (next) {
    if (xtermScrollEl.value) {
      xtermScrollEl.value.scrollLeft = 0
    }
    ensureXtermWraparoundMode()
    ElMessage.success('已开启自动换行，终端输出将按当前窗口宽度自动折行')
  } else {
    ElMessage.info('已切换为超宽横向滚动模式（缩窄终端框时将自动恢复换行）')
  }
  nextTick(scheduleFit)
}

const setSidebarOpen = (open: boolean) => {
  sidebarOpen.value = open
  saveTerminalSidebarOpen(open)
  if (open) {
    // 展开右侧目录栏会使终端框缩窄，默认启用自动换行并重新自适应列宽
    enableAutoWrapOnShrink()
  }
  nextTick(() => {
    scheduleFit()
    window.setTimeout(handleResize, 60)
  })
}

const toggleSidebar = () => {
  setSidebarOpen(!sidebarOpen.value)
}

const startSidebarResize = (e: MouseEvent) => {
  if (e.button !== 0 || !containerEl.value) return
  e.preventDefault()
  const startX = e.clientX
  const startWidth = effectiveSidebarWidth.value
  const totalWidth = containerEl.value.clientWidth
  const maxWidth = Math.max(
    MIN_TERMINAL_SIDEBAR_WIDTH,
    Math.min(MAX_TERMINAL_SIDEBAR_WIDTH, Math.floor(totalWidth - 320))
  )

  isResizingSidebar.value = true

  const onMove = (moveEv: MouseEvent) => {
    const delta = startX - moveEv.clientX
    const nextWidth = Math.max(MIN_TERMINAL_SIDEBAR_WIDTH, Math.min(maxWidth, startWidth + delta))
    if (nextWidth > sidebarWidth.value) {
      // 拉宽目录栏导致终端框被缩窄，默认启用自动换行
      enableAutoWrapOnShrink()
    }
    sidebarWidth.value = Math.round(nextWidth)
    scheduleFit()
  }

  const cleanup = () => {
    isResizingSidebar.value = false
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', cleanup)
    window.removeEventListener('blur', cleanup)
    stopSidebarResizeListeners = null
    saveTerminalSidebarWidth(sidebarWidth.value)
    nextTick(scheduleFit)
  }

  stopSidebarResizeListeners = cleanup
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', cleanup)
  window.addEventListener('blur', cleanup)
}

const resetSidebarWidth = () => {
  sidebarWidth.value = DEFAULT_TERMINAL_SIDEBAR_WIDTH
  saveTerminalSidebarWidth(DEFAULT_TERMINAL_SIDEBAR_WIDTH)
  nextTick(scheduleFit)
}

const handleSidebarCd = (targetPath: string) => {
  if (!ws || ws.readyState !== WebSocket.OPEN) {
    ElMessage.warning('终端未连接，请先点击「重新连接」')
    return
  }
  ws.send(`cd ${quotePosixShellArg(targetPath)}\r`)
  term?.focus()
}

const handleSidebarInsertPath = (targetPath: string) => {
  if (!ws || ws.readyState !== WebSocket.OPEN) {
    ElMessage.warning('终端未连接，请先点击「重新连接」')
    return
  }
  ws.send(`${quotePosixShellArg(targetPath)} `)
  term?.focus()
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
    window.addEventListener('mousedown', closeContextMenu)
    window.addEventListener('blur', closeContextMenu)
  })
})

onBeforeUnmount(() => {
  stopSidebarResizeListeners?.()
  disposeClipboardHandlers?.()
  disposeClipboardHandlers = null
  stopBgKeepTimer()
  clearAutoColorTimer()
  if (refocusTimer !== null) {
    window.clearTimeout(refocusTimer)
    refocusTimer = null
  }
  window.removeEventListener('resize', scheduleFit)
  window.removeEventListener('mousedown', closeContextMenu)
  window.removeEventListener('blur', closeContextMenu)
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

.terminal-split-body {
  display: flex;
  flex: 1;
  min-height: 0;
  min-width: 0;
  width: 100%;
  overflow: hidden;
}

.terminal-split-body.is-resizing {
  user-select: none;
  cursor: col-resize;
}

.terminal-main-pane {
  display: flex;
  flex: 1 1 0%;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
}

.xterm-scroll-shell {
  display: flex;
  flex: 1;
  min-width: 0;
  min-height: 0;
  width: 100%;
  height: 100%;
  overflow: hidden;
}

.xterm-scroll-shell.is-nowrap {
  overflow-x: auto;
  overflow-y: hidden;
}

.xterm-wrapper {
  flex: 1;
  min-width: 0;
  min-height: 0;
  width: 100%;
  height: 100%;
  padding: 8px 10px;
  box-sizing: border-box;
  overflow: hidden;
}

.xterm-wrapper.is-nowrap {
  flex: 0 0 auto;
  min-width: 100%;
  width: max(100%, 1680px);
}

.split-resizer {
  width: 4px;
  flex-shrink: 0;
  cursor: col-resize;
  opacity: 0.55;
  transition: opacity 0.14s ease, background-color 0.14s ease;
}

.split-resizer:hover,
.terminal-split-body.is-resizing .split-resizer {
  opacity: 1;
  background-color: #3b82f6 !important;
}
</style>

<style>
.terminal-context-menu {
  position: fixed;
  z-index: 3200;
  min-width: 168px;
  padding: 5px;
  border-radius: 9px;
  background: var(--bg-surface, #1f232b);
  border: 1px solid var(--border-strong, rgba(255, 255, 255, 0.14));
  box-shadow: 0 10px 28px rgba(0, 0, 0, 0.28);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.terminal-context-menu .ctx-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  width: 100%;
  padding: 6px 10px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--ink-primary, #f2f4f8);
  font-size: 12.5px;
  cursor: pointer;
  text-align: left;
  transition: background-color 0.12s ease, color 0.12s ease;
}

.terminal-context-menu .ctx-item:hover:not(:disabled) {
  background: var(--accent-primary-soft, rgba(59, 130, 246, 0.16));
  color: var(--accent-primary, #60a5fa);
}

.terminal-context-menu .ctx-item:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.terminal-context-menu .ctx-shortcut {
  font-size: 11px;
  color: var(--ink-muted, #94a3b8);
  font-family: var(--font-mono);
}

.terminal-context-menu .ctx-sep {
  height: 1px;
  margin: 3px 6px;
  background: var(--border-hairline, rgba(255, 255, 255, 0.1));
}
</style>
