import type { Terminal } from 'xterm'

interface MonitorDesktopClipboardBridge {
  readClipboardText?: () => Promise<{ text?: string } | string>
  writeClipboardText?: (text: string) => Promise<unknown>
}

function getDesktopBridge(): MonitorDesktopClipboardBridge | null {
  if (typeof window === 'undefined') return null
  const bridge = (window as any).__MONITOR_DESKTOP__
  return bridge && typeof bridge === 'object' ? (bridge as MonitorDesktopClipboardBridge) : null
}

export function isMacPlatform(): boolean {
  if (typeof document !== 'undefined' && document.documentElement?.dataset?.platform) {
    return document.documentElement.dataset.platform === 'darwin'
  }
  if (typeof navigator !== 'undefined') {
    const plat = (navigator as any).userAgentData?.platform || navigator.platform || navigator.userAgent || ''
    return /mac|iphone|ipad|ipod/i.test(plat)
  }
  return false
}

export async function readTerminalClipboardText(): Promise<string | null> {
  // 1. 优先尝试标准 Web Clipboard API
  if (typeof navigator !== 'undefined' && navigator.clipboard && typeof navigator.clipboard.readText === 'function') {
    try {
      const text = await navigator.clipboard.readText()
      if (typeof text === 'string') {
        return text
      }
    } catch {
      // Windows WebView2 / 非 HTTPS 环境下可能被浏览器策略拒绝，转入原生桌面桥接兜底
    }
  }

  // 2. 降级调用 Windows / 桌面外壳原生剪贴板接口（零权限弹窗）
  const bridge = getDesktopBridge()
  if (bridge && typeof bridge.readClipboardText === 'function') {
    try {
      const res = await bridge.readClipboardText()
      if (typeof res === 'string') return res
      if (res && typeof res.text === 'string') return res.text
    } catch {
      // 忽略并交由调用方提示
    }
  }

  return null
}

export async function writeTerminalClipboardText(text: string): Promise<boolean> {
  if (!text) return false

  if (typeof navigator !== 'undefined' && navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // 继续尝试原生桥接与 legacy execCommand
    }
  }

  const bridge = getDesktopBridge()
  if (bridge && typeof bridge.writeClipboardText === 'function') {
    try {
      await bridge.writeClipboardText(text)
      return true
    } catch {
      // 继续降级
    }
  }

  if (typeof document !== 'undefined') {
    try {
      const textarea = document.createElement('textarea')
      textarea.value = text
      textarea.setAttribute('readonly', '')
      textarea.style.position = 'fixed'
      textarea.style.opacity = '0'
      textarea.style.pointerEvents = 'none'
      document.body.appendChild(textarea)
      textarea.select()
      const ok = document.execCommand('copy')
      document.body.removeChild(textarea)
      return ok
    } catch {
      return false
    }
  }
  return false
}

export async function pasteClipboardIntoTerminal(
  term: Terminal | null,
  options?: {
    isConnected?: () => boolean
    onError?: (msg: string) => void
  }
): Promise<boolean> {
  if (!term) return false
  if (options?.isConnected && !options.isConnected()) {
    options.onError?.('终端尚未连接，请先连接后再粘贴')
    return false
  }
  const text = await readTerminalClipboardText()
  if (text === null) {
    options?.onError?.('当前环境无法直接读取剪贴板，请尝试按 Ctrl+V 或更新桌面客户端')
    return false
  }
  if (!text) {
    return false
  }
  term.paste(text)
  term.focus()
  return true
}

export interface AttachTerminalClipboardOptions {
  isConnected?: () => boolean
  onCopied?: () => void
  onPasteError?: (msg: string) => void
}

/**
 * 为 xterm.js 统一接管 Windows / Linux / macOS 的终端复制与粘贴快捷键：
 * - Windows/Linux: Ctrl+V 放行浏览器原生 paste（阻止 xterm 发送 ^V 控制字符），若 60ms 内未触发原生 paste 再降级主动读剪贴板，确保单次必达且无权限弹窗；
 * - 全平台: Ctrl+Shift+V 与 Shift+Insert 支持粘贴；
 * - Windows/Linux: Ctrl+C 有选区时复制并清空选区，无选区时正常向远端发送 ^C (SIGINT)；
 * - 全平台: Ctrl+Shift+C 与 Ctrl+Insert 支持复制选区。
 */
export function attachTerminalClipboard(
  term: Terminal,
  hostEl: HTMLElement | null,
  options: AttachTerminalClipboardOptions = {}
): () => void {
  const mac = isMacPlatform()
  let lastNativePasteAt = 0
  let fallbackTimer: number | null = null

  const clearFallbackTimer = () => {
    if (fallbackTimer !== null) {
      window.clearTimeout(fallbackTimer)
      fallbackTimer = null
    }
  }

  const onNativePaste = () => {
    lastNativePasteAt = Date.now()
    clearFallbackTimer()
  }

  if (hostEl) {
    hostEl.addEventListener('paste', onNativePaste, true)
  }

  const scheduleFallbackPaste = (triggeredAt: number) => {
    clearFallbackTimer()
    fallbackTimer = window.setTimeout(() => {
      fallbackTimer = null
      if (lastNativePasteAt >= triggeredAt) {
        return
      }
      if (options.isConnected && !options.isConnected()) {
        return
      }
      void readTerminalClipboardText().then((text) => {
        if (lastNativePasteAt >= triggeredAt) return
        if (text) {
          term.paste(text)
          term.focus()
        }
      })
    }, 60)
  }

  term.attachCustomKeyEventHandler((ev: KeyboardEvent) => {
    const keyLower = (ev.key || '').toLowerCase()
    const isCtrlOnly = ev.ctrlKey && !ev.metaKey && !ev.altKey && !ev.shiftKey
    const isCtrlShift = ev.ctrlKey && ev.shiftKey && !ev.metaKey && !ev.altKey
    const isShiftInsert = ev.shiftKey && !ev.ctrlKey && !ev.metaKey && !ev.altKey && (ev.key === 'Insert' || ev.code === 'Insert')
    const isCtrlInsert = ev.ctrlKey && !ev.shiftKey && !ev.metaKey && !ev.altKey && (ev.key === 'Insert' || ev.code === 'Insert')

    // 1. 粘贴组合键：Windows/Linux Ctrl+V、全平台 Ctrl+Shift+V、Shift+Insert
    const isWinCtrlV = !mac && isCtrlOnly && (keyLower === 'v' || ev.code === 'KeyV')
    const isCtrlShiftV = isCtrlShift && (keyLower === 'v' || ev.code === 'KeyV')
    if (isWinCtrlV || isCtrlShiftV || isShiftInsert) {
      if (ev.type === 'keydown') {
        const triggeredAt = Date.now()
        // 不调用 ev.preventDefault()，让 Chromium / WebView2 直接派发原生 paste 事件到 xterm textarea；
        // 若原生 paste 未在 60ms 内到达（如部分环境拦截 Ctrl+Shift+V / Shift+Insert），自动降级读取剪贴板
        scheduleFallbackPaste(triggeredAt)
      }
      return false
    }

    // 2. 复制组合键：Windows/Linux 有选区时 Ctrl+C 复制；无选区时放行给终端发送 ^C
    const isWinCtrlC = !mac && isCtrlOnly && (keyLower === 'c' || ev.code === 'KeyC')
    if (isWinCtrlC) {
      if (term.hasSelection()) {
        if (ev.type === 'keydown') {
          const selected = term.getSelection()
          ev.preventDefault()
          void writeTerminalClipboardText(selected).then((ok) => {
            if (ok) options.onCopied?.()
          })
          term.clearSelection()
        }
        return false
      }
      return true
    }

    // 3. 全平台 Ctrl+Shift+C / Ctrl+Insert 复制选区（不向远端发送控制字符）
    const isCtrlShiftC = isCtrlShift && (keyLower === 'c' || ev.code === 'KeyC')
    if (isCtrlShiftC || isCtrlInsert) {
      if (ev.type === 'keydown' && term.hasSelection()) {
        const selected = term.getSelection()
        ev.preventDefault()
        void writeTerminalClipboardText(selected).then((ok) => {
          if (ok) options.onCopied?.()
        })
        term.clearSelection()
      }
      return false
    }

    return true
  })

  return () => {
    clearFallbackTimer()
    if (hostEl) {
      hostEl.removeEventListener('paste', onNativePaste, true)
    }
  }
}
