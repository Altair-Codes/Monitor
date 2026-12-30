<template>
  <el-dialog
    v-model="dialogVisible"
    :title="`容器交互终端 · ${containerName || containerId}`"
    width="86%"
    top="6vh"
    destroy-on-close
    append-to-body
    @opened="handleOpened"
    @closed="cleanupTerminal"
  >
    <div class="exec-shell">
      <div class="exec-toolbar">
        <div class="exec-left">
          <span class="exec-title mono-val">{{ containerName || containerId }}</span>
          <span class="conn-pill" :class="connected ? 'ok' : 'off'">
            <span class="dot"></span>
            {{ connected ? '已进入容器 Shell' : '连接已断开' }}
          </span>
        </div>

        <div class="exec-right">
          <span class="shell-label">Shell:</span>
          <el-select v-model="selectedShell" size="small" style="width: 118px;" @change="reconnectTerminal">
            <el-option label="自动探测" value="auto" />
            <el-option label="bash" value="bash" />
            <el-option label="sh" value="sh" />
          </el-select>
          <el-button
            size="small"
            :disabled="!connected"
            title="将剪贴板内容粘贴到容器终端（支持 Ctrl+V / Ctrl+Shift+V / Shift+Insert / 右键粘贴）"
            @click="handlePaste"
          >
            粘贴
          </el-button>
          <el-button size="small" @click="handleClear">清屏</el-button>
          <el-button size="small" type="primary" :disabled="connected" @click="reconnectTerminal">重新连接</el-button>
        </div>
      </div>

      <div ref="terminalEl" class="xterm-box" @contextmenu.prevent="handleContextMenu"></div>
    </div>

    <teleport to="body">
      <div
        v-if="contextMenu.visible"
        class="exec-context-menu"
        :style="{ left: `${contextMenu.x}px`, top: `${contextMenu.y}px` }"
        @mousedown.stop
        @contextmenu.prevent
      >
        <button type="button" class="ctx-item" :disabled="!contextMenu.hasSelection" @click="handleContextCopy">
          <span>复制选区</span>
          <span class="ctx-shortcut">Ctrl+C</span>
        </button>
        <button type="button" class="ctx-item" :disabled="!connected" @click="handleContextPaste">
          <span>粘贴</span>
          <span class="ctx-shortcut">Ctrl+V</span>
        </button>
        <div class="ctx-sep" />
        <button type="button" class="ctx-item" @click="handleContextClear">
          <span>清屏</span>
        </button>
      </div>
    </teleport>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed, nextTick, onBeforeUnmount } from 'vue'
import { ElMessage } from 'element-plus'
import { Terminal } from 'xterm'
import { FitAddon } from 'xterm-addon-fit'
import 'xterm/css/xterm.css'
import { getContainerExecWsUrl } from '../api'
import { loadSavedTerminalTheme, TERMINAL_THEMES } from '../utils/terminalTheme'
import {
  attachTerminalClipboard,
  pasteClipboardIntoTerminal,
  writeTerminalClipboardText
} from '../utils/terminalClipboard'

const props = defineProps<{
  modelValue: boolean
  serverId: string
  containerId: string
  containerName?: string
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
}>()

const dialogVisible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v)
})

const terminalEl = ref<HTMLElement | null>(null)
const connected = ref(false)
const selectedShell = ref<'auto' | 'bash' | 'sh'>('auto')

let term: Terminal | null = null
let fitAddon: FitAddon | null = null
let ws: WebSocket | null = null
let resizeObserver: ResizeObserver | null = null
let disposeClipboardHandlers: (() => void) | null = null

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

const handleContextMenu = (ev: MouseEvent) => {
  const maxX = Math.max(8, window.innerWidth - 176)
  const maxY = Math.max(8, window.innerHeight - 130)
  contextMenu.value = {
    visible: true,
    x: Math.min(ev.clientX, maxX),
    y: Math.min(ev.clientY, maxY),
    hasSelection: Boolean(term?.hasSelection())
  }
}

const handlePaste = async () => {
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
    if (ok) ElMessage.success({ message: '已复制选中文本', duration: 1400 })
    term?.clearSelection()
  }
  term?.focus()
}

const handleContextPaste = async () => {
  closeContextMenu()
  await handlePaste()
}

const handleContextClear = () => {
  closeContextMenu()
  term?.clear()
  term?.focus()
}

const sendResize = (cols: number, rows: number) => {
  if (ws && ws.readyState === WebSocket.OPEN) {
    ws.send(JSON.stringify({ type: 'resize', cols, rows }))
  }
}

const fitAndSend = () => {
  if (fitAddon && term) {
    fitAddon.fit()
    sendResize(term.cols, term.rows)
  }
}

const initTerminal = () => {
  if (ws) {
    ws.close()
    ws = null
  }
  if (!props.serverId || !props.containerId) return

  if (!term && terminalEl.value) {
    const preset = TERMINAL_THEMES[loadSavedTerminalTheme()] || TERMINAL_THEMES['vivid-dark']
    term = new Terminal({
      cursorBlink: true,
      fontSize: 13.5,
      lineHeight: 1.32,
      scrollback: 2000,
      minimumContrastRatio: 4.5,
      fontFamily: 'SF Mono, Menlo, Consolas, Monaco, monospace',
      theme: preset.theme
    })
    fitAddon = new FitAddon()
    term.loadAddon(fitAddon)
    term.open(terminalEl.value)
    fitAddon.fit()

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
        fitAndSend()
      })
      resizeObserver.observe(terminalEl.value)
    }
    window.addEventListener('resize', fitAndSend)
    window.addEventListener('mousedown', closeContextMenu)
    window.addEventListener('blur', closeContextMenu)
  }

  const wsUrl = getContainerExecWsUrl(props.serverId, props.containerId, selectedShell.value)
  term?.writeln(`\x1b[33m正在通过 docker exec -it 进入容器 [${props.containerName || props.containerId}]...\x1b[0m`)

  try {
    ws = new WebSocket(wsUrl)
  } catch (err: any) {
    term?.writeln(`\r\n\x1b[31m无法打开 WebSocket: ${err.message}\x1b[0m`)
    return
  }

  ws.onopen = () => {
    connected.value = true
    fitAndSend()
    term?.focus()
  }

  ws.onmessage = (event) => {
    term?.write(event.data)
  }

  ws.onclose = () => {
    connected.value = false
    term?.writeln('\r\n\x1b[33m[容器交互会话已结束]\x1b[0m')
  }

  ws.onerror = () => {
    connected.value = false
    term?.writeln('\r\n\x1b[31m[WebSocket 连接异常，请确认目标容器处于运行状态且网络可达]\x1b[0m')
  }
}

const handleOpened = () => {
  nextTick(() => {
    initTerminal()
  })
}

const reconnectTerminal = () => {
  initTerminal()
}

const handleClear = () => {
  term?.clear()
}

const cleanupTerminal = () => {
  connected.value = false
  closeContextMenu()
  disposeClipboardHandlers?.()
  disposeClipboardHandlers = null
  window.removeEventListener('resize', fitAndSend)
  window.removeEventListener('mousedown', closeContextMenu)
  window.removeEventListener('blur', closeContextMenu)
  if (resizeObserver) {
    resizeObserver.disconnect()
    resizeObserver = null
  }
  if (ws) {
    ws.close()
    ws = null
  }
  if (term) {
    term.dispose()
    term = null
  }
  fitAddon = null
}

onBeforeUnmount(() => {
  cleanupTerminal()
})
</script>

<style scoped>
.exec-shell {
  display: flex;
  flex-direction: column;
  height: 76vh;
  min-height: 460px;
  background: #131722;
  border-radius: 10px;
  overflow: hidden;
  border: 1px solid #2b354b;
}

.exec-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 9px 14px;
  background: #1f232b;
  border-bottom: 1px solid #2b2f3a;
  gap: 10px;
}

.exec-left,
.exec-right {
  display: flex;
  align-items: center;
  gap: 10px;
}

.exec-title {
  color: #f2f4f8;
  font-size: 13px;
  font-weight: 600;
}

.shell-label {
  color: #a6adbb;
  font-size: 12px;
}

.conn-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 2px 9px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 500;
}

.conn-pill .dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}

.conn-pill.ok {
  background: rgba(52, 199, 89, 0.16);
  color: #5ee384;
}

.conn-pill.ok .dot {
  background: #34c759;
}

.conn-pill.off {
  background: rgba(255, 69, 58, 0.16);
  color: #ff7a70;
}

.conn-pill.off .dot {
  background: #ff453a;
}

.xterm-box {
  flex: 1;
  padding: 10px;
  overflow: hidden;
}

.mono-val {
  font-family: var(--font-mono);
}
</style>

<style>
.exec-context-menu {
  position: fixed;
  z-index: 3200;
  min-width: 162px;
  padding: 5px;
  border-radius: 9px;
  background: var(--bg-surface, #1f232b);
  border: 1px solid var(--border-strong, rgba(255, 255, 255, 0.14));
  box-shadow: 0 10px 28px rgba(0, 0, 0, 0.28);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.exec-context-menu .ctx-item {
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
}

.exec-context-menu .ctx-item:hover:not(:disabled) {
  background: var(--accent-primary-soft, rgba(59, 130, 246, 0.16));
  color: var(--accent-primary, #60a5fa);
}

.exec-context-menu .ctx-item:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.exec-context-menu .ctx-shortcut {
  font-size: 11px;
  color: var(--ink-muted, #94a3b8);
  font-family: var(--font-mono);
}

.exec-context-menu .ctx-sep {
  height: 1px;
  margin: 3px 6px;
  background: var(--border-hairline, rgba(255, 255, 255, 0.1));
}
</style>
