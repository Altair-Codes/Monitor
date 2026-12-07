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
          <el-button size="small" @click="handleClear">清屏</el-button>
          <el-button size="small" type="primary" :disabled="connected" @click="reconnectTerminal">重新连接</el-button>
        </div>
      </div>

      <div ref="terminalEl" class="xterm-box"></div>
    </div>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed, nextTick, onBeforeUnmount } from 'vue'
import { Terminal } from 'xterm'
import { FitAddon } from 'xterm-addon-fit'
import 'xterm/css/xterm.css'
import { getContainerExecWsUrl } from '../api'
import { loadSavedTerminalTheme, TERMINAL_THEMES } from '../utils/terminalTheme'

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
      scrollback: 5000,
      minimumContrastRatio: 4.5,
      fontFamily: 'SF Mono, Menlo, Consolas, Monaco, monospace',
      theme: preset.theme
    })
    fitAddon = new FitAddon()
    term.loadAddon(fitAddon)
    term.open(terminalEl.value)
    fitAddon.fit()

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
  window.removeEventListener('resize', fitAndSend)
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
