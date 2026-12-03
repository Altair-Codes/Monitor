<template>
  <div class="terminal-container">
    <div class="terminal-toolbar">
      <div class="left">
        <span class="term-title">Web SSH 终端: {{ serverName }} ({{ settingsStore.maskHost(serverHost) }})</span>
        <el-tag size="small" :type="connected ? 'success' : 'danger'" effect="dark">
          {{ connected ? '已连接 (走本机网络)' : '连接已断开' }}
        </el-tag>
      </div>
      <div class="right">
        <el-button size="small" @click="handleClear">清屏</el-button>
        <el-button size="small" type="primary" :disabled="connected" @click="initTerminal">重新连接</el-button>
      </div>
    </div>
    <div ref="terminalEl" class="xterm-wrapper"></div>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { Terminal } from 'xterm'
import { FitAddon } from 'xterm-addon-fit'
import 'xterm/css/xterm.css'
import { getTerminalWsUrl } from '../api'
import { useSettingsStore } from '../store/settings'

const settingsStore = useSettingsStore()

const props = defineProps<{
  serverId: string
  serverName?: string
  serverHost?: string
}>()

const terminalEl = ref<HTMLElement | null>(null)
const connected = ref(false)

let term: Terminal | null = null
let fitAddon: FitAddon | null = null
let ws: WebSocket | null = null

const initTerminal = () => {
  if (ws) {
    ws.close()
    ws = null
  }

  if (!term && terminalEl.value) {
    term = new Terminal({
      cursorBlink: true,
      fontSize: 14,
      fontFamily: 'Consolas, Monaco, "Courier New", monospace',
      theme: {
        background: '#1e1e1e',
        foreground: '#f0f0f0',
        cursor: '#409eff',
        selectionBackground: 'rgba(64, 158, 255, 0.3)'
      }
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
  }

  const wsUrl = getTerminalWsUrl(props.serverId)
  term?.writeln('\x1b[33m正在建立 SSH 会话连接...\x1b[0m')

  try {
    ws = new WebSocket(wsUrl)
  } catch (err: any) {
    term?.writeln(`\r\n\x1b[31m无法打开 WebSocket: ${err.message}\x1b[0m`)
    return
  }

  ws.onopen = () => {
    connected.value = true
    term?.writeln('\x1b[32mSSH 会话连接成功！\x1b[0m\r\n')
    // 发送初始窗口大小
    if (term) {
      sendResize(term.cols, term.rows)
    }
  }

  ws.onmessage = (event) => {
    term?.write(event.data)
  }

  ws.onclose = () => {
    connected.value = false
    term?.writeln('\r\n\x1b[33m[SSH 会话已结束]\x1b[0m')
  }

  ws.onerror = () => {
    connected.value = false
    term?.writeln('\r\n\x1b[31m[WebSocket 连接异常，请确认本地 Bridge 是否启动且目标服务器网络可通]\x1b[0m')
  }
}

const sendResize = (cols: number, rows: number) => {
  if (ws && ws.readyState === WebSocket.OPEN) {
    ws.send(JSON.stringify({ type: 'resize', cols, rows }))
  }
}

const handleClear = () => {
  term?.clear()
}

const handleResize = () => {
  if (fitAddon && term) {
    fitAddon.fit()
    sendResize(term.cols, term.rows)
  }
}

onMounted(() => {
  nextTick(() => {
    initTerminal()
    window.addEventListener('resize', handleResize)
  })
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', handleResize)
  if (ws) ws.close()
  if (term) term.dispose()
})
</script>

<style scoped>
.terminal-container {
  display: flex;
  flex-direction: column;
  height: 600px;
  background: #1e1e1e;
  border-radius: 8px;
  overflow: hidden;
  border: 1px solid #333;
}
.terminal-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 8px 16px;
  background: #252526;
  border-bottom: 1px solid #333;
}
.term-title {
  color: #cccccc;
  font-size: 13px;
  font-weight: 500;
  margin-right: 12px;
}
.xterm-wrapper {
  flex: 1;
  padding: 8px;
  overflow: hidden;
}
</style>
